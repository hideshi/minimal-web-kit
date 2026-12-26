package shop

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// TestSameAddressee は、届け先の氏名と住所のそろえ方と比べ方を確かめます（TC-133、R-4）。
// 不変条件: SHOP-INV-66
func TestSameAddressee(t *testing.T) {
	base := addressee{Name: "見本 花子", Country: "JP", Postal: "100-0001", State: "東京都", City: "見本市", Line1: "見本町1-2-3", Line2: "ABビル 405"}
	with := func(fn func(*addressee)) addressee { a := base; fn(&a); return a }
	for _, c := range []struct {
		name string
		b    addressee
		want bool
	}{
		{"同じ", base, true},
		{"氏名の空白", with(func(a *addressee) { a.Name = "　見本　花子 " }), true},
		{"氏名の空白が無い", with(func(a *addressee) { a.Name = "見本花子" }), true},
		{"郵便番号のハイフンが無い", with(func(a *addressee) { a.Postal = "1000001" }), true},
		{"郵便番号が全角", with(func(a *addressee) { a.Postal = "１００－０００１" }), true},
		{"番地が全角", with(func(a *addressee) { a.Line1 = "見本町１－２－３" }), true},
		{"番地の横棒の種類", with(func(a *addressee) { a.Line1 = "見本町1−2‐3" }), true},
		{"建物が全角で空白なし", with(func(a *addressee) { a.Line2 = "ＡＢビル４０５" }), true},
		{"番地が1文字違う", with(func(a *addressee) { a.Line1 = "見本町1-2-4" }), false},
		{"番地の区切りの場所が違う", with(func(a *addressee) { a.Line1 = "見本町12-3" }), false},
		{"氏名が違う（同じ家の家族）", with(func(a *addressee) { a.Name = "見本 太郎" }), false},
		{"郵便番号が違う", with(func(a *addressee) { a.Postal = "100-0002" }), false},
		{"都道府県が違う", with(func(a *addressee) { a.State = "京都府" }), false},
		{"市区町村が違う", with(func(a *addressee) { a.City = "別の市" }), false},
		{"建物が片方だけ空", with(func(a *addressee) { a.Line2 = "" }), false},
		{"国が違う", with(func(a *addressee) { a.Country = "US" }), false},
		{"半角のカタカナ", with(func(a *addressee) { a.Line2 = "ABﾋﾞﾙ 405" }), false},
		{"数字のすぐ後の長音は横棒", with(func(a *addressee) { a.Line1 = "見本町1ー2ー3" }), true},
		{"数字のすぐ後の長音（全角の数字、半角の長音、空白）", with(func(a *addressee) { a.Line1 = "見本町１ ー２ｰ３" }), true},
		{"数字の後でない長音は別の字", with(func(a *addressee) { a.Line2 = "ABビルー405" }), false},
	} {
		if got := sameAddressee(base, c.b); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if got := sameAddressee(c.b, base); got != c.want {
			t.Errorf("%s（逆）: %v, want %v", c.name, got, c.want)
		}
	}
	dash, long := base, base
	dash.Line2, long.Line2 = "タワ-405", "タワー405"
	if sameAddressee(dash, long) {
		t.Error("a long vowel in a name is taken for a hyphen")
	}
	if sameAddressee(addressee{}, addressee{}) {
		t.Error("two empty addressees are the same")
	}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "to", base)
	if out := fmt.Sprintf("%v %+v %s %#v", base, base, base, base) + log.String(); strings.Contains(out, "見本") || strings.Contains(out, "0001") {
		t.Errorf("the addressee is printed: %s", out)
	}
}
