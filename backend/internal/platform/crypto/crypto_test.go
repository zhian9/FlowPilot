package crypto

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func testKey(fill byte) []byte {
	return bytes.Repeat([]byte{fill}, KeySize)
}

func TestNewRejectsWrongKeySize(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 16, 31, 33, 64} {
		if _, err := New(make([]byte, size)); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("New(%d bytes) error = %v, want ErrInvalidKey", size, err)
		}
	}
}

func TestNewFromBase64(t *testing.T) {
	t.Parallel()
	encoded := base64.StdEncoding.EncodeToString(testKey(1))

	c, err := NewFromBase64(encoded)
	if err != nil {
		t.Fatalf("NewFromBase64(valid) error = %v", err)
	}
	if c == nil {
		t.Fatal("NewFromBase64(valid) = nil")
	}
	if _, err := NewFromBase64(strings.TrimRight(encoded, "=")); err != nil {
		t.Errorf("NewFromBase64(unpadded) error = %v", err)
	}
	if _, err := NewFromBase64("not base64!!"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("NewFromBase64(invalid) error = %v, want ErrInvalidKey", err)
	}
	if _, err := NewFromBase64(base64.StdEncoding.EncodeToString(testKey(1)[:16])); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("NewFromBase64(short) error = %v, want ErrInvalidKey", err)
	}
}

func TestCipherEncryptDecrypt(t *testing.T) {
	t.Parallel()
	c, err := New(testKey(42))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tests := []struct {
		name      string
		plaintext string
	}{
		{name: "empty", plaintext: ""},
		{name: "api key", plaintext: "sk-1234567890abcdef"},
		{name: "unicode", plaintext: "中文密钥🔐"},
		{name: "json", plaintext: `{"apiKey":"sk-abc","nested":{"x":1}}`},
		{name: "large", plaintext: strings.Repeat("a", 64*1024)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			encrypted, err := c.Encrypt(tt.plaintext)
			if err != nil {
				t.Fatalf("Encrypt() error = %v", err)
			}
			if tt.plaintext != "" && strings.Contains(encrypted, tt.plaintext) {
				t.Fatalf("ciphertext %q contains plaintext", encrypted)
			}
			decrypted, err := c.Decrypt(encrypted)
			if err != nil {
				t.Fatalf("Decrypt() error = %v", err)
			}
			if decrypted != tt.plaintext {
				t.Errorf("Decrypt() = %q, want %q", decrypted, tt.plaintext)
			}
		})
	}
}

func TestCipherUsesFreshNonce(t *testing.T) {
	t.Parallel()
	c, err := New(testKey(7))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	first, err := c.Encrypt("same secret")
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	second, err := c.Encrypt("same secret")
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	if first == second {
		t.Fatal("two encryptions of the same plaintext produced identical ciphertext")
	}
}

func TestCipherDecryptRejectsTampering(t *testing.T) {
	t.Parallel()
	c, err := New(testKey(9))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	encrypted, err := c.Encrypt("sk-secret")
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		t.Fatalf("DecodeString() error = %v", err)
	}

	tests := []struct {
		name string
		pos  int
	}{
		{name: "first nonce byte", pos: 0},
		{name: "last nonce byte", pos: 11},
		{name: "first ciphertext byte", pos: 12},
		{name: "last tag byte", pos: len(raw) - 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tampered := bytes.Clone(raw)
			tampered[tt.pos] ^= 0xff
			_, err := c.Decrypt(base64.StdEncoding.EncodeToString(tampered))
			if !errors.Is(err, ErrInvalidCiphertext) {
				t.Errorf("Decrypt(tampered) error = %v, want ErrInvalidCiphertext", err)
			}
		})
	}
}

func TestCipherDecryptWrongKey(t *testing.T) {
	t.Parallel()
	enc, err := New(testKey(1))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	dec, err := New(testKey(2))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	encrypted, err := enc.Encrypt("sk-secret")
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	if _, err := dec.Decrypt(encrypted); !errors.Is(err, ErrInvalidCiphertext) {
		t.Errorf("Decrypt(wrong key) error = %v, want ErrInvalidCiphertext", err)
	}
}

func TestCipherDecryptMalformed(t *testing.T) {
	t.Parallel()
	c, err := New(testKey(3))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	tests := []string{
		"",
		"not base64!!",
		base64.StdEncoding.EncodeToString([]byte("short")),
		base64.StdEncoding.EncodeToString(make([]byte, 12+16-1)),
	}
	for _, input := range tests {
		if _, err := c.Decrypt(input); !errors.Is(err, ErrInvalidCiphertext) {
			t.Errorf("Decrypt(%q) error = %v, want ErrInvalidCiphertext", input, err)
		}
	}
}
