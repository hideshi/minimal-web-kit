package test

// カートの送料・合計・ご注文の条件・同意の欄の試験（TASK-7）。
// 見本の送料の設定は test-cases.md の F-1、期待値は F-2。

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// f1Items は、F-1 の項目の識別子です。
type f1Items struct{ A, B, C, D string }

// seedF1 は、F-1 の受け取り方・送料区分・地域・送料の表と、項目 A〜D（公開、価格あり）を作ります。
func (e *shopCatalog) seedF1() f1Items {
	e.t.Helper()
	for _, q := range []string{
		`INSERT INTO shop_classes (id, name, per_box) VALUES (2, '長尺', 3)`,
		`INSERT INTO shop_methods (id, name, description, needs_address, counting, free_from_yen, flat_yen, sort) VALUES
			(1, '宅配便', '', 1, 'per_class', 30000, NULL, 1),
			(2, '宅配便（まとめ）', '', 1, 'max_class', NULL, NULL, 2),
			(3, '宅配便（1つずつ）', '', 1, 'per_item', NULL, NULL, 3),
			(4, '手渡し', 'ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。', 0, NULL, 30000, 500, 4),
			(5, '宅配便（近場）', '', 1, 'max_class', NULL, NULL, 5)`,
		`INSERT INTO shop_zones (id, name, sort) VALUES (1, '関東', 1), (2, '九州', 2), (3, '沖縄', 3)`,
		`INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (13, 1), (14, 1), (40, 2), (47, 3)`,
		`INSERT INTO shop_rates (method_id, zone_id, class_id, yen) SELECT m.id, r.z, r.c, r.y FROM shop_methods m,
			(SELECT 1 AS z, 1 AS c, 800 AS y UNION ALL SELECT 2, 1, 1000 UNION ALL SELECT 3, 1, 1500 UNION ALL SELECT 1, 2, 2400 UNION ALL SELECT 2, 2, 3200) r
			WHERE m.id IN (1, 2, 3)`,
		`INSERT INTO shop_rates (method_id, zone_id, class_id, yen) VALUES (5, 1, 1, 0), (5, 2, 1, 1000), (5, 1, 2, 2400), (5, 2, 2, 3200), (5, 3, 2, 2000)`,
	} {
		if _, err := e.run.db.Exec(q); err != nil {
			e.t.Fatalf("seed F-1: %v", err)
		}
	}
	return f1Items{
		A: e.item("試験の手袋", url.Values{"price": {"3000"}}, true),
		B: e.item("試験の棒", url.Values{"price": {"9000"}, "class_id": {"2"}}, true),
		C: e.item("試験の短い棒", url.Values{"price": {"1000"}, "class_id": {"2"}}, true),
		D: e.item("試験のテープ", url.Values{"price": {"2999"}}, true),
	}
}

// calc は、カートの画面のフォームを送り（「数量と送料を計算し直す」）、移った先のカートの画面を返します。
func (b *shopBrowser) calc(values url.Values) string {
	b.e.t.Helper()
	w := b.update(values)
	if w.Code != http.StatusSeeOther {
		b.e.t.Fatalf("calc: %d %s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "#cart-total") {
		b.e.t.Errorf("calc moves to %q, want the total", loc)
	}
	r := b.get(strings.SplitN(loc, "#", 2)[0])
	if r.Code != http.StatusOK {
		b.e.t.Fatalf("cart after calc: %d", r.Code)
	}
	return r.Body.String()
}

// totalRow は、合計の表の1行です。
func totalRow(label, value string) string {
	return `<th scope="row">` + label + `</th><td>` + value + `</td>`
}

func choose(method, pref string, more url.Values) url.Values {
	v := url.Values{"method": {method}}
	if pref != "" {
		v.Set("pref", pref)
	}
	for k, vs := range more {
		v[k] = vs
	}
	return v
}

// TestShopCartTotal_ChangeAndRecalculate は、数量を変え0で外すと、合った小計・商品の合計・送料・合計が出ることを確かめます（TC-16）。
// 不変条件: SHOP-INV-52
func TestShopCartTotal_ChangeAndRecalculate(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	b.add(it.B, "2")
	body := b.calc(choose("1", "13", url.Values{"qty-" + it.A: {"3"}, "price-" + it.A: {"3000"}, "qty-" + it.B: {"0"}, "price-" + it.B: {"9000"}}))
	mustContain(t, body, totalRow("商品の合計", "¥9,000"), totalRow("送料", "¥800（東京都）"), totalRow("合計", "¥9,800"), "合計 ¥9,800（税込）・3点", "送料: ¥800")
	if strings.Contains(body, "試験の棒") {
		t.Error("the removed line is still shown")
	}
}

// TestShopCartTotal_WorksWithoutScript は、スクリプトを動かさないフォームの送信（action と送信のボタン）だけで送料と合計が出て、
// 応答のスクリプトは承認した htmx だけで、インラインのスクリプトが無いことを確かめます（TC-31。htmx は TASK-22 で足した）。
// 不変条件: SHOP-INV-51
func TestShopCartTotal_WorksWithoutScript(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	w := b.update(choose("1", "13", nil))
	r := b.get(strings.SplitN(w.Header().Get("Location"), "#", 2)[0])
	body := r.Body.String()
	mustContain(t, body, totalRow("送料", "¥800（東京都）"), totalRow("合計", "¥3,800"), `method="post" action="/cart"`, ">数量と送料を計算し直す</button>")
	if n := strings.Count(body, "<script"); n != 1 || !strings.Contains(body, `js/htmx.min.js`) {
		t.Errorf("the cart page has %d scripts, want only htmx", n)
	}
	if csp := r.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") || strings.Contains(csp, "unsafe") {
		t.Errorf("CSP = %q, want script-src 'self' only", csp)
	}
}

// TestShopCartTotal_NoAddressMethodUsesFlatFee は、住所の要らない受け取り方で、都道府県を使わずに定額を送料にすることを確かめます（TC-33）。
// 不変条件: SHOP-INV-16
func TestShopCartTotal_NoAddressMethodUsesFlatFee(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.calc(choose("4", "", nil))
	mustContain(t, body, totalRow("送料", "¥500"), totalRow("合計", "¥3,500"), "ご注文の後、メールで日時と場所をご相談します。")
}

// TestShopCartTotal_NoAddressMethodIgnoresPrefecture は、住所の要らない受け取り方に都道府県を添えても送料が変わらないことを確かめます（TC-34 のカートの部分）。
// 不変条件: SHOP-INV-16
func TestShopCartTotal_NoAddressMethodIgnoresPrefecture(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.B, "1")
	body := b.calc(choose("4", "47", nil))
	mustContain(t, body, totalRow("送料", "¥500"), totalRow("合計", "¥9,500"))
	if strings.Contains(body, "お送りできません") || strings.Contains(body, "（沖縄県）") {
		t.Error("the prefecture was used for a method without an address")
	}
}

// TestShopCartTotal_NotShippableIsShown は、送れない組み合わせで届けられない商品を示し、無料のラインで0円にしないことを確かめます（TC-43 のカートの部分）。
// 不変条件: SHOP-INV-11、SHOP-INV-14、SHOP-INV-15
func TestShopCartTotal_NotShippableIsShown(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.B, "3")
	b.add(it.A, "1")
	body := b.calc(choose("1", "47", nil))
	mustContain(t, body, "この受け取り方では沖縄県へお送りできません。", totalRow("送料", "お送りできません"), "送料: お送りできません（下の表）")
	if strings.Contains(body, "（送料無料）") || strings.Contains(body, "で送料無料になります") || strings.Contains(body, "送料無料の対象") || strings.Contains(body, totalRow("送料", "¥0")) {
		t.Error("an unshippable cart is shown as free")
	}
	if n := strings.Count(body, "この受け取り方では沖縄県へお送りできません。"); n != 1 {
		t.Errorf("the note is on %d lines, want 1 (only the long item)", n)
	}
}

// TestShopCartTotal_RateChangeIsUsed は、運営者が送料の表の額を変えると、カートの送料に効くことを確かめます（TC-46 のカートの部分）。
// 不変条件: SHOP-INV-19
func TestShopCartTotal_RateChangeIsUsed(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	mustContain(t, b.calc(choose("1", "13", nil)), totalRow("送料", "¥800（東京都）"))
	rates := url.Values{"rate-1-1": {"900"}, "rate-2-1": {"1000"}, "rate-3-1": {"1500"}, "rate-1-2": {"2400"}, "rate-2-2": {"3200"}}
	if w := e.post("/admin/shop/rates/1", rates); w.Code != http.StatusSeeOther {
		t.Fatalf("save rates: %d %s", w.Code, w.Body.String())
	}
	mustContain(t, b.calc(choose("1", "13", nil)), totalRow("送料", "¥900（東京都）"))
}

// TestShopCartTotal_DeletedClassFallsBackToDefault は、区分を消すと、その区分の項目が既定の区分で計算されることを確かめます（TC-53）。
// 不変条件: SHOP-INV-17
func TestShopCartTotal_DeletedClassFallsBackToDefault(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	if w := e.post("/admin/shop/classes/2/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("delete class: %d %s", w.Code, w.Body.String())
	}
	b := e.browser()
	b.add(it.B, "1")
	mustContain(t, b.calc(choose("1", "13", nil)), totalRow("送料", "¥800（東京都）"))
}

// TestShopCartTotal_ItemClassIsUsed は、項目の区分を選んで保存すると、カートの送料に効くことを確かめます（TC-55 のカートの部分）。
// 不変条件: SHOP-INV-17
func TestShopCartTotal_ItemClassIsUsed(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	if w := e.post("/admin/catalog/"+it.A, url.Values{"title": {"試験の手袋"}, "body": {"本文"}, "price": {"3000"}, "class_id": {"2"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("save item: %d %s", w.Code, w.Body.String())
	}
	b := e.browser()
	b.add(it.A, "1")
	mustContain(t, b.calc(choose("1", "13", nil)), totalRow("送料", "¥2,400（東京都）"))
}

// TestShopCartTotal_OrderTermsBeforeCheckout は、ご注文の条件の事項が「決済へ進む」より前に出ることを確かめます（TC-68）。
// 不変条件: SHOP-INV-23
func TestShopCartTotal_OrderTermsBeforeCheckout(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.calc(choose("1", "13", nil))
	button := strings.Index(body, "決済へ進む</button>")
	if button < 0 {
		t.Fatal("no checkout button")
	}
	last := strings.Index(body, "ご注文の条件")
	if last < 0 {
		t.Fatal("no order terms")
	}
	for _, want := range []string{"商品・数量・価格", "送料", "お支払い", "カード。決済の画面でお支払いいただいた時", "発送の時期", "返品・キャンセル", `href="/legal"`} {
		i := strings.Index(body[last:], want)
		if i < 0 || last+i > button {
			t.Errorf("%q is not in the order terms before the checkout button", want)
			continue
		}
	}
	if strings.Contains(body, "申込みの期間") {
		t.Error("an application period line is shown")
	}
}

// TestShopCartTotal_StockLeadTimeIsShown は、在庫品の発送の目安の設定が、カートの行と注文の条件と在庫品の詳細に出ることを確かめます（TC-70）。
// 不変条件: SHOP-INV-54
func TestShopCartTotal_StockLeadTimeIsShown(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_STOCK_LEAD_TIME": "ご入金から3日以内に発送"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.calc(choose("1", "13", nil))
	mustContain(t, body, "在庫品: ご入金から3日以内に発送")
	mustContain(t, e.get("/catalog/"+it.A, false).Body.String(), "ご入金から3日以内に発送")
}

// TestShopCartTotal_MixedCartShipsTogether は、受注生産と在庫品を一緒に買うと、まとめて1回でいちばん遅い目安に合わせることを示すことを確かめます（TC-71）。
// 不変条件: SHOP-INV-65
func TestShopCartTotal_MixedCartShipsTogether(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	mto := func(id, title, lead string) {
		if w := e.post("/admin/catalog/"+id, url.Values{"title": {title}, "body": {"本文"}, "price": {"1000"}, "class_id": {"2"}, "made_to_order": {"1"}, "lead_time": {lead}}); w.Code != http.StatusSeeOther {
			t.Fatalf("save: %d %s", w.Code, w.Body.String())
		}
	}
	mto(it.B, "試験の棒", "入金から3週間以内に発送")
	mto(it.C, "試験の短い棒", "入金から2か月以内に発送")
	b := e.browser()
	b.add(it.B, "1")
	b.add(it.C, "1")
	b.add(it.A, "1")
	body := b.calc(choose("1", "13", nil))
	mustContain(t, body, "在庫品（受注生産の商品とまとめて発送）", "受注生産: 入金から3週間以内に発送", "受注生産: 入金から2か月以内に発送",
		"上の「カートの中身」の商品ごとの目安のとおり。ご注文の商品は、まとめて1回で発送します（受注生産の商品を含むときは、いちばん遅い目安に合わせます）。")
}

// TestShopCartTotal_ConsentByScope は、送る範囲ごとに、どのカートに同意の欄が出て要るかを確かめます（TC-75）。
// 不変条件: SHOP-INV-37、SHOP-INV-38、SHOP-INV-43
func TestShopCartTotal_ConsentByScope(t *testing.T) {
	const required = "上のお知らせを電子メールで受け取ることに同意します（必須）"
	for _, c := range []struct {
		scope              string
		withMTO, stockOnly bool // 出るか
	}{
		{"all", true, true},
		{"made_to_order", true, false},
		{"none", false, false},
	} {
		t.Run(c.scope, func(t *testing.T) {
			e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": c.scope, "SHOP_SHIPMENT_MAIL": "off"}})
			it := e.seedF1()
			if w := e.post("/admin/catalog/"+it.B, url.Values{"title": {"試験の棒"}, "body": {"本文"}, "price": {"9000"}, "class_id": {"2"}, "made_to_order": {"1"}, "lead_time": {"入金から3週間以内に発送"}}); w.Code != http.StatusSeeOther {
				t.Fatalf("save: %d", w.Code)
			}
			for _, cart := range []struct {
				name  string
				item  string
				shown bool
			}{{"受注生産あり", it.B, c.withMTO}, {"在庫品だけ", it.A, c.stockOnly}} {
				b := e.browser()
				b.add(cart.item, "1")
				body := b.calc(choose("1", "13", nil))
				has := strings.Contains(body, `name="consent"`)
				if has != cart.shown {
					t.Errorf("%s: consent shown = %v, want %v", cart.name, has, cart.shown)
				}
				if has {
					mustContain(t, body, required, "ご注文受付のお知らせ（承諾等の通知）を、電子メールでお送りします。", "送り元: shop@example.test（見本の工房）", "形式: テキストのメール")
					if !strings.Contains(body, `name="consent" value="1" required`) {
						t.Errorf("%s: the consent is not required", cart.name)
					}
				}
			}
		})
	}
}

// TestShopCartTotal_ConsentForShipmentOnly は、承諾等の通知を送らず出荷の知らせだけ送るとき、同意の欄は住所の要る受け取り方を選んだときだけ任意で出ることを確かめます（TC-75 の出荷の知らせの部分）。
// 不変条件: SHOP-INV-43
func TestShopCartTotal_ConsentForShipmentOnly(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.calc(choose("1", "13", nil))
	mustContain(t, body, "発送のお知らせ（運送会社と送り状番号）を、電子メールでお送りします。同意しなくても、ご注文いただけます。",
		"上のお知らせを電子メールで受け取ることに同意します（任意）")
	if strings.Contains(body, `name="consent" value="1" required`) {
		t.Error("the consent for the shipment mail alone is required")
	}
	if body := b.calc(choose("4", "", nil)); strings.Contains(body, `name="consent"`) {
		t.Error("the consent is shown for a method without an address")
	}
}

// TestShopCartTotal_SingleMethodIsChosen は、受け取り方が1つだけなら初めから選んで送料を出すことを確かめます（テストケース表にまだ無い。SCR-3）。
func TestShopCartTotal_SingleMethodIsChosen(t *testing.T) {
	e := newShopCatalog(t, true)
	if _, err := e.run.db.Exec(`INSERT INTO shop_methods (id, name, description, needs_address, flat_yen, sort) VALUES (1, '手渡し', 'ご相談します。', 0, 500, 1)`); err != nil {
		t.Fatal(err)
	}
	item := e.item("試験の手袋", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(item, "1")
	body := b.get("/cart").Body.String()
	mustContain(t, body, `name="method" value="1" checked`, totalRow("送料", "¥500"), totalRow("合計", "¥3,500"))
}

// TestShopCartTotal_ConsentIsKeptAcrossRecalculation は、ボタンで計算し直しても選んだ受け取り方・都道府県が残り、同意の印は外れることを確かめます（TC-225）。
func TestShopCartTotal_ConsentIsKeptAcrossRecalculation(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	body := b.calc(choose("1", "13", url.Values{"consent": {"1"}}))
	mustContain(t, body, `name="method" value="1" checked`, `<option value="13" selected>`)
	// 同意の印は URL で運ばないので、ボタンで計算し直すと外れる（Q-45 の案A。CR-1）
	if strings.Contains(body, `name="consent" value="1" checked`) {
		t.Error("the consent is kept through the URL")
	}
}

// TestShopCartTotal_FreeShippingHint は、無料のラインに届かないときの残りの額と、届いたときの文を確かめます（テストケース表にまだ無い。SCR-3 の合計）。
// 不変条件: SHOP-INV-15
func TestShopCartTotal_FreeShippingHint(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.B, "3") // 27,000
	mustContain(t, b.calc(choose("1", "13", nil)), "あと ¥3,000 で送料無料になります（宅配便）。")
	b.add(it.A, "1") // 30,000
	body := b.calc(choose("1", "13", nil))
	mustContain(t, body, "送料無料の対象です。", totalRow("送料", "¥0（送料無料）"))
}

// TestShopCartTotal_ResponseAllowsCheckoutFormAction は、カートの画面の応答だけ CSP の form-action に Stripe の決済のホストを足すことを確かめます（TC-91 の TASK-7 の部分、TC-190）。
func TestShopCartTotal_ResponseAllowsCheckoutFormAction(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	cart := b.get("/cart")
	if csp := cart.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' https://checkout.stripe.com;") {
		t.Errorf("cart CSP = %q", csp)
	}
	if cc := cart.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "no-store") {
		t.Errorf("cart Cache-Control = %q", cc)
	}
	for _, path := range []string{"/catalog", "/catalog/" + it.A} {
		if csp := b.get(path).Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
			t.Errorf("%s CSP = %q, want the default form-action", path, csp)
		}
	}
	// 同じ物販の機能が返す、カートの画面でない応答（上限を超えて入れようとした時の画面）も既定のまま
	over := b.add(it.A, "3") // カートに1つあり、上限は3
	if !strings.Contains(over.Body.String(), "3つまで") {
		t.Fatalf("not the limit page: %d", over.Code)
	}
	if csp := over.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
		t.Errorf("cart add CSP = %q, want the default form-action", csp)
	}
	if csp := e.get("/admin/shop/methods", true).Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
		t.Errorf("admin CSP = %q", csp)
	}
}

// TestShopCartTotal_StartNeedsSettings は、在庫品の発送の目安が空か空白だけ、表記のページのパスが不備、送る範囲の値が不備なら起動しないことを確かめます
// （TC-174。表記のページと送る範囲はテストケース表にまだ無い）。
// 不変条件: SHOP-INV-54
func TestShopCartTotal_StartNeedsSettings(t *testing.T) {
	for _, c := range []struct{ name, value string }{
		{"SHOP_STOCK_LEAD_TIME", ""}, {"SHOP_STOCK_LEAD_TIME", "　 "}, {"SHOP_STOCK_LEAD_TIME", strings.Repeat("あ", 201)}, {"SHOP_STOCK_LEAD_TIME", "3日以内\nに発送"},
		{"SHOP_LEGAL_PAGE_PATH", ""}, {"SHOP_LEGAL_PAGE_PATH", "legal"}, {"SHOP_LEGAL_PAGE_PATH", "//evil.example/legal"}, {"SHOP_LEGAL_PAGE_PATH", "https://evil.example/legal"},
		{"SHOP_ACCEPTANCE_MAIL", "sometimes"}, {"SHOP_SHIPMENT_MAIL", "yes"},
		{"SHOP_STRIPE_CHECKOUT_HOSTS", "checkout.stripe.com/x"},
	} {
		t.Run(c.name+"="+c.value, func(t *testing.T) {
			_, err, _ := startShop(t, shopStart{env: map[string]string{c.name: c.value}})
			if err == nil || !strings.Contains(err.Error(), c.name) {
				t.Errorf("err = %v, want a config error naming %s", err, c.name)
			}
		})
	}
}
