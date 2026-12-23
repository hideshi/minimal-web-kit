package test

// カートのレビュー（docs/plans/shop/review-brief-6.md の結果 CR-1〜CR-16）で見つかった穴の試験。

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// setUnbuyable は、項目の価格を空にして「売らない」にします（買えない行を作る）。
func (e *shopCatalog) setUnbuyable(item string) {
	e.t.Helper()
	if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET price_yen = NULL WHERE item_id = ?`, item); err != nil {
		e.t.Fatal(err)
	}
}

// TestShopCartReview_ConsentIsNotTakenFromURL は、同意の印を URL のクエリから受けず、計算し直した後の URL にも載せないことを確かめます（CR-1、Q-45 の案A）。
// 不変条件: SHOP-INV-38
func TestShopCartReview_ConsentIsNotTakenFromURL(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.get("/cart?method=1&pref=13&consent=1").Body.String()
	mustContain(t, body, `name="method" value="1" checked`, `<option value="13" selected>`)
	if strings.Contains(body, `name="consent" value="1" checked`) {
		t.Error("the consent is checked from the URL")
	}
	w := b.update(choose("1", "13", url.Values{"consent": {"1"}}))
	if loc := w.Header().Get("Location"); strings.Contains(loc, "consent") {
		t.Errorf("the consent is carried in the URL: %q", loc)
	}
}

// TestShopCartReview_NothingBuyableHasNoTotal は、買える行が無いカートでは、受け取り方を選んでも送料と合計を出さないことを確かめます（CR-2）。
// 不変条件: SHOP-INV-11、SHOP-INV-52
func TestShopCartReview_NothingBuyableHasNoTotal(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	e.setUnbuyable(it.A)
	for _, c := range []struct{ method, pref string }{{"4", ""}, {"1", "13"}, {"1", "1"}} {
		body := b.get("/cart?method=" + c.method + "&pref=" + c.pref).Body.String()
		mustContain(t, body, totalRow("送料", "—"), totalRow("合計", "—"))
		for _, bad := range []string{totalRow("送料", "¥500"), totalRow("送料", "¥0"), "・0点", "（送料無料）", "送料無料の対象", "（北海道）"} {
			if strings.Contains(body, bad) {
				t.Errorf("method %s pref %s: the page has %q", c.method, c.pref, bad)
			}
		}
	}
}

// describedBy は、数量の選択の aria-describedby の値です。
func describedBy(t *testing.T, body, item string) string {
	t.Helper()
	m := regexp.MustCompile(`<select id="qty-` + item + `"[^>]*aria-describedby="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("qty-%s has no aria-describedby", item)
	}
	return m[1]
}

// TestShopCartReview_RowNotesAreTiedToQuantity は、行の誤りの文（買えない・送れない・上限を下げた）を、その行の数量の欄に結ぶことを確かめます（CR-3、SCR-3 のアクセシビリティ）。
func TestShopCartReview_RowNotesAreTiedToQuantity(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "3")
	b.add(it.B, "1")
	b.add(it.D, "1")
	e.setUnbuyable(it.D)
	if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET max_quantity = 2 WHERE item_id = ?`, it.A); err != nil {
		t.Fatal(err)
	}
	body := b.get("/cart?method=1&pref=47").Body.String()
	for item, text := range map[string]string{
		it.D: "今はお求めいただけません。数量を0にして外してください。",
		it.B: "この受け取り方では沖縄県へお送りできません。",
		it.A: "この商品は1回のご注文で2つまでになりました。",
	} {
		ids := describedBy(t, body, item)
		found := false
		for _, id := range strings.Fields(ids) {
			if m := regexp.MustCompile(`(?s)id="` + regexp.QuoteMeta(id) + `"[^>]*>(.*?)</div>`).FindStringSubmatch(body); m != nil && strings.Contains(m[1], text) {
				found = true
			}
		}
		if !found {
			t.Errorf("qty-%s is not described by %q (aria-describedby=%q)", item, text, ids)
		}
	}
}

// TestShopCartReview_ShipTermsPointToCartLines は、発送の時期の文が、目安の載っている「カートの中身」を指すことを確かめます（CR-4）。
// 不変条件: SHOP-INV-23、SHOP-INV-65
func TestShopCartReview_ShipTermsPointToCartLines(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	mustContain(t, b.get("/cart?method=1&pref=13").Body.String(), "上の「カートの中身」の商品ごとの目安のとおり。")
}

// TestShopCartReview_UnbuyableLineCannotGrow は、買えない行は今の数か0だけを受け、増やす送り方では数量を変えないことを確かめます（CR-5、TC-233）。
func TestShopCartReview_UnbuyableLineCannotGrow(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	e.setUnbuyable(it.A)
	b.update(url.Values{"qty-" + it.A: {"3"}})
	if got := b.lines()[it.A]; got != 1 {
		t.Errorf("unbuyable line = %d, want 1", got)
	}
	b.update(url.Values{"qty-" + it.A: {"0"}})
	if _, ok := b.lines()[it.A]; ok {
		t.Error("an unbuyable line cannot be removed")
	}
}

// TestShopCartReview_SingleMethodIgnoresStaleChoice は、受け取り方が1つだけなら、URL に消した受け取り方の番号が残っていても選ぶことを確かめます（CR-6）。
func TestShopCartReview_SingleMethodIgnoresStaleChoice(t *testing.T) {
	e := newShopCatalog(t, true)
	if _, err := e.run.db.Exec(`INSERT INTO shop_methods (id, name, description, needs_address, flat_yen, sort) VALUES (1, '手渡し', 'ご相談します。', 0, 500, 1)`); err != nil {
		t.Fatal(err)
	}
	item := e.item("試験の手袋", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(item, "1")
	mustContain(t, b.get("/cart?method=99").Body.String(), `name="method" value="1" checked`, totalRow("送料", "¥500"))
}

// TestShopCartReview_NoMethodsSaysSo は、受け取り方が1つも無いとき、今は注文できないことを文で示すことを確かめます（CR-10）。
func TestShopCartReview_NoMethodsSaysSo(t *testing.T) {
	e := newShopCatalog(t, true)
	item := e.item("試験の手袋", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(item, "1")
	mustContain(t, b.get("/cart").Body.String(), "受け取り方が設定されていないため、今はご注文いただけません。")
}

// TestShopCartReview_StaleTokenAsksToReopen は、ほかのセッションの正しい CSRF の値を拒み、カートを開き直す文を出すことを確かめます（CR-11、CR-14 の4）。
// 不変条件: SHOP-INV-21
func TestShopCartReview_StaleTokenAsksToReopen(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	mine, other := e.browser(), e.browser()
	mine.add(it.A, "1")
	other.add(it.A, "1")
	m := csrfInput.FindStringSubmatch(other.get("/cart").Body.String())
	w := mine.send(http.MethodPost, "/cart", url.Values{"csrf_token": {m[1]}, "qty-" + it.A: {"2"}}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code = %d, want 403", w.Code)
	}
	mustContain(t, w.Body.String(), "カートの画面が古くなっています。カートを開き直してから、もう一度お試しください。")
	if got := mine.lines()[it.A]; got != 1 {
		t.Errorf("line = %d, want 1", got)
	}
}

// TestShopCartReview_OriginMustMatchSite は、AUTH_ORIGIN を SITE_URL と違うオリジンにすると起動せず、書かずに違うときは起動の記録で知らせることを確かめます（CR-11、RR-6、TC-234）。
func TestShopCartReview_OriginMustMatchSite(t *testing.T) {
	_, err, _ := startShop(t, shopStart{env: map[string]string{"AUTH_ORIGIN": "http://localhost:8081"}})
	if err == nil || !strings.Contains(err.Error(), "shop config_invalid: AUTH_ORIGIN") {
		t.Errorf("err = %v, want a config error naming AUTH_ORIGIN", err)
	}
	site := "https://shop.example.test"
	if _, err, _ := startShop(t, shopStart{siteURL: &site, env: map[string]string{"AUTH_ORIGIN": "https://shop.example.test", "AUTH_RP_ID": "shop.example.test", "SECURE_COOKIE": "true"}}); err != nil {
		t.Errorf("same origin: %v", err)
	}
	// 既定のポートを書いても同じオリジン（RR-6）
	if _, err, _ := startShop(t, shopStart{siteURL: &site, env: map[string]string{"AUTH_ORIGIN": "https://shop.example.test:443", "AUTH_RP_ID": "shop.example.test", "SECURE_COOKIE": "true"}}); err != nil {
		t.Errorf("same origin with the default port: %v", err)
	}
	portSite := "https://shop.example.test:443"
	if _, err, _ := startShop(t, shopStart{siteURL: &portSite, env: map[string]string{"AUTH_ORIGIN": "https://shop.example.test", "AUTH_RP_ID": "shop.example.test", "SECURE_COOKIE": "true"}}); err != nil {
		t.Errorf("SITE_URL with the default port: %v", err)
	}
	// 書かないときは起動するが、開発用の既定が SITE_URL と違えば記録で知らせる（RR-6）
	_, err, logs := startShop(t, shopStart{env: map[string]string{"AUTH_ORIGIN": ""}})
	if err != nil || !strings.Contains(logs, "shop config_warning") || !strings.Contains(logs, "setting=AUTH_ORIGIN") || strings.Contains(logs, "shop.example.test") {
		t.Errorf("unset AUTH_ORIGIN: err %v, logs %q", err, logs)
	}
	local := "http://localhost:8080"
	if _, err, logs := startShop(t, shopStart{siteURL: &local, env: map[string]string{"AUTH_ORIGIN": ""}}); err != nil || strings.Contains(logs, "setting=AUTH_ORIGIN") {
		t.Errorf("local site: err %v, logs %q", err, logs)
	}
}

// TestShopCartReview_FailureLogsKind は、カートの技術の障害の記録に、エラーの種類を出すことを確かめます（CR-12）。
func TestShopCartReview_FailureLogsKind(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	if _, err := e.run.db.Exec(`DROP TABLE shop_cart_lines`); err != nil {
		t.Fatal(err)
	}
	w := b.get("/cart")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d", w.Code)
	}
	if logs := e.run.logs.String(); !strings.Contains(logs, "shop cart failed") || !strings.Contains(logs, "error_kind=") {
		t.Errorf("the failure log has no kind: %s (body %q)", logs, w.Body.String())
	}
}

// TestShopCartReview_FormActionOnlyForCheckoutForm は、form-action の例外を、決済へ進むフォームのある応答だけに付けることを確かめます（CR-16）。
func TestShopCartReview_FormActionOnlyForCheckoutForm(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	if csp := b.get("/cart").Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
		t.Errorf("empty cart CSP = %q", csp)
	}
	b.add(it.A, "1")
	w := b.update(url.Values{"qty-" + it.A: {"x"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d", w.Code)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
		t.Errorf("400 CSP = %q", csp)
	}
}

// TestShopCartReview_ConsentForBothMails は、承諾等の通知と出荷の知らせの両方を送るとき、両方の文で必須の同意の欄を出すことを確かめます（CR-14 の1）。
// 不変条件: SHOP-INV-38
func TestShopCartReview_ConsentForBothMails(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_SHIPMENT_MAIL": "on"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.get("/cart?method=1&pref=13").Body.String()
	mustContain(t, body, "ご注文受付のお知らせ（承諾等の通知）と、発送のお知らせ（運送会社と送り状番号）を、電子メールでお送りします。", `name="consent" value="1" required`)
	body = b.get("/cart?method=4").Body.String()
	mustContain(t, body, "ご注文受付のお知らせ（承諾等の通知）を、電子メールでお送りします。")
	if strings.Contains(body, "発送のお知らせ（運送会社と送り状番号）") {
		t.Error("the shipment mail is offered for a method without an address")
	}
}

// TestShopCartReview_TextsBeforeChoosing は、受け取り方や都道府県を選ぶ前の文と、住所の要らない受け取り方の見出しを確かめます（CR-14 の2）。
func TestShopCartReview_TextsBeforeChoosing(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	mustContain(t, b.get("/cart").Body.String(), totalRow("送料", "受け取り方を選ぶと計算します"), totalRow("合計", "—"),
		"受け取り方を選ぶと上の表に出ます。", "受け取り方を選ぶと、ここに出ます。")
	mustContain(t, b.get("/cart?method=1").Body.String(), totalRow("送料", "お届け先の都道府県を選ぶと計算します"))
	mustContain(t, b.get("/cart?method=4").Body.String(), "<h3>お受け渡しの時期</h3>")
}

// TestShopCartReview_MailSenderIsRequired は、メールを送る設定で送り元が空なら起動しないことを確かめます（CR-14 の3）。
func TestShopCartReview_MailSenderIsRequired(t *testing.T) {
	for _, name := range []string{"SHOP_MAIL_FROM", "SHOP_SELLER_NAME"} {
		for _, scope := range []map[string]string{{"SHOP_ACCEPTANCE_MAIL": "all"}, {"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"}} {
			env := map[string]string{name: ""}
			for k, v := range scope {
				env[k] = v
			}
			if _, err, _ := startShop(t, shopStart{env: env}); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%v: err = %v, want a config error naming %s", env, err, name)
			}
		}
	}
	if _, err, _ := startShop(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "off", "SHOP_MAIL_FROM": "", "SHOP_SELLER_NAME": ""}}); err != nil {
		t.Errorf("no mail: %v", err)
	}
}

// TestShopCartReview_UnknownSessionReopensCart は、Cookie はあるがセッションが無い POST /cart を、カートを開き直させる移動にすることを確かめます（CR-14 の5）。
func TestShopCartReview_UnknownSessionReopensCart(t *testing.T) {
	e := newShopCatalog(t, true)
	b := e.browser()
	b.cookie = &http.Cookie{Name: "session", Value: strings.Repeat("ab", 16)}
	w := b.send(http.MethodPost, "/cart", url.Values{"csrf_token": {"x"}}, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/cart" {
		t.Errorf("code = %d location = %q, want 303 to /cart", w.Code, w.Header().Get("Location"))
	}
	if n := e.allLines(); n != 0 {
		t.Errorf("lines = %d", n)
	}
}

// TestShopCartReview_ConcurrentAddsKeepLimit は、同じブラウザから同時に入れても、上限を超えないことを確かめます（CR-14 の6）。
// 不変条件: SHOP-INV-6
func TestShopCartReview_ConcurrentAddsKeepLimit(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	cookie := b.cookie
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := &shopBrowser{e: e, cookie: cookie}
			c.add(it.A, "1")
		}()
	}
	wg.Wait()
	if got := b.lines()[it.A]; got != 3 {
		t.Errorf("line = %d, want 3 (the limit)", got)
	}
}
