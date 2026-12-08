// Package secrets encrypts small secrets (platform API keys) for storage: AES-256-GCM with the master key
// from INTELCRON_SECRET_KEY (ADR-0010). Plumbing only: callers decide what to encrypt and with which
// associated data.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

// ErrCannotDecrypt means the ciphertext was made with another master key, was changed, or belongs to
// other associated data (e.g. was copied to another row).
var ErrCannotDecrypt = errors.New("cannot decrypt the stored secret")

// Box seals and opens secrets with one master key.
type Box struct {
	aead cipher.AEAD
	id   string
}

// New returns a Box for a 32-byte master key.
func New(masterKey []byte) (*Box, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key: %d bytes, want 32", len(masterKey))
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	sum := sha256.Sum256(masterKey)
	return &Box{aead: aead, id: hex.EncodeToString(sum[:8])}, nil
}

// KeyID identifies the master key (a hash prefix, not the key); stored with each ciphertext so the key
// can be rotated later.
func (b *Box) KeyID() string { return b.id }

// Seal encrypts plaintext, bound to associatedData: nonce || ciphertext+tag.
func (b *Box) Seal(plaintext, associatedData []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	_, _ = rand.Read(nonce) // crypto/rand never returns an error (Go 1.24+)
	return b.aead.Seal(nonce, nonce, plaintext, associatedData)
}

// Open decrypts what Seal returned for the same master key (keyID) and associated data.
func (b *Box) Open(sealed []byte, keyID string, associatedData []byte) ([]byte, error) {
	if keyID != b.id || len(sealed) < b.aead.NonceSize()+b.aead.Overhead() {
		return nil, ErrCannotDecrypt
	}
	n := b.aead.NonceSize()
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], associatedData)
	if err != nil {
		return nil, ErrCannotDecrypt
	}
	return plain, nil
}
