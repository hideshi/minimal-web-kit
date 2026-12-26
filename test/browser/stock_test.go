package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"testing"

	"github.com/chromedp/chromedp"

	"minimal-web-kit/features/auth/authtest"
)

// 在庫の管理の通しの試験（docs/plans/shop-stock の E2E-13・E2E-14）です。

// stockRow は、在庫の一覧を開き、1行目の数を「|」でつないで返します。
func stockRow(t *testing.T, b *browser, f cartFixture) string {
	t.Helper()
	b.do(t, chromedp.Navigate(f.origin+"/admin/shop/stock"))
	b.waitFor(t, `document.querySelector("h1").textContent === "在庫の一覧" && document.querySelector("tbody tr")`)
	return evaluate[string](t, b, `[...document.querySelectorAll("tbody tr:first-child td")].slice(1).map(e => e.textContent.trim()).join("|")`)
}

// TestStock_LastOneIsSoldOnce は、運営者が在庫数に1を入れた商品を2人がカートに入れ、1人目が決済へ進むと2人目には売り切れと出て
// 決済の画面が増えず、1人目の期限切れの後は2人目が買え、在庫の一覧の数が合うことを確かめます（E2E-13。
// AC-91・AC-94・AC-96・AC-97・AC-99・AC-103・AC-104）。
func TestStock_LastOneIsSoldOnce(t *testing.T) {
	s := newCheckoutStripe(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	const token = "fedcba9876543210fedcba9876543210"
	sum := sha256.Sum256([]byte(token))
	for _, q := range []string{`DELETE FROM shop_cart_lines`, `INSERT INTO owners (id, created_at) VALUES ('second-owner', 0)`,
		`INSERT INTO sessions (token_hash, owner_id, created_at, last_seen_at) VALUES ('` + hex.EncodeToString(sum[:]) + `', 'second-owner', strftime('%s','now'), strftime('%s','now'))`} {
		if _, err := f.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	first, second := f.cookie, &http.Cookie{Name: f.cookie.Name, Value: token}
	detail := fmt.Sprintf("%s/catalog/%d", f.origin, f.glove)
	b := newCheckoutBrowser(t, s)
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin), chromedp.Navigate(fmt.Sprintf("%s/admin/catalog/%d", f.origin, f.glove)))
	b.waitFor(t, `document.getElementById("item-on-hand") !== null`)
	_ = evaluate[any](t, b, `(() => { const e = document.getElementById("item-on-hand"); e.value = "1"; e.form.querySelector("button[type=submit]").click() })()`)
	b.waitFor(t, `document.body.textContent.includes("今は、売約済み0点、決済中0点、売れる数1点です。")`)

	const left, soldOut = `document.querySelector("main").textContent.includes("残り1点")`, `document.querySelector("main").textContent.includes("売り切れ")`
	const add = `form[action^="/cart"] button[type=submit]`
	for _, who := range []*http.Cookie{second, first} {
		b.do(t, siteCookie(f.origin, who), chromedp.Navigate(detail))
		b.waitFor(t, left)
		b.do(t, chromedp.Click(add))
		b.waitFor(t, `location.pathname === "/cart" && document.getElementById("cart-fields")`)
	}
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)

	b.do(t, siteCookie(f.origin, second), chromedp.Navigate(detail))
	b.waitFor(t, soldOut+` && document.querySelector('`+add+`') === null`)
	b.do(t, chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `document.querySelector("main").textContent.includes("売り切れました。「カートから外す」を押してください。")`)
	b.do(t, chromedp.Click(`input[name="method"][value="2"]`)) // 受け取り方は必須の欄なので、選ばないと送れない
	b.waitFor(t, idle+` && document.getElementById("cart-status").textContent.length > 0`)
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, idle)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `document.querySelector("#cart-alert [role=alert]") && document.querySelector("#cart-alert").textContent.includes("試験の手袋は売り切れました。")`)
	s.mu.Lock()
	open := 0
	for _, state := range s.states {
		if state == "open" {
			open++
		}
	}
	s.states["cs_test_1"] = "expired"
	s.mu.Unlock()
	if open != 1 || f.orders("pending") != 1 {
		t.Errorf("open %d, pending %d, want 1, 1", open, f.orders("pending"))
	}

	f.notify(t, "checkout.session.expired", "cs_test_1")
	b.do(t, chromedp.Navigate(detail))
	b.waitFor(t, left)
	b.do(t, chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href.startsWith("https://checkout.stripe.com/c/pay/") && document.getElementById("pay")`)
	session := evaluate[string](t, b, `location.pathname.split("/").pop()`)
	b.do(t, chromedp.Click("#pay"))
	b.waitFor(t, `document.getElementById("done") !== null`)
	f.notifyPaid(t, session)
	if got := stockRow(t, b, f); got != "1|1|0|0（売り切れ）" {
		t.Errorf("stock = %s", got)
	}
	if n := f.orders("pending"); n != 0 {
		t.Errorf("pending %d, want 0", n)
	}
}

// TestStock_ShippedReturnedAndCancelled は、発送済みにする、支払い済みに戻す、もう一度発送済みにする、キャンセルにする（商品が手元にあるかを
// 選ばないと保存できない）たびに、在庫の一覧の在庫数と売約済みが合うことを確かめます（E2E-14。AC-108・AC-109・AC-110・AC-112・AC-113）。
func TestStock_ShippedReturnedAndCancelled(t *testing.T) {
	s := newCheckoutStripe(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	for _, q := range []string{
		fmt.Sprintf(`UPDATE shop_item_terms SET on_hand = 5 WHERE item_id = %d`, f.glove),
		`INSERT INTO shop_orders (id, number, status, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, paid_at, updated_at)
			VALUES (1, 'ORD-STOCKE2E', 'paid', '宅配便', 1, 13, 3000, 800, 3800, 'cs_test_stock', 0, 0, 1, 1, 1)`,
		fmt.Sprintf(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (1, 1, %d, '試験の手袋', 3000, 1, 0, '5日以内に発送')`, f.glove),
	} {
		if _, err := f.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	b := newCheckoutBrowser(t, s)
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin))
	want := func(step, row string) {
		t.Helper()
		if got := stockRow(t, b, f); got != row {
			t.Errorf("%s: stock = %s, want %s", step, got, row)
		}
	}
	const saved, submit = `document.querySelector("h1").textContent === "注文: ORD-STOCKE2E" && document.body.textContent.includes("保存しました。")`, "main form button[type=submit]"
	edit := func(values ...string) {
		t.Helper()
		b.do(t, chromedp.Navigate(f.origin+"/admin/shop/orders/1/edit"))
		for _, v := range values {
			b.do(t, chromedp.Click(v))
		}
		b.do(t, chromedp.Click(submit))
	}
	ship := func() {
		t.Helper()
		b.do(t, chromedp.Navigate(f.origin+"/admin/shop/orders/1"))
		shipInBrowser(t, b, "1111-2222-3333")
	}
	want("paid", "5|1|0|4")
	ship()
	want("shipped", "4|0|0|4")
	edit(`input[name="status"][value="paid"]`)
	b.waitFor(t, saved)
	want("taken back", "5|1|0|4")
	ship()
	want("shipped again", "4|0|0|4")
	edit(`input[name="status"][value="cancelled"]`)
	b.waitFor(t, `document.getElementById("order-goods-error") && document.getElementById("order-goods-error").textContent.includes("商品が手元にあるかを選んでください。")`)
	want("not answered", "4|0|0|4")
	if f.orders("shipped") != 1 {
		t.Error("the status changed without the answer")
	}
	edit(`input[name="status"][value="cancelled"]`, `input[name="goods"][value="here"]`)
	b.waitFor(t, saved)
	want("cancelled", "5|0|0|5")
}
