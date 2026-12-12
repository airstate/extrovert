package auth

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"io"
	nethttp "net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jellydator/ttlcache/v3"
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
	boot   time.Time
	now    func() time.Time
	nonces *ttlcache.Cache[string, struct{}]
}

// NewVerifier checks signatures made for origin (the canonical EXTROVERT_PUBLIC_BASE_URL).
// Requests stamped before boot are refused: the nonce cache is in memory and starts empty.
func NewVerifier(origin string, now func() time.Time) *Verifier {
	cache := ttlcache.New(ttlcache.WithTTL[string, struct{}](nonceTTL), ttlcache.WithDisableTouchOnHit[string, struct{}]())
	go cache.Start()
	return &Verifier{origin: origin, boot: now(), now: now, nonces: cache}
}

func (v *Verifier) Close() { v.nonces.Stop() }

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

		machine, err := v.verify(c.Request, body)
		if err != nil {
			abort(c, nethttp.StatusUnauthorized, "unauthorized")
			return
		}
		c.Set(contextKey, machine)
		c.Next()
	}
}

func (v *Verifier) verify(r *nethttp.Request, body []byte) (Machine, error) {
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
	stamped := time.UnixMilli(int64(ts))
	if now := v.now(); stamped.Before(now.Add(-MaxSkew)) || stamped.After(now.Add(MaxSkew)) || stamped.Before(v.boot) {
		return Machine{}, errUnauthorized
	}

	message := SigningBytes(v.origin, r.Method, r.URL.RequestURI(), ts, nonce, body)
	if !ed25519.Verify(key, message, sig) {
		return Machine{}, errUnauthorized
	}

	id := MachineID(key)
	// Checked after the signature, so only the key's owner can burn its own nonces.
	nonceKey := id + ":" + string(nonce)
	if v.nonces.Has(nonceKey) {
		return Machine{}, errUnauthorized
	}
	v.nonces.Set(nonceKey, struct{}{}, ttlcache.DefaultTTL)
	return Machine{ID: id, Key: key}, nil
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
