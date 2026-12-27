package auth

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"minimal-web-kit/internal/federation"
)

// エージェントの接続の更新です。承認した要求の1行を「接続」とし、更新トークンとアクセストークンをその下に置きます。
// 本人・権限・接続先・世代は接続の行に固定し、更新では変えません（AUTH-INV-35）。

const (
	// 更新トークンは、使わないまま agentRefreshIdle、使い続けても許可から agentRefreshMax で終わります。
	agentRefreshIdle = 30 * 24 * time.Hour
	agentRefreshMax  = 90 * 24 * time.Hour
	// agentRefreshGrace は、更新の応答が届かなかったクライアントが、同じ更新トークンを送り直せる時間です。
	// 前のアクセストークンも、進行中の要求のためにこの時間だけ残します。
	agentRefreshGrace = time.Minute
	// agentMaxParallel は、送り直しで並べられる組の上限です。
	agentMaxParallel = 4
)

// errAgentScope は、更新で、承認した範囲に無い権限を求められたことを表します。
var errAgentScope = errors.New("auth: agent scope not granted")

// agentConnection は、承認した要求の行です。
type agentConnection struct {
	id, client, redirect, challenge, resource, scope, subject string
	epochs                                                    federation.Epochs
	codeExpires, consumed                                     int64
	target                                                    sql.NullString
	targetClient, targetGrant                                 sql.NullInt64
}

// agentConnection は、コード（by が code_hash）か更新トークン（by が refresh）の接続を返します。無ければ ErrFederationInvalid です。
func (s *FederationStore) agentConnection(ctx context.Context, by, secret string) (agentConnection, error) {
	q := `SELECT request_id, client_id, redirect_uri, challenge, resource, scope, sub, account_epoch, client_epoch, grant_epoch, code_expires_at, consumed_at,
		 target_client_id, target_client_epoch, target_grant_epoch
		 FROM auth_agent_requests WHERE code_hash = ?`
	if by == "refresh" {
		q = `SELECT request_id, client_id, redirect_uri, challenge, resource, scope, sub, account_epoch, client_epoch, grant_epoch, code_expires_at, consumed_at,
		 target_client_id, target_client_epoch, target_grant_epoch
		 FROM auth_agent_requests WHERE request_id = (SELECT request_id FROM auth_agent_refresh_tokens WHERE token_hash = ?)`
	}
	var c agentConnection
	err := s.executor(ctx).QueryRowContext(ctx, q, hashToken(secret)).
		Scan(&c.id, &c.client, &c.redirect, &c.challenge, &c.resource, &c.scope, &c.subject, &c.epochs.Account, &c.epochs.Client, &c.epochs.Grant,
			&c.codeExpires, &c.consumed, &c.target, &c.targetClient, &c.targetGrant)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrFederationInvalid
	}
	return c, err
}

// checkAgentConnection は、固定した世代が今の値と同じことを確かめます。対象の連携先があれば、今も有効で agent_resource が
// 一致し、固定した世代が今の値と同じことも確かめます。違えば ErrFederationInvalid です。
// 不変条件: AUTH-INV-32, AUTH-INV-35
func (s *FederationStore) checkAgentConnection(ctx context.Context, c agentConnection) error {
	epochs, err := s.Epochs(ctx, c.client, c.subject)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && epochs != c.epochs) {
		return ErrFederationInvalid
	} else if err != nil {
		return err
	}
	if !c.target.Valid {
		return nil
	}
	te, err := s.targetEpochs(ctx, c.target.String, c.resource, c.subject)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFederationInvalid
	} else if err != nil {
		return err
	}
	if !c.targetClient.Valid || !c.targetGrant.Valid || te.Client != c.targetClient.Int64 || te.Grant != c.targetGrant.Int64 {
		return ErrFederationInvalid
	}
	return nil
}

// stopAgentConnection は、使い回しを見つけた接続のトークンを全て消し、ErrFederationReplay を返します（Atomic はこの
// エラーのときだけ、変更を保存したうえで返す）。接続の行は残し、利用許可の世代は進めません。
func (s *FederationStore) stopAgentConnection(ctx context.Context, id string) error {
	for _, q := range []string{"DELETE FROM auth_agent_tokens WHERE request_id = ?", "DELETE FROM auth_agent_refresh_tokens WHERE request_id = ?"} {
		if _, err := s.executor(ctx).ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return ErrFederationReplay
}

// makeRoomForAgent は、新しい接続の前に、同じ人とクライアントの接続を上限より1つ少なくします。更新できる期間が長く、
// 使わなくなった接続が残るので、新しい接続を断らずに、最後に更新したのが最も古い接続から止めます。
func (s *FederationStore) makeRoomForAgent(ctx context.Context, c agentConnection, now time.Time) error {
	x := s.executor(ctx)
	if _, err := x.ExecContext(ctx, "DELETE FROM auth_agent_tokens WHERE client_id = ? AND sub = ? AND expires_at <= ?", c.client, c.subject, now.Unix()); err != nil {
		return err
	}
	for {
		var id string
		err := x.QueryRowContext(ctx,
			`SELECT request_id FROM (
			   SELECT request_id, created_at FROM auth_agent_tokens WHERE client_id = ?1 AND sub = ?2
			   UNION ALL
			   SELECT t.request_id, t.created_at FROM auth_agent_refresh_tokens t JOIN auth_agent_requests r USING (request_id)
			   WHERE r.client_id = ?1 AND r.sub = ?2 AND r.expires_at > ?3
			 ) GROUP BY request_id ORDER BY MAX(created_at) DESC, request_id LIMIT 1 OFFSET ?4`,
			c.client, c.subject, now.Unix(), agentMaxTokens-1).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if err := s.stopAgentConnection(ctx, id); !errors.Is(err, ErrFederationReplay) {
			return err
		}
	}
}

// issueAgent は、接続にアクセストークンと更新トークンを1つずつ足し、接続の期限を延ばします。
// アクセストークンも、許可から agentRefreshMax を超えません。
func (s *FederationStore) issueAgent(ctx context.Context, c agentConnection, scope string, now time.Time) (AgentGrant, error) {
	token, err := newToken()
	if err != nil {
		return AgentGrant{}, err
	}
	refresh, err := newToken()
	if err != nil {
		return AgentGrant{}, err
	}
	end := time.Unix(c.consumed, 0).Add(agentRefreshMax).Unix()
	expires := min(now.Add(agentTokenTTL).Unix(), end)
	x := s.executor(ctx)
	if _, err := x.ExecContext(ctx,
		`INSERT INTO auth_agent_tokens (token_hash, request_id, client_id, sub, resource, scope, account_epoch, client_epoch, grant_epoch, created_at, expires_at,
		 target_client_id, target_client_epoch, target_grant_epoch)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		hashToken(token), c.id, c.client, c.subject, c.resource, scope, c.epochs.Account, c.epochs.Client, c.epochs.Grant, now.Unix(), expires,
		c.target, c.targetClient, c.targetGrant); err != nil {
		return AgentGrant{}, err
	}
	if _, err := x.ExecContext(ctx, "INSERT INTO auth_agent_refresh_tokens (token_hash, request_id, created_at) VALUES (?, ?, ?)", hashToken(refresh), c.id, now.Unix()); err != nil {
		return AgentGrant{}, err
	}
	if _, err := x.ExecContext(ctx, "UPDATE auth_agent_requests SET expires_at = ? WHERE request_id = ?", min(now.Add(agentRefreshIdle).Unix(), end), c.id); err != nil {
		return AgentGrant{}, err
	}
	return AgentGrant{Token: token, Refresh: refresh, Scope: scope, ExpiresIn: expires - now.Unix()}, nil
}

// RefreshAgentToken は、更新トークンを新しい組に換えます。更新トークンは1回だけ使え、使用済みのものが届いたら、盗まれたと
// みなして接続のトークンを全て消します。ただし、使ってから agentRefreshGrace の内は、応答が届かなかった送り直しか
// 同時の更新として、新しい組をもう1つ返します。並んだ組は、どれか1つを更新に使った時点で、残りが使えなくなります。
// クライアント・接続先・権限が違う要求では何も変えません。resource は省けて（接続の値を使う）、scope は狭めることだけができます。
// 不変条件: AUTH-INV-35
func (s *FederationStore) RefreshAgentToken(ctx context.Context, clientID, refresh, resource, scope string) (AgentGrant, error) {
	var grant AgentGrant
	err := s.Atomic(ctx, func(ctx context.Context) error {
		x := s.executor(ctx)
		c, err := s.agentConnection(ctx, "refresh", refresh)
		if err != nil {
			return err
		}
		if c.client != clientID || (resource != "" && c.resource != resource) {
			return ErrFederationInvalid
		}
		kept := c.scope
		if scope != "" {
			if kept = narrowScope(c.scope, scope); kept == "" {
				return errAgentScope
			}
		}
		var consumed, grace, expires int64
		if err := x.QueryRowContext(ctx,
			"SELECT t.consumed_at, t.grace_until, r.expires_at FROM auth_agent_refresh_tokens t JOIN auth_agent_requests r USING (request_id) WHERE t.token_hash = ?",
			hashToken(refresh)).Scan(&consumed, &grace, &expires); err != nil {
			return err
		}
		now := s.now()
		if consumed > 0 && grace <= now.Unix() {
			return s.stopAgentConnection(ctx, c.id)
		}
		if expires <= now.Unix() {
			return ErrFederationInvalid
		}
		if err := s.checkAgentConnection(ctx, c); err != nil {
			return err
		}
		if _, err := x.ExecContext(ctx, "DELETE FROM auth_agent_tokens WHERE request_id = ? AND expires_at <= ?", c.id, now.Unix()); err != nil {
			return err
		}
		var held int
		if err := x.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_agent_tokens WHERE request_id = ?", c.id).Scan(&held); err != nil {
			return err
		}
		if held >= agentMaxTokens {
			return ErrFederationBusy
		}
		if consumed > 0 {
			var live int
			if err := x.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_agent_refresh_tokens WHERE request_id = ? AND consumed_at = 0", c.id).Scan(&live); err != nil {
				return err
			}
			if live >= agentMaxParallel {
				return ErrFederationBusy
			}
		} else {
			if err := s.consumeAgentRefresh(ctx, c.id, refresh, now); err != nil {
				return err
			}
		}
		grant, err = s.issueAgent(ctx, c, kept, now)
		return err
	})
	if err != nil {
		return AgentGrant{}, err
	}
	return grant, nil
}

// consumeAgentRefresh は、更新トークンを使用済みにし、並んで生きているほかの更新トークンも、猶予なしの使用済みにします。
// 前のアクセストークンは agentRefreshGrace だけ残します。
// 不変条件: AUTH-INV-35
func (s *FederationStore) consumeAgentRefresh(ctx context.Context, id, refresh string, now time.Time) error {
	x := s.executor(ctx)
	until := now.Add(agentRefreshGrace).Unix()
	res, err := x.ExecContext(ctx, "UPDATE auth_agent_refresh_tokens SET consumed_at = ?, grace_until = ? WHERE token_hash = ? AND consumed_at = 0", now.Unix(), until, hashToken(refresh))
	if err := affectedOne(res, err, ErrFederationInvalid); err != nil {
		return err
	}
	if _, err := x.ExecContext(ctx, "UPDATE auth_agent_refresh_tokens SET consumed_at = ? WHERE request_id = ? AND consumed_at = 0", now.Unix(), id); err != nil {
		return err
	}
	_, err = x.ExecContext(ctx, "UPDATE auth_agent_tokens SET expires_at = MIN(expires_at, ?) WHERE request_id = ?", until, id)
	return err
}

// narrowScope は、asked が granted の一部なら、granted の順にそろえて返します。違えば空です。
func narrowScope(granted, asked string) string {
	want := strings.Fields(asked)
	var kept []string
	for _, name := range strings.Fields(granted) {
		if slices.Contains(want, name) {
			kept = append(kept, name)
		}
	}
	if len(kept) != len(want) {
		return ""
	}
	return strings.Join(kept, " ")
}
