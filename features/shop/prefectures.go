package shop

// 都道府県（JIS X 0401 のコードと名前）と、地方の分け方、地域の見本。DB・HTTP・時刻を参照しない。

// Prefecture は都道府県です。Code は JIS X 0401 の 1〜47。
type Prefecture struct {
	Code int
	Name string
}

// prefectures は、JIS X 0401 のコードの順の47都道府県です。
var prefectures = []Prefecture{
	{1, "北海道"}, {2, "青森県"}, {3, "岩手県"}, {4, "宮城県"}, {5, "秋田県"}, {6, "山形県"}, {7, "福島県"},
	{8, "茨城県"}, {9, "栃木県"}, {10, "群馬県"}, {11, "埼玉県"}, {12, "千葉県"}, {13, "東京都"}, {14, "神奈川県"},
	{15, "新潟県"}, {16, "富山県"}, {17, "石川県"}, {18, "福井県"}, {19, "山梨県"}, {20, "長野県"}, {21, "岐阜県"}, {22, "静岡県"}, {23, "愛知県"},
	{24, "三重県"}, {25, "滋賀県"}, {26, "京都府"}, {27, "大阪府"}, {28, "兵庫県"}, {29, "奈良県"}, {30, "和歌山県"},
	{31, "鳥取県"}, {32, "島根県"}, {33, "岡山県"}, {34, "広島県"}, {35, "山口県"}, {36, "徳島県"}, {37, "香川県"}, {38, "愛媛県"}, {39, "高知県"},
	{40, "福岡県"}, {41, "佐賀県"}, {42, "長崎県"}, {43, "熊本県"}, {44, "大分県"}, {45, "宮崎県"}, {46, "鹿児島県"}, {47, "沖縄県"},
}

// prefectureName は、コードの都道府県の名前です。範囲の外なら空です。
func prefectureName(code int) string {
	if code < 1 || code > len(prefectures) {
		return ""
	}
	return prefectures[code-1].Name
}

// area は、地域の画面で都道府県をまとめる地方です（JIS の地方の分け方。screens.md の SCR-17）。
type area struct {
	Name     string // 「関東地方」のように「地方」を付ける（地域の名前と重ならないようにする）
	From, To int    // コードの範囲
}

var areas = []area{
	{"北海道・東北地方", 1, 7}, {"関東地方", 8, 14}, {"中部地方", 15, 23}, {"近畿地方", 24, 30}, {"中国・四国地方", 31, 39}, {"九州・沖縄地方", 40, 47},
}

// presetZone は、見本の1つの地域です。
type presetZone struct {
	Name  string
	Codes []int
}

// preset は、地域の見本です（catalog-purchase-plan.md の「地域の初期値」）。
type preset struct {
	Key, Name, Summary string
	Zones              []presetZone
}

func codes(from, to int) []int {
	var out []int
	for c := from; c <= to; c++ {
		out = append(out, c)
	}
	return out
}

// presets は、地域の見本の「全国一律」と「11地域」です。どちらも47都道府県をちょうど1つずつの地域に入れる（SHOP-INV-13）。
var presets = []preset{
	{Key: "uniform", Name: "全国一律", Summary: "47都道府県を1つの地域にします。", Zones: []presetZone{{"全国", codes(1, 47)}}},
	{Key: "eleven", Name: "11地域", Summary: "北海道・東北・関東・信越・北陸・中部・関西・中国・四国・九州・沖縄に分けます。", Zones: []presetZone{
		{"北海道", []int{1}},
		{"東北", codes(2, 7)},
		{"関東", append(codes(8, 14), 19)},
		{"信越", []int{15, 20}},
		{"北陸", codes(16, 18)},
		{"中部", []int{21, 22, 23, 24}},
		{"関西", codes(25, 30)},
		{"中国", codes(31, 35)},
		{"四国", codes(36, 39)},
		{"九州", codes(40, 46)},
		{"沖縄", []int{47}},
	}},
}

// presetByKey は、見本を鍵で引きます。
func presetByKey(key string) (preset, bool) {
	for _, p := range presets {
		if p.Key == key {
			return p, true
		}
	}
	return preset{}, false
}
