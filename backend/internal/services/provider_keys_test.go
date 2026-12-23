package services

import (
	"testing"
)

func TestProviderKeyEncryptDecryptRoundTrip(t *testing.T) {
	svc, err := NewProviderKeyService(nil, "test-secret-123456", map[string]string{"gemini": "server-key"})
	if err != nil {
		t.Fatalf("NewProviderKeyService: %v", err)
	}
	raw := "AIzaSyExampleKeyValue9876"
	enc, err := svc.encrypt(raw)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if enc == raw {
		t.Fatal("encrypted value must not equal plaintext")
	}
	got, err := svc.decrypt(enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if got != raw {
		t.Fatalf("expected %q, got %q", raw, got)
	}
}

func TestMaskKeyHint(t *testing.T) {
	if maskKeyHint("sk_abcdef1234") != "••••1234" {
		t.Fatalf("unexpected mask: %q", maskKeyHint("sk_abcdef1234"))
	}
	if maskKeyHint("ab") != "••••" {
		t.Fatalf("unexpected short mask: %q", maskKeyHint("ab"))
	}
}

func TestIsValidProvider(t *testing.T) {
	if !IsValidProvider("gemini") || !IsValidProvider("fal_ai") || !IsValidProvider("pollinations") || !IsValidProvider("huggingface") {
		t.Fatal("expected supported providers to be valid")
	}
	if IsValidProvider("unknown") {
		t.Fatal("expected unknown provider to be invalid")
	}
}
