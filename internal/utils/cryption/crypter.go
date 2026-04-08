package crypter

import (
	"io"

	"github.com/minio/sio"
)

// It processes data in chunks, preventing high memory consumption for large files.
	type StreamCrypter interface {
		EncryptStream(src io.Reader, key []byte) (io.Reader, error)
		DecryptStream(src io.Reader, key []byte) (io.Reader, error)
	}

	type SIOCrypter struct{}

	// EncryptStream takes a plain text stream and returns an encrypted stream.
	func (c *SIOCrypter) EncryptStream(src io.Reader, key []byte) (io.Reader, error) {
		// sio.EncryptReader automatically handles nonce generation and chunking.
		encryptedReader, err := sio.EncryptReader(src, sio.Config{
			Key: key,
		})
		if err != nil {
			return nil, err
		}
		return encryptedReader, nil
	}

	// DecryptStream takes an encrypted stream and returns a plain text stream.
	func (c *SIOCrypter) DecryptStream(src io.Reader, key []byte) (io.Reader, error) {
		decryptedReader, err := sio.DecryptReader(src, sio.Config{
			Key: key,
		})
		if err != nil {
			return nil, err
		}
		return decryptedReader, nil
	}