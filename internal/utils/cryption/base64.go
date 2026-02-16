package cryption

import "encoding/base64"

type Base64Crypter struct{}

func (b *Base64Crypter) Encrypt(plainText string, key []byte) (string, error) {
	encryptedBytes, err := encryptCore(plainText, key)
	if err != nil {
		return "", err
	}

	// Base64 String'e çevir
	return base64.StdEncoding.EncodeToString(encryptedBytes), nil
}

func (b *Base64Crypter) Decrypt(cipherText string, key []byte) (string, error) {
	encryptedBytes, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return "", err
	}

	return decryptCore(encryptedBytes, key)
}
