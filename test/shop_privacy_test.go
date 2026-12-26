package test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// 物販のプライバシーポリシーの記載と、Stripe Link の文書（TASK-18）の試験。

// shopNoticeTitle は、/privacy の物販の節の見出しです。
const shopNoticeTitle = "カートとご注文で扱う情報"

// privacyPage は、起動した構成の /privacy を、文書のとおりの文字にして返します。
func privacyPage(t *testing.T, s shopStart, withShop bool) string {
	t.Helper()
	run := bootShop(t, s, withShop)
	if run.err != nil {
		t.Fatal(run.err)
	}
	rec := httptest.NewRecorder()
	run.routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/privacy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if len(rec.Header().Values("Set-Cookie")) != 0 {
		t.Error("the privacy page must not set a cookie")
	}
	return rec.Body.String()
}

// shopNotice は、/privacy の物販の節（見出しから次の見出しまで）です。
func shopNotice(t *testing.T, page string) string {
	t.Helper()
	_, rest, ok := strings.Cut(page, "<h2>"+shopNoticeTitle+"</h2>")
	if !ok {
		t.Fatal("no shop section")
	}
	section, _, ok := strings.Cut(rest, "<h2")
	if !ok {
		t.Fatal("the shop section has no end")
	}
	return section
}

func wantAll(t *testing.T, where, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: missing %q", where, w)
		}
	}
}

func wantNone(t *testing.T, where, text string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(text, w) {
			t.Errorf("%s: must not contain %q", where, w)
		}
	}
}

// TC-183: 物販を有効にすると、/privacy に、カートの Cookie、注文の記録と保持、Stripe と送信サービスへ渡す情報が載る。
// 不変条件: SHOP-INV-50
func TestShopPrivacy_Notice(t *testing.T) {
	always := []string{
		"Cookie", "最後のご利用から30日", // カートの Cookie と保持
		"注文番号", "単価", "数量", "受け取り方", "都道府県", "送料", "運送会社", "送り状番号", // 注文の記録
		"Stripe", "お名前", "電話番号", "メールアドレス", "ご住所", "カードの情報", // 決済と届け先
		"決済サービスで注文を指す番号", "支払いから1日",
		"発送の目安", "ご注文の処理に要る項目", "お届けやお受け渡しの時期の案内",
		"同意とその日時", "メールの送信の状態", // メールをやめた後も、前の注文の記録に残る（Q-83）
	}
	cases := []struct {
		name     string
		env      map[string]string
		want     []string
		unwanted []string
	}{
		{"mail for made-to-order, kept without limit", nil,
			[]string{"自動では消しません", "Cloudflare Email Service", "ご注文受付のお知らせ"},
			[]string{"SendGrid", "Gmail", "送信済みメール", "発送のお知らせ", "Link", "日を過ぎた後に"}},
		{"both mails by SendGrid, 7 years, Link", map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_SHIPMENT_MAIL": "on", "MAIL_PROVIDER": "sendgrid", "SHOP_ORDER_RETENTION_DAYS": "2555", "SHOP_STRIPE_LINK": "on"},
			[]string{"最後の更新から約7年（2555日）を過ぎた後に", "お届け先と送料の確認が済んでいないご注文は、済むまで残します", "SendGrid", "ご注文受付のお知らせ", "発送のお知らせ", "Link"},
			[]string{"Cloudflare", "自動では消しません"}},
		{"mail by Gmail", map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "MAIL_PROVIDER": "gmail", "SHOP_MAIL_API_BASE": "", "MAIL_API_KEY_FILE": writeShopKey(t, t.TempDir(), "app-password", gmailPassword, 0o600)},
			[]string{"Gmail（Google）", "ご注文受付のお知らせ", "送信済みメール"}, []string{"Cloudflare", "SendGrid"}},
		{"shipment mail only", map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"},
			[]string{"Cloudflare Email Service", "発送のお知らせ"}, []string{"ご注文受付のお知らせ"}},
		{"no mail", map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "MAIL_PROVIDER": ""},
			nil, []string{"Cloudflare", "SendGrid", "お知らせ"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			section := shopNotice(t, privacyPage(t, shopStart{env: c.env}, true))
			wantAll(t, "notice", section, append(always, c.want...)...)
			wantNone(t, "notice", section, c.unwanted...)
		})
	}
}

// TC-183: 1年以上の保持の日数には、年を添える。
// 不変条件: SHOP-INV-50
func TestShopPrivacy_RetentionInYears(t *testing.T) {
	for days, want := range map[string]string{"30": "から30日を", "364": "から364日を", "365": "から約1年（365日）を", "550": "から約1.5年（550日）を", "3650": "から約10年（3650日）を"} {
		page := privacyPage(t, shopStart{env: map[string]string{"SHOP_ORDER_RETENTION_DAYS": days}}, true)
		wantAll(t, days, shopNotice(t, page), want)
	}
}

// TC-183: 機能の説明の表の見出しは、保存しない情報の行にも合う。
func TestShopPrivacy_TableHeadings(t *testing.T) {
	section := shopNotice(t, privacyPage(t, shopStart{}, true))
	for _, h := range []string{"データ種別", "扱う情報", "利用の目的", "保存する期間"} {
		wantAll(t, "headings", section, `>`+h+`</th>`, `data-label="`+h+`"`)
	}
	wantNone(t, "headings", section, "保存項目", "保持期間</th>")
}

// TC-269: テスト用の Stripe の鍵で起動すると、記録に警告を1行出し、鍵の値は出さない。本番の鍵では出さない。
func TestShop_WarnsAboutATestKey(t *testing.T) {
	for key, warns := range map[string]bool{"sk_test_canary123": true, "rk_test_canary123": true, "sk_live_canary123": false, "rk_live_canary123": false} {
		_, logs, err := startShop(t, shopStart{secretKeyFile: writeShopKey(t, t.TempDir(), "k", key, 0o600)})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, line := range strings.Split(logs, "\n") {
			if strings.Contains(line, "level=WARN") && strings.Contains(line, "shop config_warning") && strings.Contains(line, "setting=SHOP_STRIPE_SECRET_KEY_FILE") {
				n++
			}
		}
		if (n == 1) != warns || n > 1 {
			t.Errorf("%s: %d warnings", key[:7], n)
		}
		wantNone(t, key[:7], logs, "canary123")
	}
}

// TC-184: 物販を有効にしていないサイトの /privacy には、物販の記載が無い。
// 不変条件: SHOP-INV-50
func TestShopPrivacy_AbsentWithoutTheShop(t *testing.T) {
	for _, s := range []shopStart{{}, {withSite: true, contact: true}} {
		page := privacyPage(t, s, false)
		wantNone(t, "privacy", page, shopNoticeTitle, "カート", "注文", "Stripe", "Cloudflare", "SendGrid", "送り状")
	}
}

// TC-268: サイトの /privacy の決まった文が、カートの Cookie と食い違わず、破棄の画面へ行ける。物販の無いサイトの文は変わらない。
// 不変条件: SHOP-INV-50
func TestShopPrivacy_SiteTextMatchesTheCart(t *testing.T) {
	const noCookieAtAll = "セッションCookieを発行・照合せず"
	const discard = `<a href="/account/delete-confirm"`
	with := privacyPage(t, shopStart{withSite: true}, true)
	wantNone(t, "with the shop", with, noCookieAtAll)
	wantAll(t, "with the shop", with, "見るだけでは、セッションCookieを発行せず", discard)
	if n := strings.Count(with, discard); n != 1 {
		t.Errorf("discard links = %d", n)
	}
	without := privacyPage(t, shopStart{withSite: true, contact: true}, false)
	wantAll(t, "without the shop", without, noCookieAtAll, shopOtherNotice) // Cookie を使わない機能の説明があっても、文は変わらない
	wantNone(t, "without the shop", without, "見るだけでは、セッションCookieを発行せず", discard)
}

// TC-185: 手順書に、メールの鍵のファイルの作り方と、運用で見る記録の出来事がある。
func TestShopDocs_Operations(t *testing.T) {
	wantAll(t, "deploy.md", section(t, "../docs/deploy.md", "## 物販を使う場合"),
		"/dev/null /etc/minimal-web-kit/mail-api-key", "sudoedit /etc/minimal-web-kit/mail-api-key",
		"| `shop mail run failed`", "| `shop stripe read failed`", "| `shop config invalid`", "| `shop config_warning`")
}

// section は、文書の見出し（heading で始まる行）から、同じ深さの次の見出しまでです。
func section(t *testing.T, path, heading string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	level := heading[:strings.Index(heading, " ")+1]
	_, rest, ok := strings.Cut("\n"+string(b), "\n"+heading)
	if !ok {
		t.Fatalf("%s: no section %q", path, heading)
	}
	if i := strings.Index(rest, "\n"+level); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// TC-185: Stripe Link の説明と手順が、手順書・データ台帳・プライバシーのスキルにある。
func TestShopDocs_StripeLink(t *testing.T) {
	shopSection := section(t, "../docs/deploy.md", "## 物販を使う場合")
	if !strings.Contains(shopSection, "\n### Stripe Link") {
		t.Fatal("deploy.md: no Stripe Link section")
	}
	link := section(t, "../docs/deploy.md", "### Stripe Link")
	wantAll(t, "deploy.md", link, "**利点**", "**欠点**", "**有効にする**", "**止める**", "SHOP_STRIPE_LINK=on", "SHOP_STRIPE_LINK=off", "テスト環境", "プライバシーポリシー")

	wantAll(t, "data-inventory.md", section(t, "../docs/data-inventory.md", "## 16. "), "Stripe Link", "SHOP_STRIPE_LINK", "サイトは持ちません", "既定では")

	skill, err := os.ReadFile("../skills/minimal-web-kit-privacy/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^.*SHOP_STRIPE_LINK.*$`).FindString(string(skill))
	wantAll(t, "privacy skill", line, "運営者に確かめ", "docs/deploy.md", "物販を使う場合")
}
