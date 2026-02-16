package utils

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
)

func Encrypt(plainText string, key string) (string, error) {

	// Create a new AES cipher block using the 32-byte key
	cipherBlock, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}

	// Wrap the block in GCM mode for both encryption and data integrity
	aesGCM, err := cipher.NewGCM(cipherBlock)
	if err != nil {
		return "", err
	}

	// Create a byte slice for the nonce (randomness) with standard GCM size
	nonce := make([]byte, aesGCM.NonceSize())

	// Fill the nonce with cryptographically secure random bytes
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	// Encrypt data and prepend the nonce to the ciphertext (nonce + ciphertext)
	cipherText := aesGCM.Seal(nonce, nonce, []byte(plainText), nil)

	// Convert the raw bytes to a readable Hex string for storage
	return hex.EncodeToString(cipherText), nil
}

func Decrypt(cipherHex string, key string) (string, error) {
	// Decode the Hex string back to raw bytes
	cipherText, err := hex.DecodeString(cipherHex)
	if err != nil {
		return "", err
	}

	// Create a new AES cipher block using the 32-byte key
	cipherBlock, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}

	// Wrap the block in GCM mode for both encryption and data integrity
	aesGCM, err := cipher.NewGCM(cipherBlock)
	if err != nil {
		return "", err
	}

	nonceSize := aesGCM.NonceSize()
	if len(cipherText) < nonceSize {
		return "", errors.New("ciphertext is too short")
	}

	nonce, realCipherText := cipherText[:nonceSize], cipherText[nonceSize:]

	plainTextBytes, err := aesGCM.Open(nil, nonce, realCipherText, nil)
	if err != nil {
		return "", errors.New("decryption failed, key or data is invalid")
	}

	return string(plainTextBytes), nil

}
