package web

import (
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultSiteName は、SITE_NAME を設定しないときのサイトの名前です。
const DefaultSiteName = "minimal-web-kit"

// maxSiteNameRunes は、サイトの名前の上限の文字数です。ヘッダーと題名に収まる長さにします。
const maxSiteNameRunes = 40

// SiteName は、管理画面のヘッダー・題名・フッターと、公開ページの既定の表示に使うサイトの名前（SITE_NAME）を返します。
// 未設定か不正なら DefaultSiteName を返します。不正な値は CheckSiteName が起動時に拒否します。
func SiteName() string {
	name, err := siteNameFromEnv()
	if err != nil || name == "" {
		return DefaultSiteName
	}
	return name
}

// ConfiguredSiteName は、SITE_NAME が設定されていて使える値なら、それを返します。未設定か不正なら空です。
// 既定の名前では足りない場面（複数のサイトの通知を1か所で見分ける等）に使います。
func ConfiguredSiteName() string {
	name, err := siteNameFromEnv()
	if err != nil {
		return ""
	}
	return name
}

// CheckSiteName は、SITE_NAME が設定されていれば、使える値かを確かめます。エラーに値を含めません。
func CheckSiteName() error {
	_, err := siteNameFromEnv()
	return err
}

func siteNameFromEnv() (string, error) {
	raw, ok := os.LookupEnv("SITE_NAME")
	if !ok {
		return "", nil
	}
	return displayName("SITE_NAME", raw, maxSiteNameRunes)
}

// displayName は、環境変数 key で受け取った、画面に出す1行の名前を検査し、前後の空白を除いて返します。
// エラーに値を含めません。
func displayName(key, raw string, maxRunes int) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%s must not be blank (unset it to use the default)", key)
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxRunes {
		return "", fmt.Errorf("%s must be valid UTF-8 and at most %d characters", key, maxRunes)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%s must not contain control characters", key)
		}
	}
	return name, nil
}
