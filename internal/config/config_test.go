package config

import (
	"bytes"
	"strings"
	"testing"
)

// validHexKey is 32 bytes encoded as 64 hex characters (test value only).
const validHexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

// setBaseEnv sets every variable Load reads, so the test does not depend on the
// developer's environment or on a .env file.
func setBaseEnv(t *testing.T, masterKey string) {
	t.Helper()
	t.Setenv("PORT", "8080")
	t.Setenv("REDIS_URL", "localhost:6379")
	t.Setenv("REDIS_PASSWORD", "")
	t.Setenv("REDIS_DB", "0")
	t.Setenv("STORAGE_PATH", t.TempDir())
	t.Setenv("MASTER_KEY", masterKey)
}

func TestLoad_HexMasterKeyIsDecoded(t *testing.T) {
	setBaseEnv(t, validHexKey)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	want := []byte{
		0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
	}
	if !bytes.Equal(cfg.MasterKey, want) {
		t.Errorf("MasterKey = %x, want %x", cfg.MasterKey, want)
	}
}

func TestLoad_InvalidMasterKeyIsRejected(t *testing.T) {
	tests := map[string]string{
		"empty":                     "",
		"typed 32-character string": "change_this_to_a_32_byte_key!!!!",
		"too short (31 bytes)":      validHexKey[:62],
		"too long (33 bytes)":       validHexKey + "20",
		"odd length":                validHexKey[:63],
		"not hex":                   strings.Repeat("zz", 32),
	}

	for name, key := range tests {
		t.Run(name, func(t *testing.T) {
			setBaseEnv(t, key)

			_, err := Load()
			if err == nil {
				t.Fatal("Load() accepted an invalid MASTER_KEY")
			}
			if !strings.Contains(err.Error(), "MASTER_KEY") {
				t.Errorf("error should mention MASTER_KEY, got: %v", err)
			}
			if key != "" && strings.Contains(err.Error(), key) {
				t.Errorf("error message must never contain the key, got: %v", err)
			}
		})
	}
}
