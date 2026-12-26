package store

import (
	"context"
	"database/sql"
	"sync"
	"time"
)

type memorySession struct {
	ownerID    OwnerID
	createdAt  time.Time
	lastSeenAt time.Time
}

// MemoryStore はテストやDBなし検証用のインメモリ実装です。
type MemoryStore struct {
	mu       sync.RWMutex
	owners   map[OwnerID]time.Time
	sessions map[string]*memorySession // tokenHash -> session
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		owners:   make(map[OwnerID]time.Time),
		sessions: make(map[string]*memorySession),
	}
}

func (s *MemoryStore) GetSessionOwner(ctx context.Context, tokenHash string) (OwnerID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[tokenHash]
	if !ok {
		return "", ErrNotFound
	}

	// 30日（MaxSessionAgeSec）を超過している場合は失効
	if time.Since(sess.lastSeenAt) > 30*24*time.Hour {
		delete(s.sessions, tokenHash)
		return "", ErrNotFound
	}

	sess.lastSeenAt = time.Now()
	return sess.ownerID, nil
}

func (s *MemoryStore) PeekSessionOwner(ctx context.Context, tokenHash string) (OwnerID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[tokenHash]
	if !ok || time.Since(sess.lastSeenAt) > MaxSessionAgeSec*time.Second {
		return "", ErrNotFound
	}
	return sess.ownerID, nil
}

func (s *MemoryStore) CreateSession(ctx context.Context, tokenHash string, ownerID OwnerID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	s.owners[ownerID] = now
	s.sessions[tokenHash] = &memorySession{
		ownerID:    ownerID,
		createdAt:  now,
		lastSeenAt: now,
	}
	return nil
}

func (s *MemoryStore) DeleteSession(ctx context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, tokenHash)
	return nil
}

func (s *MemoryStore) DeleteAllData(ctx context.Context, ownerID OwnerID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.owners, ownerID)
	for hash, sess := range s.sessions {
		if sess.ownerID == ownerID {
			delete(s.sessions, hash)
		}
	}
	return nil
}

func (s *MemoryStore) PurgeExpiredSessions(ctx context.Context, maxAge time.Duration) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	threshold := time.Now().Add(-maxAge)
	var count int64

	// 期限切れのセッションだけを削除（同じ owner の有効なセッションは残す）
	activeOwners := make(map[OwnerID]bool)
	for hash, sess := range s.sessions {
		if sess.lastSeenAt.Before(threshold) {
			delete(s.sessions, hash)
			count++
		} else {
			activeOwners[sess.ownerID] = true
		}
	}

	// 有効なセッションが1件も残っていない owner を削除
	for o := range s.owners {
		if !activeOwners[o] {
			delete(s.owners, o)
		}
	}

	return count, nil
}

func (s *MemoryStore) DB() *sql.DB {
	return nil
}

func (s *MemoryStore) Close() error {
	return nil
}
