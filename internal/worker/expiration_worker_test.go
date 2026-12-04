package worker

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExpiredEventChannel(t *testing.T) {
	tests := []struct {
		db   int
		want string
	}{
		{0, "__keyevent@0__:expired"},
		{3, "__keyevent@3__:expired"},
		{15, "__keyevent@15__:expired"},
	}

	for _, tt := range tests {
		if got := expiredEventChannel(tt.db); got != tt.want {
			t.Errorf("expiredEventChannel(%d) = %q, want %q", tt.db, got, tt.want)
		}
	}
}

func TestRemoveExpiredFile_DeletesSecretFile(t *testing.T) {
	storage := t.TempDir()
	id := "3f1c2b8e-9d4a-4f6b-8c2e-1a2b3c4d5e6f"
	path := filepath.Join(storage, id+".enc")
	if err := os.WriteFile(path, []byte("ciphertext"), 0o600); err != nil {
		t.Fatal(err)
	}

	removeExpiredFile(storage, id)

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, stat err = %v", path, err)
	}
}

// Any key in the Redis DB can expire, not only secret IDs. A payload such as
// "../victim" must never be turned into a path outside the storage directory.
func TestRemoveExpiredFile_IgnoresNonUUIDPayload(t *testing.T) {
	base := t.TempDir()
	storage := filepath.Join(base, "storage")
	if err := os.Mkdir(storage, 0o700); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(base, "victim.enc")
	if err := os.WriteFile(victim, []byte("not ours"), 0o600); err != nil {
		t.Fatal(err)
	}

	removeExpiredFile(storage, "../victim")

	if _, err := os.Stat(victim); err != nil {
		t.Errorf("file outside storage dir was touched: %v", err)
	}
}

// TestExpirationListener_DeletesFileAndStopsOnCancel runs the real listener against
// an in-memory Redis: an expiry event removes the secret's file, and cancelling the
// context stops the goroutine.
func TestExpirationListener_DeletesFileAndStopsOnCancel(t *testing.T) {
	client, mr := setupTestRedis(t)
	storage := t.TempDir()

	id := "7d9c1e2f-3a4b-4c5d-8e6f-0a1b2c3d4e5f"
	path := filepath.Join(storage, id+".enc")
	if err := os.WriteFile(path, []byte("ciphertext"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := StartExpirationListener(ctx, client, storage)

	// The listener is subscribed once StartExpirationListener returns.
	mr.Publish(expiredEventChannel(0), id)

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("expired secret file was not deleted")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not stop after context cancellation")
	}
}
