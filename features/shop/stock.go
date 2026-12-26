package shop

import (
	"fmt"
	"strconv"
)

// maxOnHand は、在庫数の上限です（SHOP-INV-73）。
const maxOnHand = 9999

// stock は、在庫を数える商品の数です（CALC-5）。数えない商品では nil を渡します。
// Sold は売約済み（支払い済み・製作中の注文の数量）、Held は決済中（決済待ちの注文の数量）、OwnHeld は Held のうち見ている本人の分です。
// WhenOut は、在庫がなくなったときの扱いです。
type stock struct {
	OnHand, Sold, Held, OwnHeld int
	WhenOut                     string
}

// 在庫がなくなったときの扱い（SHOP-INV-85）。空の whenOutStop は、売り切れにする（初めの状態）です。
// whenOutMake と whenOutOrder は、注文の行の売り方（ご注文後に用意する）にも使います。
const (
	whenOutStop  = ""
	whenOutMake  = "make"
	whenOutOrder = "order"
)

// afterOrder は、本人に qty 個を売るときの売り方です。空は在庫品、whenOutMake・whenOutOrder はご注文後に用意する行です。
// 在庫で足りない行は、一部でなく行ごと全部をご注文後に用意します。数えない商品（nil）と、売り切れにする商品は、いつも空です。
// 不変条件: SHOP-INV-86
func (s *stock) afterOrder(qty int) string {
	if s == nil || qty <= s.sellableToOwner() {
		return whenOutStop
	}
	return s.WhenOut
}

// short は、本人に qty 個を売るには足りないかです。数えない商品と、在庫がなくなった後も注文を受ける商品では、いつも偽です。
// 不変条件: SHOP-INV-75
func (s *stock) short(qty int) bool {
	return s != nil && s.WhenOut == whenOutStop && qty > s.sellableToOwner()
}

// afterOrderWord は、用意のしかたの画面の語です。
func afterOrderWord(kind string) string {
	if kind == whenOutOrder {
		return "お取り寄せ"
	}
	return "製作"
}

// afterOrderNote は、ご注文後に用意するカートの行の、発送の目安の文です（SCR-3）。left は本人に売れる数です。
func afterOrderNote(kind string, left, qty int, lead string) string {
	word := afterOrderWord(kind)
	if left > 0 {
		return fmt.Sprintf("残り%d点のため、%d点まとめてご注文後に%s: %s", left, qty, word, lead)
	}
	return "在庫なし・ご注文後に" + word + ": " + lead
}

// sellable は、売れる数です。足りなければ負の数になります。
// 不変条件: SHOP-INV-76
func (s stock) sellable() int { return s.OnHand - s.Sold - s.Held }

// sellableToOwner は、本人に売れる数です。本人の決済待ちの分は、決済を始め直すと空くので数えません。
func (s stock) sellableToOwner() int { return s.sellable() + s.OwnHeld }

// quantityLimit は、本人が選べる数の上限です。1回の注文の上限と売れる数の小さい方で、売り切れなら0です。
// byStock は、売れる数の方が小さいことです（案内の文が変わる）。在庫がなくなった後も注文を受ける商品では、いつも1回の注文の上限です。
// 不変条件: SHOP-INV-80
func quantityLimit(limit int, s *stock) (n int, byStock bool) {
	if s == nil || s.WhenOut != whenOutStop || s.sellableToOwner() >= limit {
		return limit, false
	}
	return max(s.sellableToOwner(), 0), true
}

// maxShownLeft は、公開の画面に残りの数を出す最大の数です（SHOP-INV-79。Q-93）。
const maxShownLeft = 3

// shownLeft は、公開の画面に出す残りの数です。出さないときは0です。
// 不変条件: SHOP-INV-79
func (s stock) shownLeft() int {
	if n := s.sellable(); n >= 1 && n <= maxShownLeft {
		return n
	}
	return 0
}

// leftIntro は、残りの案内の最初の文です。
func leftIntro(left int) string { return fmt.Sprintf("残り%d点です。", left) }

// shortNote は、カートの行が売れる数より多いときの案内です（SCR-3）。
func shortNote(left int) string {
	if left == 1 {
		return leftIntro(left) + "数量を1にしてください。"
	}
	return leftIntro(left) + fmt.Sprintf("数量を%d以下にしてください。", left)
}

// leftText は、売れる数より多く入れようとしたときのエラーの文です（SCR-1。カートの画面では今の数だけを言う）。
func leftText(left, inCart int, fromCart bool) string {
	switch {
	case fromCart:
		return leftIntro(left) + fmt.Sprintf("カートに%dつ入っています。", inCart)
	case inCart >= left:
		return leftIntro(left) + fmt.Sprintf("今カートに%dつ入っているので、これ以上は入れられません。", inCart)
	case inCart > 0:
		return leftIntro(left) + fmt.Sprintf("今カートに%dつ入っているので、あと%dつまで入れられます。", inCart, left-inCart)
	case left == 1:
		return leftIntro(left) + "入れられるのは1つだけです。"
	default:
		return leftIntro(left) + fmt.Sprintf("%dつ以下にしてください。", left)
	}
}

// toPrepare は、これから用意する数の文です。売れる数が負で、在庫がなくなった後も注文を受ける商品で使います。
// 不変条件: SHOP-INV-86
func (s stock) toPrepare() string {
	verb := "作る"
	if s.WhenOut == whenOutOrder {
		verb = "取り寄せる"
	}
	return fmt.Sprintf("あと%d点%s", -s.sellable(), verb)
}

// lacks は、足りない数です。在庫がなくなった後も注文を受ける商品では、売れる数の負の分は足りない数でないので、いつも0です。
// 不変条件: SHOP-INV-83
func (s stock) lacks() int {
	if s.WhenOut != whenOutStop {
		return 0
	}
	return max(-s.sellable(), 0)
}

// leftLabel は、在庫の一覧の売れる数の文です（SCR-22）。strong は、運営者がすることのある行（足りない・これから用意する）です。
// 不変条件: SHOP-INV-83、SHOP-INV-86
func (s stock) leftLabel() (text string, strong bool) {
	switch n := s.sellable(); {
	case s.lacks() > 0:
		return lackText(s.lacks()), true
	case n < 0:
		return s.toPrepare(), true
	case n == 0 && s.WhenOut != whenOutStop:
		return "0（ご注文後に" + afterOrderWord(s.WhenOut) + "）", false
	case n == 0:
		return "0（売り切れ）", false
	default:
		return strconv.Itoa(n), false
	}
}

// lackText は、足りない数の文です（SCR-22）。
func lackText(n int) string { return fmt.Sprintf("%d点不足", n) }

// summary は、運営者に見せる今の数の文です（SCR-6）。在庫がなくなった後も注文を受ける商品では、
// 売れる数の負の分は足りない数でなく、これから用意する数です。
func (s stock) summary() string {
	left, later := s.sellable(), ""
	if left < 0 && s.WhenOut != whenOutStop {
		left, later = 0, "（"+s.toPrepare()+"）"
	}
	return fmt.Sprintf("今は、売約済み%d点、決済中%d点、売れる数%d点%sです。", s.Sold, s.Held, left, later)
}
