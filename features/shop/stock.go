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
func quantityLimit(limit int, s *stock) int {
	if s == nil {
		return limit
	}
	return min(limit, max(s.sellableToOwner(), 0))
}

// summary は、運営者に見せる今の数の文です（SCR-6）。
func (s stock) summary() string {
	return fmt.Sprintf("今は、売約済み%d点、決済中%d点、売れる数%d点です。", s.Sold, s.Held, s.sellable())
}
