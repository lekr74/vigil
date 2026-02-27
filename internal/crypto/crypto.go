package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const prefix = "enc:"

// Encrypt encrypts plaintext using AES-256-GCM with the given hex-encoded key.
// Returns "enc:" + base64(nonce + ciphertext).
func Encrypt(plaintext, hexKey string) (string, error) {
	key, err := hex.DecodeString(hexKey)
	if err != nil || len(key) != 32 {
		return "", fmt.Errorf("crypto: key must be 64 hex chars (32 bytes)")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("crypto: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("crypto: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypto: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt decrypts a value produced by Encrypt.
func Decrypt(encoded, hexKey string) (string, error) {
	if !strings.HasPrefix(encoded, prefix) {
		return "", fmt.Errorf("crypto: missing enc: prefix")
	}

	key, err := hex.DecodeString(hexKey)
	if err != nil || len(key) != 32 {
		return "", fmt.Errorf("crypto: key must be 64 hex chars (32 bytes)")
	}

	data, err := base64.StdEncoding.DecodeString(encoded[len(prefix):])
	if err != nil {
		return "", fmt.Errorf("crypto: invalid base64: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("crypto: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("crypto: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", fmt.Errorf("crypto: ciphertext too short")
	}

	plaintext, err := gcm.Open(nil, data[:nonceSize], data[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("crypto: decrypt failed: %w", err)
	}

	return string(plaintext), nil
}

// IsEncrypted reports whether the value has the "enc:" prefix.
func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, prefix)
}

// EncryptIfKey encrypts the value if a key is provided, otherwise returns as-is.
func EncryptIfKey(plaintext, hexKey string) (string, error) {
	if hexKey == "" || plaintext == "" {
		return plaintext, nil
	}
	return Encrypt(plaintext, hexKey)
}

// DecryptIfNeeded decrypts the value if it has the enc: prefix and a key is provided.
// Returns plaintext as-is if not encrypted (supports migration).
func DecryptIfNeeded(value, hexKey string) (string, error) {
	if !IsEncrypted(value) {
		return value, nil
	}
	if hexKey == "" {
		return "", fmt.Errorf("crypto: encrypted value found but no encryption_key configured")
	}
	return Decrypt(value, hexKey)
}

// MaskSensitiveJSON replaces values of sensitive keys in a JSON config string with "***".
func MaskSensitiveJSON(configJSON string) string {
	if configJSON == "" {
		return configJSON
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(configJSON), &obj); err != nil {
		return configJSON
	}

	for k, v := range obj {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "token") ||
			strings.Contains(lower, "password") ||
			strings.Contains(lower, "secret") ||
			strings.Contains(lower, "auth") {
			if _, ok := v.(string); ok {
				obj[k] = "***"
			}
		}
	}

	masked, err := json.Marshal(obj)
	if err != nil {
		return configJSON
	}
	return string(masked)
}
