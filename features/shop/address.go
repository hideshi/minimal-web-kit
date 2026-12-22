package shop

import (
	"strings"
	"unicode"
)

// 届け先の比べ方。DB・HTTP・時刻を参照しない。

// addressee は、同じ送り状番号の照らし合わせで比べる、届け先の氏名と住所です。比べるたびに Stripe から読み、どこにも残しません。
// 書式の出力と記録は伏せた語になります（recipient.go）。
// 不変条件: SHOP-INV-29
type addressee struct {
	Name, Country, Postal, State, City, Line1, Line2 string
}

// sameAddressee は、2つの届け先の氏名と住所が全部の欄で同じかを返します。全角と半角の英数字と記号、空白、横棒の種類、郵便番号の
// 横棒の有無の違いは同じとみなし、そのほかの書き方の違い（半角のカタカナ、異体字等）は違うとみなします（まとめない側に倒す）。
// 氏名か住所の無いものは、同じと言えないので、違うとみなします。
// 不変条件: SHOP-INV-66
func sameAddressee(a, b addressee) bool {
	return a.complete() && a.normalized() == b.normalized()
}

// complete は、比べるのに要る氏名と番地があるかです。
func (a addressee) complete() bool {
	n := a.normalized()
	return n.Name != "" && n.Line1 != ""
}

func (a addressee) normalized() addressee {
	return addressee{Name: plainText(a.Name), Country: plainText(a.Country), Postal: strings.ReplaceAll(plainText(a.Postal), "-", ""),
		State: plainText(a.State), City: plainText(a.City), Line1: plainText(a.Line1), Line2: plainText(a.Line2)}
}

// plainText は、全角の英数字と記号を半角に、横棒の種類を「-」にそろえ、空白を除きます。長音の記号は、数字のすぐ後にあるときだけ
// 横棒とみなします（番地の「1ー2ー3」。名前や建物の名前の長音は変えない。Q-69）。
func plainText(s string) string {
	var last rune // 1つ前に残した字
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return -1
		case r >= '！' && r <= '～':
			r = r - '！' + '!'
		case strings.ContainsRune("‐‑–—―−", r), strings.ContainsRune("ーｰ", r) && last >= '0' && last <= '9':
			r = '-'
		}
		last = r
		return r
	}, s)
}
