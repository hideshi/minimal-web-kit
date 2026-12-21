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

// TestShopCartHTMX_RecalculatesInPlace は、htmx の送信には移動でなく計算し直した画面を返し、同意の印をそのフォームの値から残すことを確かめます（TC-230）。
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
	mustContain(t, body, totalRow("送料", "¥800（東京都）"), totalRow("合計", "¥6,800"), `name="consent" value="1" checked`,
		`<p id="cart-status" class="visually-hidden" role="status" aria-live="polite" aria-atomic="true">合計 ¥6,800（税込）・2点。送料: ¥800</p>`)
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
