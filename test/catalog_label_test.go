package test

import (
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// TestCatalogLabel_PublicPages は、カタログの呼び名（CATALOG_LABEL）が、カタログと物販の公開ページのメニュー・見出し・題名・
// ページ送り・戻るリンクに出て、HTMLとしてエスケープされ、URLと管理画面の呼び名は変わらないことを確かめます。未設定なら元の文のままです。
// 不変条件: CATALOG-INV-15
func TestCatalogLabel_PublicPages(t *testing.T) {
	for _, c := range []struct{ name, value, label, list string }{
		{"未設定", "", "カタログ", "カタログの一覧"},
		{"一覧で終わる", "ギア一覧", "ギア一覧", "ギア一覧"},
		{"エスケープ", "<b>&商品", "&lt;b&gt;&amp;商品", "&lt;b&gt;&amp;商品の一覧"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("CATALOG_LABEL", c.value)
			if c.value == "" {
				os.Unsetenv("CATALOG_LABEL")
			}
			e := newShopCatalog(t, true)
			id := e.item("木刀", url.Values{"price": {"3000"}}, true)
			// ページ送りの名前を出すため、2ページ目まで作る
			for range 20 {
				e.item("ほかの項目", url.Values{}, true)
			}
			b := e.browser()
			check := func(w *httptest.ResponseRecorder, wants ...string) {
				t.Helper()
				body := w.Body.String()
				mustContain(t, body, wants...)
				if c.value != "" && strings.Contains(body, "カタログ") {
					t.Error("the page still shows the default label")
				}
			}
			check(b.get("/catalog"), `href="/catalog"`, "<h1>"+c.label+"</h1>", "<title>"+c.label+" - ", ">"+c.label+"</a>", `aria-label="`+c.label+`のページ送り"`)
			check(b.get("/catalog/"+id), `<a href="/catalog">`+c.list+"へ戻る</a>")
			check(b.get("/cart"), "カートに商品はありません。", `<a href="/catalog">`+c.list+"へ</a>")
			check(b.add("999999", "1"), `<a href="/catalog">`+c.list+"へ</a>")
			check(b.get(thanksPath("cs_test_none")), `<a href="/catalog">`+c.list+"へ戻る</a>")
			mustContain(t, e.get("/admin/catalog", true).Body.String(), "カタログの管理")
		})
	}
}

// TestCatalogLabel_InvalidStopsStartup は、使えない呼び名では起動を止め、ログに設定の名前だけを出して値を出さないことを確かめます。
// 不変条件: CATALOG-INV-15
func TestCatalogLabel_InvalidStopsStartup(t *testing.T) {
	t.Setenv("CATALOG_LABEL", "カナリアの呼び名\x07")
	run := bootShop(t, shopStart{}, false)
	if run.err == nil {
		t.Fatal("an invalid CATALOG_LABEL must stop the startup")
	}
	logs := run.logs.String()
	mustContain(t, logs, "catalog label invalid", "CATALOG_LABEL")
	mustNotContain(t, logs+run.err.Error(), "カナリア")
}
