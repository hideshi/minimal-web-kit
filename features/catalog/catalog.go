// minimal-web-kit: bundled-feature catalog
package catalog

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/page"
	"minimal-web-kit/internal/web/richtext"
)

//go:embed migration.sql views/*.html static/*
var contentFS embed.FS

//go:embed migration.sql
var migrationSQL string

type Feature struct {
	web.PublicNavigation
	logger                  *slog.Logger
	store                   *Store
	admin                   features.Admin
	media                   features.Media
	publicPages, adminPages map[string]*template.Template
	layout                  *web.Layout
	extensions              []features.CatalogExtension
}

// extensionViews は、拡張（物販など）が公開の画面に足す部分を、項目ごとにまとめます。拡張が無ければ空です。
// 拡張が2つ以上あれば、登録の順につなげます。
func (f *Feature) extensionViews(ctx context.Context, items []Item) (map[int64]features.CatalogItemView, error) {
	views := map[int64]features.CatalogItemView{}
	if len(f.extensions) == 0 || len(items) == 0 {
		return views, nil
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	for _, ext := range f.extensions {
		got, err := ext.ItemViews(ctx, ids)
		if err != nil {
			return nil, err
		}
		for id, v := range got {
			prev := views[id]
			views[id] = features.CatalogItemView{Card: prev.Card + v.Card, Detail: prev.Detail + v.Detail}
		}
	}
	return views, nil
}

// AddCatalogExtension は、項目に欄を足す機能（例: 物販）の拡張を受け付けます。同じ名前の拡張は2つ受け付けません。
func (f *Feature) AddCatalogExtension(ext features.CatalogExtension) error {
	for _, e := range f.extensions {
		if e.ExtensionName() == ext.ExtensionName() {
			return fmt.Errorf("catalog extension %s is registered twice", ext.ExtensionName())
		}
	}
	f.extensions = append(f.extensions, ext)
	return nil
}

func NewFeature(logger *slog.Logger) *Feature {
	f := &Feature{logger: logger, media: features.NoMedia{}}
	if err := f.SetLayout(web.PublicLayout()); err != nil {
		panic(err)
	}
	return f
}
func (*Feature) Name() string { return "catalog" }
func Migrate(db *sql.DB) error {
	if _, err := db.Exec(migrationSQL); err != nil {
		return err
	}
	// 既存のDBに代表画像の列を足す。表を作り直さないため、複製は要らない
	var hasCover int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('catalog_items') WHERE name = 'cover_file'").Scan(&hasCover); err != nil {
		return err
	}
	if hasCover == 0 {
		if _, err := db.Exec("ALTER TABLE catalog_items ADD COLUMN cover_file TEXT"); err != nil {
			return err
		}
	}
	// 予約公開の列。NULL は「公開すればすぐ出る」で、既存の行の公開の状態を変えない
	var hasPublishAt int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('catalog_items') WHERE name = 'publish_at'").Scan(&hasPublishAt); err != nil {
		return err
	}
	if hasPublishAt == 0 {
		if _, err := db.Exec("ALTER TABLE catalog_items ADD COLUMN publish_at INTEGER"); err != nil {
			return err
		}
	}
	return nil
}
func (f *Feature) Init(db *sql.DB) error {
	// 呼び名（CATALOG_LABEL）が不正なら、値をログに出さずに起動を止める（CATALOG-INV-15）
	if err := web.CheckCatalogLabel(); err != nil {
		f.logger.Error("catalog label invalid", slog.String("reason", err.Error()))
		return err
	}
	if err := Migrate(db); err != nil {
		return err
	}
	f.store = NewStore(db)
	f.store.media = f.media
	return nil
}

// SetMedia は画像機能を受け取ります。
func (f *Feature) SetMedia(m features.Media) {
	f.media = m
	if f.store != nil {
		f.store.media = m
	}
}

// MediaIsPublic は、項目が公開ページと同じ条件で公開中で、その画像を使っているかを返します。
func (f *Feature) MediaIsPublic(ctx context.Context, key, file string) (bool, error) {
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil {
		return false, nil
	}
	return f.store.publishedCover(ctx, id, file)
}

// MediaReferences は、代表画像を持つ項目を返します。
func (f *Feature) MediaReferences(ctx context.Context) (map[string][]string, error) {
	return f.store.coverRefs(ctx)
}

// covers は、項目の代表画像をまとめて返します。見つからない画像は空のまま描きます。
func (f *Feature) covers(ctx context.Context, items []Item) (map[string]features.MediaImage, error) {
	var files []string
	for _, item := range items {
		if item.CoverFile != "" {
			files = append(files, item.CoverFile)
		}
	}
	images, err := f.media.Images(ctx, files)
	if images == nil {
		images = map[string]features.MediaImage{}
	}
	return images, err
}
func (*Feature) RegisterRoutes(*http.ServeMux, *web.SessionManager) {}
func (*Feature) NavLinks() []web.NavLink {
	return []web.NavLink{{Label: web.CatalogLabel(), Href: "/catalog"}}
}
func (*Feature) AdminNavLinks() []web.NavLink {
	return []web.NavLink{{Label: "カタログの管理", Href: "/admin/catalog"}}
}
func (f *Feature) SetLayout(layout web.Layout) error {
	pages, err := web.ParsePages(layout, contentFS, "list.html", "show.html")
	if err != nil {
		return err
	}
	f.publicPages = pages
	f.layout = &layout
	return nil
}
func (f *Feature) SetAdmin(admin features.Admin) error {
	pages, err := web.ParsePages(admin.Layout(), contentFS, "admin_list.html", "admin_form.html", "admin_delete.html", "admin_classifications.html", "admin_classification.html")
	if err != nil {
		return err
	}
	f.adminPages = pages
	f.admin = admin
	return nil
}
func (f *Feature) render(w http.ResponseWriter, status int, t *template.Template, name string, data map[string]any) {
	f.write(w, status, t, name, data, false)
}

// renderScripted は render と同じく描画し、成功したときだけ自サイトのJSを許すCSPにします（失敗した500は既定のまま）。
func (f *Feature) renderScripted(w http.ResponseWriter, status int, t *template.Template, name string, data map[string]any) {
	f.write(w, status, t, name, data, true)
}

func (f *Feature) write(w http.ResponseWriter, status int, t *template.Template, name string, data map[string]any, scripts bool) {
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, name, data); err != nil {
		f.fail(w)
		return
	}
	if scripts {
		web.AllowScripts(w)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}
func (f *Feature) fail(w http.ResponseWriter) {
	f.logger.Error("catalog operation failed", web.RequestIDAttr(w))
	http.Error(w, "Internal Server Error", 500)
}
func (f *Feature) result(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return true
	}
	if store.Busy(err) {
		web.WriteBusy(w)
	} else if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
	} else {
		f.fail(w)
	}
	return false
}

func parseFilter(r *http.Request) (Filter, page.Page, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return Filter{}, page.Page{}, ErrInvalidInput
	}
	pg, ok := page.Parse(r, 20, 5000)
	if !ok || len(q["q"]) > 1 || len(q["category"]) > 1 || len(q["page"]) > 1 || len(q["tag"]) > 20 {
		return Filter{}, pg, ErrInvalidInput
	}
	query, err := line(q.Get("q"), 200, false)
	if err != nil {
		return Filter{}, pg, err
	}
	f := Filter{Query: query}
	if raw := q.Get("category"); raw != "" {
		id, ok := form.ID(raw)
		if !ok {
			return f, pg, ErrInvalidInput
		}
		f.CategoryID = id
	}
	for _, raw := range q["tag"] {
		id, ok := form.ID(raw)
		if !ok {
			return f, pg, ErrInvalidInput
		}
		f.TagIDs = append(f.TagIDs, id)
	}
	slices.Sort(f.TagIDs)
	f.TagIDs = slices.Compact(f.TagIDs)
	return f, pg, nil
}
func filterURL(filter Filter, number int) string {
	q := url.Values{}
	if filter.Query != "" {
		q.Set("q", filter.Query)
	}
	if filter.CategoryID > 0 {
		q.Set("category", idString(filter.CategoryID))
	}
	for _, id := range filter.TagIDs {
		q.Add("tag", idString(id))
	}
	if number > 1 {
		q.Set("page", strconv.Itoa(number))
	}
	if len(q) == 0 {
		return "/catalog"
	}
	return "/catalog?" + q.Encode()
}
func (f *Feature) handleList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "HX-Request, HX-History-Restore-Request")
	filter, pg, err := parseFilter(r)
	if err != nil {
		http.Error(w, "Bad Request", 400)
		return
	}
	items, err := f.store.List(r.Context(), true, filter, pg.Limit(), pg.Offset())
	if !f.result(w, r, err) {
		return
	}
	items = page.Trim(&pg, items)
	if pg.Number >= 5000 {
		pg.Next = 0
	}
	categories, err := f.store.Classifications(r.Context(), "categories", true)
	if !f.result(w, r, err) {
		return
	}
	tags, err := f.store.Classifications(r.Context(), "tags", true)
	if !f.result(w, r, err) {
		return
	}
	invalidFilter := filter.CategoryID > 0 && !slices.ContainsFunc(categories, func(c Classification) bool { return c.ID == filter.CategoryID })
	for _, id := range filter.TagIDs {
		if !slices.ContainsFunc(tags, func(t Classification) bool { return t.ID == id }) {
			invalidFilter = true
		}
	}
	if invalidFilter {
		items = []Item{}
		pg.Prev = 0
		pg.Next = 0
	}
	data := map[string]any{"CatalogScriptURL": catalogScriptURL, "Title": web.CatalogLabel(), "Description": "公開中の" + web.CatalogLabel() + "です。", "CanonicalPath": "/catalog", "Items": items, "Filter": filter, "Page": pg}
	shown := filter
	if invalidFilter {
		// 公開候補に無い分類の指定は、存在しないものと同じ扱い（CATALOG-INV-1）。選択の状態は出さない
		shown.CategoryID, shown.TagIDs = 0, nil
	}
	data["QueryField"] = form.Field{ID: "catalog-q", Name: "q", Label: "キーワード", Type: "search", Value: filter.Query, MaxLength: 200}
	data["CategoryField"] = categoryFilterField(categories, shown.CategoryID)
	data["TagChoices"] = tagFilterChoices(tags, shown.TagIDs)
	if pg.Prev > 0 {
		data["PrevURL"] = filterURL(filter, pg.Prev)
	}
	if pg.Next > 0 {
		data["NextURL"] = filterURL(filter, pg.Next)
	}
	covers, err := f.covers(r.Context(), items)
	if !f.result(w, r, err) {
		return
	}
	data["Covers"] = covers
	views, err := f.extensionViews(r.Context(), items)
	if !f.result(w, r, err) {
		return
	}
	data["Extensions"] = views
	fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
	if fragment {
		f.render(w, 200, f.publicPages["list.html"], "results", data)
		return
	}
	f.AddNavigation(data)
	f.AddHeaderCounts(r, data)
	f.AddAnalytics(w, data)
	if f.layout.Data != nil {
		f.layout.Data(data)
	}
	// 全ページの応答だけ、htmxとcatalog.jsを読み込むため自サイトのJSを許す。
	f.renderScripted(w, 200, f.publicPages["list.html"], "layout", data)
}

// categoryFilterField は、公開一覧のカテゴリの選択欄です。
func categoryFilterField(categories []Classification, selected int64) form.Field {
	field := form.Field{ID: "catalog-category", Name: "category", Label: "カテゴリ", Options: []form.Option{{Value: "", Label: "すべて"}}}
	for _, c := range categories {
		field.Options = append(field.Options, form.Option{Value: idString(c.ID), Label: c.Name, Selected: c.ID == selected})
	}
	return field
}

// tagFilterChoices は、公開一覧のタグの選択肢です（横に並べて折り返す）。
func tagFilterChoices(tags []Classification, selected []int64) form.Choices {
	choices := form.Choices{ID: "catalog-tags", Name: "tag", Legend: "タグ（すべてに一致・20個まで）", Multiple: true, Inline: true, Empty: "公開中のタグはありません。"}
	for _, tag := range tags {
		choices.Options = append(choices.Options, form.Option{Value: idString(tag.ID), Label: tag.Name, Selected: slices.Contains(selected, tag.ID)})
	}
	return choices
}
func (f *Feature) handleShow(w http.ResponseWriter, r *http.Request) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	item, err := f.store.Get(r.Context(), id, true)
	if !f.result(w, r, err) {
		return
	}
	// 説明文（検索結果・SNSのカード）は、項目の本文の冒頭から作る。本文が空なら題名（CATALOG-INV-14）
	data := map[string]any{"Title": item.Title, "Description": richtext.Excerpt(item.Body, item.Title), "CanonicalPath": "/catalog/" + idString(id), "Item": item, "Paragraphs": richtext.LinkParagraphs(form.Paragraphs(item.Body))}
	covers, err := f.covers(r.Context(), []Item{item})
	if !f.result(w, r, err) {
		return
	}
	data["Cover"] = covers[item.CoverFile]
	views, err := f.extensionViews(r.Context(), []Item{item})
	if !f.result(w, r, err) {
		return
	}
	data["Extension"] = views[item.ID]
	f.AddNavigation(data)
	f.AddHeaderCounts(r, data)
	f.AddAnalytics(w, data)
	if f.layout.Data != nil {
		f.layout.Data(data)
	}
	f.render(w, 200, f.publicPages["show.html"], "layout", data)
}
func (f *Feature) SitemapEntries(ctx context.Context) ([]web.SitemapEntry, error) {
	// 本文の大きさに関係なく、公開IDと更新日時だけを取得する。
	rows, err := f.store.db.QueryContext(ctx, "SELECT i.id,i.updated_at FROM catalog_items i WHERE "+publicItem+" ORDER BY i.id DESC LIMIT 49000", f.store.now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []web.SitemapEntry{{Path: "/catalog"}}
	for rows.Next() {
		var id, at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		updated := time.Unix(at, 0)
		entries = append(entries, web.SitemapEntry{Path: "/catalog/" + idString(id), LastMod: updated})
		if updated.After(entries[0].LastMod) {
			entries[0].LastMod = updated
		}
	}
	return entries, rows.Err()
}

// catalogScriptURL は、公開一覧が読み込む catalog.js の版付きのURLです。ファイルは埋め込みなので、起動の後は変わりません。
// htmx は Core の /static/js/htmx.min.js（テンプレートの {{asset}}）を使います。
var catalogScriptURL = func() string {
	body, err := contentFS.ReadFile("static/catalog.js")
	if err != nil {
		panic(err)
	}
	return "/catalog/static/catalog.js?v=" + web.ContentVersion(body)
}()

func (f *Feature) RegisterIsolatedRoutes(mux *web.IsolatedMux) {
	mux.HandleFunc("GET /catalog", f.handleList)
	mux.HandleFunc("GET /catalog/{id}", f.handleShow)
	mux.Handle("GET /catalog/{rest...}", http.NotFoundHandler())
	mux.HandleFunc("GET /catalog/static/catalog.js", func(w http.ResponseWriter, r *http.Request) {
		body, err := contentFS.ReadFile("static/catalog.js")
		if err != nil {
			f.fail(w)
			return
		}
		web.VersionedCache(w, r, web.ContentVersion(body))
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(body)
	})
	if f.admin != nil {
		f.registerAdmin(mux)
	}
}
