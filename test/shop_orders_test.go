package test

// 注文の一覧（SCR-7）と詳細（SCR-8）の試験（TASK-11）。
// 届け先の値はどれも作り物。偽の Stripe の応答は shop_checkout_test.go の fakeStripe が作る。

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	ordersPath            = "/admin/shop/orders"
	recipientUnreadable   = "お届け先を Stripe から読めませんでした。時間をおいて、この画面を開き直してください。"
	reviewZonesUnreadable = "お届け先の都道府県を読めないため、地域を比べられません。"
	reviewMayChange       = "送料が変わることがあります。"
)

// orderSeed は、DB に直接作る注文です。空の欄は、支払い済み・宅配便・東京都・手袋1つの注文の値で埋めます。
type orderSeed struct {
	number  string
	status  string
	review  bool
	method  string // 空なら宅配便。手渡しなら住所は要らない
	pref    int
	paidAgo time.Duration
	mail    string // 空でなければ、承諾等の通知の送信の状態
	carrier string
	parcels []string
}

// seedOrder は注文を1つ作り、識別子を返します。決済の画面の識別子は cs_test_{番号} で、偽の Stripe には支払い済みとして置きます。
func (e *checkoutShop) seedOrder(o orderSeed) string {
	e.t.Helper()
	if o.status == "" {
		o.status = "paid"
	}
	if o.method == "" {
		o.method = "宅配便"
	}
	needsAddress := o.method != "手渡し"
	var pref, paid any
	if needsAddress {
		if o.pref == 0 {
			o.pref = 13
		}
		pref = o.pref
	}
	now := e.now.Unix()
	if o.status != "pending" {
		paid = e.now.Add(-o.paidAgo).Unix()
	}
	session := "cs_test_" + strings.ReplaceAll(o.number, "-", "_")
	res, err := e.run.db.Exec(`INSERT INTO shop_orders (number, status, needs_review, method_name, needs_address, zone_name, pref_code, items_total_yen, shipping_yen, total_yen,
			stripe_session_id, stripe_expires_at, carrier, consent, created_at, paid_at, updated_at) VALUES (?, ?, ?, ?, ?, '', ?, 3000, 800, 3800, ?, ?, ?, 0, ?, ?, ?)`,
		o.number, o.status, o.review, o.method, needsAddress, pref, session, now+3600, o.carrier, now, paid, now)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := e.run.db.Exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 1, 1, '試験の手袋', 3000, 1, 0, '5日以内に発送')`, id); err != nil {
		e.t.Fatal(err)
	}
	for _, p := range o.parcels {
		if _, err := e.run.db.Exec(`INSERT INTO shop_parcels (order_id, tracking_no) VALUES (?, ?)`, id, p); err != nil {
			e.t.Fatal(err)
		}
	}
	if o.mail != "" {
		if _, err := e.run.db.Exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'acceptance', ?, 0, 0, 0)`, id, o.mail); err != nil {
			e.t.Fatal(err)
		}
	}
	e.stripe.setState(session, "complete")
	return itoa(id)
}

// page は、who で path を開いた 200 の画面です。
func (e *checkoutShop) page(who shopAdmin, path string) string {
	e.t.Helper()
	w := e.getAs(who, path)
	if w.Code != http.StatusOK {
		e.t.Fatalf("GET %s = %d", path, w.Code)
	}
	return w.Body.String()
}

// orderID は、決済の画面の識別子の注文の識別子です。
func (e *checkoutShop) orderID(session string) string {
	return itoa(int64(e.count(`SELECT id FROM shop_orders WHERE stripe_session_id = ?`, session)))
}

var orderLink = regexp.MustCompile(`<a href="/admin/shop/orders/\d+"[^>]*>([^<]+)</a>`)

// listedOrders は、一覧に出ている注文番号を、出ている順に返します。
func listedOrders(body string) []string {
	var out []string
	for _, m := range orderLink.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

// TestShopOrders_ListAndFilter は、一覧の既定の表示と、状態と印の絞り込みを確かめます（TC-114）。
// 不変条件: SHOP-INV-31
func TestShopOrders_ListAndFilter(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	mustContain(t, e.page(admin, ordersPath), "注文はまだありません。")
	h := time.Hour
	for _, o := range []orderSeed{
		{number: "T-PENDING", status: "pending", review: true},
		{number: "T-PAID", paidAgo: 5 * h},
		{number: "T-MAKING", status: "making", paidAgo: 1 * h},
		{number: "T-SHIPPED", status: "shipped", paidAgo: 2 * h, mail: "sent"},
		{number: "T-HANDED", status: "handed_over", paidAgo: 3 * h, method: "手渡し"},
		{number: "T-CANCELLED", status: "cancelled", paidAgo: 4 * h, review: true},
		{number: "T-FAILED", status: "shipped", paidAgo: 6 * h, mail: "failed"},
		{number: "T-MANUAL", status: "shipped", paidAgo: 7 * h, mail: "manual"},
	} {
		e.seedOrder(o)
	}
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"", []string{"T-MAKING", "T-CANCELLED", "T-PAID", "T-FAILED"}},
		{"?f=1&status=shipped", []string{"T-SHIPPED", "T-FAILED", "T-MANUAL"}},
		{"?f=1&status=shipped&mark=1", []string{"T-SHIPPED", "T-CANCELLED", "T-FAILED", "T-MANUAL"}},
		{"?f=1&status=handed_over&status=cancelled", []string{"T-HANDED", "T-CANCELLED"}},
		{"?f=1&status=paid&status=making", []string{"T-MAKING", "T-PAID"}},
		{"?f=1&mark=1", []string{"T-CANCELLED", "T-FAILED"}},
		{"?f=1&status=paid&status=making&status=shipped&status=handed_over&status=cancelled&mark=1",
			[]string{"T-MAKING", "T-SHIPPED", "T-HANDED", "T-CANCELLED", "T-PAID", "T-FAILED", "T-MANUAL"}},
		{"?f=1", nil},
	} {
		body := e.page(admin, ordersPath+c.query)
		if got := listedOrders(body); !slices.Equal(got, c.want) {
			t.Errorf("%q lists %v, want %v", c.query, got, c.want)
		}
		if c.want == nil {
			mustContain(t, body, "条件に合う注文はありません。")
		}
		mustNotContain(t, body, "T-PENDING")
	}
	for _, q := range []string{"?f=1&status=pending", "?f=1&status=x", "?page=0", "?page=x"} {
		if w := e.getAs(admin, ordersPath+q); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", q, w.Code)
		}
	}
	body := e.page(admin, ordersPath)
	// 選んだ条件がフォームに残り、印は文字で出る
	mustContain(t, body, `value="paid" checked`, `value="making" checked`, `name="mark" value="1" checked`, "<strong>要確認</strong>", "<strong>送信に失敗</strong>",
		`宅配便<span class="nowrap">（東京都）</span>`, "3,800")
	mustNotContain(t, body, `value="shipped" checked`)
	if body := e.page(admin, ordersPath+"?f=1&status=handed_over"); !strings.Contains(body, "手渡し") || strings.Contains(body, "手渡し（") || strings.Contains(body, `name="mark" value="1" checked`) {
		t.Error("the filtered list does not keep the conditions or shows a prefecture for a handed over order")
	}
	if n := e.stripe.readCount(); n != 0 {
		t.Errorf("the list read the recipient %d times", n)
	}
}

// TestShopOrders_ListPages は、21件目が次のページに出て、ページ送りに絞り込みの条件が残ることを確かめます。
func TestShopOrders_ListPages(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	for i := range 21 {
		e.seedOrder(orderSeed{number: fmt.Sprintf("P-%02d", i), status: "shipped", paidAgo: time.Duration(i) * time.Minute})
	}
	first := e.page(admin, ordersPath+"?f=1&status=shipped")
	if got := listedOrders(first); len(got) != 20 || got[0] != "P-00" {
		t.Fatalf("first page = %v", got)
	}
	next := regexp.MustCompile(`href="([^"]+)" rel="next"`).FindStringSubmatch(first)
	if next == nil {
		t.Fatal("no next link")
	}
	if got := listedOrders(e.page(admin, strings.ReplaceAll(next[1], "&amp;", "&"))); !slices.Equal(got, []string{"P-20"}) {
		t.Errorf("second page = %v", got)
	}
}

// TestShopOrders_PaidOrderAppears は、支払われた注文が一覧と詳細に出て、決済待ちの間は出ないことを確かめます（TC-92 の一覧の部分、TC-100 の一覧の部分）。
func TestShopOrders_PaidOrderAppears(t *testing.T) {
	e, _ := newPendingShop(t, checkoutOpts{})
	admin := e.session("admin")
	number, detail := e.orderNumber("cs_test_1"), ordersPath+"/"+e.orderID("cs_test_1")
	mustNotContain(t, e.page(admin, ordersPath+"?f=1&status=paid&mark=1"), number)
	if w := e.getAs(admin, detail); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), number) {
		t.Errorf("a pending order = %d, want 404 without the number", w.Code)
	}
	if n := e.stripe.readCount(); n != 0 {
		t.Errorf("a pending order was read from Stripe %d times", n)
	}
	e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("東京都") })
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	if got := listedOrders(e.page(admin, ordersPath)); !slices.Equal(got, []string{number}) {
		t.Errorf("listed %v, want %s", got, number)
	}
	mustContain(t, e.page(admin, detail), "<h1>注文: "+number+"</h1>")
	for _, id := range []string{"999999", "0", "x", "-1"} {
		if w := e.getAs(admin, ordersPath+"/"+id); w.Code != http.StatusNotFound {
			t.Errorf("order %s = %d, want 404", id, w.Code)
		}
	}
}

// TestShopOrders_DetailReadsRecipient は、詳細に注文の値と、開くたびに Stripe から読んだ届け先が出て、何も保存しないことを確かめます（TC-115）。
// 不変条件: SHOP-INV-29
// ユースケース: UC-SHOP-5
func TestShopOrders_DetailReadsRecipient(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE", status: "shipped", carrier: "ヤマト運輸", parcels: []string{"1111-2222-3333", "4444-5555-6666"}})
	e.stripe.set(func(f *fakeStripe) {
		f.shipping = shippingTo("東京都")
		f.shipping["address"].(map[string]any)["line2"] = "見本ビル<2階>"
		f.customer = map[string]any{"name": "支払 太郎", "email": "hanako@example.invalid", "phone": "+819000000000"}
	})
	for i := 1; i <= 2; i++ {
		w := e.getAs(admin, ordersPath+"/"+id)
		body := w.Body.String()
		mustContain(t, body, "<h1>注文: T-ONE</h1>", "発送済み", "宅配便（東京都）", "ヤマト運輸", "送り状番号（2個口）", "1111-2222-3333", "4444-5555-6666",
			"試験の手袋", "在庫品: 5日以内に発送", "¥3,000", "¥800", "¥3,800",
			"<h2>お届け先</h2>", "見本 花子", "〒100-0001", "東京都", "見本市", "1-1-1", "見本ビル&lt;2階&gt;", "&#43;819000000000", `<span id="order-email" class="select-all">hanako@example.invalid</span>`, `<a href="/admin/shop/orders">注文の一覧へ戻る</a>`)
		mustNotContain(t, body, "cs_test_", "支払 太郎", "要確認</strong>")
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Errorf("Cache-Control = %q", cc)
		}
		if n := e.stripe.readCount(); n != i {
			t.Errorf("reads after %d openings = %d", i, n)
		}
	}
	rows, err := e.run.db.Query(`SELECT name FROM pragma_table_info('shop_orders')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"address1", "postal", "phone", "email", "recipient", "line1"} {
			if strings.Contains(name, s) {
				t.Errorf("shop_orders has the column %s", name)
			}
		}
	}
}

// TestShopOrders_CopyScriptOnlyWithEmail は、メールアドレスを出す注文の詳細だけがコピーの部品を1つ読み込み、その応答だけ
// script-src を 'self' にすることを確かめます。Stripe から読めないときと、アドレスが無いときと、一覧と編集では読み込みません。
// 不変条件: SHOP-INV-88
func TestShopOrders_CopyScriptOnlyWithEmail(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	detail := ordersPath + "/" + e.seedOrder(orderSeed{number: "T-COPY", status: "paid"})
	check := func(name, path string, want bool) {
		t.Helper()
		w := e.getAs(admin, path)
		if w.Code != http.StatusOK {
			t.Fatalf("%s = %d", name, w.Code)
		}
		body, csp, scripts, policy := w.Body.String(), w.Header().Get("Content-Security-Policy"), 0, "script-src 'none';"
		if want {
			scripts, policy = 1, "script-src 'self';"
			mustContain(t, body, "/static/js/copy.js?v=", `data-copy="order-email"`, `aria-label="メールアドレスをコピーする" hidden>`)
		}
		if strings.Count(body, "<script") != scripts || !strings.Contains(csp, policy) || strings.Contains(csp, "unsafe") {
			t.Errorf("%s: %d scripts, CSP %q", name, strings.Count(body, "<script"), csp)
		}
	}
	e.stripe.set(func(f *fakeStripe) {
		f.shipping = shippingTo("東京都")
		f.customer = map[string]any{"name": "見本 花子", "email": "hanako@example.invalid", "phone": nil}
	})
	check("detail", detail, true)
	check("list", ordersPath, false)
	check("edit", detail+"/edit", false)
	e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"name": "見本 花子", "email": nil, "phone": nil} })
	check("no email", detail, false)
}

// TestShopOrders_DetailWithoutAddress は、手渡しの注文では連絡先だけを出し、住所と発送の節を出さないことを確かめます。
func TestShopOrders_DetailWithoutAddress(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	id := e.seedOrder(orderSeed{number: "T-HAND", method: "手渡し"})
	e.stripe.set(func(f *fakeStripe) {
		f.shipping = shippingTo("東京都") // 集めないはずの届け先が応答にあっても使わない
		f.shipping["name"] = "別の人"
		f.customer = map[string]any{"name": "見本 花子", "email": "hanako@example.invalid", "phone": nil, "address": map[string]any{"country": "JP", "postal_code": "100-0001"}}
	})
	body := e.page(e.session("admin"), ordersPath+"/"+id)
	mustContain(t, body, "<h2>ご連絡先</h2>", "見本 花子", "hanako@example.invalid")
	mustNotContain(t, body, "お届け先", "100-0001", "<h2>発送</h2>", "運送会社", "別の人", "Stripe から読めませんでした")
}

// TestShopOrders_RecipientUnreadable は、Stripe から読めないとき、届け先の節だけ読めないことを出し、ほかは出すことを確かめます（TC-116）。
// 不変条件: SHOP-INV-35
func TestShopOrders_RecipientUnreadable(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		set        func(*fakeStripe)
	}{
		{"503", "server", func(f *fakeStripe) { f.readStatus = 503 }},
		{"429", "rate_limited", func(f *fakeStripe) { f.readStatus = 429 }},
		{"no answer", "timeout", func(f *fakeStripe) { f.readDelay = 2 * time.Second }},
		{"broken body", "unexpected", func(f *fakeStripe) { f.readBody = `{"id":"canary-body"` }},
		{"another session", "unexpected", func(f *fakeStripe) {
			f.readBody = `{"id":"cs_test_canary_body","collected_information":{"shipping_details":{"name":"canary-body","address":{"state":"福岡県","postal_code":"canary-body"}}}}`
		}},
		{"no address", "unexpected", func(f *fakeStripe) { f.shipping = nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			id := e.seedOrder(orderSeed{number: "T-ONE", review: true})
			e.stripe.set(c.set)
			body := e.page(e.session("admin"), ordersPath+"/"+id)
			mustContain(t, body, recipientUnreadable, reviewZonesUnreadable, "試験の手袋", "¥3,800", "宅配便（東京都）", "支払い済み")
			mustNotContain(t, body, "cs_test_", "canary-body", reviewMayChange, "resource_missing")
			lines := e.logLines("shop stripe read failed")
			if len(lines) != 1 {
				t.Fatalf("log lines = %v", lines)
			}
			mustContain(t, lines[0], "order=T-ONE", "stage=detail", "kind="+c.kind)
			mustNotContain(t, lines[0], "cs_test_", "canary-body")
		})
	}
}

// TestShopOrders_ReviewComparesZones は、都道府県の違う注文の詳細に、両方の都道府県と、今の地域の設定での地域の比べ方を出すことを確かめます（TC-106 の画面の部分）。
// 不変条件: SHOP-INV-28
func TestShopOrders_ReviewComparesZones(t *testing.T) {
	for _, c := range []struct {
		name, state string
		want        []string
		unwanted    []string
	}{
		{"another zone", "福岡県", []string{"選んだ都道府県（東京都）と、お届け先の都道府県（福岡県）が違います。", "地域が「関東」から「九州」に変わります。" + reviewMayChange}, []string{"送料は変わりません"}},
		{"same zone", "神奈川県", []string{"選んだ都道府県（東京都）と、お届け先の都道府県（神奈川県）が違います。", "どちらも「関東」なので、送料は変わりません。"}, []string{reviewMayChange}},
		{"no zone now", "北海道", []string{"選んだ都道府県（東京都）と、お届け先の都道府県（北海道）が違います。", "今の地域の設定に入っていない都道府県があるため、地域を比べられません。"}, []string{reviewMayChange, "送料は変わりません"}},
		{"strange state", "Atlantis", []string{reviewZonesUnreadable, "Atlantis"}, []string{reviewMayChange, "が違います。", recipientUnreadable}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newPendingShop(t, checkoutOpts{})
			admin := e.session("admin")
			e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo(c.state) })
			e.completed("evt_1", "cs_test_1", http.StatusOK)
			mustContain(t, e.page(admin, ordersPath), "<strong>要確認</strong>")
			body := e.page(admin, ordersPath+"/"+e.orderID("cs_test_1"))
			mustContain(t, body, append(c.want, `<div class="alert alert-warning">`)...)
			mustNotContain(t, body, c.unwanted...)
			// 額は明細とお支払いのほかに出さない
			alert := body[strings.Index(body, `<div class="alert alert-warning">`):]
			mustNotContain(t, alert[:strings.Index(alert, "</div>")], "¥", "円")
		})
	}
	t.Run("readable after an unreadable payment", func(t *testing.T) {
		e, _ := newPendingShop(t, checkoutOpts{})
		e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("Atlantis") })
		e.completed("evt_1", "cs_test_1", http.StatusOK)
		e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("東京都") })
		body := e.page(e.session("admin"), ordersPath+"/"+e.orderID("cs_test_1"))
		mustContain(t, body, "<strong>要確認</strong>: 支払いの時はお届け先の都道府県を読み取れませんでしたが、今は読めました。選んだ都道府県と同じ東京都なので、送料は変わりません。")
		mustNotContain(t, body, "が違います。", reviewMayChange, reviewZonesUnreadable)
	})
	t.Run("same prefecture", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{})
		id := e.seedOrder(orderSeed{number: "T-ONE"})
		e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("東京都") })
		mustNotContain(t, e.page(e.session("admin"), ordersPath+"/"+id), "alert-warning")
	})
}

// TestShopOrders_LinesKeepTheOrderedValues は、一覧の受注生産の印と、詳細の行ごとの印と目安を確かめ、
// 注文の後でカタログと設定を変えても明細が変わらないことを確かめます（TC-85、TC-86、TC-136）。
// 不変条件: SHOP-INV-30
func TestShopOrders_LinesKeepTheOrderedValues(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET made_to_order = 1, lead_time = '3週間以内に発送' WHERE item_id = ?`, e.it.B); err != nil {
		t.Fatal(err)
	}
	b := e.browser()
	b.add(e.it.B, "2")
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("東京都") })
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	for _, q := range []string{
		`UPDATE catalog_items SET title = '変えた名前'`,
		`UPDATE shop_item_terms SET price_yen = 1, made_to_order = 0, lead_time = '変えた目安'`,
		`UPDATE shop_methods SET name = '変えた方法' || id`,
	} {
		if _, err := e.run.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	list := e.page(admin, ordersPath)
	mustContain(t, list, "ほか1点", "受注生産を含む")
	detail := ordersPath + "/" + e.orderID("cs_test_1")
	body := e.page(admin, detail)
	mustContain(t, body, "試験の棒", "受注生産: 3週間以内に発送", "¥9,000", "¥18,000", "試験の手袋", "在庫品: ご入金の確認後、5日以内に発送します。", "¥3,000", "宅配便（東京都）")
	mustNotContain(t, body+list, "変えた")
}

// TestShopOrders_Roles は、注文の一覧と詳細を開ける役割を、設定の2つの値のそれぞれで確かめます（TC-119・TC-120 の一覧と詳細の部分、TC-121）。
// 決済待ちの注文も、役割の足りない人には、無い注文と同じ拒否です（DD-3）。
// 不変条件: SHOP-INV-31
func TestShopOrders_Roles(t *testing.T) {
	const link = `href="/admin/shop/orders"`
	for _, c := range []struct {
		setting string
		allowed []string
		refused []string
	}{
		{"", []string{"admin"}, []string{"site_admin", "user", "anonymous"}},
		{"admin", []string{"admin"}, []string{"site_admin", "user", "anonymous"}},
		{"admin,site_admin", []string{"admin", "site_admin"}, []string{"user", "anonymous"}},
	} {
		t.Run("roles="+c.setting, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ORDER_ROLES": c.setting}})
			e.stripe.set(func(f *fakeStripe) { f.shipping = shippingTo("東京都") })
			paid, pending := e.seedOrder(orderSeed{number: "T-ONE"}), e.seedOrder(orderSeed{number: "T-WAIT", status: "pending"})
			who := func(role string) shopAdmin {
				if role == "anonymous" {
					return shopAdmin{}
				}
				return e.session(role)
			}
			for _, role := range c.refused {
				s := who(role)
				var answers []string
				for _, path := range []string{ordersPath, ordersPath + "/" + paid, ordersPath + "/" + pending, ordersPath + "/999999"} {
					w := e.getAs(s, path)
					want := http.StatusForbidden
					if role == "anonymous" {
						want = http.StatusSeeOther
					}
					if w.Code != want {
						t.Errorf("%s GET %s = %d, want %d", role, path, w.Code, want)
					}
					mustNotContain(t, w.Body.String(), "T-ONE", "T-WAIT")
					answers = append(answers, w.Body.String())
				}
				if role != "anonymous" {
					if answers[1] != answers[2] || answers[1] != answers[3] {
						t.Errorf("%s can tell whether an order exists", role)
					}
					mustNotContain(t, e.page(s, "/admin/passkeys"), link)
				}
			}
			if n := e.stripe.readCount(); n != 0 {
				t.Errorf("refused requests read Stripe %d times", n)
			}
			for _, role := range c.allowed {
				s := who(role)
				mustContain(t, e.page(s, ordersPath), "T-ONE", `<a href="/admin/shop/orders" aria-current="page">注文の管理</a>`)
				mustContain(t, e.page(s, ordersPath+"/"+paid), "T-ONE", "見本 花子")
			}
		})
	}
}

// TestShopOrders_RolesSetting は、注文を開く役割の設定が決めた2つの値のほかなら起動しないことを確かめます。
// 不変条件: SHOP-INV-31
func TestShopOrders_RolesSetting(t *testing.T) {
	for _, v := range []string{"site_admin", "user", "admin,user", "admin, site_admin", "all", "ADMIN"} {
		_, _, err := startShop(t, shopStart{env: map[string]string{"SHOP_ORDER_ROLES": v}})
		if err == nil || !strings.Contains(err.Error(), "SHOP_ORDER_ROLES") {
			t.Errorf("SHOP_ORDER_ROLES=%q: %v, want a config error naming the setting", v, err)
		}
	}
}

// TestShopOrders_StackedTablesKeepLabels は、狭い画面でカードになる表の、セルの項目名が見出しと同じ順で同じ文字で、表の role があることを確かめます。
func TestShopOrders_StackedTablesKeepLabels(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	for _, path := range []string{ordersPath, ordersPath + "/" + id} {
		found := false
		for _, table := range parseHTML(t, e.page(admin, path)).find("table") {
			if !table.has("table-stack") {
				continue
			}
			found = true
			var heads, labels []string
			for _, th := range table.find("th") {
				heads = append(heads, th.textContent())
			}
			for _, td := range table.find("td") {
				labels = append(labels, td.attr["data-label"])
			}
			for _, l := range labels {
				if n := len([]rune(l)); n > 6 { // カードの項目名の幅は7文字分
					t.Errorf("%s: label %q has %d letters", path, l, n)
				}
			}
			if len(heads) == 0 || !slices.Equal(heads, labels) {
				t.Errorf("%s: labels %v, headings %v", path, labels, heads)
			}
			for name, role := range map[string]string{"thead": "rowgroup", "tbody": "rowgroup", "tr": "row", "th": "columnheader", "td": "cell"} {
				for _, n := range table.find(name) {
					if n.attr["role"] != role {
						t.Errorf("%s: %s has role %q", path, name, n.attr["role"])
					}
				}
			}
		}
		if !found {
			t.Errorf("%s has no stacked table", path)
		}
	}
}

// TestShopOrders_AddressIsJoinedAsWritten は、住所を日本の書き方で詰めてつなぎ、ローマ字の住所は語がくっつかないことを確かめます。
func TestShopOrders_AddressIsJoinedAsWritten(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	for _, c := range []struct{ state, city, line1, want string }{
		{"東京都", "見本市中央区", "見本町1-2-3", "東京都見本市中央区見本町1-2-3<"},
		{"東京都", "", "見本市中央区見本町1-2-3", "東京都見本市中央区見本町1-2-3<"},
		{"Tokyo", "Mihon-ku", "1-2-3 Mihoncho", "Tokyo Mihon-ku 1-2-3 Mihoncho<"},
	} {
		e.stripe.set(func(f *fakeStripe) {
			f.shipping = shippingTo(c.state)
			address := f.shipping["address"].(map[string]any)
			address["city"], address["line1"] = c.city, c.line1
		})
		mustContain(t, e.page(admin, ordersPath+"/"+id), "<br>"+c.want)
	}
}
