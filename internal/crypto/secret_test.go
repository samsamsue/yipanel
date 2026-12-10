package crypto

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBoxEncryptDecryptAndBackwardsCompat(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), ".secret.key")
	box, err := LoadOrCreateKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateKey failed: %v", err)
	}

	plain := "cf_super_secret_token_12345"
	enc, err := box.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if !strings.HasPrefix(enc, "enc:v1:") || strings.Contains(enc, plain) {
		t.Fatalf("expected encrypted payload, got %q", enc)
	}

	// Reload from disk to ensure persistence works
	box2, err := LoadOrCreateKey(keyPath)
	if err != nil {
		t.Fatalf("reload key failed: %v", err)
	}
	dec, err := box2.Decrypt(enc)
	if err != nil || dec != plain {
		t.Fatalf("Decrypt mismatch: got %q err=%v", dec, err)
	}

	// Legacy plaintext passes through transparently
	if got, err := box2.Decrypt("legacy-plain"); err != nil || got != "legacy-plain" {
		t.Fatalf("expected legacy plaintext passthrough, got %q err=%v", got, err)
	}

	// Tampered ciphertext must fail
	if _, err := box2.Decrypt(enc + "AA"); err == nil {
		t.Fatal("expected tampered ciphertext to fail authentication")
	}
}
