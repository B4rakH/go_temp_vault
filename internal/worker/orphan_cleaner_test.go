package worker

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTestRedis(t *testing.T) (*redis.Client, *miniredis.Miniredis) {
	mr, err := miniredis.Run()
	require.NoError(t, err)

	client := redis.NewClient(&redis.Options{
		Addr: mr.Addr(),
	})

	t.Cleanup(func() {
		_ = client.Close()
		mr.Close()
	})

	return client, mr
}

func TestOrphanCleaner_NonExistentDir(t *testing.T) {
	client, _ := setupTestRedis(t)
	cleaner := NewOrphanCleaner(client, filepath.Join(t.TempDir(), "nonexistent"))

	deleted, err := cleaner.CleanOnce(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 0, deleted)
}

func TestOrphanCleaner_SkipsRecentFiles(t *testing.T) {
	client, _ := setupTestRedis(t)
	tmpDir := t.TempDir()

	// Create a new .enc file without any Redis entry
	recentFile := filepath.Join(tmpDir, uuid.NewString()+".enc")
	err := os.WriteFile(recentFile, []byte("encrypted data"), 0600)
	require.NoError(t, err)

	cleaner := NewOrphanCleaner(client, tmpDir).
		WithMinFileAge(10 * time.Minute)

	deleted, err := cleaner.CleanOnce(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 0, deleted)

	// File must still exist on disk because it's newer than MinFileAge (protects active uploads)
	assert.FileExists(t, recentFile)
}

func TestOrphanCleaner_DeletesOldOrphanFiles(t *testing.T) {
	client, _ := setupTestRedis(t)
	tmpDir := t.TempDir()

	orphanFile := filepath.Join(tmpDir, uuid.NewString()+".enc")
	err := os.WriteFile(orphanFile, []byte("stale encrypted data"), 0600)
	require.NoError(t, err)

	// Set file modification time to 1 hour ago
	pastTime := time.Now().Add(-1 * time.Hour)
	err = os.Chtimes(orphanFile, pastTime, pastTime)
	require.NoError(t, err)

	cleaner := NewOrphanCleaner(client, tmpDir).
		WithMinFileAge(10 * time.Minute)

	deleted, err := cleaner.CleanOnce(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 1, deleted)

	// File must be deleted
	assert.NoFileExists(t, orphanFile)
}

func TestOrphanCleaner_PreservesActiveSecretsInRedis(t *testing.T) {
	client, mr := setupTestRedis(t)
	tmpDir := t.TempDir()

	secretID := uuid.NewString()
	mr.Set(secretID, `{"id":"`+secretID+`"}`)

	activeFile := filepath.Join(tmpDir, secretID+".enc")
	err := os.WriteFile(activeFile, []byte("active secret data"), 0600)
	require.NoError(t, err)

	// Set file mod time to 1 hour ago
	pastTime := time.Now().Add(-1 * time.Hour)
	err = os.Chtimes(activeFile, pastTime, pastTime)
	require.NoError(t, err)

	cleaner := NewOrphanCleaner(client, tmpDir).
		WithMinFileAge(10 * time.Minute)

	deleted, err := cleaner.CleanOnce(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 0, deleted)

	// File must NOT be deleted because it is still active in Redis
	assert.FileExists(t, activeFile)
}

func TestOrphanCleaner_SkipsNonEncNonIDFilesAndDirectories(t *testing.T) {
	client, _ := setupTestRedis(t)
	tmpDir := t.TempDir()

	// Subdirectory
	subDir := filepath.Join(tmpDir, "some-folder")
	err := os.Mkdir(subDir, 0755)
	require.NoError(t, err)

	// .enc file whose name is not a secret ID (not created by this service)
	foreignFile := filepath.Join(tmpDir, "backup-key.enc")
	err = os.WriteFile(foreignFile, []byte("operator data"), 0600)
	require.NoError(t, err)

	// Non-.enc file
	txtFile := filepath.Join(tmpDir, "notes.txt")
	err = os.WriteFile(txtFile, []byte("hello"), 0600)
	require.NoError(t, err)

	pastTime := time.Now().Add(-1 * time.Hour)
	_ = os.Chtimes(txtFile, pastTime, pastTime)
	_ = os.Chtimes(foreignFile, pastTime, pastTime)

	cleaner := NewOrphanCleaner(client, tmpDir).
		WithMinFileAge(10 * time.Minute)

	deleted, err := cleaner.CleanOnce(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 0, deleted)

	assert.FileExists(t, txtFile)
	assert.FileExists(t, foreignFile)
	assert.DirExists(t, subDir)
}

func TestOrphanCleaner_BatchPipelineExecution(t *testing.T) {
	client, mr := setupTestRedis(t)
	tmpDir := t.TempDir()

	pastTime := time.Now().Add(-1 * time.Hour)

	// Create 5 old files, 2 are active in Redis (ids[0], ids[2]), 3 are orphans
	ids := make([]string, 5)
	for i := range ids {
		ids[i] = uuid.NewString()
		path := filepath.Join(tmpDir, ids[i]+".enc")
		err := os.WriteFile(path, []byte("payload"), 0600)
		require.NoError(t, err)
		err = os.Chtimes(path, pastTime, pastTime)
		require.NoError(t, err)
	}

	mr.Set(ids[0], "data")
	mr.Set(ids[2], "data")

	// Use small batch size of 2 to verify multi-batch pipeline chunking
	cleaner := NewOrphanCleaner(client, tmpDir).
		WithMinFileAge(10 * time.Minute).
		WithBatchSize(2)

	deleted, err := cleaner.CleanOnce(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 3, deleted)

	// Active files must remain
	assert.FileExists(t, filepath.Join(tmpDir, ids[0]+".enc"))
	assert.FileExists(t, filepath.Join(tmpDir, ids[2]+".enc"))

	// Orphan files must be removed
	assert.NoFileExists(t, filepath.Join(tmpDir, ids[1]+".enc"))
	assert.NoFileExists(t, filepath.Join(tmpDir, ids[3]+".enc"))
	assert.NoFileExists(t, filepath.Join(tmpDir, ids[4]+".enc"))
}

func TestOrphanCleaner_GracefulShutdown(t *testing.T) {
	client, _ := setupTestRedis(t)
	tmpDir := t.TempDir()

	ctx, cancel := context.WithCancel(context.Background())

	cleaner := NewOrphanCleaner(client, tmpDir).
		WithInterval(50 * time.Millisecond).
		WithMinFileAge(1 * time.Second)

	cleaner.Start(ctx)

	// Let it run briefly
	time.Sleep(70 * time.Millisecond)

	// Cancel context to stop cleanly
	cancel()

	// Wait briefly to confirm no panic / goroutine crash
	time.Sleep(50 * time.Millisecond)
}
