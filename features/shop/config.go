package shop

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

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
	keys   stripeKeys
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
	return cfg, nil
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

var errNoCatalog = errors.New("shop config_invalid: the shop needs the catalog feature (run: make add-shop, which also enables the catalog)")
