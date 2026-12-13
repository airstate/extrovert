package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	nethttp "net/http"
	"regexp"
	"strconv"
	"time"

	"core/db/gen/extrovert/model"
	. "core/db/gen/extrovert/table"

	"github.com/gin-gonic/gin"
	"github.com/go-jet/jet/v2/qrm"
	. "github.com/go-jet/jet/v2/sqlite"
	"github.com/rs/zerolog/log"
)

const (
	HeaderMachineID = "X-Extrovert-Machine-Id"
	HeaderTimestamp = "X-Extrovert-Timestamp"
	HeaderNonce     = "X-Extrovert-Nonce"
	HeaderSignature = "X-Extrovert-Signature"
	// Only pre-quantum (v1) clients send this; they get client_outdated.
	headerLegacyIdentityKey = "X-Extrovert-Identity-Key"

	// MaxSkew bounds how far a request's timestamp may sit from the server clock.
	MaxSkew = 5 * time.Minute
	// Nonces are remembered for twice the skew window, so a replay inside it is always caught.
	nonceTTL = 2 * MaxSkew
	// A registered key is forgotten after this long; the client re-registers on its next 401.
	identityTTL = 30 * 24 * time.Hour
	// MaxBody covers 15 envelopes at the 4 KiB message cap with room for JSON overhead.
	MaxBody = 256 << 10

	contextKey = "extrovert.machine"
)

// Machine is the authenticated caller.
type Machine struct {
	ID  string
	Key []byte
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

var (
	errUnauthorized    = errors.New("unauthorized")
	errUnknownIdentity = errors.New("unknown identity")
	machineIDPattern   = regexp.MustCompile(`^[a-z2-7]{26}$`)
)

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

		machine, err := v.verify(c.Request.Context(), c.Request, body, nil)
		if !v.fail(c, err) {
			c.Set(contextKey, machine)
			c.Next()
		}
	}
}

// Register stores the caller's identity key. The request is signed with that same key, so only
// its owner can register it, and its id must be the one the key hashes to.
func (v *Verifier) Register() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			IdentityKey string `json:"identityKey"`
		}
		body, err := io.ReadAll(nethttp.MaxBytesReader(c.Writer, c.Request.Body, 8<<10))
		if err != nil || json.Unmarshal(body, &req) != nil {
			abort(c, nethttp.StatusBadRequest, "invalid_request")
			return
		}
		key, err := decode(req.IdentityKey, IdentityKeySize)
		if err != nil || MachineID(key) != c.GetHeader(HeaderMachineID) {
			abort(c, nethttp.StatusBadRequest, "invalid_request")
			return
		}
		machine, err := v.verify(c.Request.Context(), c.Request, body, key)
		if v.fail(c, err) {
			return
		}
		_, err = Identities.INSERT(Identities.AllColumns).
			MODEL(model.Identities{MachineID: machine.ID, IdentityKey: key, RegisteredAt: v.now().UTC()}).
			ON_CONFLICT(Identities.MachineID).DO_UPDATE(SET(
			Identities.IdentityKey.SET(Identities.EXCLUDED.IdentityKey),
			Identities.RegisteredAt.SET(Identities.EXCLUDED.RegisteredAt),
		)).ExecContext(c.Request.Context(), v.db)
		if v.fail(c, err) {
			return
		}
		c.JSON(nethttp.StatusOK, gin.H{"ok": true})
	}
}

// fail answers a failed verification; it reports whether it did.
func (v *Verifier) fail(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errUnknownIdentity):
		abort(c, nethttp.StatusUnauthorized, "unknown_identity")
	case errors.Is(err, errUnauthorized):
		if c.GetHeader(HeaderMachineID) == "" && c.GetHeader(headerLegacyIdentityKey) != "" {
			abort(c, nethttp.StatusUpgradeRequired, "client_outdated")
			return true
		}
		abort(c, nethttp.StatusUnauthorized, "unauthorized")
	default:
		log.Error().Err(err).Msg("verify request")
		abort(c, nethttp.StatusInternalServerError, "internal")
	}
	return true
}

// verify checks the request's signature. key is the caller's identity key when it is being
// registered; otherwise it is looked up by the machine id header.
func (v *Verifier) verify(ctx context.Context, r *nethttp.Request, body, key []byte) (Machine, error) {
	id := r.Header.Get(HeaderMachineID)
	if !machineIDPattern.MatchString(id) {
		return Machine{}, errUnauthorized
	}
	if key == nil {
		var row model.Identities
		err := SELECT(Identities.AllColumns).FROM(Identities).WHERE(Identities.MachineID.EQ(String(id))).QueryContext(ctx, v.db, &row)
		if errors.Is(err, qrm.ErrNoRows) {
			return Machine{}, errUnknownIdentity
		}
		if err != nil {
			return Machine{}, err
		}
		key = row.IdentityKey
	}
	nonce, err := decode(r.Header.Get(HeaderNonce), 16)
	if err != nil {
		return Machine{}, err
	}
	sig, err := decode(r.Header.Get(HeaderSignature), SignatureSize)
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

	message := SigningBytes(v.origin, id, r.Method, r.URL.RequestURI(), ts, nonce, body)
	if !Verify(key, message, sig) {
		return Machine{}, errUnauthorized
	}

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

// PruneIdentities forgets keys registered longer ago than identityTTL.
func (v *Verifier) PruneIdentities(ctx context.Context) error {
	cutoff := v.now().UTC().Add(-identityTTL)
	_, err := Identities.DELETE().WHERE(Identities.RegisteredAt.LT(DateTime(cutoff.Year(), cutoff.Month(), cutoff.Day(), cutoff.Hour(), cutoff.Minute(), cutoff.Second()))).ExecContext(ctx, v.db)
	return err
}

// Lookup returns the authenticated machine, if Middleware ran.
func Lookup(c *gin.Context) (Machine, bool) {
	m, ok := c.Get(contextKey)
	if !ok {
		return Machine{}, false
	}
	return m.(Machine), true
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
