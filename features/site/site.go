// minimal-web-kit: bundled-feature site
package site

import (
	"bytes"
	"database/sql"
	"embed"
	"encoding/xml"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
)

//go:embed views/*.html
var viewsFS embed.FS

// Feature は同梱機能のSite（LPテンプレート）です。
// DBテーブルを必要とせず、完全な静的配信・SSRで動作します。
type Feature struct {
	web.AnalyticsSlot
	web.HeaderCountSlot
	pages          map[string]*template.Template
	promoVideo     string
	promoPoster    string
	logger         *slog.Logger
	contactFormURL string
	contact        *web.ContactLink
	siteURL        string
	navLinks       func() []web.NavLink
	headerLinks    []web.NavLink
	sitemapSources []features.SitemapFeature
}

const (
	// description は検索結果とSNSのカードに表示する説明文です。
	description = "個人情報の取得と依存関係を最小限に抑える、Go製のWebサイト・業務アプリの開発基盤。共通認証を使わなければ、組み込まれる直接依存はSQLiteドライバだけ。Node.js/npm不要。LP・お知らせ・カタログ・お問い合わせ・固定ページのテンプレートとAI開発スキルを同梱。"
	// ogImagePath はSNSのカード用画像（1200×630px）の配信パスです。
	ogImagePath = "/static/img/ogp.png"
	ogImageAlt  = "minimal-web-kit：個人情報と依存を最小限に抑えるWeb開発基盤"
	// promoVideoAsset と promoPosterAsset は、トップで見せる動画と表紙の画像です。キットには置かず、サイトが任意で置きます。
	// キットに入れると、キットから作るすべてのアプリの実行ファイルに動画が入るためです。
	promoVideoAsset  = "video/promo.mp4"
	promoPosterAsset = "video/promo.jpg"
)

func NewFeature(logger *slog.Logger) *Feature {
	pages := map[string]*template.Template{}
	for _, page := range []string{"index.html", "notfound.html"} {
		t, err := web.ParseWithComponents(viewsFS, "views/layout.html", "views/"+page)
		if err != nil {
			panic(fmt.Sprintf("parse site views: %v", err))
		}
		pages[page] = t
	}
	contactURL := contactFormURLFromEnv()
	if contactURL == "" {
		// 設定値は記録せず、未設定・不正の区別のみを固定メッセージで通知する
		logger.Warn("contact form url is not configured; contact button is hidden")
	}
	siteURL, ok := web.SiteURLFromEnv()
	if !ok {
		logger.Warn("site url is invalid; canonical, OGP and sitemap are disabled")
	}
	return &Feature{
		pages:          pages,
		promoVideo:     web.OptionalAssetURL(promoVideoAsset),
		promoPoster:    web.OptionalAssetURL(promoPosterAsset),
		logger:         logger,
		contactFormURL: contactURL,
		siteURL:        siteURL,
	}
}

// contactFormURLFromEnv は CONTACT_FORM_URL を検証して返します。
// 未設定、またはホスト付きのhttps URLでない場合は空文字を返し、ボタンを表示しません。
func contactFormURLFromEnv() string {
	raw := os.Getenv("CONTACT_FORM_URL")
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.String()
}

func (f *Feature) Name() string {
	return "site"
}

// Init はモジュールの初期化を行います。LPはDB保存データが不要なため何もしません。
func (f *Feature) Init(db *sql.DB) error {
	return nil
}

// RegisterRoutes はトップページ以外の追加ルート（もしあれば）を登録します。
func (f *Feature) RegisterRoutes(mux *http.ServeMux, sm *web.SessionManager) {
}

// SetNavLinks は、有効な他の機能（例: お知らせ機能の「お知らせ」）のリンクをナビゲーションに加えます。
func (f *Feature) SetNavLinks(links func() []web.NavLink) {
	f.navLinks = links
}

// currentNavLinks は、その時点のナビのリンクです（受け取っていなければ空）。
func (f *Feature) currentNavLinks() []web.NavLink {
	if f.navLinks == nil {
		return nil
	}
	return f.navLinks()
}

// ContactLink は、CONTACT_FORM_URL（外部のフォーム）を設定していれば、お問い合わせの行き先として申告します。
func (f *Feature) ContactLink() (web.ContactLink, bool) {
	if f.contactFormURL == "" {
		return web.ContactLink{}, false
	}
	return web.ContactLink{Href: f.contactFormURL, External: true}, true
}

// contactLink は、受け取ったお問い合わせの行き先を返します。受け取っていなければ（単体で使う場合）、自分の申告を使います。
func (f *Feature) contactLink() *web.ContactLink {
	if f.contact != nil {
		return f.contact
	}
	if l, ok := f.ContactLink(); ok {
		return &l
	}
	return nil
}

// SetContactLink は、お問い合わせの行き先（外部のフォームか、お問い合わせ機能の /contact）を受け取ります。
func (f *Feature) SetContactLink(link web.ContactLink) {
	f.contact = &link
}

// SetHeaderLinks は、メニューの外のヘッダーに置くリンク（物販の「カート」）を受け取ります。
func (f *Feature) SetHeaderLinks(links []web.NavLink) {
	f.headerLinks = links
}

// HandleRoot はBaseのデフォルトトップ（GET /）をこのLP画面で置き換えます。
func (f *Feature) HandleRoot(w http.ResponseWriter, r *http.Request) {
	// LPはCookieも利用者ごとの内容も持たないため、キャッシュしてよい（ヘッダーに数を出す機能があれば、Coreが止める）
	web.PublicCache(w, web.PublicCacheSeconds)
	data := map[string]any{
		"Title":         "個人情報と依存を最小限に抑えるWeb開発基盤",
		"CanonicalPath": "/",
		"Contact":       f.contactLink(),
		"PromoVideo":    f.promoVideo,
		"PromoPoster":   f.promoPoster,
	}
	f.AddAnalytics(w, data)
	f.AddHeaderCounts(r, data)
	f.render(w, http.StatusOK, "index.html", data)
}

// HandleNotFound は、静的ホスティング用の 404.html を描画します（export-static で書き出す）。
func (f *Feature) HandleNotFound(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{
		"Title":   "ページが見つかりません",
		"NoIndex": true,
	}
	f.AddHeaderCounts(r, data)
	f.render(w, http.StatusNotFound, "notfound.html", data)
}

// Layout は、Siteのヘッダー・フッターを、Coreの画面（/privacy 等）やお知らせ機能の公開ページにも使わせます。
func (f *Feature) Layout() web.Layout {
	return web.Layout{FS: viewsFS, File: "views/layout.html", Data: f.layoutData, SiteURL: f.siteURL}
}

// layoutData は、レイアウトが必要とする値を加えます。画面が設定済みの値は上書きしません。
func (f *Feature) layoutData(data map[string]any) {
	data["NavLinks"] = f.currentNavLinks()
	data["Contact"] = f.contactLink()
	if len(f.headerLinks) > 0 {
		data["HeaderLinks"] = f.headerLinks
	}
	data["SiteURL"] = f.siteURL
	// OGPの画像は、画面が決めていれば上書きしない（固定ページはページごとの画像を決める）。大きさも一式で決める
	if _, ok := data["OGImagePath"]; !ok {
		data["OGImagePath"], data["OGImageAlt"], data["OGImageWidth"], data["OGImageHeight"] = ogImagePath, ogImageAlt, 1200, 630
	}
	if _, ok := data["Description"]; !ok {
		data["Description"] = description
	}
}

func (f *Feature) render(w http.ResponseWriter, status int, page string, data map[string]any) {
	f.layoutData(data)
	var buf bytes.Buffer
	if err := f.pages[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		f.logger.Error("render site template failed")
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// RegisterIsolatedRoutes は robots.txt と sitemap.xml を登録します。
// 公開ページと同じく、匿名セッションのCookieを照合しない独立経路で返します。
func (f *Feature) RegisterIsolatedRoutes(mux *web.IsolatedMux) {
	mux.HandleFunc("GET /robots.txt", f.handleRobots)
	mux.HandleFunc("GET /sitemap.xml", f.handleSitemap)
}

func (f *Feature) handleRobots(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("User-agent: *\nAllow: /\n")
	if f.siteURL != "" {
		b.WriteString("\nSitemap: " + f.siteURL + "/sitemap.xml\n")
	}
	web.PublicCache(w, web.PublicCacheSeconds)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, b.String())
}

// SetSitemapSources は、sitemap.xml に載せるページを持つ機能（例: 公開中のお知らせの記事）を受け取ります。
func (f *Feature) SetSitemapSources(sources []features.SitemapFeature) {
	f.sitemapSources = sources
}

// handleSitemap は公開ページの一覧を返します。絶対URLが必要なため、SITE_URL が無ければ404にします。
func (f *Feature) handleSitemap(w http.ResponseWriter, r *http.Request) {
	if f.siteURL == "" {
		http.NotFound(w, r)
		return
	}
	entries := []web.SitemapEntry{{Path: "/"}, {Path: "/privacy"}}
	for _, l := range f.currentNavLinks() {
		entries = append(entries, web.SitemapEntry{Path: l.Href})
	}
	for _, src := range f.sitemapSources {
		more, err := src.SitemapEntries(r.Context())
		if err != nil {
			f.logger.Error("site sitemap source failed", slog.String("feature", src.Name()))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		entries = append(entries, more...)
	}
	// 同じパスは1つにまとめ、更新日時がわかるものを優先する
	index := map[string]int{}
	var unique []web.SitemapEntry
	for _, e := range entries {
		if i, ok := index[e.Path]; ok {
			if e.LastMod.After(unique[i].LastMod) {
				unique[i].LastMod = e.LastMod
			}
			continue
		}
		index[e.Path] = len(unique)
		unique = append(unique, e)
	}
	var b strings.Builder
	b.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, e := range unique {
		b.WriteString("  <url><loc>")
		_ = xml.EscapeText(&b, []byte(f.siteURL+e.Path))
		b.WriteString("</loc>")
		if !e.LastMod.IsZero() {
			b.WriteString("<lastmod>" + e.LastMod.UTC().Format(time.RFC3339) + "</lastmod>")
		}
		b.WriteString("</url>\n")
	}
	b.WriteString("</urlset>\n")
	web.PublicCache(w, web.PublicCacheSeconds)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = io.WriteString(w, b.String())
}
