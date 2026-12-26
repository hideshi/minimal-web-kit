package test

// Stripe の通知の受け口（POST /shop/stripe/webhook。TASK-9）の試験です。通知は、偽の Stripe が署名を付けて送る形を作ります（PS-24）。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/internal/notify"
	"minimal-web-kit/internal/store"
)

const (
	webhookPath     = "/shop/stripe/webhook"
	eventCompleted  = "checkout.session.completed"
	maxWebhookBytes = 64 << 10
)

// eventBody は、通知の本文です。本物と同じく、決済の画面の中身（届け先・連絡先を含む）も入れます。
func (e *checkoutShop) eventBody(eventID, kind, sessionID string) string {
	e.t.Helper()
	e.stripe.mu.Lock()
	object := e.stripe.sessionBody(sessionID)
	e.stripe.mu.Unlock()
	b, err := json.Marshal(map[string]any{"id": eventID, "object": "event", "type": kind, "data": map[string]any{"object": object}})
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// stripeSignature は、Stripe-Signature の見出しの値です（時刻.本文 の HMAC-SHA256。PS-24）。
func stripeSignature(secret string, at int64, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.%s", at, body)
	return fmt.Sprintf("t=%d,v1=%s", at, hex.EncodeToString(mac.Sum(nil)))
}

// deliverRaw は、署名の見出しを決めて通知を送ります。signature が空なら見出しを付けません。
func (e *checkoutShop) deliverRaw(body, signature string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, webhookPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if signature != "" {
		req.Header.Set("Stripe-Signature", signature)
	}
	w := httptest.NewRecorder()
	e.run.routes.ServeHTTP(w, req)
	return w
}

// deliver は、署名の正しい通知を送ります。
func (e *checkoutShop) deliver(body string) *httptest.ResponseRecorder {
	return e.deliverRaw(body, stripeSignature(shopTestWebhookSecret, e.now.Unix(), body))
}

// completed は、決済の画面が支払われた通知を送り、応答の状態コードを確かめます。
func (e *checkoutShop) completed(eventID, sessionID string, want int) {
	e.t.Helper()
	e.stripe.setState(sessionID, "complete")
	if w := e.deliver(e.eventBody(eventID, eventCompleted, sessionID)); w.Code != want || w.Body.Len() != 0 {
		e.t.Fatalf("webhook = %d %q, want %d and no body", w.Code, w.Body.String(), want)
	}
}

func (e *checkoutShop) paid() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_orders WHERE status = 'paid'")
}

func (e *checkoutShop) events() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_stripe_events")
}

// orderNumber は、決済の画面の識別子の注文番号です。
func (e *checkoutShop) orderNumber(sessionID string) string {
	e.t.Helper()
	var n string
	if err := e.run.db.QueryRow(`SELECT number FROM shop_orders WHERE stripe_session_id = ?`, sessionID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// newPendingShop は、A×1・宅配便・東京都の決済待ちの注文が1つ（cs_test_1）あるサーバーです。
func newPendingShop(t *testing.T, o checkoutOpts) (*checkoutShop, *shopBrowser) {
	t.Helper()
	e := newCheckoutShop(t, o)
	b := e.browser()
	b.add(e.it.A, "1")
	e.startedCheckout(b)
	return e, b
}

// TestShopWebhook_CompletedMarksPaid は、署名の正しい支払い完了の通知で注文が支払い済みになり、カートが空になることを確かめます
// （TC-92 の一覧の表示を除く部分、TC-105、TC-111、TC-182 の L-4）。
// 不変条件: SHOP-INV-24、SHOP-INV-27、SHOP-INV-63
func TestShopWebhook_CompletedMarksPaid(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	other := e.browser()
	other.add(e.it.A, "2")
	number := e.orderNumber("cs_test_1")
	e.completed("evt_1", "cs_test_1", http.StatusOK)

	var status, intent string
	var review, paidAt, total int
	var owner *string
	if err := e.run.db.QueryRow(`SELECT status, stripe_payment_intent_id, needs_review, paid_at, total_yen, owner_id FROM shop_orders`).Scan(&status, &intent, &review, &paidAt, &total, &owner); err != nil {
		t.Fatal(err)
	}
	if status != "paid" || intent != "pi_cs_test_1" || review != 0 || int64(paidAt) != e.now.Unix() || total != 3800 || owner == nil {
		t.Errorf("order = %s %s review %d paid_at %d total %d owner %v", status, intent, review, paidAt, total, owner != nil)
	}
	if len(b.lines()) != 0 || other.lines()[e.it.A] != 2 {
		t.Errorf("carts = %v, %v", b.lines(), other.lines())
	}
	if e.stripe.readCount() != 1 {
		t.Fatalf("reads = %d", e.stripe.readCount())
	}
	read := e.stripe.reads[0]
	if read.path != "/v1/checkout/sessions/cs_test_1" || read.header.Get("Stripe-Version") != "2026-09-30.endive" {
		t.Errorf("read %s with version %q", read.path, read.header.Get("Stripe-Version"))
	}
	paid := e.logLines("shop order paid")
	if len(paid) != 1 || !strings.Contains(paid[0], "order="+number) || !strings.Contains(paid[0], "review=false") {
		t.Errorf("L-4 = %q", paid)
	}
	for _, msg := range []string{"shop payment without order", "shop webhook rejected", "shop webhook failed"} {
		if n := len(e.logLines(msg)); n != 0 {
			t.Errorf("%s lines = %d", msg, n)
		}
	}
	if strings.Contains(e.run.logs.String(), "cs_test_1") {
		t.Error("the log has the checkout session id")
	}
}

// TestShopWebhook_RejectsBadSignature は、署名が無い・誤り・古い・先の時刻・本文の違う通知で何も変わらないことを確かめます
// （TC-93、TC-182 の L-3）。
// 不変条件: SHOP-INV-24
func TestShopWebhook_RejectsBadSignature(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	e.stripe.setState("cs_test_1", "complete")
	body := e.eventBody("evt_1", eventCompleted, "cs_test_1")
	now := e.now.Unix()
	good := stripeSignature(shopTestWebhookSecret, now, body)
	hexOf := strings.TrimPrefix(good[strings.Index(good, "v1="):], "v1=")
	cases := []struct {
		name, body, signature, reason string
	}{
		{"見出しが無い", body, "", "signature"},
		{"違う秘密", body, stripeSignature("whsec_other", now, body), "signature"},
		{"5分と1秒前", body, stripeSignature(shopTestWebhookSecret, now-301, body), "timestamp"},
		{"5分と1秒先", body, stripeSignature(shopTestWebhookSecret, now+301, body), "timestamp"},
		{"本文を1文字変えた", strings.Replace(body, "evt_1", "evt_2", 1), good, "signature"},
		{"時刻だけ書き換えた", body, fmt.Sprintf("t=%d,v1=%s", now-1, hexOf), "signature"},
		{"時刻が無い", body, "v1=" + hexOf, "signature"},
		{"v1 が無い", body, fmt.Sprintf("t=%d,v0=%s", now, hexOf), "signature"},
		{"v1 が空", body, fmt.Sprintf("t=%d,v1=", now), "signature"},
		{"時刻が数字でない", body, "t=x,v1=" + hexOf, "signature"},
	}
	for i, c := range cases {
		w := e.deliverRaw(c.body, c.signature)
		if w.Code != http.StatusBadRequest || w.Body.Len() != 0 {
			t.Errorf("%s: %d %q", c.name, w.Code, w.Body.String())
		}
		lines := e.logLines("shop webhook rejected")
		if len(lines) != i+1 || !strings.Contains(lines[len(lines)-1], "reason="+c.reason) {
			t.Errorf("%s: L-3 = %q", c.name, lines)
		}
	}
	if e.pending() != 1 || e.paid() != 0 || e.events() != 0 || e.stripe.readCount() != 0 {
		t.Fatalf("pending %d, paid %d, events %d, reads %d", e.pending(), e.paid(), e.events(), e.stripe.readCount())
	}
	// ちょうど5分前は受ける。秘密の切り替えの間は v1 が2つ付くので、どれか1つが合えばよい（PS-24）
	old := stripeSignature(shopTestWebhookSecret, now-300, body)
	at, v1, _ := strings.Cut(old, ",")
	if w := e.deliverRaw(body, at+",v1="+strings.Repeat("0", 64)+",v0=ff,"+v1); w.Code != http.StatusOK || e.paid() != 1 {
		t.Errorf("exactly five minutes ago: %d, paid %d", w.Code, e.paid())
	}
}

// TestShopWebhook_AcceptsFiveMinutesAhead は、ちょうど5分先の時刻の通知を受けることを確かめます（TC-93 の境界の反対側）。
// 不変条件: SHOP-INV-24
func TestShopWebhook_AcceptsFiveMinutesAhead(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	e.stripe.setState("cs_test_1", "complete")
	body := e.eventBody("evt_1", eventCompleted, "cs_test_1")
	if w := e.deliverRaw(body, stripeSignature(shopTestWebhookSecret, e.now.Unix()+300, body)); w.Code != http.StatusOK || e.paid() != 1 {
		t.Errorf("webhook = %d, paid %d", w.Code, e.paid())
	}
}

// TestShopWebhook_SameEventTwice は、同じ出来事を2回受けても、同時に受けても、1回分だけ反映することを確かめます
// （TC-95 の送信の行を除く部分）。
// 不変条件: SHOP-INV-25
func TestShopWebhook_SameEventTwice(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	b.add(e.it.B, "1") // 支払いの後に入れた商品を、2回目の通知が消さない
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	if e.orders() != 1 || e.paid() != 1 || e.events() != 1 || e.stripe.readCount() != 2 {
		t.Errorf("orders %d, paid %d, events %d, reads %d", e.orders(), e.paid(), e.events(), e.stripe.readCount())
	}
	if n := len(e.logLines("shop order paid")); n != 1 {
		t.Errorf("L-4 lines = %d", n)
	}
	if b.lines()[e.it.B] != 1 {
		t.Error("the second delivery emptied the new cart")
	}
}

// TestShopWebhook_ConcurrentDeliveries は、同じ完了を同時に受けても1回分だけ反映することを確かめます（TC-95 の同時の形）。
// 不変条件: SHOP-INV-25
func TestShopWebhook_ConcurrentDeliveries(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{timeout: 5 * time.Second})
	e.stripe.setState("cs_test_1", "complete")
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		body := e.eventBody("evt_"+strconv.Itoa(i%2), eventCompleted, "cs_test_1")
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = e.deliver(body).Code
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Errorf("delivery %d = %d", i, c)
		}
	}
	if n := len(e.logLines("shop order paid")); n != 1 || e.paid() != 1 || e.events() != 2 {
		t.Errorf("L-4 lines %d, paid %d, events %d", n, e.paid(), e.events())
	}
}

// TestShopWebhook_SameSessionOtherEvent は、同じ決済の画面の完了を別の出来事の識別子で受けても、注文の遷移が1回だけのことを確かめます
// （TC-96 の送信の行を除く部分）。運営者が先へ進めた注文も戻しません。
// 不変条件: SHOP-INV-25
func TestShopWebhook_SameSessionOtherEvent(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET status = 'making', paid_at = 1`); err != nil {
		t.Fatal(err)
	}
	e.completed("evt_2", "cs_test_1", http.StatusOK)
	if n := e.count("SELECT count(*) FROM shop_orders WHERE status = 'making' AND paid_at = 1"); n != 1 {
		t.Error("the second event changed the order")
	}
	if n := len(e.logLines("shop order paid")); n != 1 {
		t.Errorf("L-4 lines = %d", n)
	}
	if n := len(e.logLines("shop payment without order")); n != 0 {
		t.Errorf("L-5 lines = %d", n)
	}
}

// TestShopWebhook_SaveFailureIsRetried は、保存の途中で失敗したら 500 で何も残らず、再送で反映されることを確かめます（TC-98）。
// 不変条件: SHOP-INV-25、SHOP-INV-27
func TestShopWebhook_SaveFailureIsRetried(t *testing.T) {
	for _, c := range []struct{ name, trigger string }{
		{"注文の更新", `CREATE TEMP TRIGGER fail_paid BEFORE UPDATE ON shop_orders BEGIN SELECT RAISE(ABORT, 'test'); END`},
		{"カートを空にする", `CREATE TEMP TRIGGER fail_paid BEFORE DELETE ON shop_cart_lines BEGIN SELECT RAISE(ABORT, 'test'); END`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, b := newPendingShop(t, checkoutOpts{})
			if _, err := e.run.db.Exec(c.trigger); err != nil {
				t.Fatal(err)
			}
			e.completed("evt_1", "cs_test_1", http.StatusInternalServerError)
			if e.pending() != 1 || e.events() != 0 || b.lines()[e.it.A] != 1 {
				t.Errorf("pending %d, events %d, cart %v", e.pending(), e.events(), b.lines())
			}
			failed := e.logLines("shop webhook failed")
			if len(failed) != 1 || !strings.Contains(failed[0], "stage=store") || !strings.Contains(failed[0], "kind=db") || len(e.logLines("shop order paid")) != 0 {
				t.Errorf("L-16 = %q", failed)
			}
			if _, err := e.run.db.Exec(`DROP TRIGGER fail_paid`); err != nil {
				t.Fatal(err)
			}
			e.completed("evt_1", "cs_test_1", http.StatusOK)
			if e.paid() != 1 || e.events() != 1 || len(b.lines()) != 0 {
				t.Errorf("after the retry: paid %d, events %d, cart %v", e.paid(), e.events(), b.lines())
			}
		})
	}
}

// TestShopWebhook_TrustsOnlyTheRead は、読み直しに失敗したら 500 で変えず、本文でなく読み直した値に従うことを確かめます（TC-99 の (1)(2)）。
// 不変条件: SHOP-INV-24
func TestShopWebhook_TrustsOnlyTheRead(t *testing.T) {
	t.Run("読み直しの失敗", func(t *testing.T) {
		for _, c := range []struct {
			name string
			set  func(f *fakeStripe)
			kind string
		}{
			{"500", func(f *fakeStripe) { f.readStatus = 500 }, "kind=server status=500"},
			{"別の画面の応答", func(f *fakeStripe) {
				f.readBody = `{"id":"cs_test_9","status":"complete","payment_status":"paid","metadata":{"order_number":"ORD-22222222"}}`
			}, "kind=unexpected"},
			{"形の違う応答", func(f *fakeStripe) { f.readBody = `[]` }, "kind=unexpected"},
		} {
			e, _ := newPendingShop(t, checkoutOpts{})
			e.stripe.set(c.set)
			e.completed("evt_1", "cs_test_1", http.StatusInternalServerError)
			if e.pending() != 1 || e.events() != 0 {
				t.Errorf("%s: pending %d, events %d", c.name, e.pending(), e.events())
			}
			failed := e.logLines("shop webhook failed")
			if len(failed) != 1 || !strings.Contains(failed[0], "stage=stripe_read "+c.kind) {
				t.Errorf("%s: L-16 = %q", c.name, failed)
			}
		}
	})
	t.Run("本文だけ支払い済み", func(t *testing.T) {
		e, _ := newPendingShop(t, checkoutOpts{})
		e.stripe.setState("cs_test_1", "complete")
		e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("大阪府") })
		body := e.eventBody("evt_1", eventCompleted, "cs_test_1") // payment_status は paid、届け先は大阪府
		e.stripe.set(func(f *fakeStripe) { f.paymentStatus = "unpaid" })
		if w := e.deliver(body); w.Code != http.StatusOK || e.pending() != 1 || e.paid() != 0 {
			t.Fatalf("webhook = %d, pending %d", w.Code, e.pending())
		}
		// 支払われた後の再送は、同じ識別子でも反映する。届け先は読み直した東京都に従う
		e.stripe.set(func(f *fakeStripe) { f.paymentStatus, f.shipping = "", shippingTo("東京都") })
		if w := e.deliver(body); w.Code != http.StatusOK || e.paid() != 1 {
			t.Fatalf("webhook = %d, paid %d", w.Code, e.paid())
		}
		if n := e.count("SELECT needs_review FROM shop_orders"); n != 0 {
			t.Error("the address in the body was used")
		}
	})
}

// TestShopWebhook_BodySize は、64 KiB ちょうどの本文を受け、1バイト超えると 413 で何もしないことを確かめます（TC-99 の (3)）。
func TestShopWebhook_BodySize(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	e.stripe.setState("cs_test_1", "complete")
	body := e.eventBody("evt_1", eventCompleted, "cs_test_1")
	body += strings.Repeat(" ", maxWebhookBytes-len(body)) // JSON の後の空白は読める
	if w := e.deliver(body + " "); w.Code != http.StatusRequestEntityTooLarge || w.Body.Len() != 0 {
		t.Errorf("one byte over = %d", w.Code)
	}
	rejected := e.logLines("shop webhook rejected")
	if len(rejected) != 1 || !strings.Contains(rejected[0], "reason=size") || e.stripe.readCount() != 0 || e.paid() != 0 {
		t.Errorf("L-3 = %q, reads %d, paid %d", rejected, e.stripe.readCount(), e.paid())
	}
	if w := e.deliver(body); w.Code != http.StatusOK || e.paid() != 1 {
		t.Errorf("exactly 64 KiB = %d, paid %d", w.Code, e.paid())
	}
}

// TestShopWebhook_OtherKindsAndShapes は、知らない種類の出来事を 200 で受けて何もせず、形の合わない本文を拒むことを確かめます
// （TC-99 の (4)、TC-182 の L-3 の parse）。
func TestShopWebhook_OtherKindsAndShapes(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	e.stripe.setState("cs_test_1", "complete")
	if w := e.deliver(`{"id":"evt_1","type":"customer.created","data":{"object":{"id":"cus_1"}}}`); w.Code != http.StatusOK {
		t.Errorf("unknown kind = %d", w.Code)
	}
	bad := []string{"", "x", "[]", `{"id":"evt_1","type":"checkout.session.completed"}`,
		`{"id":"","type":"checkout.session.completed","data":{"object":{"id":"cs_test_1"}}}`,
		`{"id":"evt_1","type":"checkout.session.completed","data":{"object":{"id":"../cs_test_1"}}}`}
	for _, body := range bad {
		if w := e.deliver(body); w.Code != http.StatusBadRequest {
			t.Errorf("%q = %d", body, w.Code)
		}
	}
	rejected := e.logLines("shop webhook rejected")
	if len(rejected) != len(bad) || !strings.Contains(rejected[0], "reason=parse") {
		t.Errorf("L-3 = %q", rejected)
	}
	if e.stripe.readCount() != 0 || e.pending() != 1 || e.events() != 0 {
		t.Errorf("reads %d, pending %d, events %d", e.stripe.readCount(), e.pending(), e.events())
	}
	if w := e.browser().get(webhookPath); w.Code == http.StatusOK {
		t.Errorf("GET = %d", w.Code)
	}
}

// TestShopWebhook_ReviewMark は、選んだ都道府県と届け先の都道府県が違うか確かめられない注文に、要確認の印を付けることを確かめます
// （TC-105 と、TC-106 の一覧の表示を除く部分）。
// 不変条件: SHOP-INV-28
func TestShopWebhook_ReviewMark(t *testing.T) {
	cases := []struct {
		name         string
		method, pref string
		shipping     map[string]any
		review       int
	}{
		{"同じ", "1", "13", shippingTo("東京都"), 0},
		{"同じ（ローマ字）", "1", "13", shippingTo("Tokyo"), 0},
		{"違う", "1", "13", shippingTo("大阪府"), 1},
		{"隣の都道府県", "1", "13", shippingTo("神奈川県"), 1},
		{"読めない名前", "1", "13", shippingTo("どこか"), 1},
		{"届け先が無い", "1", "13", nil, 1},
		{"住所の要らない受け取り方", "4", "", nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			e.stripe.set(func(f *fakeStripe) { f.shipping = c.shipping })
			b := e.browser()
			b.add(e.it.A, "1")
			_, form := b.ready(c.method, c.pref)
			if w := b.checkout(form); w.Code != http.StatusSeeOther {
				t.Fatalf("checkout = %d", w.Code)
			}
			e.completed("evt_1", "cs_test_1", http.StatusOK)
			if got := e.count("SELECT needs_review FROM shop_orders WHERE status = 'paid'"); got != c.review {
				t.Errorf("needs_review = %d, want %d", got, c.review)
			}
			if paid := e.logLines("shop order paid"); len(paid) != 1 || !strings.Contains(paid[0], "review="+strconv.FormatBool(c.review == 1)) {
				t.Errorf("L-4 = %q", paid)
			}
		})
	}
}

// TestShopWebhook_KeepsWhatWasNotOrdered は、支払いの反映で、注文した商品と数量の分だけをカートから減らし、
// 決済の画面を開いた後に足した分を残すことを確かめます（TC-245）。
// 不変条件: SHOP-INV-27
func TestShopWebhook_KeepsWhatWasNotOrdered(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b, other := e.browser(), e.browser()
	b.add(e.it.A, "1")
	b.add(e.it.B, "2")
	other.add(e.it.A, "2")
	e.startedCheckout(b)
	b.add(e.it.A, "2") // 1つ買う間に3つにした
	b.add(e.it.C, "1") // 注文に無い商品を足した
	if _, err := e.run.db.Exec(`UPDATE shop_cart_lines SET quantity = 1 WHERE item_id = ?`, e.it.B); err != nil {
		t.Fatal(err) // 2つ買う間に1つに減らした
	}
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	if got := b.lines(); len(got) != 2 || got[e.it.A] != 2 || got[e.it.C] != 1 {
		t.Errorf("cart = %v", got)
	}
	if got := other.lines(); len(got) != 1 || got[e.it.A] != 2 {
		t.Errorf("another owner's cart = %v", got)
	}
	// 同じ支払いの再送と、別の出来事での通知は、残った分を減らさない
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	e.completed("evt_2", "cs_test_1", http.StatusOK)
	if got := b.lines(); len(got) != 2 || got[e.it.A] != 2 || got[e.it.C] != 1 {
		t.Errorf("cart after redelivery = %v", got)
	}
}

// TestShopCheckout_PaidDuringNextCheckout は、数量を増やして「決済へ進む」の途中で前の支払いが反映され、カートに差の数が残っても、
// 古い見積もりで注文を保存しないことを確かめます（TC-246。DD-8 の手順4）。
// 不変条件: SHOP-INV-27、SHOP-INV-55
func TestShopCheckout_PaidDuringNextCheckout(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	b.add(e.it.A, "2")
	_, form := b.ready("1", "13")
	// ふつうは始め直しが前の画面を終わらせて先に止める。ここでは保存の時の比べ直し（最後の守り）だけを確かめるため、
	// 注文の所有者を一時外して始め直しを通り抜けさせ、作成の要求の間に前の支払いを反映する
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET owner_id = NULL`); err != nil {
		t.Fatal(err)
	}
	e.stripe.set(func(f *fakeStripe) {
		f.onCreate = func() {
			if _, err := e.run.db.Exec(`UPDATE shop_orders SET owner_id = (SELECT owner_id FROM shop_cart_lines LIMIT 1) WHERE stripe_session_id = 'cs_test_1'`); err != nil {
				t.Error(err)
			}
			e.completed("evt_1", "cs_test_1", http.StatusOK)
		}
	})
	if w := b.checkout(form); w.Code != http.StatusOK {
		t.Fatalf("checkout = %d", w.Code)
	}
	if e.orders() != 1 || e.paid() != 1 || b.lines()[e.it.A] != 2 {
		t.Errorf("orders %d, paid %d, cart %v", e.orders(), e.paid(), b.lines())
	}
	if len(e.pendingSessions()) != 0 {
		t.Error("a second order was saved from the old estimate")
	}
}

// webhookSink は、運営者への通知の偽の送り先です。hooks.slack.com への要求だけを受け、ほかは本来の送り方で送ります。
type webhookSink struct {
	next   http.RoundTripper
	mu     sync.Mutex
	bodies []string
}

func (s *webhookSink) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "hooks.slack.com" {
		return s.next.RoundTrip(r)
	}
	b, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.bodies = append(s.bodies, string(b))
	s.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}, Request: r}, nil
}

// newNotifiedShop は、運営者への通知を偽の送り先につないだ、決済待ちの注文が1つあるサーバーです。
// 返す関数は、通知を止めて（まとめ待ちを送り切る）、届いた本文を返します。
func newNotifiedShop(t *testing.T) (*checkoutShop, *shopBrowser, func() []string) {
	t.Helper()
	sink := &webhookSink{next: http.DefaultTransport}
	http.DefaultTransport = sink
	t.Cleanup(func() { http.DefaultTransport = sink.next })
	path := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(path, []byte("https://hooks.slack.com/services/T0/B0/TEST"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := notify.New(path, "見本の店")
	if err != nil {
		t.Fatal(err)
	}
	e, b := newPendingShop(t, checkoutOpts{wrapLog: n.Handler})
	n.Start(slog.New(slog.NewTextHandler(io.Discard, nil)))
	return e, b, func() []string {
		n.Stop()
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return sink.bodies
	}
}

// TestShopWebhook_NotifiesNewOrders は、支払い済みになった注文を、サイト名・「注文の新着」・件数だけで運営者へ知らせることを確かめます
// （TC-97、TC-107、TC-108、TC-111）。
// 不変条件: SHOP-INV-29、SHOP-INV-36、SHOP-INV-63
func TestShopWebhook_NotifiesNewOrders(t *testing.T) {
	e, _, sent := newNotifiedShop(t)
	e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"email": "canary@example.invalid"} })
	second := e.browser()
	second.add(e.it.B, "1")
	e.startedCheckout(second)
	numbers := []string{e.orderNumber("cs_test_1"), e.orderNumber("cs_test_2")}
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	e.completed("evt_2", "cs_test_2", http.StatusOK)
	e.completed("evt_2", "cs_test_2", http.StatusOK)
	if e.paid() != 2 {
		t.Fatalf("paid = %d", e.paid())
	}
	bodies := sent()
	if len(bodies) != 1 {
		t.Fatalf("notifications = %q", bodies)
	}
	mustContain(t, bodies[0], "[見本の店]", "注文の新着", "2件")
	for _, secret := range append(numbers, "試験の手袋", "試験の棒", "3800", "3,800", "見本 花子", "東京都", "見本市", "canary", "cs_test", "evt_") {
		if strings.Contains(bodies[0], secret) {
			t.Errorf("the notification has %q", secret)
		}
	}
}

// TestShopWebhook_PaymentWithoutOrder は、このサイトの印があるのに注文が無い支払いを、注文を作らずに運営者へ知らせることを確かめます
// （TC-109、TC-182 の L-5）。
// 不変条件: SHOP-INV-63
func TestShopWebhook_PaymentWithoutOrder(t *testing.T) {
	e, _, sent := newNotifiedShop(t)
	e.stripe.set(func(f *fakeStripe) { f.numbers["cs_lost"] = "ORD-22222222" })
	e.completed("evt_9", "cs_lost", http.StatusOK)
	e.completed("evt_9", "cs_lost", http.StatusOK) // 再送
	if e.orders() != 1 || e.paid() != 0 {
		t.Errorf("orders %d, paid %d", e.orders(), e.paid())
	}
	lines := e.logLines("shop payment without order")
	if len(lines) != 1 || !strings.Contains(lines[0], "event=evt_9 session=cs_lost order=ORD-22222222") {
		t.Errorf("L-5 = %q", lines)
	}
	bodies := sent()
	if len(bodies) != 1 {
		t.Fatalf("notifications = %q", bodies)
	}
	mustContain(t, bodies[0], "[見本の店]", "注文の無い支払い", "1件")
	for _, secret := range []string{"evt_9", "cs_lost", "ORD-", "見本 花子", "東京都", "注文の新着"} {
		if strings.Contains(bodies[0], secret) {
			t.Errorf("the notification has %q", secret)
		}
	}
}

// TestShopWebhook_StrangeMarkIsNotLogged は、注文番号の形でない印の値をログに出さないことを確かめます（DD-9 の欄の値の制限）。
func TestShopWebhook_StrangeMarkIsNotLogged(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	e.stripe.set(func(f *fakeStripe) { f.numbers["cs_lost"] = "canary@example.invalid" })
	e.completed("evt_9", "cs_lost", http.StatusOK)
	if lines := e.logLines("shop payment without order"); len(lines) != 1 || strings.Contains(lines[0], "order=") || strings.Contains(e.run.logs.String(), "canary") {
		t.Errorf("L-5 = %q", lines)
	}
}

// TestShopWebhook_NotOurs は、このサイトの印の無い支払いでは、何も書かず何も知らせず 200 を返すことを確かめます（TC-110）。
// 不変条件: SHOP-INV-63
func TestShopWebhook_NotOurs(t *testing.T) {
	e, _, sent := newNotifiedShop(t)
	e.completed("evt_9", "cs_elsewhere", http.StatusOK)
	if e.stripe.readCount() != 1 || e.orders() != 1 || e.pending() != 1 || e.events() != 0 {
		t.Errorf("reads %d, orders %d, pending %d, events %d", e.stripe.readCount(), e.orders(), e.pending(), e.events())
	}
	if n := len(e.logLines("shop payment without order")); n != 0 {
		t.Errorf("L-5 lines = %d", n)
	}
	if bodies := sent(); len(bodies) != 0 {
		t.Errorf("notifications = %q", bodies)
	}
}

// TestShopRestart_PaidAfterExpire は、始め直しで前の画面の終了が成功した直後に支払いの反映が入っても、支払い済みの注文を残し、
// 新しい決済の画面を作らないことを確かめます（review-brief-12 の R7-3）。
// 不変条件: SHOP-INV-55
func TestShopRestart_PaidAfterExpire(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	_, form := b.ready("1", "13")
	e.stripe.set(func(f *fakeStripe) {
		f.onExpire = func(id string) { e.completed("evt_1", id, http.StatusOK) }
	})
	w := b.checkout(form)
	if w.Code != http.StatusOK {
		t.Fatalf("checkout = %d", w.Code)
	}
	mustContain(t, w.Body.String(), checkoutPreviousPaid)
	if c, _ := e.stripe.counts(); c != 1 || e.orders() != 1 || e.paid() != 1 {
		t.Errorf("creates %d, orders %d, paid %d", c, e.orders(), e.paid())
	}
	if strings.Contains(w.Body.String(), "試験の手袋") {
		t.Error("the page shows the cart as it was before the payment")
	}
}

// TestShopPurge_StripeEvents は、受けた出来事の記録を30日で消し、1回に500件までにすることを確かめます（DD-7 の J-5）。
// 不変条件: SHOP-INV-25
func TestShopPurge_StripeEvents(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	limit := e.now.Unix() - 30*24*3600
	if _, err := e.run.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 501)
		INSERT INTO shop_stripe_events (event_id, received_at) SELECT 'evt_old' || i, ? FROM n`, limit-1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run.db.Exec(`INSERT INTO shop_stripe_events (event_id, received_at) VALUES ('evt_kept', ?)`, limit); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{2, 1, 1} {
		if err := e.run.shop.Purge(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := e.events(); n != want {
			t.Errorf("after purge %d: %d events, want %d", i+1, n, want)
		}
	}
	if n := e.count("SELECT count(*) FROM shop_stripe_events WHERE event_id = 'evt_kept'"); n != 1 {
		t.Error("removed a record exactly 30 days old")
	}
	// 消したものも失敗も無い3回目は出さない
	sweeps := e.logLines("shop sweep")
	if len(sweeps) != 2 || !strings.Contains(sweeps[0], "events=500") || !strings.Contains(sweeps[1], "events=1") {
		t.Errorf("L-13 = %q", sweeps)
	}
}

// TestShopCanary_PersonalInformation は、届け先の氏名・住所・メールアドレス・電話番号を、DB・ログ・応答・backup の複製のどこにも残さないことを確かめます
// （TC-181）。流れは、決済の作成の失敗、完了の案内、期限切れの照会、支払い完了、署名の拒否、保存の失敗、Stripe の失敗、注文の一覧と詳細、
// 送り状番号の照らし合わせ、承諾等の通知と出荷の知らせの送信（成功と失敗）、送り直し、注文の削除、です。
// 不変条件: SHOP-INV-29
func TestShopCanary_PersonalInformation(t *testing.T) {
	canaries := []string{"カナリア太郎", "canary-line1", "カナリア市", "999-9999", "canary-mail@example.invalid", "+819099999999"}
	mail := newFakeMail(t)
	e, buyer := newPendingShop(t, checkoutOpts{env: map[string]string{"SHOP_MAIL_API_BASE": mail.srv.URL, "SHOP_SHIPMENT_MAIL": "on", "SHOP_ORDER_RETENTION_DAYS": "30"}})
	e.stripe.set(func(f *fakeStripe) {
		address := map[string]any{"country": "JP", "postal_code": canaries[3], "state": "東京都", "city": canaries[2], "line1": canaries[1]}
		f.shipping = map[string]any{"name": canaries[0], "address": address}
		f.customer = map[string]any{"name": canaries[0], "email": canaries[4], "phone": canaries[5], "address": address}
	})
	e.stripe.setState("cs_test_1", "complete")
	body := e.eventBody("evt_1", eventCompleted, "cs_test_1")
	for _, c := range canaries {
		if !strings.Contains(body, c) {
			t.Fatalf("the notification body does not have %q", c)
		}
	}
	var answers strings.Builder
	deliver := func(want int, send func() *httptest.ResponseRecorder) {
		t.Helper()
		w := send()
		if w.Code != want {
			t.Fatalf("webhook = %d, want %d", w.Code, want)
		}
		fmt.Fprint(&answers, w.Header(), w.Body.String())
	}
	// 決済の作成の失敗の応答に値が混ざっても、画面と記録に出さない（TASK-19）
	other := e.browser()
	other.add(e.it.A, "1")
	_, form := other.ready("1", "13")
	for _, status := range []int{http.StatusBadRequest, http.StatusServiceUnavailable, http.StatusOK} {
		e.stripe.set(func(f *fakeStripe) {
			f.failStatus, f.failBody = status, `{"id":"`+canaries[0]+`","url":"https://`+canaries[1]+`/","error":{"code":"`+canaries[4]+`","message":"`+canaries[2]+`"}}`
		})
		deliver(http.StatusServiceUnavailable, func() *httptest.ResponseRecorder { return other.checkout(form) })
	}
	e.stripe.set(func(f *fakeStripe) { f.failStatus, f.failBody = 0, "" })
	// 期限切れの照会。読めない応答と、支払われていた応答（届け先が入っている）
	e.overdue(1, "complete")
	e.stripe.set(func(f *fakeStripe) {
		f.readBody = `{"id":"` + canaries[4] + `","customer_details":{"name":"` + canaries[0]
	})
	e.sweep()
	e.stripe.set(func(f *fakeStripe) { f.readBody = "" })
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET updated_at = 0 WHERE stripe_session_id = 'cs_old_1'`); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Hour)
	e.sweep()
	if e.paid() != 1 {
		t.Fatal("the overdue order was not found to be paid")
	}
	if _, err := e.run.db.Exec(`DELETE FROM shop_orders WHERE stripe_session_id = 'cs_old_1'`); err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(&answers, buyer.get(thanksPath("cs_test_1")).Body.String())
	good := func() *httptest.ResponseRecorder { return e.deliver(body) }
	deliver(http.StatusBadRequest, func() *httptest.ResponseRecorder { return e.deliverRaw(body, "t=1,v1=00") })
	deliver(http.StatusBadRequest, func() *httptest.ResponseRecorder { return e.deliver(body + canaries[0]) }) // JSON の後にごみ
	e.stripe.set(func(f *fakeStripe) { f.readBody = `{"id":"` + canaries[4] + `","metadata":"` + canaries[0] + `"}` })
	deliver(http.StatusInternalServerError, good)
	e.stripe.set(func(f *fakeStripe) { f.readBody = "" })
	if _, err := e.run.db.Exec(`CREATE TEMP TRIGGER fail_paid BEFORE UPDATE ON shop_orders BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
		t.Fatal(err)
	}
	deliver(http.StatusInternalServerError, good)
	if _, err := e.run.db.Exec(`DROP TRIGGER fail_paid`); err != nil {
		t.Fatal(err)
	}
	deliver(http.StatusOK, good)
	if e.paid() != 1 {
		t.Fatal("not paid")
	}
	fmt.Fprint(&answers, buyer.get(thanksPath("cs_test_1")).Body.String())
	// 注文の一覧と詳細（TASK-11）。届け先は詳細の応答にだけ出て、読めないときと一覧には出ない
	admin := e.session("admin")
	detail := ordersPath + "/" + e.orderID("cs_test_1")
	mustContain(t, e.page(admin, detail), canaries[0], canaries[1], canaries[2], canaries[3], canaries[4], canaries[5][1:])
	fmt.Fprint(&answers, e.page(admin, ordersPath))
	for _, fail := range []func(f *fakeStripe){
		func(f *fakeStripe) { f.readStatus = http.StatusServiceUnavailable },
		func(f *fakeStripe) {
			f.readStatus = 0
			f.readBody = `{"id":"` + canaries[4] + `","customer_details":{"name":"` + canaries[0] + `"}}`
		},
		func(f *fakeStripe) {
			f.readBody = `{"customer_details":{"name":"` + canaries[0] + `","email":"` + canaries[4]
		},
	} {
		e.stripe.set(fail)
		body := e.page(admin, detail)
		mustContain(t, body, recipientUnreadable)
		fmt.Fprint(&answers, body)
	}

	// 同じ送り状番号の照らし合わせ（TASK-13）。一致、不一致、読めない
	e.stripe.set(func(f *fakeStripe) {
		f.readBody = ""
		other := map[string]any{"name": canaries[0], "address": map[string]any{"country": "JP", "postal_code": canaries[3], "state": "東京都", "city": canaries[2], "line1": "別の番地"}}
		f.ships = map[string]map[string]any{"cs_test_T_SAME": f.shipping, "cs_test_T_OTHER": other}
	})
	e.savedEdit(admin, e.orderID("cs_test_1"), editForm("paid", "shipped", "ヤマト運輸", "", "1234"))
	for number, want := range map[string]int{"T-SAME": http.StatusSeeOther, "T-OTHER": http.StatusBadRequest} {
		id := e.seedOrder(orderSeed{number: number})
		deliver(want, func() *httptest.ResponseRecorder {
			return e.postAs(admin, editPath(id), editForm("paid", "shipped", "ヤマト運輸", "", "1234"))
		})
		e.stripe.set(func(f *fakeStripe) { f.readFail = map[string]int{"cs_test_1": http.StatusBadGateway} })
		id = e.seedOrder(orderSeed{number: number + "-2"})
		deliver(http.StatusBadRequest, func() *httptest.ResponseRecorder {
			return e.postAs(admin, editPath(id), editForm("paid", "shipped", "ヤマト運輸", "", "1234"))
		})
		e.stripe.set(func(f *fakeStripe) { f.readFail = nil })
	}

	// 承諾等の通知の送信（TASK-14）。受け付け、一時的な失敗、恒久的な失敗、宛先を読めない
	for i, status := range []int{0, http.StatusServiceUnavailable, http.StatusBadRequest, 0} {
		mail.set(func(f *fakeMail) { f.always = status })
		id := e.seedOrder(orderSeed{number: "T-MAIL-" + itoa(int64(i)), mail: "waiting"})
		if i == 3 {
			e.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusBadGateway })
		}
		if err := e.run.shop.RunMailOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := e.count(`SELECT attempts FROM shop_mails WHERE order_id = ?`, id); n != 1 {
			t.Fatalf("mail %d: %d attempts, want 1", i, n)
		}
	}
	if mail.count() != 3 || !strings.Contains(mail.calls[0].raw, canaries[4]) {
		t.Fatalf("sent %d mails, want 3 to the canary address", mail.count())
	}

	// 出荷の知らせ（TASK-16）。発送済みにして送る、失敗する、送り直しの確認で宛先を読めない・読める、送り直す
	e.stripe.set(func(f *fakeStripe) { f.readStatus = 0 })
	for i, status := range []int{0, http.StatusBadRequest} {
		mail.set(func(f *fakeMail) { f.always = status })
		id := e.seedOrder(orderSeed{number: "T-SHIPMAIL-" + itoa(int64(i))})
		if _, err := e.run.db.Exec(`UPDATE shop_orders SET consent = 1, consent_at = 1 WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		e.savedEdit(admin, id, editForm("paid", "shipped", "佐川急便", "", "CANARYNO-"+itoa(int64(i))))
		run := func(want int) {
			t.Helper()
			if err := e.run.shop.RunMailOnce(context.Background()); err != nil || mail.count() != want {
				t.Fatalf("shipment %d: %v, %d mails, want %d", i, err, mail.count(), want)
			}
		}
		run(4 + 2*i)
		if raw := mail.calls[mail.count()-1].raw; !strings.Contains(raw, canaries[4]) || !strings.Contains(raw, "CANARYNO-") {
			t.Fatal("the shipment mail does not have the canary address")
		}
		e.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusBadGateway })
		fmt.Fprint(&answers, e.page(admin, orderDetailPath(id)+"/resend"))
		e.stripe.set(func(f *fakeStripe) { f.readStatus = 0 })
		mustContain(t, e.page(admin, orderDetailPath(id)+"/resend"), canaries[4])
		mustContain(t, e.postAs(admin, orderDetailPath(id)+"/resend", url.Values{}).Body.String(), canaries[4]) // 中身が違うので、送らずに出し直す
		deliver(http.StatusSeeOther, func() *httptest.ResponseRecorder {
			return e.postAs(admin, orderDetailPath(id)+"/resend", e.shownShipment(id))
		})
		run(5 + 2*i)
	}
	if strings.Contains(e.run.logs.String(), "CANARYNO") {
		t.Error("the log has a tracking number")
	}

	// 保持の日数を過ぎた注文の削除（TASK-17）
	old := e.seedOrder(orderSeed{number: "T-OLD", status: "shipped"})
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET updated_at = 0 WHERE id = ?`, old); err != nil {
		t.Fatal(err)
	}
	e.sweep()
	if e.count(`SELECT count(*) FROM shop_orders WHERE id = ?`, old) != 0 {
		t.Fatal("the old order was not removed")
	}

	path := filepath.Join(t.TempDir(), "backup.db")
	if err := store.Backup(context.Background(), e.run.db, path); err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(copied, []byte("cs_test_1")) {
		t.Fatal("the backup does not have the order")
	}
	// VACUUM INTO の複製は全部の表の今の中身なので、DB のダンプを兼ねる
	for _, c := range canaries {
		if bytes.Contains(copied, []byte(c)) {
			t.Errorf("the backup has %q", c)
		}
		if strings.Contains(e.run.logs.String(), c) {
			t.Errorf("the log has %q", c)
		}
		if strings.Contains(answers.String(), c) {
			t.Errorf("a response has %q", c)
		}
	}
	if strings.Contains(e.run.logs.String(), shopTestWebhookSecret) || strings.Contains(e.run.logs.String(), shopTestSecretKey) || strings.Contains(e.run.logs.String(), shopTestMailKey) {
		t.Error("the log has a key")
	}
}
