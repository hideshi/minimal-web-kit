package shop

import (
	"slices"
	"testing"
)

// F-1 送料の見本（docs/plans/shop/test-cases.md）。額は作り物。
var (
	f1Normal = Class{ID: 1}            // 通常（既定。1箱に入る数は空）
	f1Long   = Class{ID: 2, PerBox: 3} // 長尺（1箱に入る数 3）

	f1Kanto   = &Zone{ID: 1}
	f1Kyushu  = &Zone{ID: 2}
	f1Okinawa = &Zone{ID: 3}

	f1M1 = Method{NeedsAddress: true, Counting: CountPerClass, FreeOverYen: 30000}
	f1M2 = Method{NeedsAddress: true, Counting: CountMaxClass}
	f1M3 = Method{NeedsAddress: true, Counting: CountPerItem}
	f1M4 = Method{FlatYen: 500, FreeOverYen: 30000}
	f1M5 = Method{NeedsAddress: true, Counting: CountMaxClass}

	// M1〜M3 で同じ表。長尺の沖縄は額なし。
	f1Rates = RateTable{
		{1, 1}: 800, {1, 2}: 1000, {1, 3}: 1500,
		{2, 1}: 2400, {2, 2}: 3200,
	}
	// M5 の表。通常の関東は 0 円の枠、通常の沖縄は額なし。
	f1RatesM5 = RateTable{
		{1, 1}: 0, {1, 2}: 1000,
		{2, 1}: 2400, {2, 2}: 3200, {2, 3}: 2000,
	}
)

// 項目 A〜D。
type f1Item struct {
	id    int64
	class Class
	price int
}

var (
	itemA = f1Item{1, f1Normal, 3000}
	itemB = f1Item{2, f1Long, 9000}
	itemC = f1Item{3, f1Long, 1000}
	itemD = f1Item{4, f1Normal, 2999}
)

type f1Qty struct {
	item f1Item
	qty  int
}

// f2Case は、F-2 期待値の表の1行です。ok が false なら送料と合計を出さない。
type f2Case struct {
	name     string
	cart     []f1Qty
	method   Method
	zone     *Zone
	rates    RateTable
	items    int
	shipping int
	total    int
	ok       bool
	missing  []int64
}

func runF2(t *testing.T, cases []f2Case) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var lines []Line
			var classed []ClassedLine
			for _, q := range c.cart {
				lines = append(lines, Line{ItemID: q.item.id, CartPriceYen: q.item.price, PriceYen: q.item.price, Quantity: q.qty, Buyable: true})
				classed = append(classed, ClassedLine{ItemID: q.item.id, Class: q.item.class, Quantity: q.qty})
			}
			items := ItemsTotal(lines)
			if items != c.items {
				t.Fatalf("items total = %d, want %d", items, c.items)
			}
			yen, ok, missing := Shipping(c.method, c.zone, classed, c.rates, items)
			if ok != c.ok {
				t.Fatalf("shippable = %v (yen %d, missing %v), want %v", ok, yen, missing, c.ok)
			}
			if !ok {
				if !slices.Equal(missing, c.missing) {
					t.Errorf("missing = %v, want %v", missing, c.missing)
				}
				return
			}
			if len(missing) != 0 {
				t.Errorf("missing = %v for a shippable cart", missing)
			}
			if yen != c.shipping {
				t.Errorf("shipping = %d, want %d", yen, c.shipping)
			}
			if got := Total(items, yen); got != c.total {
				t.Errorf("total = %d, want %d", got, c.total)
			}
		})
	}
}

// TestShipping_PerClassByZone は、区分ごとに1回の数え方で、区分と地域の額から送料を出すことを確かめます（TC-36）。
// 不変条件: SHOP-INV-14
func TestShipping_PerClassByZone(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-1", []f1Qty{{itemA, 1}}, f1M1, f1Kanto, f1Rates, 3000, 800, 3800, true, nil},
		{"F2-5", []f1Qty{{itemA, 1}, {itemB, 1}}, f1M1, f1Kanto, f1Rates, 12000, 3200, 15200, true, nil},
		{"F2-6", []f1Qty{{itemA, 1}, {itemB, 1}}, f1M1, f1Kyushu, f1Rates, 12000, 4200, 16200, true, nil},
		{"F2-14", []f1Qty{{itemA, 1}}, f1M1, f1Okinawa, f1Rates, 3000, 1500, 4500, true, nil},
	})
}

// TestShipping_BoxCount は、1箱に入る数のちょうどと1つ超え、1箱に入る数が空の区分を確かめます（TC-37）。
// 不変条件: SHOP-INV-14
func TestShipping_BoxCount(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-2", []f1Qty{{itemA, 3}}, f1M1, f1Kanto, f1Rates, 9000, 800, 9800, true, nil},
		{"F2-3", []f1Qty{{itemB, 3}}, f1M1, f1Kanto, f1Rates, 27000, 2400, 29400, true, nil},
		{"F2-4", []f1Qty{{itemB, 3}, {itemC, 1}}, f1M1, f1Kanto, f1Rates, 28000, 4800, 32800, true, nil},
	})
}

// TestShipping_MaxClassAndPerItem は、いちばん高い区分の1回と、1つずつの数え方を確かめます（TC-38）。
// 不変条件: SHOP-INV-14
func TestShipping_MaxClassAndPerItem(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-7", []f1Qty{{itemA, 1}, {itemB, 1}}, f1M2, f1Kanto, f1Rates, 12000, 2400, 14400, true, nil},
		{"F2-8", []f1Qty{{itemA, 2}, {itemB, 2}}, f1M2, f1Kanto, f1Rates, 24000, 4800, 28800, true, nil},
		{"F2-9", []f1Qty{{itemA, 2}, {itemB, 1}}, f1M3, f1Kanto, f1Rates, 15000, 4000, 19000, true, nil},
	})
}

// TestShipping_FreeLine は、商品の合計が無料のライン以上なら送料は0、ライン −1 円なら額どおりであることを確かめます（TC-39）。
// 不変条件: SHOP-INV-15
func TestShipping_FreeLine(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-10", []f1Qty{{itemB, 3}, {itemA, 1}}, f1M1, f1Kanto, f1Rates, 30000, 0, 30000, true, nil},
		{"F2-11", []f1Qty{{itemB, 3}, {itemD, 1}}, f1M1, f1Kanto, f1Rates, 29999, 3200, 33199, true, nil},
		{"F2-17", []f1Qty{{itemB, 3}, {itemA, 1}}, f1M4, nil, nil, 30000, 0, 30000, true, nil},
	})
}

// TestShipping_FreeLineDoesNotShipTheUnshippable は、無料のライン以上でも、送れない組み合わせは送れないのままであることを確かめます（TC-40）。
// 不変条件: SHOP-INV-15
func TestShipping_FreeLineDoesNotShipTheUnshippable(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-12", []f1Qty{{itemB, 3}, {itemA, 1}}, f1M1, f1Okinawa, f1Rates, 30000, 0, 0, false, []int64{itemB.id}},
	})
}

// TestShipping_NoRateIsUnshippable は、区分にその地域の額が無ければ送れないで、0円にしないことを確かめます（TC-41）。
// 不変条件: SHOP-INV-14
func TestShipping_NoRateIsUnshippable(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-13", []f1Qty{{itemB, 1}}, f1M1, f1Okinawa, f1Rates, 9000, 0, 0, false, []int64{itemB.id}},
	})
}

// TestShipping_PrefectureWithoutZone は、どの地域にも入らない都道府県へは送れないことを確かめます（TC-42）。
// 不変条件: SHOP-INV-13
func TestShipping_PrefectureWithoutZone(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-15", []f1Qty{{itemA, 1}}, f1M1, nil, f1Rates, 3000, 0, 0, false, []int64{itemA.id}},
	})
}

// TestShipping_NoAddressMethodIsFlat は、住所が要らない受け取り方は、定額と無料のラインで送料を出すことを確かめます（TC-44）。
// 不変条件: SHOP-INV-16
func TestShipping_NoAddressMethodIsFlat(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-16", []f1Qty{{itemA, 1}}, f1M4, nil, nil, 3000, 500, 3500, true, nil},
		{"F2-17", []f1Qty{{itemB, 3}, {itemA, 1}}, f1M4, nil, nil, 30000, 0, 30000, true, nil},
	})
}

// TestShipping_ZeroYenRateIsShippable は、送料の表の 0 円の枠は「送れる、送料 0」で、額なしと取り違えないことを確かめます（TC-201）。
// 不変条件: SHOP-INV-14
func TestShipping_ZeroYenRateIsShippable(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-18", []f1Qty{{itemA, 1}}, f1M5, f1Kanto, f1RatesM5, 3000, 0, 3000, true, nil},
	})
}

// TestShipping_MaxClassStillNeedsEveryRate は、いちばん高い区分の数え方でも、安いほうの区分に額が無ければ送れないことを確かめます（TC-202）。
// 不変条件: SHOP-INV-14
func TestShipping_MaxClassStillNeedsEveryRate(t *testing.T) {
	runF2(t, []f2Case{
		{"F2-19", []f1Qty{{itemA, 1}, {itemB, 1}}, f1M5, f1Okinawa, f1RatesM5, 12000, 0, 0, false, []int64{itemA.id}},
	})
}

// TestItemsTotal_UsesCurrentPriceAndSkipsUnbuyable は、小計は行の価格でなく今の価格で出し、買えない行は合計に入れないことを確かめます（TC-45）。
// 不変条件: SHOP-INV-52
func TestItemsTotal_UsesCurrentPriceAndSkipsUnbuyable(t *testing.T) {
	lines := []Line{
		{ItemID: itemA.id, CartPriceYen: 3000, PriceYen: 3500, Quantity: 2, Buyable: true},
		{ItemID: itemD.id, CartPriceYen: 2999, PriceYen: 2999, Quantity: 1, Buyable: false}, // 非公開になった D
	}
	if got := LineSubtotal(lines[0].PriceYen, lines[0].Quantity); got != 7000 {
		t.Errorf("subtotal of A = %d, want 7000", got)
	}
	if got := ItemsTotal(lines); got != 7000 {
		t.Errorf("items total = %d, want 7000", got)
	}
}

// TestShipping_MaxClassTieUsesHigherFee は、いちばん高い区分の1回の数え方で、同じ額の区分が2つあり1箱に入る数が違うとき、
// 送料が高くなるほうの箱の数で数えることを確かめます（テストケース表にまだ無い。design.md の CALC-2 が決めていない所の担当の案。Q-43）。
// 不変条件: SHOP-INV-14
func TestShipping_MaxClassTieUsesHigherFee(t *testing.T) {
	wide := Class{ID: 7, PerBox: 5}
	narrow := Class{ID: 8, PerBox: 2}
	rates := RateTable{{7, 1}: 1000, {8, 1}: 1000}
	for _, lines := range [][]ClassedLine{
		{{ItemID: 1, Class: wide, Quantity: 2}, {ItemID: 2, Class: narrow, Quantity: 2}},
		{{ItemID: 2, Class: narrow, Quantity: 2}, {ItemID: 1, Class: wide, Quantity: 2}},
	} {
		// 全体の数量4。1箱に5つなら1箱、2つなら2箱。並びによらず2箱の 2,000。
		yen, ok, _ := Shipping(f1M2, f1Kanto, lines, rates, 0)
		if !ok || yen != 2000 {
			t.Errorf("shipping = %d (ok %v), want 2000", yen, ok)
		}
	}
}

// TestShipping_SpecInputsAwayFromBoundaries は、F-2 の境目から離れた入力を仕様（CALC-2・CALC-3）から選んで確かめます
// （テストケース表にまだ無い。dev-test-first の手順3aで足した）。
// 不変条件: SHOP-INV-14
func TestShipping_SpecInputsAwayFromBoundaries(t *testing.T) {
	runF2(t, []f2Case{
		// 長尺5つ（B×2、C×3）は ⌈5÷3⌉=2 箱。九州 3,200×2。
		{"長尺5つ・九州", []f1Qty{{itemB, 2}, {itemC, 3}}, f1M1, f1Kyushu, f1Rates, 21000, 6400, 27400, true, nil},
		// 1つずつ: 通常3つ（A×3）は 1,000×3。1箱に入る数は使わない。
		{"1つずつ・通常3つ・九州", []f1Qty{{itemA, 3}}, f1M3, f1Kyushu, f1Rates, 9000, 3000, 12000, true, nil},
		// 住所が要らない受け取り方で、ラインを大きく超える合計 39,000 は 0。
		{"手渡し・ラインを大きく超える", []f1Qty{{itemB, 3}, {itemC, 3}, {itemA, 3}}, f1M4, nil, nil, 39000, 0, 39000, true, nil},
	})
}
