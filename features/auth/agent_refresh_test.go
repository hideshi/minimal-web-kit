package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/features"
)

func (a *agentFixture) refresh(token string) (AgentGrant, error) {
	return a.store.RefreshAgentToken(context.Background(), a.client.ID, token, agentResource, "")
}

func (a *agentFixture) mustRefresh(t *testing.T, token string) AgentGrant {
	t.Helper()
	g, err := a.refresh(token)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func (a *agentFixture) valid(token string) bool {
	_, err := a.store.VerifyAgentToken(context.Background(), token, agentResource)
	return err == nil
}

// at は、保存処理の時計を start から d だけ進めます。
func (a *agentFixture) at(start time.Time, d time.Duration) {
	a.store.now = func() time.Time { return start.Add(d) }
}

// TestAgentRefresh_KeepsTheConnection は、8時間を過ぎても更新でつながり続け、確認の結びつけ（世代の値）と権限が変わらず、
// 前のアクセストークンが猶予の後に使えなくなることを確かめます。
// 不変条件: AUTH-INV-23, AUTH-INV-35
func TestAgentRefresh_KeepsTheConnection(t *testing.T) {
	a := newAgentFixture(t)
	ctx := context.Background()
	start := time.Now()
	a.at(start, 0)
	code, _ := a.issue(t, "mcp:read mcp:write")
	g := a.exchange(t, code)
	before, err := a.store.VerifyAgentToken(ctx, g.Token, agentResource)
	if err != nil {
		t.Fatal(err)
	}
	a.at(start, agentTokenTTL-5*time.Minute) // 期限の前の更新
	next := a.mustRefresh(t, g.Refresh)
	if next.Token == g.Token || next.Refresh == g.Refresh || next.Scope != g.Scope || next.ExpiresIn != int64(agentTokenTTL.Seconds()) {
		t.Fatalf("%+v", next)
	}
	if !a.valid(g.Token) {
		t.Error("the previous access token must work during the grace period")
	}
	a.at(start, agentTokenTTL-5*time.Minute+agentRefreshGrace)
	if a.valid(g.Token) {
		t.Error("the previous access token must stop after the grace period")
	}
	after, err := a.store.VerifyAgentToken(ctx, next.Token, agentResource)
	if err != nil || after.Generation != before.Generation || strings.Join(after.Scopes, " ") != strings.Join(before.Scopes, " ") {
		t.Fatalf("%+v %v", after, err)
	}
	a.at(start, 3*agentTokenTTL) // 期限の後の更新
	if a.valid(next.Token) {
		t.Fatal("access tokens keep their own deadline")
	}
	if last := a.mustRefresh(t, next.Refresh); !a.valid(last.Token) {
		t.Fatal("refreshed token is not valid")
	}
}

// TestAgentRefresh_ReuseStopsTheConnection は、使用済みの更新トークンが猶予の後に届いたら、その接続のトークンを全て止め、
// 同じ人の別の接続と利用許可の世代は変えないことを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_ReuseStopsTheConnection(t *testing.T) {
	a := newAgentFixture(t)
	start := time.Now()
	a.at(start, 0)
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	code, _ = a.issue(t, "mcp:read")
	other := a.exchange(t, code)
	epoch := a.grantEpoch(t)
	next := a.mustRefresh(t, g.Refresh)
	a.at(start, agentRefreshGrace)
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationReplay) {
		t.Fatal(err)
	}
	if a.valid(next.Token) {
		t.Error("reuse kept the access token")
	}
	if _, err := a.refresh(next.Refresh); !errors.Is(err, ErrFederationInvalid) {
		t.Error("reuse kept the refresh token:", err)
	}
	if !a.valid(other.Token) || a.grantEpoch(t) != epoch {
		t.Error("another connection changed")
	}
	a.mustRefresh(t, other.Refresh)
}

// TestAgentRefresh_SentTwice は、応答が届かなかった送り直しや同時の更新で、同じ更新トークンが2回届いても、クライアントが
// どちらの組を残したかによらず接続が続き、並んだもう一方は、片方を使った後に使われたら接続を止めることを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_SentTwice(t *testing.T) {
	for name, keepFirst := range map[string]bool{"first": true, "second": false} {
		t.Run(name, func(t *testing.T) {
			a := newAgentFixture(t)
			start := time.Now()
			a.at(start, 0)
			code, _ := a.issue(t, "mcp:read")
			g := a.exchange(t, code)
			kept := a.mustRefresh(t, g.Refresh)
			a.at(start, agentRefreshGrace-time.Second)
			dropped := a.mustRefresh(t, g.Refresh)
			if !keepFirst {
				kept, dropped = dropped, kept
			}
			a.at(start, time.Hour)
			if !a.valid(kept.Token) {
				t.Fatal("the kept access token must last")
			}
			next := a.mustRefresh(t, kept.Refresh)
			// 並んだ側には猶予が無い
			if _, err := a.refresh(dropped.Refresh); !errors.Is(err, ErrFederationReplay) {
				t.Fatal(err)
			}
			if a.valid(next.Token) || a.valid(dropped.Token) {
				t.Fatal("the connection must stop")
			}
		})
	}
}

// TestAgentRefresh_GraceIsNotExtended は、送り直しても猶予が最初の使用から延びないことを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_GraceIsNotExtended(t *testing.T) {
	a := newAgentFixture(t)
	start := time.Now()
	a.at(start, 0)
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	a.mustRefresh(t, g.Refresh)
	a.at(start, agentRefreshGrace-time.Second)
	a.mustRefresh(t, g.Refresh)
	a.at(start, agentRefreshGrace)
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationReplay) {
		t.Fatal(err)
	}
}

// TestAgentRefresh_Concurrent は、同じ更新トークンが同時に届いても全てに使える組を返し、1つを使うと生きた値が1つに戻ることを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_Concurrent(t *testing.T) {
	a := newAgentFixture(t)
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	const n = agentMaxParallel
	type result struct {
		grant AgentGrant
		err   error
	}
	results := make(chan result, n)
	for range n {
		go func() {
			next, err := a.refresh(g.Refresh)
			results <- result{next, err}
		}()
	}
	var last AgentGrant
	for range n {
		r := <-results
		if r.err != nil || !a.valid(r.grant.Token) {
			t.Fatal(r.err)
		}
		last = r.grant
	}
	// 上限を超えた送り直しは断るが、返した組の更新は妨げない
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationBusy) {
		t.Fatal(err)
	}
	a.mustRefresh(t, last.Refresh)
	assertRows(t, a.fx.db, "SELECT COUNT(*) FROM auth_agent_refresh_tokens WHERE consumed_at = 0", 1)
}

// TestAgentRefresh_Bound は、クライアント・接続先・権限の不一致では何も変えず、権限は狭めることだけができることを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_Bound(t *testing.T) {
	a := newAgentFixture(t)
	ctx := context.Background()
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	other, err := a.store.CreateAgentClient(ctx, "別", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string][4]string{
		"client":       {other.ID, g.Refresh, agentResource, ""},
		"resource":     {a.client.ID, g.Refresh, "http://localhost:8080/other", ""},
		"wider scope":  {a.client.ID, g.Refresh, agentResource, "mcp:read mcp:write"},
		"access token": {a.client.ID, g.Token, agentResource, ""},
		"empty":        {a.client.ID, "", agentResource, ""},
	} {
		if _, err := a.store.RefreshAgentToken(ctx, try[0], try[1], try[2], try[3]); !errors.Is(err, ErrFederationInvalid) && !errors.Is(err, errAgentScope) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if a.valid(g.Refresh) {
		t.Error("a refresh token must not work as an access token")
	}
	a.mustRefresh(t, g.Refresh)

	code, _ = a.issue(t, "mcp:read mcp:write")
	g = a.exchange(t, code)
	narrow, err := a.store.RefreshAgentToken(ctx, a.client.ID, g.Refresh, "", "mcp:read")
	if err != nil || narrow.Scope != "mcp:read" {
		t.Fatalf("%+v %v", narrow, err)
	}
	p, err := a.store.VerifyAgentToken(ctx, narrow.Token, agentResource)
	if err != nil || p.HasScope("mcp:write") {
		t.Fatalf("%+v %v", p, err)
	}
	if back := a.mustRefresh(t, narrow.Refresh); back.Scope != "mcp:read mcp:write" {
		t.Fatal("the approved scope belongs to the connection:", back.Scope)
	}
}

// TestAgentRefresh_Deadlines は、使わないまま30日、使い続けても許可から90日で、更新できなくなることを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_Deadlines(t *testing.T) {
	a := newAgentFixture(t)
	start := time.Now()
	a.at(start, 0)
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	a.at(start, agentRefreshIdle)
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationInvalid) {
		t.Fatal("idle deadline:", err)
	}

	a.at(start, 0)
	code, _ = a.issue(t, "mcp:read")
	g = a.exchange(t, code)
	step := agentRefreshIdle - time.Hour
	for d := step; d < agentRefreshMax; d += step {
		a.at(start, d)
		g = a.mustRefresh(t, g.Refresh)
	}
	a.at(start, agentRefreshMax-time.Hour)
	g = a.mustRefresh(t, g.Refresh)
	if g.ExpiresIn != int64(time.Hour.Seconds()) {
		t.Error("the access token must not outlive the connection:", g.ExpiresIn)
	}
	a.at(start, agentRefreshMax)
	if a.valid(g.Token) {
		t.Error("the access token outlived the connection")
	}
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationInvalid) {
		t.Fatal("absolute deadline:", err)
	}
}

// TestAgentRefresh_StopsWithTheLogin は、停止・取り消し・コードの再利用の後に更新できず、行も消え、元に戻しても
// 古い更新トークンが使えないことを確かめます。
// 不変条件: AUTH-INV-17, AUTH-INV-22, AUTH-INV-35
func TestAgentRefresh_StopsWithTheLogin(t *testing.T) {
	ctx := context.Background()
	exec := func(t *testing.T, a *agentFixture, q string) {
		t.Helper()
		if _, err := a.fx.db.Exec(q, a.account); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(t *testing.T, a *agentFixture, code string){
		"revoke": func(t *testing.T, a *agentFixture, _ string) {
			_ = a.store.Revoke(ctx, a.client.ID, a.account)
			_, _ = a.store.Grant(ctx, a.client.ID, a.account)
		},
		"disable client": func(t *testing.T, a *agentFixture, _ string) {
			_ = a.store.SetClientEnabled(ctx, a.client.ID, false)
			_ = a.store.SetClientEnabled(ctx, a.client.ID, true)
		},
		"revoke all": func(t *testing.T, a *agentFixture, _ string) { _ = a.store.RevokeAll(ctx) },
		"stop account": func(t *testing.T, a *agentFixture, _ string) {
			exec(t, a, "UPDATE auth_accounts SET disabled_at = 1 WHERE id = ?")
			exec(t, a, "UPDATE auth_accounts SET disabled_at = NULL WHERE id = ?")
		},
		"reset keys": func(t *testing.T, a *agentFixture, _ string) {
			exec(t, a, "UPDATE auth_accounts SET webauthn_user_id = randomblob(32) WHERE id = ?")
		},
		"delete account": func(t *testing.T, a *agentFixture, _ string) { exec(t, a, "DELETE FROM auth_accounts WHERE id = ?") },
		"copied key": func(t *testing.T, a *agentFixture, _ string) {
			if err := newAdminStore(a.fx.db, time.Now).addCredential(ctx, a.account, testCredential("copied"), "PC"); err != nil {
				t.Fatal(err)
			}
			exec(t, a, "UPDATE auth_credentials SET disabled_at = 1 WHERE account_id = ?")
		},
		"reset schema": func(t *testing.T, a *agentFixture, _ string) {
			if _, err := a.fx.db.Exec("ALTER TABLE auth_agent_refresh_tokens ADD COLUMN old INTEGER"); err != nil {
				t.Fatal(err)
			}
			if err := ResetSchema(ctx, a.fx.db); err != nil {
				t.Fatal(err)
			}
			assertRows(t, a.fx.db, "SELECT COUNT(*) FROM pragma_table_info('auth_agent_refresh_tokens') WHERE name = 'old'", 0)
		},
		"recover all": func(t *testing.T, a *agentFixture, _ string) {
			admin := mustInsertRole(t, a.fx.db, "復旧する人", "admin")
			if _, err := Recover(ctx, a.fx.db, time.Now(), RecoverOptions{AccountID: admin}); err != nil {
				t.Fatal(err)
			}
		},
		"recover one": func(t *testing.T, a *agentFixture, _ string) {
			if _, err := Recover(ctx, a.fx.db, time.Now(), RecoverOptions{AccountID: a.account, Only: true}); err != nil {
				t.Fatal(err)
			}
		},
		"code replay": func(t *testing.T, a *agentFixture, code string) {
			if _, err := a.store.ExchangeAgentCode(ctx, a.client.ID, code, agentRedirect, agentVerifier, agentResource); !errors.Is(err, ErrFederationReplay) {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgentFixture(t)
			code, _ := a.issue(t, "mcp:read")
			g := a.mustRefresh(t, a.exchange(t, code).Refresh)
			change(t, a, code)
			if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationInvalid) {
				t.Error("refresh survived:", err)
			}
			if a.valid(g.Token) {
				t.Error("access token survived")
			}
			assertRows(t, a.fx.db, "SELECT COUNT(*) FROM auth_agent_refresh_tokens", 0)
		})
	}
	// 行が残る形の変更でも、固定した世代と比べて断る
	a := newAgentFixture(t)
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	if _, err := a.fx.db.Exec("UPDATE auth_oidc_clients SET client_epoch = client_epoch + 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationInvalid) {
		t.Fatal("old generation refreshed:", err)
	}
}

// TestAgentRefresh_Target は、連携先のMCPのトークンも更新でき、世代の値が変わらず、連携先の世代が進むと更新できないことを確かめます。
// 不変条件: AUTH-INV-32, AUTH-INV-33, AUTH-INV-35
func TestAgentRefresh_Target(t *testing.T) {
	a, b := targetFixture(t)
	ctx := context.Background()
	code, err := issueTarget(t, a, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := exchangeTarget(a, code)
	if err != nil {
		t.Fatal(err)
	}
	before, _, err := a.store.VerifyTargetAgentToken(ctx, g.Token, targetResource, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	next, err := a.store.RefreshAgentToken(ctx, a.client.ID, g.Refresh, targetResource, "")
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := a.store.VerifyTargetAgentToken(ctx, next.Token, targetResource, b.ID)
	if err != nil || after.Generation != before.Generation {
		t.Fatalf("%+v %v", after, err)
	}
	if a.valid(next.Token) {
		t.Fatal("a target token must not work here")
	}
	if _, err := a.store.RotateSecret(ctx, b.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.RefreshAgentToken(ctx, a.client.ID, next.Refresh, targetResource, ""); !errors.Is(err, ErrFederationInvalid) {
		t.Fatal("old target generation refreshed:", err)
	}
	if _, err := a.store.SetAgentResource(ctx, b.ID, "http://localhost:8080", false); err != nil {
		t.Fatal(err)
	}
	assertRows(t, a.fx.db, "SELECT COUNT(*) FROM auth_agent_refresh_tokens", 0)
}

// TestAgentRefresh_UpgradeKeepsOldConnections は、更新トークンの表が無い版のDBから起動しても、今の接続が期限まで使えて、
// 新しい接続から更新できることを確かめます。
// 不変条件: AUTH-INV-23, AUTH-INV-35
func TestAgentRefresh_UpgradeKeepsOldConnections(t *testing.T) {
	a := newAgentFixture(t)
	code, _ := a.issue(t, "mcp:read")
	old := a.exchange(t, code)
	if _, err := a.fx.db.Exec("DROP TABLE auth_agent_refresh_tokens"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(a.fx.db); err != nil {
		t.Fatal(err)
	}
	if !a.valid(old.Token) {
		t.Fatal("the upgrade ended a connection")
	}
	code, _ = a.issue(t, "mcp:read")
	a.mustRefresh(t, a.exchange(t, code).Refresh)
}

// TestAgentRefresh_LimitsConnections は、同じ人とクライアントの接続が上限を超えると、最後に更新したのが最も古い接続から
// 止まり、新しい接続を断らないことと、1つの接続での短い間の更新に上限があることを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_LimitsConnections(t *testing.T) {
	a := newAgentFixture(t)
	start := time.Now()
	var grants []AgentGrant
	for i := range agentMaxTokens {
		a.at(start, time.Duration(i)*time.Second)
		code, _ := a.issue(t, "mcp:read")
		grants = append(grants, a.exchange(t, code))
	}
	a.at(start, time.Minute)
	grants[0] = a.mustRefresh(t, grants[0].Refresh) // 最初の接続を使い続ける
	code, _ := a.issue(t, "mcp:read")
	newest := a.exchange(t, code)
	if !a.valid(newest.Token) || !a.valid(grants[0].Token) || !a.valid(grants[2].Token) {
		t.Fatal("live connections were stopped")
	}
	if a.valid(grants[1].Token) {
		t.Fatal("the least recently used connection must stop")
	}
	if _, err := a.refresh(grants[1].Refresh); !errors.Is(err, ErrFederationInvalid) {
		t.Fatal(err)
	}
	g := newest
	var err error
	for range agentMaxTokens {
		var next AgentGrant
		if next, err = a.refresh(g.Refresh); err != nil {
			break
		}
		g = next
	}
	if !errors.Is(err, ErrFederationBusy) {
		t.Fatal("no limit:", err)
	}
	a.at(start, time.Minute+agentRefreshGrace)
	a.mustRefresh(t, g.Refresh) // 断られた更新トークンは消費されない
}

// TestAgentRefresh_StoresHashesAndPurges は、生の値を保存せず、消費した要求の state を消し、期限の後に行が残らないことを確かめます。
// 不変条件: AUTH-INV-35
func TestAgentRefresh_StoresHashesAndPurges(t *testing.T) {
	a := newAgentFixture(t)
	start := time.Now()
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	var hash, state string
	if err := a.fx.db.QueryRow("SELECT t.token_hash, r.state FROM auth_agent_refresh_tokens t JOIN auth_agent_requests r USING (request_id)").Scan(&hash, &state); err != nil {
		t.Fatal(err)
	}
	if hash != hashToken(g.Refresh) || state != "" {
		t.Fatal(hash, state)
	}
	purge := func(d time.Duration) {
		t.Helper()
		a.fx.feature.now = func() time.Time { return start.Add(d) }
		if err := a.fx.feature.Purge(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	purge(agentTokenTTL + time.Minute)
	assertRows(t, a.fx.db, "SELECT COUNT(*) FROM auth_agent_tokens", 0)
	a.at(start, agentTokenTTL+time.Minute)
	a.mustRefresh(t, g.Refresh)
	purge(agentTokenTTL + agentRefreshIdle + 2*time.Minute)
	assertRows(t, a.fx.db, "SELECT (SELECT COUNT(*) FROM auth_agent_tokens) + (SELECT COUNT(*) FROM auth_agent_requests) + (SELECT COUNT(*) FROM auth_agent_refresh_tokens)", 0)
}

// TestAgentHTTP_Refresh は、更新の経路の応答、誤りの返し方、ログに値が出ないことを確かめます。
// 不変条件: AUTH-INV-24, AUTH-INV-35
func TestAgentHTTP_Refresh(t *testing.T) {
	a := newAgentFixture(t)
	h := agentHTTP(t, a)
	code, _ := a.issue(t, "mcp:read mcp:write")
	g := a.exchange(t, code)
	post := func(form url.Values) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/agent/token", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return rec.Code, m
	}
	form := func(change func(url.Values)) url.Values {
		v := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.Refresh}, "client_id": {a.client.ID}, "resource": {agentResource}}
		if change != nil {
			change(v)
		}
		return v
	}
	oidc, _, err := a.store.CreateClient(context.Background(), "OIDC", "https://b.example/cb")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		status int
		code   string
		change func(url.Values)
	}{
		"oidc client":    {401, "invalid_client", func(v url.Values) { v.Set("client_id", oidc.ID) }},
		"code mixed in":  {400, "invalid_request", func(v url.Values) { v.Set("code", "x") }},
		"unknown token":  {400, "invalid_grant", func(v url.Values) { v.Set("refresh_token", "nope") }},
		"no token":       {400, "invalid_request", func(v url.Values) { v.Del("refresh_token") }},
		"other resource": {400, "invalid_grant", func(v url.Values) { v.Set("resource", "http://localhost:8080/other") }},
		"unknown scope":  {400, "invalid_scope", func(v url.Values) { v.Set("scope", "openid") }},
	} {
		if status, m := post(form(c.change)); status != c.status || m["error"] != c.code {
			t.Errorf("%s: %d %v", name, status, m)
		}
	}
	status, m := post(form(nil))
	access, _ := m["access_token"].(string)
	refresh, _ := m["refresh_token"].(string)
	if status != 200 || m["token_type"] != "Bearer" || m["scope"] != "mcp:read mcp:write" || refresh == "" || refresh == g.Refresh || m["expires_in"] != agentTokenTTL.Seconds() {
		t.Fatal(status)
	}
	if _, err := a.auth.VerifyBearer(context.Background(), access, agentResource); err != nil {
		t.Fatal(err)
	}
	a.at(time.Now(), agentRefreshGrace+time.Second)
	if _, err := a.refresh(g.Refresh); !errors.Is(err, ErrFederationReplay) {
		t.Fatal(err)
	}
	if status, m := post(form(func(v url.Values) { v.Set("refresh_token", refresh) })); status != 400 || m["error"] != "invalid_grant" {
		t.Fatal(status, m)
	}
	if status, m := post(form(func(v url.Values) { v.Set("refresh_token", reusedRefresh(t, a)) })); status != 400 || m["error"] != "invalid_grant" {
		t.Fatal(status, m)
	}
	if strings.Count(a.fx.logs.String(), "auth agent token reused") != 1 {
		t.Fatal("the reuse must be logged once")
	}
	for _, secret := range []string{access, refresh, g.Refresh} {
		if strings.Contains(a.fx.logs.String(), secret) {
			t.Fatal("secret in logs")
		}
	}
	if _, err := a.auth.VerifyBearer(context.Background(), access, agentResource); !errors.Is(err, features.ErrBearerInvalid) {
		t.Fatal(err)
	}
}

// reusedRefresh は、別の接続で、猶予の過ぎた使用済みの更新トークンを作って返します。
func reusedRefresh(t *testing.T, a *agentFixture) string {
	t.Helper()
	start := time.Now()
	a.at(start, 0)
	code, _ := a.issue(t, "mcp:read")
	g := a.exchange(t, code)
	a.mustRefresh(t, g.Refresh)
	if _, err := a.fx.db.Exec("UPDATE auth_agent_refresh_tokens SET grace_until = 1 WHERE token_hash = ?", hashToken(g.Refresh)); err != nil {
		t.Fatal(err)
	}
	return g.Refresh
}
