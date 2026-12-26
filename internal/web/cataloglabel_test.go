package web

import (
	"os"
	"strings"
	"testing"
)

// TestCatalogLabel_FromEnv は、カタログの呼び名が CATALOG_LABEL から決まり、一覧の呼び名で「一覧」が重ならず、
// 不正な値は値を含まないエラーで断ることを確かめます。
// 不変条件: CATALOG-INV-15
func TestCatalogLabel_FromEnv(t *testing.T) {
	long := strings.Repeat("あ", 20)
	cases := []struct {
		name, value string
		set         bool
		want, list  string
		wantErr     bool
	}{
		{name: "未設定は既定の呼び名", want: "カタログ", list: "カタログの一覧"},
		{name: "設定した呼び名", set: true, value: "商品", want: "商品", list: "商品の一覧"},
		{name: "一覧で終わる呼び名は重ねない", set: true, value: "ギア一覧", want: "ギア一覧", list: "ギア一覧"},
		{name: "前後の空白は除く", set: true, value: " ギア一覧 \n", want: "ギア一覧", list: "ギア一覧"},
		{name: "20文字までは使える", set: true, value: long, want: long, list: long + "の一覧"},
		{name: "21文字は拒否", set: true, value: long + "あ", want: "カタログ", list: "カタログの一覧", wantErr: true},
		{name: "空は拒否", set: true, value: "", want: "カタログ", list: "カタログの一覧", wantErr: true},
		{name: "制御文字は拒否", set: true, value: "ギア\n一覧", want: "カタログ", list: "カタログの一覧", wantErr: true},
		{name: "不正なUTF-8は拒否", set: true, value: "\xff\xfe", want: "カタログ", list: "カタログの一覧", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("CATALOG_LABEL", c.value)
			if !c.set {
				os.Unsetenv("CATALOG_LABEL")
			}
			if got := CatalogLabel(); got != c.want {
				t.Errorf("CatalogLabel() = %q, want %q", got, c.want)
			}
			if got := CatalogListLabel(); got != c.list {
				t.Errorf("CatalogListLabel() = %q, want %q", got, c.list)
			}
			err := CheckCatalogLabel()
			if (err != nil) != c.wantErr {
				t.Fatalf("CheckCatalogLabel() error = %v, wantErr %v", err, c.wantErr)
			}
			if err != nil && (!strings.Contains(err.Error(), "CATALOG_LABEL") || c.value != "" && strings.Contains(err.Error(), c.value)) {
				t.Errorf("error must name the setting and not contain the value: %v", err)
			}
		})
	}
}
