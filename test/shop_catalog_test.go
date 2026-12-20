package test

// 物販がカタログに足す販売条件（価格・受注生産の印・発送までの目安）の試験（TASK-2）。
// カートに入れる操作は TASK-6 で足す（TC-5・TC-6・TC-9 のカートの部分）。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth/authtest"
)

// shopCatalog は、物販（またはカタログだけ）を登録したサーバーと、管理者のセッションです。
type shopCatalog struct {
	t      *testing.T
	run    shopRun
	cookie *http.Cookie
	csrf   string
}

func newShopCatalog(t *testing.T, withShop bool) *shopCatalog {
	t.Helper()
	run := bootShop(t, shopStart{}, withShop)
	if run.err != nil {
		t.Fatal(run.err)
	}
	cookie, _ := authtest.NewAccountSession(t, run.db, "admin")
	csrf := authtest.CSRFToken(t, run.routes, "/admin/catalog/new", cookie)
	return &shopCatalog{t: t, run: run, cookie: cookie, csrf: csrf}
}

func (e *shopCatalog) get(path string, admin bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if admin {
		req.AddCookie(e.cookie)
	}
	w := httptest.NewRecorder()
	e.run.routes.ServeHTTP(w, req)
	return w
}

func (e *shopCatalog) post(path string, values url.Values) *httptest.ResponseRecorder {
	values.Set("csrf_token", e.csrf)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "null")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(e.cookie)
	w := httptest.NewRecorder()
	e.run.routes.ServeHTTP(w, req)
	return w
}

// item は、管理画面から項目を作り、識別子を返します。publish なら公開します。
func (e *shopCatalog) item(title string, sale url.Values, publish bool) string {
	e.t.Helper()
	values := url.Values{"title": {title}, "body": {"本文"}}
	for k, v := range sale {
		values[k] = v
	}
	w := e.post("/admin/catalog", values)
	if w.Code != http.StatusSeeOther {
		e.t.Fatalf("create %s: %d %s", title, w.Code, w.Body.String())
	}
	id := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/admin/catalog/")
	if publish {
		if w := e.post("/admin/catalog/"+id+"/publish", url.Values{}); w.Code != http.StatusSeeOther {
			e.t.Fatalf("publish %s: %d", title, w.Code)
		}
	}
	return id
}

// terms は、項目の販売条件の行を読みます。行が無ければ found が偽です。
func (e *shopCatalog) terms(id string) (price any, madeToOrder int, lead string, found bool) {
	e.t.Helper()
	var p *int64
	err := e.run.db.QueryRow("SELECT price_yen, made_to_order, lead_time FROM shop_item_terms WHERE item_id=?", id).Scan(&p, &madeToOrder, &lead)
	if err != nil {
		return nil, 0, "", false
	}
	if p != nil {
		price = *p
	}
	return price, madeToOrder, lead, true
}

func (e *shopCatalog) title(id string) string {
	e.t.Helper()
	var title string
	if err := e.run.db.QueryRow("SELECT title FROM catalog_items WHERE id=?", id).Scan(&title); err != nil {
		e.t.Fatal(err)
	}
	return title
}

// tool は、カタログの MCP の道具を名前で探します。
func (e *shopCatalog) tool(name string) features.MCPTool {
	e.t.Helper()
	for _, tool := range e.run.catalog.MCPTools() {
		if tool.Name == name {
			return tool
		}
	}
	e.t.Fatalf("no tool %s", name)
	return features.MCPTool{}
}

// mcpGet は catalog_get の結果を JSON の値として返します。
func (e *shopCatalog) mcpGet(id string) map[string]any {
	e.t.Helper()
	out, err := e.tool("catalog_get").Read(context.Background(), features.AgentPrincipal{}, json.RawMessage(`{"id":`+id+`}`))
	if err != nil {
		e.t.Fatal(err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		e.t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		e.t.Fatal(err)
	}
	return v
}

const shopPriceText = "¥5,000（税込）"

// TestShopCatalog_PriceIsShownTaxIncluded は、価格を保存して公開すると、一覧のカードと詳細に税込の価格が出ることを確かめます（TC-1）。
// 不変条件: SHOP-INV-2
func TestShopCatalog_PriceIsShownTaxIncluded(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("試験の棒", url.Values{"price": {"5000"}}, true)
	e.item("価格の無い項目", url.Values{}, true)
	list := e.get("/catalog", false).Body.String()
	if n := strings.Count(list, shopPriceText); n != 1 {
		t.Errorf("list has %d prices, want 1", n)
	}
	if n := strings.Count(list, "（税込）"); n != 1 {
		t.Errorf("list has %d tax-included labels, want 1 (only the priced item)", n)
	}
	if n := strings.Count(e.get("/catalog/"+id, false).Body.String(), shopPriceText); n != 1 {
		t.Errorf("detail has %d prices, want 1", n)
	}
}

// TestShopCatalog_OnlyTaxIncludedTotalIsKept は、税抜の値を送っても、持つのは税込の総額1つだけであることを確かめます（TC-2）。
// 不変条件: SHOP-INV-2
func TestShopCatalog_OnlyTaxIncludedTotalIsKept(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("試験の棒", url.Values{"price": {"5000"}, "price_tax_excluded": {"4546"}}, true)
	if price, _, _, _ := e.terms(id); price != int64(5000) {
		t.Errorf("price = %v, want 5000", price)
	}
	if !strings.Contains(e.get("/catalog/"+id, false).Body.String(), shopPriceText) {
		t.Error("detail does not show the tax-included price")
	}
	rows, err := e.run.db.Query("SELECT name FROM pragma_table_info('shop_item_terms')")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(name, "tax") {
			t.Errorf("shop_item_terms has a tax column %s", name)
		}
	}
}

// TestShopCatalog_PriceBoundsAndEmpty は、価格の両端と空が保存できることを確かめます（TC-3）。
// 不変条件: SHOP-INV-1
func TestShopCatalog_PriceBoundsAndEmpty(t *testing.T) {
	e := newShopCatalog(t, true)
	for _, c := range []struct{ raw, shown string }{{"1", "¥1（税込）"}, {"9999999", "¥9,999,999（税込）"}} {
		id := e.item("価格 "+c.raw, url.Values{"price": {c.raw}}, true)
		if !strings.Contains(e.get("/catalog/"+id, false).Body.String(), c.shown) {
			t.Errorf("price %s is not shown as %s", c.raw, c.shown)
		}
	}
	id := e.item("価格が空", url.Values{"price": {""}}, true)
	if price, _, _, _ := e.terms(id); price != nil {
		t.Errorf("empty price saved as %v", price)
	}
	body := e.get("/catalog/"+id, false).Body.String()
	if strings.Contains(body, "（税込）") || strings.Contains(body, "カートに入れる") {
		t.Error("an item without a price shows a price or the cart button")
	}
	if _, ok := e.mcpGet(id)["price_yen"]; ok {
		t.Error("catalog_get returns a price for an item whose price is empty")
	}
}

// TestShopCatalog_InvalidPriceIsRejected は、範囲の外と形の誤りが保存されず、前の価格と前の欄のままであることを確かめます（TC-4）。
// 不変条件: SHOP-INV-1
func TestShopCatalog_InvalidPriceIsRejected(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("前の題名", url.Values{"price": {"5000"}}, false)
	const formatMessage = "カンマや「円」を付けず、半角の数字だけで入れてください（1〜9,999,999）。"
	const rangeMessage = "価格は1から9,999,999までで入れてください。"
	for _, c := range []struct{ raw, message string }{
		{"-1", formatMessage}, {"0", rangeMessage}, {"10000000", rangeMessage}, {"５０００", formatMessage},
		{"5,000", formatMessage}, {"12.5", formatMessage}, {"abc", formatMessage}, {"5000円", formatMessage},
	} {
		t.Run(c.raw, func(t *testing.T) {
			w := e.post("/admin/catalog/"+id, url.Values{"title": {"新しい題名"}, "body": {"本文"}, "price": {c.raw}})
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", w.Code)
			}
			body := w.Body.String()
			if !strings.Contains(body, c.message) {
				t.Errorf("the price field does not explain how to fix it: want %q", c.message)
			}
			if !regexp.MustCompile(`id="item-price"[^>]*aria-invalid="true"`).MatchString(body) {
				t.Error("the price field is not marked invalid")
			}
			if strings.Contains(body, "入力を確認してください。") {
				t.Error("a generic error is shown above the form")
			}
			if price, _, _, _ := e.terms(id); price != int64(5000) {
				t.Errorf("price = %v, want 5000", price)
			}
			if got := e.title(id); got != "前の題名" {
				t.Errorf("title = %q, other fields were saved", got)
			}
		})
	}
}

// TestShopCatalog_PurchaseSectionShownForSale は、公開中で価格のある項目の詳細に、価格と「カートに入れる」が出ることを確かめます（TC-5 の表示の部分）。
// 不変条件: SHOP-INV-3
func TestShopCatalog_PurchaseSectionShownForSale(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	body := e.get("/catalog/"+id, false).Body.String()
	for _, want := range []string{"¥3,000（税込）", "カートに入れる", `action="/cart/items"`} {
		if !strings.Contains(body, want) {
			t.Errorf("detail lacks %q", want)
		}
	}
}

// TestShopCatalog_NoPurchaseWhenNotForSale は、価格が空か非公開の項目には、価格も「カートに入れる」も出ないことを確かめます（TC-6 の表示の部分）。
// 不変条件: SHOP-INV-3
func TestShopCatalog_NoPurchaseWhenNotForSale(t *testing.T) {
	e := newShopCatalog(t, true)
	noPrice := e.item("価格が空の項目", url.Values{}, true)
	hidden := e.item("非公開の項目", url.Values{"price": {"3000"}}, false)
	body := e.get("/catalog/"+noPrice, false).Body.String()
	if strings.Contains(body, "（税込）") || strings.Contains(body, "カートに入れる") {
		t.Error("an item without a price shows the purchase section")
	}
	if w := e.get("/catalog/"+hidden, false); w.Code != http.StatusNotFound {
		t.Errorf("unpublished detail = %d, want 404", w.Code)
	}
	list := e.get("/catalog", false).Body.String()
	if strings.Contains(list, "（税込）") || strings.Contains(list, "非公開の項目") {
		t.Error("the list shows a price of an item that is not for sale")
	}
}

// TestShopCatalog_MCPCannotWriteSaleTerms は、MCP の書き込みの道具では物販の欄を変えられないことを確かめます（TC-7）。
// 不変条件: SHOP-INV-4
func TestShopCatalog_MCPCannotWriteSaleTerms(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"5000"}, "made_to_order": {"1"}, "lead_time": {"入金から3週間以内に発送"}}, false)
	class := shopClass(t, e, id, "長尺")
	ctx := context.Background()
	update := `{"id":` + id + `,"title":"棒","body":"本文","category_id":0,"tag_ids":[],"price_yen":1,"shipping_class":"通常","made_to_order":false,"lead_time":""}`
	if _, err := e.tool("catalog_update").Prepare(ctx, features.AgentPrincipal{}, json.RawMessage(update)); err == nil {
		t.Error("catalog_update accepted sale terms")
	}
	if _, err := e.tool("catalog_create").Prepare(ctx, features.AgentPrincipal{}, json.RawMessage(`{"title":"新しい項目","body":"本文","price_yen":100}`)); err == nil {
		t.Error("catalog_create accepted a price")
	}
	if price, mto, lead, _ := e.terms(id); price != int64(5000) || mto != 1 || lead != "入金から3週間以内に発送" {
		t.Errorf("terms changed: %v %d %q", price, mto, lead)
	}
	var classID int64
	if err := e.run.db.QueryRow("SELECT class_id FROM shop_item_terms WHERE item_id=?", id).Scan(&classID); err != nil || classID != class {
		t.Errorf("class changed: %d %v", classID, err)
	}
	if n := shopCount(t, e, "SELECT count(*) FROM catalog_items"); n != 1 {
		t.Errorf("items = %d, the create request made an item", n)
	}
}

// TestShopCatalog_MCPReadsSaleTermsAndKeepsThem は、MCP が物販の欄を読めて、物販の欄に触れない書き込みでは値が残ることを確かめます（TC-8）。
// 不変条件: SHOP-INV-4
func TestShopCatalog_MCPReadsSaleTermsAndKeepsThem(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"5000"}, "made_to_order": {"1"}, "lead_time": {"入金から3週間以内に発送"}}, false)
	shopClass(t, e, id, "長尺")
	ctx := context.Background()
	p := features.AgentPrincipal{}
	update := e.tool("catalog_update")
	plan, err := update.Prepare(ctx, p, json.RawMessage(`{"id":`+id+`,"title":"新しい棒","body":"本文","category_id":0,"tag_ids":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := update.Apply(ctx, p, plan.Canonical, plan.State); err != nil {
		t.Fatal(err)
	}
	if e.title(id) != "新しい棒" {
		t.Error("title was not updated")
	}
	if price, mto, lead, _ := e.terms(id); price != int64(5000) || mto != 1 || lead != "入金から3週間以内に発送" {
		t.Errorf("terms changed by a title-only update: %v %d %q", price, mto, lead)
	}
	got := e.mcpGet(id)
	if got["price_yen"] != float64(5000) || got["shipping_class"] != "長尺" || got["made_to_order"] != true || got["lead_time"] != "入金から3週間以内に発送" {
		t.Errorf("catalog_get = %v", got)
	}
	for key := range got {
		if strings.Contains(key, "order") && key != "made_to_order" {
			t.Errorf("catalog_get returns order information %s", key)
		}
	}
	listed, err := e.tool("catalog_list").Read(ctx, p, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(listed)
	if !strings.Contains(string(b), `"price_yen":5000`) {
		t.Errorf("catalog_list lacks the price: %s", b)
	}
	// 一覧は価格だけを足す（design.md の DD-11）。
	for _, key := range []string{`"shipping_class"`, `"made_to_order"`, `"lead_time"`} {
		if strings.Contains(string(b), key) {
			t.Errorf("catalog_list returns %s, want the price only", key)
		}
	}
	create := e.tool("catalog_create")
	plan, err = create.Prepare(ctx, p, json.RawMessage(`{"title":"作った項目","body":"本文"}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := create.Apply(ctx, p, plan.Canonical, plan.State)
	if err != nil {
		t.Fatal(err)
	}
	created := strings.TrimSpace(jsonField(t, out, "id"))
	if price, _, _, _ := e.terms(created); price != nil {
		t.Errorf("an item made by MCP has a price %v", price)
	}
	if w := e.post("/admin/catalog/"+created+"/publish", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if strings.Contains(e.get("/catalog/"+created, false).Body.String(), "カートに入れる") {
		t.Error("an item made by MCP shows the cart button")
	}
	if _, ok := e.mcpGet(created)["price_yen"]; ok {
		t.Error("catalog_get returns a price for an item without one")
	}
}

// TestShopCatalog_MadeToOrderShowsLeadTime は、受注生産の印と目安を保存すると、管理画面と詳細に出ることを確かめます（TC-9 の表示の部分）。
// 不変条件: SHOP-INV-5
func TestShopCatalog_MadeToOrderShowsLeadTime(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("項目 B", url.Values{"price": {"8000"}, "made_to_order": {"1"}, "lead_time": {"入金から3週間以内に発送"}}, true)
	edit := e.get("/admin/catalog/"+id, true).Body.String()
	if !regexp.MustCompile(`id="item-made-to-order"[^>]*checked`).MatchString(edit) {
		t.Error("the made-to-order box is not checked on the edit page")
	}
	if !strings.Contains(edit, `value="入金から3週間以内に発送"`) {
		t.Error("the lead time is not shown on the edit page")
	}
	if !strings.Contains(e.get("/catalog/"+id, false).Body.String(), "受注生産: 入金から3週間以内に発送") {
		t.Error("the detail does not show the lead time")
	}
}

// TestShopCatalog_MadeToOrderNeedsLeadTime は、受注生産の印があって目安が空なら保存しないことを確かめます（TC-10）。
// 不変条件: SHOP-INV-5
func TestShopCatalog_MadeToOrderNeedsLeadTime(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("前の題名", url.Values{"price": {"5000"}}, false)
	for _, lead := range []string{"", "　 "} {
		w := e.post("/admin/catalog/"+id, url.Values{"title": {"新しい題名"}, "body": {"本文"}, "price": {"6000"}, "made_to_order": {"1"}, "lead_time": {lead}})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("lead %q: status = %d, want 400", lead, w.Code)
		}
		body := w.Body.String()
		if !strings.Contains(body, "受注生産の商品は、発送までの目安を入れてください。") {
			t.Errorf("lead %q: the lead time field does not ask for a value", lead)
		}
		if !regexp.MustCompile(`id="item-lead-time"[^>]*aria-invalid="true"`).MatchString(body) {
			t.Errorf("lead %q: the lead time field is not marked invalid", lead)
		}
		if price, mto, _, _ := e.terms(id); price != int64(5000) || mto != 0 {
			t.Errorf("lead %q: terms changed: %v %d", lead, price, mto)
		}
		if e.title(id) != "前の題名" {
			t.Errorf("lead %q: other fields were saved", lead)
		}
	}
}

// TestShopCatalog_CatalogWithoutShopHasNoSaleFields は、物販を有効にしていないサイトでは足した欄が出ないことを確かめます（TC-11）。
func TestShopCatalog_CatalogWithoutShopHasNoSaleFields(t *testing.T) {
	e := newShopCatalog(t, false)
	if strings.Contains(e.get("/admin/catalog/new", true).Body.String(), "item-price") {
		t.Error("the catalog form shows the price field without the shop")
	}
	id := e.item("項目", url.Values{"price": {"5000"}, "made_to_order": {"1"}}, true)
	if body := e.get("/catalog/"+id, false).Body.String(); strings.Contains(body, "（税込）") || strings.Contains(body, "カートに入れる") {
		t.Error("the detail shows sale terms without the shop")
	}
	for _, key := range []string{"price_yen", "shipping_class", "made_to_order", "lead_time"} {
		if _, ok := e.mcpGet(id)[key]; ok {
			t.Errorf("catalog_get returns %s without the shop", key)
		}
	}
}

// TestShopCatalog_ItemAndTermsSaveTogether は、項目と販売条件を同じ保存で書き、販売条件の書き込みが失敗すると、項目の変更も残らないことを確かめます（TC-206、CATALOG-INV-4）。
// 失敗は、販売条件の表への書き込みを拒む一時のトリガーで差し込む（製品のコードに試験の分岐を置かない）。
func TestShopCatalog_ItemAndTermsSaveTogether(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("前の題名", url.Values{"price": {"5000"}}, false)
	for _, trigger := range []string{
		"CREATE TRIGGER shop_test_fail_insert BEFORE INSERT ON shop_item_terms BEGIN SELECT RAISE(ABORT, 'injected'); END",
		"CREATE TRIGGER shop_test_fail_update BEFORE UPDATE ON shop_item_terms BEGIN SELECT RAISE(ABORT, 'injected'); END",
	} {
		if _, err := e.run.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
	}
	w := e.post("/admin/catalog/"+id, url.Values{"title": {"新しい題名"}, "body": {"本文"}, "price": {"6000"}})
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want the common failure (500)", w.Code)
	}
	if e.title(id) != "前の題名" {
		t.Error("the title was saved although the sale terms failed")
	}
	if price, _, _, _ := e.terms(id); price != int64(5000) {
		t.Errorf("price = %v, want 5000", price)
	}
}

// shopClass は、送料区分を作って項目に結びます（区分を選ぶ画面は TASK-4）。
func shopClass(t *testing.T, e *shopCatalog, itemID, name string) int64 {
	t.Helper()
	res, err := e.run.db.Exec("INSERT INTO shop_classes (name, is_default) VALUES (?, 0)", name)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := e.run.db.Exec("UPDATE shop_item_terms SET class_id=? WHERE item_id=?", id, itemID); err != nil {
		t.Fatal(err)
	}
	return id
}

func shopCount(t *testing.T, e *shopCatalog, query string) int {
	t.Helper()
	var n int
	if err := e.run.db.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func jsonField(t *testing.T, v any, key string) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return string(m[key])
}
