package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/scrypt"
)

// TokenType identifies the purpose of a signed stateless token.
type TokenType string

const (
	TokenClient  TokenType = "client"
	TokenRequest TokenType = "request"
	TokenAccess  TokenType = "access"
	TokenRefresh TokenType = "refresh"
)

// SafeEqual performs a constant-time string comparison that tolerates differing lengths.
func SafeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

var (
	derivedKeysMu sync.Mutex
	derivedKeys   = make(map[string][]byte)
)

const scryptSalt = "homebox-mcp oauth signing key v1"

// DeriveKey derives a 32-byte signing key from MCP_AUTH_TOKEN using scrypt
// (N=2^17, r=8, p=1), matching the original TypeScript implementation.
func DeriveKey(secret string) []byte {
	derivedKeysMu.Lock()
	defer derivedKeysMu.Unlock()
	if k, ok := derivedKeys[secret]; ok {
		return k
	}
	k, err := scrypt.Key([]byte(secret), []byte(scryptSalt), 1<<17, 8, 1, 32)
	if err != nil {
		panic("scrypt key derivation failed: " + err.Error())
	}
	derivedKeys[secret] = k
	return k
}

// MAC computes an HMAC-SHA256 base64url digest of value with key.
func MAC(value string, key []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// Sign encodes data with its token type and optional TTL into "<payload>.<mac>".
func Sign(tokenType TokenType, data map[string]any, key []byte, ttlSeconds *int64) string {
	m := make(map[string]any, len(data)+2)
	for k, v := range data {
		m[k] = v
	}
	m["t"] = string(tokenType)
	if ttlSeconds != nil {
		m["exp"] = time.Now().Unix() + *ttlSeconds
	}
	raw, err := json.Marshal(m)
	if err != nil {
		panic("token json marshal failed: " + err.Error())
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + MAC(payload, key)
}

// Verify validates a signed token's MAC, type, and expiration.
func Verify(tokenType TokenType, token string, key []byte) (map[string]any, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, false
	}
	if !SafeEqual(parts[1], MAC(parts[0], key)) {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, false
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, false
	}
	t, _ := data["t"].(string)
	if TokenType(t) != tokenType {
		return nil, false
	}
	if expVal, ok := data["exp"]; ok && expVal != nil {
		expFloat, ok := expVal.(float64)
		if !ok || int64(expFloat) <= time.Now().Unix() {
			return nil, false
		}
	}
	return data, true
}
