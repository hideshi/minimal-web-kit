package test

// カートの送料と合計を、欄を変えたときに htmx で計算し直す試験（TASK-22。Q-45）。
// ブラウザでの動き（差し替え・フォーカス・読み上げの領域）は test/browser/cart_htmx_test.go で確かめる。

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// hxUpdate は、htmx と同じ見出しで、カートの画面のフォームを送ります。
func (b *shopBrowser) hxUpdate(values url.Values) *httptest.ResponseRecorder {
	b.e.t.Helper()
	m := csrfInput.FindStringSubmatch(b.get("/cart").Body.String())
	if m == nil {
		b.e.t.Fatal("the cart page has no csrf token")
	}
	values.Set("csrf_token", m[1])
	// 同意の欄の版も、開いた画面の値を送る（ブラウザと同じ。Q-46）
	if k := regexp.MustCompile(`name="consent_key" value="([0-9a-f]*)"`).FindStringSubmatch(b.get("/cart?" + values.Encode()).Body.String()); k != nil && !values.Has("consent_key") {
		values.Set("consent_key", k[1])
	}
	return b.send(http.MethodPost, "/cart", values, map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:8080", "HX-Request": "true"})
}

// TestShopCartHTMX_LoadsOnlyWithLines は、行のあるカートの画面だけ htmx を読み込み、その応答だけ script-src を 'self' にすることを確かめます（TC-229）。
func TestShopCartHTMX_LoadsOnlyWithLines(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	empty := b.get("/cart")
	if strings.Contains(empty.Body.String(), "js/htmx.min.js") || !strings.Contains(empty.Header().Get("Content-Security-Policy"), "script-src 'none'") {
		t.Errorf("the empty cart loads htmx: CSP %q", empty.Header().Get("Content-Security-Policy"))
	}
	b.add(it.A, "1")
	cart := b.get("/cart")
	csp := cart.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self';", "form-action 'self' https://checkout.stripe.com;"} {
		if !strings.Contains(csp, want) {
			t.Errorf("cart CSP %q lacks %q", csp, want)
		}
	}
	mustContain(t, cart.Body.String(), "js/htmx.min.js", `name="htmx-config"`, `hx-post="/cart"`, `hx-trigger="change"`,
		`id="cart-status" class="visually-hidden" role="status"`, `<button type="submit" class="btn btn-secondary" formnovalidate>数量と送料を計算し直す</button>`)
	// ほかの物販の画面は読み込まない
	if over := b.add(it.A, "3"); strings.Contains(over.Body.String(), "js/htmx.min.js") || !strings.Contains(over.Header().Get("Content-Security-Policy"), "script-src 'none'") {
		t.Error("the limit page loads htmx")
	}
}

// TestShopCartHTMX_RecalculatesInPlace は、htmx の送信には移動でなく計算し直した画面を返し、表示の部分だけに差し替えの印を付け、
// 入力の欄（数量・同意）には付けないことを確かめます（TC-230、Q-46 の案A）。
// 不変条件: SHOP-INV-38、SHOP-INV-51
func TestShopCartHTMX_RecalculatesInPlace(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	w := b.hxUpdate(choose("1", "13", url.Values{"qty-" + it.A: {"2"}, "price-" + it.A: {"3000"}, "consent": {"1"}}))
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200", w.Code)
	}
	body := w.Body.String()
	mustContain(t, body, totalRow("送料", "¥800（東京都）"), totalRow("合計", "¥6,800"),
		`<p id="cart-status" class="visually-hidden" role="status" aria-live="polite" aria-atomic="true" hx-swap-oob="innerHTML">合計 ¥6,800（税込）・2点。送料: ¥800</p>`,
		`id="cart-summary" hx-swap-oob="true"`, `id="cart-figures" hx-swap-oob="true"`, `id="cart-repeat" hx-swap-oob="true"`, `id="cart-alert" hx-swap-oob="true"`,
		`id="line-`+it.A+`-info" hx-swap-oob="true"`, `id="line-`+it.A+`-subtotal" hx-swap-oob="true"`,
		`<div class="cart-line-qty qty-select" id="line-`+it.A+`-qty">`, `<div id="cart-consent-block">`)
	if got := b.lines()[it.A]; got != 2 {
		t.Errorf("line = %d, want 2", got)
	}
	// 移動しないので、URL にも何も載らない。htmx でない送信は今までどおり 303
	if loc := w.Header().Get("Location"); loc != "" {
		t.Errorf("Location = %q", loc)
	}
	if w := b.update(choose("1", "13", nil)); w.Code != http.StatusSeeOther {
		t.Errorf("plain POST = %d, want 303", w.Code)
	}
	// 普通に開いた画面には、差し替えの印が無い
	if strings.Contains(b.get("/cart").Body.String(), "hx-swap-oob") {
		t.Error("a plain page has hx-swap-oob")
	}
}

// TestShopCartHTMX_ConsentIsReplacedOnlyWhenItChanges は、同意の欄の文か必須・任意が変わったときだけ欄を差し替え、そのとき印を外すことを確かめます。
// 送信中に本人が外した印を、前の応答が付け直さない（再レビューの RR-1、TC-236）。
// 不変条件: SHOP-INV-38、SHOP-INV-43
func TestShopCartHTMX_ConsentIsReplacedOnlyWhenItChanges(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	// 受け取り方を選ぶ前の画面には同意の欄が無い（版は空）。住所の要る受け取り方を選ぶと、任意の欄が出る。送った印は使わず、外した欄を出す
	w := b.hxUpdate(choose("1", "13", url.Values{"qty-" + it.A: {"1"}, "price-" + it.A: {"3000"}, "consent": {"1"}, "consent_key": {""}}))
	body := w.Body.String()
	mustContain(t, body, `<div id="cart-consent-block" hx-swap-oob="true">`, `id="cart-consent"`)
	if strings.Contains(body, `name="consent" value="1" checked`) {
		t.Error("a changed consent field came back checked")
	}
	key := regexp.MustCompile(`name="consent_key" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if key == nil {
		t.Fatal("no consent key")
	}
	// 同じ欄のまま数量だけを変えると、欄に触れない（印の有無を問わず）
	for _, consent := range []string{"1", ""} {
		w := b.hxUpdate(choose("1", "13", url.Values{"qty-" + it.A: {"2"}, "price-" + it.A: {"3000"}, "consent": {consent}, "consent_key": {key[1]}}))
		if !strings.Contains(w.Body.String(), `<div id="cart-consent-block">`) {
			t.Errorf("consent %q: the consent block is replaced", consent)
		}
	}
	// 住所の要らない受け取り方に変えると、欄が無くなる（空の入れ物に差し替える）
	w = b.hxUpdate(choose("4", "", url.Values{"qty-" + it.A: {"2"}, "price-" + it.A: {"3000"}, "consent_key": {key[1]}}))
	if !strings.Contains(w.Body.String(), `<div id="cart-consent-block" hx-swap-oob="true">`) || strings.Contains(w.Body.String(), `id="cart-consent"`) {
		t.Error("the consent field is not removed")
	}
}

// TestShopCartHTMX_RemovingALineReopens は、htmx の送信で行を外すと、受け取り方と都道府県を載せた URL で画面ごと開き直させ、
// 同意は載せないことを確かめます（Q-46 の案A、TC-237）。
func TestShopCartHTMX_RemovingALineReopens(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	b.add(it.B, "1")
	w := b.hxUpdate(choose("1", "13", url.Values{"qty-" + it.A: {"0"}, "qty-" + it.B: {"1"}, "consent": {"1"}}))
	if w.Code != http.StatusOK || w.Header().Get("HX-Redirect") != "/cart?notice=updated&method=1&pref=13" || w.Body.Len() != 0 {
		t.Errorf("code %d, HX-Redirect %q, body %d bytes", w.Code, w.Header().Get("HX-Redirect"), w.Body.Len())
	}
	if lines := b.lines(); len(lines) != 1 || lines[it.B] != 1 {
		t.Errorf("lines = %v", lines)
	}
}

// TestShopCartHTMX_OtherTabChangesReopen は、htmx の送信の行の集まりが今のカートの行の集まりと違うとき（ほかのタブで外した・足した）、
// 画面ごと開き直させることを確かめます（TC-239、再々レビューの R3-2）。
// 不変条件: SHOP-INV-51
func TestShopCartHTMX_OtherTabChangesReopen(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	b.add(it.B, "1")
	// ほかのタブで A を外した後の、古い画面からの送信
	b.hxUpdate(url.Values{"qty-" + it.A: {"0"}, "qty-" + it.B: {"1"}})
	w := b.hxUpdate(choose("1", "13", url.Values{"qty-" + it.A: {"1"}, "qty-" + it.B: {"2"}, "consent": {"1"}}))
	if w.Code != http.StatusOK || w.Header().Get("HX-Redirect") != "/cart?notice=updated&method=1&pref=13" || w.Body.Len() != 0 {
		t.Errorf("removed elsewhere: code %d, HX-Redirect %q, body %d bytes", w.Code, w.Header().Get("HX-Redirect"), w.Body.Len())
	}
	if lines := b.lines(); len(lines) != 1 || lines[it.B] != 2 {
		t.Errorf("lines = %v", lines)
	}
	// ほかのタブで C を足した後の、古い画面からの送信
	b.add(it.C, "1")
	w = b.hxUpdate(url.Values{"qty-" + it.B: {"1"}})
	if w.Code != http.StatusOK || w.Header().Get("HX-Redirect") != "/cart?notice=updated" || w.Body.Len() != 0 {
		t.Errorf("added elsewhere: code %d, HX-Redirect %q, body %d bytes", w.Code, w.Header().Get("HX-Redirect"), w.Body.Len())
	}
	// 数は同じで中身が違う（ほかのタブで B を外して A を足した後に、B・C の画面から送る）
	b.hxUpdate(url.Values{"qty-" + it.B: {"0"}, "qty-" + it.C: {"1"}})
	b.add(it.A, "1")
	w = b.hxUpdate(url.Values{"qty-" + it.B: {"1"}, "qty-" + it.C: {"1"}})
	if w.Header().Get("HX-Redirect") != "/cart?notice=updated" {
		t.Errorf("swapped elsewhere: code %d, HX-Redirect %q", w.Code, w.Header().Get("HX-Redirect"))
	}
	// 同じ行の集まりなら、開き直させずにその場で差し替える
	w = b.hxUpdate(url.Values{"qty-" + it.A: {"1"}, "qty-" + it.C: {"1"}})
	if w.Code != http.StatusOK || w.Header().Get("HX-Redirect") != "" {
		t.Errorf("same lines: code %d, HX-Redirect %q", w.Code, w.Header().Get("HX-Redirect"))
	}
}

// TestShopCartHTMX_LimitErrorInPlace は、htmx の送信で上限を超えたとき、何も変えずに行の誤りつきの画面を返し、読み上げの段落で誤りを先に伝えることを確かめます（TC-231、RR-7）。
// 不変条件: SHOP-INV-6
func TestShopCartHTMX_LimitErrorInPlace(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	w := b.hxUpdate(url.Values{"qty-" + it.A: {"4"}})
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d", w.Code)
	}
	mustContain(t, w.Body.String(), "この商品は1回のご注文で3つまでです。カートに1つ入っています。")
	// 何も変えなかった応答だけは、数量の欄を保存した値で書き戻す（Q-46 の案A）
	mustContain(t, w.Body.String(), `id="line-`+it.A+`-qty" hx-swap-oob="true"`)
	// 読み上げの段落は、変えられなかったことを合計より先に読む（RR-7）
	status := regexp.MustCompile(`<p id="cart-status"[^>]*>([^<]*)</p>`).FindStringSubmatch(w.Body.String())
	if status == nil || !strings.Contains(status[1], ": この商品は1回のご注文で3つまでです。") || !strings.Contains(status[1], " 商品の合計 ") {
		t.Errorf("status = %q", status)
	}
	if got := b.lines()[it.A]; got != 1 {
		t.Errorf("line = %d, want 1", got)
	}
}

// TestShopCartHTMX_OpeningDoesNotAnnounce は、カートの画面を開いたときは（htmx の見出しつきの GET でも）読み上げの領域を空にし、
// 空のカートを開き直させる応答を返さないことを確かめます（読み上げは欄を変えたときだけ。TC-232 の補い）。
func TestShopCartHTMX_OpeningDoesNotAnnounce(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	const quiet = `<p id="cart-status" class="visually-hidden" role="status" aria-live="polite" aria-atomic="true"></p>`
	if w := b.send(http.MethodGet, "/cart", nil, map[string]string{"HX-Request": "true"}); w.Code != http.StatusOK || w.Header().Get("HX-Redirect") != "" {
		t.Errorf("empty cart with HX-Request: code %d, HX-Redirect %q", w.Code, w.Header().Get("HX-Redirect"))
	}
	b.add(it.A, "1")
	for name, w := range map[string]*httptest.ResponseRecorder{
		"plain":      b.get("/cart?method=1&pref=13"),
		"hx-request": b.send(http.MethodGet, "/cart?method=1&pref=13", nil, map[string]string{"HX-Request": "true"}),
	} {
		t.Run(name, func(t *testing.T) { mustContain(t, w.Body.String(), quiet, totalRow("送料", "¥800（東京都）")) })
	}
}

// TestShopCartHTMX_LostSessionReopensCart は、セッションが無くなった後の htmx の送信に、画面ごと開き直させる応答を返すことを確かめます
// （差し替える節の無い空のカートを返さない。レビューの RR-3、TC-235）。
func TestShopCartHTMX_LostSessionReopensCart(t *testing.T) {
	e := newShopCatalog(t, true)
	b := e.browser()
	for name, cookie := range map[string]*http.Cookie{"unknown session": {Name: "session", Value: strings.Repeat("ab", 16)}, "no cookie": nil} {
		b.cookie = cookie
		w := b.send(http.MethodPost, "/cart", url.Values{"csrf_token": {"x"}}, map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:8080", "HX-Request": "true"})
		if w.Code != http.StatusOK || w.Header().Get("HX-Redirect") != "/cart" || w.Header().Get("Location") != "" || w.Body.Len() != 0 {
			t.Errorf("%s: code %d, HX-Redirect %q, Location %q, body %d bytes", name, w.Code, w.Header().Get("HX-Redirect"), w.Header().Get("Location"), w.Body.Len())
		}
	}
	if n := e.allLines(); n != 0 {
		t.Errorf("lines = %d", n)
	}
}

// TestShopCartHTMX_ErrorsAreShownOrReopen は、htmx の送信が形の誤りなら 400 でも差し替える画面（誤りの文と保存した数量）を返し、
// 画面の設定がその 400 を差し替えること、古い画面の CSRF の値なら画面ごと開き直させることを確かめます（Q-46 の案A、TC-238）。
func TestShopCartHTMX_ErrorsAreShownOrReopen(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	page := b.get("/cart").Body.String()
	mustContain(t, page, `{"code":"400","swap":true}`)
	w := b.hxUpdate(url.Values{"qty-" + it.A: {"x"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", w.Code)
	}
	mustContain(t, w.Body.String(), `id="cart-alert" hx-swap-oob="true"`, `id="line-`+it.A+`-qty" hx-swap-oob="true"`, "role=\"alert\"")
	stale := b.send(http.MethodPost, "/cart", url.Values{"csrf_token": {strings.Repeat("0", 43)}, "qty-" + it.A: {"2"}},
		map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:8080", "HX-Request": "true"})
	if stale.Code != http.StatusOK || stale.Header().Get("HX-Redirect") != "/cart" || stale.Body.Len() != 0 {
		t.Errorf("stale token: code %d, HX-Redirect %q, body %d bytes", stale.Code, stale.Header().Get("HX-Redirect"), stale.Body.Len())
	}
	if got := b.lines()[it.A]; got != 1 {
		t.Errorf("line = %d, want 1", got)
	}
}
