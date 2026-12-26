package shop

import "testing"

// TestPrefectureCode は、Stripe の届け先の都道府県の書き方（日本語、ローマ字、ISO 3166-2）を同じコードに読むことを確かめます。
// 不変条件: SHOP-INV-28
func TestPrefectureCode(t *testing.T) {
	for in, want := range map[string]int{
		"東京都": 13, " 東京都 ": 13, "東京": 13, "Tokyo": 13, "TOKYO": 13, "tokyo-to": 13, "Tōkyō": 13, "JP-13": 13, "jp-13": 13, "13": 13,
		"北海道": 1, "Hokkaido": 1, "Hokkaidō": 1, "JP-01": 1, "01": 1,
		"京都府": 26, "京都": 26, "Kyoto": 26, "Kyoto-fu": 26, "大阪": 27, "Osaka Prefecture": 27, "Hyogo": 28, "Hyōgo-ken": 28,
		"大分県": 44, "Oita": 44, "Ōita": 44, "沖縄県": 47, "JP-47": 47,
		"": 0, "都": 0, "どこか": 0, "東京都千代田区": 0, "JP-00": 0, "JP-48": 0, "48": 0, "0": 0, "US-13": 0, "-ken": 0, "JP-": 0,
	} {
		if got := prefectureCode(in); got != want {
			t.Errorf("prefectureCode(%q) = %d, want %d", in, got, want)
		}
	}
	// 47都道府県のどの書き方も、自分のコードに戻る（ローマ字の表の書き落としと重なりを見つける）
	for _, p := range prefectures {
		if prefectureCode(p.Name) != p.Code || prefectureCode(prefectureRomaji[p.Code-1]) != p.Code {
			t.Errorf("%d %s %s does not round-trip", p.Code, p.Name, prefectureRomaji[p.Code-1])
		}
	}
}

// 不変条件: SHOP-INV-28
func TestNeedsReview(t *testing.T) {
	for _, c := range []struct {
		needsAddress      bool
		chosen, delivered int
		want              bool
	}{{true, 13, 13, false}, {true, 13, 14, true}, {true, 13, 0, true}, {true, 0, 0, true}, {false, 0, 0, false}, {false, 0, 13, false}} {
		if got := needsReview(c.needsAddress, c.chosen, c.delivered); got != c.want {
			t.Errorf("needsReview(%v, %d, %d) = %v", c.needsAddress, c.chosen, c.delivered, got)
		}
	}
}
