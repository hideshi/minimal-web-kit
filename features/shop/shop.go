// minimal-web-kit: bundled-feature shop
package shop

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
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
	// PublicNavigation は、公開の画面（カート）のメニュー・お問い合わせ・ヘッダーのリンクです。
	web.PublicNavigation
	logger *slog.Logger
	cfg    Config
	store  *Store
	ext    *catalogExtension
	// admin は管理者認証の口です。管理者認証が無い構成では nil（管理画面の経路を登録しない）。
	admin      features.Admin
	adminPages map[string]*template.Template
	// sm は匿名のセッションです。カートの経路だけが使います（RegisterRoutes で受け取る）。
	sm          *web.SessionManager
	layout      web.Layout
	publicPages map[string]*template.Template
	// clock は試験で時刻を固定するときだけ設定します。nil なら今の時刻です。
	clock func() time.Time
	// random は注文番号の乱数の読み手です（R-12）。nil なら crypto/rand です。
	random io.Reader
	// stripe は Stripe の API の呼び手です（Init で作る）。stripeTimeout は試験が差し替えた時間切れ（0 なら既定）です。
	stripe        *stripeClient
	stripeTimeout time.Duration
	// mailer は、選んだ送信サービスの呼び手です。メールを送らない設定なら nil です。mailTimeout は試験が差し替えた時間切れ（0 なら既定）です。
	mailer      mailClient
	mailTimeout time.Duration
	// mailBlocked は、鍵か設定の誤りでメールが止まっていることを、もう記録したかです（プロセスの中だけ。SHOP-INV-90）。
	mailBlocked atomic.Bool
	// checkoutLocks は、所有者ごとに決済の開始を1つずつにする排他です（SHOP-INV-55。プロセスの中だけ）。
	// 使っている間だけ所有者の欄を持ち、使い終えたら消す（数が増え続けず、違う所有者どうしは待たない）
	checkoutMu sync.Mutex
	lockWait   time.Duration // 試験が差し替えた待つ時間（0 なら既定）
	// checkoutDeadline は、試験が差し替えた「決済へ進む」全体の期限（0 なら既定）
	checkoutDeadline time.Duration
	checkoutLocks    map[string]*ownerLock
	// sweepDeadline は、試験が差し替えた、期限切れの注文の照会の全体の期限（0 なら既定）
	sweepDeadline time.Duration
	// retentionNoticed は、起動の時の片づけで、保持の日数で消す対象を記録に出したかです。次の回から消す（Q-81）。片づけは1つずつしか走らない
	retentionNoticed bool
	// compareDeadline は、試験が差し替えた、送り状番号の照らし合わせの全体の期限（0 なら既定）
	compareDeadline time.Duration
	// beforeOrderSave は、試験が注文の保存の直前に挟む処理（nil なら何もしない）
	beforeOrderSave func()
}

// TestHooks は、試験が差し替える時刻・乱数・Stripe の時間切れです（design.md の DD-2 の R-12 と「試験のための入口」）。
// 製品のコードは使いません。空の欄は差し替えません。
type TestHooks struct {
	Now           func() time.Time
	Random        io.Reader
	StripeTimeout time.Duration
	// MailTimeout は、送信サービスへの1回の要求の時間切れです（0 なら既定）。Init の前に入れます。
	MailTimeout time.Duration
	// LockWait は、同じ所有者の前の「決済へ進む」を待つ時間です（0 なら既定）。
	LockWait time.Duration
	// CheckoutDeadline は、「決済へ進む」全体の期限です（0 なら既定）。
	CheckoutDeadline time.Duration
	// SweepDeadline は、期限切れの注文の照会（定期の片づけ）の全体の期限です（0 なら既定）。
	SweepDeadline time.Duration
	// CompareDeadline は、送り状番号の照らし合わせで Stripe から読む全体の期限です（0 なら既定）。
	CompareDeadline time.Duration
	// BeforeOrderSave は、注文の編集で、送り状番号の照らし合わせの後、保存の前に呼びます。
	BeforeOrderSave func()
}

// SetTestHooks は、試験のための差し替えを入れます。Init の前でも後でも呼べます。
func (f *Feature) SetTestHooks(h TestHooks) {
	if h.Now != nil {
		f.clock = h.Now
	}
	if h.Random != nil {
		f.random = h.Random
	}
	if h.MailTimeout > 0 {
		f.mailTimeout = h.MailTimeout
	}
	if h.LockWait > 0 {
		f.lockWait = h.LockWait
	}
	if h.CheckoutDeadline > 0 {
		f.checkoutDeadline = h.CheckoutDeadline
	}
	if h.CompareDeadline > 0 {
		f.compareDeadline = h.CompareDeadline
	}
	if h.SweepDeadline > 0 {
		f.sweepDeadline = h.SweepDeadline
	}
	if h.BeforeOrderSave != nil {
		f.beforeOrderSave = h.BeforeOrderSave
	}
	if h.StripeTimeout > 0 {
		f.stripeTimeout = h.StripeTimeout
		if f.stripe != nil {
			f.stripe.http.Timeout = h.StripeTimeout
		}
	}
}

func NewFeature(logger *slog.Logger) *Feature {
	f := &Feature{logger: logger}
	if err := f.SetLayout(web.PublicLayout()); err != nil {
		panic(err)
	}
	return f
}

// SetLayout は、公開の画面（カート）をサイトのレイアウトで描くようにします。
func (f *Feature) SetLayout(layout web.Layout) error {
	pages, err := web.ParsePages(layout, viewsFS, "cart.html", "cart_add.html", "cart_message.html", "thanks.html")
	if err != nil {
		return err
	}
	f.publicPages, f.layout = pages, layout
	return nil
}

// HeaderLinks は、公開の画面のヘッダーに「カート」のリンクを置きます。点数は HeaderCounts が添えます。
// 不変条件: SHOP-INV-12
func (*Feature) HeaderLinks() []web.NavLink {
	return []web.NavLink{{Label: "カート", Href: "/cart"}}
}

// HeaderCounts は、「カート」のリンクに、閲覧者のカートの点数（数量の合計）を添えます。商品の名前や額は出しません。
// 不変条件: SHOP-INV-12
func (f *Feature) HeaderCounts() []web.HeaderCount {
	return []web.HeaderCount{{Href: "/cart", Unit: "点", Read: func(ctx context.Context, owner store.OwnerID) (int, error) {
		return f.store.CartCount(ctx, string(owner))
	}}}
}

func (f *Feature) Name() string { return "shop" }

// Init は設定を読み、マイグレーションを適用します。設定に不備があれば起動を止めます。
// 不変条件: SHOP-INV-47
func (f *Feature) Init(db *sql.DB) error {
	cfg, err := LoadConfig(os.Getenv)
	if err != nil {
		// 理由は設定の名前と形だけで、値とパスを含まない（ほかの機能と同じ出し方）
		f.logger.Error("shop config invalid", slog.String("reason", err.Error()))
		return err
	}
	if cfg.OriginDiffersFromSite {
		// 本番でこのままだと、カートへの送信が全部拒まれる（RR-6）。値は出さず、設定の名前だけを書く
		f.logger.Warn("shop config_warning", slog.String("setting", "AUTH_ORIGIN"), slog.String("reason", "unset and differs from SITE_URL; cart requests from SITE_URL will be refused"))
	}
	if testKey(cfg.keys.secret) {
		// テスト用の鍵のまま公開すると、本物のカードで支払えない（Q-83）。鍵の値は出さない
		f.logger.Warn("shop config_warning", slog.String("setting", "SHOP_STRIPE_SECRET_KEY_FILE"), slog.String("reason", "test mode key; real cards will be declined"))
	}
	if len(cfg.MailAllowedTo) > 0 {
		// 本番に残ると、お客さんにお知らせが届かない。宛先の値は出さない
		f.logger.Warn("shop config_warning", slog.String("setting", "SHOP_MAIL_ALLOWED_TO"), slog.String("reason", "set; order mail to any other address is not sent"))
	}
	if _, err := db.Exec(migrationSQL); err != nil {
		return fmt.Errorf("shop migration: %w", err)
	}
	if err := migrateStock(db); err != nil {
		return fmt.Errorf("shop migration: %w", err)
	}
	f.cfg = cfg
	f.store = NewStore(db)
	timeout := defaultStripeTimeout
	if f.stripeTimeout > 0 {
		timeout = f.stripeTimeout
	}
	f.stripe = newStripeClient(cfg.StripeAPIBase, cfg.keys.secret, timeout)
	if cfg.sendsMail() {
		f.mailer = newMailClient(cfg.mail, f.mailTimeout, func() time.Time { return time.Unix(f.now(), 0) })
	}
	if f.ext, err = newCatalogExtension(f.store, cfg.StockLeadTime); err != nil {
		return fmt.Errorf("shop views: %w", err)
	}
	return nil
}

// RegisterRoutes はCoreの経路に何も登録せず、カートの経路が使う匿名のセッションだけを受け取ります。
func (f *Feature) RegisterRoutes(mux *http.ServeMux, sm *web.SessionManager) { f.sm = sm }

// AdminNavLinks は、管理画面のナビに「注文の管理」「送料の管理」「在庫の一覧」を足します。
func (f *Feature) AdminNavLinks() []web.NavLink {
	return []web.NavLink{f.orderNavLink(), {Label: "送料の管理", Href: "/admin/shop/methods"}, {Label: "在庫の一覧", Href: "/admin/shop/stock"}}
}

// SetAdmin は管理者認証を受け取り、管理画面のテンプレートを読みます。
func (f *Feature) SetAdmin(admin features.Admin) error {
	pages, err := web.ParsePages(admin.Layout(), adminFS, "admin_shipping.html", "admin_method.html", "admin_classes.html", "admin_class.html",
		"admin_zones.html", "admin_zone.html", "admin_zone_preset.html", "admin_rates.html", "admin_orders.html", "admin_order.html", "admin_order_edit.html", "admin_order_resend.html", "admin_stock.html")
	if err != nil {
		return err
	}
	f.adminPages = pages
	f.admin = admin
	return nil
}

// RegisterIsolatedRoutes は、カートと管理画面の経路を独立経路に登録します。
// カートは Core の CSRF の守りを通らないため、出どころと CSRF を自分で確かめます（DD-10 の G-1）。
// セッションは Cookie があるときだけ読み、作るのは「カートに入れる」だけです（G-2）。
func (f *Feature) RegisterIsolatedRoutes(mux *web.IsolatedMux) {
	if f.sm != nil {
		mux.Handle("GET /cart", f.sm.ResolveOwner(http.HandlerFunc(f.handleCart)))
		mux.Handle("POST /cart", f.sm.ResolveOwner(http.HandlerFunc(f.handleUpdate)))
		mux.Handle("POST /cart/items", f.sm.ResolveOwner(http.HandlerFunc(f.handleAdd)))
		mux.Handle("POST /cart/checkout", f.sm.ResolveOwner(http.HandlerFunc(f.handleCheckout)))
		mux.Handle("GET /shop/thanks", f.sm.ResolveOwner(http.HandlerFunc(f.handleThanks)))
	}
	// Stripe の通知の受け口。セッションも Cookie も使わず、署名だけで信じる（G-5）
	mux.HandleLimited("POST /shop/stripe/webhook", maxStripeEventBytes, f.handleStripeWebhook)
	if f.admin != nil {
		f.registerAdmin(mux)
	}
}

// CatalogExtension は、カタログに渡す拡張を返します（catalogext.go）。
func (f *Feature) CatalogExtension() features.CatalogExtension { return f.ext }

// MissingCatalog は、カタログが無い構成で起動を止めるエラーです。
func (f *Feature) MissingCatalog() error {
	f.logger.Error("shop config invalid", slog.String("reason", errNoCatalog.Error()))
	return errNoCatalog
}
