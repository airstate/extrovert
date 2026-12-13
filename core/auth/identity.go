// Package auth verifies signed requests. A machine id is derived from the identity key it
// proves, so a stored key can only ever belong to the id it hashes to.
//
// Identity keys and signatures are hybrid post-quantum: Ed25519 ‖ ML-DSA-87. A signature is
// valid only if both halves verify, so it holds while either scheme does.
package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"strings"
)

const (
	mldsaPublicSize = 2592
	mldsaSigSize    = 4627
	// IdentityKeySize is an Ed25519 public key followed by an ML-DSA-87 public key.
	IdentityKeySize = ed25519.PublicKeySize + mldsaPublicSize
	// SignatureSize is an Ed25519 signature followed by an ML-DSA-87 signature.
	SignatureSize = ed25519.SignatureSize + mldsaSigSize
)

var lowerBase32 = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// MachineID is 26 base32 characters (130 bits) of sha256("extrovert/v2/id" ‖ identityKey).
func MachineID(identityKey []byte) string {
	sum := sha256.Sum256(append([]byte("extrovert/v2/id"), identityKey...))
	return lowerBase32.EncodeToString(sum[:])[:26]
}

// Fingerprint is the 100-bit human-comparable form, e.g. ABCD-EFGH-2345-6789-WXYZ.
func Fingerprint(machineID string) string {
	upper := strings.ToUpper(machineID[:20])
	return upper[0:4] + "-" + upper[4:8] + "-" + upper[8:12] + "-" + upper[12:16] + "-" + upper[16:20]
}

// Verify checks a hybrid signature; both halves must hold.
func Verify(identityKey, message, signature []byte) bool {
	if len(identityKey) != IdentityKeySize || len(signature) != SignatureSize {
		return false
	}
	if !ed25519.Verify(identityKey[:ed25519.PublicKeySize], message, signature[:ed25519.SignatureSize]) {
		return false
	}
	pk, err := mldsa.NewPublicKey(mldsa.MLDSA87(), identityKey[ed25519.PublicKeySize:])
	if err != nil {
		return false
	}
	return mldsa.Verify(pk, message, signature[ed25519.SignatureSize:], nil) == nil
}

// lp is a u16be length prefix; it keeps concatenated fields unambiguous.
func lp(field []byte) []byte {
	out := binary.BigEndian.AppendUint16(nil, uint16(len(field)))
	return append(out, field...)
}

// SigningBytes is the exact message a request signature covers. It must match
// packages/extroverted/src/crypto/identity.ts (pinned by schema/vectors/v2.json).
func SigningBytes(origin, machineID, method, pathAndQuery string, timestampMs uint64, nonce, body []byte) []byte {
	bodyHash := sha256.Sum256(body)
	var buf bytes.Buffer
	buf.WriteString("extrovert/v2/http\x00")
	buf.Write(lp([]byte(origin)))
	buf.Write(lp([]byte(machineID)))
	buf.Write(lp([]byte(strings.ToUpper(method))))
	buf.Write(lp([]byte(pathAndQuery)))
	buf.Write(binary.BigEndian.AppendUint64(nil, timestampMs))
	buf.Write(lp(nonce))
	buf.Write(bodyHash[:])
	return buf.Bytes()
}
