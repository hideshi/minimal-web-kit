package test

import (
	"bytes"
	"context"
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/catalog"
	"minimal-web-kit/features/contact"
	"minimal-web-kit/features/mcp"
	"minimal-web-kit/features/news"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/features/shop"
	"minimal-web-kit/features/site"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
)

// 物販の試験で使う作り物の鍵と識別子。本物の Stripe と送信サービスのものではない。
const (
	shopTestSecretKey     = "sk_test_canary_7f3a9c1e"
	shopTestWebhookSecret = "whsec_canary_2b8d4e6f"
	shopTestMailKey       = "mailkey_canary_5d1e8a30"
	shopTestMailAccount   = "0123456789abcdef0123456789abcdef"
)

// shopStart は、物販の起動の設定です。空の欄は正しい既定の値で埋めます。
type shopStart struct {
	mcp            bool // MCP のサーバーを登録する
	withoutCatalog bool
	secretKeyFile  string // 空なら、所有者だけが読める正しい鍵のファイルを作る
	webhookFile    string
	apiBase        *string
	siteURL        *string
	withSite       bool              // サイト（公開のページ）も登録する
	publicPages    bool              // お知らせ・固定ページ・お問い合わせも登録する
	contact        bool              // お問い合わせの行き先を申告する機能も登録する
	env            map[string]string // shopTestEnv の上に重ねる設定
	hooks          *shop.TestHooks   // 時刻・乱数・Stripe の時間切れの差し替え（決済の試験。TASK-8）
	// wrapLog は、ログの出口を包みます（運営者への通知の見張り役。TASK-9）
	wrapLog func(slog.Handler) slog.Handler
}

// shopTestEnv は、物販の試験の既定の設定です（Stripe の鍵と SITE_URL を除く）。
var shopTestEnv = map[string]string{
	"SHOP_STOCK_LEAD_TIME":       "ご入金の確認後、5日以内に発送します。",
	"SHOP_LEGAL_PAGE_PATH":       "/legal",
	"SHOP_ACCEPTANCE_MAIL":       "",
	"SHOP_SHIPMENT_MAIL":         "",
	"SHOP_ORDER_ROLES":           "",
	"SHOP_STRIPE_CHECKOUT_HOSTS": "",
	"SHOP_MAIL_FROM":             "shop@example.test",
	"SHOP_MAIL_ALLOWED_TO":       "",
	"SHOP_SELLER_NAME":           "見本の工房",
	"SHOP_SELLER_ADDRESS":        "東京都見本区見本1-2-3",
	"SHOP_SELLER_PHONE":          "03-0000-0000",
	"MAIL_PROVIDER":              "cloudflare",
	"MAIL_CLOUDFLARE_ACCOUNT_ID": shopTestMailAccount,
	// どの試験も本物の送信サービスへ送らない。送る試験は偽のサーバーに向ける
	"SHOP_MAIL_API_BASE": "https://mail.invalid",
}

// setShopTestEnv は、物販の試験の既定の設定を入れ、over で上書きします。
func setShopTestEnv(t *testing.T, over map[string]string) {
	t.Helper()
	t.Setenv("MAIL_API_KEY_FILE", writeShopKey(t, t.TempDir(), "mail.key", shopTestMailKey, 0o600))
	for k, v := range shopTestEnv {
		t.Setenv(k, v)
	}
	for k, v := range over {
		t.Setenv(k, v)
	}
}

// startShop は、管理者認証・カタログ・物販を登録して、起動と同じ順で Init と BuildRoutes を呼びます。
// ログに出た文と、起動に失敗したときのエラーを返します。
func startShop(t *testing.T, s shopStart) (*sql.DB, string, error) {
	t.Helper()
	run := bootShop(t, s, true)
	return run.db, run.logs.String(), run.err
}

// shopRun は、起動した構成です。
type shopRun struct {
	db      *sql.DB
	routes  http.Handler
	catalog *catalog.Feature
	shop    *shop.Feature
	err     error
	logs    *bytes.Buffer
	core    *store.SQLiteStore
}

// bootShop は、startShop の中身です。withShop が偽なら物販を登録しません（カタログだけのサイト）。
func bootShop(t *testing.T, s shopStart, withShop bool) shopRun {
	t.Helper()
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
	dir := t.TempDir()
	if s.secretKeyFile == "" {
		s.secretKeyFile = writeShopKey(t, dir, "secret.key", shopTestSecretKey, 0o600)
	}
	if s.webhookFile == "" {
		s.webhookFile = writeShopKey(t, dir, "webhook.key", shopTestWebhookSecret, 0o600)
	}
	t.Setenv("SHOP_STRIPE_SECRET_KEY_FILE", s.secretKeyFile)
	t.Setenv("SHOP_STRIPE_WEBHOOK_SECRET_FILE", s.webhookFile)
	apiBase := ""
	if s.apiBase != nil {
		apiBase = *s.apiBase
	}
	t.Setenv("SHOP_STRIPE_API_BASE", apiBase)
	siteURL := "https://shop.example.test"
	if s.siteURL != nil {
		siteURL = *s.siteURL
	}
	t.Setenv("SITE_URL", siteURL)
	setShopTestEnv(t, s.env)

	logs := &bytes.Buffer{}
	var out slog.Handler = slog.NewTextHandler(logs, nil)
	if s.wrapLog != nil {
		out = s.wrapLog(out)
	}
	logger := slog.New(out)
	core, err := store.NewSQLiteStore(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	run := shopRun{db: core.DB(), logs: logs, core: core}
	// 物販のどの試験でも、出た記録の全部の行を、出来事の表（shopLogEvents）と照らす
	t.Cleanup(func() {
		for _, p := range shopLogProblems(logs.String()) {
			t.Errorf("記録の表と合わない: %s", p)
		}
	})
	reg := features.NewRegistry()
	reg.Register(auth.NewFeature(logger))
	if !s.withoutCatalog {
		run.catalog = catalog.NewFeature(logger)
		reg.Register(run.catalog)
	}
	if withShop {
		run.shop = shop.NewFeature(logger)
		if s.hooks != nil {
			run.shop.SetTestHooks(*s.hooks)
		}
		reg.Register(run.shop)
	}
	if s.withSite {
		reg.Register(site.NewFeature(logger))
	}
	if s.publicPages {
		reg.Register(news.NewFeature(logger))
		reg.Register(pages.NewFeature(logger))
		reg.Register(contact.NewFeature(logger))
	}
	if s.mcp {
		reg.Register(mcp.NewFeature(logger))
	}
	if s.contact {
		reg.Register(shopFakeContact{})
	}
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			run.err = err
			return run
		}
	}
	run.routes, run.err = app.BuildRoutes(core, reg, false, logger)
	return run
}

// shopOtherNotice は、セッションの Cookie を使わない機能の、公開の説明です。
const shopOtherNotice = "見本の機能で保存する情報"

func (shopFakeContact) PrivacyNotices() []web.PrivacyNotice {
	return []web.PrivacyNotice{{Title: shopOtherNotice}}
}

func writeShopKey(t *testing.T, dir, name, value string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(value), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestShop_KeyFilesMustBePrivate は、Stripe の鍵のファイルに不備があれば起動せず、エラーとログに鍵の値もパスも出さないことを確かめます（TC-172）。
// 不変条件: SHOP-INV-47
func TestShop_KeyFilesMustBePrivate(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.key")
	readable := writeShopKey(t, dir, "readable.key", shopTestSecretKey, 0o644)
	empty := writeShopKey(t, dir, "empty.key", "", 0o600)
	cases := []struct {
		name  string
		start shopStart
		path  string
	}{
		{"秘密鍵のファイルが無い", shopStart{secretKeyFile: missing}, missing},
		{"秘密鍵のファイルを誰でも読める", shopStart{secretKeyFile: readable}, readable},
		{"秘密鍵のファイルが空", shopStart{secretKeyFile: empty}, empty},
		{"署名の秘密のファイルが無い", shopStart{webhookFile: missing}, missing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, logs, err := startShop(t, c.start)
			if err == nil {
				t.Fatal("started with an invalid key file")
			}
			if !strings.Contains(err.Error(), "config_invalid") || !strings.Contains(err.Error(), "_FILE") {
				t.Errorf("error does not name the key file setting: %v", err)
			}
			for _, secret := range []string{shopTestSecretKey, shopTestWebhookSecret, c.path, filepath.Base(c.path)} {
				if strings.Contains(err.Error(), secret) || strings.Contains(logs, secret) {
					t.Errorf("error or log contains %q", secret)
				}
			}
		})
	}
}

// TestShop_StartsWithPrivateKeyFiles は、所有者だけが読める鍵のファイルで起動し、ログに鍵の値もパスも出さないことを確かめます（TC-173）。
// 不変条件: SHOP-INV-47
func TestShop_StartsWithPrivateKeyFiles(t *testing.T) {
	db, logs, err := startShop(t, shopStart{})
	if err != nil {
		t.Fatalf("did not start: %v", err)
	}
	for _, secret := range []string{shopTestSecretKey, shopTestWebhookSecret, "secret.key", "webhook.key"} {
		if strings.Contains(logs, secret) {
			t.Errorf("log contains %q", secret)
		}
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name LIKE 'shop_%'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 12 {
		t.Errorf("shop tables = %d, want 12", n)
	}
}

// TestShop_PrerequisitesRequired は、物販の前提（カタログ、HTTPS の Stripe の接続先、SITE_URL）が無ければ起動せず、どの設定かを示すことを確かめます（TC-176）。
func TestShop_PrerequisitesRequired(t *testing.T) {
	httpBase := "http://api.stripe.example.test"
	noSite := ""
	badSite := "ftp://shop.example.test"
	cases := []struct {
		name  string
		start shopStart
		want  string
	}{
		{"カタログが無い", shopStart{withoutCatalog: true}, "catalog"},
		{"Stripe の接続先が http", shopStart{apiBase: &httpBase}, "SHOP_STRIPE_API_BASE"},
		{"SITE_URL が無い", shopStart{siteURL: &noSite}, "SITE_URL"},
		{"SITE_URL が不正", shopStart{siteURL: &badSite}, "SITE_URL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, logs, err := startShop(t, c.start)
			if err == nil {
				t.Fatal("started without a prerequisite")
			}
			if !strings.Contains(logs, "shop config invalid") || !strings.Contains(logs, c.want) {
				t.Errorf("the log does not name %s:\n%s", c.want, logs)
			}
			if !strings.Contains(err.Error(), "config_invalid") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want config_invalid naming %s", err, c.want)
			}
		})
	}
}

// TestShop_DatabaseRejectsInvalidRows は、ハンドラーの検査を通らない書き込みでも、DB の制約が誤った行を入れないことを確かめます（TC-204）。
// 不変条件: SHOP-INV-1, SHOP-INV-5, SHOP-INV-6, SHOP-INV-55, SHOP-INV-66
func TestShop_DatabaseRejectsInvalidRows(t *testing.T) {
	db, _, err := startShop(t, shopStart{})
	if err != nil {
		t.Fatalf("did not start: %v", err)
	}
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("setup %q: %v", query, err)
		}
	}
	exec("INSERT INTO owners (id, created_at) VALUES ('owner-a', 1), ('owner-b', 1)")
	exec("INSERT INTO catalog_items (id, title, body, status, created_at, updated_at) VALUES (1, '棒', '', 'published', 1, 1), (2, '盾', '', 'published', 1, 1)")
	const orderSQL = "INSERT INTO shop_orders (number, owner_id, status, method_name, needs_address, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, updated_at) VALUES (?, ?, ?, '宅配便', 1, ?, ?, ?, ?, 1, 0, 1, 1)"
	// 比べる相手として、正しい行を先に入れる
	exec("INSERT INTO shop_item_terms (item_id, price_yen) VALUES (1, 5000)")
	exec("INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('owner-a', 1, 3, 5000, 1, 1)")
	exec(orderSQL, "ORD-AAAAAAAA", "owner-a", "pending", 5000, 800, 5800, "cs_a")
	exec("INSERT INTO shop_parcels (order_id, tracking_no) VALUES (1, '1111-2222-3333')")
	exec("INSERT INTO shop_methods (name, needs_address, counting) VALUES ('宅配便', 1, 'per_class')")

	cases := []struct {
		name, table, query string
		args               []any
	}{
		{"価格 0", "shop_item_terms", "INSERT INTO shop_item_terms (item_id, price_yen) VALUES (2, 0)", nil},
		{"価格 10000000", "shop_item_terms", "INSERT INTO shop_item_terms (item_id, price_yen) VALUES (2, 10000000)", nil},
		{"受注生産で目安が空", "shop_item_terms", "INSERT INTO shop_item_terms (item_id, price_yen, made_to_order, lead_time) VALUES (2, 3000, 1, '')", nil},
		{"カートの数量 0", "shop_cart_lines", "INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('owner-b', 1, 0, 5000, 1, 1)", nil},
		{"カートの数量 11", "shop_cart_lines", "INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('owner-b', 1, 11, 5000, 1, 1)", nil},
		{"合計が商品の合計と送料の和と違う", "shop_orders", orderSQL, []any{"ORD-BBBBBBBB", "owner-b", "paid", 5000, 800, 5000, "cs_b"}},
		{"同じ所有者の決済待ちが2つ", "shop_orders", orderSQL, []any{"ORD-CCCCCCCC", "owner-a", "pending", 5000, 800, 5800, "cs_c"}},
		{"同じ注文に同じ送り状番号", "shop_parcels", "INSERT INTO shop_parcels (order_id, tracking_no) VALUES (1, '1111-2222-3333')", nil},
		{"住所が要るのに定額がある", "shop_methods", "INSERT INTO shop_methods (name, needs_address, counting, flat_yen) VALUES ('宅配便B', 1, 'per_class', 500)", nil},
		{"住所が要るのに数え方が無い", "shop_methods", "INSERT INTO shop_methods (name, needs_address) VALUES ('宅配便C', 1)", nil},
		{"住所が要らないのに数え方がある", "shop_methods", "INSERT INTO shop_methods (name, description, needs_address, counting, flat_yen) VALUES ('手渡しB', '会場で', 0, 'per_item', 500)", nil},
		{"住所が要らないのに定額が無い", "shop_methods", "INSERT INTO shop_methods (name, description, needs_address) VALUES ('手渡しC', '会場で', 0)", nil},
		{"住所が要らないのに説明が空", "shop_methods", "INSERT INTO shop_methods (name, needs_address, flat_yen) VALUES ('手渡しD', 0, 500)", nil},
	}
	// ケースごとにトランザクションの中で試して戻す。制約を外した版で前のケースの行が残り、
	// 後のケースが主キーの重なりなど別の理由で落ちて、制約の欠けを隠さないようにする（TC-189）。
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			before := shopRows(t, tx, c.table)
			if _, err := tx.ExecContext(ctx, c.query, c.args...); err == nil {
				t.Fatal("the database accepted an invalid row")
			} else if !strings.Contains(err.Error(), "constraint failed") {
				t.Fatalf("failed for another reason: %v", err)
			}
			if after := shopRows(t, tx, c.table); after != before {
				t.Errorf("%s rows = %d, want %d", c.table, after, before)
			}
		})
	}
}

func shopRows(t *testing.T, q interface {
	QueryRow(string, ...any) *sql.Row
}, table string) int {
	t.Helper()
	var n int
	// 表の名前は上の固定の一覧から選ぶ。外からの値は入らない
	if err := q.QueryRow("SELECT count(*) FROM " + shopTable(table)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// shopTable は、件数を数える物販の表の名前を、固定の文字列から選びます。
func shopTable(name string) string {
	switch name {
	case "shop_item_terms":
		return "shop_item_terms"
	case "shop_cart_lines":
		return "shop_cart_lines"
	case "shop_orders":
		return "shop_orders"
	case "shop_parcels":
		return "shop_parcels"
	case "shop_methods":
		return "shop_methods"
	}
	panic("unknown table " + name)
}

// TestShop_JudgmentFilesArePure は、業務の判断のファイルが、DB・HTTP・今の時刻を参照しないことを確かめます（TC-188、design.md の DD-2）。
// 業務の判断のファイルを足す作業（注文の遷移、届け先の比べ方）は、この一覧に足す。
func TestShop_JudgmentFilesArePure(t *testing.T) {
	for _, name := range []string{"address.go", "calc.go", "order.go", "prefectures.go", "stock.go"} {
		path := filepath.Join("..", "features", "shop", name)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if problems := impureReferences(file); len(problems) > 0 {
			t.Errorf("%s refers to %v", name, problems)
		}
	}
}

// impureReferences は、業務の判断が参照してはいけない import と呼び出しを返します。
func impureReferences(file *ast.File) []string {
	var problems []string
	for _, imp := range file.Imports {
		switch p := strings.Trim(imp.Path.Value, `"`); p {
		case "database/sql", "net/http", "os", "math/rand", "math/rand/v2", "crypto/rand":
			problems = append(problems, p)
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Now" {
				problems = append(problems, "time.Now")
			}
		}
		return true
	})
	return problems
}

// TestShop_PurityCheckCatchesReferences は、上の検査が、参照を足した版で落ちることを確かめます（TC-188 の「参照を足すと落ちる」）。
func TestShop_PurityCheckCatchesReferences(t *testing.T) {
	src := "package shop\nimport (\n\t\"database/sql\"\n\t\"net/http\"\n\t\"time\"\n)\nvar _ = sql.ErrNoRows\nvar _ = http.MethodGet\nfunc now() time.Time { return time.Now() }\n"
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := impureReferences(file)
	for _, want := range []string{"database/sql", "net/http", "time.Now"} {
		if !slices.Contains(got, want) {
			t.Errorf("the check misses %s (got %v)", want, got)
		}
	}
}
