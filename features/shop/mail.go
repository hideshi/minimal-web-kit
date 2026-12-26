package shop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// 送信サービスへの送信。Cloudflare Email Service と SendGrid は、標準の net/http で API を呼びます（Gmail は mail_gmail.go）。
// 応答の本文は、Cloudflare が受け付けたときの不達の有無だけを見ます（undelivered）。
// 宛先・本文・鍵は、記録にもエラーの文にも出しません。

// 送信サービス（CL-5）。
const (
	providerCloudflare = "cloudflare"
	providerSendGrid   = "sendgrid"
	providerGmail      = "gmail"
)

// defaultMailTimeout は、送信サービスへの1回の要求の時間切れです（DD-7）。実行の権利（mailLeaseSeconds）より短くします。
const defaultMailTimeout = 10 * time.Second

// maxMailReply は、送信サービスの応答の本文を読む上限です。
const maxMailReply = 64 << 10

// maxMailWait は、送信サービスが示した待ち時間（Retry-After）に従う上限です。
const maxMailWait = 24 * time.Hour

// mailSettings は、送信サービスの設定です（S-11）。ログには値を出しません。
// 不変条件: SHOP-INV-46
type mailSettings struct {
	provider  string
	key       string // 送信の API の鍵。Gmail ではアプリパスワード
	accountID string // Cloudflare のアカウントの識別子（送信の API の経路に要る）
	apiBase   string // 空なら、送信サービスの本番の接続先。Gmail では「ホスト:ポート」
}

// LogValue は、鍵と識別子を伏せます。
func (mailSettings) LogValue() slog.Value { return slog.StringValue("[redacted]") }

// mailMessage は、送る1通です。
type mailMessage struct{ To, From, Subject, Text string }

// LogValue は、宛先と本文を伏せます。
// 不変条件: SHOP-INV-45
func (mailMessage) LogValue() slog.Value { return slog.StringValue("[redacted]") }

// mailError は、送信サービスへの要求の失敗です。Kind は種類の語（logging.go の一覧）、Status は相手の状態コード（あれば。Gmail では SMTP の応答の番号）、
// Wait は、間隔より長くあける待ち時間（429 で相手が示したか、Gmail の1日の上限のとき。無ければ 0）です。
type mailError struct {
	Kind   string
	Status int
	Wait   time.Duration
}

func (e *mailError) Error() string { return "mail " + e.Kind }

// temporary は、時間をおけば直りうる失敗（接続できない・時間切れ・409・429・5xx と、運営者が直しうる鍵や設定の誤りの 401・403・404）かです。
// ほかは恒久的とします（CL-7）。
// 不変条件: SHOP-INV-44
func (e *mailError) temporary() bool {
	switch e.Kind {
	case kindNetwork, kindTimeout, kindRateLimited, kindServer, kindAuth:
		return true
	}
	return e.Status == http.StatusConflict || e.Status == http.StatusNotFound
}

// shared は、残りの行でも同じになる失敗かです。404 は、接続先かアカウントの識別子の誤りで返ります。
func (e *mailError) shared() bool {
	return sharedFailure(e.Kind) || e.Status == http.StatusNotFound
}

// mailClient は、選んだ送信サービスの呼び手です。
type mailClient interface {
	// send は、1通を送信サービスに渡します。受け付けられなければ mailError を返します。
	send(ctx context.Context, msg mailMessage) *mailError
}

// newMailClient は、選んだ送信サービスの呼び手を作ります。timeout が 0 なら、送信サービスごとの既定の時間切れです。
func newMailClient(s mailSettings, timeout time.Duration, now func() time.Time) mailClient {
	if s.provider == providerGmail {
		return newGmailMailer(s, cmp.Or(timeout, gmailTimeout), now)
	}
	return newMailer(s, cmp.Or(timeout, defaultMailTimeout), now)
}

// mailer は、API で送る送信サービス（Cloudflare と SendGrid）の呼び手です。
type mailer struct {
	url      string
	key      string
	accepted int // 受け付けたことを表す状態コード（届いたことではない）
	encode   func(mailMessage) any
	bounced  func(io.Reader) bool // 受け付けた応答の本文が、宛先に届かなかったことを示すか。nil なら本文を読まない
	http     *http.Client
	now      func() time.Time // Retry-After の日時を待ち時間に直す
}

func newMailer(s mailSettings, timeout time.Duration, now func() time.Time) *mailer {
	m := &mailer{key: s.key, now: now, http: &http.Client{Timeout: timeout,
		// 転送には従わない（宛先と本文を、設定した送信サービスのほかへ渡さない）
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	base := s.apiBase
	switch s.provider {
	case providerSendGrid:
		if base == "" {
			base = "https://api.sendgrid.com"
		}
		m.url, m.accepted, m.encode = base+"/v3/mail/send", http.StatusAccepted, sendGridBody
	default:
		if base == "" {
			base = "https://api.cloudflare.com"
		}
		m.url, m.accepted, m.encode = base+"/client/v4/accounts/"+s.accountID+"/email/sending/send", http.StatusOK, cloudflareBody
		m.bounced = undelivered
	}
	return m
}

// cloudflareBody は、Cloudflare Email Service の送信の要求の本文です（PS-30）。
func cloudflareBody(m mailMessage) any {
	return map[string]string{"to": m.To, "from": m.From, "subject": m.Subject, "text": m.Text}
}

// undelivered は、Cloudflare の応答の本文が、宛先に届かなかったこと（恒久的な不達か、送信停止の一覧で落とされた）を示すかです（PS-30）。
// 1通の宛先は1つなので、有無だけを見て、宛先の値は取り出しません。本文を読めなければ、受け付けられたとして扱います
// （失敗にして知らせ直すと、届いたお客さんに2通目が行きうる）。
func undelivered(r io.Reader) bool {
	var reply struct {
		Result struct {
			Bounced    []json.RawMessage `json:"permanent_bounces"`
			Suppressed []json.RawMessage `json:"suppressed_recipients"`
		} `json:"result"`
	}
	if err := json.NewDecoder(r).Decode(&reply); err != nil {
		return false
	}
	return len(reply.Result.Bounced)+len(reply.Result.Suppressed) > 0
}

// sendGridBody は、SendGrid の v3 Mail Send の要求の本文です（PS-35）。開封とリンクの追跡と、配信停止の文の付け足しは止めます。
func sendGridBody(m mailMessage) any {
	type address struct {
		Email string `json:"email"`
	}
	off := map[string]bool{"enable": false}
	return map[string]any{
		"personalizations":  []any{map[string]any{"to": []address{{m.To}}}},
		"from":              address{m.From},
		"subject":           m.Subject,
		"content":           []any{map[string]string{"type": "text/plain", "value": m.Text}},
		"tracking_settings": map[string]any{"click_tracking": map[string]bool{"enable": false, "enable_text": false}, "open_tracking": off, "subscription_tracking": off},
	}
}

// send は、1通を送信サービスに渡します。受け付けられなければ mailError を返します。
func (m *mailer) send(ctx context.Context, msg mailMessage) *mailError {
	body, err := json.Marshal(m.encode(msg))
	if err != nil {
		return &mailError{Kind: kindInternal}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url, bytes.NewReader(body))
	if err != nil {
		return &mailError{Kind: kindInternal}
	}
	req.Header.Set("Authorization", "Bearer "+m.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.http.Do(req)
	if err != nil {
		return &mailError{Kind: transportKind(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode == m.accepted {
		if m.bounced != nil && m.bounced(io.LimitReader(resp.Body, maxMailReply)) {
			return &mailError{Kind: mailUndelivered, Status: resp.StatusCode}
		}
		return nil
	}
	e := &mailError{Kind: statusKind(resp.StatusCode), Status: resp.StatusCode}
	if e.Kind == kindRateLimited {
		e.Wait = max(retryAfter(resp.Header.Get("Retry-After"), m.now()), untilReset(resp.Header.Get("X-RateLimit-Reset"), m.now()))
	}
	return e
}

// retryAfter は、Retry-After の見出し（秒の数か日時）を待ち時間にします。読めなければ 0、長すぎれば maxMailWait です。
func retryAfter(value string, now time.Time) time.Duration {
	var wait time.Duration
	if at, err := http.ParseTime(value); err == nil {
		wait = at.Sub(now)
	} else if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		wait = time.Duration(min(n, int64(maxMailWait/time.Second))) * time.Second
	}
	return max(0, min(wait, maxMailWait))
}

// untilReset は、X-RateLimit-Reset の見出し（制限が戻る時刻。UNIX 秒。SendGrid。PS-36）までの待ち時間です。読めないか過ぎていれば 0、長すぎれば maxMailWait です。
func untilReset(value string, now time.Time) time.Duration {
	at, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return time.Duration(max(0, min(at-now.Unix(), int64(maxMailWait/time.Second)))) * time.Second
}

// mailAddress は、宛先か差出人に使える1つのメールアドレスの形かです。空白・制御文字・名前つきの形・複数のアドレスを断ります。
// @ の前に点が続く昔の携帯電話のアドレスも通すので、net/mail の厳しい形は使いません。
func mailAddress(s string) bool {
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || domain == "" || len(s) > 254 || strings.ContainsAny(s, `,;:<>()[]"\`) || strings.Contains(domain, "@") {
		return false
	}
	for _, r := range s {
		if r == unicode.ReplacementChar || unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
