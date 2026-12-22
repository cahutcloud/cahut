package credential

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
)

// macSize is how much of its HMAC-SHA256 the signature of a capability keeps.
const macSize = 16

// SignCapability returns data, the capability that an address carries,
// followed by its signature with key, in base64url. purpose says what the
// capability opens: a key that signs several kinds of them gives each its
// own, so that none passes for another. It is empty only for a key that
// signs a single kind. rest is signed too, and not carried: what the address
// says beside the capability.
func SignCapability(key []byte, purpose string, data []byte, rest string) string {
	return base64.RawURLEncoding.EncodeToString(append(data[:len(data):len(data)], capabilityMAC(key, purpose, data, rest)...))
}

// VerifyCapability returns the size bytes of the capability that s carries,
// when SignCapability made s with the same key, purpose and rest.
func VerifyCapability(key []byte, purpose, s string, size int, rest string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != size+macSize {
		return nil, false
	}
	// The decoder skips the ends of lines and the bits left over at the end:
	// a capability has one writing, and any other is a changed one.
	if base64.RawURLEncoding.EncodeToString(b) != s {
		return nil, false
	}
	if !hmac.Equal(b[size:], capabilityMAC(key, purpose, b[:size], rest)) {
		return nil, false
	}
	return b[:size], true
}

// capabilityMAC signs purpose, which a zero byte ends, then data, whose size
// never changes for a purpose, then rest: no two of them read alike.
func capabilityMAC(key []byte, purpose string, data []byte, rest string) []byte {
	h := hmac.New(sha256.New, key)
	if purpose != "" {
		h.Write([]byte(purpose + "\x00"))
	}
	h.Write(data)
	h.Write([]byte(rest))
	return h.Sum(nil)[:macSize]
}
