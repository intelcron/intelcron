package secrets

import (
	"bytes"
	"errors"
	"testing"
)

func TestSealOpen(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	box, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("org|shodan|")
	sealed := box.Seal([]byte("pk_live_secret"), aad)
	if bytes.Contains(sealed, []byte("pk_live_secret")) {
		t.Fatal("ciphertext contains the plaintext")
	}
	if again := box.Seal([]byte("pk_live_secret"), aad); bytes.Equal(again, sealed) {
		t.Error("two seals of the same secret must differ (random nonce)")
	}
	plain, err := box.Open(sealed, box.KeyID(), aad)
	if err != nil || string(plain) != "pk_live_secret" {
		t.Fatalf("open: %q %v", plain, err)
	}

	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	other, _ := New(bytes.Repeat([]byte{8}, 32))
	for name, open := range map[string]func() ([]byte, error){
		"tampered":         func() ([]byte, error) { return box.Open(tampered, box.KeyID(), aad) },
		"other row":        func() ([]byte, error) { return box.Open(sealed, box.KeyID(), []byte("org|censys|")) },
		"other master key": func() ([]byte, error) { return other.Open(sealed, box.KeyID(), aad) },
		"wrong key id":     func() ([]byte, error) { return box.Open(sealed, other.KeyID(), aad) },
		"too short":        func() ([]byte, error) { return box.Open(sealed[:5], box.KeyID(), aad) },
	} {
		if _, err := open(); !errors.Is(err, ErrCannotDecrypt) {
			t.Errorf("%s: %v, want ErrCannotDecrypt", name, err)
		}
	}
	if box.KeyID() == other.KeyID() || len(box.KeyID()) != 16 {
		t.Errorf("key ids %q %q", box.KeyID(), other.KeyID())
	}
	if _, err := New([]byte("short")); err == nil {
		t.Error("short master key: want error")
	}
}
