package test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"minimal-web-kit/features"
	"minimal-web-kit/features/site"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
)

var pathValue = regexp.MustCompile(`\{[^}]*\}`)

// TestSessionCookie_NoRouteLetsItBeCached は、全部の機能の全部の経路に、有効なセッションの Cookie と知らない Cookie を付けて要求し、
// セッションの Cookie を付けて返す応答が、どれも保存を許さないことを確かめます（review-brief-29 の R24-1）。
// 前段のキャッシュに残ると、ほかの人のカートが見えるおそれがあります。
func TestSessionCookie_NoRouteLetsItBeCached(t *testing.T) {
	ui := setupAdminUI(t, true)
	core := []string{"GET /{$}", "GET /privacy", "GET /account/delete-confirm", "POST /account/delete-all", "GET /static/css/style.css", "GET /favicon.ico", "GET /robots.txt", "GET /sitemap.xml", "GET /no-such-page"}
	const token = "0123456789abcdef0123456789abcdef"
	extended, deleted := checkSessionCache(t, ui.routes, append(core, ui.patterns...), func() string {
		for _, q := range []string{
			`INSERT OR IGNORE INTO owners (id, created_at) VALUES ('cache-owner', 0)`,
			`INSERT OR IGNORE INTO sessions (token_hash, owner_id, created_at, last_seen_at) VALUES ('` + sessionHash(token) + `', 'cache-owner', strftime('%s','now'), strftime('%s','now'))`,
		} {
			if _, err := ui.db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		return token
	})
	// カートの4つの経路と完了の案内は、必ずセッションを通る。通らなければ、上の確かめが空振りしている
	for _, p := range []string{"GET /cart", "POST /cart", "POST /cart/items", "POST /cart/checkout", "GET /shop/thanks", "GET /account/delete-confirm"} {
		if !extended[p] && !deleted[p] {
			t.Errorf("%s did not set the session cookie", p)
		}
	}
	t.Logf("%d patterns, %d extended the cookie, %d deleted it", len(core)+len(ui.patterns), len(extended), len(deleted))
}

// TestSessionCookie_NoCoreRouteLetsItBeCached は、独自のトップの無い Core だけのサイトと、公開のサイトだけの構成で、同じことを確かめます。
func TestSessionCookie_NoCoreRouteLetsItBeCached(t *testing.T) {
	for _, withSite := range []bool{false, true} {
		db, err := store.NewSQLiteStore(t.TempDir() + "/app.db")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		reg := features.NewRegistry()
		if withSite {
			reg.Register(site.NewFeature(logger))
		}
		for _, f := range reg.All() {
			if err := f.Init(db.DB()); err != nil {
				t.Fatal(err)
			}
		}
		routes, err := app.BuildRoutes(db, reg, false, logger)
		if err != nil {
			t.Fatal(err)
		}
		extended, _ := checkSessionCache(t, routes, []string{"GET /{$}", "GET /privacy", "GET /account/delete-confirm", "POST /account/delete-all", "GET /static/css/style.css", "GET /no-such-page"}, func() string {
			w := httptest.NewRecorder()
			if _, _, err := web.NewSessionManager(db, false).EnsureSession(w, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
				t.Fatal(err)
			}
			return sessionCookieOf(w).Value
		})
		if !extended["GET /account/delete-confirm"] {
			t.Errorf("site %v: the discard page did not extend the cookie", withSite)
		}
	}
}

func sessionCookieOf(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == "session" {
			return c
		}
	}
	return nil
}

// checkSessionCache は、経路の型ごとに要求し、セッションの Cookie の付いた応答の Cache-Control を確かめます。Cookie を延ばした経路と消した経路を返します。
func checkSessionCache(t *testing.T, routes http.Handler, patterns []string, valid func() string) (extended, deleted map[string]bool) {
	t.Helper()
	extended, deleted = map[string]bool{}, map[string]bool{}
	for _, pattern := range patterns {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			method, path = http.MethodGet, pattern
		}
		path = pathValue.ReplaceAllString(strings.ReplaceAll(path, "{$}", ""), "1")
		for _, token := range []string{valid(), "unknown-token"} {
			req := httptest.NewRequest(method, path, strings.NewReader(""))
			if method != http.MethodGet {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				req.Header.Set("Origin", "http://localhost:8080")
			}
			req.AddCookie(&http.Cookie{Name: "session", Value: token})
			w := httptest.NewRecorder()
			routes.ServeHTTP(w, req)
			c := sessionCookieOf(w)
			if c == nil {
				continue
			}
			if c.MaxAge > 0 {
				extended[pattern] = true
			} else {
				deleted[pattern] = true
			}
			if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") || strings.Contains(cc, "public") {
				t.Errorf("%s (%d) sets the session cookie with Cache-Control %q", pattern, w.Code, cc)
			}
		}
	}
	return extended, deleted
}
