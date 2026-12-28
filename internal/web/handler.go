package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web/form"
)

//go:embed views/*.html static/*
var embeddedFS embed.FS

// contentFS は、テンプレートと /static/ のファイルです。テストでは、キットに無いテーマ（static/css/theme.css）の
// ある場合を確かめるために差し替えます。
var contentFS fs.FS = embeddedFS

type Handler struct {
	store     store.SessionStore
	sm        *SessionManager
	templates map[string]*template.Template
	logger    *slog.Logger
	navLinks  func() []NavLink
	header    []NavLink
	layout    *Layout
	privacy   []PrivacyNotice
	AnalyticsSlot
	HeaderCountSlot
	contact  *ContactLink
	fallback http.Handler
	taken    func(path string) bool
	// home は、トップページを固定ページで描く関数です（HOME_PAGE_SLUG があるときだけ。docs/domain/pages.md の PAGES-INV-15）
	home func(w http.ResponseWriter, r *http.Request) bool
}

// SetHome は、GET / で先に試す関数を設定します。描かなかったら（偽）、今のトップ（独自のトップかBase）を返します。
// 設定すると、/ はセッションを通さず、中身によらず no-store で返します（PAGES-INV-16）。経路を作る前に呼びます。
func (h *Handler) SetHome(serve func(w http.ResponseWriter, r *http.Request) bool) { h.home = serve }

// homeRoot は、トップページの固定ページを先に試し、描かなければ root を返します。応答は no-store にします。
func homeRoot(serve func(w http.ResponseWriter, r *http.Request) bool, root http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nw := &noStoreWriter{ResponseWriter: w}
		if serve(nw, r) {
			return
		}
		root(nw, r)
	}
}

// noStoreWriter は、最初の書き出しの時点で Cache-Control を no-store に設定し直します。
// 下の処理（Siteの PublicCache 等）が先に public を設定しても、上書きされます。
type noStoreWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *noStoreWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		w.Header().Set("Cache-Control", "no-store, max-age=0")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *noStoreWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *noStoreWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// corePages はCoreが描画する画面です。
var corePages = []string{"index.html", "privacy.html", "confirm_delete.html"}

func NewHandler(s store.SessionStore, sm *SessionManager, logger *slog.Logger) (*Handler, error) {
	tmplMap := make(map[string]*template.Template)

	for _, page := range corePages {
		t, err := ParseWithComponents(contentFS, "views/layout.html", "views/"+page)
		if err != nil {
			return nil, fmt.Errorf("parse template %q: %w", page, err)
		}
		tmplMap[page] = t
	}

	return &Handler{
		store:     s,
		sm:        sm,
		templates: tmplMap,
		logger:    logger,
	}, nil
}

// IsolatedMux は、CoreのCSRF検査とセッション解決を通さない独立経路を登録するためのものです。
// 独立経路の認証・CSRF・Origin検査は、登録した機能自身が実装します。
type IsolatedMux struct {
	routes []isolatedRoute
}

type isolatedRoute struct {
	pattern  string
	handler  http.Handler
	maxBytes int64 // 0なら全体の既定の上限
}

func (m *IsolatedMux) Handle(pattern string, handler http.Handler) {
	m.routes = append(m.routes, isolatedRoute{pattern: pattern, handler: handler})
}

func (m *IsolatedMux) HandleFunc(pattern string, handler http.HandlerFunc) {
	m.Handle(pattern, handler)
}

// HandleLimited は、本文の上限を決めた経路を登録します（ほかのサーバーからの通知等）。
// 上限は全体の既定より広くても狭くてもよく、ハンドラの前に掛かります。超えた本文を読むと *http.MaxBytesError になります。
func (m *IsolatedMux) HandleLimited(pattern string, maxBytes int64, handler http.HandlerFunc) {
	m.routes = append(m.routes, isolatedRoute{pattern: pattern, handler: handler, maxBytes: maxBytes})
}

// HandleUpload は、全体の本文の上限より大きい本文を受ける経路を登録します（ファイルの送信等）。
// 上限は認証より前に掛かるため、ハンドラは認証を通してから本文を読みます（features.Admin の Upload）。
func (m *IsolatedMux) HandleUpload(pattern string, maxBytes int64, handler http.HandlerFunc) {
	m.routes = append(m.routes, isolatedRoute{pattern: pattern, handler: handler, maxBytes: maxBytes})
}

// Patterns は登録された経路のパターン（例: "GET /admin/news/{id}"）を登録順に返します。
// 全画面の検査など、テストで経路を列挙するために使います。
func (m *IsolatedMux) Patterns() []string {
	patterns := make([]string, len(m.routes))
	for i, r := range m.routes {
		patterns[i] = r.pattern
	}
	return patterns
}

// Routes はCoreのルーティングを構築し、登録されたFeatureのルートを合成します。
func (h *Handler) Routes(rootHandler http.HandlerFunc, registerFeatures func(mux *http.ServeMux, sm *SessionManager)) http.Handler {
	handler, err := h.RoutesWithIsolated(rootHandler, registerFeatures, nil)
	if err != nil {
		panic(err)
	}
	return handler
}

// RoutesWithIsolated は Routes に加えて、独立経路を合成します。
// 独立経路はCoreの経路より優先されます。CoreやFeatureの経路と同じパターンを登録した場合はエラーを返します。
func (h *Handler) RoutesWithIsolated(rootHandler http.HandlerFunc, registerFeatures func(mux *http.ServeMux, sm *SessionManager), registerIsolated func(mux *IsolatedMux)) (handler http.Handler, err error) {
	defer func() {
		// ServeMuxはパターンの衝突をpanicで通知するため、起動時エラーに変換する
		if rvr := recover(); rvr != nil {
			handler, err = nil, fmt.Errorf("register routes: %v", rvr)
		}
	}()

	appMux := http.NewServeMux()

	// ルートパス（GET /）：Featureが独自トップ画面を提供する場合はそれを使い、なければBaseデフォルト画面
	// トップページの指定があれば、先に固定ページを試す。/privacy の扱いは、今の独自トップの有無（rootHandler）だけで決める
	root := rootHandler
	if root == nil {
		root = h.handleIndex
	}
	if h.home != nil {
		root = homeRoot(h.home, root)
	}
	appMux.HandleFunc("GET /{$}", root)

	// Coreルート
	appMux.HandleFunc("GET /privacy", func(w http.ResponseWriter, r *http.Request) {
		h.handlePrivacy(w, r, rootHandler != nil)
	})
	appMux.HandleFunc("GET /account/delete-confirm", h.handleDeleteConfirm)
	appMux.HandleFunc("POST /account/delete-all", h.handleDeleteAll)

	// 各Feature（自作機能や追加モジュール）のルートを合成
	if registerFeatures != nil {
		registerFeatures(appMux, h.sm)
	}

	appHandler := CSRFProtect(h.sm)(appMux)
	sessionHandler := h.sm.ResolveOwner(appHandler)
	appHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Siteの公開ページは既存Cookieも照合せず、アクセス時刻も更新しない。
		// トップページの指定があるときは、/ も同じく照合しない（PAGES-INV-16）
		get := r.Method == http.MethodGet || r.Method == http.MethodHead
		if get && ((rootHandler != nil && (r.URL.Path == "/" || r.URL.Path == "/privacy")) || (h.home != nil && r.URL.Path == "/")) {
			appMux.ServeHTTP(w, r)
			return
		}
		sessionHandler.ServeHTTP(w, r)
	})

	rootMux := http.NewServeMux()

	staticFS, err := fs.Sub(contentFS, "static")
	if err != nil {
		panic(err)
	}
	static := http.StripPrefix("/static/", http.FileServer(http.FS(staticFS)))
	rootMux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		staticCache(w, r)
		videoResponse(w, strings.TrimPrefix(r.URL.Path, "/static/"))
		static.ServeHTTP(w, r)
	}))
	// /favicon.ico を直接取りに来るブラウザ・クローラ向けに、PNGのアイコンを返す（404のログを増やさない）
	rootMux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		PublicCache(w, staticCacheSeconds)
		http.ServeFileFS(w, r, staticFS, "img/favicon-32.png")
	})
	rootMux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// どの経路にも当たらないGET・HEADは、受け皿（固定ページ等）に渡す。セッションは照合しない。
		// 405（同じパスの別メソッドの経路がある）もパターンが空になるため、GET・HEADだけに限る。
		if h.fallback != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			if _, pattern := appMux.Handler(r); pattern == "" {
				h.fallback.ServeHTTP(w, r)
				return
			}
		}
		appHandler.ServeHTTP(w, r)
	}))
	h.taken = func(path string) bool {
		req, err := http.NewRequest(http.MethodGet, path, nil)
		if err != nil {
			return true
		}
		if _, pattern := rootMux.Handler(req); pattern != "/" {
			return true
		}
		_, pattern := appMux.Handler(req)
		return pattern != ""
	}

	bodyLimits := map[string]int64{}
	if registerIsolated != nil {
		isolated := &IsolatedMux{}
		registerIsolated(isolated)
		for _, route := range isolated.routes {
			// Core・Featureの経路との衝突を検出するため、到達しない形でappMuxにも登録する
			appMux.Handle(route.pattern, http.NotFoundHandler())
			rootMux.Handle(route.pattern, route.handler)
			if route.maxBytes > 0 {
				bodyLimits[route.pattern] = route.maxBytes
			}
		}
	}

	handler = rootMux
	if h.counts != nil {
		handler = noCacheHTML(handler)
	}
	handler = AccessLog(h.logger)(handler)
	handler = maxBytesByRoute(rootMux, bodyLimits, defaultMaxBody)(handler)
	handler = SecurityHeaders(handler)
	if h.sm != nil && h.sm.secureFlag {
		handler = HSTS(handler)
	}
	handler = Recoverer(h.logger)(handler)
	handler = RequestID(handler)

	return handler, nil
}

// NavLink は、有効な機能が共通のナビゲーションに足すリンクです（例: お知らせ機能の「お知らせ」）。
type NavLink struct {
	Label string
	Href  string
	// AdminOnly は、管理画面のナビで、システム管理者にだけ出すリンクに付ける（例: お問い合わせの受信箱）
	AdminOnly bool
	// AllRoles は、管理画面のナビで、一般ユーザーにも出すリンクに付ける。既定では出さない
	AllRoles bool
}

// NavVisible は、管理画面のナビにリンクを出すかを返します。
// manageSite は各機能の管理画面を使えるか、admin はシステム管理者かです。
func NavVisible(l NavLink, manageSite, admin bool) bool {
	if l.AdminOnly {
		return admin
	}
	return manageSite || l.AllRoles
}

// ContactLink は、お問い合わせの行き先です。外部のフォームか、サイトの中のフォーム（お問い合わせ機能）のどちらか1つです。
type ContactLink struct {
	Href     string
	External bool // 外部のフォーム（新しいタブで開き、プライバシーポリシーに外部フォームの節を出す）
}

// PrivacyNotice は、機能が保存する情報を、プライバシーポリシーの画面で説明するための節です。
type PrivacyNotice struct {
	Title string // 節の見出し（例: "管理画面のアカウントで保存する情報"）
	Lead  string // 節の説明（任意）
	Rows  []PrivacyRow
	// Internal は、ログインして使う人（社内の人）の情報に付ける。公開の /privacy には載せず、ログイン後の画面に出す
	Internal bool
	// UsesSession は、閲覧者の匿名セッションの Cookie を使う機能の節に付ける。Site の /privacy の「Cookie を発行しない」の文を合わせ、破棄の画面への案内を出す
	UsesSession bool
}

// PrivacyRow は、PrivacyNotice の表の1行です。内容は docs/data-inventory.md と揃えます。
type PrivacyRow struct {
	Kind, Items, Purpose, Retention string
}

// SetFallback は、どの経路にも当たらなかったGET・HEADを受ける処理（受け皿）を設定します。経路を作る前に呼びます。
// 受け皿はCoreのセッションの照合を通りません（公開ページ用）。
func (h *Handler) SetFallback(fallback http.Handler) {
	h.fallback = fallback
}

// RouteTaken は、GET path がCoreか機能の経路に当たるかを返します（受け皿に落ちるなら false）。経路を作った後に使います。
func (h *Handler) RouteTaken(path string) bool {
	if h.taken == nil {
		return true
	}
	return h.taken(path)
}

// SetContactLink は、お問い合わせの行き先を設定します。外部のフォームのとき、プライバシーポリシーに外部フォームの節を出します。
func (h *Handler) SetContactLink(link ContactLink) {
	h.contact = &link
}

// SetPrivacyNotices は、プライバシーポリシーの画面に載せる、機能が保存する情報を設定します。起動時に1回だけ呼びます。
func (h *Handler) SetPrivacyNotices(notices []PrivacyNotice) {
	h.privacy = notices
}

// SetNavLinks は、Coreの画面のナビゲーションに表示する機能のリンクを設定します。起動時に1回だけ呼びます。
func (h *Handler) SetNavLinks(links func() []NavLink) {
	h.navLinks = links
}

// SetHeaderLinks は、公開の画面のヘッダーでメニューの外に置くリンクを設定します。起動時に1回だけ呼びます。
func (h *Handler) SetHeaderLinks(links []NavLink) {
	h.header = links
}

// Layout は、サイト全体のヘッダー・フッターを持つレイアウトです（例: Siteが提供する）。
// 設定すると、Coreの画面や他の機能の公開ページも、このレイアウトの中に本文を差し込んで描画します。
type Layout struct {
	FS   fs.FS
	File string // {{define "layout"}} を含むファイル。本文は {{template "content" .}} で差し込む
	// Data は、レイアウトが必要とする値（ナビのリンク、公開URL、既定の説明文等）を data に加えます。
	// 画面が設定済みの値は上書きしません。
	Data func(data map[string]any)
	// SiteURL は、公開するサイトのURL（例: https://example.com。末尾の / 無し）です。空なら絶対URLを作れません。
	SiteURL string
}

// PublicLayout は、Siteが無いときの公開ページのレイアウトです。機能の予備のレイアウトに使います。
func PublicLayout() Layout { return Layout{FS: contentFS, File: "views/public_layout.html"} }

// ParsePages は、names の各ファイル（fsys の views/ の下）を、レイアウトと共通の画面部品と一緒に解析します。
// 戻り値のキーはファイル名（例: "admin_list.html"）。1つでも失敗したらエラーを返します。
func ParsePages(layout Layout, fsys fs.FS, names ...string) (map[string]*template.Template, error) {
	pages := make(map[string]*template.Template, len(names))
	for _, name := range names {
		t, err := ParsePage(layout, fsys, "views/"+name)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		pages[name] = t
	}
	return pages, nil
}

// ParsePage は、共通の画面部品・レイアウト・本文のテンプレートを1つに解析します。
func ParsePage(layout Layout, contentFS fs.FS, contentFiles ...string) (*template.Template, error) {
	t, err := ParseWithComponents(layout.FS, layout.File)
	if err != nil {
		return nil, err
	}
	if t, err = t.ParseFS(contentFS, contentFiles...); err != nil {
		return nil, err
	}
	// 本文で足した定義（content・page_head・script 等）も確かめる
	if err := checkTemplates(t); err != nil {
		return nil, err
	}
	return t, nil
}

// SetLayout は、Coreの画面をサイト全体のレイアウトで描画するようにします。起動時に1回だけ呼びます。
func (h *Handler) SetLayout(layout Layout) error {
	for _, page := range corePages {
		t, err := ParsePage(layout, contentFS, "views/"+page)
		if err != nil {
			return fmt.Errorf("parse template %q with layout: %w", page, err)
		}
		h.templates[page] = t
	}
	h.layout = &layout
	return nil
}

// componentFuncs は部品に値を渡すための関数。confirm は削除の確認の操作の並び（confirm-actions）の値を作る:
// {{template "confirm-actions" (confirm "/admin/x/1/delete" "/admin/x/1" .CSRFToken)}}
// asset は /static/ のファイルの版付きの URL を作る: {{asset "js/combobox.js"}}（引数は文字列だけ。解析時に実在を確かめる）
// navCurrent はナビのリンクの aria-current の値を返す（NavCurrent を参照）
// headerCount はヘッダーのリンクに添える閲覧者ごとの数を返す（無ければ nil。HeaderCountSlot を参照）
// siteName はサイトの名前（SITE_NAME。未設定なら minimal-web-kit）を返す
// catalogLabel・catalogListLabel は公開ページに出すカタログの呼び名と、その一覧の呼び名（CATALOG_LABEL。未設定なら「カタログ」「カタログの一覧」）を返す
var componentFuncs = template.FuncMap{
	"confirm": func(action, back, csrfToken string) form.Confirm {
		return form.Confirm{Action: action, Back: back, CSRFToken: csrfToken}
	},
	"listHeader": func(title string, notice any, actions ...form.ActionLink) form.ListHeader {
		return form.ListHeader{Title: title, Notice: notice, Actions: actions}
	},
	"primaryAction": func(label, href string) form.ActionLink {
		return form.ActionLink{Label: label, Href: href, Primary: true}
	},
	"linkAction": func(label, href string) form.ActionLink {
		return form.ActionLink{Label: label, Href: href}
	},
	"postButton": form.NewPostButton,
	"publishActions": func(toggle form.PostButton, deleteHref string) form.PublishActions {
		return form.PublishActions{Toggle: toggle, DeleteHref: deleteHref}
	},
	"primaryButton":    form.PrimaryButton,
	"rowName":          form.RowName,
	"hiddenField":      form.HiddenInput,
	"asset":            AssetURL,
	"themeStylesheet":  themeStylesheet,
	"siteName":         SiteName,
	"catalogLabel":     CatalogLabel,
	"catalogListLabel": CatalogListLabel,
	"navCurrent":       NavCurrent,
	"headerCount":      headerCount,
}

// ParseWithComponents は、共通の画面部品（views/components.html の notice・error・pagination・field・choices・
// confirm-actions・combobox・static-head）と、機能のテンプレートを1つにまとめて解析します。機能は自分の embed.FS とファイル名を渡します。
// asset の引数の誤りと static-head の定義し直しは、ここでエラーにします（実行しない分岐の中も含む）。
func ParseWithComponents(fsys fs.FS, patterns ...string) (*template.Template, error) {
	t, err := template.New("components").Funcs(componentFuncs).ParseFS(contentFS, "views/components.html")
	if err != nil {
		return nil, err
	}
	if t, err = t.ParseFS(fsys, patterns...); err != nil {
		return nil, err
	}
	if err := checkTemplates(t); err != nil {
		return nil, err
	}
	return t, nil
}

func (h *Handler) Render(w http.ResponseWriter, page string, data any) {
	if m, ok := data.(map[string]any); ok {
		if h.contact != nil {
			m["Contact"] = h.contact
		}
		if h.navLinks != nil {
			m["NavLinks"] = h.navLinks()
		}
		if len(h.header) > 0 {
			m["HeaderLinks"] = h.header
		}
		if h.layout != nil && h.layout.Data != nil {
			h.layout.Data(m)
		}
	}
	tmpl, ok := h.templates[page]
	if !ok {
		h.logger.Error("template not found", slog.String("page", page))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		h.logger.Error("template render failed", slog.String("page", page))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (h *Handler) handleIndex(w http.ResponseWriter, r *http.Request) {
	ownerID := GetOwnerID(r.Context())
	maskedOwnerID := "（セッション未発行・Cookie不要閲覧中）"
	if len(ownerID) >= 8 {
		maskedOwnerID = string(ownerID[:8]) + "..."
	}

	data := map[string]any{
		"Title":         "minimal-web-kit ホーム",
		"CanonicalPath": "/",
		"MaskedOwnerID": maskedOwnerID,
		"CSRFToken":     GetCSRFToken(r.Context()),
	}
	h.AddAnalytics(w, data)
	h.AddHeaderCounts(r, data)
	h.Render(w, "index.html", data)
}

func (h *Handler) handlePrivacy(w http.ResponseWriter, r *http.Request, siteMode bool) {
	if siteMode {
		// Siteの /privacy はセッションを照合せず、誰が開いても同じ内容のため、キャッシュしてよい
		PublicCache(w, PublicCacheSeconds)
	}
	data := map[string]any{
		"Title":         "プライバシーポリシー",
		"Description":   "このサイトで保存する情報、アクセスの記録、お問い合わせで提供される情報の扱いと、免責事項について説明します。",
		"CanonicalPath": "/privacy",
		"SiteMode":      siteMode,
		"Notices":       h.privacy,
		"UsesSession":   slices.ContainsFunc(h.privacy, func(n PrivacyNotice) bool { return n.UsesSession }),
		"Contact":       h.contact,
		"CSRFToken":     GetCSRFToken(r.Context()),
	}
	h.AddAnalytics(w, data)
	h.AddHeaderCounts(r, data)
	h.Render(w, "privacy.html", data)
}

func (h *Handler) handleDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	ownerID := GetOwnerID(r.Context())
	hasSession := ownerID != ""

	data := map[string]any{
		"Title":      "セッション破棄の確認",
		"HasSession": hasSession,
		"Confirm":    form.Confirm{Action: "/account/delete-all", Back: "/", CSRFToken: GetCSRFToken(r.Context()), Submit: "はい、破棄します"},
	}
	h.AddHeaderCounts(r, data)
	h.Render(w, "confirm_delete.html", data)
}

func (h *Handler) handleDeleteAll(w http.ResponseWriter, r *http.Request) {
	ownerID := GetOwnerID(r.Context())
	if ownerID != "" {
		if err := h.store.DeleteAllData(r.Context(), ownerID); err != nil {
			h.logger.Error("delete user data failed")
			http.Error(w, "データ削除に失敗しました", http.StatusInternalServerError)
			return
		}
	}

	h.sm.ClearSessionCookie(w)
	// ログ契約: 削除ログにも owner_id を残さない
	h.logger.Info("user data purged from active database")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
