package test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/mcp"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/internal/web"
)

// mcpAtB は、連携先BのMCPへ、Bearer のトークンで tools/list を送り、状態を返します。
func (p *fedPair) mcpAtB(t *testing.T, token string) int {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{
		"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": map[string]any{}}}})
	req, _ := http.NewRequest(http.MethodPost, p.b.origin+"/mcp", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	res, err := p.b.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

// callAtB は、連携先BのMCPへ、Bearer のトークンで JSON-RPC を送り、状態と result を返します。
func (p *fedPair) callAtB(t *testing.T, token, method, name string, params map[string]any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest(http.MethodPost, p.b.origin+"/mcp", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if name != "" {
		req.Header.Set("Mcp-Name", name)
	}
	res, err := p.b.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Result map[string]any `json:"result"`
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out.Result
}

var fedCaps = map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28",
	"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}

// TestFederatedMCP_ConfirmationAndRoutes は、連携先BのMCPで、確認の途中で別のトークンに替えても、Bで停止しても実行せず、
// 同じトークンなら実行でき、Bの保護資源の情報が認証基盤Aを示し、接続の管理の経路をどのメソッドでも登録しないことを確かめる。
// 不変条件: FEDAUTH-INV-11, MCP-INV-10
// ユースケース: UC-MCP-6
func TestFederatedMCP_ConfirmationAndRoutes(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := mcp.NewFeature(logger)
	p := newFedPair(t, m, pages.NewFeature(logger))
	ctx := context.Background()
	cookie, account := authtest.NewAccountSession(t, p.a.db, "site_admin")
	if _, err := p.store.Grant(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	br := newFedBrowser(t)
	br.setCookie(p.a.origin, cookie)
	p.login(t, br)
	mustExecDB(t, p.b.db, "INSERT INTO mcp_feature_settings (feature, enabled, updated_at) VALUES ('pages', 1, 1)")

	// 保護資源の情報は、Bの資源とAを示す
	res, body := br.do(http.MethodGet, p.b.origin+"/.well-known/oauth-protected-resource", nil)
	var meta struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &meta) != nil || meta.Resource != p.b.origin+"/mcp" ||
		len(meta.AuthorizationServers) != 1 || meta.AuthorizationServers[0] != p.a.origin {
		t.Errorf("protected resource metadata: %d %s", res.StatusCode, body)
	}
	// 接続の管理の経路は、どのメソッドでも登録しない。Bに渡した機能（管理と認証の口を受け取り済み）を、新しい経路表へ
	// 登録し直して、パターンを直接確かめる（応答の状態の番号に頼らない）
	mux := &web.IsolatedMux{}
	m.RegisterIsolatedRoutes(mux)
	patterns := mux.Patterns()
	if !slices.Contains(patterns, "GET /admin/mcp") {
		t.Fatalf("the settings page is missing: %v", patterns)
	}
	for _, pattern := range patterns {
		if strings.Contains(pattern, "/admin/mcp/clients") {
			t.Errorf("a client management route is registered: %s", pattern)
		}
	}

	args := map[string]any{"slug": "from-agent", "title": "題", "body": "本文"}
	ask := func(token string) string {
		t.Helper()
		code, r := p.callAtB(t, token, "tools/call", "pages_create", map[string]any{"name": "pages_create", "arguments": args, "_meta": fedCaps})
		if code != http.StatusOK || r["resultType"] != "input_required" {
			t.Fatalf("ask: %d %+v", code, r)
		}
		return r["requestState"].(string)
	}
	accept := func(token, state string) int {
		t.Helper()
		code, _ := p.callAtB(t, token, "tools/call", "pages_create", map[string]any{"name": "pages_create", "arguments": args, "_meta": fedCaps,
			"requestState": state, "inputResponses": map[string]any{"confirm": map[string]any{"action": "accept"}}})
		return code
	}
	pagesAtB := func() int { return countRows(t, p.b.db, "SELECT COUNT(*) FROM pages WHERE slug = 'from-agent'") }

	// 確認の途中で、同じエージェントの別のトークン（世代が違う）に替えると実行しない
	agent, err := p.store.CreateAgentClient(ctx, "Claude", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	first, _ := p.issueTargetTokenFor(t, cookie, agent.ID)
	second, _ := p.issueTargetTokenFor(t, cookie, agent.ID)
	state := ask(first)
	if code := accept(second, state); code != http.StatusOK || pagesAtB() != 0 {
		t.Errorf("another token ran the confirmation: %d, %d pages", code, pagesAtB())
	}
	// 確認の途中で、Bで停止すると実行しない
	state = ask(first)
	mustExecDB(t, p.b.db, "UPDATE federated_accounts SET disabled_at = 1")
	if code := accept(first, state); code != http.StatusUnauthorized || pagesAtB() != 0 {
		t.Errorf("ran after stopped at B: %d, %d pages", code, pagesAtB())
	}
	mustExecDB(t, p.b.db, "UPDATE federated_accounts SET disabled_at = NULL")
	// 確認の途中で、Aで利用許可を取り消すと実行しない
	state = ask(first)
	if err := p.store.Revoke(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	if code := accept(first, state); code != http.StatusUnauthorized || pagesAtB() != 0 {
		t.Errorf("ran after revoked at A: %d, %d pages", code, pagesAtB())
	}
	// 同じトークンで確認すれば実行する
	if _, err := p.store.Grant(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	token, _ := p.issueTargetTokenFor(t, cookie, agent.ID)
	if code := accept(token, ask(token)); code != http.StatusOK || pagesAtB() != 1 {
		t.Errorf("the same token: %d, %d pages", code, pagesAtB())
	}
}

// TestFederatedMCP_EndToEnd は、認証基盤Aが出した連携先BのMCPのトークンで、BのMCPが使え、Aでの停止・取り消しと、
// Bでの停止が次の要求から効くことを確かめる。正しい無効は401、Bの資格情報が拒まれる間は503で、どちらも実行しない。
// Bの「MCPの設定」は接続の管理をAへ案内し、管理の経路は無い（404）。
// 不変条件: FEDAUTH-INV-11, AUTH-INV-32, MCP-INV-10
// ユースケース: UC-MCP-6
func TestFederatedMCP_EndToEnd(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := newFedPair(t, mcp.NewFeature(logger), pages.NewFeature(logger)) // 運用のBと同じく、MCPに対応した機能（固定ページ）を持つ
	ctx := context.Background()
	cookie, account := authtest.NewAccountSession(t, p.a.db, "site_admin")
	if _, err := p.store.Grant(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	br := newFedBrowser(t)
	br.setCookie(p.a.origin, cookie)
	token, resource := p.issueTargetToken(t, cookie)
	if resource != p.b.origin+"/mcp" {
		t.Fatalf("resource %q", resource)
	}
	// Bにまだアカウントが無い → 401。一度ログインしてアカウントを作る
	if got := p.mcpAtB(t, token); got != http.StatusUnauthorized {
		t.Errorf("before the first login at B: %d", got)
	}
	p.login(t, br)
	if got := p.mcpAtB(t, token); got != http.StatusOK {
		t.Fatalf("valid token: %d", got)
	}

	// Bの「MCPの設定」は、Aへ案内する。管理の経路は無い
	res, body := br.do(http.MethodGet, p.b.origin+"/admin/mcp", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, p.a.origin+"/admin/mcp") || !strings.Contains(body, resource) || strings.Contains(body, "接続の追加") {
		t.Errorf("settings at B: %d", res.StatusCode)
	}
	// 接続の追加の欄が無いので、通常の管理者認証の「一覧＋追加」ではなく「一覧」の型で確かめる（admin_ui_test.go の見本と同じ検査）
	for _, problem := range checkAdminPage(parseHTML(t, body), kindList) {
		t.Errorf("settings at B: %s", problem)
	}
	for _, path := range []string{"/admin/mcp/clients/x"} {
		if res, _ := br.do(http.MethodGet, p.b.origin+path, nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}

	// Bで停止 → 401。戻せば通る
	mustExecDB(t, p.b.db, "UPDATE federated_accounts SET disabled_at = 1")
	if got := p.mcpAtB(t, token); got != http.StatusUnauthorized {
		t.Errorf("disabled at B: %d", got)
	}
	mustExecDB(t, p.b.db, "UPDATE federated_accounts SET disabled_at = NULL")
	if got := p.mcpAtB(t, token); got != http.StatusOK {
		t.Errorf("enabled again at B: %d", got)
	}

	// AでBの連携を停止 → Bの資格情報が拒まれる間は503。再開しても古いトークンは401
	if err := p.store.SetClientEnabled(ctx, p.clientID, false); err != nil {
		t.Fatal(err)
	}
	if got := p.mcpAtB(t, token); got != http.StatusServiceUnavailable {
		t.Errorf("B disabled at A: %d", got)
	}
	if err := p.store.SetClientEnabled(ctx, p.clientID, true); err != nil {
		t.Fatal(err)
	}
	if got := p.mcpAtB(t, token); got != http.StatusUnauthorized {
		t.Errorf("old token after B enabled again: %d", got)
	}

	// 取り直したトークンは通る。Aで利用許可を取り消すと401、付け直しても古いトークンは401
	fresh, _ := p.issueTargetToken(t, cookie)
	if got := p.mcpAtB(t, fresh); got != http.StatusOK {
		t.Fatalf("fresh token: %d", got)
	}
	if err := p.store.Revoke(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	if got := p.mcpAtB(t, fresh); got != http.StatusUnauthorized {
		t.Errorf("revoked at A: %d", got)
	}
	if _, err := p.store.Grant(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	if got := p.mcpAtB(t, fresh); got != http.StatusUnauthorized {
		t.Errorf("old token after granting again: %d", got)
	}

	// Aで利用者を停止 → 401
	last, _ := p.issueTargetToken(t, cookie)
	mustExecDB(t, p.a.db, "UPDATE auth_accounts SET disabled_at = 1 WHERE id = ?", account)
	if got := p.mcpAtB(t, last); got != http.StatusUnauthorized {
		t.Errorf("disabled at A: %d", got)
	}
	if logs := p.a.logs.String() + p.b.logs.String(); strings.Contains(logs, token) || strings.Contains(logs, last) {
		t.Error("a token leaked into the logs")
	}
}
