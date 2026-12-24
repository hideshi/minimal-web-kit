package test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// 決済の開始と在庫の押さえ（docs/plans/shop-stock の TASK-25。TC-299〜TC-308、TC-327）の試験です。

// wantStock は、編集画面の今の数（売約済み・決済中・売れる数）と、保存した手元の数を確かめます。
func (e *checkoutShop) wantStock(id string, onHand, sold, held int) {
	e.t.Helper()
	want := fmt.Sprintf("今は、売約済み%d点、決済中%d点、売れる数%d点です。", sold, held, onHand-sold-held)
	mustContain(e.t, e.get("/admin/catalog/"+id, true).Body.String(), want)
	if got := e.onHand(id); got != int64(onHand) {
		e.t.Errorf("on_hand = %v, want %d", got, onHand)
	}
}

func (e *checkoutShop) lastSession() string {
	e.t.Helper()
	return e.text("SELECT stripe_session_id FROM shop_orders ORDER BY id DESC LIMIT 1")
}

// lastOne は、残り1点の商品を2人のカートに入れ、「決済へ進む」を同時に押した応答を、進めた人、進めなかった人の順に返します。
// 偽の Stripe が2つの作成の要求を受けるまで待たせるので、2人とも、保存の前の検査は通っています。
func lastOne(t *testing.T, e *checkoutShop) (winner, loser *httptest.ResponseRecorder) {
	t.Helper()
	e.setOnHand(e.it.A, 1)
	var both sync.WaitGroup
	both.Add(2)
	e.stripe.set(func(f *fakeStripe) {
		f.onCreate = func() {
			both.Done()
			both.Wait()
		}
	})
	var got [2]*httptest.ResponseRecorder
	var forms [2]url.Values
	browsers := [2]*shopBrowser{e.browser(), e.browser()}
	for i, b := range browsers {
		b.add(e.it.A, "1")
		_, forms[i] = b.ready("1", "13")
	}
	var done sync.WaitGroup
	for i, b := range browsers {
		done.Add(1)
		go func() {
			defer done.Done()
			got[i] = b.checkout(forms[i])
		}()
	}
	done.Wait()
	winner, loser = got[0], got[1]
	if winner.Code != http.StatusSeeOther {
		winner, loser = loser, winner
	}
	if winner.Code != http.StatusSeeOther || loser.Code != http.StatusOK {
		t.Fatalf("checkouts = %d, %d, want one move to Stripe and one cart", got[0].Code, got[1].Code)
	}
	return winner, loser
}

// soldOutBody は、売り切れで進めなかった画面に、一覧と行の案内があり、決済の画面の URL が無いことを確かめます。
func soldOutBody(t *testing.T, e *checkoutShop, w *httptest.ResponseRecorder) {
	t.Helper()
	body := w.Body.String()
	mustContain(t, body, checkoutFailHead, "試験の手袋は"+soldOutLineNote)
	mustNotContain(t, body, checkoutChangedText) // 押しても進めないので、もう一度押すようには言わない（Q-106）
	mustCount(t, noteOf(t, body, e.it.A), soldOutLineNote, 1)
	if strings.Contains(body+w.Header().Get("Location"), "checkout.stripe.com") {
		t.Error("the answer has the address of the payment page")
	}
}

// TestShopStock_LastOneGoesToOnePerson は、最後の1つを2人が同時に押すと1人だけが進み、
// もう1人の決済の画面を終わらせて、注文を残さないことを確かめます（TC-299、TC-319 の在庫の不足の行）。
// 不変条件: SHOP-INV-75
func TestShopStock_LastOneGoesToOnePerson(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	_, loser := lastOne(t, e)
	soldOutBody(t, e, loser)
	if c, x := e.stripe.counts(); c != 2 || x != 1 {
		t.Errorf("creates, expires = %d, %d, want 2, 1", c, x)
	}
	if n := e.orders(); n != 1 {
		t.Errorf("orders = %d, want 1", n)
	}
	e.wantStock(e.it.A, 1, 0, 1)
	logs := e.logLines("shop checkout failed")
	if len(logs) != 1 || !strings.Contains(logs[0], "stage=store") || !strings.Contains(logs[0], "kind=out_of_stock") || strings.Contains(logs[0], "手袋") {
		t.Errorf("logs = %q", logs)
	}
}

// TestShopStock_LostRaceWithoutExpireHoldsNothing は、足りなかった人の決済の画面を終わらせられなくても、
// 在庫を押さえず、画面の URL も渡さないことを確かめます（TC-302）。
// 不変条件: SHOP-INV-75
func TestShopStock_LostRaceWithoutExpireHoldsNothing(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	e.stripe.set(func(f *fakeStripe) { f.expireStatus = 500 })
	_, loser := lastOne(t, e)
	soldOutBody(t, e, loser)
	if n := e.orders(); n != 1 {
		t.Errorf("orders = %d, want 1", n)
	}
	e.wantStock(e.it.A, 1, 0, 1)
	n := 0
	for _, l := range e.logLines("shop checkout failed") {
		n += strings.Count(l, "stage=stripe_compensate")
	}
	if n != 1 {
		t.Errorf("compensation logs = %d, want 1", n)
	}
}

// TestShopStock_ShortDuringCreateHoldsNothing は、決済の画面を作っている間に1つの商品でも足りなくなったら、
// どの商品も押さえず、足りない商品だけを一覧に出すことを確かめます（TC-300）。数がちょうど足りるなら進めます。
// 不変条件: SHOP-INV-75
func TestShopStock_ShortDuringCreateHoldsNothing(t *testing.T) {
	for _, c := range []struct {
		left int
		want string // 空なら進める
	}{{0, soldOutLineNote}, {1, oneLeftNote}, {2, ""}} {
		t.Run(strconv.Itoa(c.left), func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			e.setOnHand(e.it.A, 5)
			e.setOnHand(e.it.B, 5)
			b := e.browser()
			b.add(e.it.A, "1")
			b.add(e.it.B, "2")
			_, form := b.ready("1", "13")
			e.stripe.set(func(f *fakeStripe) { f.onCreate = func() { e.setOnHand(e.it.B, c.left) } })
			w := b.checkout(form)
			if c.want == "" {
				if w.Code != http.StatusSeeOther {
					t.Fatalf("checkout = %d, want a move to Stripe", w.Code)
				}
				e.wantStock(e.it.A, 5, 0, 1)
				e.wantStock(e.it.B, 2, 0, 2)
				return
			}
			if w.Code != http.StatusOK || e.orders() != 0 {
				t.Fatalf("checkout = %d with %d orders, want the cart and none", w.Code, e.orders())
			}
			body := w.Body.String()
			mustContain(t, body, "試験の棒は"+c.want)
			mustNotContain(t, body, "試験の手袋は", checkoutChangedText)
			e.wantStock(e.it.A, 5, 0, 0)
			e.wantStock(e.it.B, c.left, 0, 0)
		})
	}
}

// TestShopStock_FailedCreateHoldsNothing は、決済の画面を作れなければ、在庫を押さえず、カートもそのままなことを確かめます（TC-301）。
// 不変条件: SHOP-INV-75、SHOP-INV-22
func TestShopStock_FailedCreateHoldsNothing(t *testing.T) {
	for name, fail := range map[string]func(f *fakeStripe){
		"500":          func(f *fakeStripe) { f.failStatus, f.failBody = 500, `{}` },
		"timeout":      func(f *fakeStripe) { f.delay = time.Second },
		"wrong amount": func(f *fakeStripe) { f.amountDelta = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{timeout: 200 * time.Millisecond})
			e.setOnHand(e.it.A, 3)
			b := e.browser()
			b.add(e.it.A, "2")
			_, form := b.ready("1", "13")
			e.stripe.set(fail)
			if w := b.checkout(form); w.Code != http.StatusServiceUnavailable {
				t.Fatalf("checkout = %d, want 503", w.Code)
			}
			e.wantStock(e.it.A, 3, 0, 0)
			if q := b.lines()[e.it.A]; q != 2 {
				t.Errorf("cart quantity = %d, want 2", q)
			}
		})
	}
}

// TestShopStock_ExpiredIsFreedOnce は、期限の切れた決済待ちの分が、通知が重なっても1回だけ空き、
// 通知が無くても定期の片づけで空くことを確かめます（TC-303）。
// 不変条件: SHOP-INV-76
func TestShopStock_ExpiredIsFreedOnce(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a := e.it.A
	e.setOnHand(a, 3)
	b := e.browser()
	b.add(a, "2")
	e.startedCheckout(b)
	e.wantStock(a, 3, 0, 2)
	session := e.lastSession()
	e.stripe.setState(session, "expired")
	e.expired("evt_1", session, http.StatusOK)
	e.expired("evt_2", session, http.StatusOK)
	e.now = e.now.Add(2 * time.Hour)
	e.sweep()
	e.wantStock(a, 3, 0, 0)

	e.startedCheckout(b)
	e.stripe.setState(e.lastSession(), "expired")
	e.wantStock(a, 3, 0, 2)
	e.now = e.now.Add(35*time.Minute + time.Second)
	e.sweep()
	e.wantStock(a, 3, 0, 0)
}

// TestShopStock_UnknownPaymentKeepsTheHold は、期限が過ぎても、Stripe に確かめられない間は在庫を空けないことを確かめます（TC-304）。
// 不変条件: SHOP-INV-76、SHOP-INV-26
func TestShopStock_UnknownPaymentKeepsTheHold(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	e.setOnHand(e.it.A, 3)
	b := e.browser()
	b.add(e.it.A, "2")
	e.startedCheckout(b)
	e.stripe.set(func(f *fakeStripe) { f.readStatus = 500 })
	e.now = e.now.Add(2 * time.Hour)
	e.sweep()
	e.wantStock(e.it.A, 3, 0, 2)
}

// TestShopStock_PaidMovesHeldToSold は、支払い済みになると決済中が売約済みに移り、売れる数と手元の数は変わらず、
// 通知が重なっても同じことを確かめます（TC-305）。
// 不変条件: SHOP-INV-76
func TestShopStock_PaidMovesHeldToSold(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	e.setOnHand(e.it.A, 3)
	b := e.browser()
	b.add(e.it.A, "1")
	e.startedCheckout(b)
	e.wantStock(e.it.A, 3, 0, 1)
	for _, ev := range []string{"evt_1", "evt_1", "evt_2"} {
		e.completed(ev, e.lastSession(), http.StatusOK)
		e.wantStock(e.it.A, 3, 1, 0)
	}
}

// TestShopStock_OwnHoldCanStartOver は、最後の1つの決済の画面から戻った本人は始め直せて、決済中は1のままなことを確かめます（TC-306）。
// 不変条件: SHOP-INV-76、SHOP-INV-80
func TestShopStock_OwnHoldCanStartOver(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a := e.it.A
	e.setOnHand(a, 1)
	b, other := e.browser(), e.browser()
	b.add(a, "1")
	other.add(a, "1")
	e.startedCheckout(b)
	first := e.lastSession()
	mustNotContain(t, b.get("/cart").Body.String(), "売り切れ")
	e.startedCheckout(b)
	if e.lastSession() == first || e.pending() != 1 {
		t.Errorf("pending = %d, last session %s", e.pending(), e.lastSession())
	}
	e.wantStock(a, 1, 0, 1)
	mustCount(t, noteOf(t, other.get("/cart").Body.String(), a), soldOutLineNote, 1)
	_, form := other.ready("1", "13")
	if w := other.checkout(form); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "試験の手袋は"+soldOutLineNote) {
		t.Errorf("the other person = %d, want the cart with the note", w.Code)
	}
}

// TestShopStock_PaymentIsAcceptedAfterStockEdits は、決済待ちの間に運営者が手元の数を空や0にしても、
// 支払いを受け付けることを確かめます（TC-307）。
// 不変条件: SHOP-INV-76
func TestShopStock_PaymentIsAcceptedAfterStockEdits(t *testing.T) {
	for name, onHand := range map[string]any{"empty": nil, "zero": 0} {
		t.Run(name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			e.setOnHand(e.it.A, 1)
			b := e.browser()
			b.add(e.it.A, "1")
			e.startedCheckout(b)
			e.setOnHand(e.it.A, onHand)
			e.completed("evt_1", e.lastSession(), http.StatusOK)
			if n := e.paid(); n != 1 {
				t.Errorf("paid orders = %d, want 1", n)
			}
			if onHand != nil {
				e.wantStock(e.it.A, 0, 1, 0)
			}
		})
	}
}

// TestShopStock_CheckoutExpiry は、在庫を数える商品を含む注文の決済の画面の期限が35分、含まなければ60分で、
// 要求に足した値では変わらないことを確かめます（TC-308、TC-327）。
// 不変条件: SHOP-INV-82
func TestShopStock_CheckoutExpiry(t *testing.T) {
	for _, c := range []struct {
		name    string
		a, b    bool // カートに入れる（A は在庫を数える商品、B は数えない商品）
		mto     bool // B を受注生産にする
		whenOut string
		onHand  int
		minutes int64
	}{
		{"counted", true, false, false, "", 5, 35},
		{"not counted", false, true, false, "", 5, 60},
		{"both", true, true, false, "", 5, 35},
		{"made to order", false, true, true, "", 5, 60},
		{"made after the order", true, false, false, "make", 0, 35},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			e.setWhenOut(e.it.A, c.whenOut, makeLead, c.onHand)
			if c.mto {
				if _, err := e.run.db.Exec("UPDATE shop_item_terms SET made_to_order=1, lead_time=? WHERE item_id=?", makeLead, e.it.B); err != nil {
					t.Fatal(err)
				}
			}
			b := e.browser()
			if c.a {
				b.add(e.it.A, "1")
			}
			if c.b {
				b.add(e.it.B, "1")
			}
			_, form := b.ready("1", "13")
			form.Set("consent", "1")
			form.Set("expires_at", strconv.FormatInt(e.now.Add(24*time.Hour).Unix(), 10))
			if w := b.checkout(form); w.Code != http.StatusSeeOther {
				t.Fatalf("checkout = %d", w.Code)
			}
			want := strconv.FormatInt(e.now.Unix()+c.minutes*60, 10)
			if got := e.stripe.lastCreate(t).form["expires_at"]; len(got) != 1 || got[0] != want {
				t.Errorf("expires_at = %v, want %s", got, want)
			}
			if got := e.text("SELECT stripe_expires_at FROM shop_orders"); got != want {
				t.Errorf("order expires at %s, want %s", got, want)
			}
		})
	}
}

// TestShopStock_ShortKeepsTheConsentNotice は、売り切れで止めたときに、同意の印を外したことは知らせることを確かめます（TC-345。Q-106）。
// 不変条件: SHOP-INV-80
func TestShopStock_ShortKeepsTheConsentNotice(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order", "SHOP_SHIPMENT_MAIL": "on"}})
	e.setOnHand(e.it.B, 1)
	if _, err := e.run.db.Exec("UPDATE shop_item_terms SET made_to_order=1, lead_time=? WHERE item_id=?", makeLead, e.it.A); err != nil {
		t.Fatal(err)
	}
	b := e.browser()
	b.add(e.it.A, "1")
	b.add(e.it.B, "1")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	e.setOnHand(e.it.B, 0)
	if _, err := e.run.db.Exec("UPDATE shop_item_terms SET made_to_order=0 WHERE item_id=?", e.it.A); err != nil {
		t.Fatal(err)
	}
	body := e.failedCheckout(b.checkout(form), "試験の棒は"+soldOutLineNote, checkoutConsentChanged)
	mustNotContain(t, body, checkoutChangedText)
}
