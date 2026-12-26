package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// TestPeekSessionOwner は、有効なセッションの所有者を返し、失効と未知では ErrNotFound を返すことを、2つの保存先で確かめます。
func TestPeekSessionOwner(t *testing.T) {
	ctx := context.Background()
	sqlite, err := NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlite.Close()
	memory := NewMemoryStore()
	old := time.Now().Add(-(MaxSessionAgeSec + 10) * time.Second)
	for name, tc := range map[string]struct {
		s      SessionStore
		expire func()
	}{
		"sqlite": {sqlite, func() { _, _ = sqlite.DB().Exec("UPDATE sessions SET last_seen_at = ?", old.Unix()) }},
		"memory": {memory, func() { memory.sessions["hash"].lastSeenAt = old }},
	} {
		if err := tc.s.CreateSession(ctx, "hash", "owner"); err != nil {
			t.Fatal(err)
		}
		if got, err := tc.s.PeekSessionOwner(ctx, "hash"); err != nil || got != "owner" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if _, err := tc.s.PeekSessionOwner(ctx, "unknown"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s unknown: %v", name, err)
		}
		tc.expire()
		if _, err := tc.s.PeekSessionOwner(ctx, "hash"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s expired: %v", name, err)
		}
	}
}
