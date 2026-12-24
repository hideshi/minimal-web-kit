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

// 注文の状態です。決済待ち（pending）は、運営者の操作の対象ではありません。
const (
	statusPaid       = "paid"
	statusMaking     = "making"
	statusShipped    = "shipped"
	statusHandedOver = "handed_over"
	statusCancelled  = "cancelled"
)

// orderMove は、運営者が注文の状態を from から to へ変えられるかの答えです。
type orderMove int

const (
	moveRefused  orderMove = iota // 遷移の表に無い
	moveMismatch                  // 表にはあるが、この受け取り方では選べない（手渡しの発送済み、住所の要る注文の受け渡し済み）
	moveAllowed                   // 変えられるか、同じ状態のまま
)

// checkMove は、遷移の表（TR-4〜TR-8、TR-17、TR-24）と受け取り方に照らします。
// 不変条件: SHOP-INV-32、SHOP-INV-34、SHOP-INV-65
func checkMove(from, to string, needsAddress bool) orderMove {
	open := func(s string) bool { return s == statusPaid || s == statusMaking }
	done := func(s string) bool { return s == statusShipped || s == statusHandedOver || s == statusCancelled }
	switch {
	case !open(from) && !done(from), !open(to) && !done(to):
		return moveRefused
	case from == to, open(to), to == statusCancelled:
		return moveAllowed
	case done(from):
		return moveRefused
	case to == statusShipped && !needsAddress, to == statusHandedOver && needsAddress:
		return moveMismatch
	}
	return moveAllowed
}

// delivered は、商品がお店の手元を離れた状態か（発送済みか受け渡し済み）です。手元の数から減らした分を持つのは、この状態の注文だけです。
// 不変条件: SHOP-INV-77
func delivered(status string) bool { return status == statusShipped || status == statusHandedOver }

// needsCompare は、今の値（status・carrier・parcels）の注文に ch を保存する前に、同じ送り状番号のほかの注文と届け先を比べるかです。
// 発送済みになるときと、運送会社か送り状番号が変わるときに比べます。番号をそのままにして状態を戻すだけなら比べません。
// 不変条件: SHOP-INV-66
func needsCompare(status, carrier string, parcels []string, ch orderChange) bool {
	return len(ch.Parcels) > 0 && (ch.Status == statusShipped && status != statusShipped || carrier != ch.Carrier || !slices.Equal(parcels, ch.Parcels))
}

// carriers は、運送会社の固定の一覧です（CL-9）。ほかの会社は、運営者が名前を入れます。
// 不変条件: SHOP-INV-68
var carriers = []string{"ヤマト運輸", "佐川急便", "日本郵便", "西濃運輸", "福山通運"}

const (
	maxTrackingLetters = 40
	maxParcels         = 50
)

// parseTracking は、1行に1つの送り状番号を読みます。空の行は飛ばし、全角の英数字と、日本語の入力や
// 写し取りで混ざる横棒は半角に、英字は大文字に直します。途中の空白は、2つの番号を1つにつなぐ恐れがあるので、取り除かずに拒みます。
// 形の合わない行があるか多すぎれば ok が偽、同じ番号（trackingKey）が2回あれば twice が真です。
// 不変条件: SHOP-INV-66
func parseTracking(raw string) (numbers []string, twice, ok bool) {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		n := strings.Map(func(r rune) rune {
			if r >= '！' && r <= '～' {
				r = r - '！' + '!'
			}
			switch {
			case strings.ContainsRune("‐‑–—―−ーｰ", r):
				return '-'
			case r >= 'a' && r <= 'z':
				return r - 'a' + 'A'
			}
			return r
		}, strings.TrimSpace(line))
		if n == "" {
			continue
		}
		if len(n) > maxTrackingLetters || strings.Trim(n, "-") == "" || strings.ContainsFunc(n, func(r rune) bool {
			return r != '-' && (r < '0' || r > '9') && (r < 'A' || r > 'Z')
		}) {
			return nil, false, false
		}
		twice = twice || slices.ContainsFunc(numbers, func(other string) bool { return trackingKey(other) == trackingKey(n) })
		numbers = append(numbers, n)
	}
	return numbers, twice, len(numbers) <= maxParcels
}

// trackingKey は、同じ荷物の番号かを比べる形です。送り状の控えと運送会社の画面で横棒の有無が違うので、横棒を除きます。
// 不変条件: SHOP-INV-66
func trackingKey(number string) string { return strings.ReplaceAll(number, "-", "") }

// carrierKey は、同じ運送会社かを比べる形です。「その他」に入れた名前の、途中の空白の有無を同じとみなします。
// 不変条件: SHOP-INV-66
func carrierKey(name string) string { return strings.NewReplacer(" ", "", "　", "").Replace(name) }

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
