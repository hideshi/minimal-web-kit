package test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// 使い勝手とアクセシビリティの点検（docs/plans/shop/ux-review.md・a11y-check.md）で直した所の試験（TASK-19。Q-86）。

var autofocused = regexp.MustCompile(`<[^>]* id="([^"]+)"[^>]* autofocus[^>]*>`)

// TestShopCart_RemoveButton は、カートの商品ごとに「カートから外す」のボタンがあり、押した商品だけを外し、選んだ受け取り方と都道府県を保つことを確かめます（UX-1）。
// ボタンは数量のフォームの外のフォームに属する。中に置くと、欄で Enter を押したときの既定の送信が「外す」になる。
func TestShopCart_RemoveButton(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "2")
	b.add(e.it.B, "1")
	body, _ := b.ready("1", "13")
	form := regexp.MustCompile(`(?s)<form id="cart-remove" method="post" action="/cart">\s*<input type="hidden" name="csrf_token" value="([^"]+)">\s*</form>`).FindStringSubmatch(body)
	if form == nil {
		t.Fatal("no form to remove an item")
	}
	button := func(item, name string) string {
		return `<button type="submit" form="cart-remove" name="qty-` + item + `" value="0" class="btn btn-secondary">カートから外す<span class="visually-hidden">（` + name + `）</span></button>`
	}
	mustContain(t, body, button(e.it.A, e.title(e.it.A)), button(e.it.B, e.title(e.it.B)),
		`<input type="hidden" form="cart-remove" name="method" value="1">`, `<input type="hidden" form="cart-remove" name="pref" value="13">`)
	first := regexp.MustCompile(`(?s)<form id="cart-form".*?</form>`).FindString(body)
	for _, tag := range regexp.MustCompile(`<button[^>]*>`).FindAllString(first, -1) {
		if !strings.Contains(tag, `form="cart-remove"`) {
			// 数量のフォームの最初のボタン（Enter の既定）は、計算し直すボタン
			if strings.Contains(tag, `formaction`) {
				t.Errorf("the default button is %s", tag)
			}
			break
		}
	}
	w := b.send(http.MethodPost, "/cart", url.Values{"csrf_token": {form[1]}, "qty-" + e.it.A: {"0"}, "method": {"1"}, "pref": {"13"}}, nil)
	if to := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.Contains(to, "method=1") || !strings.Contains(to, "pref=13") || !strings.HasSuffix(to, "#cart-lines") {
		t.Errorf("remove = %d %q", w.Code, to)
	}
	mustContain(t, b.get("/cart").Body.String(), `<h2 id="cart-lines" tabindex="-1">カートの中身（価格は税込）</h2>`)
	// 外したことは、移った先の見出しのすぐ下で伝える（Q-89。UX-13）
	removed := `<p class="alert alert-info" role="status">商品をカートから外しました。</p>`
	at := w.Header().Get("Location")
	page := b.get(strings.Split(at, "#")[0]).Body.String()
	if !regexp.MustCompile(`<h2 id="cart-lines"[^>]*>[^<]*</h2>\s*<div id="cart-removed">` + removed + `</div>`).MatchString(page) {
		t.Error("the page does not say, under the heading, that the item was removed")
	}
	if n := strings.Count(page, `role="status">商品を`); n != 1 || strings.Contains(page, "カートを更新しました。") {
		t.Errorf("the notice is shown %d times, or the old one is there", n)
	}
	mustContain(t, page, "住所の要る受け取り方（宅配便など）のときだけ使います。そのときのご住所は、決済の画面で入力します。")
	// 欄を変えたときの差し替えで、前の知らせを消す
	mustContain(t, b.hxUpdate(url.Values{"qty-" + e.it.B: {"1"}}).Body.String(), `<div id="cart-removed" hx-swap-oob="true"></div>`)
	// 「計算し直す」で0にしたときは、前と同じく合計へ
	b.add(e.it.A, "1")
	if to := b.update(url.Values{"qty-" + e.it.A: {"0"}, "qty-" + e.it.B: {"1"}}).Header().Get("Location"); !strings.HasSuffix(to, "#cart-total") {
		t.Errorf("recalculate goes to %q", to)
	}
	if lines := b.lines(); len(lines) != 1 || lines[e.it.B] != 1 {
		t.Errorf("cart = %v, want only the other item", lines)
	}
}

func (e *checkoutShop) sql(q string) {
	e.t.Helper()
	if _, err := e.run.db.Exec(q); err != nil {
		e.t.Fatal(err)
	}
}

func (e *checkoutShop) title(item string) string {
	e.t.Helper()
	var title string
	if err := e.run.db.QueryRow(`SELECT title FROM catalog_items WHERE id = ?`, item).Scan(&title); err != nil {
		e.t.Fatal(err)
	}
	return title
}

// TestShopCheckout_FocusesTheFirstWrongField は、「決済へ進む」で断られたとき、最初の誤りの欄へフォーカスを移すことを確かめます（A-1）。
// 額や条件が変わって計算し直したときは移さない。一番上の知らせを先に読んでもらうため。
func TestShopCheckout_FocusesTheFirstWrongField(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
	b := e.browser()
	b.add(e.it.A, "1")
	for _, c := range []struct {
		name, method, pref string
		change             func(url.Values)
		want               string
	}{
		{"受け取り方も同意も無い", "", "", nil, "cart-method"},
		{"都道府県も同意も無い", "1", "", nil, "cart-pref"},
		{"同意だけ無い", "1", "13", nil, "cart-consent"},
		{"合計が変わった", "1", "13", func(v url.Values) { v.Set("shown_total", "1") }, ""},
	} {
		page, form := b.ready(c.method, c.pref)
		if autofocused.MatchString(page) {
			t.Errorf("%s: the cart itself moves the focus", c.name)
		}
		form.Del("consent")
		if c.change != nil {
			c.change(form)
		}
		w := b.checkout(form)
		got := ""
		if all := autofocused.FindAllStringSubmatch(w.Body.String(), -1); len(all) == 1 {
			got = all[0][1]
		} else if len(all) > 1 {
			t.Errorf("%s: %d fields take the focus", c.name, len(all))
		}
		if got != c.want {
			t.Errorf("%s: focus = %q, want %q", c.name, got, c.want)
		}
	}
	// 見せた後に商品が買えなくなった。合計も変わるので、移さない
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	e.sql(`UPDATE catalog_items SET status = 'draft' WHERE id = ` + e.it.A)
	if m := autofocused.FindStringSubmatch(b.checkout(form).Body.String()); m != nil {
		t.Errorf("the item is gone and the amount changed, but the focus moved to %q", m[1])
	}
	// 買えないと見せた後で進もうとした。その商品の数量の欄へ移す
	b.add(e.it.B, "1")
	_, form = b.ready("1", "13")
	form.Set("consent", "1")
	if all := autofocused.FindAllStringSubmatch(b.checkout(form).Body.String(), -1); len(all) != 1 || all[0][1] != "qty-"+e.it.A {
		t.Errorf("an item cannot be bought: focus = %v, want its quantity", all)
	}
}

// TestShopThanks_ShowsWhatWasBought は、支払い済みの完了の案内に、買った商品と数量と合計が出て、確認中とキャンセルでは出ないことを確かめます（UX-2・UX-3）。
func TestShopThanks_ShowsWhatWasBought(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "2")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	mustNotContain(t, b.thanks("cs_test_1"), "ご注文の内容")
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	var total, shipping int
	if err := e.run.db.QueryRow(`SELECT total_yen, shipping_yen FROM shop_orders WHERE stripe_session_id = 'cs_test_1'`).Scan(&total, &shipping); err != nil {
		t.Fatal(err)
	}
	mustContain(t, b.thanks("cs_test_1"), "<h2>ご注文の内容</h2>", "<li>"+e.title(e.it.A)+" × 2</li>",
		"合計: "+comma(total)+"（税込。送料 "+comma(shipping)+" を含みます）", "準備ができしだい発送します。", "<p>受け取り方: 宅配便（東京都）</p>")
	e.sql(`UPDATE shop_orders SET status = 'shipped'`)
	mustContain(t, b.thanks("cs_test_1"), "<p>受け取り方: 宅配便（東京都）</p>")
	e.sql(`UPDATE shop_orders SET status = 'cancelled'`)
	mustNotContain(t, b.thanks("cs_test_1"), "ご注文の内容")
}

// TestShopCart_RemoveTheLastItem は、最後の1つを外したとき、空のカートの一番上で伝えることを確かめます（Q-89。UX-13）。
func TestShopCart_RemoveTheLastItem(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	at := b.update(url.Values{"qty-" + e.it.A: {"0"}}).Header().Get("Location")
	page := b.get(strings.Split(at, "#")[0]).Body.String()
	mustContain(t, page, "カートに商品はありません。", `<p class="alert alert-info" role="status">商品をカートから外しました。</p>`)
	mustNotContain(t, page, "カートを更新しました。", `id="cart-removed"`)
}

// TestShopOrderEdit_HandoverSendsNoMail は、手渡しの注文の編集だけに、受け渡し済みにしてもメールを送らないことを書くことを確かめます（Q-89。UX-16）。
func TestShopOrderEdit_HandoverSendsNoMail(t *testing.T) {
	const note = "<p>受け渡し済みにしても、お客さまにメールは送りません。</p>"
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_SHIPMENT_MAIL": "on"}})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-HANDOVER"})
	mustNotContain(t, e.page(admin, editPath(id)), note)
	e.sql(`UPDATE shop_orders SET needs_address = 0, pref_code = NULL`)
	mustContain(t, e.page(admin, editPath(id)), note)
	for _, status := range []string{"handed_over", "cancelled"} {
		e.sql(`UPDATE shop_orders SET status = '` + status + `'`)
		mustNotContain(t, e.page(admin, editPath(id)), note)
	}
}

// TestShopThanks_FreeShipping は、送料が0円の注文では「送料 ¥0」と書かず、送料無料と書くことを確かめます（Q-88）。
func TestShopThanks_FreeShipping(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	e.sql(`UPDATE shop_methods SET flat_yen = 0 WHERE id = 4`)
	b.add(e.it.A, "2")
	_, form := b.ready("4", "")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	body := b.thanks("cs_test_1")
	mustContain(t, body, "合計: ¥6,000（税込・送料無料）")
	mustContain(t, body, "<p>受け取り方: 手渡し</p>")
	mustNotContain(t, body, "送料 ¥0")
}

func comma(yen int) string {
	s := strconv.Itoa(yen)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return "¥" + s
}

// TestShopOrder_AddressComesFirst は、注文の詳細で、お届け先が「状態」のすぐ後にあることを確かめます（UX-4）。
func TestShopOrder_AddressComesFirst(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ADDRESS"})
	body := e.page(admin, orderDetailPath(id))
	var heads []string
	for _, m := range regexp.MustCompile(`<h2>([^<]*)</h2>`).FindAllStringSubmatch(body, -1) {
		heads = append(heads, m[1])
	}
	if got := strings.Join(heads, "・"); got != "状態・お届け先・発送・メール・明細" {
		t.Errorf("sections = %s", got)
	}
	mustContain(t, e.page(admin, editPath(id)), "ハイフンは、あってもなくてもかまいません。")
	mustContain(t, e.page(admin, ordersPath), `<span class="nowrap">支払い済み<`)
}

// TestShopWords_AreTheOnesPeopleKnow は、物販の画面とメールの文に、点検で伝わらなかった語が無いことを確かめます（UX-5）。設定の誤りの文（運営者がログで見る）も含みます。
func TestShopWords_AreTheOnesPeopleKnow(t *testing.T) {
	unknown := regexp.MustCompile(`承諾等の通知|出荷|注文の時の写し|ご入金を確かめ`)
	views, _ := filepath.Glob("../features/shop/views/*.html")
	comment := regexp.MustCompile(`(?s)\{\{/\*.*?\*/\}\}`)
	for _, name := range views {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if m := unknown.FindString(comment.ReplaceAllString(string(text), "")); m != "" {
			t.Errorf("%s has %q", name, m)
		}
	}
	files, _ := filepath.Glob("../features/shop/*.go")
	if len(views) == 0 || len(files) == 0 {
		t.Fatal("nothing to check")
	}
	set := token.NewFileSet()
	for _, name := range files {
		file, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && !strings.HasSuffix(name, "_test.go") {
				if m := unknown.FindString(lit.Value); m != "" {
					t.Errorf("%s has %q", set.Position(lit.Pos()), m)
				}
			}
			return true
		})
	}
}

// TestShopUX_ItemFormFocusesTheFirstError は、商品の編集で誤りがあると、画面で最初の誤りの欄1つへだけ移り、
// 誤りの無い画面ではどこへも移らないことを確かめます（UX-26。Q-110。TC-348）。
func TestShopUX_ItemFormFocusesTheFirstError(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"9"}}, true)
	path := "/admin/catalog/" + id
	if page := e.get(path, true).Body.String(); autofocused.MatchString(page) {
		t.Error("the form without an error moves the focus")
	}
	for _, c := range []struct{ name, value, want string }{
		{"title", "", "item-title"}, {"publish_at", "あした", "item-publish-at"}, {"category", "999", "item-category"},
		{"new_tags", strings.Repeat("長", 51), "item-new-tags"}, {"price", "abc", "item-price"}, {"on_hand", "abc", "item-on-hand"}, {"max_quantity", "99", "item-max-quantity"},
	} {
		form := e.editForm(id)
		form.Set(c.name, c.value)
		w := e.post(path, form)
		if all := autofocused.FindAllStringSubmatch(w.Body.String(), -1); w.Code != http.StatusBadRequest || len(all) != 1 || all[0][1] != c.want {
			t.Errorf("%s: %d, focus = %v, want %s", c.name, w.Code, all, c.want)
		}
	}
}

// TestShopUX_OrderListKeepsThePrefecture は、注文の一覧で、都道府県の名前の途中で折り返さないことを確かめます（UX-25。Q-110。TC-349）。
func TestShopUX_OrderListKeepsThePrefecture(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	e.seedOrder(orderSeed{number: "T-PREF"})
	e.seedOrder(orderSeed{number: "T-HAND", method: "手渡し"})
	mustContain(t, e.page(admin, ordersPath), `>宅配便<span class="nowrap">（東京都）</span></td>`, `>手渡し</td>`)
}

// TestShopUX_LeadTimeHint は、発送までの目安の欄の説明に、在庫がある間のご注文には出ないと書くことを確かめます（UX-23。Q-110。TC-350）。
func TestShopUX_LeadTimeHint(t *testing.T) {
	e := newShopCatalog(t, true)
	mustContain(t, e.get("/admin/catalog/new", true).Body.String(),
		"受注生産の商品と、在庫がなくなっても注文を受ける商品では必須です。在庫がなくなっても注文を受ける商品では、在庫がある間のご注文には出ません。期間か期限で書きます。例: 入金から3週間以内に発送")
}

// TestShopUX_HandoverHasNoShippingText は、住所の要らない受け取り方では、発送までの目安のある商品とほかの商品を一緒に買っても、
// 完了の案内に発送の文を出さないことを確かめます（UX-24。Q-110。TC-352）。
func TestShopUX_HandoverHasNoShippingText(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "none"}})
	if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET made_to_order = 1, lead_time = '入金から3週間以内に発送' WHERE item_id = ?`, e.it.A); err != nil {
		t.Fatal(err)
	}
	b := e.browser()
	b.add(e.it.A, "1")
	b.add(e.it.B, "1")
	_, form := b.ready("4", "")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	body := b.thanks("cs_test_1")
	mustContain(t, body, thanksPaidHead, "受け取り方: 手渡し")
	mustNotContain(t, body, thanksTogether, thanksShip, "発送までの目安")
}
