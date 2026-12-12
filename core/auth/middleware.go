package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	nethttp "net/http"
	"strconv"
	"time"

	"core/db/gen/extrovert/model"
	. "core/db/gen/extrovert/table"

	"github.com/gin-gonic/gin"
	. "github.com/go-jet/jet/v2/sqlite"
	"github.com/rs/zerolog/log"
)

const (
	HeaderIdentityKey = "X-Extrovert-Identity-Key"
	HeaderTimestamp   = "X-Extrovert-Timestamp"
	HeaderNonce       = "X-Extrovert-Nonce"
	HeaderSignature   = "X-Extrovert-Signature"

	// MaxSkew bounds how far a request's timestamp may sit from the server clock.
	MaxSkew = 5 * time.Minute
	// Nonces are remembered for twice the skew window, so a replay inside it is always caught.
	nonceTTL = 2 * MaxSkew
	// MaxBody covers 15 envelopes at the 4 KiB message cap with room for JSON overhead.
	MaxBody = 256 << 10

	contextKey = "extrovert.machine"
)

// Machine is the authenticated caller.
type Machine struct {
	ID  string
	Key ed25519.PublicKey
}

type Verifier struct {
	origin string
	db     *sql.DB
	now    func() time.Time
}

// NewVerifier checks signatures made for origin (the canonical EXTROVERT_PUBLIC_BASE_URL).
// Seen nonces live in the database, so replay protection survives restarts.
func NewVerifier(origin string, database *sql.DB, now func() time.Time) *Verifier {
	return &Verifier{origin: origin, db: database, now: now}
}

var errUnauthorized = errors.New("unauthorized")

// Middleware authenticates the request and stores the Machine on the context.
func (v *Verifier) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = nethttp.MaxBytesReader(c.Writer, c.Request.Body, MaxBody)
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			var tooLarge *nethttp.MaxBytesError
			if errors.As(err, &tooLarge) {
				abort(c, nethttp.StatusRequestEntityTooLarge, "message_too_large")
				return
			}
			abort(c, nethttp.StatusBadRequest, "invalid_request")
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))

		machine, err := v.verify(c.Request.Context(), c.Request, body)
		if errors.Is(err, errUnauthorized) {
			abort(c, nethttp.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			log.Error().Err(err).Msg("verify request")
			abort(c, nethttp.StatusInternalServerError, "internal")
			return
		}
		c.Set(contextKey, machine)
		c.Next()
	}
}

func (v *Verifier) verify(ctx context.Context, r *nethttp.Request, body []byte) (Machine, error) {
	key, err := decode(r.Header.Get(HeaderIdentityKey), ed25519.PublicKeySize)
	if err != nil {
		return Machine{}, err
	}
	nonce, err := decode(r.Header.Get(HeaderNonce), 16)
	if err != nil {
		return Machine{}, err
	}
	sig, err := decode(r.Header.Get(HeaderSignature), ed25519.SignatureSize)
	if err != nil {
		return Machine{}, err
	}
	ts, err := strconv.ParseUint(r.Header.Get(HeaderTimestamp), 10, 64)
	if err != nil {
		return Machine{}, errUnauthorized
	}
	now := v.now()
	stamped := time.UnixMilli(int64(ts))
	if stamped.Before(now.Add(-MaxSkew)) || stamped.After(now.Add(MaxSkew)) {
		return Machine{}, errUnauthorized
	}

	message := SigningBytes(v.origin, r.Method, r.URL.RequestURI(), ts, nonce, body)
	if !ed25519.Verify(key, message, sig) {
		return Machine{}, errUnauthorized
	}

	id := MachineID(key)
	// Checked after the signature, so only the key's owner can burn its own nonces. The
	// conflict-ignoring insert is the check: zero rows means this nonce was already used.
	res, err := AuthNonces.INSERT(AuthNonces.AllColumns).
		MODEL(model.AuthNonces{MachineID: id, Nonce: nonce, ExpiresAt: now.UTC().Add(nonceTTL)}).
		ON_CONFLICT(AuthNonces.MachineID, AuthNonces.Nonce).DO_NOTHING().ExecContext(ctx, v.db)
	if err != nil {
		return Machine{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return Machine{}, errors.Join(errUnauthorized, err)
	}
	return Machine{ID: id, Key: key}, nil
}

// PruneNonces drops nonces older than the replay window.
func (v *Verifier) PruneNonces(ctx context.Context) error {
	cutoff := v.now().UTC()
	_, err := AuthNonces.DELETE().WHERE(AuthNonces.ExpiresAt.LT(DateTime(cutoff.Year(), cutoff.Month(), cutoff.Day(), cutoff.Hour(), cutoff.Minute(), cutoff.Second()))).ExecContext(ctx, v.db)
	return err
}

// From returns the machine Middleware authenticated.
func From(c *gin.Context) Machine {
	return c.MustGet(contextKey).(Machine)
}

func decode(value string, size int) ([]byte, error) {
	out, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(out) != size {
		return nil, errUnauthorized
	}
	return out, nil
}

func abort(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, gin.H{"ok": false, "error": gin.H{"code": code}})
}
