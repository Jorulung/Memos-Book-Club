package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
)

// Crypto derives keys from SECRET_KEY using HKDF-SHA256 with distinct info
// strings. The raw env value is never used as a cipher key directly.
type Crypto struct {
	sessionKey []byte
	tokenKey   []byte
}

func NewCrypto(secretKey []byte) (*Crypto, error) {
	if len(secretKey) < 32 {
		return nil, errors.New("SECRET_KEY must be at least 32 bytes")
	}
	sk, err := hkdf.Key(sha256.New, secretKey, nil, "session-v1", 32)
	if err != nil {
		return nil, fmt.Errorf("derive session key: %w", err)
	}
	tk, err := hkdf.Key(sha256.New, secretKey, nil, "token-v1", 32)
	if err != nil {
		return nil, fmt.Errorf("derive token key: %w", err)
	}
	return &Crypto{sessionKey: sk, tokenKey: tk}, nil
}

// EncryptToken seals plaintext with AES-256-GCM. A fresh random 12-byte nonce
// is generated per call. The AAD binds the ciphertext to the user.
// Output layout: nonce || ciphertext || tag (tag is part of ciphertext from GCM).
func (c *Crypto) EncryptToken(plaintext []byte, userID int64) ([]byte, error) {
	block, err := aes.NewCipher(c.tokenKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aad := userAAD(userID)
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

// DecryptToken reverses EncryptToken. It returns an error if the ciphertext
// is tampered with or was encrypted for a different user.
func (c *Crypto) DecryptToken(ct []byte, userID int64) ([]byte, error) {
	block, err := aes.NewCipher(c.tokenKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(ct) < ns+gcm.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	nonce, ctBody := ct[:ns], ct[ns:]
	return gcm.Open(nil, nonce, ctBody, userAAD(userID))
}

func userAAD(userID int64) []byte {
	return []byte(fmt.Sprintf("user:%d", userID))
}

// CSRFToken derives the per-session CSRF token. It is keyed, so the page never
// carries the session hash that is stored in the database.
func (c *Crypto) CSRFToken(sessionHash string) string {
	m := hmac.New(sha256.New, c.sessionKey)
	m.Write([]byte("csrf:" + sessionHash))
	return hex.EncodeToString(m.Sum(nil))
}

// NewSessionToken returns a 32-byte random token (base64url) and its SHA-256
// hex digest. The digest is what gets stored in the DB; the raw token goes
// into the cookie.
func NewSessionToken() (raw, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	hash = HashSessionToken(raw)
	return raw, hash, nil
}

// HashSessionToken returns the SHA-256 hex digest of a raw session token.
func HashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
