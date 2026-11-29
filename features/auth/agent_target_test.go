package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// TestAgentHTTP_TargetFlow は、連携先BのMCPを対象にする接続を、HTTPの経路（認可要求 → 同意の画面 → 承認 → トークン）で
// 通し、同意の画面が接続先のサイト（Bの名前とオリジン）を出して「このサイトの操作」とは書かず、出たトークンがBの照会で有効で、
// このシステムのMCPでは使えないことを確かめる。このシステムのMCPの同意の画面は今の文のまま。
// 不変条件: AUTH-INV-25, AUTH-INV-31, AUTH-INV-32
func TestAgentHTTP_TargetFlow(t *testing.T) {
	a, b := targetFixture(t)
	h := agentHTTP(t, a)
	consent := func(resource string) (string, *http.Cookie) {
		t.Helper()
		q := url.Values{"client_id": {a.client.ID}, "redirect_uri": {agentRedirect}, "response_type": {"code"}, "scope": {"mcp:write mcp:read"},
			"state": {"state-state"}, "code_challenge": {agentChallenge(agentVerifier)}, "code_challenge_method": {"S256"}, "resource": {resource}}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/agent/authorize?"+q.Encode(), nil))
		var flow *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if c.Name == agentFlowCookie {
				flow = c
			}
		}
		if rec.Code != 200 || flow == nil {
			t.Fatalf("authorize: %d", rec.Code)
		}
		get := httptest.NewRequest(http.MethodGet, "/admin/agent/continue", nil)
		get.AddCookie(a.cookie)
		get.AddCookie(flow)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, get)
		if rec.Code != 200 {
			t.Fatalf("continue: %d", rec.Code)
		}
		return rec.Body.String(), flow
	}
	own, _ := consent(agentResource)
	if !strings.Contains(own, "このサイトの操作を許可します") || strings.Contains(own, "連携先のサイト") {
		t.Errorf("own consent:\n%s", own)
	}
	body, flow := consent(targetResource)
	if !strings.Contains(body, "連携先のサイト「サイトB」（https://b.example）の操作を許可します") || strings.Contains(body, "このサイトの操作を許可します") {
		t.Fatalf("target consent:\n%s", body)
	}
	post := httptest.NewRequest(http.MethodPost, "/admin/agent/approve", strings.NewReader(url.Values{"csrf_token": {hiddenValue(body, "csrf_token")}, "request_id": {hiddenValue(body, "request_id")}, "decision": {"allow"}}.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("Origin", "http://localhost:8080")
	post.Header.Set("Sec-Fetch-Site", "same-origin")
	post.AddCookie(a.cookie)
	post.AddCookie(flow)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, post)
	back, err := url.Parse(strings.TrimPrefix(rec.Header().Get("Refresh"), "0; url="))
	if rec.Code != 200 || err != nil || back.Query().Get("code") == "" {
		t.Fatalf("approve: %d %q", rec.Code, rec.Header().Get("Refresh"))
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "redirect_uri": {agentRedirect}, "code_verifier": {agentVerifier}, "client_id": {a.client.ID}, "resource": {targetResource}}
	tok := httptest.NewRequest(http.MethodPost, "/agent/token", strings.NewReader(form.Encode()))
	tok.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, tok)
	var got struct {
		AccessToken string `json:"access_token"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("token: %d %s", rec.Code, rec.Body.String())
	}
	if _, _, err := a.store.VerifyTargetAgentToken(context.Background(), got.AccessToken, targetResource, b.ID); err != nil {
		t.Errorf("the token must be valid at B: %v", err)
	}
	if _, err := a.auth.VerifyBearer(context.Background(), got.AccessToken, agentResource); err == nil {
		t.Error("a token for B must not work at this system's MCP")
	}
}

// TestAgentHTTP_UnknownResourceKeepsTheFlow は、進行中の要求のCookieを持ったまま許されない resource の要求を送ると、
// 今と同じ400で、進行中の要求が残り、新しい要求は保存されないことを確かめる。
// 不変条件: AUTH-INV-31
func TestAgentHTTP_UnknownResourceKeepsTheFlow(t *testing.T) {
	a, _ := targetFixture(t)
	h := agentHTTP(t, a)
	q := url.Values{"client_id": {a.client.ID}, "redirect_uri": {agentRedirect}, "response_type": {"code"}, "scope": {"mcp:read"},
		"state": {"state-state"}, "code_challenge": {agentChallenge(agentVerifier)}, "code_challenge_method": {"S256"}, "resource": {targetResource}}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/agent/authorize?"+q.Encode(), nil))
	if rec.Code != 200 {
		t.Fatalf("authorize for B: %d", rec.Code)
	}
	var flow *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == agentFlowCookie {
			flow = c
		}
	}
	q.Set("resource", "https://c.example/mcp")
	req := httptest.NewRequest(http.MethodGet, "/admin/agent/authorize?"+q.Encode(), nil)
	req.AddCookie(flow)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Errorf("unknown resource: %d", rec.Code)
	}
	var n int
	if err := a.fx.db.QueryRow("SELECT COUNT(*) FROM auth_agent_requests").Scan(&n); err != nil || n != 1 {
		t.Errorf("requests: %d %v", n, err)
	}
	if _, err := a.store.AgentFlow(context.Background(), flow.Value); err != nil {
		t.Errorf("the flow in progress must stay: %v", err)
	}
}

// targetFixture は、エージェントの経路と、MCPを許した連携先Bを用意します。
func targetFixture(t *testing.T) (*agentFixture, FederationClient) {
	t.Helper()
	a := newAgentFixture(t)
	ctx := context.Background()
	b, _, err := a.store.CreateClient(ctx, "サイトB", "https://b.example/admin/sso/callback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.Grant(ctx, b.ID, a.account); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.SetAgentResource(ctx, b.ID, "http://localhost:8080", true); err != nil {
		t.Fatal(err)
	}
	return a, b
}

const targetResource = "https://b.example/mcp"

func targetOf(t *testing.T, a *agentFixture, requestID string) any {
	t.Helper()
	var v any
	if err := a.fx.db.QueryRow("SELECT target_client_id FROM auth_agent_requests WHERE request_id = ?", requestID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestNewAgentRequest_DecidesResourceInTheSave は、要求の受け付け（resource の判断と、対象の連携先の固定）を保存の
// トランザクションの中で行い、許されない resource では保存せず、同じブラウザの進行中の要求も消さないことを確かめる。
// off の後の保存は断り、off → on の後の保存は新しい要求として受け付ける。上限に近いときの置き換えは今のとおり通る。
// 不変条件: AUTH-INV-31
func TestNewAgentRequest_DecidesResourceInTheSave(t *testing.T) {
	a, b := targetFixture(t)
	ctx := context.Background()
	req := func(id, resource string) AgentRequest {
		return AgentRequest{ID: id, Client: a.client.ID, Redirect: agentRedirect, State: "state-state", Challenge: agentChallenge(agentVerifier),
			Resource: resource, Scope: "mcp:read", Own: agentResource}
	}
	if err := a.store.NewAgentRequest(ctx, "flow-own", req("own", agentResource)); err != nil {
		t.Fatal(err)
	}
	if v := targetOf(t, a, "own"); v != nil {
		t.Errorf("own resource target: %v", v)
	}
	if err := a.store.NewAgentRequest(ctx, "flow-b", req("to-b", targetResource)); err != nil {
		t.Fatal(err)
	}
	if v := targetOf(t, a, "to-b"); v != b.ID {
		t.Errorf("target: %v", v)
	}
	// 許されない resource は保存せず、置き換えるはずの進行中の要求も残す
	bad := req("bad", "https://c.example/mcp")
	bad.Replace = "flow-b"
	if err := a.store.NewAgentRequest(ctx, "flow-bad", bad); !errors.Is(err, ErrAgentResource) {
		t.Fatalf("unknown resource: %v", err)
	}
	if _, err := a.store.AgentFlow(ctx, "flow-b"); err != nil {
		t.Errorf("the flow in progress must stay: %v", err)
	}
	// 停止中の連携先は断る
	if err := a.store.SetClientEnabled(ctx, b.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := a.store.NewAgentRequest(ctx, "flow-x", req("disabled", targetResource)); !errors.Is(err, ErrAgentResource) {
		t.Errorf("disabled client: %v", err)
	}
	if err := a.store.SetClientEnabled(ctx, b.ID, true); err != nil {
		t.Fatal(err)
	}
	// off の後は断り、on の後は受け付ける。off で消した要求は戻らない
	if _, err := a.store.SetAgentResource(ctx, b.ID, "http://localhost:8080", false); err != nil {
		t.Fatal(err)
	}
	if err := a.store.NewAgentRequest(ctx, "flow-y", req("after-off", targetResource)); !errors.Is(err, ErrAgentResource) {
		t.Errorf("after off: %v", err)
	}
	if _, err := a.store.SetAgentResource(ctx, b.ID, "http://localhost:8080", true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.AgentFlow(ctx, "flow-b"); err == nil {
		t.Error("a request removed by off came back after on")
	}
	if err := a.store.NewAgentRequest(ctx, "flow-z", req("after-on", targetResource)); err != nil {
		t.Errorf("after on: %v", err)
	}
	// 上限に近いとき、同じブラウザの要求の置き換えは通る（今のフローを数える前に消す）
	if _, err := a.fx.db.Exec("DELETE FROM auth_agent_requests"); err != nil {
		t.Fatal(err)
	}
	if err := a.store.NewAgentRequest(ctx, "flow-mine", req("mine", agentResource)); err != nil {
		t.Fatal(err)
	}
	for i := range agentMaxRequests - 1 {
		r := req("fill-"+strconv.Itoa(i), agentResource)
		if err := a.store.NewAgentRequest(ctx, "flow-fill-"+strconv.Itoa(i), r); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.NewAgentRequest(ctx, "flow-new", req("new", agentResource)); !errors.Is(err, ErrFederationBusy) {
		t.Fatalf("over the cap: %v", err)
	}
	replace := req("replace", agentResource)
	replace.Replace = "flow-mine"
	if err := a.store.NewAgentRequest(ctx, "flow-replace", replace); err != nil {
		t.Errorf("replacement at the cap: %v", err)
	}
}

// TestSetAgentResource は、連携先のMCPを許す設定が、戻り先と同じオリジン＋/mcp だけを入れ、このシステムのオリジン・
// エージェントの公開クライアント・同じオリジンの別の連携先を拒み、off で NULL に戻して、その連携先を対象にする
// 要求・トークンを同じトランザクションで消すことを確かめる。
// 不変条件: AUTH-INV-31
func TestSetAgentResource(t *testing.T) {
	s, db, client, _, _ := newFederationFixture(t)
	ctx := context.Background()
	const own = "https://a.example"
	got, err := s.SetAgentResource(ctx, client.ID, own, true)
	if err != nil || got != "https://b.example/mcp" {
		t.Fatalf("on: %q %v", got, err)
	}
	// 同じ値で2度 on にしてもよい
	if _, err := s.SetAgentResource(ctx, client.ID, own, true); err != nil {
		t.Errorf("second on: %v", err)
	}
	// 同じオリジンの別の連携先は断る
	other, _, err := s.CreateClient(ctx, "B2", "https://b.example/other/callback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetAgentResource(ctx, other.ID, own, true); !errors.Is(err, ErrFederationInvalid) {
		t.Errorf("same origin: %v", err)
	}
	// このシステムと同じオリジンは断る
	self, _, err := s.CreateClient(ctx, "A", "https://a.example/admin/sso/callback")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []string{own, own + "/", "HTTPS://A.Example:443"} { // 書き方が違っても同じオリジン
		if _, err := s.SetAgentResource(ctx, self.ID, o, true); !errors.Is(err, ErrFederationInvalid) {
			t.Errorf("own origin %q: %v", o, err)
		}
	}
	// このシステムのオリジンが空・オリジンでないときは、比べられないので on にしない（off はできる）
	for _, o := range []string{"", "a.example", "https://a.example/path", "ftp://a.example"} {
		if _, err := s.SetAgentResource(ctx, self.ID, o, true); !errors.Is(err, errOwnOrigin) {
			t.Errorf("own origin %q: %v", o, err)
		}
	}
	if _, err := s.SetAgentResource(ctx, self.ID, "", false); err != nil {
		t.Errorf("off without the own origin: %v", err)
	}
	// エージェントの公開クライアントと、無い連携先は断る
	agent, err := s.CreateAgentClient(ctx, "Claude", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetAgentResource(ctx, agent.ID, own, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("agent client: %v", err)
	}
	if _, err := s.SetAgentResource(ctx, "nope", own, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	// off は NULL に戻し、その連携先を対象にする要求・トークンを消す。ほかの行は残す
	for _, q := range []string{
		"INSERT INTO auth_agent_requests (request_id, flow_hash, client_id, redirect_uri, state, challenge, resource, scope, expires_at, target_client_id) VALUES ('rb', 'f1', '" + agent.ID + "', 'http://localhost/cb', 's', 'c', 'https://b.example/mcp', 'mcp', 9999999999, '" + client.ID + "')",
		"INSERT INTO auth_agent_requests (request_id, flow_hash, client_id, redirect_uri, state, challenge, resource, scope, expires_at) VALUES ('ra', 'f2', '" + agent.ID + "', 'http://localhost/cb', 's', 'c', 'https://a.example/mcp', 'mcp', 9999999999)",
		"INSERT INTO auth_agent_tokens (token_hash, request_id, client_id, sub, resource, scope, account_epoch, client_epoch, grant_epoch, created_at, expires_at, target_client_id, target_client_epoch, target_grant_epoch) VALUES ('tb', 'rb', '" + agent.ID + "', 's', 'https://b.example/mcp', 'mcp', '1', '1', '1', 1, 9999999999, '" + client.ID + "', 1, 1)",
		"INSERT INTO auth_agent_tokens (token_hash, request_id, client_id, sub, resource, scope, account_epoch, client_epoch, grant_epoch, created_at, expires_at) VALUES ('ta', 'ra', '" + agent.ID + "', 's', 'https://a.example/mcp', 'mcp', '1', '1', '1', 1, 9999999999)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SetAgentResource(ctx, client.ID, own, false); err != nil {
		t.Fatal(err)
	}
	var res any
	_ = db.QueryRow("SELECT agent_resource FROM auth_oidc_clients WHERE client_id = ?", client.ID).Scan(&res)
	if res != nil {
		t.Errorf("off must clear: %v", res)
	}
	var reqs, toks int
	_ = db.QueryRow("SELECT COUNT(*) FROM auth_agent_requests").Scan(&reqs)
	_ = db.QueryRow("SELECT COUNT(*) FROM auth_agent_tokens").Scan(&toks)
	if reqs != 1 || toks != 1 {
		t.Errorf("after off: %d requests, %d tokens (want the own ones only)", reqs, toks)
	}
	// off の後は、同じオリジンの別の連携先に on できる
	if _, err := s.SetAgentResource(ctx, other.ID, own, true); err != nil {
		t.Errorf("on after off: %v", err)
	}
}
