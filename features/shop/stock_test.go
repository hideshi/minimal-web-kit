package shop

import "testing"

// TestStock_Sellable は、売れる数の計算（CALC-5）と、選べる数の上限を確かめます（TC-290）。
// 不変条件: SHOP-INV-76
func TestStock_Sellable(t *testing.T) {
	for _, c := range []struct {
		s                       *stock
		max                     int
		sellable, own, quantity int
		byStock                 bool
	}{
		{&stock{OnHand: 5, Sold: 2, Held: 1}, 3, 2, 2, 2, true},
		{&stock{OnHand: 3, Sold: 3}, 3, 0, 0, 0, true},
		{&stock{OnHand: 1, Sold: 2}, 3, -1, -1, 0, true},
		{&stock{OnHand: 1, Held: 1, OwnHeld: 1}, 3, 0, 1, 1, true},
		{&stock{OnHand: 9999}, 10, 9999, 9999, 10, false},
		{&stock{OnHand: 3}, 3, 3, 3, 3, false},
	} {
		if got := c.s.sellable(); got != c.sellable {
			t.Errorf("%+v: sellable = %d, want %d", *c.s, got, c.sellable)
		}
		if got := c.s.sellableToOwner(); got != c.own {
			t.Errorf("%+v: sellableToOwner = %d, want %d", *c.s, got, c.own)
		}
		if got, by := quantityLimit(c.max, c.s); got != c.quantity || by != c.byStock {
			t.Errorf("%+v: quantityLimit = %d %v, want %d %v", *c.s, got, by, c.quantity, c.byStock)
		}
	}
	if got, by := quantityLimit(3, nil); got != 3 || by {
		t.Errorf("uncounted: quantityLimit = %d, want 3", got)
	}
}
