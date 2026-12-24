package shop

import "fmt"

// maxOnHand は、手元の数の上限です（SHOP-INV-73）。
const maxOnHand = 9999

// stock は、在庫を数える商品の数です（CALC-5）。数えない商品では nil を渡します。
// Sold は売約済み（支払い済み・製作中の注文の数量）、Held は決済中（決済待ちの注文の数量）、OwnHeld は Held のうち見ている本人の分です。
type stock struct {
	OnHand, Sold, Held, OwnHeld int
}

// sellable は、売れる数です。足りなければ負の数になります。
// 不変条件: SHOP-INV-76
func (s stock) sellable() int { return s.OnHand - s.Sold - s.Held }

// sellableToOwner は、本人に売れる数です。本人の決済待ちの分は、決済を始め直すと空くので数えません。
func (s stock) sellableToOwner() int { return s.sellable() + s.OwnHeld }

// quantityLimit は、本人が選べる数の上限です。1回の注文の上限と売れる数の小さい方で、売り切れなら0です。
// byStock は、売れる数の方が小さいことです（案内の文が変わる）。
// 不変条件: SHOP-INV-80
func quantityLimit(limit int, s *stock) (n int, byStock bool) {
	if s == nil || s.sellableToOwner() >= limit {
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

// summary は、運営者に見せる今の数の文です（SCR-6）。
func (s stock) summary() string {
	return fmt.Sprintf("今は、売約済み%d点、決済中%d点、売れる数%d点です。", s.Sold, s.Held, s.sellable())
}
