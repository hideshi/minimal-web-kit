package test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// 在庫の一覧（docs/plans/shop-stock の TASK-27。TC-320〜TC-323、TC-328、TC-340、TC-343）の試験です。

const (
	stockPath      = "/admin/shop/stock"
	stockShortHead = "在庫数が足りない商品があります。数え直すか、作り足してください。"
	stockNoneText  = "在庫を数えている商品はまだありません。"
	uncountedHead  = "<h2>在庫を数えていない商品</h2>"
)

// stockList は、在庫の一覧の画面の中身です。Rows は表の行（商品、在庫数、売約済み、決済中、売れる数を「|」でつないだもの）、
// Short は注意書きの商品、Uncounted は数えていない商品です。
type stockList struct {
	Body                   string
	Rows, Short, Uncounted []string
}

func (e *shopCatalog) stockList() stockList {
	e.t.Helper()
	w := e.get(stockPath, true)
	if w.Code != http.StatusOK {
		e.t.Fatalf("GET %s = %d", stockPath, w.Code)
	}
	out := stockList{Body: w.Body.String()}
	text := func(n *node) string { return strings.Join(strings.Fields(n.textContent()), " ") }
	parseHTML(e.t, out.Body).walk(func(n *node) {
		switch {
		case n.name == "tr" && len(n.find("td")) > 0:
			var cells []string
			for _, td := range n.find("td") {
				cells = append(cells, text(td))
			}
			out.Rows = append(out.Rows, strings.Join(cells, "|"))
		case n.name == "li" && n.inside("main") != nil:
			if box := n.inside("div"); box != nil && box.has("alert-warning") {
				name := text(n.find("a")[0]) // textContent は、自分の文字を子より先に返す
				out.Short = append(out.Short, name+strings.TrimSuffix(text(n), name))
			} else {
				out.Uncounted = append(out.Uncounted, text(n))
			}
		}
	})
	return out
}

func (e *shopCatalog) wantRows(got []string, want ...string) {
	e.t.Helper()
	if !slices.Equal(got, want) {
		e.t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestShopStockList_CountsByOrderStatus は、在庫の一覧の数が注文の状態ごとに合い、編集画面の説明と同じで、
// 商品名から編集画面へ移れることを確かめます（TC-320）。
// 不変条件: SHOP-INV-76
// ユースケース: UC-SHOP-7
func TestShopStockList_CountsByOrderStatus(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"9"}}, true)
	for i, status := range []string{"pending", "paid", "making", "shipped", "handed_over", "cancelled"} {
		e.stockOrder(status, id, i+1, 0)
	}
	e.stockOrder("paid", id, 7, 1)
	list := e.stockList()
	e.wantRows(list.Rows, "棒|9|5|1|3")
	mustContain(t, list.Body, `<a href="/admin/catalog/`+id+`#item-on-hand">棒</a>`, "<h1>在庫の一覧</h1>",
		"売れる数は、在庫数から、売約済み（支払い済みで、まだ渡していない数）と決済中（お客さまが支払いの途中の数）を引いた数です。")
	mustNotContain(t, list.Body, stockShortHead, uncountedHead, "ORD-STOCK")
	mustContain(t, e.get("/admin/catalog/"+id, true).Body.String(), "今は、売約済み5点、決済中1点、売れる数3点です。")
}

// TestShopStockList_OrderAndUncounted は、売れる数の少ない順（同じなら新しい順）に並ぶこと、数えていない商品には売っている在庫品だけが出ること、
// 商品が無いときの文、開くだけでは何も変わらないことを確かめます（TC-321）。
// 不変条件: SHOP-INV-76
func TestShopStockList_OrderAndUncounted(t *testing.T) {
	e := newShopCatalog(t, true)
	empty := e.stockList()
	mustContain(t, empty.Body, stockNoneText, `<a href="/admin/catalog">カタログの管理</a>`)
	mustNotContain(t, empty.Body, "<table", uncountedHead)

	free := e.item("盾", url.Values{"price": {"3000"}}, true)
	e.item("受注の剣", url.Values{"price": {"3000"}, "made_to_order": {"1"}, "lead_time": {"3週間以内に発送"}}, true)
	e.item("見本", url.Values{}, true)
	list := e.stockList()
	mustContain(t, list.Body, stockNoneText, uncountedHead, "在庫数を入れると、売り切れたときに自動で止まります。", `<a href="/admin/catalog/`+free+`#item-on-hand">盾</a>`, "<p>受注生産の商品は、在庫を数えないので、ここには出ません。</p>")
	e.wantRows(list.Uncounted, "盾")

	sale := func(n string) url.Values { return url.Values{"price": {"3000"}, "on_hand": {n}} }
	e.item("残り3", sale("3"), true)
	e.item("古い0", sale("0"), true)
	e.item("新しい0", sale("0"), false)
	short := e.item("不足", sale("1"), true)
	e.stockOrder("paid", short, 2, 0)
	e.item("売っていない", url.Values{"on_hand": {"5"}}, true)
	e.item("下書きの鍋", url.Values{"price": {"3000"}}, false)
	before := e.text(`SELECT group_concat(item_id || ':' || COALESCE(on_hand, '-') || ':' || updated_at) FROM shop_item_terms JOIN catalog_items ON id = item_id`)
	list = e.stockList()
	e.wantRows(list.Rows, "不足|1|2|0|1点不足", "新しい0下書き|0|0|0|0（売り切れ）", "古い0|0|0|0|0（売り切れ）", "残り3|3|0|0|3", "売っていない価格なし|5|0|0|5")
	e.wantRows(list.Uncounted, "下書きの鍋下書き", "盾")
	mustNotContain(t, list.Body, stockNoneText)
	if after := e.text(`SELECT group_concat(item_id || ':' || COALESCE(on_hand, '-') || ':' || updated_at) FROM shop_item_terms JOIN catalog_items ON id = item_id`); after != before {
		t.Errorf("opening the list changed %q to %q", before, after)
	}
}

// TestShopStockList_ShortIsWarned は、足りない商品を注意書きと行で知らせ、足りていれば知らせないことを確かめます（TC-322、TC-328）。
// 不変条件: SHOP-INV-83
func TestShopStockList_ShortIsWarned(t *testing.T) {
	e := newShopCatalog(t, true)
	one := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"3"}}, true)
	two := e.item("盾", url.Values{"price": {"3000"}, "on_hand": {"3"}}, true)
	free := e.item("鍋", url.Values{"price": {"3000"}}, true)
	e.stockOrder("paid", free, 5, 0)
	e.stockOrder("paid", one, 3, 0)
	e.stockOrder("making", two, 3, 0)
	fine := e.stockList()
	mustNotContain(t, fine.Body, stockShortHead, "不足", "alert-warning")
	e.wantRows(fine.Uncounted, "鍋")

	e.stockOrder("pending", one, 1, 0)
	e.stockOrder("pending", two, 2, 0)
	list := e.stockList()
	mustContain(t, list.Body, stockShortHead, "<strong>1点不足</strong>", "<strong>2点不足</strong>")
	mustNotContain(t, list.Body, `<a href="/admin/catalog/1">`, `<a href="/admin/catalog/2">`)
	mustCount(t, list.Body, `#item-on-hand">棒</a>`, 2) // 注意書きと表
	e.wantRows(list.Short, "盾: 2点不足", "棒: 1点不足")
	e.wantRows(list.Rows, "盾|3|3|2|2点不足", "棒|3|3|1|1点不足")
}

// TestShopStockList_Roles は、サイトを管理する役割だけが開けて、ナビにも開ける人にだけ出ることを確かめます（TC-323）。
func TestShopStockList_Roles(t *testing.T) {
	const link = `href="/admin/shop/stock"`
	e := newShopCatalog(t, true)
	e.item("内緒の棒", url.Values{"price": {"3000"}, "on_hand": {"9"}}, false)
	if w := e.getAs(shopAdmin{}, stockPath); w.Code != http.StatusSeeOther {
		t.Errorf("anonymous = %d, want 303", w.Code)
	}
	user := e.session("user")
	w := e.getAs(user, stockPath)
	if w.Code != http.StatusForbidden {
		t.Errorf("user = %d, want 403", w.Code)
	}
	mustNotContain(t, w.Body.String()+e.getAs(user, "/admin/passkeys").Body.String(), "内緒の棒", link)
	for _, role := range []string{"admin", "site_admin"} {
		w := e.getAs(e.session(role), stockPath)
		if w.Code != http.StatusOK {
			t.Errorf("%s = %d, want 200", role, w.Code)
		}
		mustContain(t, w.Body.String(), "内緒の棒", `<a href="/admin/shop/stock" aria-current="page">在庫の一覧</a>`)
	}
}

// TestShopStockList_AfterOrder は、在庫がなくなった後も注文を受ける商品では、足りない分を「あと何点作る・取り寄せる」と出し、
// 不足の注意書きには入れないこと、同じ時でも売り切れにする商品の不足は知らせることを確かめます（TC-340、TC-343）。
// 不変条件: SHOP-INV-83、SHOP-INV-86
func TestShopStockList_AfterOrder(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	sale := func(when string) url.Values {
		return url.Values{"price": {"3000"}, "on_hand": {"0"}, "when_out": {when}, "lead_time": {"3週間以内に発送"}}
	}
	e.item("作る0", sale("make"), true)
	e.item("寄せる0", sale("order"), true)
	order := e.item("寄せる", sale("order"), true)
	e.stocked(orderSeed{number: "T-ORDER"}, order, 1)
	made := e.item("作る", sale("make"), true)
	e.stocked(orderSeed{number: "T-TWO"}, made, 2)
	one := e.stocked(orderSeed{number: "T-ONE"}, made, 1)
	list := e.stockList()
	e.wantRows(list.Rows, "作る|0|3|0|あと3点作る", "寄せる|0|1|0|あと1点取り寄せる", "寄せる0|0|0|0|0（ご注文後にお取り寄せ）", "作る0|0|0|0|0（ご注文後に製作）")
	mustNotContain(t, list.Body, stockShortHead, "不足", "売り切れ）")
	mustContain(t, list.Body, "<strong>あと3点作る</strong>")

	e.savedEdit(admin, one, move("paid", "shipped", ""))
	if got := e.stockList().Rows[0]; got != "作る|0|2|0|あと2点作る" {
		t.Errorf("after shipping: %s", got)
	}

	stop := e.item("止める", url.Values{"price": {"3000"}, "on_hand": {"0"}}, true)
	e.stocked(orderSeed{number: "T-STOP"}, stop, 1)
	list = e.stockList()
	mustContain(t, list.Body, stockShortHead)
	e.wantRows(list.Short, "止める: 1点不足")
}

// TestShopStockList_EscapesNames は、商品名を文字として出すことを確かめます。
func TestShopStockList_EscapesNames(t *testing.T) {
	e := newShopCatalog(t, true)
	for i, sale := range []url.Values{{"price": {"3000"}, "on_hand": {"0"}}, {"price": {"3000"}}} {
		id := e.item(fmt.Sprintf("<b>棒%d</b>", i), sale, true)
		e.stockOrder("paid", id, 1, 0)
	}
	body := e.stockList().Body
	if strings.Contains(body, "<b>棒") || strings.Count(body, "&lt;b&gt;棒") != 3 {
		t.Errorf("names are not escaped:\n%s", body)
	}
}
