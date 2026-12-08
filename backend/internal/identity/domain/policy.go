package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

// Sign-in rate limits (ADR-0010): failures in a sliding window, per account and per client address.
const (
	SignInWindow           = 15 * time.Minute
	MaxSignInFailuresEmail = 5
	MaxSignInFailuresIP    = 50
)

// SignInFailures summarizes recent failed sign-ins for one email address and one client address.
type SignInFailures struct {
	ByEmail       int
	ByIP          int
	OldestByEmail time.Time
	OldestByIP    time.Time
}

// SignInAllowed decides whether a sign-in may be attempted now, and otherwise how long to wait.
func SignInAllowed(f SignInFailures, now time.Time) (bool, time.Duration) {
	emailBlocked := f.ByEmail >= MaxSignInFailuresEmail
	ipBlocked := f.ByIP >= MaxSignInFailuresIP
	if !emailBlocked && !ipBlocked {
		return true, 0
	}
	var wait time.Duration
	if emailBlocked {
		wait = max(wait, f.OldestByEmail.Add(SignInWindow).Sub(now))
	}
	if ipBlocked {
		wait = max(wait, f.OldestByIP.Add(SignInWindow).Sub(now))
	}
	return false, max(wait, time.Second) // at least a second, also when the oldest failure just left the window
}

// SessionState is what is stored about a session.
type SessionState struct {
	LastSeenAt time.Time
	ExpiresAt  time.Time
	UserActive bool
}

// SessionValid applies the idle timeout, the absolute lifetime and the user's active flag.
func SessionValid(s SessionState, now time.Time) bool {
	return s.UserActive && now.Before(s.ExpiresAt) && now.Sub(s.LastSeenAt) < SessionIdleTimeout
}

// NewToken returns a random 256-bit token (URL-safe text) and its SHA-256 hash, which is all that is
// stored (ADR-0010).
func NewToken() (token string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand never returns an error (Go 1.24+)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token)
}

// HashToken returns the stored form of a token.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
