package shop

// 送料と額の計算（design.md の DD-2 の R-1。業務の判断）。
// このファイルは DB・HTTP・今の時刻を参照しない（TC-188 の検査）。手順の調整が読んだ値を渡す。

// Counting は、住所が要る受け取り方の送料の数え方です（CL-1）。
type Counting string

const (
	CountPerClass Counting = "per_class" // 区分ごとに1回
	CountMaxClass Counting = "max_class" // いちばん高い区分の1回
	CountPerItem  Counting = "per_item"  // 1つずつ
)

// Method は、計算に使う受け取り方の値です。FreeOverYen が0なら無料のラインなし。
type Method struct {
	NeedsAddress bool
	Counting     Counting
	FlatYen      int
	FreeOverYen  int
}

// Class は送料区分です。PerBox が0なら、1箱に入る数は空（数量によらず1箱）。
type Class struct {
	ID     int64
	PerBox int
}

// Zone は地域です。都道府県がどの地域にも入らないときは nil を渡す。
type Zone struct {
	ID int64
}

// RateKey は、受け取り方の送料の表の1つの枠（区分×地域）です。
type RateKey struct {
	ClassID int64
	ZoneID  int64
}

// RateTable は、1つの受け取り方の送料の表です。枠が無ければ額なし（0円の枠とは別）。
type RateTable map[RateKey]int

// ClassedLine は、送料の計算に渡すカートの1行です（買える行だけ）。
type ClassedLine struct {
	ItemID   int64
	Class    Class
	Quantity int
}

// Line は、小計と商品の合計の計算に渡すカートの1行です。
// CartPriceYen はカートに入れた時の価格（TERM-24）で、計算には使わない（SHOP-INV-52）。
type Line struct {
	ItemID       int64
	CartPriceYen int
	PriceYen     int
	Quantity     int
	Buyable      bool
}

// LineSubtotal は、行の小計です（CALC-1）。
func LineSubtotal(price, qty int) int { return price * qty }

// ItemsTotal は、買える行の小計の和です（CALC-1）。
func ItemsTotal(lines []Line) int {
	total := 0
	for _, l := range lines {
		if l.Buyable {
			total += LineSubtotal(l.PriceYen, l.Quantity)
		}
	}
	return total
}

// Shipping は、送料を計算します（CALC-2・CALC-3）。ok が false のとき yen は使わない。
// 不変条件: SHOP-INV-13（地域の無い都道府県）、SHOP-INV-14、SHOP-INV-15、SHOP-INV-16
func Shipping(method Method, zone *Zone, lines []ClassedLine, rates RateTable, itemsTotal int) (yen int, ok bool, missing []int64) {
	if !method.NeedsAddress {
		if freeShipping(method, itemsTotal) {
			return 0, true, nil
		}
		return method.FlatYen, true, nil
	}
	// 送れないかを、無料のラインより先に見る（SHOP-INV-15）。
	for _, l := range lines {
		if zone == nil {
			missing = append(missing, l.ItemID)
			continue
		}
		if _, found := rates[RateKey{l.Class.ID, zone.ID}]; !found {
			missing = append(missing, l.ItemID)
		}
	}
	if len(missing) > 0 {
		return 0, false, missing
	}
	if freeShipping(method, itemsTotal) {
		return 0, true, nil
	}
	// 区分ごとの数量（区分は出てきた順）。
	var classes []Class
	qty := map[int64]int{}
	all := 0
	for _, l := range lines {
		if _, seen := qty[l.Class.ID]; !seen {
			classes = append(classes, l.Class)
		}
		qty[l.Class.ID] += l.Quantity
		all += l.Quantity
	}
	rate := func(c Class) int { return rates[RateKey{c.ID, zone.ID}] }
	switch method.Counting {
	case CountPerClass:
		for _, c := range classes {
			yen += rate(c) * boxes(qty[c.ID], c.PerBox)
		}
	case CountMaxClass:
		// いちばん高い額の区分で、全体の数量を数える。同じ額の区分が2つ以上なら、高くなるほうを使う。
		top := -1
		for _, c := range classes {
			if rate(c) > top {
				top = rate(c)
			}
		}
		for _, c := range classes {
			if rate(c) == top {
				yen = max(yen, top*boxes(all, c.PerBox))
			}
		}
	case CountPerItem:
		for _, c := range classes {
			yen += rate(c) * qty[c.ID]
		}
	default:
		return 0, false, nil
	}
	return yen, true, nil
}

// freeShipping は、商品の合計が無料のライン以上かです。ラインが無ければ false。
func freeShipping(method Method, itemsTotal int) bool {
	return method.FreeOverYen > 0 && itemsTotal >= method.FreeOverYen
}

// boxes は、箱の数です。1箱に入る数が空（0）なら、数量によらず1箱。
func boxes(qty, perBox int) int {
	if perBox <= 0 {
		return 1
	}
	return (qty + perBox - 1) / perBox
}

// Total は、合計です（CALC-4）。
func Total(itemsTotal, shipping int) int { return itemsTotal + shipping }
