package password

import (
	"strings"
	"testing"
)

func TestHashAndVerify(t *testing.T) {
	h := New()
	hash, err := h.Hash(t.Context(), "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Contains(hash, "horse") {
		t.Errorf("unexpected hash format: %s", hash)
	}
	if ok, err := h.Verify(t.Context(), "correct horse battery staple", hash); err != nil || !ok {
		t.Errorf("Verify(right password) = %v, %v", ok, err)
	}
	if ok, err := h.Verify(t.Context(), "correct horse battery stapl", hash); err != nil || ok {
		t.Errorf("Verify(wrong password) = %v, %v", ok, err)
	}
	other, _ := h.Hash(t.Context(), "correct horse battery staple")
	if other == hash {
		t.Error("same password must get a different salt")
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	h := New()
	for _, bad := range []string{
		"",
		"plain",
		"$argon2i$v=19$m=1,t=1,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=x$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=19456,t=2,p=1$!!$aGFzaA",
	} {
		if ok, err := h.Verify(t.Context(), "anything at all here", bad); err == nil || ok {
			t.Errorf("Verify(%q) = %v, %v; want an error", bad, ok, err)
		}
	}
}
