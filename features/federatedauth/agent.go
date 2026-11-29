package federatedauth

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
)

// errAgentUnavailable は、エージェントの照会が確認不能だったことを表します。MCPは実行せず503にします。
var errAgentUnavailable = errors.New("federatedauth: agent check unavailable")

// agentAuth は、共通認証の利用側のエージェントの認証の口です（features.AgentAuth）。トークンは認証基盤が出し、
// ここでは要求ごとに認証基盤へ照会して確かめるだけです。認可の経路とクライアントの管理は持ちません。
type agentAuth struct {
	f      *Feature
	cfg    features.AgentAuthConfig
	scopes []string
}

// AgentAuth は、エージェントの認証の口を返します（features.AgentAuthProvider）。docs/plans/federated-mcp-plan.md の4.4節。
func (f *Feature) AgentAuth(cfg features.AgentAuthConfig) (features.AgentAuth, error) {
	if !strings.HasPrefix(cfg.Path, "/") || strings.ContainsAny(cfg.Path, "?#") || len(cfg.Scopes) == 0 {
		return nil, errors.New("federatedauth: invalid agent resource")
	}
	a := &agentAuth{f: f, cfg: cfg}
	for _, s := range cfg.Scopes {
		a.scopes = append(a.scopes, s.Name)
	}
	return a, nil
}

// Resource は、このシステムのMCPのURLです。
func (a *agentAuth) Resource() string { return a.f.cfg.Origin + a.cfg.Path }

// Origin は、このシステムのオリジンです。
func (a *agentAuth) Origin() string { return a.f.cfg.Origin }

// AuthorizationServers は、トークンを出す認証基盤です。
func (a *agentAuth) AuthorizationServers() []string { return []string{a.f.cfg.Issuer} }

// ClientsManagedAt は、クライアントを管理する認証基盤のオリジンです。
func (a *agentAuth) ClientsManagedAt() string { return a.f.cfg.Issuer }

// RegisterAgentRoutes は何も足しません（認可の経路は認証基盤にある）。
func (a *agentAuth) RegisterAgentRoutes(*web.IsolatedMux) {}

// VerifyBearer は、要求ごとに認証基盤へ照会し、有効なら、このシステムのアカウントを (issuer, sub) で引いて、
// そのロールで持ち主を作ります。アカウントが無い・停止中、正しい無効の応答は features.ErrBearerInvalid（401）、
// 確認不能は errAgentUnavailable（503）です。肯定の結果はキャッシュしません。
// 不変条件: FEDAUTH-INV-11
func (a *agentAuth) VerifyBearer(ctx context.Context, token, resource string) (features.AgentPrincipal, error) {
	if token == "" || len(token) > 128 || resource != a.Resource() {
		return features.AgentPrincipal{}, features.ErrBearerInvalid
	}
	answer, result := a.f.upstream.agentCheck(ctx, token, resource, a.scopes)
	switch result {
	case checkInactive:
		return features.AgentPrincipal{}, features.ErrBearerInvalid
	case checkUnavailable:
		return features.AgentPrincipal{}, errAgentUnavailable
	}
	var id int64
	var role string
	var disabled sql.NullInt64
	err := a.f.store.db.QueryRowContext(ctx,
		"SELECT id, role, disabled_at FROM federated_accounts WHERE issuer = ? AND sub = ?", a.f.store.issuer, answer.Subject).Scan(&id, &role, &disabled)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && disabled.Valid) {
		return features.AgentPrincipal{}, features.ErrBearerInvalid
	} else if err != nil {
		return features.AgentPrincipal{}, err
	}
	return features.AgentPrincipal{AccountID: id, Client: answer.AgentClientID, Role: features.Role(role), Scopes: answer.Scopes, Generation: answer.Generation}, nil
}

// クライアントの管理は認証基盤で行います（MCP-INV-10）。

// AgentClients は features.ErrAgentManagedElsewhere を返します。
func (a *agentAuth) AgentClients(context.Context) ([]features.AgentClient, error) {
	return nil, features.ErrAgentManagedElsewhere
}

// AgentClient は features.ErrAgentManagedElsewhere を返します。
func (a *agentAuth) AgentClient(context.Context, string) (features.AgentClient, error) {
	return features.AgentClient{}, features.ErrAgentManagedElsewhere
}

// AddAgentClient は features.ErrAgentManagedElsewhere を返します。
func (a *agentAuth) AddAgentClient(context.Context, string, string, int64) (features.AgentClient, error) {
	return features.AgentClient{}, features.ErrAgentManagedElsewhere
}

// SetAgentClientEnabled は features.ErrAgentManagedElsewhere を返します。
func (a *agentAuth) SetAgentClientEnabled(context.Context, string, bool) error {
	return features.ErrAgentManagedElsewhere
}

// SetAgentGrant は features.ErrAgentManagedElsewhere を返します。
func (a *agentAuth) SetAgentGrant(context.Context, string, int64, bool) error {
	return features.ErrAgentManagedElsewhere
}
