package oidcop

import (
	"errors"
	"net/http"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/internal/federation"
	"minimal-web-kit/internal/web"
)

// agentCheckRequest は、連携先が送るエージェントの照会です（docs/domain/federatedauth.md の契約）。
type agentCheckRequest struct {
	Token    string `json:"token"`
	Resource string `json:"resource"`
}

// agentCheckResponse は、有効のときの応答です。8項目だけを返します。
type agentCheckResponse struct {
	Active        bool   `json:"active"`
	Issuer        string `json:"iss"`
	ClientID      string `json:"client_id"`
	Resource      string `json:"resource"`
	Subject       string `json:"sub"`
	AgentClientID string `json:"agent_client_id"`
	Scope         string `json:"scope"`
	Generation    string `json:"generation"`
}

// agentCheck は、連携先のMCPの要求ごとに、エージェントのトークンを確かめます。連携先の資格情報（Basic認証）が必須で、
// 有効なのは、トークンの対象がその連携先で、resource がその連携先の agent_resource と一致し、トークンと連携先の世代が
// 今の値と同じときだけ。無効は `active:false` だけを返し、理由を区別しません。トークン・sub をログに出しません。
// 不変条件: FEDAUTH-INV-6, FEDAUTH-INV-10
func (f *Feature) agentCheck(w http.ResponseWriter, r *http.Request) {
	id, _, err := f.clientCredentials(r)
	if errors.Is(err, auth.ErrFederationInvalid) {
		federation.JSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	} else if err != nil {
		f.logger.Error("oidc agent check unavailable", "stage", "credentials", web.RequestIDAttr(w))
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
		return
	}
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	body, err := federation.Body(r, 4<<10)
	var q agentCheckRequest
	if err != nil || federation.Decode(body, &q) != nil || q.Token == "" || len(q.Token) > 128 || q.Resource == "" || len(q.Resource) > 512 {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	p, subject, err := f.store.VerifyTargetAgentToken(r.Context(), q.Token, q.Resource, id)
	if errors.Is(err, features.ErrBearerInvalid) {
		federation.JSON(w, http.StatusOK, federation.CheckResponse{Active: false})
		return
	} else if err != nil {
		// 確認できない（要求のIDから世代を作れないときを含む）。有効と答えない。記録は決まった分類だけで、エラーの文面を出さない
		f.logger.Error("oidc agent check unavailable", "stage", "verify", web.RequestIDAttr(w))
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
		return
	}
	federation.JSON(w, http.StatusOK, agentCheckResponse{
		Active: true, Issuer: f.cfg.Issuer, ClientID: id, Resource: q.Resource, Subject: subject,
		AgentClientID: p.Client, Scope: strings.Join(p.Scopes, " "), Generation: p.Generation,
	})
}
