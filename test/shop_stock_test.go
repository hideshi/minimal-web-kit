package test

// 在庫の管理のうち、在庫数を持つ所の試験（TASK-23。TC-280〜TC-289）。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"minimal-web-kit/features"
)

const (
	stockRangeText   = "在庫数は、0〜9999の半角数字で入れてください。"
	stockMTOText     = "受注生産の商品には、在庫数を入れられません。空にするか、「受注生産」の印を外してください。"
	stockChangedText = "画面を開いた後に、在庫数が%sに変わりました。今の数を確かめて、入れ直してください。"
)

// onHand は、保存した在庫数です。数えない商品は nil です。
func (e *shopCatalog) onHand(id string) any {
	e.t.Helper()
	var n sql.NullInt64
	if err := e.run.db.QueryRow("SELECT on_hand FROM shop_item_terms WHERE item_id=?", id).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	if !n.Valid {
		return nil
	}
	return n.Int64
}

// setOnHand は、編集画面の外（発送など）で在庫数が変わったことにします。
func (e *shopCatalog) setOnHand(id string, n any) {
	e.t.Helper()
	if _, err := e.run.db.Exec("UPDATE shop_item_terms SET on_hand=? WHERE item_id=?", n, id); err != nil {
		e.t.Fatal(err)
	}
}

// editForm は、編集画面を開いたときの、フォームの値です（隠した値を含む）。
func (e *shopCatalog) editForm(id string) url.Values {
	e.t.Helper()
	w := e.get("/admin/catalog/"+id, true)
	if w.Code != http.StatusOK {
		e.t.Fatalf("edit page: %d", w.Code)
	}
	return formValues(e.t, w.Body.String())
}

func formValues(t *testing.T, body string) url.Values {
	t.Helper()
	values := url.Values{"title": {inputValue(t, body, "title")}, "body": {"本文"}}
	for _, name := range []string{"price", "lead_time", "max_quantity", "on_hand", "on_hand_shown"} {
		values.Set(name, inputValue(t, body, name))
	}
	return values
}

// inputValue は、name の input の value です。input が無ければ試験を落とします。
func inputValue(t *testing.T, body, name string) string {
	t.Helper()
	for _, tag := range strings.Split(body, "<input")[1:] {
		tag = tag[:strings.Index(tag, ">")]
		if !strings.Contains(tag, `name="`+name+`"`) {
			continue
		}
		_, v, ok := strings.Cut(tag, `value="`)
		if !ok {
			return ""
		}
		return v[:strings.Index(v, `"`)]
	}
	t.Fatalf("no input %s", name)
	return ""
}

// stockOrder は、注文を1つ、行を1つ付けて直接入れます。
func (e *shopCatalog) stockOrder(status, itemID string, quantity, madeToOrder int) int64 {
	e.t.Helper()
	var n int
	if err := e.run.db.QueryRow("SELECT COUNT(*) FROM shop_orders").Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	res, err := e.run.db.Exec(`INSERT INTO shop_orders (number, status, method_name, needs_address, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, updated_at)
		VALUES (?, ?, '宅配便', 1, 1000, 0, 1000, ?, 1, 0, 1, 1)`, fmt.Sprintf("ORD-STOCK%03d", n), status, fmt.Sprintf("cs_stock_%d", n))
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := e.run.db.Exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 1, ?, '棒', 1000, ?, ?, '')`, id, itemID, quantity, madeToOrder); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// TestShopStock_AdminSavesBoundsAndEmpty は、在庫数の両端と空を保存でき、ほかの条件が残ることを確かめます（TC-280）。
// 不変条件: SHOP-INV-73
// ユースケース: UC-SHOP-3
func TestShopStock_AdminSavesBoundsAndEmpty(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "max_quantity": {"4"}, "on_hand": {"7"}}, false)
	if got := e.onHand(id); got != int64(7) {
		t.Fatalf("on_hand of a new item = %v, want 7", got)
	}
	for _, c := range []struct {
		in   string
		want any
	}{{"0", int64(0)}, {"5", int64(5)}, {"9999", int64(9999)}, {" 12 ", int64(12)}, {"", nil}} {
		v := e.editForm(id)
		v.Set("on_hand", c.in)
		if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
			t.Fatalf("save %q: %d", c.in, w.Code)
		}
		if got := e.onHand(id); got != c.want {
			t.Errorf("save %q: on_hand = %v, want %v", c.in, got, c.want)
		}
		if got := e.editForm(id).Get("on_hand"); got != strings.TrimSpace(c.in) {
			t.Errorf("save %q: the field shows %q", c.in, got)
		}
		if price, _, _, _ := e.terms(id); price != int64(3000) || e.maxQuantity(id) != int64(4) {
			t.Errorf("save %q changed other terms: %v %v", c.in, price, e.maxQuantity(id))
		}
	}
}

// TestShopStock_AdminRejectsInvalid は、範囲の外と数字でない値で、何も保存しないことを確かめます（TC-281）。
// 不変条件: SHOP-INV-73
func TestShopStock_AdminRejectsInvalid(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	for _, in := range []string{"-1", "10000", "５", "1.5", "abc", "+3"} {
		v := e.editForm(id)
		v.Set("on_hand", in)
		v.Set("title", "変えた題名")
		w := e.post("/admin/catalog/"+id, v)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%q: %d, want 400", in, w.Code)
		}
		if n := strings.Count(w.Body.String(), stockRangeText); n != 1 {
			t.Errorf("%q: message %d times, want 1", in, n)
		}
		if got := e.onHand(id); got != int64(5) || e.title(id) != "棒" {
			t.Errorf("%q: saved %v %q", in, got, e.title(id))
		}
	}
}

// TestShopStock_DatabaseRange は、DB が在庫数と、減らした数の違反の値を拒むことを確かめます（TC-282）。
// 不変条件: SHOP-INV-73、SHOP-INV-74
func TestShopStock_DatabaseRange(t *testing.T) {
	e := newShopCatalog(t, true)
	stock := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	mto := e.item("盾", url.Values{"price": {"3000"}, "made_to_order": {"1"}, "lead_time": {"3週間以内"}}, false)
	order := e.stockOrder("shipped", stock, 2, 0)
	e.checkStockConstraints(stock, mto, order)
	if e.onHand(stock) != int64(5) || e.onHand(mto) != nil {
		t.Errorf("on_hand = %v, %v", e.onHand(stock), e.onHand(mto))
	}
}

// checkStockConstraints は、在庫数と減らした数の列に、違反の値が書けず、正しい値が書けることを確かめます。order は数量2の注文です。
func (e *shopCatalog) checkStockConstraints(stock, mto string, order int64) {
	t := e.t
	t.Helper()
	const setOnHand, setTaken = "UPDATE shop_item_terms SET on_hand=? WHERE item_id=?", "UPDATE shop_order_lines SET stock_taken=? WHERE order_id=?"
	for _, c := range []struct {
		query string
		value any
		row   any
		ok    bool
	}{
		{setOnHand, -1, stock, false}, {setOnHand, 10000, stock, false}, {setOnHand, 1.5, stock, false}, {setOnHand, "abc", stock, false}, {setOnHand, 3, mto, false},
		{setOnHand, 0, stock, true}, {setOnHand, 9999, stock, true}, {setOnHand, nil, stock, true}, {setOnHand, 5, stock, true},
		{setTaken, -1, order, false}, {setTaken, 3, order, false}, {setTaken, 1.5, order, false}, {setTaken, nil, order, false}, {setTaken, 2, order, true}, {setTaken, 0, order, true},
	} {
		_, err := e.run.db.Exec(c.query, c.value, c.row)
		if c.ok && err != nil {
			t.Errorf("%s %v: %v", c.query, c.value, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "constraint failed")) {
			t.Errorf("%s %v: err = %v, want a constraint failure", c.query, c.value, err)
		}
	}
}

// TestShopStock_MadeToOrderHasNoStock は、受注生産の商品に在庫数を入れられないことを確かめます（TC-283、TC-325）。
// 不変条件: SHOP-INV-74
func TestShopStock_MadeToOrderHasNoStock(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"3"}}, false)
	v := e.editForm(id)
	v.Set("made_to_order", "1")
	v.Set("lead_time", "3週間以内")
	w := e.post("/admin/catalog/"+id, v)
	if w.Code != http.StatusBadRequest || strings.Count(w.Body.String(), stockMTOText) != 1 {
		t.Fatalf("made to order with stock: %d", w.Code)
	}
	if _, mto, _, _ := e.terms(id); mto != 0 || e.onHand(id) != int64(3) {
		t.Errorf("saved: %d %v", mto, e.onHand(id))
	}
	v.Set("on_hand", "")
	if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
		t.Fatalf("made to order without stock: %d", w.Code)
	}
	if _, mto, _, _ := e.terms(id); mto != 1 || e.onHand(id) != nil {
		t.Errorf("not saved: %d %v", mto, e.onHand(id))
	}
	// 印を外すのと一緒に、在庫数を入れられる
	v = e.editForm(id)
	v.Set("on_hand", "3")
	if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
		t.Fatalf("back to a stocked item: %d", w.Code)
	}
	if _, mto, _, _ := e.terms(id); mto != 0 || e.onHand(id) != int64(3) {
		t.Errorf("not saved: %d %v", mto, e.onHand(id))
	}
}

// TestShopStock_UntouchedFieldKeepsCurrent は、在庫数を直さない保存が、開いた後に変わった数を残すことを確かめます（TC-284）。
// 不変条件: SHOP-INV-81
func TestShopStock_UntouchedFieldKeepsCurrent(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	v := e.editForm(id)
	e.setOnHand(id, 4)
	v.Set("title", "新しい棒")
	if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
		t.Fatalf("save: %d", w.Code)
	}
	if e.onHand(id) != int64(4) || e.title(id) != "新しい棒" {
		t.Errorf("on_hand = %v, title = %q", e.onHand(id), e.title(id))
	}
	// 在庫数の欄の無い送信（欄が増える前に開いた画面）も、今の数を残す
	v.Del("on_hand")
	v.Del("on_hand_shown")
	if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
		t.Fatalf("save without the field: %d", w.Code)
	}
	if e.onHand(id) != int64(4) {
		t.Errorf("on_hand = %v, want 4", e.onHand(id))
	}
}

// TestShopStock_ChangedMeanwhileIsRejected は、開いた後に変わった数を上書きしないことを確かめます（TC-285）。
// 不変条件: SHOP-INV-81
func TestShopStock_ChangedMeanwhileIsRejected(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	v := e.editForm(id)
	e.setOnHand(id, 4)
	v.Set("title", "新しい棒")
	v.Set("price", "4000")
	v.Set("on_hand", "8")
	w := e.post("/admin/catalog/"+id, v)
	body := w.Body.String()
	if w.Code != http.StatusBadRequest || strings.Count(body, fmt.Sprintf(stockChangedText, "4")) != 1 {
		t.Fatalf("changed meanwhile: %d", w.Code)
	}
	if got := inputValue(t, body, "on_hand"); got != "4" {
		t.Errorf("the field shows %q, want 4", got)
	}
	if inputValue(t, body, "title") != "新しい棒" || inputValue(t, body, "price") != "4000" {
		t.Error("the other inputs were lost")
	}
	if price, _, _, _ := e.terms(id); e.onHand(id) != int64(4) || e.title(id) != "棒" || price != int64(3000) {
		t.Errorf("saved: %v %q %v", e.onHand(id), e.title(id), price)
	}
	v = formValues(t, body)
	v.Set("on_hand", "8")
	if w := e.post("/admin/catalog/"+id, v); w.Code != http.StatusSeeOther {
		t.Fatalf("second save: %d", w.Code)
	}
	if e.onHand(id) != int64(8) {
		t.Errorf("on_hand = %v, want 8", e.onHand(id))
	}

	// 開いた後に数え始めた商品を、受注生産にしようとした
	free := e.item("盾", url.Values{"price": {"3000"}}, false)
	v = e.editForm(free)
	e.setOnHand(free, 3)
	v.Set("made_to_order", "1")
	v.Set("lead_time", "3週間以内")
	w = e.post("/admin/catalog/"+free, v)
	if w.Code != http.StatusBadRequest || strings.Count(w.Body.String(), fmt.Sprintf(stockChangedText, "3")) != 1 {
		t.Fatalf("made to order over a new count: %d", w.Code)
	}
	if _, mto, _, _ := e.terms(free); mto != 0 || e.onHand(free) != int64(3) {
		t.Errorf("saved: %d %v", mto, e.onHand(free))
	}

	// 開いた後に、数えるのをやめていた
	v = e.editForm(id)
	e.setOnHand(id, nil)
	v.Set("on_hand", "9")
	w = e.post("/admin/catalog/"+id, v)
	if w.Code != http.StatusBadRequest || strings.Count(w.Body.String(), fmt.Sprintf(stockChangedText, "空")) != 1 || e.onHand(id) != nil {
		t.Errorf("uncounted meanwhile: %d %v", w.Code, e.onHand(id))
	}
}

// TestShopStock_ChangeIsNoticedAfterAnotherError は、ほかの欄の誤りを挟んでも、食い違いに気づけることを確かめます（TC-286）。
// 不変条件: SHOP-INV-81
func TestShopStock_ChangeIsNoticedAfterAnotherError(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	v := e.editForm(id)
	e.setOnHand(id, 4)
	v.Set("price", "0")
	v.Set("on_hand", "8")
	w := e.post("/admin/catalog/"+id, v)
	if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "画面を開いた後に") {
		t.Fatalf("invalid price: %d", w.Code)
	}
	v = formValues(t, w.Body.String())
	if v.Get("on_hand") != "8" {
		t.Errorf("the input was lost: %q", v.Get("on_hand"))
	}
	v.Set("price", "3000")
	w = e.post("/admin/catalog/"+id, v)
	if w.Code != http.StatusBadRequest || strings.Count(w.Body.String(), fmt.Sprintf(stockChangedText, "4")) != 1 || e.onHand(id) != int64(4) {
		t.Errorf("second save: %d %v", w.Code, e.onHand(id))
	}
}

// TestShopStock_EditPageShowsNumbers は、編集画面の説明に、今の売約済み・決済中・売れる数が出ることを確かめます（TC-320 の編集画面の部分）。
// 不変条件: SHOP-INV-76
func TestShopStock_EditPageShowsNumbers(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"9"}}, false)
	free := e.item("盾", url.Values{"price": {"3000"}}, false)
	for i, status := range []string{"pending", "paid", "making", "shipped", "handed_over", "cancelled"} {
		e.stockOrder(status, id, i+1, 0)
	}
	e.stockOrder("paid", id, 7, 1) // 受注生産として売れた行は数えない
	const text = "今は、売約済み5点、決済中1点、売れる数3点です。"
	if n := strings.Count(e.get("/admin/catalog/"+id, true).Body.String(), text); n != 1 {
		t.Errorf("numbers shown %d times, want 1", n)
	}
	for _, path := range []string{"/admin/catalog/" + free, "/admin/catalog/new"} {
		body := e.get(path, true).Body.String()
		if strings.Contains(body, "今は、売約済み") || strings.Count(body, "空にすると在庫を数えません。") != 1 {
			t.Errorf("%s: wrong hint", path)
		}
	}
}

// TestShopStock_MCPReadsButCannotWrite は、MCP が在庫を読めて、変えられないことを確かめます（TC-287）。
// 不変条件: SHOP-INV-4、SHOP-INV-73
func TestShopStock_MCPReadsButCannotWrite(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	free := e.item("盾", url.Values{"price": {"3000"}}, false)
	short := e.item("槍", url.Values{"price": {"3000"}, "on_hand": {"1"}}, false)
	e.stockOrder("paid", id, 2, 0)
	e.stockOrder("making", short, 2, 0)
	if got := e.mcpGet(id); got["on_hand"] != float64(5) || got["sellable"] != float64(3) {
		t.Errorf("catalog_get = %v", got)
	}
	if got := e.mcpGet(short); got["on_hand"] != float64(1) || got["sellable"] != float64(-1) {
		t.Errorf("catalog_get of a short item = %v", got)
	}
	if got := e.mcpGet(free); got["on_hand"] != nil || got["sellable"] != nil {
		t.Errorf("catalog_get of an uncounted item = %v", got)
	}
	for key := range e.mcpGet(id) {
		if strings.Contains(key, "sold") || strings.Contains(key, "held") || (strings.Contains(key, "order") && key != "made_to_order") {
			t.Errorf("catalog_get returns %s", key)
		}
	}
	ctx, p := context.Background(), features.AgentPrincipal{}
	listed, err := e.tool("catalog_list").Read(ctx, p, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(listed); strings.Contains(string(b), "on_hand") || strings.Contains(string(b), "sellable") {
		t.Errorf("catalog_list returns the stock: %s", b)
	}
	update := e.tool("catalog_update")
	plan, err := update.Prepare(ctx, p, json.RawMessage(`{"id":`+id+`,"title":"新しい棒","body":"本文","category_id":0,"tag_ids":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := update.Apply(ctx, p, plan.Canonical, plan.State); err != nil {
		t.Fatal(err)
	}
	if e.title(id) != "新しい棒" || e.onHand(id) != int64(5) {
		t.Errorf("after a title-only update: %q %v", e.title(id), e.onHand(id))
	}
	if _, err := update.Prepare(ctx, p, json.RawMessage(`{"id":`+id+`,"title":"新しい棒","body":"本文","category_id":0,"tag_ids":[],"on_hand":1}`)); err == nil {
		t.Error("catalog_update accepted on_hand")
	}
	if e.onHand(id) != int64(5) {
		t.Errorf("on_hand = %v, want 5", e.onHand(id))
	}
}

// TestShopStock_MigrationKeepsRows は、列の無い前の版の DB に列だけを足し、今ある行を残すことを確かめます（TC-288）。
func TestShopStock_MigrationKeepsRows(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "max_quantity": {"4"}}, false)
	mto := e.item("盾", url.Values{"price": {"3000"}, "made_to_order": {"1"}, "lead_time": {"3週間以内"}}, false)
	order := e.stockOrder("shipped", id, 2, 0)
	e.stockOrder("paid", id, 1, 0)
	for _, q := range []string{"ALTER TABLE shop_item_terms DROP COLUMN when_out", "ALTER TABLE shop_item_terms DROP COLUMN on_hand", "ALTER TABLE shop_order_lines DROP COLUMN stock_taken"} {
		if _, err := e.run.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := e.run.shop.Init(e.run.db); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
	if price, mto, lead, _ := e.terms(id); price != int64(3000) || mto != 0 || lead != "" || e.maxQuantity(id) != int64(4) || e.onHand(id) != nil {
		t.Errorf("terms changed: %v %d %q %v %v", price, mto, lead, e.maxQuantity(id), e.onHand(id))
	}
	if n := shopCount(t, e, "SELECT COUNT(*) FROM shop_order_lines WHERE stock_taken = 0 AND name = '棒' AND unit_price_yen = 1000"); n != 2 {
		t.Errorf("order lines = %d, want 2", n)
	}
	// 後から足した列にも、表の定義と同じ制約がある
	e.checkStockConstraints(id, mto, order)
}

// TestShopStock_CatalogWithoutShop は、物販の無いサイトのカタログの画面に、在庫の欄も隠した値も出ないことを確かめます（TC-289）。
func TestShopStock_CatalogWithoutShop(t *testing.T) {
	e := newShopCatalog(t, false)
	id := e.item("棒", url.Values{}, false)
	for _, path := range []string{"/admin/catalog/new", "/admin/catalog/" + id} {
		if body := e.get(path, true).Body.String(); strings.Contains(body, "on_hand") || strings.Contains(body, "在庫数") {
			t.Errorf("%s shows the stock", path)
		}
	}
	if w := e.post("/admin/catalog/"+id, url.Values{"title": {"新しい棒"}, "body": {"本文"}}); w.Code != http.StatusSeeOther || e.title(id) != "新しい棒" {
		t.Errorf("save: %d %q", w.Code, e.title(id))
	}
}
