package test

// 在庫がなくなった後も注文を受ける商品の試験（TASK-28。TC-329〜TC-339、TC-341、TC-342）。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"minimal-web-kit/features"
)

const (
	makeLead        = "入金から3週間以内に発送"
	outLeadRequired = "在庫がなくなっても注文を受ける商品は、発送までの目安を入れてください。"
	outHandRequired = "在庫がなくなっても注文を受ける商品は、在庫数を入れてください。お店に無いときは0を入れます。"
	outWithMTO      = "受注生産の商品では「売り切れにする」を選んでください。受注生産は、いつでも注文を受けます。"
	outUnknown      = "「在庫がなくなったら」は一覧から選んでください。"
	noStockMake     = "在庫なし・ご注文後に製作"
	bundledStock    = "在庫品（ご注文後に用意する商品とまとめて発送）"
)

// setWhenOut は、項目を、在庫がなくなっても注文を受ける商品にします。
func (e *shopCatalog) setWhenOut(id, whenOut, lead string, onHand int) {
	e.t.Helper()
	if _, err := e.run.db.Exec("UPDATE shop_item_terms SET made_to_order=0, lead_time=?, on_hand=?, when_out=? WHERE item_id=?", lead, onHand, whenOut, id); err != nil {
		e.t.Fatal(err)
	}
}

func (e *shopCatalog) text(query string, args ...any) string {
	e.t.Helper()
	var s string
	if err := e.run.db.QueryRow(query, args...).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *shopCatalog) whenOut(id string) string {
	return e.text("SELECT when_out FROM shop_item_terms WHERE item_id=?", id)
}

// selectedValue は、name の選択の欄で選ばれている値です。
func selectedValue(t *testing.T, body, name string) string {
	t.Helper()
	for _, m := range selectBlock.FindAllStringSubmatch(body, -1) {
		if m[1] != name {
			continue
		}
		if s := selectedOption.FindStringSubmatch(m[2]); s != nil {
			return s[1]
		}
		t.Fatalf("nothing is selected in %s", name)
	}
	t.Fatalf("no select %s", name)
	return ""
}

// TestShopAfterOrder_AdminChooses は、扱いを3つから選べて、決めていない商品は「売り切れにする」であることを確かめます（TC-329）。
// 不変条件: SHOP-INV-85
func TestShopAfterOrder_AdminChooses(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}}, false)
	body := e.get("/admin/catalog/"+id, true).Body.String()
	mustContain(t, body, "在庫がなくなったら", "売り切れにする</option>", "注文を受けて、作って送る</option>", "注文を受けて、取り寄せて送る</option>",
		"注文を受けるときは、「在庫数」と「発送までの目安」も入れてください。")
	if got := selectedValue(t, body, "when_out"); got != "" || e.whenOut(id) != "" {
		t.Errorf("default = %q %q, want sold out", got, e.whenOut(id))
	}
	for _, kind := range []string{"make", "order", ""} {
		v := e.editForm(id)
		v.Set("when_out", kind)
		v.Set("lead_time", makeLead)
		v.Set("on_hand", "0")
		if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
			t.Fatalf("%q: %d", kind, w.Code)
		}
		if got := selectedValue(t, e.get("/admin/catalog/"+id, true).Body.String(), "when_out"); got != kind || e.whenOut(id) != kind {
			t.Errorf("saved %q, shown %q, want %q", e.whenOut(id), got, kind)
		}
	}
}

// TestShopAfterOrder_AdminRejects は、目安か在庫数が空、受注生産と両方、選択肢に無い値を拒み、選んだ値を残すことを確かめます（TC-330）。
// 不変条件: SHOP-INV-85
func TestShopAfterOrder_AdminRejects(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}, "lead_time": {makeLead}}, false)
	for name, c := range map[string]struct {
		set  url.Values
		want string
	}{
		"no lead":       {url.Values{"when_out": {"make"}, "lead_time": {"　"}}, outLeadRequired},
		"no stock":      {url.Values{"when_out": {"order"}, "on_hand": {""}}, outHandRequired},
		"made to order": {url.Values{"when_out": {"make"}, "made_to_order": {"1"}, "on_hand": {""}}, outWithMTO},
		"unknown":       {url.Values{"when_out": {"later"}}, outUnknown},
	} {
		v := e.editForm(id)
		for k, x := range c.set {
			v[k] = x
		}
		w := e.post("/admin/catalog/"+id, v)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, w.Code)
			continue
		}
		mustCount(t, w.Body.String(), c.want, 1)
		if name != "unknown" {
			if got := selectedValue(t, w.Body.String(), "when_out"); got != c.set.Get("when_out") {
				t.Errorf("%s: selected %q", name, got)
			}
		}
		if e.whenOut(id) != "" || e.onHand(id) != int64(2) {
			t.Errorf("%s: saved %q %v", name, e.whenOut(id), e.onHand(id))
		}
	}
}

// TestShopAfterOrder_StockEmptiedMeanwhile は、画面を開いた後に在庫数が空になっていたら、在庫数の欄の誤りで返すことを確かめます（TC-331）。
// 不変条件: SHOP-INV-85
func TestShopAfterOrder_StockEmptiedMeanwhile(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}, "lead_time": {makeLead}}, false)
	v := e.editForm(id)
	v.Set("when_out", "make")
	e.setOnHand(id, nil)
	w := e.post("/admin/catalog/"+id, v)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("save = %d, want 400", w.Code)
	}
	mustCount(t, w.Body.String(), outHandRequired, 1)
	again := formValues(t, w.Body.String())
	if again.Get("on_hand") != "" || again.Get("on_hand_shown") != "" || e.whenOut(id) != "" {
		t.Errorf("form = %v, saved %q", again, e.whenOut(id))
	}
	again.Set("when_out", "make")
	again.Set("on_hand", "0")
	if w := e.post("/admin/catalog/"+id, again); w.Code != http.StatusSeeOther || e.whenOut(id) != "make" || e.onHand(id) != int64(0) {
		t.Errorf("save after the fix: %d %q %v", w.Code, e.whenOut(id), e.onHand(id))
	}
}

// checkAfterOrderConstraints は、扱いと売り方の列が、決めた値と組み合わせだけを受けることを確かめます。
func (e *shopCatalog) checkAfterOrderConstraints(id string, order int64) {
	e.t.Helper()
	for _, c := range []struct {
		query string
		arg   any
		ok    bool
	}{
		{"UPDATE shop_item_terms SET when_out='make', on_hand=NULL, lead_time='3週間' WHERE item_id=?", id, false},
		{"UPDATE shop_item_terms SET when_out='make', on_hand=0, lead_time='' WHERE item_id=?", id, false},
		{"UPDATE shop_item_terms SET when_out='later', on_hand=0, lead_time='3週間' WHERE item_id=?", id, false},
		{"UPDATE shop_item_terms SET when_out=NULL WHERE item_id=?", id, false},
		{"UPDATE shop_item_terms SET when_out='order', on_hand=0, lead_time='3週間' WHERE item_id=?", id, true},
		{"UPDATE shop_order_lines SET after_order='later' WHERE order_id=?", order, false},
		{"UPDATE shop_order_lines SET after_order=NULL WHERE order_id=?", order, false},
		{"UPDATE shop_order_lines SET after_order='make' WHERE order_id=?", order, true},
	} {
		_, err := e.run.db.Exec(c.query, c.arg)
		if c.ok && err != nil {
			e.t.Errorf("%s: %v", c.query, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "constraint failed")) {
			e.t.Errorf("%s: err = %v, want a constraint failure", c.query, err)
		}
	}
}

// TestShopAfterOrder_DatabaseAndMigration は、DB の制約と、前の版の DB に列を足した後も今ある行が残り、同じ制約があることを確かめます（TC-332）。
// 不変条件: SHOP-INV-85
func TestShopAfterOrder_DatabaseAndMigration(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}}, false)
	order := e.stockOrder("paid", id, 2, 0)
	for _, q := range []string{"ALTER TABLE shop_item_terms DROP COLUMN when_out", "ALTER TABLE shop_order_lines DROP COLUMN after_order"} {
		if _, err := e.run.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := e.run.shop.Init(e.run.db); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
	if e.whenOut(id) != "" || e.onHand(id) != int64(2) || e.text("SELECT after_order || quantity FROM shop_order_lines WHERE order_id=?", order) != "2" {
		t.Errorf("rows changed: %q %v", e.whenOut(id), e.onHand(id))
	}
	e.checkAfterOrderConstraints(id, order)
	fresh := newShopCatalog(t, true)
	id = fresh.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}}, false)
	fresh.checkAfterOrderConstraints(id, fresh.stockOrder("paid", id, 2, 0))
}

// TestShopAfterOrder_PublicPages は、在庫が無くても買えることと、いつ送るかを、一覧と詳細に出すことを確かめます（TC-333）。
// 不変条件: SHOP-INV-79、SHOP-INV-86
func TestShopAfterOrder_PublicPages(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"5000"}}, true)
	for _, c := range []struct{ kind, word string }{{"make", "製作"}, {"order", "お取り寄せ"}} {
		e.setWhenOut(id, c.kind, makeLead, 0)
		card := cardOf(t, e.get("/catalog", false).Body.String(), "棒")
		mustCount(t, card, "在庫なし・ご注文後に"+c.word, 1)
		detail := e.get("/catalog/"+id, false).Body.String()
		mustCount(t, detail, "<strong>在庫なし</strong>", 1)
		mustCount(t, detail, "ご注文後に"+c.word+": "+makeLead, 1)
		mustContain(t, detail, "カートに入れる", "送料は、")
		mustNotContain(t, detail, "発送の目安: ", "売り切れ", "在庫より多く")
		if got := optionValues(t, detail, "cart-qty"); !sameValues(got, "1", "2", "3") {
			t.Errorf("options = %v, want 1..3", got)
		}

		// 在庫があるときは、残りが読めないように、いつも同じ1文を足す
		for _, n := range []int{1, 9} {
			e.setWhenOut(id, c.kind, makeLead+"。", n)
			detail = e.get("/catalog/"+id, false).Body.String()
			mustCount(t, detail, "在庫より多くご注文のときは、まとめてご注文後に"+c.word+"します（"+makeLead+"）。", 1)
			mustContain(t, detail, "発送の目安: ")
			mustNotContain(t, detail, "在庫なし")
			if got := optionValues(t, detail, "cart-qty"); !sameValues(got, "1", "2", "3") {
				t.Errorf("options with %d left = %v, want 1..3", n, got)
			}
			if strings.Contains(detail, "残り") != (n == 1) {
				t.Errorf("with %d left the number is shown wrongly", n)
			}
			mustCount(t, cardOf(t, e.get("/catalog", false).Body.String(), "棒"), "ご注文後に", 0)
		}
	}
}

// TestShopAfterOrder_CartLine は、カートの行が、在庫で足りるか、まとめて用意するか、在庫が無いかを書き分け、
// 1回の上限まで買えることを確かめます（TC-334、TC-341）。
// 不変条件: SHOP-INV-80、SHOP-INV-86
func TestShopAfterOrder_CartLine(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	a := e.it.A
	e.setWhenOut(a, "make", makeLead, 1)
	b := e.browser()
	b.add(a, "2")
	b.add(e.it.B, "1")
	body, form := b.ready("1", "13")
	mustCount(t, body, "残り1点のため、2点まとめてご注文後に製作: "+makeLead, 1)
	mustCount(t, body, bundledStock, 1)
	mustContain(t, body, "（受注生産や、ご注文後に用意する商品を含むので、いちばん遅い目安に合わせます）")
	mustNotContain(t, body, "数量を1にしてください", "売り切れました")

	form.Set("qty-"+a, "1")
	live := b.hxUpdate(form).Body.String()
	mustNotContain(t, live, "ご注文後に")
	mustCount(t, live, "在庫品: ", 2)

	e.setWhenOut(a, "order", makeLead, 0)
	body, _ = b.ready("1", "13")
	mustCount(t, body, "在庫なし・ご注文後にお取り寄せ: "+makeLead, 1)
	w := b.update(url.Values{"qty-" + a: {"4"}, "price-" + a: {"3000"}})
	mustContain(t, w.Body.String(), "この商品は1回のご注文で3つまでです。")
	mustNotContain(t, w.Body.String(), "残り")
	if got := b.lines()[a]; got != 1 {
		t.Errorf("quantity = %d, want 1", got)
	}

	// 自分の決済待ちの分は、在庫品として数える
	e.setWhenOut(a, "make", makeLead, 1)
	_, form = b.ready("1", "13")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	body, _ = b.ready("1", "13")
	mustNotContain(t, body, "ご注文後に")
	other := e.browser()
	other.add(a, "1")
	body, _ = other.ready("1", "13")
	mustCount(t, body, noStockMake+": "+makeLead, 1)
}

// TestShopAfterOrder_ChangeStopsCheckout は、在庫品として見せた行がご注文後に変わったとき（逆と、用意のしかたが変わったときも）、
// 一度止めて新しい目安を見せ、もう一度押すと進むことを確かめます（TC-335）。
// 不変条件: SHOP-INV-87
func TestShopAfterOrder_ChangeStopsCheckout(t *testing.T) {
	for name, c := range map[string]struct {
		before, after int
		kind          string
		want          string
	}{
		"sold meanwhile": {1, 0, "make", noStockMake + ": " + makeLead},
		"stocked again":  {0, 5, "make", "在庫品: "},
		"way changed":    {0, 0, "order", "在庫なし・ご注文後にお取り寄せ: " + makeLead},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			a := e.it.A
			e.setWhenOut(a, "make", makeLead, c.before)
			b := e.browser()
			b.add(a, "1")
			_, form := b.ready("1", "13")
			e.setWhenOut(a, c.kind, makeLead, c.after)
			body := e.failedCheckout(b.checkout(form), checkoutChangedText, c.want)
			// 受付のメールの対象も変わるので、同意の欄が出ることがある
			form = cartForm(t, body)
			form.Set("consent", "1")
			if w := b.checkout(form); w.Code != http.StatusSeeOther {
				t.Errorf("second press = %d, want a move to Stripe", w.Code)
			}
		})
	}
}

// TestShopAfterOrder_SoldDuringCreate は、決済の画面を作っている間に在庫が売れたら、注文を残さず、作った画面を終わらせ、
// 新しい目安を見せることを確かめます（TC-336）。新しい目安で同意の欄の文が変わったら、印を外します。
// 不変条件: SHOP-INV-87
func TestShopAfterOrder_SoldDuringCreate(t *testing.T) {
	e := newMailShop(t, map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order", "SHOP_SHIPMENT_MAIL": "on"}, nil)
	a := e.it.A
	e.setWhenOut(a, "make", makeLead, 1)
	b := e.browser()
	b.add(a, "1")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	e.stripe.set(func(f *fakeStripe) { f.onCreate = func() { e.setWhenOut(a, "make", makeLead, 0) } })
	w := b.checkout(form)
	body := w.Body.String()
	if w.Code != http.StatusOK || e.orders() != 0 {
		t.Fatalf("checkout = %d with %d orders, want the cart and none", w.Code, e.orders())
	}
	mustContain(t, body, checkoutChangedText+" "+checkoutConsentChanged, noStockMake+": "+makeLead)
	if c, x := e.stripe.counts(); c != 1 || x != 1 {
		t.Errorf("creates, expires = %d, %d, want 1, 1", c, x)
	}
	if logs := e.logLines("shop checkout failed"); len(logs) != 1 || !strings.Contains(logs[0], "kind=out_of_stock") {
		t.Errorf("logs = %v", logs)
	}
	again := cartForm(t, body)
	if again.Get("consent") != "" {
		t.Error("the consent to the former text is kept")
	}
	e.stripe.set(func(f *fakeStripe) { f.onCreate = nil })
	again.Set("consent", "1")
	if w := b.checkout(again); w.Code != http.StatusSeeOther {
		t.Errorf("second press = %d, want a move to Stripe", w.Code)
	}
}

// TestShopAfterOrder_OrderKeepsThePromise は、ご注文後に用意する行のある注文が、受注生産と同じく目安とメールの対象になり、
// 商品の設定を後で変えても注文の表示が変わらないことを確かめます（TC-337）。
// 不変条件: SHOP-INV-86
func TestShopAfterOrder_OrderKeepsThePromise(t *testing.T) {
	for _, c := range []struct{ kind, word string }{{"make", "製作"}, {"order", "お取り寄せ"}} {
		t.Run(c.kind, func(t *testing.T) {
			e := newMailShop(t, map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order"}, nil)
			a := e.it.A
			e.setWhenOut(a, c.kind, makeLead, 1)
			b := e.browser()
			b.add(a, "2")
			b.add(e.it.B, "1")
			_, form := b.ready("1", "13")
			form.Set("consent", "1")
			w := b.checkout(form)
			if w.Code != http.StatusSeeOther {
				t.Fatalf("checkout = %d", w.Code)
			}
			create := e.stripe.lastCreate(t).form
			mustContain(t, create.Get("custom_text[submit][message]"), "お届けの時期: "+makeLead)
			if got := e.text("SELECT group_concat(after_order || ':' || made_to_order || ':' || quantity, ' ') FROM (SELECT * FROM shop_order_lines ORDER BY line_no)"); got != c.kind+":0:2 :0:1" {
				t.Errorf("lines = %q", got)
			}
			session := e.text("SELECT stripe_session_id FROM shop_orders")
			e.completed("evt_"+session, session, http.StatusOK)
			if n := e.mails(); n != 1 {
				t.Errorf("acceptance mails = %d, want 1", n)
			}
			// 注文の後で、商品をただの在庫品に戻す
			e.setWhenOut(a, "", "", 9)
			mustContain(t, b.thanks(session), "発送までの目安: 試験の手袋は"+makeLead, "<p>"+thanksTogether+"</p>")
			admin := e.session("admin")
			list := e.page(admin, ordersPath)
			mustContain(t, list, "ご注文後に用意する商品を含む")
			mustNotContain(t, list, "受注生産を含む")
			detail := e.page(admin, orderDetailPath(e.orderID(session)))
			mustCount(t, detail, "ご注文後に"+c.word+": "+makeLead, 1)
			mustContain(t, detail, "在庫品: ")
			e.runOnce()
			mustContain(t, e.mail.last(t).text, "お届けの時期: "+makeLead)
		})
	}
}

// TestShopAfterOrder_LinesAreCounted は、ご注文後に用意する行も、売約済みと決済中に数えることを確かめます（TC-338）。
// 不変条件: SHOP-INV-86
func TestShopAfterOrder_LinesAreCounted(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}}, true)
	e.setWhenOut(id, "make", makeLead, 1)
	for _, status := range []string{"paid", "pending"} {
		o := e.stockOrder(status, id, 2, 0)
		if _, err := e.run.db.Exec("UPDATE shop_order_lines SET after_order='make', lead_time=? WHERE order_id=?", makeLead, o); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		kind   string
		onHand int
		want   string
	}{{"make", 1, "売れる数0点（あと3点作る）です。"}, {"order", 1, "売れる数0点（あと3点取り寄せる）です。"}, {"make", 4, "売れる数0点です。"}, {"make", 5, "売れる数1点です。"}, {"", 1, "売れる数-3点です。"}} {
		e.setWhenOut(id, c.kind, makeLead, c.onHand)
		mustContain(t, e.get("/admin/catalog/"+id, true).Body.String(), "今は、売約済み2点、決済中2点、"+c.want)
	}
}

// TestShopAfterOrder_AgentReadsOnly は、AI エージェントが扱いを読めて、変えられないことを確かめます（TC-339）。
// 不変条件: SHOP-INV-4、SHOP-INV-85
func TestShopAfterOrder_AgentReadsOnly(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}}, false)
	free := e.item("盾", url.Values{"price": {"3000"}}, false)
	if got := e.mcpGet(id)["when_out"]; got != "stop" {
		t.Errorf("when_out = %v, want stop", got)
	}
	if got, ok := e.mcpGet(free)["when_out"]; ok {
		t.Errorf("when_out of an uncounted item = %v", got)
	}
	e.setWhenOut(id, "order", makeLead, 0)
	if got := e.mcpGet(id)["when_out"]; got != "order" {
		t.Errorf("when_out = %v, want order", got)
	}
	ctx, p := context.Background(), features.AgentPrincipal{}
	update := e.tool("catalog_update")
	plan, err := update.Prepare(ctx, p, json.RawMessage(`{"id":`+id+`,"title":"新しい棒","body":"本文","category_id":0,"tag_ids":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := update.Apply(ctx, p, plan.Canonical, plan.State); err != nil {
		t.Fatal(err)
	}
	if e.title(id) != "新しい棒" || e.whenOut(id) != "order" {
		t.Errorf("after a title-only update: %q %q", e.title(id), e.whenOut(id))
	}
	if _, err := update.Prepare(ctx, p, json.RawMessage(`{"id":`+id+`,"title":"新しい棒","body":"本文","category_id":0,"tag_ids":[],"when_out":"make"}`)); err == nil {
		t.Error("catalog_update accepted when_out")
	}
}

// TestShopAfterOrder_StockLineIsNotAPromise は、在庫で足りた行は、同じ商品でも在庫品の注文で、メールの対象にならないことを確かめます（TC-342）。
// 不変条件: SHOP-INV-86
func TestShopAfterOrder_StockLineIsNotAPromise(t *testing.T) {
	e := newMailShop(t, map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order"}, nil)
	a := e.it.A
	e.setWhenOut(a, "make", makeLead, 2)
	b := e.browser()
	b.add(a, "2")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	mustNotContain(t, e.stripe.lastCreate(t).form.Get("custom_text[submit][message]"), makeLead)
	session := e.text("SELECT stripe_session_id FROM shop_orders")
	e.completed("evt_"+session, session, http.StatusOK)
	if n := e.mails(); n != 0 {
		t.Errorf("acceptance mails = %d, want 0", n)
	}
	mustNotContain(t, b.thanks(session), makeLead)
	admin := e.session("admin")
	mustNotContain(t, e.page(admin, ordersPath), "ご注文後に")
	mustNotContain(t, e.page(admin, orderDetailPath(e.orderID(session))), "ご注文後に")
}
