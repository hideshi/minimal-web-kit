package test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/internal/federation"
)

const agentCheckVerifier = "verifier-verifier-verifier-verifier-verifier-0001"

// issueTargetToken は、認証基盤Aで、連携先BのMCPを対象にするエージェントのトークンを、保存の処理で発行します。
// 本人は member で作り、Bへの利用許可を持ちます。
func (p *fedPair) issueTargetToken(t *testing.T, cookie *http.Cookie) (token, resource string) {
	t.Helper()
	agent, err := p.store.CreateAgentClient(context.Background(), "Claude", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	return p.issueTargetTokenFor(t, cookie, agent.ID)
}

// issueTargetTokenFor は、issueTargetToken と同じく、決まったエージェント agentID へトークンを発行します。
func (p *fedPair) issueTargetTokenFor(t *testing.T, cookie *http.Cookie, agentID string) (token, resource string) {
	t.Helper()
	ctx := context.Background()
	resource, err := p.store.SetAgentResource(ctx, p.clientID, p.a.origin, true)
	if err != nil {
		t.Fatal(err)
	}
	agent := struct{ ID string }{agentID}
	var account int64
	if err := p.a.db.QueryRow("SELECT account_id FROM auth_sessions WHERE token_hash = ?", federation.Hash(cookie.Value)).Scan(&account); err != nil {
		t.Fatal(err)
	}
	if _, err := p.store.Grant(ctx, agent.ID, account); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(agentCheckVerifier))
	id := federation.Token()
	if err := p.store.NewAgentRequest(ctx, id+"-flow", auth.AgentRequest{ID: id, Client: agent.ID, Redirect: "http://localhost:18767/callback",
		State: "state-state", Challenge: base64.RawURLEncoding.EncodeToString(sum[:]), Resource: resource, Scope: "mcp:read mcp:write",
		Own: p.a.origin + "/mcp"}); err != nil {
		t.Fatal(err)
	}
	code, err := p.store.ApproveAgent(ctx, id, cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	g, err := p.store.ExchangeAgentCode(ctx, agent.ID, code, "http://localhost:18767/callback", agentCheckVerifier, resource)
	if err != nil {
		t.Fatal(err)
	}
	return g.Token, resource
}

// TestFederatedAuth_AgentCheckContract は、認証基盤のエージェントの照会が、資格情報が無ければ401、形が違えば400で、
// 有効なら決まった8項目だけを返し、無効は理由を区別せず `active:false` だけを返し、別の連携先の資格情報・別のリソース・
// Bへの利用許可の取り消しの後は無効で、トークンと sub をログに出さないことを確かめる。
// 不変条件: FEDAUTH-INV-6, FEDAUTH-INV-10
// ユースケース: UC-MCP-6
func TestFederatedAuth_AgentCheckContract(t *testing.T) {
	p := newFedPair(t)
	ctx := context.Background()
	cookie, account := authtest.NewAccountSession(t, p.a.db, "site_admin")
	sub, err := p.store.Grant(ctx, p.clientID, account)
	if err != nil {
		t.Fatal(err)
	}
	token, resource := p.issueTargetToken(t, cookie)
	post := func(user, pass, contentType, body string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, p.a.origin+"/oidc/agent-check", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if user != "" {
			req.SetBasicAuth(user, pass)
		}
		res, err := p.a.client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode == http.StatusOK && res.Header.Get("Cache-Control") == "" {
			t.Error("the answer must not be cached")
		}
		return res.StatusCode, strings.TrimSpace(string(raw))
	}
	body := func(tok, res string) string {
		b, _ := json.Marshal(map[string]string{"token": tok, "resource": res})
		return string(b)
	}
	valid := body(token, resource)
	if status, _ := post("", "", "application/json", valid); status != http.StatusUnauthorized {
		t.Errorf("no credentials: %d", status)
	}
	if status, _ := post(p.clientID, "wrong", "application/json", valid); status != http.StatusUnauthorized {
		t.Errorf("bad secret: %d", status)
	}
	status, answer := post(p.clientID, p.secret, "application/json", valid)
	if status != http.StatusOK {
		t.Fatalf("valid: %d %s", status, answer)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(answer), &got); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"active", "agent_client_id", "client_id", "generation", "iss", "resource", "scope", "sub"}) {
		t.Errorf("fields: %v", keys)
	}
	if got["active"] != true || got["iss"] != p.a.origin || got["client_id"] != p.clientID || got["resource"] != resource || got["sub"] != sub ||
		got["scope"] != "mcp:read mcp:write" || !regexp.MustCompile(`^t\.[0-9.]+\.[0-9a-f]{64}$`).MatchString(got["generation"].(string)) {
		t.Errorf("answer: %v", got)
	}
	for name, b := range map[string]string{
		"duplicate key": `{"token":"x","token":"y","resource":"r"}`,
		"unknown key":   `{"token":"x","resource":"r","extra":1}`,
		"number":        `{"token":1,"resource":"r"}`,
		"missing":       `{"token":"x"}`,
		"too long":      body(strings.Repeat("x", 200), resource),
		"too big":       `{"token":"` + strings.Repeat("x", 5000) + `"}`,
	} {
		if status, _ := post(p.clientID, p.secret, "application/json", b); status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, status)
		}
	}
	if status, _ := post(p.clientID, p.secret, "text/plain", valid); status != http.StatusBadRequest {
		t.Errorf("content type: %d", status)
	}
	// 無効は理由を区別しない
	_, wrongResource := post(p.clientID, p.secret, "application/json", body(token, p.b.origin+"/other"))
	_, unknownToken := post(p.clientID, p.secret, "application/json", body("unknown-token", resource))
	other, otherSecret, err := p.store.CreateClient(ctx, "C", "https://c.example/admin/sso/callback")
	if err != nil {
		t.Fatal(err)
	}
	_, otherClient := post(other.ID, otherSecret, "application/json", valid)
	if err := p.store.Revoke(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	_, revoked := post(p.clientID, p.secret, "application/json", valid)
	for name, a := range map[string]string{"wrong resource": wrongResource, "unknown token": unknownToken, "other client": otherClient, "revoked": revoked} {
		if a != `{"active":false}` {
			t.Errorf("%s: %q", name, a)
		}
	}
	// 確かめられないときは503で、記録には決まった分類だけを残す（要求のIDを戻せない行で起こす）
	if _, err := p.store.Grant(ctx, p.clientID, account); err != nil {
		t.Fatal(err)
	}
	broken, _ := p.issueTargetToken(t, cookie)
	mustExecDB(t, p.a.db, "UPDATE auth_agent_tokens SET request_id = 'not-base64-url-32-bytes' WHERE target_client_id IS NOT NULL")
	if status, _ := post(p.clientID, p.secret, "application/json", body(broken, resource)); status != http.StatusServiceUnavailable {
		t.Errorf("unverifiable: %d", status)
	}
	if !strings.Contains(p.a.logs.String(), `msg="oidc agent check unavailable" stage=verify`) {
		t.Errorf("the unavailable answer was not logged with its stage: %s", p.a.logs.String())
	}
	if strings.Contains(p.a.logs.String(), broken) {
		t.Error("the token leaked into the logs")
	}
	if logs := p.a.logs.String(); strings.Contains(logs, token) || strings.Contains(logs, sub) {
		t.Error("the token or sub leaked into the logs")
	}
}
