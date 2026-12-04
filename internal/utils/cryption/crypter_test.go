package crypter

import (
	"bytes"
	"crypto/rand"
	"io"
	"testing"
)

// newKey returns a random 32-byte key.
func newKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

// encrypt runs plaintext through EncryptStream and returns the ciphertext.
func encrypt(t *testing.T, c *SIOCrypter, plaintext, key []byte) []byte {
	t.Helper()
	enc, err := c.EncryptStream(bytes.NewReader(plaintext), key)
	if err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}
	ciphertext, err := io.ReadAll(enc)
	if err != nil {
		t.Fatalf("reading encrypted stream: %v", err)
	}
	return ciphertext
}

// decrypt runs ciphertext through DecryptStream and returns the plaintext or the error.
func decrypt(c *SIOCrypter, ciphertext, key []byte) ([]byte, error) {
	dec, err := c.DecryptStream(bytes.NewReader(ciphertext), key)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(dec)
}

// The payload spans several 64 KB DARE packages, so package boundaries are covered.
func testPayload(t *testing.T) []byte {
	t.Helper()
	p := make([]byte, 200*1024+123)
	if _, err := rand.Read(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSIOCrypter_RoundTrip(t *testing.T) {
	c := &SIOCrypter{}
	key := newKey(t)

	for name, plaintext := range map[string][]byte{
		"empty":           {},
		"small":           []byte("hello world"),
		"multiple chunks": testPayload(t),
	} {
		t.Run(name, func(t *testing.T) {
			ciphertext := encrypt(t, c, plaintext, key)
			if len(plaintext) > 0 && bytes.Contains(ciphertext, plaintext) {
				t.Fatal("ciphertext contains the plaintext")
			}

			got, err := decrypt(c, ciphertext, key)
			if err != nil {
				t.Fatalf("decrypt: %v", err)
			}
			if !bytes.Equal(got, plaintext) {
				t.Fatalf("round trip mismatch: got %d bytes, want %d", len(got), len(plaintext))
			}
		})
	}
}

func TestSIOCrypter_TamperedCiphertextFails(t *testing.T) {
	c := &SIOCrypter{}
	key := newKey(t)
	ciphertext := encrypt(t, c, testPayload(t), key)

	// Flip one bit in the middle of the second package.
	ciphertext[len(ciphertext)/2] ^= 0x01

	if _, err := decrypt(c, ciphertext, key); err == nil {
		t.Fatal("decrypting tampered ciphertext succeeded, want an authentication error")
	}
}

func TestSIOCrypter_WrongKeyFails(t *testing.T) {
	c := &SIOCrypter{}
	ciphertext := encrypt(t, c, []byte("top secret"), newKey(t))

	if _, err := decrypt(c, ciphertext, newKey(t)); err == nil {
		t.Fatal("decrypting with the wrong key succeeded")
	}
}

func TestSIOCrypter_TruncatedCiphertextFails(t *testing.T) {
	c := &SIOCrypter{}
	key := newKey(t)
	ciphertext := encrypt(t, c, testPayload(t), key)

	// Drop the last package: an attacker must not be able to cut a file short silently.
	truncated := ciphertext[:64*1024+32]

	if _, err := decrypt(c, truncated, key); err == nil {
		t.Fatal("decrypting truncated ciphertext succeeded")
	}
}
