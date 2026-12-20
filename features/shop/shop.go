// minimal-web-kit: bundled-feature shop
package shop

import (
	"database/sql"
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
)

//go:embed migration.sql
var migrationSQL string

// Feature は同梱機能の物販（shop）です。カタログの項目に価格などの販売条件を足し、
// カート、Stripe の決済、注文の管理、送料の表、注文に関するメールを扱います。
// 届け先の氏名・住所・メールアドレス・電話番号は保存せず、要るときに Stripe から読みます。
type Feature struct {
	logger *slog.Logger
	cfg    Config
	store  *Store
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
	return nil
}

// RegisterRoutes はCoreの経路に何も登録しません。
func (f *Feature) RegisterRoutes(mux *http.ServeMux, sm *web.SessionManager) {}

// catalogExtension は、カタログの項目に販売条件の欄を足す拡張です。
type catalogExtension struct{}

func (catalogExtension) ExtensionName() string { return "shop" }

// CatalogExtension は、カタログに渡す拡張を返します。
func (f *Feature) CatalogExtension() features.CatalogExtension { return catalogExtension{} }

// MissingCatalog は、カタログが無い構成で起動を止めるエラーです。
func (f *Feature) MissingCatalog() error { return errNoCatalog }
