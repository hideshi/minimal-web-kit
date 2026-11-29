package federatedauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
)

// newAgentTestFeature は、照会を偽の認証基盤へ送る連携先の機能と、MCPのエージェントの口を作ります。
// answer は照会の応答の本文（空なら500）です。
func newAgentTestFeature(t *testing.T, answer *atomic.Value) (*Feature, features.AgentAuth) {
	t.Helper()
	s, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.DB().Exec(migrationSQL); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	u, srv := newTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		body := answer.Load().(string)
		if body == "" {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.ReplaceAll(body, "ISSUER", "https://"+r.Host))
	}, &now)
	_ = srv
	f := &Feature{cfg: Config{Origin: "https://b.example", Issuer: u.issuer, ClientID: "client"}, now: func() time.Time { return now },
		store: &sessionStore{db: s.DB(), issuer: u.issuer, now: func() time.Time { return now }}, upstream: u}
	a, err := f.AgentAuth(features.AgentAuthConfig{Path: "/mcp", Scopes: []features.AgentScope{{Name: "mcp:read"}, {Name: "mcp:write"}}})
	if err != nil {
		t.Fatal(err)
	}
	return f, a
}

func activeAnswer(sub, scope string) string {
	return fmt.Sprintf(`{"active":true,"iss":"ISSUER","client_id":"client","resource":"https://b.example/mcp","sub":%q,"agent_client_id":"agent","scope":%q,"generation":%q}`,
		sub, scope, testGeneration)
}

// TestAgentAuth_VerifyBearer は、連携先のMCPのトークンの確かめが、認証基盤の照会の結果に従い、権限を連携先のアカウントの
// ロールから要求ごとに読み、アカウントが無い・停止中なら無効、照会が確認不能なら無効と区別した誤りを返すことを確かめる。
// 不変条件: FEDAUTH-INV-11
// ユースケース: UC-MCP-6
func TestAgentAuth_VerifyBearer(t *testing.T) {
	var answer atomic.Value
	answer.Store(activeAnswer("sub-1", "mcp:read mcp:write"))
	f, a := newAgentTestFeature(t, &answer)
	ctx := context.Background()
	if a.Resource() != "https://b.example/mcp" || a.Origin() != "https://b.example" || a.ClientsManagedAt() != f.upstream.issuer {
		t.Errorf("resource %q origin %q managed %q", a.Resource(), a.Origin(), a.ClientsManagedAt())
	}
	if got := a.AuthorizationServers(); len(got) != 1 || got[0] != f.upstream.issuer {
		t.Errorf("authorization servers: %v", got)
	}
	// Bにまだアカウントが無い → 無効（401）
	if _, err := a.VerifyBearer(ctx, "tok", a.Resource()); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("no account: %v", err)
	}
	if _, err := f.store.db.Exec("INSERT INTO federated_accounts (issuer, sub, created_at) VALUES (?, 'sub-1', 1)", f.upstream.issuer); err != nil {
		t.Fatal(err)
	}
	p, err := a.VerifyBearer(ctx, "tok", a.Resource())
	if err != nil {
		t.Fatal(err)
	}
	if p.AccountID == 0 || p.Role != features.RoleSiteAdmin || p.Client != "agent" || p.Generation != testGeneration || len(p.Scopes) != 2 {
		t.Errorf("principal: %+v", p)
	}
	// ロールは要求ごとにBのアカウントから読む
	if _, err := f.store.db.Exec("UPDATE federated_accounts SET role = 'admin' WHERE sub = 'sub-1'"); err != nil {
		t.Fatal(err)
	}
	if p, _ := a.VerifyBearer(ctx, "tok", a.Resource()); p.Role != features.RoleAdmin {
		t.Errorf("role after the change: %v", p.Role)
	}
	// 別の認証基盤の同じ sub は別の人
	if _, err := f.store.db.Exec("UPDATE federated_accounts SET issuer = 'https://other.example' WHERE sub = 'sub-1'"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VerifyBearer(ctx, "tok", a.Resource()); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("another issuer's account: %v", err)
	}
	if _, err := f.store.db.Exec("UPDATE federated_accounts SET issuer = ? WHERE sub = 'sub-1'", f.upstream.issuer); err != nil {
		t.Fatal(err)
	}
	// Bで停止 → 無効
	if _, err := f.store.db.Exec("UPDATE federated_accounts SET disabled_at = 1 WHERE sub = 'sub-1'"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.VerifyBearer(ctx, "tok", a.Resource()); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("disabled account: %v", err)
	}
	if _, err := f.store.db.Exec("UPDATE federated_accounts SET disabled_at = NULL WHERE sub = 'sub-1'"); err != nil {
		t.Fatal(err)
	}
	// 認証基盤が無効と答える → 無効
	answer.Store(`{"active":false}`)
	if _, err := a.VerifyBearer(ctx, "tok", a.Resource()); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("inactive: %v", err)
	}
	// 確認不能 → 無効とは別の誤り（MCPは503）
	answer.Store("")
	if _, err := a.VerifyBearer(ctx, "tok", a.Resource()); err == nil || errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("unavailable: %v", err)
	}
	// 別のリソースは確かめない
	if _, err := a.VerifyBearer(ctx, "tok", "https://b.example/other"); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("other resource: %v", err)
	}
	// クライアントの管理は別のシステムで行う
	if _, err := a.AgentClients(ctx); !errors.Is(err, features.ErrAgentManagedElsewhere) {
		t.Errorf("clients: %v", err)
	}
	if _, err := a.AddAgentClient(ctx, "x", "http://localhost/cb", 1); !errors.Is(err, features.ErrAgentManagedElsewhere) {
		t.Errorf("add client: %v", err)
	}
}
