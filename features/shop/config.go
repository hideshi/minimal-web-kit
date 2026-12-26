package shop

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"minimal-web-kit/internal/federation"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/guard"
)

// defaultOrigin は、AUTH_ORIGIN が未設定のとき（手元の開発）に比べるオリジンです。管理者認証・お問い合わせの既定と同じです。
const defaultOrigin = "http://localhost:8080"

// defaultStripeAPIBase は Stripe の API の本番の接続先です。
const defaultStripeAPIBase = "https://api.stripe.com"

// Config は物販の設定です。起動時（Init）に環境変数から読み、不備があれば起動を止めます。
// エラーの文言には設定の名前だけを入れ、値とファイルのパスを入れません。
type Config struct {
	StripeAPIBase string
	SiteURL       string
	// Origin は、公開の POST（カート）を受け付けるオリジンです。管理者認証と同じ AUTH_ORIGIN を使います（DD-10 の G-1）。
	Origin string
	// OriginDiffersFromSite は、AUTH_ORIGIN を書かず、開発用の既定のオリジンが SITE_URL と違うことです（起動の記録で知らせる。RR-6）。
	OriginDiffersFromSite bool
	// StockLeadTime は、在庫品（受注生産でない商品）の発送の目安の文です（S-6。SHOP-INV-54）。
	StockLeadTime string
	// LegalPagePath は、特定商取引法に基づく表記のページの、同じサイトのパスです（S-13。SHOP-INV-23）。
	LegalPagePath string
	// AcceptanceMail は、承諾等の通知を送る範囲です（S-9。SHOP-INV-37）。
	AcceptanceMail string
	// ShipmentMail は、出荷の知らせを送るかです（S-10）。
	ShipmentMail bool
	// CheckoutOrigins は、Stripe の決済の画面のオリジンです（S-4）。カートの画面の応答の CSP の form-action に足します（DD-10 の G-10）。
	CheckoutOrigins []string
	// MailFrom は差出人のアドレス（S-11）、SellerName・SellerAddress・SellerPhone は販売業者の表示（S-12）です。
	// 差出人と名称は、同意の欄にも書きます（SHOP-INV-38）。
	MailFrom      string
	SellerName    string
	SellerAddress string
	SellerPhone   string
	// StripeLink は、Stripe Link を決済の画面に出すかです（S-3。既定は出さない。SHOP-INV-67）。
	StripeLink bool
	// OrderPrefix は、注文番号の接頭辞です（S-5。SHOP-INV-53）。
	OrderPrefix string
	// SiteAdminOrders は、注文の管理をサイト管理者にも開くかです（S-7。既定はシステム管理者だけ。SHOP-INV-31）。
	SiteAdminOrders bool
	// RetentionDays は、終わった注文（発送済み・受け渡し済み・キャンセル）を、最後の更新から残す日数です（S-8。0 なら自動で消さない。SHOP-INV-49）。
	RetentionDays int64
	// MailAllowedTo は、メールを送ってよい宛先です（S-15。空なら、どの宛先にも送る）。試験のサイトのための設定で、ログには値を出しません。
	// 不変条件: SHOP-INV-91
	MailAllowedTo []string
	keys          stripeKeys
	mail          mailSettings
}

// 承諾等の通知を送る範囲（CL-3）。
const (
	acceptanceNone        = "none"
	acceptanceMadeToOrder = "made_to_order"
	acceptanceAll         = "all"
)

// sendsMail は、承諾等の通知か出荷の知らせのどちらかを送る設定かです。
func (c Config) sendsMail() bool { return c.AcceptanceMail != acceptanceNone || c.ShipmentMail }

// sendsAcceptance は、注文に承諾等の通知を送るかです（madeToOrder は、受注生産か、ご注文後に用意する行があるか。どちらも先に受け取って、送るまで日が空く）。
func (c Config) sendsAcceptance(madeToOrder bool) bool {
	return c.AcceptanceMail == acceptanceAll || (c.AcceptanceMail == acceptanceMadeToOrder && madeToOrder)
}

// mayMail は、宛先に送ってよいかです。大文字と小文字は区別しません。
// 不変条件: SHOP-INV-91
func (c Config) mayMail(to string) bool {
	return len(c.MailAllowedTo) == 0 || slices.ContainsFunc(c.MailAllowedTo, func(a string) bool { return strings.EqualFold(a, to) })
}

// stripeKeys は Stripe の秘密鍵と Webhook の署名の秘密です。ログには値を出しません。
// 不変条件: SHOP-INV-47
type stripeKeys struct {
	secret  string
	webhook string
}

// LogValue は鍵の値を伏せます。
func (stripeKeys) LogValue() slog.Value { return slog.StringValue("[redacted]") }

// configError は、起動を止める設定の不備です（エラーの種類の語は DD-5 の config_invalid）。
func configError(setting, problem string) error {
	return fmt.Errorf("shop config_invalid: %s %s", setting, problem)
}

// LoadConfig は環境変数から物販の設定を読み、検証します。
// 不変条件: SHOP-INV-47
func LoadConfig(getenv func(string) string) (Config, error) {
	var cfg Config
	var err error
	if cfg.keys.secret, err = secretSetting(getenv, "SHOP_STRIPE_SECRET_KEY_FILE"); err != nil {
		return Config{}, err
	}
	if cfg.keys.webhook, err = secretSetting(getenv, "SHOP_STRIPE_WEBHOOK_SECRET_FILE"); err != nil {
		return Config{}, err
	}
	if cfg.StripeAPIBase, err = httpsBase(getenv, "SHOP_STRIPE_API_BASE", defaultStripeAPIBase); err != nil {
		return Config{}, err
	}
	// 空と不正を分けない（どちらも、物販のリンクとリダイレクトの絶対URLを作れない）
	site, ok := web.SiteURLFromEnv()
	if !ok || site == "" {
		return Config{}, configError("SITE_URL", "must be set to the site's http or https URL")
	}
	cfg.SiteURL = site
	raw := getenv("AUTH_ORIGIN")
	if raw == "" {
		raw = defaultOrigin
	}
	if cfg.Origin, _, err = guard.NormalizeOrigin(raw); err != nil {
		return Config{}, configError("AUTH_ORIGIN", "must be the site's origin")
	}
	// AUTH_ORIGIN が SITE_URL と違うオリジンだと、カートへの送信が全部「出どころが違う」で拒まれる（CR-11）。
	// 既定のポートの有無などは、どちらもそろえてから比べる（RR-6）。書いたときは起動を止め、
	// 書いていないとき（開発用の既定）は、SITE_URL を公開の URL にしたまま手元で動かすこともあるので、起動の記録で知らせる
	same := false
	if u, perr := url.Parse(site); perr == nil {
		siteOrigin, _, nerr := guard.NormalizeOrigin(u.Scheme + "://" + u.Host)
		same = nerr == nil && siteOrigin == cfg.Origin
	}
	if !same {
		if getenv("AUTH_ORIGIN") != "" {
			return Config{}, configError("AUTH_ORIGIN", "must be the same origin as SITE_URL")
		}
		cfg.OriginDiffersFromSite = true
	}
	if err := cfg.loadCartSettings(getenv); err != nil {
		return Config{}, err
	}
	if err := cfg.loadCheckoutSettings(getenv); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// defaultOrderPrefix は、注文番号の接頭辞の既定です（S-5）。
const defaultOrderPrefix = "ORD-"

// maxRetentionDays は、注文を残す日数の上限です（100年）。桁の多い値で時刻の計算があふれ、新しい注文まで消えるのを防ぎます。
const maxRetentionDays = 36500

// loadCheckoutSettings は、決済の開始と注文の管理が使う設定（S-3・S-5・S-7・S-8）を読みます。
// 不変条件: SHOP-INV-31、SHOP-INV-49、SHOP-INV-53、SHOP-INV-67
func (cfg *Config) loadCheckoutSettings(getenv func(string) string) error {
	switch getenv("SHOP_STRIPE_LINK") {
	case "", "off":
	case "on":
		cfg.StripeLink = true
	default:
		return configError("SHOP_STRIPE_LINK", "must be on or off")
	}
	switch getenv("SHOP_ORDER_ROLES") {
	case "", "admin":
	case "admin,site_admin":
		cfg.SiteAdminOrders = true
	default:
		return configError("SHOP_ORDER_ROLES", "must be admin or admin,site_admin")
	}
	if raw := getenv("SHOP_ORDER_RETENTION_DAYS"); raw != "" {
		days, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || days < 1 || days > maxRetentionDays || raw[0] == '+' {
			return configError("SHOP_ORDER_RETENTION_DAYS", "must be a whole number of days from 1 to 36500")
		}
		cfg.RetentionDays = days
	}
	cfg.OrderPrefix = getenv("SHOP_ORDER_PREFIX")
	if cfg.OrderPrefix == "" {
		cfg.OrderPrefix = defaultOrderPrefix
	}
	if !orderPrefix(cfg.OrderPrefix) {
		return configError("SHOP_ORDER_PREFIX", "must be 1 to 8 characters of A-Z, 0-9 and -")
	}
	return nil
}

// orderPrefix は、注文番号の接頭辞の形（1〜8文字の英大文字・数字・-）かです。
func orderPrefix(p string) bool {
	if p == "" || len(p) > 8 {
		return false
	}
	for _, r := range p {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// maxStockLeadRunes は、在庫品の発送の目安の文の長さの上限です（項目の発送までの目安と同じ）。
const maxStockLeadRunes = 200

// loadCartSettings は、カートの画面が使う設定（S-4・S-6・S-9・S-10・S-13 と、同意の欄の送り元）を読みます。
// 不変条件: SHOP-INV-23、SHOP-INV-37、SHOP-INV-54
func (cfg *Config) loadCartSettings(getenv func(string) string) error {
	cfg.StockLeadTime = strings.TrimSpace(getenv("SHOP_STOCK_LEAD_TIME"))
	if cfg.StockLeadTime == "" || utf8.RuneCountInString(cfg.StockLeadTime) > maxStockLeadRunes || strings.ContainsAny(cfg.StockLeadTime, "\r\n") {
		return configError("SHOP_STOCK_LEAD_TIME", "must be a one-line text of 1 to 200 characters")
	}
	path := getenv("SHOP_LEGAL_PAGE_PATH")
	if !sitePath(path) {
		return configError("SHOP_LEGAL_PAGE_PATH", "must be a path on this site starting with /")
	}
	cfg.LegalPagePath = path
	switch v := getenv("SHOP_ACCEPTANCE_MAIL"); v {
	case "":
		cfg.AcceptanceMail = acceptanceMadeToOrder
	case acceptanceNone, acceptanceMadeToOrder, acceptanceAll:
		cfg.AcceptanceMail = v
	default:
		return configError("SHOP_ACCEPTANCE_MAIL", "must be none, made_to_order or all")
	}
	switch getenv("SHOP_SHIPMENT_MAIL") {
	case "", "off":
	case "on":
		cfg.ShipmentMail = true
	default:
		return configError("SHOP_SHIPMENT_MAIL", "must be on or off")
	}
	hosts := getenv("SHOP_STRIPE_CHECKOUT_HOSTS")
	if hosts == "" {
		hosts = "checkout.stripe.com"
	}
	for _, h := range strings.Split(hosts, ",") {
		h = strings.TrimSpace(h)
		if !hostName(h) {
			return configError("SHOP_STRIPE_CHECKOUT_HOSTS", "must be comma-separated host names")
		}
		cfg.CheckoutOrigins = append(cfg.CheckoutOrigins, "https://"+h)
	}
	cfg.MailFrom = strings.TrimSpace(getenv("SHOP_MAIL_FROM"))
	cfg.SellerName = strings.TrimSpace(getenv("SHOP_SELLER_NAME"))
	cfg.SellerAddress = strings.TrimSpace(getenv("SHOP_SELLER_ADDRESS"))
	cfg.SellerPhone = strings.TrimSpace(getenv("SHOP_SELLER_PHONE"))
	if !cfg.sendsMail() {
		return nil
	}
	return cfg.loadMailSettings(getenv)
}

// maxSellerRunes は、販売業者の表示（名称・住所・電話番号）のそれぞれの長さの上限です。
const maxSellerRunes = 200

// loadMailSettings は、メールを送る設定のときに、送信サービスと販売業者の設定（S-11・S-12）を読みます。
// 不変条件: SHOP-INV-39、SHOP-INV-46
func (cfg *Config) loadMailSettings(getenv func(string) string) error {
	if !mailAddress(cfg.MailFrom) {
		return configError("SHOP_MAIL_FROM", "must be one mail address when the shop sends mail")
	}
	for _, s := range []struct{ name, value string }{
		{"SHOP_SELLER_NAME", cfg.SellerName}, {"SHOP_SELLER_ADDRESS", cfg.SellerAddress}, {"SHOP_SELLER_PHONE", cfg.SellerPhone},
	} {
		if s.value == "" || utf8.RuneCountInString(s.value) > maxSellerRunes || oneLine(s.value) != s.value {
			return configError(s.name, "must be a one-line text of 1 to 200 characters when the shop sends mail")
		}
	}
	if raw := strings.TrimSpace(getenv("SHOP_MAIL_ALLOWED_TO")); raw != "" {
		for _, address := range strings.Split(raw, ",") {
			address = strings.TrimSpace(address)
			if !mailAddress(address) {
				return configError("SHOP_MAIL_ALLOWED_TO", "must be comma-separated mail addresses")
			}
			cfg.MailAllowedTo = append(cfg.MailAllowedTo, address)
		}
	}
	cfg.mail.provider = getenv("MAIL_PROVIDER")
	switch cfg.mail.provider {
	case providerSendGrid, providerGmail:
	case providerCloudflare:
		cfg.mail.accountID = getenv("MAIL_CLOUDFLARE_ACCOUNT_ID")
		if !cloudflareAccountID.MatchString(cfg.mail.accountID) {
			return configError("MAIL_CLOUDFLARE_ACCOUNT_ID", "must be the 32-digit hexadecimal account ID when MAIL_PROVIDER is cloudflare")
		}
	default:
		return configError("MAIL_PROVIDER", "must be cloudflare, sendgrid or gmail when the shop sends mail")
	}
	var err error
	if cfg.mail.key, err = secretSetting(getenv, "MAIL_API_KEY_FILE"); err != nil {
		return err
	}
	if cfg.mail.provider == providerGmail {
		// 画面には4文字ずつ空白で区切って出るので、そのまま写しても使えるようにする
		cfg.mail.key = strings.NewReplacer(" ", "", "\u00a0", "").Replace(cfg.mail.key)
		if !appPassword.MatchString(cfg.mail.key) {
			return configError("MAIL_API_KEY_FILE", "must name a file with one 16-character app password when MAIL_PROVIDER is gmail")
		}
		cfg.mail.apiBase, err = smtpsBase(getenv, "SHOP_MAIL_API_BASE")
		return err
	}
	if strings.ContainsFunc(cfg.mail.key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		// 見出しに入れられない鍵では、毎回「送れない」になるだけなので、起動の時に止める
		return configError("MAIL_API_KEY_FILE", "must name a file with one key on one line")
	}
	cfg.mail.apiBase, err = httpsBase(getenv, "SHOP_MAIL_API_BASE", "")
	return err
}

// cloudflareAccountID は、Cloudflare のアカウントの識別子の形です。
var cloudflareAccountID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// sitePath は、同じサイトの絶対パス（/ で始まり、// や \ で始まらず、空白・制御文字・クエリ・断片を持たない）かです。
func sitePath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") || strings.ContainsAny(p, "?#\\") {
		return false
	}
	for _, r := range p {
		if r <= ' ' || r == 0x7f || unicode.IsSpace(r) {
			return false
		}
	}
	u, err := url.Parse(p)
	return err == nil && u.Scheme == "" && u.Host == ""
}

// hostName は、ポートとパスの無いホスト名（英小文字・数字・ハイフン・点）かです。
func hostName(h string) bool {
	if h == "" || len(h) > 253 || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") || strings.Contains(h, "..") {
		return false
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// secretSetting は、所有者だけが読める鍵のファイルを読みます。空のファイルも不備とします。
func secretSetting(getenv func(string) string, name string) (string, error) {
	path := getenv(name)
	if path == "" {
		return "", configError(name, "is required")
	}
	content, err := federation.SecretFile(path)
	if err != nil {
		return "", configError(name, "must name a regular file readable only by its owner")
	}
	value := strings.TrimSpace(string(content))
	if value == "" {
		return "", configError(name, "must name a file that is not empty")
	}
	return value, nil
}

// testKey は、Stripe のテスト環境の鍵（全部の権限のものと、権限を絞ったもの）かです。
func testKey(secret string) bool {
	return strings.HasPrefix(secret, "sk_test_") || strings.HasPrefix(secret, "rk_test_")
}

// httpsBase は、接続先の URL が https で、パスの無いオリジンであることを確かめます。
// 試験も TLS の偽のサーバーを立てるので、製品のコードに http の例外を置きません。
func httpsBase(getenv func(string) string, name, def string) (string, error) {
	raw := getenv(name)
	if raw == "" {
		return def, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.TrimSuffix(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", configError(name, "must be an https origin")
	}
	return "https://" + u.Host, nil
}

// smtpsBase は、SMTP の接続先（smtps://ホスト:ポート。最初から TLS）を「ホスト:ポート」にします。空なら空を返します。
// 暗号の無い接続先と、ほかの送信サービスのために書いた https の接続先は断ります。
func smtpsBase(getenv func(string) string, name string) (string, error) {
	raw := getenv(name)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "smtps" || u.Hostname() == "" || u.Port() == "" || u.User != nil || strings.TrimSuffix(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", configError(name, "must be smtps://host:port when MAIL_PROVIDER is gmail")
	}
	return u.Host, nil
}

var errNoCatalog = errors.New("shop config_invalid: the shop needs the catalog feature (run: make add-shop, which also enables the catalog)")
