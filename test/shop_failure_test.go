package test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestShopFailure_DatabaseErrorsShowNoDetail は、カート・決済・完了の案内・注文の画面で DB の読み書きに失敗したとき、共通の失敗の画面にし、
// 内部の文を出さず、カートと注文を変えず、Stripe に決済の画面を作らないことを確かめます（TC-208）。
func TestShopFailure_DatabaseErrorsShowNoDetail(t *testing.T) {
	const reason = "canary-db-reason"
	// 読む表が無くなる失敗と、書くときにだけ起きる失敗
	missing := func(table string) (string, string) {
		return `ALTER TABLE ` + table + ` RENAME TO gone_table`, `ALTER TABLE gone_table RENAME TO ` + table
	}
	refused := func(when string) (string, string) {
		return `CREATE TEMP TRIGGER refuse BEFORE ` + when + ` BEGIN SELECT RAISE(ABORT, '` + reason + `'); END`, `DROP TRIGGER refuse`
	}
	type env struct {
		e     *checkoutShop
		b     *shopBrowser
		admin shopAdmin
		form  url.Values
		id    string
	}
	for _, c := range []struct {
		name    string
		fail    func() (string, string)
		request func(v env) *httptest.ResponseRecorder
		event   string
	}{
		{"カートを読む", func() (string, string) { return missing("shop_cart_lines") }, func(v env) *httptest.ResponseRecorder { return v.b.get("/cart") }, "shop cart failed"},
		{"カートの受け取り方を読む", func() (string, string) { return missing("shop_methods") }, func(v env) *httptest.ResponseRecorder { return v.b.get("/cart") }, "shop cart failed"},
		{"カートに入れる", func() (string, string) { return refused("INSERT ON shop_cart_lines") }, func(v env) *httptest.ResponseRecorder { return v.b.add(v.e.it.B, "1") }, "shop cart failed"},
		{"数量を変える", func() (string, string) { return refused("UPDATE ON shop_cart_lines") }, func(v env) *httptest.ResponseRecorder {
			return v.b.update(url.Values{"qty-" + v.e.it.A: {"3"}})
		}, "shop cart failed"},
		{"決済へ進む（カートを読む）", func() (string, string) { return missing("shop_cart_lines") }, func(v env) *httptest.ResponseRecorder { return v.b.checkout(v.form) }, "shop cart failed"},
		{"完了の案内", func() (string, string) { return missing("shop_orders") }, func(v env) *httptest.ResponseRecorder { return v.b.get(thanksPath("cs_test_1")) }, "shop cart failed"},
		{"注文の一覧", func() (string, string) { return missing("shop_orders") }, func(v env) *httptest.ResponseRecorder { return v.e.getAs(v.admin, ordersPath) }, "shop admin failed"},
		{"注文の詳細", func() (string, string) { return missing("shop_order_lines") }, func(v env) *httptest.ResponseRecorder {
			return v.e.getAs(v.admin, orderDetailPath(v.id))
		}, "shop admin failed"},
		{"注文の編集の画面", func() (string, string) { return missing("shop_parcels") }, func(v env) *httptest.ResponseRecorder { return v.e.getAs(v.admin, editPath(v.id)) }, "shop admin failed"},
		{"注文の編集の保存", func() (string, string) { return refused("UPDATE ON shop_orders") }, func(v env) *httptest.ResponseRecorder {
			return v.e.postAs(v.admin, editPath(v.id), editForm("paid", "making", "", "", ""))
		}, "shop admin failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			v := env{e: e, b: e.browser(), admin: e.session("admin"), id: e.seedOrder(orderSeed{number: "T-FAIL"})}
			v.b.add(e.it.A, "2")
			_, v.form = v.b.ready("1", "13")
			before, order := v.b.lines(), e.orderState(v.id)
			fail, restore := c.fail()
			if _, err := e.run.db.Exec(fail); err != nil {
				t.Fatal(err)
			}
			w := c.request(v)
			if _, err := e.run.db.Exec(restore); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != "Internal Server Error" {
				t.Errorf("%d %q, want the common failure", w.Code, w.Body.String())
			}
			if n := len(e.logLines(c.event)); n != 1 {
				t.Errorf("%q lines = %d, want 1", c.event, n)
			}
			mustNotContain(t, e.run.logs.String(), reason, "gone_table", "no such table")
			if after := v.b.lines(); len(after) != len(before) || after[e.it.A] != before[e.it.A] {
				t.Errorf("cart = %v, want %v", after, before)
			}
			if after := e.orderState(v.id); after != order {
				t.Errorf("order = %+v, want %+v", after, order)
			}
			if creates, _ := e.stripe.counts(); creates != 0 {
				t.Errorf("create requests = %d", creates)
			}
		})
	}
}
