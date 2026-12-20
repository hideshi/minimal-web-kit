package test

// 1回の注文の上限を商品ごとに決める試験（TASK-21。Q-44）。
// 上限を決めていない商品（3）の試験は shop_cart_test.go の TC-12〜TC-15。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"minimal-web-kit/features"
)

// maxQuantity は、項目の上限の列を読みます。空なら nil です。
func (e *shopCatalog) maxQuantity(id string) any {
	e.t.Helper()
	var m *int64
	if err := e.run.db.QueryRow("SELECT max_quantity FROM shop_item_terms WHERE item_id=?", id).Scan(&m); err != nil {
		e.t.Fatal(err)
	}
	if m == nil {
		return nil
	}
	return *m
}

// setMaxQuantity は、管理画面から項目の上限を変えます（価格は 3000 のまま）。
func (e *shopCatalog) setMaxQuantity(id, max string) {
	e.t.Helper()
	if w := e.post("/admin/catalog/"+id, url.Values{"title": {e.title(id)}, "body": {"本文"}, "price": {"3000"}, "max_quantity": {max}}); w.Code != http.StatusSeeOther {
		e.t.Fatalf("set max: %d %s", w.Code, w.Body.String())
	}
}

// optionValues は、id の select の選択肢の値を、並びのまま返します。
func optionValues(t *testing.T, body, id string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<select[^>]*id="` + regexp.QuoteMeta(id) + `"[^>]*>(.*?)</select>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no select %s", id)
	}
	var out []string
	for _, o := range regexp.MustCompile(`<option value="([^"]*)"`).FindAllStringSubmatch(m[1], -1) {
		out = append(out, o[1])
	}
	return out
}

func sameValues(got []string, want ...string) bool {
	return strings.Join(got, ",") == strings.Join(want, ",")
}

// TestShopLimit_ItemLimitFiveAccepted は、上限 5 の商品は詳細で 1〜5 を選べ、5 つまで入ることを確かめます（TC-216）。
// 不変条件: SHOP-INV-6
func TestShopLimit_ItemLimitFiveAccepted(t *testing.T) {
	e := newShopCatalog(t, true)
	b5 := e.item("項目 B", url.Values{"price": {"3000"}, "max_quantity": {"5"}}, true)
	if got := optionValues(t, e.get("/catalog/"+b5, false).Body.String(), "cart-qty"); !sameValues(got, "1", "2", "3", "4", "5") {
		t.Errorf("detail options = %v, want 1..5", got)
	}
	br := e.browser()
	if w := br.add(b5, "5"); w.Code != http.StatusSeeOther {
		t.Fatalf("add 5: %d %s", w.Code, w.Body.String())
	}
	if got := br.lines()[b5]; got != 5 {
		t.Errorf("quantity = %d, want 5", got)
	}
	mustContain(t, br.get("/cart").Body.String(), "¥15,000")

	br2 := e.browser()
	br2.add(b5, "2")
	if got := optionValues(t, br2.get("/cart").Body.String(), "qty-"+b5); !sameValues(got, "0", "1", "2", "3", "4", "5") {
		t.Errorf("cart options = %v, want 0..5", got)
	}
	if w := br2.update(url.Values{"qty-" + b5: {"5"}, "price-" + b5: {"3000"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("update 5: %d %s", w.Code, w.Body.String())
	}
	if got := br2.lines()[b5]; got != 5 {
		t.Errorf("quantity = %d, want 5", got)
	}
}

// TestShopLimit_ItemLimitFiveRejectedAbove は、上限 5 の商品で上限を超える入れ方と変え方を拒み、文の数が上限に合うことを確かめます（TC-217）。
// 不変条件: SHOP-INV-6
func TestShopLimit_ItemLimitFiveRejectedAbove(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{contact: true})
	b5 := e.item("項目 B", url.Values{"price": {"3000"}, "max_quantity": {"5"}}, true)
	br := e.browser()
	br.add(b5, "4")
	w := br.add(b5, "2")
	if w.Code == http.StatusSeeOther {
		t.Fatal("4+2 was accepted")
	}
	mustContain(t, w.Body.String(), "この商品は1回のご注文で5つまでです。", "カートに4つ入っているので、あと1つまで入れられます。", "6つ以上ご希望のときは、お問い合わせください。", `href="/contact"`)
	if strings.Contains(w.Body.String(), "4つ以上ご希望") {
		t.Error("the contact text uses the default limit")
	}
	if got := optionValues(t, w.Body.String(), "cart-qty"); !sameValues(got, "1", "2", "3", "4", "5") {
		t.Errorf("limit page options = %v, want 1..5", got)
	}
	w = br.update(url.Values{"qty-" + b5: {"6"}, "price-" + b5: {"3000"}})
	if w.Code == http.StatusSeeOther {
		t.Fatal("6 on the cart page was accepted")
	}
	mustContain(t, w.Body.String(), "この商品は1回のご注文で5つまでです。", "カートに4つ入っています。", "6つ以上ご希望のときは、お問い合わせください。")
	if w := br.add(b5, "6"); w.Code == http.StatusSeeOther {
		t.Error("6 from the detail was accepted")
	}
	if got := br.lines()[b5]; got != 4 {
		t.Errorf("quantity = %d, want 4", got)
	}
	// 上限の違う2つの行が両方とも超えたときは、数を言わない文で案内する（実装で決めた文）
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	br.add(a, "3")
	w = br.update(url.Values{"qty-" + a: {"4"}, "price-" + a: {"3000"}, "qty-" + b5: {"6"}, "price-" + b5: {"3000"}})
	mustContain(t, w.Body.String(), "この商品は1回のご注文で3つまでです。", "この商品は1回のご注文で5つまでです。", "上限より多くご希望のときは、お問い合わせください。")
	if got := br.lines(); got[a] != 3 || got[b5] != 4 {
		t.Errorf("lines = %v, want a=3 b=4", got)
	}
}

// TestShopLimit_ItemLimitOneHasNoQuantityField は、上限 1 の商品の詳細に数量の欄が無く、押すと 1 つ入り、2 回目は拒まれることを確かめます（TC-218）。
// 不変条件: SHOP-INV-6
func TestShopLimit_ItemLimitOneHasNoQuantityField(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{contact: true})
	c := e.item("項目 C", url.Values{"price": {"3000"}, "max_quantity": {"1"}}, true)
	detail := e.get("/catalog/"+c, false).Body.String()
	if strings.Contains(detail, `id="cart-qty"`) || strings.Contains(detail, "<select") {
		t.Error("the detail of an item limited to 1 has a quantity field")
	}
	mustContain(t, detail, `<input type="hidden" name="quantity" value="1">`, "カートに入れる")
	br := e.browser()
	if w := br.add(c, "1"); w.Code != http.StatusSeeOther {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	w := br.add(c, "1")
	if w.Code == http.StatusSeeOther {
		t.Fatal("a 2nd item was accepted")
	}
	mustContain(t, w.Body.String(), "この商品は1回のご注文で1つまでです。", "これ以上は入れられません。", "2つ以上ご希望のときは、お問い合わせください。")
	if got := br.lines()[c]; got != 1 {
		t.Errorf("quantity = %d, want 1", got)
	}
	if got := optionValues(t, br.get("/cart").Body.String(), "qty-"+c); !sameValues(got, "0", "1") {
		t.Errorf("cart options = %v, want 0,1", got)
	}
}

// TestShopLimit_AdminSavesBoundsAndEmpty は、上限の 1・10・空を保存でき、開き直すとその値が出ることを確かめます（TC-219）。
// 不変条件: SHOP-INV-6
func TestShopLimit_AdminSavesBoundsAndEmpty(t *testing.T) {
	e := newShopCatalog(t, true)
	for _, c := range []struct {
		raw  string
		want any
	}{{"1", int64(1)}, {"10", int64(10)}, {"", nil}} {
		t.Run("max="+c.raw, func(t *testing.T) {
			id := e.item("項目 "+c.raw, url.Values{"price": {"3000"}, "max_quantity": {c.raw}}, true)
			if got := e.maxQuantity(id); got != c.want {
				t.Fatalf("max_quantity = %v, want %v", got, c.want)
			}
			form := e.get("/admin/catalog/"+id, true).Body.String()
			if !regexp.MustCompile(`id="item-max-quantity"[^>]*value="`+c.raw+`"`).MatchString(form) && !(c.raw == "" && regexp.MustCompile(`id="item-max-quantity"[^>]*value=""`).MatchString(form)) {
				t.Errorf("the edit form does not show %q", c.raw)
			}
			mustContain(t, form, "1回のご注文の上限", "空なら3つまで")
			if c.raw == "" {
				if got := optionValues(t, e.get("/catalog/"+id, false).Body.String(), "cart-qty"); !sameValues(got, "1", "2", "3") {
					t.Errorf("empty max: detail options = %v, want 1..3", got)
				}
			}
		})
	}
}

// TestShopLimit_AdminRejectsInvalid は、上限の範囲の外と形の誤りを保存せず、欄に直し方を出し、前の値のままであることを確かめます（TC-220）。
// 不変条件: SHOP-INV-6
func TestShopLimit_AdminRejectsInvalid(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("前の題名", url.Values{"price": {"3000"}, "max_quantity": {"5"}}, false)
	const message = "1から10までの半角の数字で入れてください。空なら3つまでです。"
	for _, raw := range []string{"0", "11", "-1", "５", "a", "2.5"} {
		t.Run(raw, func(t *testing.T) {
			w := e.post("/admin/catalog/"+id, url.Values{"title": {"新しい題名"}, "body": {"本文"}, "price": {"3000"}, "max_quantity": {raw}})
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", w.Code)
			}
			body := w.Body.String()
			mustContain(t, body, message)
			if !regexp.MustCompile(`id="item-max-quantity"[^>]*aria-invalid="true"`).MatchString(body) {
				t.Error("the field is not marked invalid")
			}
			if got := e.maxQuantity(id); got != int64(5) {
				t.Errorf("max_quantity = %v, want 5", got)
			}
			if got := e.title(id); got != "前の題名" {
				t.Errorf("title = %q, other fields were saved", got)
			}
		})
	}
}

// TestShopLimit_LoweredLimitKeepsLineAndAsks は、上限を下げてもカートの数量は変わらず、案内が出て、増やせず、直すと案内が消えることを確かめます（TC-221）。
// 不変条件: SHOP-INV-70
func TestShopLimit_LoweredLimitKeepsLineAndAsks(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	other := e.item("項目 D", url.Values{"price": {"1000"}}, true)
	br := e.browser()
	br.add(a, "3")
	br.add(other, "1")
	e.setMaxQuantity(a, "2")
	const note = "この商品は1回のご注文で2つまでになりました。数量を2以下にしてください。"

	body := br.get("/cart").Body.String()
	mustContain(t, body, note, "¥9,000")
	if got := br.lines()[a]; got != 3 {
		t.Fatalf("quantity = %d, want 3 (the line was changed)", got)
	}
	if got := optionValues(t, body, "qty-"+a); !sameValues(got, "0", "1", "2", "3") {
		t.Errorf("options = %v, want 0..3", got)
	}
	// 今の数のまま送れて、ほかの行の変更は通る
	if w := br.update(url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}, "qty-" + other: {"2"}, "price-" + other: {"1000"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("keep 3: %d %s", w.Code, w.Body.String())
	}
	if got := br.lines(); got[a] != 3 || got[other] != 2 {
		t.Errorf("lines = %v, want a=3 other=2", got)
	}
	mustContain(t, br.get("/cart").Body.String(), note)
	// 増やすのは拒む
	w := br.update(url.Values{"qty-" + a: {"4"}, "price-" + a: {"3000"}})
	if w.Code == http.StatusSeeOther {
		t.Fatal("4 was accepted")
	}
	mustContain(t, w.Body.String(), "この商品は1回のご注文で2つまでです。", "カートに3つ入っています。")
	if got := br.lines()[a]; got != 3 {
		t.Errorf("quantity = %d, want 3", got)
	}
	// 2 に直すと案内が消える
	if w := br.update(url.Values{"qty-" + a: {"2"}, "price-" + a: {"3000"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("set 2: %d %s", w.Code, w.Body.String())
	}
	body = br.get("/cart").Body.String()
	if strings.Contains(body, "までになりました") {
		t.Error("the note stays after the fix")
	}
	if got := optionValues(t, body, "qty-"+a); !sameValues(got, "0", "1", "2") {
		t.Errorf("options = %v, want 0..2", got)
	}
}

// TestShopLimit_MCPReadsButCannotWriteLimit は、MCP が上限を読めて、変えられないことを確かめます（TC-223）。
// 不変条件: SHOP-INV-4
func TestShopLimit_MCPReadsButCannotWriteLimit(t *testing.T) {
	e := newShopCatalog(t, true)
	five := e.item("上限5", url.Values{"price": {"3000"}, "max_quantity": {"5"}}, false)
	unset := e.item("上限なし", url.Values{"price": {"3000"}}, false)
	if got := e.mcpGet(five)["max_quantity"]; got != float64(5) {
		t.Errorf("max_quantity = %v, want 5", got)
	}
	if got := e.mcpGet(unset)["max_quantity"]; got != float64(3) {
		t.Errorf("max_quantity of an unset item = %v, want 3", got)
	}
	update := `{"id":` + five + `,"title":"上限5","body":"本文","category_id":0,"tag_ids":[],"max_quantity":1}`
	if _, err := e.tool("catalog_update").Prepare(context.Background(), features.AgentPrincipal{}, json.RawMessage(update)); err == nil {
		t.Error("catalog_update accepted max_quantity")
	}
	if got := e.maxQuantity(five); got != int64(5) {
		t.Errorf("max_quantity = %v, want 5", got)
	}
}

// TestShopLimit_DatabaseRange は、DB が上限の列と行の数量を 1〜10 の外で拒み、10 は受けることを確かめます（TC-224）。
func TestShopLimit_DatabaseRange(t *testing.T) {
	db, err, _ := startShop(t, shopStart{})
	if err != nil {
		t.Fatalf("did not start: %v", err)
	}
	ctx := context.Background()
	for _, q := range []string{
		"INSERT INTO owners (id, created_at) VALUES ('owner-a', 1)",
		"INSERT INTO catalog_items (id, title, body, status, created_at, updated_at) VALUES (1, '棒', '', 'published', 1, 1), (2, '盾', '', 'published', 1, 1)",
		"INSERT INTO shop_orders (number, owner_id, status, method_name, needs_address, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, updated_at) VALUES ('ORD-AAAAAAAA', 'owner-a', 'pending', '宅配便', 1, 5000, 800, 5800, 'cs_a', 1, 0, 1, 1)",
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	const cart = "INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('owner-a', 1, ?, 5000, 1, 1)"
	const order = "INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (1, 1, 1, '棒', 5000, ?, 0, '')"
	const terms = "INSERT INTO shop_item_terms (item_id, price_yen, max_quantity) VALUES (2, 5000, ?)"
	for _, c := range []struct {
		name, query string
		value       int
		ok          bool
	}{
		{"上限 0", terms, 0, false}, {"上限 11", terms, 11, false}, {"上限 10", terms, 10, true},
		{"カート 0", cart, 0, false}, {"カート 11", cart, 11, false}, {"カート 10", cart, 10, true},
		{"注文 0", order, 0, false}, {"注文 11", order, 11, false}, {"注文 10", order, 10, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			_, err = tx.ExecContext(ctx, c.query, c.value)
			if c.ok && err != nil {
				t.Errorf("rejected a valid row: %v", err)
			}
			if !c.ok && (err == nil || !strings.Contains(err.Error(), "constraint failed")) {
				t.Errorf("err = %v, want a constraint failure", err)
			}
		})
	}
}
