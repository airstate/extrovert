// Package auth verifies signed requests. A machine id is derived from the identity key it
// proves, so the server never stores or trusts a machine-to-key binding.
package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"strings"
)

var lowerBase32 = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// MachineID is 26 base32 characters (130 bits) of sha256("extrovert/v1/id" ‖ identityKey).
func MachineID(identityKey ed25519.PublicKey) string {
	sum := sha256.Sum256(append([]byte("extrovert/v1/id"), identityKey...))
	return lowerBase32.EncodeToString(sum[:])[:26]
}

// Fingerprint is the 80-bit human-comparable form, e.g. ABCD-EFGH-2345-6789.
func Fingerprint(machineID string) string {
	upper := strings.ToUpper(machineID[:16])
	return upper[0:4] + "-" + upper[4:8] + "-" + upper[8:12] + "-" + upper[12:16]
}

// lp is a u16be length prefix; it keeps concatenated fields unambiguous.
func lp(field []byte) []byte {
	out := binary.BigEndian.AppendUint16(nil, uint16(len(field)))
	return append(out, field...)
}

// SigningBytes is the exact message a request signature covers. It must match
// packages/extroverted/src/crypto/identity.ts (pinned by schema/vectors/v1.json).
func SigningBytes(origin, method, pathAndQuery string, timestampMs uint64, nonce, body []byte) []byte {
	bodyHash := sha256.Sum256(body)
	var buf bytes.Buffer
	buf.WriteString("extrovert/v1/http\x00")
	buf.Write(lp([]byte(origin)))
	buf.Write(lp([]byte(strings.ToUpper(method))))
	buf.Write(lp([]byte(pathAndQuery)))
	buf.Write(binary.BigEndian.AppendUint64(nil, timestampMs))
	buf.Write(lp(nonce))
	buf.Write(bodyHash[:])
	return buf.Bytes()
}
