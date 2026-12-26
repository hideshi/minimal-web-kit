package browser

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/catalog"
)

// overflowing は、画面の外へはみ出した要素です。横に動かす箱（.table-container）の中は除きます。空なら、はみ出していません。
const overflowing = `(() => {
	const d = document.documentElement, out = [];
	if (d.scrollWidth > d.clientWidth) out.push("page " + d.scrollWidth);
	for (const e of document.querySelectorAll("main *")) {
		const r = e.getBoundingClientRect();
		if (r.width && !e.closest(".table-container, .visually-hidden") && (r.right > d.clientWidth + 0.5 || r.left < -0.5)) out.push(e.tagName + "." + e.className + " " + Math.round(r.right));
	}
	return out.join(", ");
})()`

// TestShopNarrow_CartAndAdmin は、狭い幅で、3行のカートと物販の管理画面が横にはみ出さず、数量の数字が欠けないことを確かめます（TC-186）。
func TestShopNarrow_CartAndAdmin(t *testing.T) {
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", newCheckoutStripe(t).srv.URL)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	long, err := catalog.NewStore(f.db).Save(t.Context(), 0, catalog.Input{Title: "とても長い名前の受注生産の防具一式（左右セット・サイズ調整つき・特別仕様）"})
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE catalog_items SET status = (SELECT status FROM catalog_items WHERE id = ?) WHERE id = ?`, f.glove, long)
	exec(`INSERT INTO shop_item_terms (item_id, price_yen, max_quantity, made_to_order, lead_time) VALUES (?, 1234567, 10, 1, 'ご入金の確認から3週間以内に発送します。')`, long)
	exec(`INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('cart-owner', ?, 10, 1234567, 3, 3)`, long)
	exec(`INSERT INTO shop_orders (id, number, status, needs_review, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, consent_at, created_at, paid_at, updated_at)
		VALUES (1, 'ORD-NARROW22', 'paid', 1, '宅配便', 1, 13, 12345670, 800, 12346470, 'cs_test_narrow', 0, 1, 1, 1, 1, 1)`)
	exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (1, 1, ?, 'とても長い名前の受注生産の防具一式（左右セット・サイズ調整つき・特別仕様）', 1234567, 10, 1, '3週間以内に発送')`, long)

	b := newBrowser(t)
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, setCookie(f.origin, f.cookie), setCookie(f.origin, admin))
	for _, path := range []string{"/cart", "/cart?method=1&pref=13", "/cart?method=2", "/shop/thanks?session_id=cs_none", "/catalog/" + fmt.Sprint(long),
		"/admin/shop/orders", "/admin/shop/orders/1", "/admin/shop/orders/1/edit",
		"/admin/shop/stock", "/admin/shop/methods", "/admin/shop/methods/new", "/admin/shop/methods/1", "/admin/shop/classes", "/admin/shop/zones", "/admin/shop/zones/1", "/admin/shop/rates/1", "/admin/shop/zone-presets/eleven"} {
		b.do(t, chromedp.Navigate(f.origin+path))
		if evaluate[string](t, b, `document.querySelector("h1")?.textContent ?? ""`) == "" {
			t.Fatalf("%s has no heading", path)
		}
		for _, width := range []int64{360, 320} {
			b.do(t, chromedp.EmulateViewport(width, 740))
			if out := evaluate[string](t, b, overflowing); out != "" {
				t.Errorf("%s at %dpx overflows: %s", path, width, out)
			}
		}
	}
	// 数量の選択の欄は、一番長い数字（10）と開く印が収まる幅がある
	b.do(t, chromedp.EmulateViewport(360, 740), chromedp.Navigate(f.origin+"/cart?method=1&pref=13"))
	if n := evaluate[int](t, b, `document.querySelectorAll('select[id^="qty-"]').length`); n != 3 {
		t.Fatalf("%d quantity fields, want 3", n)
	}
	narrow := evaluate[string](t, b, `(() => {
		const ctx = document.createElement("canvas").getContext("2d");
		return [...document.querySelectorAll('select[id^="qty-"]')].filter(s => {
			const c = getComputedStyle(s); ctx.font = c.font;
			const room = s.clientWidth - parseFloat(c.paddingLeft) - parseFloat(c.paddingRight);
			return room < ctx.measureText("10").width;
		}).map(s => s.id).join(", ");
	})()`)
	if narrow != "" {
		t.Errorf("the quantity is cut off: %s", narrow)
	}
}

// TestShopCartRemove_ButtonAndEnter は、「カートから外す」を押した商品だけが外れて選んだ受け取り方が残り、欄で Enter を押しても商品が外れず、
// 決済へ進めなかったときに最初の誤りの欄へフォーカスが移ることを、ブラウザで確かめます（UX-1、A-1。Q-86）。
func TestShopCartRemove_ButtonAndEnter(t *testing.T) {
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", newCheckoutStripe(t).srv.URL)
	b := newBrowser(t)
	b.do(t, chromedp.EmulateViewport(390, 740), setCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	b.do(t, chromedp.Focus(`input[name="method"][value="1"]`))
	b.press(t, "Enter")
	b.waitFor(t, `location.search.includes("notice=updated") && document.activeElement.id === "cart-total"`)
	if f.qty(f.glove) != 1 || f.qty(f.stick) != 1 {
		t.Fatalf("Enter changed the cart: glove %d, stick %d", f.qty(f.glove), f.qty(f.stick))
	}
	b.do(t, chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	b.do(t, chromedp.Click(fmt.Sprintf(`button[form="cart-remove"][name="qty-%d"]`, f.glove)))
	b.waitFor(t, `document.querySelectorAll(".cart-line").length === 1 && document.querySelector('input[name="method"][value="1"]').checked && document.getElementById("cart-pref").value === "13" && document.activeElement.id === "cart-lines"`)
	// 狭い幅でも、外したことが移った先の画面の中に見える（Q-89。UX-13）
	if !evaluate[bool](t, b, `(() => { const n = document.querySelector("#cart-removed [role=status]"), r = n && n.getBoundingClientRect(); return !!r && r.top >= 0 && r.bottom <= innerHeight })()`) {
		t.Error("the notice of the removal is not in view")
	}
	_ = evaluate[any](t, b, `{ const q = document.querySelector(".cart-line select"); q.value = "2"; q.dispatchEvent(new Event("change", {bubbles: true})) }`)
	b.waitFor(t, `document.getElementById("cart-removed").textContent === ""`)
	if f.qty(f.glove) != 0 || f.qty(f.stick) != 2 {
		t.Errorf("after the removal: glove %d, stick %d", f.qty(f.glove), f.qty(f.stick))
	}
	// ブラウザの入力の検査を外して送る（サーバーの誤りの画面を見る）
	_ = evaluate[any](t, b, `document.getElementById("cart-form").noValidate = true; `+pressCheckout)
	b.waitFor(t, `document.querySelector("#cart-alert [role=alert]") && document.activeElement.id === "cart-consent"`)
}

// TestShopNarrow_LargeTextAndStockLink は、文字だけを200%にしてもカートが横にはみ出さないことと、在庫の一覧の商品名から、
// 在庫数の名前と説明の見える所へ移ることを確かめます（B-2、UX-21。Q-110。TC-351）。
func TestShopNarrow_LargeTextAndStockLink(t *testing.T) {
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", newCheckoutStripe(t).srv.URL)
	b := newBrowser(t)
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, setCookie(f.origin, f.cookie), setCookie(f.origin, admin), chromedp.Navigate(f.origin+"/cart?method=1&pref=13"))
	for _, width := range []int64{1200, 800, 640, 600, 480} {
		b.do(t, chromedp.EmulateViewport(width, 740))
		// CSP に当たらないよう、style 属性ではなく CSSOM で変える
		if out := evaluate[string](t, b, `(document.documentElement.style.fontSize = "200%", `+overflowing+`)`); out != "" {
			t.Errorf("the cart with 200%% text at %dpx overflows: %s", width, out)
		}
	}
	// 普通の文字の大きさでは、広い画面は情報・数量・小計が横に並び、狭い画面は情報の下に、数量が左・小計が右に並ぶ
	b.do(t, chromedp.Navigate(f.origin+"/cart?method=1&pref=13"))
	for _, width := range []int64{1200, 700, 390, 320} {
		b.do(t, chromedp.EmulateViewport(width, 740))
		if wrong := evaluate[string](t, b, `[...document.querySelectorAll(".cart-line")].map(line => {
			const [info, qty, sub] = [".cart-line-info", ".cart-line-qty", ".cart-line-subtotal"].map(s => line.querySelector(s).getBoundingClientRect());
			const row = qty.right <= sub.left && sub.top < qty.bottom && sub.bottom > qty.top && Math.abs(line.getBoundingClientRect().right - sub.right) < 30;
			const place = innerWidth >= 640 ? info.right <= qty.left && info.top < qty.bottom : info.bottom <= qty.top && Math.abs(info.left - qty.left) < 1;
			return row && place ? "" : JSON.stringify([info, qty, sub]);
		}).join("")`); wrong != "" {
			t.Errorf("the cart lines at %dpx are out of place: %s", width, wrong)
		}
	}
	if _, err := f.db.Exec(`UPDATE shop_item_terms SET on_hand = 5 WHERE item_id = ?`, f.stick); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int64{1200, 320} {
		b.do(t, chromedp.EmulateViewport(width, 640), chromedp.Navigate(f.origin+"/admin/shop/stock"), chromedp.Click(`.table-stack a`))
		b.waitFor(t, `location.hash === "#item-on-hand" && document.readyState === "complete"`)
		if where := evaluate[string](t, b, `(() => {
			const top = document.querySelector('label[for="item-on-hand"]').getBoundingClientRect().top, bottom = document.getElementById("item-on-hand").getBoundingClientRect().bottom;
			return top >= 0 && bottom <= innerHeight ? "" : top + "〜" + bottom;
		})()`); where != "" {
			t.Errorf("at %dpx the stock field is out of sight: %s", width, where)
		}
	}
}

// TestShopCart_TotalColumnsStay は、受け取り方と都道府県を選んで送料の文が変わっても、合計の表の列の幅が動かず、見出しが折り返さないことを確かめます。
func TestShopCart_TotalColumnsStay(t *testing.T) {
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", newCheckoutStripe(t).srv.URL)
	b := newBrowser(t)
	b.do(t, setCookie(f.origin, f.cookie))
	const headWidth = `document.querySelector("#cart-total th").getBoundingClientRect().width`
	for _, width := range []int64{1200, 700, 390, 320} {
		b.do(t, chromedp.EmulateViewport(width, 740), chromedp.Navigate(f.origin+"/cart"))
		b.waitFor(t, `document.readyState === "complete" && !!window.htmx`)
		first := evaluate[float64](t, b, headWidth)
		for _, step := range []struct{ change, shipping string }{
			{`{ const m = document.querySelector('input[name="method"][value="1"]'); m.checked = true; m.dispatchEvent(new Event("change", {bubbles: true})) }`, "お届け先の都道府県を選ぶと計算します"},
			{`{ const p = document.getElementById("cart-pref"); p.value = "13"; p.dispatchEvent(new Event("change", {bubbles: true})) }`, "¥800（東京都）"},
			{`{ const m = document.querySelector('input[name="method"][value="2"]'); m.checked = true; m.dispatchEvent(new Event("change", {bubbles: true})) }`, "¥500"},
		} {
			_ = evaluate[any](t, b, step.change)
			b.waitFor(t, fmt.Sprintf(`document.querySelector("#cart-total tr:nth-child(2) td").textContent === %q`, step.shipping))
			if now := evaluate[float64](t, b, headWidth); now != first {
				t.Errorf("at %dpx the first column is %.1fpx with %q, want %.1fpx", width, now, step.shipping, first)
			}
		}
		if lines := evaluate[int](t, b, `(() => { const r = document.createRange(); r.selectNodeContents(document.querySelector("#cart-total th")); return r.getClientRects().length })()`); lines != 1 {
			t.Errorf("at %dpx the heading 商品の合計 takes %d lines", width, lines)
		}
	}
}
