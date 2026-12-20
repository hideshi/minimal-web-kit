// minimal-web-kit: bundled-feature shop
package shop

import (
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
)

//go:embed migration.sql
var migrationSQL string

//go:embed views/admin_*.html
var adminFS embed.FS

// Feature は同梱機能の物販（shop）です。カタログの項目に価格などの販売条件を足し、
// カート、Stripe の決済、注文の管理、送料の表、注文に関するメールを扱います。
// 届け先の氏名・住所・メールアドレス・電話番号は保存せず、要るときに Stripe から読みます。
type Feature struct {
	logger *slog.Logger
	cfg    Config
	store  *Store
	ext    *catalogExtension
	// admin は管理者認証の口です。管理者認証が無い構成では nil（管理画面の経路を登録しない）。
	admin      features.Admin
	adminPages map[string]*template.Template
}

func NewFeature(logger *slog.Logger) *Feature { return &Feature{logger: logger} }

func (f *Feature) Name() string { return "shop" }

// Init は設定を読み、マイグレーションを適用します。設定に不備があれば起動を止めます。
// 不変条件: SHOP-INV-47
func (f *Feature) Init(db *sql.DB) error {
	cfg, err := LoadConfig(os.Getenv)
	if err != nil {
		return err
	}
	if _, err := db.Exec(migrationSQL); err != nil {
		return fmt.Errorf("shop migration: %w", err)
	}
	f.cfg = cfg
	f.store = NewStore(db)
	if f.ext, err = newCatalogExtension(f.store); err != nil {
		return fmt.Errorf("shop views: %w", err)
	}
	return nil
}

// RegisterRoutes はCoreの経路に何も登録しません。
func (f *Feature) RegisterRoutes(mux *http.ServeMux, sm *web.SessionManager) {}

// AdminNavLinks は、管理画面のナビに「送料の管理」を足します（注文の管理は TASK-11 で足す）。
func (*Feature) AdminNavLinks() []web.NavLink {
	return []web.NavLink{{Label: "送料の管理", Href: "/admin/shop/methods"}}
}

// SetAdmin は管理者認証を受け取り、管理画面のテンプレートを読みます。
func (f *Feature) SetAdmin(admin features.Admin) error {
	pages, err := web.ParsePages(admin.Layout(), adminFS, "admin_shipping.html", "admin_method.html", "admin_classes.html", "admin_class.html",
		"admin_zones.html", "admin_zone.html", "admin_zone_preset.html", "admin_rates.html")
	if err != nil {
		return err
	}
	f.adminPages = pages
	f.admin = admin
	return nil
}

// RegisterIsolatedRoutes は、管理画面の経路を独立経路に登録します（公開の経路はカートの作業で足す）。
func (f *Feature) RegisterIsolatedRoutes(mux *web.IsolatedMux) {
	if f.admin != nil {
		f.registerAdmin(mux)
	}
}

// CatalogExtension は、カタログに渡す拡張を返します（catalogext.go）。
func (f *Feature) CatalogExtension() features.CatalogExtension { return f.ext }

// MissingCatalog は、カタログが無い構成で起動を止めるエラーです。
func (f *Feature) MissingCatalog() error { return errNoCatalog }
