package shop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// stripeAPIVersion は、要求の Stripe-Version の見出しで固定する Stripe の API の版です（PS-20。鍵の既定の版に任せない）。
const stripeAPIVersion = "2026-09-30.endive"

// defaultStripeTimeout は、Stripe への1回の要求の時間切れです（DD-8）。
const defaultStripeTimeout = 5 * time.Second

// maxStripeResponseBytes は、Stripe の応答の本文を読む上限です。
const maxStripeResponseBytes = 1 << 20

// stripeClient は、Stripe の API を標準の net/http で呼びます（go.mod を変えない）。
// 鍵と応答の本文は、記録にもエラーの文にも出しません。
type stripeClient struct {
	base   string
	secret string
	http   *http.Client
}

func newStripeClient(base, secret string, timeout time.Duration) *stripeClient {
	return &stripeClient{base: strings.TrimRight(base, "/"), secret: secret, http: &http.Client{Timeout: timeout}}
}

// stripeError は、Stripe への要求の失敗です。Kind は失敗の種類の語（logging.go の一覧）、Status は相手の状態コード（あれば）、
// Code は Stripe の短いエラーのコード（英小文字と _ の64文字まで。外れたら空）です。
type stripeError struct {
	Kind   string
	Status int
	Code   string
}

func (e *stripeError) Error() string { return "stripe " + e.Kind }

// checkoutSession は、Stripe の決済の画面の、サイトが読む欄です。届け先・メールアドレス・電話番号は読みません。
type checkoutSession struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	AmountTotal int    `json:"amount_total"`
	Currency    string `json:"currency"`
	ExpiresAt   int64  `json:"expires_at"`
	Status      string `json:"status"`
}

// createSession は、決済の画面を作ります（POST /v1/checkout/sessions）。冪等キーは注文番号から作ります（PS-23。個人の情報を入れない）。
func (c *stripeClient) createSession(ctx context.Context, idempotencyKey string, form url.Values) (checkoutSession, error) {
	var s checkoutSession
	err := c.post(ctx, "/v1/checkout/sessions", idempotencyKey, form, &s)
	return s, err
}

// expireSession は、開いている決済の画面を終わらせます（POST /v1/checkout/sessions/{id}/expire。PS-38）。
func (c *stripeClient) expireSession(ctx context.Context, id string) (checkoutSession, error) {
	var s checkoutSession
	if !stripeObjectID.MatchString(id) {
		return s, &stripeError{Kind: kindUnexpected}
	}
	err := c.post(ctx, "/v1/checkout/sessions/"+id+"/expire", "", url.Values{}, &s)
	return s, err
}

// readSession は、決済の画面の状態を読みます（GET /v1/checkout/sessions/{id}。DD-8 の手順2）。
func (c *stripeClient) readSession(ctx context.Context, id string) (checkoutSession, error) {
	var s checkoutSession
	if !stripeObjectID.MatchString(id) {
		return s, &stripeError{Kind: kindUnexpected}
	}
	err := c.send(ctx, http.MethodGet, "/v1/checkout/sessions/"+id, "", nil, &s)
	return s, err
}

// sessionPayment は、支払いの反映のために Stripe から読み直す欄です。届け先は都道府県だけを読み、
// 氏名・ほかの住所・メールアドレス・電話番号は欄を持ちません（SHOP-INV-29）。
type sessionPayment struct {
	ID            string            `json:"id"`
	Status        string            `json:"status"`
	PaymentStatus string            `json:"payment_status"`
	PaymentIntent string            `json:"payment_intent"`
	Metadata      map[string]string `json:"metadata"`
	Collected     struct {
		Shipping struct {
			Address struct {
				State string `json:"state"`
			} `json:"address"`
		} `json:"shipping_details"`
	} `json:"collected_information"`
}

// state は、届け先の都道府県です。届け先が無ければ空です。
func (p sessionPayment) state() string { return p.Collected.Shipping.Address.State }

// readPayment は、決済の画面の支払いの状態を読み直します（GET /v1/checkout/sessions/{id}）。頼んだ画面の応答でなければ失敗にします。
func (c *stripeClient) readPayment(ctx context.Context, id string) (sessionPayment, error) {
	var s sessionPayment
	if !stripeObjectID.MatchString(id) {
		return s, &stripeError{Kind: kindUnexpected}
	}
	if err := c.send(ctx, http.MethodGet, "/v1/checkout/sessions/"+id, "", nil, &s); err != nil {
		return s, err
	}
	if s.ID != id {
		return s, &stripeError{Kind: kindUnexpected}
	}
	return s, nil
}

// stripeObjectID は、経路に入れてよい Stripe の識別子の形です。
var stripeObjectID = regexp.MustCompile(`^[A-Za-z0-9_]{1,255}$`)

// stripeErrorCode は、記録に出してよい Stripe のエラーのコードの形です（DD-9）。
var stripeErrorCode = regexp.MustCompile(`^[a-z_]{1,64}$`)

func (c *stripeClient) post(ctx context.Context, path, idempotencyKey string, form url.Values, out any) error {
	return c.send(ctx, http.MethodPost, path, idempotencyKey, form, out)
}

// send は、Stripe に要求を1つ送り、成功の本文を out に読みます。form は POST のときだけ送ります。
func (c *stripeClient) send(ctx context.Context, method, path, idempotencyKey string, form url.Values, out any) error {
	var reqBody io.Reader
	if method == http.MethodPost {
		reqBody = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reqBody)
	if err != nil {
		return &stripeError{Kind: kindUnexpected}
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Stripe-Version", stripeAPIVersion)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &stripeError{Kind: transportKind(err)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStripeResponseBytes))
	if err != nil {
		return &stripeError{Kind: transportKind(err), Status: resp.StatusCode}
	}
	if resp.StatusCode != http.StatusOK {
		e := &stripeError{Kind: statusKind(resp.StatusCode), Status: resp.StatusCode}
		var apiErr struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &apiErr) == nil && stripeErrorCode.MatchString(apiErr.Error.Code) {
			e.Code = apiErr.Error.Code
		}
		return e
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &stripeError{Kind: kindUnexpected, Status: resp.StatusCode}
	}
	return nil
}

// transportKind は、通信の失敗を種類の語にします（時間切れ・届かない）。
func transportKind(err error) string {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return kindTimeout
	}
	return kindNetwork
}

// statusKind は、相手の状態コードを種類の語にします（DD-8 の「相手の失敗の分け方」）。
func statusKind(status int) string {
	switch {
	case status == http.StatusTooManyRequests:
		return kindRateLimited
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return kindAuth
	case status >= 500:
		return kindServer
	case status >= 400:
		return kindRejected
	default:
		return kindUnexpected
	}
}

// itoa は、Stripe の要求の欄の数字です。
func itoa(n int) string { return strconv.Itoa(n) }
