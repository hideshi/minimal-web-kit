package web

import (
	"os"
	"strings"
)

// DefaultCatalogLabel は、CATALOG_LABEL を設定しないときのカタログの呼び名です。
const DefaultCatalogLabel = "カタログ"

// maxCatalogLabelRunes は、カタログの呼び名の上限の文字数です。メニューの1項目に収まる長さにします。
const maxCatalogLabelRunes = 20

// CatalogLabel は、公開ページのメニュー・見出し・題名・説明文に出すカタログの呼び名（CATALOG_LABEL）を返します。
// カタログと、カタログへ戻るリンクを持つ機能（物販）が同じ呼び名を使えるように、Core に置きます。
// 未設定か不正なら DefaultCatalogLabel を返します。不正な値は、カタログの起動時に CheckCatalogLabel で拒否します。
func CatalogLabel() string {
	label, err := catalogLabelFromEnv()
	if err != nil || label == "" {
		return DefaultCatalogLabel
	}
	return label
}

// CatalogListLabel は、公開の一覧へのリンクに使う呼び名です（「カタログの一覧」）。
// 呼び名が「一覧」で終わるときは、言葉が重ならないようにそのまま返します（「ギア一覧」）。
func CatalogListLabel() string {
	label := CatalogLabel()
	if strings.HasSuffix(label, "一覧") {
		return label
	}
	return label + "の一覧"
}

// CheckCatalogLabel は、CATALOG_LABEL が設定されていれば、使える値かを確かめます。エラーに値を含めません。
func CheckCatalogLabel() error {
	_, err := catalogLabelFromEnv()
	return err
}

func catalogLabelFromEnv() (string, error) {
	raw, ok := os.LookupEnv("CATALOG_LABEL")
	if !ok {
		return "", nil
	}
	return displayName("CATALOG_LABEL", raw, maxCatalogLabelRunes)
}
