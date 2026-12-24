package test

// 在庫の管理のうち、公開の画面とカートの試験（TASK-24。TC-291〜TC-298、TC-326）。

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	soldOutLineNote = "売り切れました。「カートから外す」を押してください。"
	soldOutAddText  = "売り切れのため、カートに入れられませんでした。"
	oneLeftNote     = "残り1点です。数量を1にしてください。"
)

// mustCount は、body の中に text がちょうど n 回あることを確かめます。
func mustCount(t *testing.T, body, text string, n int) {
	t.Helper()
	if got := strings.Count(body, text); got != n {
		t.Errorf("%q appears %d times, want %d", text, got, n)
	}
}

// cardOf は、公開の一覧のうち、題名 title のカードの HTML です。
func cardOf(t *testing.T, list, title string) string {
	t.Helper()
	for _, c := range strings.Split(list, `<li class="card`)[1:] {
		if strings.Contains(c, ">"+title+"</a>") {
			return c
		}
	}
	t.Fatalf("no card for %s", title)
	return ""
}

// noteOf は、カートの項目 id の行の案内の入れ物の中身です。
func noteOf(t *testing.T, body, id string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `<div id="qty-`+id+`-note">`)
	if !ok {
		t.Fatalf("no note of %s", id)
	}
	note, _, _ := strings.Cut(rest, "</div>")
	return note
}

// TestShopStock_SoldOutIsShown は、売り切れの商品に、価格と「売り切れ」だけを出すことを確かめます（TC-291）。
// 不変条件: SHOP-INV-79
func TestShopStock_SoldOutIsShown(t *testing.T) {
	e := newShopCatalog(t, true)
	order := func() []string {
		list := e.get("/catalog", false).Body.String()
		var titles []string
		for _, c := range strings.Split(list, `<li class="card`)[1:] {
			for _, title := range []string{"棒", "盾", "槍"} {
				if strings.Contains(c, ">"+title+"</a>") {
					titles = append(titles, title)
				}
			}
		}
		return titles
	}
	zero := e.item("棒", url.Values{"price": {"5000"}, "on_hand": {"9"}}, true)
	short := e.item("盾", url.Values{"price": {"5000"}, "on_hand": {"9"}}, true)
	e.item("槍", url.Values{"price": {"5000"}}, true)
	before := order()
	e.setOnHand(zero, 1)
	e.stockOrder("paid", zero, 1, 0)
	e.setOnHand(short, 1)
	e.stockOrder("making", short, 2, 0)
	if after := order(); len(after) != 3 || strings.Join(after, "") != strings.Join(before, "") {
		t.Errorf("order of the list = %v, want %v", after, before)
	}
	list := e.get("/catalog", false).Body.String()
	for id, title := range map[string]string{zero: "棒", short: "盾"} {
		card := cardOf(t, list, title)
		mustCount(t, card, shopPriceText, 1)
		mustCount(t, card, "売り切れ", 1)
		detail := e.get("/catalog/"+id, false).Body.String()
		mustCount(t, detail, shopPriceText, 1)
		mustCount(t, detail, "売り切れ", 1)
		mustCount(t, detail, `<a href="/cart">カートを見る</a>`, 1)
		for _, gone := range []string{"カートに入れる", "発送の目安", "送料は、", `name="quantity"`, "残り"} {
			mustCount(t, detail, gone, 0)
		}
	}
	mustCount(t, cardOf(t, list, "槍"), "売り切れ", 0)
}

// TestShopStock_SoldOutCannotBeAdded は、売り切れの商品が、直接の要求でもカートに入らないことを確かめます（TC-292）。
// 不変条件: SHOP-INV-80
func TestShopStock_SoldOutCannotBeAdded(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"5000"}, "on_hand": {"0"}}, true)
	other := e.item("盾", url.Values{"price": {"5000"}}, true)
	sessions := shopCount(t, e, "SELECT count(*) FROM sessions")
	newcomer := e.browser()
	for _, q := range []string{"1", "4"} {
		w := newcomer.add(id, q)
		if w.Code != http.StatusOK {
			t.Fatalf("add %s: %d", q, w.Code)
		}
		mustCount(t, w.Body.String(), soldOutAddText, 1)
		mustCount(t, w.Body.String(), "カートに入れる</button>", 0)
		mustContain(t, w.Body.String(), shopPriceText, "<strong>売り切れ</strong>")
	}
	if n := shopCount(t, e, "SELECT count(*) FROM sessions"); n != sessions || newcomer.cookie != nil {
		t.Errorf("sessions = %d, want %d", n, sessions)
	}
	b := e.browser()
	b.add(other, "1")
	mustCount(t, b.add(id, "1").Body.String(), soldOutAddText, 1)
	if got := b.lines(); len(got) != 1 || got[other] != 1 {
		t.Errorf("lines = %v", got)
	}
}

// TestShopStock_LeftIsShownUpToThree は、残りの数を3点以下のときだけ出すことを確かめます（TC-293）。
// 不変条件: SHOP-INV-79
func TestShopStock_LeftIsShownUpToThree(t *testing.T) {
	e := newShopCatalog(t, true)
	for onHand, want := range map[string]string{"1": "残り1点", "3": "残り3点", "4": "", "": ""} {
		id := e.item("棒"+onHand, url.Values{"price": {"5000"}, "on_hand": {onHand}}, true)
		card := cardOf(t, e.get("/catalog", false).Body.String(), "棒"+onHand)
		detail := e.get("/catalog/"+id, false).Body.String()
		for name, body := range map[string]string{"card": card, "detail": detail} {
			if want != "" {
				mustCount(t, body, want, 1)
			} else if strings.Contains(body, "残り") || strings.Contains(body, "4点") {
				t.Errorf("%s of %q shows the number", name, onHand)
			}
			mustCount(t, body, "売り切れ", 0)
		}
		mustCount(t, detail, "カートに入れる</button>", 1)
	}
}

// TestShopStock_AddUpToWhatIsLeft は、選べる数と、直接送った数の上限が、売れる数までであることを確かめます（TC-294）。
// 不変条件: SHOP-INV-80
func TestShopStock_AddUpToWhatIsLeft(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"5000"}, "on_hand": {"2"}}, true)
	one := e.item("盾", url.Values{"price": {"5000"}, "on_hand": {"1"}}, true)
	if got := optionValues(t, e.get("/catalog/"+id, false).Body.String(), "cart-qty"); !sameValues(got, "1", "2") {
		t.Errorf("options = %v, want 1..2", got)
	}
	if body := e.get("/catalog/"+one, false).Body.String(); strings.Contains(body, `id="cart-qty"`) || strings.Count(body, `<input type="hidden" name="quantity" value="1">`) != 1 {
		t.Error("the quantity field is shown for the last one")
	}
	b := e.browser()
	body := b.add(id, "3").Body.String()
	mustCount(t, body, "残り2点です。2つ以下にしてください。", 1)
	mustCount(t, body, "1回のご注文で", 0)
	if len(b.lines()) != 0 || b.cookie != nil {
		t.Errorf("lines = %v", b.lines())
	}
	mustCount(t, b.add(one, "2").Body.String(), "残り1点です。入れられるのは1つだけです。", 1)
	b.add(id, "1")
	mustCount(t, b.add(id, "2").Body.String(), "残り2点です。今カートに1つ入っているので、あと1つまで入れられます。", 1)
	if got := b.lines(); len(got) != 1 || got[id] != 1 {
		t.Errorf("lines = %v, want 1", got)
	}
	if w := b.add(id, "1"); w.Code != http.StatusSeeOther {
		t.Fatalf("add up to the stock: %d", w.Code)
	}
	mustCount(t, b.add(id, "1").Body.String(), "残り2点です。今カートに2つ入っているので、これ以上は入れられません。", 1)
	if got := b.lines(); got[id] != 2 {
		t.Errorf("lines = %v, want 2", got)
	}
}

// TestShopStock_LargeLimitHidesNumberUntilAsked は、残りが4点以上で1回の上限より少ないとき、詳細からは残りの数が読めず、
// それより多く入れようとした人にだけ、残りの数を示すことを確かめます（TC-326 の境目）。
// 不変条件: SHOP-INV-79、SHOP-INV-80
func TestShopStock_LargeLimitHidesNumberUntilAsked(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"5000"}, "on_hand": {"5"}, "max_quantity": {"10"}}, true)
	body := e.get("/catalog/"+id, false).Body.String()
	if got := optionValues(t, body, "cart-qty"); len(got) != 10 {
		t.Errorf("options = %v, want 1..10", got)
	}
	mustCount(t, body, "残り", 0)
	b := e.browser()
	mustCount(t, b.add(id, "6").Body.String(), "残り5点です。5つ以下にしてください。", 1)
	if w := b.add(id, "5"); w.Code != http.StatusSeeOther {
		t.Errorf("add 5 = %d", w.Code)
	}
}

// TestShopStock_ShortLineKeepsQuantityAndAsks は、後から足りなくなった行の案内と、直し方を確かめます（TC-295、TC-297）。
// 不変条件: SHOP-INV-80
func TestShopStock_ShortLineKeepsQuantityAndAsks(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a := e.it.A
	b := e.browser()
	b.add(a, "2")
	_, form := b.ready("1", "13")
	parts := strings.Count(b.hxUpdate(form).Body.String(), "hx-swap-oob")
	e.setOnHand(a, 1)

	body, form := b.ready("1", "13")
	mustCount(t, noteOf(t, body, a), oneLeftNote, 1)
	mustContain(t, body, "小計 <span class=\"nowrap\">¥6,000", "商品の合計</th><td>¥6,000")
	if got := optionValues(t, body, "qty-"+a); !sameValues(got, "0", "1", "2") {
		t.Errorf("options = %v, want 0..2", got)
	}
	e.failedCheckout(b.checkout(form), "試験の手袋は"+oneLeftNote)
	if got := b.lines()[a]; got != 2 {
		t.Fatalf("quantity = %d, want 2", got)
	}

	// 増やせない。htmx の送信でも同じ案内で、部品の数は変わらない
	w := b.update(url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}})
	mustContain(t, w.Body.String(), "残り1点です。カートに2つ入っています。")
	mustCount(t, w.Body.String(), "1回のご注文で", 0)
	if got := b.lines()[a]; got != 2 {
		t.Fatalf("quantity = %d, want 2", got)
	}
	form.Set("qty-"+a, "2")
	live := b.hxUpdate(form).Body.String()
	mustCount(t, noteOf(t, live, a), oneLeftNote, 1)
	mustCount(t, live, "hx-swap-oob", parts)
	form.Set("qty-"+a, "1")
	live = b.hxUpdate(form).Body.String()
	mustCount(t, noteOf(t, live, a), "残り", 0)
	mustCount(t, live, "hx-swap-oob", parts)
	if got := b.lines()[a]; got != 1 {
		t.Errorf("quantity = %d, want 1", got)
	}
	_, form = b.ready("1", "13")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Errorf("checkout after the fix = %d", w.Code)
	}
}

// TestShopStock_SoldOutLineMustBeRemoved は、後から売り切れた行を、外すまで決済へ進めないことを確かめます（TC-296）。
// 不変条件: SHOP-INV-80
func TestShopStock_SoldOutLineMustBeRemoved(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a, d := e.it.A, e.it.D
	b := e.browser()
	b.add(a, "2")
	b.add(d, "1")
	e.setOnHand(a, 0)
	body, form := b.ready("1", "13")
	note := noteOf(t, body, a)
	mustCount(t, note, soldOutLineNote, 1)
	mustCount(t, note, "今はお求めいただけません", 0)
	mustContain(t, body, "小計 <span class=\"nowrap\">—", "商品の合計</th><td>¥2,999")
	e.failedCheckout(b.checkout(form), "試験の手袋は"+soldOutLineNote)
	// 数を変える要求は、変えずに残す
	for _, q := range []string{"1", "3"} {
		if w := b.update(url.Values{"qty-" + a: {q}}); w.Code != http.StatusSeeOther {
			t.Errorf("update to %s = %d", q, w.Code)
		}
		if got := b.lines()[a]; got != 2 {
			t.Errorf("quantity after %s = %d, want 2", q, got)
		}
	}
	b.update(url.Values{"qty-" + a: {"0"}})
	if got := b.lines(); len(got) != 1 || got[d] != 1 {
		t.Errorf("lines = %v", got)
	}
	mustCount(t, b.get("/cart").Body.String(), "売り切れ", 0)
}

// TestShopStock_SmallerLimitSpeaks は、1回の上限と売れる数を両方超えたら、小さい方の案内だけを出すことを確かめます（TC-298）。
// 不変条件: SHOP-INV-70、SHOP-INV-80
func TestShopStock_SmallerLimitSpeaks(t *testing.T) {
	const lowered = "この商品は1回のご注文で1つまでになりました。数量を1以下にしてください。"
	for _, c := range []struct {
		max, onHand            int
		note, other, inFailure string
	}{
		{2, 1, oneLeftNote, "1回のご注文で", "試験の手袋は" + oneLeftNote},
		{1, 2, lowered, "残り", "試験の手袋は1回のご注文で1つまでです。数量を1以下にしてください。"},
	} {
		e := newCheckoutShop(t, checkoutOpts{})
		a := e.it.A
		b := e.browser()
		b.add(a, "3")
		if _, err := e.run.db.Exec("UPDATE shop_item_terms SET max_quantity=?, on_hand=? WHERE item_id=?", c.max, c.onHand, a); err != nil {
			t.Fatal(err)
		}
		body, form := b.ready("1", "13")
		mustCount(t, body, c.note, 1)
		mustCount(t, body, c.other, 0)
		failed := e.failedCheckout(b.checkout(form), c.inFailure)
		mustCount(t, failed, c.inFailure, 1)
		mustCount(t, failed, c.other, 0)
	}
}

// TestShopStock_LargeNumberIsNeverPublic は、4点以上の数が、公開のどの応答にも出ないことを確かめます（TC-326）。
// 不変条件: SHOP-INV-79
func TestShopStock_LargeNumberIsNeverPublic(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a := e.it.A
	e.setOnHand(a, 5317)
	b := e.browser()
	bodies := map[string]string{"list": b.get("/catalog").Body.String(), "detail": b.get("/catalog/" + a).Body.String(), "over": b.add(a, "4").Body.String()}
	mustCount(t, bodies["over"], "この商品は1回のご注文で3つまでです。", 1)
	b.add(a, "3")
	var form url.Values
	bodies["cart"], form = b.ready("1", "13")
	bodies["live"] = b.hxUpdate(form).Body.String()
	form.Set("qty-"+a, "4")
	bodies["cart over"] = b.hxUpdate(form).Body.String()
	mustContain(t, bodies["cart over"], "この商品は1回のご注文で3つまでです。")
	for name, body := range bodies {
		if strings.Contains(body, "5317") || strings.Contains(body, "5,317") || strings.Contains(body, "残り") {
			t.Errorf("%s shows the number", name)
		}
	}
}

// TestShopStock_OwnPendingIsNotSoldOut は、自分の決済待ちの分では、自分のカートが売り切れにならないことを確かめます（TC-306 のカートの表示の部分）。
// 不変条件: SHOP-INV-80
func TestShopStock_OwnPendingIsNotSoldOut(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a := e.it.A
	e.setOnHand(a, 1)
	b, other := e.browser(), e.browser()
	b.add(a, "1")
	other.add(a, "1")
	e.startedCheckout(b)
	mustCount(t, b.get("/cart").Body.String(), "売り切れ", 0)
	mustCount(t, noteOf(t, other.get("/cart").Body.String(), a), soldOutLineNote, 1)
	mustCount(t, e.get("/catalog/"+a, false).Body.String(), "売り切れ", 1)
}

// TestShopStock_ShortageDoesNotSuggestContact は、残りが足りないときは、お問い合わせへ案内しないことを確かめます（Q-101 の3）。
// 不変条件: SHOP-INV-80
func TestShopStock_ShortageDoesNotSuggestContact(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{contact: true})
	id := e.item("棒", url.Values{"price": {"5000"}, "on_hand": {"1"}}, true)
	b := e.browser()
	b.add(id, "1")
	for name, body := range map[string]string{
		"add":  b.add(id, "1").Body.String(),
		"cart": b.update(url.Values{"qty-" + id: {"2"}}).Body.String(),
	} {
		mustContain(t, body, "残り1点です。")
		if strings.Contains(body, "ご希望のときは") {
			t.Errorf("%s suggests to contact", name)
		}
	}
}
