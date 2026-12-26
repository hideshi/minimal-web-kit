package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		return
	}

	cmd := os.Args[1]
	switch cmd {
	case "add-site":
		if err := addSite(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling site feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled Site (LP template) feature! Run 'go test ./...' or 'go run ./cmd/server' to try it.")
	case "remove-site":
		if err := removeSite(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling site feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully disabled Site (LP template) feature! Site registration is disabled; feature directories were not modified.")
	case "add-auth":
		if err := addAuth(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling auth feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled admin authentication (passkey) feature! Run 'make auth-setup' to register the first passkey.")
	case "remove-auth":
		if err := removeAuth(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling auth feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully disabled admin authentication feature! Stored passkeys were not modified.")
	case "add-oidcop":
		if err := addOIDCProvider(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling the OIDC provider: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled the OIDC provider (it replaces the auth registration and keeps its passkeys and accounts).")
	case "remove-oidcop":
		if err := removeOIDCProvider(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling the OIDC provider: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("OIDC provider disabled; admin authentication stays enabled and stored revocation data is kept.")
	case "add-federatedauth":
		if err := addFederatedAuth(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling federated login: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled federated login (it replaces the auth registration).")
	case "remove-federatedauth":
		if err := removeFederatedAuth(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling federated login: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Federated login disabled; stored data is kept.")
	case "add-catalog":
		if err := addCatalog(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling catalog feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled Catalog with admin authentication.")
	case "remove-catalog":
		if err := removeCatalog(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling catalog feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Catalog registration disabled; stored data is kept.")
	case "add-contact":
		if err := addContact(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling contact feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled the contact form with admin authentication.")
	case "remove-contact":
		if err := removeContact(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling contact feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Contact registration disabled; stored messages are kept until removed from the database.")
	case "add-pages":
		if err := addPages(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling pages feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled fixed pages with admin authentication.")
	case "remove-pages":
		if err := removePages(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling pages feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Pages registration disabled; stored pages are kept.")
	case "add-media":
		if err := addMedia(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling media feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled images with admin authentication.")
	case "remove-media":
		if err := removeMedia(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling media feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Media registration disabled; stored images are kept.")
	case "add-mcp":
		if err := addMCP(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling MCP feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled MCP with admin authentication. Every feature stays off until an admin enables it at /admin/mcp.")
	case "remove-mcp":
		if err := removeMCP(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling MCP feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("MCP registration disabled; stored settings are kept.")
	case "add-analytics":
		if err := addAnalytics(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling analytics feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled analytics. Set ANALYTICS_GA4_ID, and review the privacy policy.")
	case "remove-analytics":
		if err := removeAnalytics(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling analytics feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Analytics registration disabled.")
	case "add-documents":
		if err := addDocuments(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling documents feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled internal documents with admin authentication. Sharing is off until an owner chooses who can read.")
	case "remove-documents":
		if err := removeDocuments(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling documents feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Documents registration disabled; stored documents are kept.")
	case "add-lending":
		if err := addLending(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling lending feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled equipment lending with admin authentication. Site admins add items at /admin/lending-items.")
	case "add-shop":
		if err := addShop(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling shop feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled the shop with the catalog and admin authentication. Set SHOP_STRIPE_SECRET_KEY_FILE, SHOP_STRIPE_WEBHOOK_SECRET_FILE, SHOP_STOCK_LEAD_TIME, SHOP_LEGAL_PAGE_PATH and SITE_URL before starting (and, unless SHOP_ACCEPTANCE_MAIL=none, the mail settings: MAIL_PROVIDER, MAIL_API_KEY_FILE, SHOP_MAIL_FROM and SHOP_SELLER_NAME, _ADDRESS and _PHONE; see README).")
	case "remove-shop":
		if err := removeShop(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling shop feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Shop registration disabled; stored orders are kept.")
	case "remove-lending":
		if err := removeLending(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling lending feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Lending registration disabled; stored slips are kept and no longer purged (see docs/deploy.md).")
	case "add-records":
		if err := addRecords(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling records feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled records with admin authentication. Edit features/records/defs, then run make records-inventory.")
	case "remove-records":
		if err := removeRecords(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling records feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Records registration disabled; stored records are kept.")
	case "add-news":
		if err := addNews(); err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling news feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully enabled the news feature together with admin authentication! Run 'go test ./...' or 'go run ./cmd/server' to try it.")
	case "remove-news":
		if err := removeNews(); err != nil {
			fmt.Fprintf(os.Stderr, "Error disabling news feature: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Successfully disabled the news feature! News registration is disabled; feature directories and stored data were not modified.")
	default:
		printUsage()
	}
}

func printUsage() {
	fmt.Println("minimal-web-kit CLI tool")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  go run ./cmd/kit <command>")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  add-site     Enable the Site (LP template) feature in cmd/server/features.go")
	fmt.Println("  remove-site  Disable the Site (LP template) feature registration")
	fmt.Println("  add-auth     Enable the admin authentication (passkey) feature")
	fmt.Println("  remove-auth  Disable admin authentication (refused while news, catalog, contact or pages is enabled; stored passkeys are kept)")
	fmt.Println("  add-oidcop   Replace auth with auth plus the OIDC provider (other systems can log in with these accounts)")
	fmt.Println("  remove-oidcop Go back to auth without the provider (stored revocation data is kept)")
	fmt.Println("  add-federatedauth Replace auth with login at another system's identity provider")
	fmt.Println("  remove-federatedauth Disable federated login (refused while news, catalog, contact or pages is enabled)")
	fmt.Println("  add-catalog  Enable Catalog with admin authentication")
	fmt.Println("  remove-catalog Disable Catalog registration (stored data is kept)")
	fmt.Println("  add-contact  Enable the contact form and inbox, together with admin authentication")
	fmt.Println("  remove-contact Disable the contact registration (stored messages are kept)")
	fmt.Println("  add-pages    Enable fixed pages (/{slug}), together with admin authentication")
	fmt.Println("  remove-pages Disable the pages registration (stored pages are kept)")
	fmt.Println("  add-media    Enable images for news, catalog and pages, together with admin authentication")
	fmt.Println("  remove-media Disable the media registration (stored images are kept)")
	fmt.Println("  add-analytics Enable Google Analytics 4 with a consent notice (needs ANALYTICS_GA4_ID)")
	fmt.Println("  remove-analytics Disable the analytics registration")
	fmt.Println("  add-documents Enable internal documents, together with admin authentication")
	fmt.Println("  remove-documents Disable the documents registration (stored documents are kept)")
	fmt.Println("  add-lending   Enable equipment lending (items, slips and lines), together with admin authentication")
	fmt.Println("  remove-lending Disable the lending registration (stored slips are kept)")
	fmt.Println("  add-shop      Enable the shop (cart, Stripe checkout, orders), together with the catalog and admin authentication")
	fmt.Println("  remove-shop   Disable the shop registration (stored orders are kept)")
	fmt.Println("  add-records   Enable records (definitions in features/records/defs), together with admin authentication")
	fmt.Println("  remove-records Disable the records registration (stored records are kept)")
	fmt.Println("  add-mcp      Enable the MCP server for AI agents, together with admin authentication")
	fmt.Println("  remove-mcp   Disable the MCP registration (stored settings are kept)")
	fmt.Println("  add-news     Enable the news feature, together with admin authentication")
	fmt.Println("  remove-news  Disable the news feature registration (stored data is kept)")
	fmt.Println()
	fmt.Println("Passkey setup and recovery are subcommands of the server binary:")
	fmt.Println("  go run ./cmd/server auth-setup   (or: ./bin/minimal-web-kit auth-setup)")
}

// bundle は登録を切り替えられる同梱機能です。
// ディレクトリ features/<dir>/（dir が空なら features/<name>/）、ソース <name>.go、識別コメント marker を持ちます。
// needsAdmin の機能は、管理画面に管理者認証の提供者を使います。提供者が外れないよう、登録の解除を拒否します。
type bundle struct {
	name       string
	label      string
	marker     string
	dir        string
	needsAdmin bool
}

func (b bundle) directory() string {
	if b.dir != "" {
		return "features/" + b.dir
	}
	return "features/" + b.name
}

func (b bundle) importPath() string {
	return "minimal-web-kit/" + b.directory()
}

const (
	bundledSiteMarker      = "// minimal-web-kit: bundled-feature site"
	bundledNewsMarker      = "// minimal-web-kit: bundled-feature news"
	bundledCatalogMarker   = "// minimal-web-kit: bundled-feature catalog"
	bundledAuthMarker      = "// minimal-web-kit: bundled-feature auth"
	bundledOIDCMarker      = "// minimal-web-kit: bundled-feature oidcop"
	bundledFederatedMarker = "// minimal-web-kit: bundled-feature federatedauth"
	bundledContactMarker   = "// minimal-web-kit: bundled-feature contact"
	bundledPagesMarker     = "// minimal-web-kit: bundled-feature pages"
	bundledMediaMarker     = "// minimal-web-kit: bundled-feature media"
	bundledMCPMarker       = "// minimal-web-kit: bundled-feature mcp"
	bundledDocumentsMarker = "// minimal-web-kit: bundled-feature documents"
	bundledAnalyticsMarker = "// minimal-web-kit: bundled-feature analytics"
	bundledRecordsMarker   = "// minimal-web-kit: bundled-feature records"
	bundledLendingMarker   = "// minimal-web-kit: bundled-feature lending"
	bundledShopMarker      = "// minimal-web-kit: bundled-feature shop"
)

var (
	siteBundle      = bundle{name: "site", label: "Site", marker: bundledSiteMarker}
	newsBundle      = bundle{name: "news", label: "News", marker: bundledNewsMarker, needsAdmin: true}
	catalogBundle   = bundle{name: "catalog", label: "Catalog", marker: bundledCatalogMarker, needsAdmin: true}
	authBundle      = bundle{name: "auth", label: "Auth", marker: bundledAuthMarker}
	oidcBundle      = bundle{name: "oidcop", label: "OIDC provider", marker: bundledOIDCMarker, dir: "auth/oidcop"}
	federatedBundle = bundle{name: "federatedauth", label: "Federated login", marker: bundledFederatedMarker}
	contactBundle   = bundle{name: "contact", label: "Contact", marker: bundledContactMarker, needsAdmin: true}
	pagesBundle     = bundle{name: "pages", label: "Pages", marker: bundledPagesMarker, needsAdmin: true}
	mediaBundle     = bundle{name: "media", label: "Media", marker: bundledMediaMarker, needsAdmin: true}
	mcpBundle       = bundle{name: "mcp", label: "MCP", marker: bundledMCPMarker, needsAdmin: true}
	documentsBundle = bundle{name: "documents", label: "Documents", marker: bundledDocumentsMarker, needsAdmin: true}
	analyticsBundle = bundle{name: "analytics", label: "Analytics", marker: bundledAnalyticsMarker}
	// 業務記録は、アプリの定義を渡す入口（features/records/app）を登録する
	recordsBundle = bundle{name: "records", label: "Records", marker: bundledRecordsMarker, dir: "records/app", needsAdmin: true}
	lendingBundle = bundle{name: "lending", label: "Lending", marker: bundledLendingMarker, needsAdmin: true}
	shopBundle    = bundle{name: "shop", label: "Shop", marker: bundledShopMarker, needsAdmin: true}

	// bundles は全ての同梱機能です。機能を足したら、ここに加えます。
	bundles = []bundle{siteBundle, newsBundle, catalogBundle, contactBundle, pagesBundle, mediaBundle, documentsBundle, recordsBundle, lendingBundle, shopBundle, analyticsBundle, mcpBundle, authBundle, oidcBundle, federatedBundle}
)

func addSite() error               { return toggleSite(true) }
func removeSite() error            { return toggleSite(false) }
func toggleSite(enable bool) error { return toggleBundle(siteBundle, enable) }
func addAuth() error               { return ensureAdminProvider() }

// addNews は、お知らせ機能が使う管理者認証も一緒に有効にします。お知らせ機能のソースを先に確認し、拒否する場合は何も変えません。
func addNews() error {
	if err := verifyBundle(newsBundle); err != nil {
		return err
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(newsBundle, true)
}

// addCatalog は、カタログと管理者認証の登録を有効にします。
func addCatalog() error {
	if err := verifyBundle(catalogBundle); err != nil {
		return err
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(catalogBundle, true)
}

// removeCatalog は、カタログの登録を外します。物販はカタログの項目に販売条件を足すので、物販が有効な間は外しません。
func removeCatalog() error {
	shop, err := enabled(shopBundle)
	if err != nil {
		return err
	}
	if shop {
		return errors.New("the shop adds sale terms to catalog items; run remove-shop first")
	}
	return toggleBundle(catalogBundle, false)
}

// addContact は、お問い合わせ機能と管理者認証の登録を有効にします。
func addContact() error {
	if err := verifyBundle(contactBundle); err != nil {
		return err
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(contactBundle, true)
}
func removeContact() error { return toggleBundle(contactBundle, false) }

// addPages は、固定ページと管理者認証の登録を有効にします。
func addPages() error {
	if err := verifyBundle(pagesBundle); err != nil {
		return err
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(pagesBundle, true)
}
func removePages() error { return toggleBundle(pagesBundle, false) }

// addMedia は、画像と管理者認証の登録を有効にします。
func addMedia() error {
	if err := verifyBundle(mediaBundle); err != nil {
		return err
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(mediaBundle, true)
}
func removeMedia() error { return toggleBundle(mediaBundle, false) }
func addAnalytics() error {
	if err := verifyBundle(analyticsBundle); err != nil {
		return err
	}
	return toggleBundle(analyticsBundle, true)
}
func removeAnalytics() error { return toggleBundle(analyticsBundle, false) }

func addDocuments() error {
	if err := verifyBundle(documentsBundle); err != nil {
		return err
	}
	federated, err := enabled(federatedBundle)
	if err != nil {
		return err
	}
	if federated {
		return errors.New("documents needs account names, which federatedauth does not have; use add-auth instead")
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(documentsBundle, true)
}
func removeDocuments() error { return toggleBundle(documentsBundle, false) }

// addRecords は、業務記録と管理者認証の登録を有効にします。記録を作った人の呼び名を出すので、federatedauth とは組み合わせられません。
func addRecords() error {
	if err := verifyBundle(recordsBundle); err != nil {
		return err
	}
	federated, err := enabled(federatedBundle)
	if err != nil {
		return err
	}
	if federated {
		return errors.New("records needs account names, which federatedauth does not have; use add-auth instead")
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(recordsBundle, true)
}
func removeRecords() error { return toggleBundle(recordsBundle, false) }

// addLending は、備品の貸出と管理者認証の登録を有効にします。借りる人の呼び名を出すので、federatedauth とは組み合わせられません。
func addLending() error {
	if err := verifyBundle(lendingBundle); err != nil {
		return err
	}
	federated, err := enabled(federatedBundle)
	if err != nil {
		return err
	}
	if federated {
		return errors.New("lending needs account names, which federatedauth does not have; use add-auth instead")
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(lendingBundle, true)
}
func removeLending() error { return toggleBundle(lendingBundle, false) }

// addShop は、物販と、物販が販売条件を足すカタログと、管理者認証の登録を有効にします。
// 物販とカタログのソースを先に確認し、拒否する場合は何も変えません。
func addShop() error {
	if err := verifyBundle(shopBundle); err != nil {
		return err
	}
	if err := verifyBundle(catalogBundle); err != nil {
		return err
	}
	if err := addCatalog(); err != nil {
		return err
	}
	return toggleBundle(shopBundle, true)
}
func removeShop() error { return toggleBundle(shopBundle, false) }

func addMCP() error {
	if err := verifyBundle(mcpBundle); err != nil {
		return err
	}
	if err := ensureAdminProvider(); err != nil {
		return err
	}
	return toggleBundle(mcpBundle, true)
}
func removeMCP() error { return toggleBundle(mcpBundle, false) }

// enabled は、機能の登録があるかを、登録ファイルの文字列で調べます。
func enabled(b bundle) (bool, error) {
	registration, err := os.ReadFile("cmd/server/features.go")
	if err != nil {
		return false, err
	}
	return strings.Contains(string(registration), strconv.Quote(b.importPath())), nil
}

// ensureAdminProvider は、管理者認証の提供者が無ければ、通常の管理者認証を登録します。
// 提供機能や外部認証が登録済みなら、それを使い続けます（提供者が2つあると起動時に拒否される）。
func ensureAdminProvider() error {
	for _, b := range []bundle{oidcBundle, federatedBundle} {
		on, err := enabled(b)
		if err != nil {
			return err
		}
		if on {
			return nil
		}
	}
	return toggleBundle(authBundle, true)
}

// refuseAdminUsers は、管理者認証を使う機能が有効な間は、提供者を外せないようにします。
func refuseAdminUsers() error {
	for _, b := range bundles {
		if !b.needsAdmin {
			continue
		}
		on, err := enabled(b)
		if err != nil {
			return err
		}
		if on {
			return fmt.Errorf("%s uses admin authentication; run remove-%s first", b.name, b.name)
		}
	}
	return nil
}

// removeAuth は、管理者認証を使う機能のどれかが有効な間は拒否します。
func removeAuth() error {
	if err := refuseAdminUsers(); err != nil {
		return err
	}
	return toggleBundle(authBundle, false)
}

// swapAdminProvider は、管理者認証の提供者を from から to へ入れ替えます。両方のソースを先に確認し、拒否する場合は何も変えません。
func swapAdminProvider(from, to bundle) error {
	if err := verifyBundle(from); err != nil {
		return err
	}
	if err := verifyBundle(to); err != nil {
		return err
	}
	if err := toggleBundle(from, false); err != nil {
		return err
	}
	return toggleBundle(to, true)
}

// addOIDCProvider は、管理者認証を、それを包む提供機能に入れ替えます。アカウントとパスキーはそのまま使えます。
func addOIDCProvider() error {
	if on, err := enabled(federatedBundle); err != nil {
		return err
	} else if on {
		return fmt.Errorf("federatedauth is enabled; a system cannot both use and provide login, run remove-federatedauth first")
	}
	return swapAdminProvider(authBundle, oidcBundle)
}

// removeOIDCProvider は、提供機能を外して、通常の管理者認証に戻します。
func removeOIDCProvider() error { return swapAdminProvider(oidcBundle, authBundle) }

// addFederatedAuth は、管理者認証を外部の認証基盤でのログインに入れ替えます。
func addFederatedAuth() error {
	if on, err := enabled(oidcBundle); err != nil {
		return err
	} else if on {
		return fmt.Errorf("oidcop is enabled; a system cannot both use and provide login, run remove-oidcop first")
	}
	return swapAdminProvider(authBundle, federatedBundle)
}

func removeFederatedAuth() error {
	if err := refuseAdminUsers(); err != nil {
		return err
	}
	return toggleBundle(federatedBundle, false)
}

func removeNews() error { return toggleBundle(newsBundle, false) }

// 実体を確認できない同名ディレクトリと、シンボリックリンクは操作しない。
func regularPath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return fmt.Errorf("%s must be a regular %s, not a symlink", path, map[bool]string{true: "directory", false: "file"}[directory])
	}
	return nil
}

// verifyBundle は、features/<name>/ が同梱機能の元のソースとして識別できるかを確認します。
func verifyBundle(b bundle) error {
	dir := b.directory()
	sourcePath := dir + "/" + b.name + ".go"
	directories := []string{"features", dir, "cmd", "cmd/server"}
	if b.dir != "" {
		directories = append(directories, filepath.Dir(dir))
	}
	for _, d := range directories {
		if err := regularPath(d, true); err != nil {
			return err
		}
	}
	if err := regularPath(sourcePath, false); err != nil {
		return err
	}
	source, err := os.ReadFile(sourcePath) // #nosec G304 -- 開発者が手元で実行するコマンドで、パスはキットの決まったファイル。直前の regularPath で通常のファイルに限っている
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(source, []byte(b.marker+"\n")) {
		return fmt.Errorf("%s is not identified as the bundled %s feature; refusing to modify registration", dir, b.label)
	}
	sourceFile, err := parser.ParseFile(token.NewFileSet(), sourcePath, source, 0)
	if err != nil || sourceFile.Name.Name != b.name {
		return fmt.Errorf("bundled %s source is invalid", b.label)
	}

	return nil
}

func toggleBundle(b bundle, enable bool) error {
	if err := verifyBundle(b); err != nil {
		return err
	}
	const path = "cmd/server/features.go"
	if err := regularPath(path, false); err != nil {
		return err
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(original)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, original, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse registration: %w", err)
	}

	// マーカーはコメントとして一意で、importブロックとsetupFeatures内にあること。
	markers := map[string]token.Pos{}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if comment.Text == "// [FEATURE_IMPORTS]" || comment.Text == "// [FEATURE_REGISTRATIONS]" {
				if markers[comment.Text] != token.NoPos {
					return fmt.Errorf("duplicate registration marker")
				}
				markers[comment.Text] = comment.Pos()
			}
		}
	}
	importMarker := markers["// [FEATURE_IMPORTS]"]
	registrationMarker := markers["// [FEATURE_REGISTRATIONS]"]
	validImport, validRegistration := false, false
	var setup *ast.FuncDecl
	for _, decl := range file.Decls {
		if d, ok := decl.(*ast.GenDecl); ok && d.Tok == token.IMPORT && d.Lparen < importMarker && importMarker < d.Rparen {
			validImport = true
		}
		if d, ok := decl.(*ast.FuncDecl); ok && d.Name.Name == "setupFeatures" && d.Body != nil && d.Body.Lbrace < registrationMarker && registrationMarker < d.Body.Rbrace {
			if setup != nil {
				return fmt.Errorf("multiple setupFeatures declarations")
			}
			setup = d
			validRegistration = true
		}
	}
	if !validImport || !validRegistration {
		return fmt.Errorf("missing or misplaced registration markers")
	}

	importPath := b.importPath()
	registration := "r.Register(" + b.name + ".NewFeature(logger))"
	imports := 0
	for _, imp := range file.Imports {
		value, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return err
		}
		if value == importPath {
			if imp.Name != nil {
				return fmt.Errorf("aliased %s import is not supported; edit registration manually", b.label)
			}
			imports++
		} else if imp.Name != nil && imp.Name.Name == b.name {
			return fmt.Errorf("import name %s is already used by another feature", b.name)
		}
		if value != importPath && imp.Name == nil && filepath.Base(value) == b.name {
			return fmt.Errorf("import name %s conflicts with another feature", b.name)
		}
	}
	importLine := regexp.MustCompile(`(?m)^[\t ]*` + regexp.QuoteMeta(strconv.Quote(importPath)) + `\r?\n`)
	registrationLine := regexp.MustCompile(`(?m)^[\t ]*` + regexp.QuoteMeta(registration) + `\r?\n`)
	registrations := len(registrationLine.FindAllStringIndex(content, -1))
	selectors := 0
	ast.Inspect(file, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok {
			if id, ok := selector.X.(*ast.Ident); ok && id.Name == b.name {
				selectors++
			}
		}
		return true
	})
	setupRegistrations := 0
	for _, stmt := range setup.Body.List {
		if strings.TrimSpace(content[fset.Position(stmt.Pos()).Offset:fset.Position(stmt.End()).Offset]) == registration {
			setupRegistrations++
		}
	}
	if setupRegistrations != registrations || imports > 1 || registrations > 1 || imports != registrations || selectors != registrations || len(importLine.FindAllStringIndex(content, -1)) != imports {
		return fmt.Errorf("unexpected %s registration; refusing to rewrite custom code", b.label)
	}
	if (enable && imports == 1) || (!enable && imports == 0) {
		return nil
	}
	if enable {
		// 置換はコメント単独行に限定する。コード中の文字列は置換しない。
		for marker, replacement := range map[string]string{
			"FEATURE_IMPORTS":       strconv.Quote(importPath),
			"FEATURE_REGISTRATIONS": registration,
		} {
			pattern := regexp.MustCompile(`(?m)^[\t ]*// \[` + marker + `\]\r?$`)
			if len(pattern.FindAllStringIndex(content, -1)) != 1 {
				return fmt.Errorf("registration marker must occupy its own line")
			}
			content = pattern.ReplaceAllStringFunc(content, func(line string) string {
				indent := line[:strings.Index(line, "//")]
				return indent + replacement + "\n" + line
			})
		}
	} else {
		content = importLine.ReplaceAllString(content, "")
		content = registrationLine.ReplaceAllString(content, "")
	}
	if _, err := parser.ParseFile(token.NewFileSet(), path, content, 0); err != nil {
		return fmt.Errorf("invalid updated registration: %w", err)
	}
	updated := []byte(content)
	// 元のファイルがgofmt済みなら、追加したimportの並び順も含めてgofmt済みに保つ。
	// 整形されていないファイルは、利用者のコードの見た目を変えないよう、そのままにする。
	if formatted, err := format.Source(original); err == nil && bytes.Equal(formatted, original) {
		if updated, err = format.Source(updated); err != nil {
			return fmt.Errorf("format updated registration: %w", err)
		}
	}
	return replaceRegistration(path, original, updated)
}

// 完成した内容を同じディレクトリの一時ファイルから置換する。
func replaceRegistration(path string, original, updated []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".features-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if _, err := tmp.Write(updated); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := regularPath(path, false); err != nil {
		return err
	}
	current, err := os.ReadFile(path) // #nosec G304 -- 開発者が手元で実行するコマンドで、パスはキットの決まったファイル。直前の regularPath で通常のファイルに限っている
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return fmt.Errorf("registration changed during operation; retry after reviewing changes")
	}
	return os.Rename(tmp.Name(), path)
}
