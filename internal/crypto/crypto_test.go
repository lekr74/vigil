package crypto

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func testKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(key)
}

func TestEncryptDecrypt(t *testing.T) {
	key := testKey(t)
	plaintext := `{"url":"https://example.com","api_token":"secret123"}`

	encrypted, err := Encrypt(plaintext, key)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	if !IsEncrypted(encrypted) {
		t.Errorf("encrypted value should have enc: prefix, got %q", encrypted[:10])
	}

	decrypted, err := Decrypt(encrypted, key)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}

	if decrypted != plaintext {
		t.Errorf("got %q, want %q", decrypted, plaintext)
	}
}

func TestDecryptPlaintext(t *testing.T) {
	key := testKey(t)
	_, err := Decrypt("not-encrypted", key)
	if err == nil {
		t.Error("expected error for non-encrypted value")
	}
}

func TestEncryptBadKey(t *testing.T) {
	_, err := Encrypt("test", "short")
	if err == nil {
		t.Error("expected error for bad key")
	}
}

func TestDecryptWrongKey(t *testing.T) {
	key1 := testKey(t)
	key2 := testKey(t)

	encrypted, err := Encrypt("secret", key1)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Decrypt(encrypted, key2)
	if err == nil {
		t.Error("expected error for wrong key")
	}
}

func TestIsEncrypted(t *testing.T) {
	if IsEncrypted("plain text") {
		t.Error("plain text should not be encrypted")
	}
	if !IsEncrypted("enc:abc123") {
		t.Error("enc: prefix should be detected")
	}
}
