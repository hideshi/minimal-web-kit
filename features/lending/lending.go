// minimal-web-kit: bundled-feature lending
package lending

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
)

//go:embed migration.sql
var migrationSQL string

//go:embed views/*.html
var viewsFS embed.FS

// 試作 E1: 貸出の記録の画面だけで読み込むJS（htmx は features/catalog/static と同じ固定の版の写し）。
//
//go:embed static/htmx.min.js static/lending.js
var staticFS embed.FS

var htmxURL, lendingScriptURL = scriptURL("htmx.min.js"), scriptURL("lending.js")

func scriptURL(name string) string {
	body, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		panic(err)
	}
	return "/lending/static/" + name + "?v=" + web.ContentVersion(body)
}

func (f *Feature) handleScript(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := staticFS.ReadFile("static/" + name)
		if err != nil {
			f.failed(w, r, err)
			return
		}
		web.VersionedCache(w, r, web.ContentVersion(body))
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(body)
	}
}

// Feature は同梱機能の備品の貸出（lending）です。備品の台帳・貸出伝票・貸出の明細を、自前の表で扱います。
// 全ての画面にログインが要ります。借りる人の呼び名に管理者認証のアカウントの一覧を使うので、federatedauth とは組み合わせられません。
// 業務記録（features/records）の表は読み書きしません。
type Feature struct {
	logger    *slog.Logger
	store     *Store
	admin     features.Admin
	directory features.AccountDirectory
	pages     map[string]*template.Template
	now       func() time.Time
}

func NewFeature(logger *slog.Logger) *Feature {
	return &Feature{logger: logger, now: time.Now}
}

func (f *Feature) Name() string { return "lending" }

// Init はマイグレーションを適用し、伝票と明細の食い違いを件数だけ警告します。
// 不変条件: LENDING-INV-15
func (f *Feature) Init(db *sql.DB) error {
	if _, err := db.Exec(migrationSQL); err != nil {
		return fmt.Errorf("lending migration: %w", err)
	}
	f.store = NewStore(db, f.now)
	n, err := f.store.Inconsistent(context.Background())
	if err != nil {
		return fmt.Errorf("lending check: %w", err)
	}
	if n > 0 {
		f.logger.Warn("lending slips disagree with their lines", slog.Int("count", n))
	}
	return nil
}

// RegisterRoutes はCoreの経路に何も登録しません。
func (f *Feature) RegisterRoutes(mux *http.ServeMux, sm *web.SessionManager) {}

// SetAdmin は管理者認証を受け取り、画面のテンプレートを解析します。
func (f *Feature) SetAdmin(admin features.Admin) error {
	pages, err := web.ParsePages(admin.Layout(), viewsFS, pageNames...)
	if err != nil {
		return err
	}
	f.admin, f.pages = admin, pages
	return nil
}

// SetAccountDirectory はアカウントの一覧を受け取ります。不変条件: LENDING-INV-1
func (f *Feature) SetAccountDirectory(d features.AccountDirectory) { f.directory = d }

// AdminNavLinks は、全てのロールのナビに「備品の貸出」を加えます。
func (f *Feature) AdminNavLinks() []web.NavLink {
	return []web.NavLink{{Label: "備品の貸出", Href: root, AllRoles: true}}
}

// Purge は保持期間を過ぎた伝票を消します。
func (f *Feature) Purge(ctx context.Context) error { return f.store.Purge(ctx) }

// PrivacyNotices は、貸出の機能で保存する情報を、ログイン後の画面に載せます。社内の人の情報なので公開のポリシーには載せません。
// docs/data-inventory.md の15節と揃えます。不変条件: LENDING-INV-18
func (f *Feature) PrivacyNotices() []web.PrivacyNotice {
	return []web.PrivacyNotice{{
		Title:    "備品の貸出で保存する情報",
		Internal: true,
		Lead:     "ログインして備品の貸出を使う人について、次の情報を保存します。借りる人の呼び名と借りた備品は、本人と担当者（サイト管理者・システム管理者）に見えます。ほかの人には、備品が貸出中かどうかだけが見えます。アカウントを削除しても、保持の期間までは残ります。",
		Rows: []web.PrivacyRow{
			{Kind: "貸出", Items: "借りる人と記録した人のアカウントID、備品、返却の予定日、貸出・返却・取消の日時", Purpose: "備品の貸出の管理", Retention: "返却の後1年、取消の後30日。返却していない貸出は返却まで"},
		},
	}}
}
