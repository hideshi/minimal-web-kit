package shop

import (
	"context"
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

// LogValue は、記録に出る値を伏せます。
func (recipient) LogValue() slog.Value { return slog.StringValue(redactedRecipient) }

// sessionRecipient は、届け先を読むときの、決済の画面の応答の欄です。
type sessionRecipient struct {
	ID        string `json:"id"`
	Collected struct {
		Shipping struct {
			Name    string `json:"name"`
			Address struct {
				Postal string `json:"postal_code"`
				State  string `json:"state"`
				City   string `json:"city"`
				Line1  string `json:"line1"`
				Line2  string `json:"line2"`
			} `json:"address"`
		} `json:"shipping_details"`
	} `json:"collected_information"`
	Customer struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Phone string `json:"phone"`
	} `json:"customer_details"`
}

// readRecipient は、決済の画面の届け先と連絡先を読みます（GET /v1/checkout/sessions/{id}）。
// 頼んだ画面の応答でないか、住所の要る注文に住所が無い（手渡しでは連絡先が何も無い）ときは、読めなかったことにします。
// 不変条件: SHOP-INV-29、SHOP-INV-35
func (c *stripeClient) readRecipient(ctx context.Context, id string, needsAddress bool) (recipient, error) {
	if !stripeObjectID.MatchString(id) {
		return recipient{}, &stripeError{Kind: kindUnexpected}
	}
	var s sessionRecipient
	if err := c.send(ctx, http.MethodGet, "/v1/checkout/sessions/"+id, "", nil, &s); err != nil {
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
	if s.ID != id || !readable {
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
