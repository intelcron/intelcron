// Package password hashes passwords with Argon2id (ADR-0010) in the PHC string format:
// $argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>.
package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// OWASP Password Storage Cheat Sheet minimum for Argon2id: 19 MiB, 2 iterations, 1 lane.
const (
	memoryKiB  = 19 * 1024
	iterations = 2
	lanes      = 1
	saltLen    = 16
	keyLen     = 32
)

// Hasher hashes and verifies passwords. Each hash uses ~19 MiB, so at most maxConcurrent run at once
// (backend rules: bound memory explicitly).
type Hasher struct{ slots chan struct{} }

const maxConcurrent = 4

// New returns a Hasher.
func New() *Hasher { return &Hasher{slots: make(chan struct{}, maxConcurrent)} }

var b64 = base64.RawStdEncoding

// Hash returns the PHC string for password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltLen)
	_, _ = rand.Read(salt) // crypto/rand never returns an error (Go 1.24+)
	key, err := h.derive(ctx, password, salt, memoryKiB, iterations, lanes, keyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		memoryKiB,
		iterations,
		lanes,
		b64.EncodeToString(salt),
		b64.EncodeToString(key),
	), nil
}

// Verify reports whether password matches the PHC string (in constant time).
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("unsupported password hash format")
	}
	var version int
	var memory, iters uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iters, &threads); err != nil {
		return false, errors.New("invalid argon2 parameters")
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, errors.New("invalid salt")
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errors.New("invalid hash")
	}
	got, err := h.derive(
		ctx,
		password,
		salt,
		memory,
		iters,
		threads,
		uint32(len(want)), //nolint:gosec // G115: length of a decoded 32-byte hash
	)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

func (h *Hasher) derive(
	ctx context.Context,
	password string,
	salt []byte,
	memory, iters uint32,
	threads uint8,
	length uint32,
) ([]byte, error) {
	select {
	case h.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-h.slots }()
	return argon2.IDKey([]byte(password), salt, iters, memory, threads, length), nil
}
