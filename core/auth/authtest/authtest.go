// Package authtest makes hybrid identities and signs requests the way the CLI does, for tests.
package authtest

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	nethttp "net/http"
	"strconv"
	"time"

	"core/auth"
)

type Identity struct {
	ed  ed25519.PrivateKey
	dsa *mldsa.PrivateKey
	// Key is the hybrid public key (Ed25519 ‖ ML-DSA-87).
	Key []byte
	ID  string
}

// FromSeed derives both key pairs from one seed, exactly as the CLI's identityFromSeed does.
func FromSeed(seed []byte) *Identity {
	sub := func(label string) []byte {
		out, err := hkdf.Key(sha256.New, seed, nil, label, 32)
		if err != nil {
			panic(err)
		}
		return out
	}
	ed := ed25519.NewKeyFromSeed(sub("extrovert/v2/ed25519"))
	dsa, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), sub("extrovert/v2/ml-dsa-87"))
	if err != nil {
		panic(err)
	}
	key := append(append([]byte{}, ed.Public().(ed25519.PublicKey)...), dsa.PublicKey().Bytes()...)
	return &Identity{ed: ed, dsa: dsa, Key: key, ID: auth.MachineID(key)}
}

func New() *Identity {
	seed := make([]byte, 32)
	_, _ = rand.Read(seed)
	return FromSeed(seed)
}

// Sign returns the hybrid signature over message.
func (i *Identity) Sign(message []byte) []byte {
	sig, err := i.dsa.Sign(rand.Reader, message, &mldsa.Options{})
	if err != nil {
		panic(err)
	}
	return append(ed25519.Sign(i.ed, message), sig...)
}

var b64 = base64.RawURLEncoding.EncodeToString

// SignRequest sets the auth headers for req with the given body, signed for origin at ts.
func (i *Identity) SignRequest(req *nethttp.Request, origin string, body []byte, ts time.Time, nonce []byte) {
	if nonce == nil {
		nonce = make([]byte, 16)
		_, _ = rand.Read(nonce)
	}
	ms := uint64(ts.UnixMilli())
	sig := i.Sign(auth.SigningBytes(origin, i.ID, req.Method, req.URL.RequestURI(), ms, nonce, body))
	req.Header.Set(auth.HeaderMachineID, i.ID)
	req.Header.Set(auth.HeaderTimestamp, strconv.FormatUint(ms, 10))
	req.Header.Set(auth.HeaderNonce, b64(nonce))
	req.Header.Set(auth.HeaderSignature, b64(sig))
}

// RegisterBody is the JSON body of POST /api/v1/identities for this identity.
func (i *Identity) RegisterBody() []byte {
	return []byte(`{"identityKey":"` + b64(i.Key) + `"}`)
}
