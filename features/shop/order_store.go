package shop

import (
	"context"
	"database/sql"
	"errors"

	"minimal-web-kit/internal/store"
)

// newOrder は、決済の画面を作った後に保存する決済待ちの注文です（DD-6 の shop_orders）。
// 届け先・メールアドレス・電話番号は持ちません（Stripe が正本）。
type newOrder struct {
	Number            string
	Owner             string
	MethodName        string
	MethodDescription string
	NeedsAddress      bool
	ZoneName          string
	Pref              int // 住所の要らない受け取り方なら0
	ItemsTotal        int
	Shipping          int
	Total             int
	SessionID         string
	ExpiresAt         int64
	Consent           bool
	Lines             []orderLine
}

// orderLine は、注文の行です。決済の作成の時の項目の名前と価格を写します（項目が後で変わっても注文は変わらない）。
type orderLine struct {
	ItemID      int64
	Name        string
	UnitPrice   int
	Quantity    int
	MadeToOrder bool
	LeadTime    string
}

// errCartMoved は、注文を保存する時に、所有者のカートの行が見積もった行（商品と数量）と違ったことです（DD-8 の手順4）。
var errCartMoved = errors.New("shop cart changed before the order was saved")

// errNumberTaken は、注文番号が既にあったことです（SHOP-INV-53 の一意）。
var errNumberTaken = errors.New("shop order number taken")

// PendingOrder は、所有者の決済待ちの注文の番号と決済の画面の識別子です（SHOP-INV-55。1つだけ）。
func (s *Store) PendingOrder(ctx context.Context, owner string) (number, sessionID string, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT number, stripe_session_id FROM shop_orders WHERE owner_id = ? AND status = 'pending'`, owner).Scan(&number, &sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return number, sessionID, err == nil, err
}

// DeletePendingOrder は、終わらせた決済の画面の注文を消します。決済待ちのままのときだけ消します（行は CASCADE）。
func (s *Store) DeletePendingOrder(ctx context.Context, owner, number string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM shop_orders WHERE owner_id = ? AND number = ? AND status = 'pending'`, owner, number)
	return err
}

// OrderNumberTaken は、その注文番号の注文が既にあるかです（作り直しの判断。SHOP-INV-53）。
func (s *Store) OrderNumberTaken(ctx context.Context, number string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM shop_orders WHERE number = ?`, number).Scan(&n)
	return n > 0, err
}

// SavePendingOrder は、決済待ちの注文と行を1つのトランザクションで保存します。同じトランザクションの中で、
// 所有者のカートの行が見積もった行（商品と数量）と同じことを確かめ、違えば保存しません（errCartMoved。DD-8 の手順4、形式モデルの I-1）。
// 不変条件: SHOP-INV-53、SHOP-INV-55
func (s *Store) SavePendingOrder(ctx context.Context, o newOrder, now int64) error {
	return store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		rows, err := c.QueryContext(ctx, `SELECT item_id, quantity FROM shop_cart_lines WHERE owner_id = ?`, o.Owner)
		if err != nil {
			return err
		}
		inCart := map[int64]int{}
		for rows.Next() {
			var id int64
			var q int
			if err := rows.Scan(&id, &q); err != nil {
				rows.Close()
				return err
			}
			inCart[id] = q
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(inCart) != len(o.Lines) {
			return errCartMoved
		}
		for _, l := range o.Lines {
			if q, ok := inCart[l.ItemID]; !ok || q != l.Quantity {
				return errCartMoved
			}
		}
		var taken int
		if err := c.QueryRowContext(ctx, `SELECT count(*) FROM shop_orders WHERE number = ?`, o.Number).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return errNumberTaken
		}
		var pref, consentAt any
		if o.Pref > 0 {
			pref = o.Pref
		}
		if o.Consent {
			consentAt = now
		}
		res, err := c.ExecContext(ctx, `INSERT INTO shop_orders (number, owner_id, status, method_name, method_description, needs_address, zone_name, pref_code,
				items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, consent_at, created_at, updated_at)
			VALUES (?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			o.Number, o.Owner, o.MethodName, o.MethodDescription, o.NeedsAddress, o.ZoneName, pref,
			o.ItemsTotal, o.Shipping, o.Total, o.SessionID, o.ExpiresAt, o.Consent, consentAt, now, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for i, l := range o.Lines {
			if _, err := c.ExecContext(ctx, `INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, i+1, l.ItemID, l.Name, l.UnitPrice, l.Quantity, l.MadeToOrder, l.LeadTime); err != nil {
				return err
			}
		}
		return nil
	})
}
