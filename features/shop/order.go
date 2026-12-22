package shop

import (
	"slices"
	"strings"
)

// 注文の判断。DB・HTTP・時刻を参照しない。

// needsReview は、支払い済みにする注文に要確認の印を付けるかです。住所の要る受け取り方で、カートで選んだ都道府県（chosen）と
// 決済の画面の届け先の都道府県（delivered）が違うか、届け先の都道府県を読めなかった（0）ときに付けます。
// 不変条件: SHOP-INV-28
func needsReview(needsAddress bool, chosen, delivered int) bool {
	return needsAddress && (delivered == 0 || chosen != delivered)
}

// reviewText は、要確認の注文の詳細に出す、都道府県と地域の比べ方の文です。chosen はカートで選んだ都道府県、delivered は
// 届け先の都道府県（読めなければ0）、zones は開いたときの地域の設定です。注文は当時の送料の表を持たないので、額は出しません。
// 不変条件: SHOP-INV-28
func reviewText(chosen, delivered int, zones []ShipZone) string {
	if delivered == 0 {
		return "お届け先の都道府県を読めないため、地域を比べられません。"
	}
	if chosen == delivered {
		// 印は付いた後に自動では外れない。同じ都道府県で印が付くのは、支払いの時に読めなかった注文だけ（needsReview）
		return "支払いの時はお届け先の都道府県を読み取れませんでしたが、今は読めました。選んだ都道府県と同じ" + prefectureName(chosen) + "なので、送料は変わりません。"
	}
	text := "選んだ都道府県（" + prefectureName(chosen) + "）と、お届け先の都道府県（" + prefectureName(delivered) + "）が違います。"
	from, to := zoneOf(zones, chosen), zoneOf(zones, delivered)
	switch {
	case from == nil || to == nil:
		return text + "今の地域の設定に入っていない都道府県があるため、地域を比べられません。"
	case from.ID == to.ID:
		return text + "どちらも「" + from.Name + "」なので、送料は変わりません。"
	default:
		return text + "地域が「" + from.Name + "」から「" + to.Name + "」に変わります。送料が変わることがあります。"
	}
}

// zoneOf は、都道府県の入っている地域です。無ければ nil です。
func zoneOf(zones []ShipZone, pref int) *ShipZone {
	for i := range zones {
		if slices.Contains(zones[i].Codes, pref) {
			return &zones[i]
		}
	}
	return nil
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
