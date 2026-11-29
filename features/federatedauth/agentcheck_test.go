package federatedauth

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var testScopes = []string{"mcp:read", "mcp:write"}

const testGeneration = "t.1.2.3.4.5.0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// エージェントの照会の結果は、決まった8項目の有効、正しい形式の無効、それ以外の確認不能に分かれ、
// iss・client_id・resource は既知の値と比べること。
//
// 不変条件: FEDAUTH-INV-7, FEDAUTH-INV-11
func TestUpstreamAgentCheck_Table(t *testing.T) {
	var issuer string
	const resource = "https://b.example/mcp"
	active := func() string {
		return fmt.Sprintf(`{"active":true,"iss":%q,"client_id":"client","resource":%q,"sub":"sub-1","agent_client_id":"agent_A-1","scope":"mcp:read mcp:write","generation":%q}`,
			issuer, resource, testGeneration)
	}
	repl := func(old, new string) func() string {
		return func() string { return strings.Replace(active(), old, new, 1) }
	}
	cases := []struct {
		name   string
		status int
		ctype  string
		body   func() string
		want   checkResult
	}{
		{"active", 200, "application/json", active, checkActive},
		{"inactive", 200, "application/json", func() string { return `{"active":false}` }, checkInactive},
		{"inactive with extras", 200, "application/json", func() string { return `{"active":false,"sub":"x"}` }, checkUnavailable},
		{"other issuer", 200, "application/json", func() string { return strings.Replace(active(), issuer, "https://x.example", 1) }, checkUnavailable},
		{"other client", 200, "application/json", repl(`"client_id":"client"`, `"client_id":"x"`), checkUnavailable},
		{"other resource", 200, "application/json", repl(resource, "https://b.example/other"), checkUnavailable},
		{"empty sub", 200, "application/json", repl(`"sub":"sub-1"`, `"sub":""`), checkUnavailable},
		{"control in sub", 200, "application/json", repl(`"sub":"sub-1"`, `"sub":"a\u0001b"`), checkUnavailable},
		{"long sub", 200, "application/json", repl(`"sub":"sub-1"`, `"sub":"`+strings.Repeat("s", 129)+`"`), checkUnavailable},
		{"bad agent id", 200, "application/json", repl(`"agent_client_id":"agent_A-1"`, `"agent_client_id":"a b"`), checkUnavailable},
		{"unknown scope", 200, "application/json", repl(`"scope":"mcp:read mcp:write"`, `"scope":"mcp:read openid"`), checkUnavailable},
		{"repeated scope", 200, "application/json", repl(`"scope":"mcp:read mcp:write"`, `"scope":"mcp:read mcp:read"`), checkUnavailable},
		{"empty scope", 200, "application/json", repl(`"scope":"mcp:read mcp:write"`, `"scope":""`), checkUnavailable},
		{"generation with underscore", 200, "application/json", repl(testGeneration, "t.1_2"), checkUnavailable},
		{"long generation", 200, "application/json", repl(testGeneration, strings.Repeat("1", 257)), checkUnavailable},
		{"missing field", 200, "application/json", repl(`,"generation":"`+testGeneration+`"`, ``), checkUnavailable},
		{"null field", 200, "application/json", repl(`"scope":"mcp:read mcp:write"`, `"scope":null`), checkUnavailable},
		{"extra field", 200, "application/json", repl(`"active":true`, `"active":true,"role":"admin"`), checkUnavailable},
		{"duplicate key", 200, "application/json", repl(`"active":true`, `"active":true,"active":true`), checkUnavailable},
		{"upper-case key", 200, "application/json", repl(`"sub":"sub-1"`, `"SUB":"sub-1"`), checkUnavailable},
		{"number type", 200, "application/json", repl(`"sub":"sub-1"`, `"sub":1`), checkUnavailable},
		{"not json type", 200, "text/html", active, checkUnavailable},
		{"401", 401, "application/json", func() string { return `{"error":"invalid_client"}` }, checkUnavailable},
		{"404", 404, "text/plain", func() string { return "not found" }, checkUnavailable},
		{"500", 500, "application/json", func() string { return `{"active":false}` }, checkUnavailable},
		{"too large", 200, "application/json", func() string { return strings.Repeat(" ", 9000) + `{"active":false}` }, checkUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			now := time.Now()
			u, srv := newTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
				id, secret, _ := r.BasicAuth()
				if id != "client" || secret != "secret" || r.URL.Path != "/oidc/agent-check" {
					t.Errorf("request %q %q %q", id, secret, r.URL.Path)
				}
				w.Header().Set("Content-Type", c.ctype)
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body())
			}, &now)
			issuer = srv.URL
			answer, got := u.agentCheck(context.Background(), "token-1", resource, testScopes)
			if got != c.want {
				t.Fatalf("got %d, want %d", got, c.want)
			}
			if got == checkActive && (answer.Subject != "sub-1" || answer.AgentClientID != "agent_A-1" || answer.Generation != testGeneration ||
				strings.Join(answer.Scopes, " ") != "mcp:read mcp:write") {
				t.Errorf("answer: %+v", answer)
			}
		})
	}
}

// エージェントの照会は、障害の後の5秒は問い合わせず、肯定をキャッシュせず、ログインの照会とは別に休止すること。
//
// 不変条件: FEDAUTH-INV-11
func TestUpstreamAgentCheck_BreakerAndNoCaching(t *testing.T) {
	now := time.Now()
	var calls atomic.Int32
	var fail atomic.Bool
	var issuer string
	u, srv := newTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"active":true,"iss":%q,"client_id":"client","resource":"https://b.example/mcp","sub":"s","agent_client_id":"a","scope":"mcp:read","generation":%q}`, issuer, testGeneration)
	}, &now)
	issuer = srv.URL
	for range 2 {
		if _, got := u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes); got != checkActive {
			t.Fatal(got)
		}
	}
	if calls.Load() != 2 {
		t.Errorf("a positive answer was cached: %d calls", calls.Load())
	}
	fail.Store(true)
	_, _ = u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes)
	fail.Store(false)
	before := calls.Load()
	if _, got := u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes); got != checkUnavailable || calls.Load() != before {
		t.Errorf("asked during the pause: %d", got)
	}
	// ログインの照会は、エージェントの照会の休止に巻き込まれない
	u.mu.Lock()
	paused := u.now().Before(u.pauseEnd)
	u.mu.Unlock()
	if paused {
		t.Error("the agent check paused the login check")
	}
	now = now.Add(6 * time.Second)
	if _, got := u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes); got != checkActive {
		t.Errorf("after the pause: %d", got)
	}
}

// エージェントの照会は、同時の照会が上限に達したら問い合わせずに確認不能とし、接続できないときは休止し、
// 要求の取り消し（利用者が切断した等）では休止しないこと。
//
// 不変条件: FEDAUTH-INV-11
func TestUpstreamAgentCheck_SlotsAndConnectionFailures(t *testing.T) {
	now := time.Now()
	var calls atomic.Int32
	u, srv := newTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"active":false}`)
	}, &now)
	paused := func() bool {
		u.mu.Lock()
		defer u.mu.Unlock()
		return u.now().Before(u.agentPauseEnd)
	}
	// 同時の照会の上限
	for range cap(u.agentSlots) {
		u.agentSlots <- struct{}{}
	}
	if _, got := u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes); got != checkUnavailable || calls.Load() != 0 {
		t.Errorf("over the limit: %d, %d calls", got, calls.Load())
	}
	for range cap(u.agentSlots) {
		<-u.agentSlots
	}
	if _, got := u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes); got != checkInactive {
		t.Errorf("after the slots were freed: %d", got)
	}
	if len(u.agentSlots) != 0 {
		t.Errorf("a slot was not returned: %d", len(u.agentSlots))
	}
	// 取り消した要求では休止しない
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, got := u.agentCheck(ctx, "t", "https://b.example/mcp", testScopes); got != checkUnavailable {
		t.Errorf("canceled: %d", got)
	}
	if paused() {
		t.Error("a canceled request paused the agent check")
	}
	// 接続できないときは休止する
	srv.Close()
	if _, got := u.agentCheck(context.Background(), "t", "https://b.example/mcp", testScopes); got != checkUnavailable {
		t.Errorf("connection failure: %d", got)
	}
	if !paused() {
		t.Error("a connection failure did not pause the agent check")
	}
}
