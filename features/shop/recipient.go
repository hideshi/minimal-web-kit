package shop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// recipient は、開いた画面に1度だけ出す届け先（手渡しの注文では連絡先）です。使うたびに Stripe から読み、
// 保存する関数・記録・エラーに渡しません。書式の出力と記録は、どれも伏せた語になります。
// 不変条件: SHOP-INV-29
type recipient struct {
	Name     string
	Postal   string
	State    string // 地域を比べるのに使う
	Address  string // 都道府県から番地まで
	Building string
	Phone    string
	Email    string
}

const redactedRecipient = "[redacted]"

// Format は、fmt のどの書式でも値を伏せます（エラーの文に混ざるのを防ぐ）。
func (recipient) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, redactedRecipient) }

// Format と LogValue は、比べるために読んだ届け先も同じく伏せます。
func (addressee) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, redactedRecipient) }

func (addressee) LogValue() slog.Value { return slog.StringValue(redactedRecipient) }

// LogValue は、記録に出る値を伏せます。
func (recipient) LogValue() slog.Value { return slog.StringValue(redactedRecipient) }

// sessionRecipient は、届け先を読むときの、決済の画面の応答の欄です。
type sessionRecipient struct {
	ID        string `json:"id"`
	Collected struct {
		Shipping struct {
			Name    string `json:"name"`
			Address struct {
				Country string `json:"country"`
				Postal  string `json:"postal_code"`
				State   string `json:"state"`
				City    string `json:"city"`
				Line1   string `json:"line1"`
				Line2   string `json:"line2"`
			} `json:"address"`
		} `json:"shipping_details"`
	} `json:"collected_information"`
	Customer struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Phone string `json:"phone"`
	} `json:"customer_details"`
}

// sessionRecipient は、決済の画面の届け先と連絡先の欄を読みます（GET /v1/checkout/sessions/{id}）。頼んだ画面の応答でなければ失敗です。
func (c *stripeClient) sessionRecipient(ctx context.Context, id string) (sessionRecipient, error) {
	var s sessionRecipient
	if !stripeObjectID.MatchString(id) {
		return s, &stripeError{Kind: kindUnexpected}
	}
	if err := c.send(ctx, http.MethodGet, "/v1/checkout/sessions/"+id, "", nil, &s); err != nil {
		return sessionRecipient{}, err
	}
	if s.ID != id {
		return sessionRecipient{}, &stripeError{Kind: kindUnexpected}
	}
	return s, nil
}

// errNoMailAddress は、Stripe の応答に、宛先に使えるメールアドレスが1つ無いことです。
var errNoMailAddress = fmt.Errorf("shop: no mail address: %w", &stripeError{Kind: kindUnexpected})

// readMailAddress は、メールを送る直前に、宛先のメールアドレスだけを読みます。
// 不変条件: SHOP-INV-45
func (c *stripeClient) readMailAddress(ctx context.Context, id string) (string, error) {
	s, err := c.sessionRecipient(ctx, id)
	if err != nil {
		return "", err
	}
	if !mailAddress(s.Customer.Email) {
		return "", errNoMailAddress
	}
	return s.Customer.Email, nil
}

// errNoAddressee は、Stripe の応答に、比べるのに要る氏名か番地が無いことです。待っても直りません。
var errNoAddressee = fmt.Errorf("shop: no addressee: %w", &stripeError{Kind: kindUnexpected})

// neverReadable は、届け先を読めない失敗が、待っても直らないもの（氏名か番地が無い、決済の画面が Stripe に無い）かです。
func neverReadable(err error) bool {
	var e *stripeError
	return errors.Is(err, errNoAddressee) || errors.As(err, &e) && e.Status == http.StatusNotFound
}

// readAddressee は、同じ送り状番号の照らし合わせのために、届け先の氏名と住所だけを読みます。氏名か番地が無ければ、読めなかったことにします。
// 不変条件: SHOP-INV-29、SHOP-INV-66
func (c *stripeClient) readAddressee(ctx context.Context, id string) (addressee, error) {
	s, err := c.sessionRecipient(ctx, id)
	if err != nil {
		return addressee{}, err
	}
	to := s.Collected.Shipping
	a := addressee{Name: to.Name, Country: to.Address.Country, Postal: to.Address.Postal, State: to.Address.State, City: to.Address.City, Line1: to.Address.Line1, Line2: to.Address.Line2}
	if !a.complete() {
		return addressee{}, errNoAddressee
	}
	return a, nil
}

// readRecipient は、決済の画面の届け先と連絡先を読みます。
// 頼んだ画面の応答でないか、住所の要る注文に住所が無い（手渡しでは連絡先が何も無い）ときは、読めなかったことにします。
// 不変条件: SHOP-INV-29、SHOP-INV-35
func (c *stripeClient) readRecipient(ctx context.Context, id string, needsAddress bool) (recipient, error) {
	s, err := c.sessionRecipient(ctx, id)
	if err != nil {
		return recipient{}, err
	}
	r := recipient{Name: s.Customer.Name, Phone: s.Customer.Phone, Email: s.Customer.Email}
	readable := r != recipient{}
	if needsAddress {
		to := s.Collected.Shipping
		r.Name, r.Postal, r.State = to.Name, to.Address.Postal, to.Address.State
		r.Address, r.Building = joinAddress(to.Address.State, to.Address.City, to.Address.Line1), to.Address.Line2
		readable = r.Postal+r.Address != ""
	}
	if !readable {
		return recipient{}, &stripeError{Kind: kindUnexpected}
	}
	return r, nil
}

// joinAddress は、住所の部分を日本の書き方で詰めてつなぎます。前の部分がローマ字か数字で終わるときだけ、空白を入れます。
func joinAddress(parts ...string) string {
	var b strings.Builder
	spaced := false
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if spaced {
			b.WriteByte(' ')
		}
		b.WriteString(p)
		spaced = p[len(p)-1] < 0x80
	}
	return b.String()
}
