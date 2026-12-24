package test

// 完了の案内（GET /shop/thanks。SCR-4）、期限切れの注文の片づけ、注文と所有者の結びつきを外す処理の試験（TASK-10）です。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
)

const (
	eventExpired = "checkout.session.expired"

	thanksPaidHead    = "<h1>ご注文ありがとうございます</h1>"
	thanksWaitHead    = "<h1>お支払いを確認しています</h1>"
	thanksUnknownHead = "<h1>ご注文の完了の案内</h1>"
	thanksKeepNumber  = "この番号を控えてください。お問い合わせのときにお伝えください。"
	thanksAcceptMail  = "ご注文受付のお知らせを、決済の画面で入力したメールアドレスへお送りします。"
	thanksShipMail    = "発送したら、運送会社と送り状番号をメールでお知らせします。"
	thanksShip        = "準備ができしだい発送します。"
	methodFourText    = "ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。"
)

// thanksTogether は、発送までの目安のある商品を、ほかの商品と一緒に買ったときだけ出す文です（Q-110。UX-24）。
const thanksTogether = "ご注文の商品は、まとめて1回で発送します。"

func thanksPath(sessionID string) string {
	return "/shop/thanks?session_id=" + url.QueryEscape(sessionID)
}

// thanks は、完了の案内を開き、保存させず、スクリプトの無い 200 の画面であることと、Cookie を新しく発行しない（持っている Cookie の
// 期限を延ばすだけ。Q-59）ことを確かめて返します。
func (b *shopBrowser) thanks(sessionID string) string {
	b.e.t.Helper()
	before := b.cookie
	w := b.get(thanksPath(sessionID))
	issued := false
	for _, c := range w.Result().Cookies() {
		if c.Value != "" && (before == nil || c.Name != before.Name || c.Value != before.Value) {
			issued = true
		}
	}
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || issued {
		b.e.t.Fatalf("thanks = %d, Cache-Control %q, Set-Cookie %q", w.Code, w.Header().Get("Cache-Control"), w.Header().Values("Set-Cookie"))
	}
	body := w.Body.String()
	if strings.Contains(body, "<script") {
		b.e.t.Error("the thanks page loads a script")
	}
	return body
}

func mustNotContain(t *testing.T, body string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(body, w) {
			t.Errorf("the page has %q", w)
		}
	}
}

func (e *checkoutShop) sweep() {
	e.t.Helper()
	if err := e.run.shop.Purge(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

// linked は、所有者と結びついた注文の数です。
func (e *checkoutShop) linked() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_orders WHERE owner_id IS NOT NULL")
}

// expired は、期限切れの通知を送り、応答の状態コードを確かめます。
func (e *checkoutShop) expired(eventID, sessionID string, want int) {
	e.t.Helper()
	if w := e.deliver(e.eventBody(eventID, eventExpired, sessionID)); w.Code != want || w.Body.Len() != 0 {
		e.t.Fatalf("webhook = %d %q, want %d and no body", w.Code, w.Body.String(), want)
	}
}

// overdue は、期限を過ぎた決済待ちの注文を n 件（cs_old_1…、古い順）作ります。Stripe の側の状態は state です。
func (e *checkoutShop) overdue(n int, state string) {
	e.t.Helper()
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("cs_old_%d", i)
		number := fmt.Sprintf("ORD-222222%s%s", string("23456789"[i/8]), string("23456789"[i%8]))
		if _, err := e.run.db.Exec(`INSERT INTO shop_orders (number, status, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen,
				stripe_session_id, stripe_expires_at, consent, created_at, updated_at) VALUES (?, 'pending', '宅配便', 1, 13, 1000, 0, 1000, ?, ?, 0, ?, ?)`,
			number, id, e.now.Unix()-1, e.now.Unix()-4000+int64(i), e.now.Unix()-4000+int64(i)); err != nil {
			e.t.Fatal(err)
		}
		e.stripe.set(func(f *fakeStripe) { f.states[id], f.numbers[id] = state, number })
	}
}

// TestShopThanks_OwnerSeesTheOrder は、決済を始めたブラウザの完了の案内が、通知の前は確認中を、後は注文番号と受け取り方と説明を出し、
// 開いただけでは注文もカートも変えないことを確かめます（TC-112、TC-59、TC-94 の始めたブラウザの側）。
// 不変条件: SHOP-INV-24、SHOP-INV-58、SHOP-INV-59
// ユースケース: UC-SHOP-2
func TestShopThanks_OwnerSeesTheOrder(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	cart, form := b.ready("4", "")
	mustContain(t, cart, methodFourText)
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	e.stripe.setState("cs_test_1", "complete") // 支払ったが、通知はまだ
	number := e.orderNumber("cs_test_1")
	body := b.thanks("cs_test_1")
	mustContain(t, body, thanksWaitHead, "ご注文番号: <strong>"+number+"</strong>",
		"お支払いがお済みの場合、確認には少し時間がかかることがあります。少し待ってから、この画面を開き直してください。", `href="/catalog"`)
	mustNotContain(t, body, thanksPaidHead)
	if e.pending() != 1 || e.paid() != 0 || b.lines()[e.it.A] != 1 || e.stripe.readCount() != 0 {
		t.Errorf("opening the page changed something: pending %d, paid %d, cart %v, reads %d", e.pending(), e.paid(), b.lines(), e.stripe.readCount())
	}

	e.completed("evt_1", "cs_test_1", http.StatusOK)
	b.add(e.it.B, "1")
	reads := e.stripe.readCount()
	body = b.thanks("cs_test_1")
	mustContain(t, body, thanksPaidHead, "ご注文番号: <strong>"+number+"</strong>", thanksKeepNumber, "受け取り方: 手渡し", methodFourText)
	mustNotContain(t, body, thanksWaitHead, thanksShip, thanksAcceptMail)
	if e.paid() != 1 || b.lines()[e.it.B] != 1 || e.stripe.readCount() != reads {
		t.Errorf("opening the page changed something: paid %d, cart %v, reads %d", e.paid(), b.lines(), e.stripe.readCount())
	}
	if strings.Contains(e.run.logs.String(), "cs_test_1") {
		t.Error("the log has the checkout session id")
	}
}

// TestShopThanks_DeliveryFlow は、住所の要る受け取り方の「この後の流れ」が、受注生産の目安とメールの設定と同意に従うことを確かめます
// （SCR-4 の「番号を出せる」）。
// 不変条件: SHOP-INV-59
func TestShopThanks_DeliveryFlow(t *testing.T) {
	cases := []struct {
		name            string
		env             map[string]string
		consent         bool
		mto             bool
		wants, unwanted []string
	}{
		{"メールを送らない設定", map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "off"}, false, false,
			nil, []string{thanksShipMail, thanksAcceptMail, "発送までの目安"}},
		{"出荷の知らせに同意しない", map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"}, false, false,
			nil, []string{thanksShipMail, thanksAcceptMail}},
		{"出荷の知らせに同意した", map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"}, true, false,
			[]string{thanksShipMail}, []string{thanksAcceptMail}},
		{"受注生産だけ受付を送る設定で、在庫品", map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order", "SHOP_SHIPMENT_MAIL": "on"}, true, false,
			[]string{thanksShipMail}, []string{thanksAcceptMail}},
		{"受注生産だけ受付を送る設定で、受注生産", map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order", "SHOP_SHIPMENT_MAIL": "on"}, true, true,
			[]string{thanksShipMail, thanksAcceptMail, "発送までの目安: 試験の手袋は入金から3週間以内に発送"}, []string{thanksTogether}},
		{"全部の注文に受付を送る設定", map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_SHIPMENT_MAIL": "off"}, true, false,
			[]string{thanksAcceptMail}, []string{thanksShipMail}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{env: c.env})
			b := e.browser()
			b.add(e.it.A, "1")
			if c.mto {
				if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET made_to_order = 1, lead_time = '入金から3週間以内に発送' WHERE item_id = ?`, e.it.A); err != nil {
					t.Fatal(err)
				}
			}
			_, form := b.ready("1", "13")
			if c.consent {
				form.Set("consent", "1")
			}
			if w := b.checkout(form); w.Code != http.StatusSeeOther {
				t.Fatalf("checkout = %d", w.Code)
			}
			e.completed("evt_1", "cs_test_1", http.StatusOK)
			body := b.thanks("cs_test_1")
			mustContain(t, body, append([]string{thanksPaidHead, "受け取り方: 宅配便", thanksShip}, c.wants...)...)
			mustNotContain(t, body, c.unwanted...)
		})
	}
}

// TestShopThanks_OthersSeeNothing は、別のブラウザ・Cookie 無し・書き換えた識別子・存在しない識別子では、番号も中身も出さず、
// 無いものと他人のものを見分けられず、何も変えず Cookie も出さないことを確かめます（TC-113、TC-94、TC-18 の完了の案内）。
// 不変条件: SHOP-INV-24、SHOP-INV-59
func TestShopThanks_OthersSeeNothing(t *testing.T) {
	for _, paid := range []bool{false, true} {
		t.Run(fmt.Sprintf("支払い済み=%v", paid), func(t *testing.T) {
			e, b := newPendingShop(t, checkoutOpts{})
			other := e.browser()
			other.add(e.it.B, "1")
			number := e.orderNumber("cs_test_1")
			if paid {
				e.completed("evt_1", "cs_test_1", http.StatusOK)
			}
			reads, owners := e.stripe.readCount(), e.count("SELECT count(*) FROM owners")
			pages := map[string]string{
				"別のブラウザ":       other.thanks("cs_test_1"),
				"別のブラウザで無い識別子": other.thanks("cs_none"),
				"Cookie 無し":    e.browser().thanks("cs_test_1"),
				"書き換えた識別子":     b.thanks("cs_test_2"),
				"形の違う識別子":      b.thanks("cs_test_1' OR '1'='1"),
				"空の識別子":        b.thanks(""),
				"注文番号":         b.thanks(number),
			}
			for name, body := range pages {
				if !strings.Contains(body, thanksUnknownHead) || !strings.Contains(body, "この画面では、ご注文の内容を表示できません。決済を終えた時と同じブラウザで開いてください。") {
					t.Errorf("%s: not the general page", name)
				}
				if strings.Contains(body, number) || strings.Contains(body, "宅配便") || strings.Contains(body, "cs_test") {
					t.Errorf("%s: the page has the order", name)
				}
			}
			if pages["別のブラウザ"] != pages["別のブラウザで無い識別子"] {
				t.Error("another person's order and a missing one look different")
			}
			if e.stripe.readCount() != reads || e.count("SELECT count(*) FROM owners") != owners || e.orders() != 1 || (e.paid() == 1) != paid || other.lines()[e.it.B] != 1 {
				t.Error("opening the page changed something")
			}
		})
	}
}

// TestShopThanks_LinkLastsOneDay は、注文と所有者の結びつきが支払いから1日で消え、その後は番号が出ず、注文は残ることを確かめます
// （TC-104 の (2)、TC-195 の (1)、TC-113 の24時間の後）。
// 不変条件: SHOP-INV-27、SHOP-INV-59
func TestShopThanks_LinkLastsOneDay(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	number, updated := e.orderNumber("cs_test_1"), e.count("SELECT updated_at FROM shop_orders")
	paidAt := e.now

	e.now = paidAt.Add(24*time.Hour - time.Second)
	e.sweep()
	if e.linked() != 1 || !strings.Contains(b.thanks("cs_test_1"), number) {
		t.Error("the link was removed within a day")
	}
	// 片づけは1時間ごとなので、片づけの前でも1日を過ぎたら出さない
	e.now = paidAt.Add(24 * time.Hour)
	mustContain(t, b.thanks("cs_test_1"), thanksUnknownHead)
	e.sweep()
	if e.linked() != 0 || e.paid() != 1 {
		t.Errorf("linked %d, paid %d", e.linked(), e.paid())
	}
	body := b.thanks("cs_test_1")
	mustContain(t, body, thanksUnknownHead)
	mustNotContain(t, body, number)
	if e.count("SELECT updated_at FROM shop_orders") != updated {
		t.Error("removing the link moved updated_at, which the retention counts from")
	}
	if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "unbound=1") {
		t.Errorf("L-13 = %q", s)
	}
}

// TestShopThanks_DeleteAllRemovesTheLink は、お客さんが自分のデータを消すと、カートと結びつきが消え、注文は残ることを確かめます
// （TC-195 の (2)）。
// 不変条件: SHOP-INV-27
func TestShopThanks_DeleteAllRemovesTheLink(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	b.add(e.it.B, "1")
	m := csrfInput.FindStringSubmatch(b.get("/cart").Body.String())
	if m == nil {
		t.Fatal("no csrf token")
	}
	old := *b.cookie
	if w := b.send(http.MethodPost, "/account/delete-all", url.Values{"csrf_token": {m[1]}}, nil); w.Code >= 400 {
		t.Fatalf("delete-all = %d", w.Code)
	}
	if e.linked() != 0 || e.paid() != 1 || e.allLines() != 0 {
		t.Errorf("linked %d, paid %d, cart lines %d", e.linked(), e.paid(), e.allLines())
	}
	b.cookie = &old
	mustContain(t, b.get(thanksPath("cs_test_1")).Body.String(), thanksUnknownHead)
}

// TestShopWebhook_ExpiredRemovesPending は、期限切れの通知で決済待ちの注文だけが消え、カートは変わらないことを確かめます
// （TC-100 の (1)、TC-182 の L-6）。
// 不変条件: SHOP-INV-26
func TestShopWebhook_ExpiredRemovesPending(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	number := e.orderNumber("cs_test_1")
	e.stripe.setState("cs_test_1", "expired")
	e.expired("evt_1", "cs_test_1", http.StatusOK)
	e.expired("evt_1", "cs_test_1", http.StatusOK) // 再送
	if e.orders() != 0 || e.events() != 1 || b.lines()[e.it.A] != 1 || e.count("SELECT count(*) FROM shop_order_lines") != 0 {
		t.Errorf("orders %d, events %d, cart %v", e.orders(), e.events(), b.lines())
	}
	if l := e.logLines("shop order expired"); len(l) != 1 || !strings.Contains(l[0], "order="+number+" via=webhook") {
		t.Errorf("L-6 = %q", l)
	}
	if strings.Contains(e.run.logs.String(), "cs_test_1") || len(e.logLines("shop payment without order")) != 0 {
		t.Error("the log has the session id or a lost payment")
	}
}

// TestShopWebhook_ExpiredKeepsTheRest は、期限切れの通知でも、読み直した状態が期限切れでない注文と、支払われた注文を消さないことを
// 確かめます（TC-101 の (4)(5)、TC-203）。
// 不変条件: SHOP-INV-26
func TestShopWebhook_ExpiredKeepsTheRest(t *testing.T) {
	t.Run("開いている", func(t *testing.T) {
		e, _ := newPendingShop(t, checkoutOpts{})
		e.expired("evt_1", "cs_test_1", http.StatusOK)
		if e.pending() != 1 || e.events() != 0 {
			t.Fatalf("pending %d, events %d", e.pending(), e.events())
		}
		// 後で本当に期限が切れたら、同じ出来事の再送で消える
		e.stripe.setState("cs_test_1", "expired")
		e.expired("evt_1", "cs_test_1", http.StatusOK)
		if e.orders() != 0 {
			t.Errorf("orders %d", e.orders())
		}
	})
	t.Run("支払い済みの注文", func(t *testing.T) {
		e, _ := newPendingShop(t, checkoutOpts{})
		e.completed("evt_1", "cs_test_1", http.StatusOK)
		e.stripe.setState("cs_test_1", "expired") // 起きないはずの組み合わせでも、支払い済みの注文は消さない
		e.expired("evt_2", "cs_test_1", http.StatusOK)
		if e.paid() != 1 || len(e.logLines("shop order expired")) != 0 {
			t.Errorf("paid %d", e.paid())
		}
	})
	t.Run("読み直すと支払い済み", func(t *testing.T) {
		e, b := newPendingShop(t, checkoutOpts{})
		e.stripe.setState("cs_test_1", "complete")
		e.expired("evt_1", "cs_test_1", http.StatusOK)
		if e.paid() != 1 || len(b.lines()) != 0 || len(e.logLines("shop order paid")) != 1 {
			t.Errorf("paid %d, cart %v", e.paid(), b.lines())
		}
	})
	t.Run("読めない", func(t *testing.T) {
		e, _ := newPendingShop(t, checkoutOpts{})
		e.stripe.set(func(f *fakeStripe) { f.states["cs_test_1"], f.readStatus = "expired", 500 })
		e.expired("evt_1", "cs_test_1", http.StatusInternalServerError)
		if e.pending() != 1 || e.events() != 0 {
			t.Errorf("pending %d, events %d", e.pending(), e.events())
		}
	})
	t.Run("保存に失敗", func(t *testing.T) {
		e, _ := newPendingShop(t, checkoutOpts{})
		e.stripe.setState("cs_test_1", "expired")
		if _, err := e.run.db.Exec(`CREATE TEMP TRIGGER fail_delete BEFORE DELETE ON shop_orders BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
			t.Fatal(err)
		}
		e.expired("evt_1", "cs_test_1", http.StatusInternalServerError)
		if e.pending() != 1 || e.events() != 0 {
			t.Errorf("pending %d, events %d", e.pending(), e.events())
		}
	})
}

// TestShopSweep_ExpiredOrders は、期限切れの通知と定期の片づけで、期限の過ぎた支払われない注文だけが消え、期限前の注文は照会もせずに残す
// ことを確かめます（E2E-7 の一覧の表示を除く部分、TC-100 の (2)、TC-101 の (3)、TC-182 の L-6・L-13）。
// 不変条件: SHOP-INV-26
func TestShopSweep_ExpiredOrders(t *testing.T) {
	e, first := newPendingShop(t, checkoutOpts{}) // cs_test_1
	second := e.browser()
	second.add(e.it.B, "1")
	e.startedCheckout(second) // cs_test_2
	e.sweep()
	if e.stripe.readCount() != 0 || e.pending() != 2 || len(e.logLines("shop sweep")) != 0 {
		t.Fatalf("before the limit: reads %d, pending %d, sweeps %q", e.stripe.readCount(), e.pending(), e.logLines("shop sweep"))
	}
	e.now = e.now.Add(30 * time.Minute)
	third := e.browser()
	third.add(e.it.A, "1")
	e.startedCheckout(third) // cs_test_3。期限は90分後
	number := e.orderNumber("cs_test_2")
	e.stripe.setState("cs_test_1", "expired")
	e.stripe.setState("cs_test_2", "expired")
	e.expired("evt_1", "cs_test_1", http.StatusOK)

	e.now = e.now.Add(30 * time.Minute) // 1・2 の期限ちょうど
	e.sweep()
	if e.pending() != 2 || e.stripe.readCount() != 1 {
		t.Fatalf("at the limit: pending %d, reads %d", e.pending(), e.stripe.readCount())
	}
	e.now = e.now.Add(time.Second)
	e.sweep()
	if got := e.pendingSessions(); len(got) != 1 || got[0] != "cs_test_3" || e.stripe.readCount() != 2 {
		t.Errorf("pending = %v, reads %d", got, e.stripe.readCount())
	}
	if first.lines()[e.it.A] != 1 || second.lines()[e.it.B] != 1 {
		t.Error("an expired checkout changed the cart")
	}
	if l := e.logLines("shop order expired"); len(l) != 2 || !strings.Contains(l[1], "order="+number+" via=sweep") {
		t.Errorf("L-6 = %q", l)
	}
	if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "expired=1 paid=0 purged=0 unbound=0 events=0 failed=0") {
		t.Errorf("L-13 = %q", s)
	}
	if strings.Contains(e.run.logs.String(), "cs_test_") {
		t.Error("the log has a checkout session id")
	}
}

// TestShopSweep_RecoversMissedPayment は、通知の届かなかった支払いを、片づけの照会で支払い済みにし、カートから注文した分を減らし、
// 後から通知が届いても二重にしないことを確かめます（TC-101 の (1) の送信の行を除く部分）。
// 不変条件: SHOP-INV-25、SHOP-INV-26、SHOP-INV-27、SHOP-INV-28、SHOP-INV-29
func TestShopSweep_RecoversMissedPayment(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	b.add(e.it.B, "1")
	e.stripe.setState("cs_test_1", "complete")
	e.stripe.set(func(f *fakeStripe) {
		f.shipping, f.customer = shippingTo("大阪府"), map[string]any{"email": "canary@example.invalid"}
	})
	e.now = e.now.Add(time.Hour + time.Second)
	e.sweep()
	if e.paid() != 1 || len(b.lines()) != 1 || b.lines()[e.it.B] != 1 || e.count("SELECT needs_review FROM shop_orders") != 1 {
		t.Errorf("paid %d, cart %v", e.paid(), b.lines())
	}
	if n := e.count("SELECT count(*) FROM shop_orders WHERE paid_at = ? AND stripe_payment_intent_id = 'pi_cs_test_1'", e.now.Unix()); n != 1 {
		t.Error("paid_at or the payment id is missing")
	}
	b.add(e.it.A, "1")
	e.completed("evt_late", "cs_test_1", http.StatusOK)
	e.sweep()
	if len(e.logLines("shop order paid")) != 1 || b.lines()[e.it.A] != 1 || len(e.logLines("shop payment without order")) != 0 {
		t.Errorf("the late notification was applied again: %q, cart %v", e.logLines("shop order paid"), b.lines())
	}
	if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "expired=0 paid=1") {
		t.Errorf("L-13 = %q", s)
	}
	mustNotContain(t, e.run.logs.String(), "見本 花子", "見本市", "大阪府", "canary@example.invalid", "cs_test_1")
}

// TestShopSweep_KeepsWhatItCannotRead は、照会できない注文と、期限を過ぎても終わっていない注文を消さずに残し、次の回に照会し直す
// ことを確かめます（TC-101 の (2)）。
// 不変条件: SHOP-INV-26
func TestShopSweep_KeepsWhatItCannotRead(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*fakeStripe)
		kind string
	}{
		{"500", func(f *fakeStripe) { f.readStatus = 500 }, "kind=server status=500"},
		{"別の画面の応答", func(f *fakeStripe) { f.readBody = `{"id":"cs_test_9","status":"expired"}` }, "kind=unexpected"},
		{"まだ開いている", func(f *fakeStripe) { f.states["cs_test_1"] = "open" }, "kind=unexpected"},
		{"終わったが未払い", func(f *fakeStripe) { f.states["cs_test_1"], f.paymentStatus = "complete", "unpaid" }, "kind=unexpected"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newPendingShop(t, checkoutOpts{})
			e.stripe.setState("cs_test_1", "expired")
			e.stripe.set(c.set)
			e.now = e.now.Add(time.Hour + time.Second)
			e.sweep()
			if e.pending() != 1 {
				t.Fatalf("pending %d", e.pending())
			}
			if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "failed=1 "+c.kind) {
				t.Errorf("L-13 = %q", s)
			}
			e.stripe.set(func(f *fakeStripe) {
				f.readStatus, f.readBody, f.paymentStatus, f.states["cs_test_1"] = 0, "", "", "expired"
			})
			e.sweep()
			if e.orders() != 0 {
				t.Error("the next sweep did not remove it")
			}
		})
	}
}

// TestShopSweep_MissingForThreeDays は、Stripe に決済の画面が無いと言われる決済待ちの注文を、期限から3日までは残し、3日たったら消して
// 記録に出し、そのブラウザがまた決済へ進めることを確かめます（TC-247。Q-61）。
// 不変条件: SHOP-INV-26
func TestShopSweep_MissingForThreeDays(t *testing.T) {
	const threeDays = 3 * 24 * time.Hour
	start := func(t *testing.T, after time.Duration, set func(*fakeStripe)) *checkoutShop {
		e, _ := newPendingShop(t, checkoutOpts{})
		var expires int64
		if err := e.run.db.QueryRow("SELECT stripe_expires_at FROM shop_orders").Scan(&expires); err != nil {
			t.Fatal(err)
		}
		e.stripe.set(set)
		e.now = time.Unix(expires, 0).Add(after)
		e.sweep()
		return e
	}
	missing := func(f *fakeStripe) { f.states["cs_test_1"] = "" }
	t.Run("3日の1秒前は残す", func(t *testing.T) {
		e := start(t, threeDays-time.Second, missing)
		if s := e.logLines("shop sweep"); e.pending() != 1 || len(s) != 1 || !strings.Contains(s[0], "failed=1 kind=rejected status=404 code=resource_missing") {
			t.Fatalf("pending %d, L-13 = %q", e.pending(), s)
		}
		e.now = e.now.Add(time.Second)
		e.sweep()
		if e.orders() != 0 {
			t.Error("three days later the order is still there")
		}
	})
	t.Run("ちょうど3日で消す", func(t *testing.T) {
		e := start(t, threeDays, missing)
		if e.orders() != 0 {
			t.Fatalf("orders %d", e.orders())
		}
		if s := e.logLines("shop order expired"); len(s) != 1 || !strings.Contains(s[0], "level=WARN") || !strings.Contains(s[0], "via=missing") {
			t.Errorf("L-6 = %q", s)
		}
		if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "expired=1 ") || !strings.Contains(s[0], "failed=0") {
			t.Errorf("L-13 = %q", s)
		}
	})
	for _, c := range []struct {
		name string
		set  func(*fakeStripe)
	}{
		{"500", func(f *fakeStripe) { f.readStatus = 500 }},
		{"鍵の誤り", func(f *fakeStripe) { f.readStatus = 401 }},
		{"コードの無い404", func(f *fakeStripe) { f.readStatus = 404 }},
		{"まだ開いている", func(f *fakeStripe) { f.states["cs_test_1"] = "open" }},
	} {
		t.Run(c.name+"なら3日を過ぎても残す", func(t *testing.T) {
			if e := start(t, threeDays+time.Hour, c.set); e.pending() != 1 {
				t.Errorf("pending %d", e.pending())
			}
		})
	}
}

// TestShopSweep_TwentyAtATime は、1回の照会が20件までで、残りを次の回に回し、照会できない注文が続いても後ろの注文に順番が回ることを
// 確かめます（TC-102 の件数）。
// 不変条件: SHOP-INV-26
func TestShopSweep_TwentyAtATime(t *testing.T) {
	t.Run("期限切れが21件", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{})
		e.overdue(21, "expired")
		e.sweep()
		if e.stripe.readCount() != 20 || e.pending() != 1 {
			t.Fatalf("first: reads %d, pending %d", e.stripe.readCount(), e.pending())
		}
		e.sweep()
		if e.stripe.readCount() != 21 || e.pending() != 0 {
			t.Errorf("second: reads %d, pending %d", e.stripe.readCount(), e.pending())
		}
		if s := e.logLines("shop sweep"); len(s) != 2 || !strings.Contains(s[0], "expired=20 ") || !strings.Contains(s[1], "expired=1 ") {
			t.Errorf("L-13 = %q", s)
		}
	})
	t.Run("先頭の20件を照会できない", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{})
		e.overdue(21, "expired")
		e.stripe.set(func(f *fakeStripe) {
			f.readFail = map[string]int{}
			for i := 1; i <= 20; i++ {
				f.readFail[fmt.Sprintf("cs_old_%d", i)] = http.StatusNotFound
			}
		})
		e.sweep()
		if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "expired=0 ") || !strings.Contains(s[0], "failed=20 kind=rejected status=404") {
			t.Errorf("L-13 = %q", s)
		}
		e.sweep()
		if e.count("SELECT count(*) FROM shop_orders WHERE stripe_session_id = 'cs_old_21'") != 0 || e.pending() != 20 {
			t.Errorf("the 21st order never gets its turn: pending %d", e.pending())
		}
	})
}

// TestShopSweep_StopsInTime は、照会が遅いとき、全体の期限で打ち切って残りを次の回に回すことを確かめます（TC-102 の時間）。
func TestShopSweep_StopsInTime(t *testing.T) {
	e := newCheckoutShopHooks(t, checkoutOpts{timeout: 5 * time.Second}, func(h *shop.TestHooks) { h.SweepDeadline = 500 * time.Millisecond })
	e.overdue(10, "expired")
	e.stripe.set(func(f *fakeStripe) { f.readDelay = 200 * time.Millisecond })
	start := time.Now()
	e.sweep()
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the sweep took %v", took)
	}
	left := e.pending()
	if left == 0 || left == 10 {
		t.Fatalf("pending = %d, want some done and some left", left)
	}
	if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], fmt.Sprintf("expired=%d ", 10-left)) || !strings.Contains(s[0], "failed=1 kind=timeout") {
		t.Errorf("L-13 = %q", s)
	}
	e.stripe.set(func(f *fakeStripe) { f.readDelay = 0 })
	e.sweep()
	if e.pending() != 0 {
		t.Errorf("the next sweep left %d", e.pending())
	}
}

// TestShopSweep_StopsOnSharedFailure は、鍵の誤りと回数の制限のように、ほかの注文にも及ぶ失敗では、その回の照会をやめることを確かめます
// （DD-7 の「同じ失敗が続いたときの停止」）。
func TestShopSweep_StopsOnSharedFailure(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests} {
		e := newCheckoutShop(t, checkoutOpts{})
		e.overdue(3, "expired")
		e.stripe.set(func(f *fakeStripe) { f.readStatus = status })
		e.sweep()
		if e.stripe.readCount() != 1 || e.pending() != 3 {
			t.Errorf("%d: reads %d, pending %d", status, e.stripe.readCount(), e.pending())
		}
		e.stripe.set(func(f *fakeStripe) { f.readStatus = 0 })
		e.sweep()
		if e.pending() != 0 {
			t.Errorf("%d: the next sweep left %d", status, e.pending())
		}
	}
}

// TestShopSweep_StopsWhenUnreachable は、Stripe に届かないか時間切れのとき、最初の1件でその回の照会をやめることを確かめます
// （起動時の片づけは待ち受けの前に走るので、時間切れを注文の数だけ待たない。review-brief-16 の R11-1）。
func TestShopSweep_StopsWhenUnreachable(t *testing.T) {
	t.Run("時間切れ", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{timeout: 200 * time.Millisecond})
		e.overdue(3, "expired")
		e.stripe.set(func(f *fakeStripe) { f.readDelay = 2 * time.Second })
		e.sweep()
		if e.stripe.readCount() != 1 || e.pending() != 3 {
			t.Errorf("reads %d, pending %d", e.stripe.readCount(), e.pending())
		}
		if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "failed=1 kind=timeout") {
			t.Errorf("L-13 = %q", s)
		}
		e.stripe.set(func(f *fakeStripe) { f.readDelay = 0 })
		e.sweep()
		if e.pending() != 0 {
			t.Errorf("the next sweep left %d", e.pending())
		}
	})
	t.Run("届かない", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{})
		e.overdue(3, "expired")
		e.stripe.srv.Close()
		e.sweep()
		if s := e.logLines("shop sweep"); e.pending() != 3 || len(s) != 1 || !strings.Contains(s[0], "failed=1 kind=network") {
			t.Errorf("pending %d, L-13 = %q", e.pending(), s)
		}
	})
}

// TestShopSweep_StoreFailure は、片づけの保存の失敗を数えて返し、ほかの片づけを止めないことを確かめます。
func TestShopSweep_StoreFailure(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	e.overdue(2, "expired")
	if _, err := e.run.db.Exec(`INSERT INTO shop_stripe_events (event_id, received_at) VALUES ('evt_old', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run.db.Exec(`CREATE TEMP TRIGGER fail_delete BEFORE DELETE ON shop_orders BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
		t.Fatal(err)
	}
	if err := e.run.shop.Purge(context.Background()); err == nil {
		t.Error("the failure was not returned")
	}
	if e.pending() != 2 || e.events() != 0 {
		t.Errorf("pending %d, events %d", e.pending(), e.events())
	}
	if s := e.logLines("shop sweep"); len(s) != 1 || !strings.Contains(s[0], "events=1 ") || !strings.Contains(s[0], "kind=db") {
		t.Errorf("L-13 = %q", s)
	}
}

// TestShopThanks_DatabaseFailure は、DB を読めないとき、番号を出せない画面と取り違えずに 500 を返すことを確かめます。
func TestShopThanks_DatabaseFailure(t *testing.T) {
	e, b := newPendingShop(t, checkoutOpts{})
	if _, err := e.run.db.Exec(`ALTER TABLE shop_order_lines RENAME TO shop_order_lines_gone`); err != nil {
		t.Fatal(err)
	}
	e.completedStatus("cs_test_1")
	w := b.get(thanksPath("cs_test_1"))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "ORD-") {
		t.Errorf("thanks = %d", w.Code)
	}
}

// completedStatus は、試験のために注文の状態だけを支払い済みにします。
func (e *checkoutShop) completedStatus(sessionID string) {
	e.t.Helper()
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET status = 'paid', paid_at = ? WHERE stripe_session_id = ?`, e.now.Unix(), sessionID); err != nil {
		e.t.Fatal(err)
	}
}
