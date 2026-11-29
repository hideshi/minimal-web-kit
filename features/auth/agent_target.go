package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/federation"
)

// 連携先のMCPのための列（docs/plans/federated-mcp-plan.md の4.1節・4.2節）。
// 対象の連携先を持つ要求・コード・トークンは、その連携先と、承認の時点の世代を固定する。

// targetRequestCheck は、要求の表の3つの形です。(1) 対象なし (2) 対象あり・未承認 (3) 対象あり・承認済み。
const targetRequestCheck = `CHECK (
    (target_client_id IS NULL AND target_client_epoch IS NULL AND target_grant_epoch IS NULL) OR
    (target_client_id IS NOT NULL AND target_client_epoch IS NULL AND target_grant_epoch IS NULL AND sub = '') OR
    (target_client_id IS NOT NULL AND target_client_epoch IS NOT NULL AND target_grant_epoch IS NOT NULL AND sub != ''))`

// targetTokenCheck は、トークンの表の2つの形です。対象なしは3つともNULL、対象ありは3つとも値を持つ。
const targetTokenCheck = `CHECK (
    (target_client_id IS NULL AND target_client_epoch IS NULL AND target_grant_epoch IS NULL) OR
    (target_client_id IS NOT NULL AND target_client_epoch IS NOT NULL AND target_grant_epoch IS NOT NULL))`

// targetColumns は、足す列の順です（最後の列の CHECK は先の2列も参照する）。文は targetColumnDDL が固定の文字列で返します。
var targetColumns = []struct{ table, column string }{
	{"auth_oidc_clients", "agent_resource"},
	{"auth_agent_requests", "target_client_id"},
	{"auth_agent_requests", "target_client_epoch"},
	{"auth_agent_requests", "target_grant_epoch"},
	{"auth_agent_tokens", "target_client_id"},
	{"auth_agent_tokens", "target_client_epoch"},
	{"auth_agent_tokens", "target_grant_epoch"},
}

// targetColumnDDL は、列を足す文を返します。どの場合も固定の文字列だけを返します（test/sql_static_test.go）。
func targetColumnDDL(table, column string) string {
	switch table + "." + column {
	case "auth_oidc_clients.agent_resource":
		return "ALTER TABLE auth_oidc_clients ADD COLUMN agent_resource TEXT"
	case "auth_agent_requests.target_client_id":
		return "ALTER TABLE auth_agent_requests ADD COLUMN target_client_id TEXT REFERENCES auth_oidc_clients(client_id) ON DELETE CASCADE"
	case "auth_agent_requests.target_client_epoch":
		return "ALTER TABLE auth_agent_requests ADD COLUMN target_client_epoch INTEGER"
	case "auth_agent_requests.target_grant_epoch":
		return "ALTER TABLE auth_agent_requests ADD COLUMN target_grant_epoch INTEGER " + targetRequestCheck
	case "auth_agent_tokens.target_client_id":
		return "ALTER TABLE auth_agent_tokens ADD COLUMN target_client_id TEXT REFERENCES auth_oidc_clients(client_id) ON DELETE CASCADE"
	case "auth_agent_tokens.target_client_epoch":
		return "ALTER TABLE auth_agent_tokens ADD COLUMN target_client_epoch INTEGER"
	case "auth_agent_tokens.target_grant_epoch":
		return "ALTER TABLE auth_agent_tokens ADD COLUMN target_grant_epoch INTEGER " + targetTokenCheck
	}
	return ""
}

// agentResourceIndex は、NULL以外の agent_resource を一意にする索引です。列より先に作れないので、migrationSQL に置かない。
const agentResourceIndex = "CREATE UNIQUE INDEX IF NOT EXISTS idx_auth_oidc_clients_agent_resource ON auth_oidc_clients(agent_resource) WHERE agent_resource IS NOT NULL"

// agentMCPPath は、連携先のMCPのパスです（features/mcp の経路と同じ）。
const agentMCPPath = "/mcp"

// errOwnOrigin は、このシステムのオリジンが空か読めないため、連携先と比べられないことを表します。
var errOwnOrigin = errors.New("auth: this system's origin (AUTH_ORIGIN) is not set or not an origin")

// comparableOrigin は、オリジンを比べられる形（小文字、既定のポートを省く）にします。オリジンでなければ false です。
func comparableOrigin(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host, true
}

// SetAgentResource は、連携先のMCPにエージェントのトークンを出してよいかを設定し、設定した値を返します（off は空）。
// on は、連携先の戻り先と同じオリジン＋/mcp を入れます。このシステムのオリジン（ownOrigin）と同じなら断り、同じ値を
// 別の連携先が持っていても断ります（ErrFederationInvalid）。エージェントの公開クライアントと無い連携先は ErrNotFound です。
// off は NULL に戻し、同じトランザクションで、その連携先を対象にする要求・コード・トークンを消します。
// 不変条件: AUTH-INV-31
func (s *FederationStore) SetAgentResource(ctx context.Context, clientID, ownOrigin string, on bool) (string, error) {
	var resource string
	err := s.Atomic(ctx, func(ctx context.Context) error {
		x := s.executor(ctx)
		var redirect string
		err := x.QueryRowContext(ctx,
			`SELECT redirect_uri FROM auth_oidc_clients c WHERE client_id = ?
			 AND NOT EXISTS (SELECT 1 FROM auth_agent_clients a WHERE a.client_id = c.client_id)`, clientID).Scan(&redirect)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !on {
			for _, q := range []string{
				"UPDATE auth_oidc_clients SET agent_resource = NULL WHERE client_id = ?",
				"DELETE FROM auth_agent_tokens WHERE target_client_id = ?",
				"DELETE FROM auth_agent_requests WHERE target_client_id = ?",
			} {
				if _, err := x.ExecContext(ctx, q, clientID); err != nil {
					return err
				}
			}
			return nil
		}
		u, err := url.Parse(redirect)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return ErrFederationInvalid
		}
		origin := u.Scheme + "://" + u.Host
		own, ok := comparableOrigin(ownOrigin)
		if !ok {
			return errOwnOrigin
		}
		if mine, _ := comparableOrigin(origin); mine == own {
			return ErrFederationInvalid
		}
		resource = origin + agentMCPPath
		var taken int
		if err := x.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_oidc_clients WHERE agent_resource = ? AND client_id != ?", resource, clientID).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return ErrFederationInvalid
		}
		_, err = x.ExecContext(ctx, "UPDATE auth_oidc_clients SET agent_resource = ? WHERE client_id = ?", resource, clientID)
		return err
	})
	if err != nil || !on {
		return "", err
	}
	return resource, nil
}

// targetEpoch は、対象の連携先の今の世代です。
type targetEpoch struct{ Client, Grant int64 }

// targetEpochs は、対象の連携先が有効で agent_resource が resource と一致し、本人がその連携先を使えるときに、
// 連携先の今の世代を返します。どれかに当たらなければ sql.ErrNoRows です。呼んだ側のトランザクションの中で読みます。
func (s *FederationStore) targetEpochs(ctx context.Context, targetClientID, resource, subject string) (targetEpoch, error) {
	var n int
	if err := s.executor(ctx).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM auth_oidc_clients WHERE client_id = ? AND enabled = 1 AND agent_resource = ?", targetClientID, resource).Scan(&n); err != nil {
		return targetEpoch{}, err
	}
	if n != 1 {
		return targetEpoch{}, sql.ErrNoRows
	}
	e, err := s.Epochs(ctx, targetClientID, subject)
	if err != nil {
		return targetEpoch{}, err
	}
	c, cerr := strconv.ParseInt(e.Client, 10, 64)
	g, gerr := strconv.ParseInt(e.Grant, 10, 64)
	if cerr != nil || gerr != nil {
		return targetEpoch{}, fmt.Errorf("auth: unexpected epochs")
	}
	return targetEpoch{Client: c, Grant: g}, nil
}

// errGenerationRequest は、トークンの要求のIDから世代の値を作れないことを表します（確認不能として扱う）。
var errGenerationRequest = errors.New("auth: request id of the token is not 32 bytes of base64url")

// agentGeneration は、対象の連携先を持つトークンの世代の値を作ります。形は
// t.<アカウント>.<クライアント>.<利用許可>.<連携先>.<連携先の利用許可>.<要求のIDの16進64字> で、英数字と . だけです。
// 要求のIDを Base64URL から戻せない、または32バイトでなければ errGenerationRequest です。
// 不変条件: AUTH-INV-33
func agentGeneration(e federation.Epochs, target targetEpoch, requestID string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(requestID)
	if err != nil || len(raw) != 32 {
		return "", errGenerationRequest
	}
	return "t." + e.Account + "." + e.Client + "." + e.Grant + "." + strconv.FormatInt(target.Client, 10) + "." +
		strconv.FormatInt(target.Grant, 10) + "." + hex.EncodeToString(raw), nil
}

// VerifyTargetAgentToken は、連携先のMCPのトークンを、その連携先（targetClientID）の照会で確かめ、持ち主と sub を返します。
// 有効なのは、トークンの対象が targetClientID で、resource が一致し、期限の内で、エージェントの世代が今の値と同じで、
// 連携先が有効で agent_resource が resource と一致し、固定した連携先の世代が今の値と同じときだけ。
// 当たらなければ features.ErrBearerInvalid、ほかのエラーは確認不能です。
// VerifyAgentToken と同じく、書き込みの鍵を取らずに読むだけにします（連携先の要求のたびに、保存の処理と順番待ちに
// しない）。読み取りの合間に停止や取り消しがあっても、世代が変わるので無効に倒れるか、その直前に確かめたのと同じです。
// 不変条件: AUTH-INV-32, FEDAUTH-INV-10
func (s *FederationStore) VerifyTargetAgentToken(ctx context.Context, token, resource, targetClientID string) (features.AgentPrincipal, string, error) {
	var p features.AgentPrincipal
	var subject string
	if token == "" || len(token) > 256 {
		return p, "", features.ErrBearerInvalid
	}
	err := func() error {
		x := s.executor(ctx)
		var requestID, res, scope string
		var e federation.Epochs
		var expires, fixedClient, fixedGrant int64
		err := x.QueryRowContext(ctx,
			`SELECT request_id, client_id, sub, resource, scope, account_epoch, client_epoch, grant_epoch, expires_at, target_client_epoch, target_grant_epoch
			 FROM auth_agent_tokens WHERE token_hash = ? AND target_client_id = ?`, hashToken(token), targetClientID).
			Scan(&requestID, &p.Client, &subject, &res, &scope, &e.Account, &e.Client, &e.Grant, &expires, &fixedClient, &fixedGrant)
		if errors.Is(err, sql.ErrNoRows) {
			return features.ErrBearerInvalid
		} else if err != nil {
			return err
		}
		if expires <= s.now().Unix() || res != resource {
			return features.ErrBearerInvalid
		}
		current, err := s.Epochs(ctx, p.Client, subject)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && current != e) {
			return features.ErrBearerInvalid
		} else if err != nil {
			return err
		}
		te, err := s.targetEpochs(ctx, targetClientID, resource, subject)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (te.Client != fixedClient || te.Grant != fixedGrant)) {
			return features.ErrBearerInvalid
		} else if err != nil {
			return err
		}
		if p.Generation, err = agentGeneration(e, te, requestID); err != nil {
			return err
		}
		p.Scopes = strings.Fields(scope)
		return nil
	}()
	if err != nil {
		return features.AgentPrincipal{}, "", err
	}
	return p, subject, nil
}

// migrateAgentTargets は、連携先のMCPのための列と索引を、無ければ1つのトランザクションで足します。
// migrationSQL とロールの移行の後に呼びます。2回目の起動では何もしません。今の行は、足した列がNULLのまま有効です。
// 不変条件: AUTH-INV-31
func migrateAgentTargets(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range targetColumns {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", c.table, c.column).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		ddl := targetColumnDDL(c.table, c.column)
		if ddl == "" {
			return fmt.Errorf("no statement for %s.%s", c.table, c.column)
		}
		if _, err := tx.ExecContext(ctx, targetColumnDDL(c.table, c.column)); err != nil {
			return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
		}
	}
	if _, err := tx.ExecContext(ctx, agentResourceIndex); err != nil {
		return err
	}
	return tx.Commit()
}
