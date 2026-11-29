package federatedauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"minimal-web-kit/internal/federation"
)

// agentAnswer は、エージェントの照会の有効の応答から受け取る値です（Aの認証済みの応答）。
type agentAnswer struct {
	Subject       string
	AgentClientID string
	Scopes        []string
	Generation    string
}

// agentWire は、有効の応答の8項目です。決まった項目だけを受け付けます。
type agentWire struct {
	Active        bool   `json:"active"`
	Issuer        string `json:"iss"`
	ClientID      string `json:"client_id"`
	Resource      string `json:"resource"`
	Subject       string `json:"sub"`
	AgentClientID string `json:"agent_client_id"`
	Scope         string `json:"scope"`
	Generation    string `json:"generation"`
}

var agentWireKeys = []string{"active", "iss", "client_id", "resource", "sub", "agent_client_id", "scope", "generation"}

var (
	agentClientIDShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	generationShape    = regexp.MustCompile(`^[A-Za-z0-9.-]{1,256}$`)
)

// agentCheck は、エージェントのトークンを認証基盤に照会します（docs/plans/federated-mcp-plan.md の4.3節）。
// 有効は、200・JSON・決まった8項目で、iss・client_id・resource が既知の値と一致し、ほかの項目が形どおりのときだけ。
// 正しい形式の active:false の1項目だけが無効で、それ以外はすべて確認不能です。肯定をキャッシュしません。
// 同時の照会と障害の後の休止は、ログインの照会とは別に持ちます。トークンはログに出しません。
// 不変条件: FEDAUTH-INV-7, FEDAUTH-INV-11
func (u *upstream) agentCheck(ctx context.Context, token, resource string, scopes []string) (agentAnswer, checkResult) {
	u.mu.Lock()
	paused := u.now().Before(u.agentPauseEnd)
	u.mu.Unlock()
	if paused {
		return agentAnswer{}, checkUnavailable
	}
	select {
	case u.agentSlots <- struct{}{}:
		defer func() { <-u.agentSlots }()
	default:
		return agentAnswer{}, checkUnavailable
	}
	body, err := json.Marshal(map[string]string{"token": token, "resource": resource})
	if err != nil {
		return agentAnswer{}, checkUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.agentURL, bytes.NewReader(body))
	if err != nil {
		return agentAnswer{}, checkUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(url.QueryEscape(u.clientID), url.QueryEscape(u.secret))
	res, err := u.agentChecks.Do(req) // #nosec G107 G704 -- 送り先は設定から作った固定のURLで、federation.Client がそのURLとの完全一致だけを通す
	if err != nil {
		if ctx.Err() == nil {
			u.agentPause()
		}
		return agentAnswer{}, checkUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 {
		u.agentPause()
		return agentAnswer{}, checkUnavailable
	}
	if res.StatusCode != http.StatusOK {
		return agentAnswer{}, checkUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return agentAnswer{}, checkUnavailable
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return agentAnswer{}, checkUnavailable
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return agentAnswer{}, checkUnavailable
	}
	if len(fields) == 1 && string(fields["active"]) == "false" {
		// 重複したキーの拒否も確かめる
		var inactive struct {
			Active bool `json:"active"`
		}
		if federation.Decode(raw, &inactive) != nil {
			return agentAnswer{}, checkUnavailable
		}
		return agentAnswer{}, checkInactive
	}
	var w agentWire
	// 未知の項目・重複したキー・型の違いは拒む。項目の数で欠落も拒む（null は型が合わず拒まれる）
	if len(fields) != 8 || federation.Decode(raw, &w) != nil || !w.Active {
		return agentAnswer{}, checkUnavailable
	}
	for k, v := range fields {
		// encoding/json は項目名を大文字小文字を区別せずに当てるので、名前は完全一致で確かめる
		if !slices.Contains(agentWireKeys, k) || string(v) == "null" {
			return agentAnswer{}, checkUnavailable
		}
	}
	if w.Issuer != u.issuer || w.ClientID != u.clientID || w.Resource != resource {
		return agentAnswer{}, checkUnavailable
	}
	if w.Subject == "" || len(w.Subject) > 128 || strings.IndexFunc(w.Subject, unicode.IsControl) >= 0 ||
		!agentClientIDShape.MatchString(w.AgentClientID) || !generationShape.MatchString(w.Generation) || len(w.Scope) > 256 {
		return agentAnswer{}, checkUnavailable
	}
	got := strings.Split(w.Scope, " ")
	for i, s := range got {
		if !slices.Contains(scopes, s) || slices.Contains(got[:i], s) {
			return agentAnswer{}, checkUnavailable
		}
	}
	return agentAnswer{Subject: w.Subject, AgentClientID: w.AgentClientID, Scopes: got, Generation: w.Generation}, checkActive
}

func (u *upstream) agentPause() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.agentPauseEnd = u.now().Add(breakerPause)
}
