package shop

import "strings"

// 注文の判断。DB・HTTP・時刻を参照しない。

// needsReview は、支払い済みにする注文に要確認の印を付けるかです。住所の要る受け取り方で、カートで選んだ都道府県（chosen）と
// 決済の画面の届け先の都道府県（delivered）が違うか、届け先の都道府県を読めなかった（0）ときに付けます。
// 不変条件: SHOP-INV-28
func needsReview(needsAddress bool, chosen, delivered int) bool {
	return needsAddress && (delivered == 0 || chosen != delivered)
}

// prefectureRomaji は、JIS X 0401 のコードの順の、都道府県のローマ字の名前（小文字、長音の印なし）です。
var prefectureRomaji = []string{
	"hokkaido", "aomori", "iwate", "miyagi", "akita", "yamagata", "fukushima",
	"ibaraki", "tochigi", "gunma", "saitama", "chiba", "tokyo", "kanagawa",
	"niigata", "toyama", "ishikawa", "fukui", "yamanashi", "nagano", "gifu", "shizuoka", "aichi",
	"mie", "shiga", "kyoto", "osaka", "hyogo", "nara", "wakayama",
	"tottori", "shimane", "okayama", "hiroshima", "yamaguchi", "tokushima", "kagawa", "ehime", "kochi",
	"fukuoka", "saga", "nagasaki", "kumamoto", "oita", "miyazaki", "kagoshima", "okinawa",
}

// romajiPlain は、長音の印の付いた字を付かない字にします。
var romajiPlain = strings.NewReplacer("ā", "a", "ī", "i", "ū", "u", "ē", "e", "ō", "o", "\u0304", "")

// prefectureCode は、Stripe の届け先の state を JIS X 0401 のコードにします。読めなければ0です（要確認になる）。
// Stripe の仕様は書き方を決めていないため（PS-47）、日本語の名前（都・府・県は無くてもよい）、ローマ字、ISO 3166-2 の番号を読みます。
// 不変条件: SHOP-INV-28
func prefectureCode(state string) int {
	s := strings.TrimSpace(state)
	for _, p := range prefectures {
		if s == p.Name {
			return p.Code
		}
		for _, suffix := range []string{"都", "府", "県"} {
			if short, ok := strings.CutSuffix(p.Name, suffix); ok && s == short {
				return p.Code
			}
		}
	}
	s = romajiPlain.Replace(strings.ToLower(s))
	if n := strings.TrimPrefix(s, "jp-"); len(n) == 2 && n[0] >= '0' && n[0] <= '9' && n[1] >= '0' && n[1] <= '9' {
		if code := int(n[0]-'0')*10 + int(n[1]-'0'); prefectureName(code) != "" {
			return code
		}
		return 0
	}
	for _, suffix := range []string{" prefecture", "-to", "-fu", "-ken"} {
		if short, ok := strings.CutSuffix(s, suffix); ok {
			s = short
			break
		}
	}
	for i, name := range prefectureRomaji {
		if s == name {
			return i + 1
		}
	}
	return 0
}
