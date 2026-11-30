package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"testing"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/federation"
)

// issueTarget は、連携先BのMCPを対象にする要求を保存し、承認してコードを返します。id が空なら乱数の要求のIDです。
func issueTarget(t *testing.T, a *agentFixture, id string) (string, error) {
	t.Helper()
	ctx := context.Background()
	if id == "" {
		id = federation.Token()
	}
	r := AgentRequest{ID: id, Client: a.client.ID, Redirect: agentRedirect, State: "state-state", Challenge: agentChallenge(agentVerifier),
		Resource: targetResource, Scope: "mcp:read mcp:write", Own: agentResource}
	if err := a.store.NewAgentRequest(ctx, id+"-flow", r); err != nil {
		t.Fatal(err)
	}
	return a.store.ApproveAgent(ctx, id, a.cookie.Value)
}

func exchangeTarget(a *agentFixture, code string) (AgentGrant, error) {
	return a.store.ExchangeAgentCode(context.Background(), a.client.ID, code, agentRedirect, agentVerifier, targetResource)
}

// targetToken は、連携先BのMCPのトークンを発行します。
func targetToken(t *testing.T, a *agentFixture, id string) string {
	t.Helper()
	code, err := issueTarget(t, a, id)
	if err != nil {
		t.Fatal(err)
	}
	g, err := exchangeTarget(a, code)
	if err != nil {
		t.Fatal(err)
	}
	return g.Token
}

var generationShape = regexp.MustCompile(`^t\.[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+\.[0-9a-f]{64}$`)

// TestTargetToken_ValidAndShaped は、連携先BのMCPのトークンが、Bの照会で有効になり、世代の値が決まった形（`_` を含む
// 要求のIDでも英数字と `.` だけ）で、トークンごとに違い、このシステムのMCPでは使えないことを確かめる。
// 不変条件: AUTH-INV-32, AUTH-INV-33
func TestTargetToken_ValidAndShaped(t *testing.T) {
	a, b := targetFixture(t)
	ctx := context.Background()
	underscore := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xff}, 32)) // "____..."
	tok := targetToken(t, a, underscore)
	p, sub, err := a.store.VerifyTargetAgentToken(ctx, tok, targetResource, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !generationShape.MatchString(p.Generation) || len(p.Generation) > 256 || sub == "" || p.Client != a.client.ID {
		t.Errorf("principal: %+v %q", p, sub)
	}
	other := targetToken(t, a, "")
	p2, _, err := a.store.VerifyTargetAgentToken(ctx, other, targetResource, b.ID)
	if err != nil || p2.Generation == p.Generation {
		t.Errorf("each token must have its own generation: %v", err)
	}
	// このシステムのMCPの確かめでは使えない
	if _, err := a.store.VerifyAgentToken(ctx, tok, agentResource); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("own resource with a target token: %v", err)
	}
	// このシステムのMCPのトークンは、Bの照会では無効
	code, _ := a.issue(t, "mcp:read")
	own := a.exchange(t, code)
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, own.Token, targetResource, b.ID); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("own token at B: %v", err)
	}
	// 別の連携先として確かめると無効
	c, _, err := a.store.CreateClient(ctx, "C", "https://c.example/admin/sso/callback")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, tok, targetResource, c.ID); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("another client: %v", err)
	}
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, tok, "https://c.example/mcp", b.ID); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("another resource: %v", err)
	}
}

// TestTargetToken_FollowsTargetEpochs は、Bの停止→再開、Bへの利用許可の取り消し→再付与、漏洩の更新、oidc-revoke-all、
// off の後に、古いトークンが無効のままで、Bを使えない本人にはコードを出さないことを確かめる。
// 不変条件: AUTH-INV-32
func TestTargetToken_FollowsTargetEpochs(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(a *agentFixture, b FederationClient){
		"disable and enable": func(a *agentFixture, b FederationClient) {
			_ = a.store.SetClientEnabled(ctx, b.ID, false)
			_ = a.store.SetClientEnabled(ctx, b.ID, true)
		},
		"revoke and grant again": func(a *agentFixture, b FederationClient) {
			_ = a.store.Revoke(ctx, b.ID, a.account)
			_, _ = a.store.Grant(ctx, b.ID, a.account)
		},
		"compromised rotation": func(a *agentFixture, b FederationClient) { _, _ = a.store.RotateSecret(ctx, b.ID, true) },
		"revoke all":           func(a *agentFixture, b FederationClient) { _ = a.store.RevokeAll(ctx) },
		"off and on": func(a *agentFixture, b FederationClient) {
			_, _ = a.store.SetAgentResource(ctx, b.ID, "http://localhost:8080", false)
			_, _ = a.store.SetAgentResource(ctx, b.ID, "http://localhost:8080", true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := targetFixture(t)
			tok := targetToken(t, a, "")
			code, err := issueTarget(t, a, "") // 承認済みで、まだ交換していないコード
			if err != nil {
				t.Fatal(err)
			}
			change(a, b)
			if _, _, err := a.store.VerifyTargetAgentToken(ctx, tok, targetResource, b.ID); !errors.Is(err, features.ErrBearerInvalid) {
				t.Errorf("old token after %s: %v", name, err)
			}
			if _, err := exchangeTarget(a, code); err == nil {
				t.Errorf("old code after %s was exchanged", name)
			}
			// 取り直せば、また使える（世代は新しい値で固定される）
			fresh := targetToken(t, a, "")
			if _, _, err := a.store.VerifyTargetAgentToken(ctx, fresh, targetResource, b.ID); err != nil {
				t.Errorf("fresh token after %s: %v", name, err)
			}
		})
	}
	// Bを使えない本人には、承認でコードを出さない
	a, b := targetFixture(t)
	if err := a.store.Revoke(ctx, b.ID, a.account); err != nil {
		t.Fatal(err)
	}
	if _, err := issueTarget(t, a, ""); err == nil {
		t.Error("a person who cannot use B got a code for B")
	}
	// 停止中のBには、承認でコードを出さない（要求の保存の後に止めた場合）
	a2, b2 := targetFixture(t)
	id := federation.Token()
	r := AgentRequest{ID: id, Client: a2.client.ID, Redirect: agentRedirect, State: "state-state", Challenge: agentChallenge(agentVerifier),
		Resource: targetResource, Scope: "mcp:read", Own: agentResource}
	if err := a2.store.NewAgentRequest(ctx, id+"-flow", r); err != nil {
		t.Fatal(err)
	}
	if err := a2.store.SetClientEnabled(ctx, b2.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a2.store.ApproveAgent(ctx, id, a2.cookie.Value); err == nil {
		t.Error("approved for a disabled B")
	}
}

// TestTargetToken_ExpiryAndAccountEpoch は、連携先のMCPのトークンが、発行から8時間の直前は有効でちょうどで無効になり、
// アカウントの世代だけが進む操作（鍵のリセット・異常の検知と同じ）の後も無効になることを確かめる。
// 不変条件: AUTH-INV-23, AUTH-INV-32
func TestTargetToken_ExpiryAndAccountEpoch(t *testing.T) {
	ctx := context.Background()
	a, b := targetFixture(t)
	// 発行の前に時計を秒の区切りで止める（発行の途中で秒をまたぐと、期限の境目が1秒ずれる）
	start := time.Unix(a.store.now().Unix(), 0)
	a.store.now = func() time.Time { return start }
	tok := targetToken(t, a, "")
	a.store.now = func() time.Time { return start.Add(agentTokenTTL - time.Second) }
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, tok, targetResource, b.ID); err != nil {
		t.Errorf("just before 8 hours: %v", err)
	}
	a.store.now = func() time.Time { return start.Add(agentTokenTTL) }
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, tok, targetResource, b.ID); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("at 8 hours: %v", err)
	}
	a.store.now = func() time.Time { return start }
	fresh := targetToken(t, a, "")
	if _, err := a.fx.db.Exec("UPDATE auth_federated_subjects SET account_epoch = account_epoch + 1 WHERE account_id = ?", a.account); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, fresh, targetResource, b.ID); !errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("after the account epoch moved: %v", err)
	}
}

// TestTargetToken_UndecodableRequestID は、トークンの要求のIDを戻せないときに、有効と答えないことを確かめる。
// 不変条件: AUTH-INV-33
func TestTargetToken_UndecodableRequestID(t *testing.T) {
	a, b := targetFixture(t)
	ctx := context.Background()
	tok := targetToken(t, a, "not-base64-url-32-bytes")
	if _, _, err := a.store.VerifyTargetAgentToken(ctx, tok, targetResource, b.ID); err == nil || errors.Is(err, features.ErrBearerInvalid) {
		t.Errorf("an undecodable request id must be an error, not valid and not plainly invalid: %v", err)
	}
}
