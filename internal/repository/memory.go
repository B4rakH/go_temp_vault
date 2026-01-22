package repository

import (
	"context"
	"errors"
	"sync"
	"time"
)

type Memory struct {
	data map[string]memoryItem
	mu   sync.RWMutex
}

type memoryItem struct {
	Value     []byte
	ExpiresAt time.Time
}

// Constructor
func NewMemory() *Memory {
	return &Memory{
		data: make(map[string]memoryItem),
	}
}

func (m *Memory) SaveSecretData(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	byteVal, ok := value.([]byte)
	if !ok {
		return errors.New("veri byte formatında değil")
	}

	m.data[key] = memoryItem{
		Value:     byteVal,
		ExpiresAt: time.Now().Add(ttl),
	}

	return nil
}

func (m *Memory) GetSecretData(ctx context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, exists := m.data[key]

	if !exists {
		return nil, errors.New("veri bulunamadı")
	}

	if time.Now().After(item.ExpiresAt) {
		delete(m.data, key)
		return nil, errors.New("veri bulunamadı (süresi dolmuş)")
	}

	delete(m.data, key)

	return item.Value, nil
}
