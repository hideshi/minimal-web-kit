package test

// 公開の画面のヘッダーの「カート」に出す点数の試験（SHOP-INV-12。2026-12-26 に「出さない」から改めた）。

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/internal/store"
)

// cartCountHTML は、ヘッダーの点数の要素です。サイトのCSSが頼るクラス名も確かめます。
func cartCountHTML(n string) string {
	return `カート<span class="public-header-count"> ` + n + `<span class="public-header-count-unit">点</span></span></a>`
}

const anyCartCount = `class="public-header-count"`

// newPublicShop は、公開の画面を持つ同梱の機能を全部登録した物販のサイトを作り、公開中のお知らせと固定ページを1つずつ置きます。
func newPublicShop(t *testing.T, env map[string]string) *shopCatalog {
	t.Helper()
	e := newShopCatalogWith(t, shopStart{withSite: true, publicPages: true, env: env})
	for _, q := range []string{
		`INSERT INTO news_posts (id, title, body, status, published_at, created_at, updated_at) VALUES (1, '知らせ', '本文', 'published', 1, 1, 1)`,
		`INSERT INTO pages (slug, title, body, status, created_at, updated_at) VALUES ('about', '案内', '本文', 'published', 1, 1)`,
		`INSERT INTO pages (slug, title, body, status, created_at, updated_at) VALUES ('top', 'トップの固定ページ', '本文', 'published', 1, 1)`,
	} {
		if _, err := e.run.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// TestShopHeaderCount_OnEveryPublicPage は、公開のどの画面でも、本人のカートの数量の合計だけが出て、応答がキャッシュされず、
// 閲覧だけで Cookie もセッションも変わらないことを確かめます。
// 不変条件: SHOP-INV-7、SHOP-INV-8、SHOP-INV-12
func TestShopHeaderCount_OnEveryPublicPage(t *testing.T) {
	for _, home := range []string{"", "top"} {
		t.Run("home="+home, func(t *testing.T) {
			e := newPublicShop(t, map[string]string{"HOME_PAGE_SLUG": home})
			a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
			c := e.item("項目 C", url.Values{"price": {"1000"}}, true)
			one, two, anon := e.browser(), e.browser(), e.browser()
			one.add(a, "3")
			one.add(c, "2")
			two.add(a, "1")
			unknown := e.browser()
			unknown.cookie = &http.Cookie{Name: "session", Value: "unknown"}
			seen := e.count(`SELECT COALESCE(sum(last_seen_at), 0) FROM sessions`)
			if _, err := e.run.db.Exec(`UPDATE sessions SET last_seen_at = last_seen_at - 100`); err != nil {
				t.Fatal(err)
			}
			seen -= 100 * e.count(`SELECT count(*) FROM sessions`)
			for path, code := range map[string]int{"/": 200, "/privacy": 200, "/news": 200, "/news/1": 200, "/about": 200, "/catalog": 200, "/catalog/" + a: 200, "/no-such-page": 404} {
				for name, tc := range map[string]struct {
					b    *shopBrowser
					want string
				}{"5点": {one, "5"}, "1点": {two, "1"}, "Cookieなし": {anon, ""}, "知らないCookie": {unknown, ""}} {
					w := tc.b.get(path)
					body := w.Body.String()
					header, _, _ := strings.Cut(body, "</header>")
					if w.Code != code || strings.Count(header, `<a href="/cart"`) != 1 {
						t.Fatalf("%s %s: %d", path, name, w.Code)
					}
					if tc.want == "" && strings.Contains(body, anyCartCount) {
						t.Errorf("%s %s: shows a count", path, name)
					}
					if tc.want != "" && !strings.Contains(header, cartCountHTML(tc.want)) {
						t.Errorf("%s %s: want %s", path, name, tc.want)
					}
					if cc := w.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "no-store") {
						t.Errorf("%s %s: Cache-Control %q", path, name, cc)
					}
					if len(w.Header().Values("Set-Cookie")) != 0 {
						t.Errorf("%s %s: sets a cookie", path, name)
					}
				}
			}
			if got := e.count(`SELECT COALESCE(sum(last_seen_at), 0) FROM sessions`); got != seen {
				t.Error("viewing changed the sessions")
			}
			if n := e.count(`SELECT count(*) FROM sessions`); n != 2 {
				t.Errorf("sessions = %d, want 2", n)
			}
			// HEAD も同じくキャッシュさせず、Cookie を変えない
			for _, path := range []string{"/", "/privacy", "/news", "/about"} {
				if w := one.send(http.MethodHead, path, nil, nil); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Cache-Control"), "no-store") || len(w.Header().Values("Set-Cookie")) != 0 {
					t.Errorf("HEAD %s: %d %v", path, w.Code, w.Header())
				}
			}
			// お問い合わせは Cookie を読まないので、本人でも点数を出さない（CONTACT-INV-1）
			if w := one.get("/contact"); w.Code != 200 || !strings.Contains(w.Body.String(), `<a href="/cart"`) || strings.Contains(w.Body.String(), anyCartCount) {
				t.Errorf("contact: %d", w.Code)
			}
			// HTMLでない応答のキャッシュは変えない
			for _, path := range []string{"/robots.txt", "/sitemap.xml", "/api/news", "/static/css/style.css"} {
				if cc := one.get(path).Header().Get("Cache-Control"); !strings.HasPrefix(cc, "public") {
					t.Errorf("%s: Cache-Control %q", path, cc)
				}
			}
		})
	}
}

// TestShopHeaderCount_FollowsTheCart は、数量の変更・外す・セッションの失効のすぐ次の画面に、今の点数が出ることを確かめます。
// 不変条件: SHOP-INV-12
func TestShopHeaderCount_FollowsTheCart(t *testing.T) {
	e := newPublicShop(t, nil)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "1")
	for _, path := range []string{"/cart", "/news", "/account/delete-confirm"} {
		mustContain(t, b.get(path).Body.String(), cartCountHTML("1"))
	}
	// htmx で数量を変えたカートの画面は、ヘッダーも差し替える。普通に開いた画面には差し替えの印が無い
	w := b.hxUpdate(url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}})
	mustContain(t, w.Body.String(), `id="public-header-extra" hx-swap-oob="true"`, cartCountHTML("3"))
	page := b.get("/news").Body.String()
	mustContain(t, page, cartCountHTML("3"))
	if strings.Contains(page, "hx-swap-oob") {
		t.Error("a plain page has hx-swap-oob")
	}
	// 非公開になった行も、カートに残っている間は数える
	if w := e.post("/admin/catalog/"+a+"/unpublish", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("unpublish: %d", w.Code)
	}
	mustContain(t, b.get("/news").Body.String(), cartCountHTML("3"))
	b.update(url.Values{"qty-" + a: {"0"}})
	if strings.Contains(b.get("/news").Body.String(), anyCartCount) || strings.Contains(b.get("/cart").Body.String(), anyCartCount) {
		t.Error("an empty cart shows a count")
	}
	// 30日を過ぎたセッションは、行が残っていても使わない（消すのは定期の片づけ）
	other := e.item("項目 B", url.Values{"price": {"1000"}}, true)
	b.add(other, "2")
	mustContain(t, b.get("/news").Body.String(), cartCountHTML("2"))
	if _, err := e.run.db.Exec(`UPDATE sessions SET last_seen_at = ?`, time.Now().Unix()-store.MaxSessionAgeSec-10); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.get("/news").Body.String(), anyCartCount) {
		t.Error("an expired session shows a count")
	}
}

// TestShopHeaderCount_WithoutSite は、Siteの無い構成でも、Coreの画面と機能の画面に点数が出ることを確かめます。
// 不変条件: SHOP-INV-12
func TestShopHeaderCount_WithoutSite(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{publicPages: true})
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "2")
	for _, path := range []string{"/", "/privacy", "/news", "/catalog"} {
		w := b.get(path)
		mustContain(t, w.Body.String(), cartCountHTML("2"))
		if cc := w.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "no-store") {
			t.Errorf("%s: Cache-Control %q", path, cc)
		}
	}
}

// TestShopHeaderCount_FailureKeepsThePage は、点数を読めなくても公開の画面を出し、固定の文だけを記録することを確かめます。
// 不変条件: SHOP-INV-12
func TestShopHeaderCount_FailureKeepsThePage(t *testing.T) {
	e := newPublicShop(t, nil)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "1")
	if _, err := e.run.db.Exec(`ALTER TABLE shop_cart_lines RENAME TO moved_lines`); err != nil {
		t.Fatal(err)
	}
	w := b.get("/news")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), anyCartCount) {
		t.Errorf("news: %d", w.Code)
	}
	logs := e.run.logs.String()
	if !strings.Contains(logs, `msg="header count failed"`) || strings.Contains(logs, "no such table") || strings.Contains(logs, b.cookie.Value) {
		t.Error("the failure is not recorded with the fixed text only")
	}
}

// TestHeaderCount_WithoutShopKeepsPublicCache は、物販の無いサイトでは、公開の画面のキャッシュが今までどおりで、点数も出ないことを確かめます。
// 不変条件: SHOP-INV-12
func TestHeaderCount_WithoutShopKeepsPublicCache(t *testing.T) {
	run := bootShop(t, shopStart{withSite: true, publicPages: true}, false)
	if run.err != nil {
		t.Fatal(run.err)
	}
	b := (&shopCatalog{t: t, run: run}).browser()
	b.cookie = &http.Cookie{Name: "session", Value: "unknown"}
	for _, path := range []string{"/", "/privacy", "/news"} {
		w := b.get(path)
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=60" {
			t.Errorf("%s: Cache-Control %q", path, cc)
		}
		if strings.Contains(w.Body.String(), "public-header-extra") {
			t.Errorf("%s: has the header link", path)
		}
	}
}
