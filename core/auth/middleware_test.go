package auth_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	nethttp "net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"core/auth"
	"core/db"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const origin = "https://extroverted.airstate.dev"

type harness struct {
	now      time.Time
	engine   *gin.Engine
	key      ed25519.PrivateKey
	database *sql.DB
}

func (h *harness) mount(v *auth.Verifier) {
	h.engine = gin.New()
	h.engine.POST("/api/v1/rooms", v.Middleware(), func(c *gin.Context) {
		c.JSON(nethttp.StatusOK, gin.H{"ok": true, "machine": auth.From(c).ID})
	})
}

func (h *harness) restart(t *testing.T) {
	h.mount(auth.NewVerifier(origin, h.database, func() time.Time { return h.now }))
}

func newHarness(t *testing.T) *harness {
	gin.SetMode(gin.TestMode)
	h := &harness{now: time.UnixMilli(1_800_000_000_000)}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	h.key = key
	database, err := db.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	h.database = database
	h.restart(t)
	return h
}

type opts struct {
	origin string
	ts     time.Time
	nonce  []byte
	body   string
	sent   string // body actually sent, if different from the signed one
}

func (h *harness) do(o opts) *httptest.ResponseRecorder {
	if o.origin == "" {
		o.origin = origin
	}
	if o.ts.IsZero() {
		o.ts = h.now
	}
	if o.nonce == nil {
		o.nonce = make([]byte, 16)
		_, _ = rand.Read(o.nonce)
	}
	if o.sent == "" {
		o.sent = o.body
	}
	path := "/api/v1/rooms?x=1"
	ts := uint64(o.ts.UnixMilli())
	sig := ed25519.Sign(h.key, auth.SigningBytes(o.origin, "POST", path, ts, o.nonce, []byte(o.body)))
	req := httptest.NewRequest(nethttp.MethodPost, path, strings.NewReader(o.sent))
	b64 := base64.RawURLEncoding.EncodeToString
	req.Header.Set(auth.HeaderIdentityKey, b64(h.key.Public().(ed25519.PublicKey)))
	req.Header.Set(auth.HeaderTimestamp, strconv.FormatUint(ts, 10))
	req.Header.Set(auth.HeaderNonce, b64(o.nonce))
	req.Header.Set(auth.HeaderSignature, b64(sig))
	rec := httptest.NewRecorder()
	h.engine.ServeHTTP(rec, req)
	return rec
}

func TestValidRequestAuthenticatesAsDerivedMachine(t *testing.T) {
	h := newHarness(t)
	rec := h.do(opts{body: `{"a":1}`})
	require.Equal(t, nethttp.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), auth.MachineID(h.key.Public().(ed25519.PublicKey)))
}

func TestRejections(t *testing.T) {
	cases := map[string]func(h *harness) opts{
		"other origin":  func(h *harness) opts { return opts{origin: "https://evil.example"} },
		"too old":       func(h *harness) opts { return opts{ts: h.now.Add(-auth.MaxSkew - time.Second)} },
		"too far ahead": func(h *harness) opts { return opts{ts: h.now.Add(auth.MaxSkew + time.Second)} },
		"tampered body": func(h *harness) opts { return opts{body: `{"a":1}`, sent: `{"a":2}`} },
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			assert.Equal(t, nethttp.StatusUnauthorized, h.do(build(h)).Code)
		})
	}
}

func TestReplayedNonceIsRejected(t *testing.T) {
	h := newHarness(t)
	nonce := []byte("0123456789abcdef")
	require.Equal(t, nethttp.StatusOK, h.do(opts{nonce: nonce}).Code)
	assert.Equal(t, nethttp.StatusUnauthorized, h.do(opts{nonce: nonce}).Code)
}

func TestReplayIsRejectedByAFreshVerifierOverTheSameDatabase(t *testing.T) {
	h := newHarness(t)
	nonce := []byte("restart-nonce-01")
	require.Equal(t, nethttp.StatusOK, h.do(opts{nonce: nonce}).Code)
	h.restart(t) // what a deploy does: new process, same database
	assert.Equal(t, nethttp.StatusUnauthorized, h.do(opts{nonce: nonce}).Code)
}

func TestMissingHeadersAreRejected(t *testing.T) {
	h := newHarness(t)
	rec := httptest.NewRecorder()
	h.engine.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodPost, "/api/v1/rooms", nil))
	assert.Equal(t, nethttp.StatusUnauthorized, rec.Code)
	assert.JSONEq(t, `{"ok":false,"error":{"code":"unauthorized"}}`, rec.Body.String())
}

func TestOversizedBodyIs413(t *testing.T) {
	h := newHarness(t)
	big := strings.Repeat("x", auth.MaxBody+1)
	assert.Equal(t, nethttp.StatusRequestEntityTooLarge, h.do(opts{body: big}).Code)
}

func TestConcurrentReplayAdmitsExactlyOne(t *testing.T) {
	h := newHarness(t)
	nonce := []byte("concurrent-nonce")
	results := make(chan int, 20)
	for i := 0; i < 20; i++ {
		go func() { results <- h.do(opts{nonce: nonce}).Code }()
	}
	admitted := 0
	for i := 0; i < 20; i++ {
		if <-results == nethttp.StatusOK {
			admitted++
		}
	}
	assert.Equal(t, 1, admitted)
}
