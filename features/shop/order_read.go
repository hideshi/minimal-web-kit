package shop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// 注文の管理画面（SCR-7・SCR-8）が読む問い合わせ。決済待ちの注文はどれも返しません（支払われていない注文に運営者の対応は無い）。

// orderFilter は、注文の一覧の絞り込みです。Statuses のどれかに当たるか、Marked が真で印のある注文を出します。
type orderFilter struct {
	Statuses []string
	Marked   bool
}

// orderRow は、注文の一覧の1行です。
type orderRow struct {
	ID           int64
	Number       string
	Status       string
	NeedsReview  bool
	MailFailed   bool // 送信に失敗したメールがある（運営者が自分で知らせたと記録したものと、キャンセルの注文は数えない）
	MethodName   string
	NeedsAddress bool
	Pref         int
	TotalYen     int
	PaidAt       time.Time
	FirstItem    string
	Lines        int
	MadeToOrder  bool // 受注生産の行がある
	AfterOrder   bool // ご注文後に用意する行がある
}

// Orders は、注文を支払いの新しい順に返します。
// 不変条件: SHOP-INV-31
func (s *Store) Orders(ctx context.Context, filter orderFilter, limit, offset int) ([]orderRow, error) {
	statuses, err := json.Marshal(append([]string{}, filter.Statuses...))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, number, status, needs_review, mail_failed, method_name, needs_address, COALESCE(pref_code, 0), total_yen, COALESCE(paid_at, 0),
			COALESCE((SELECT l.name FROM shop_order_lines l WHERE l.order_id = o.id ORDER BY l.line_no LIMIT 1), ''),
			(SELECT count(*) FROM shop_order_lines l WHERE l.order_id = o.id),
			EXISTS (SELECT 1 FROM shop_order_lines l WHERE l.order_id = o.id AND l.made_to_order = 1),
			EXISTS (SELECT 1 FROM shop_order_lines l WHERE l.order_id = o.id AND l.after_order <> '')
		FROM (SELECT *, EXISTS (SELECT 1 FROM shop_mails m WHERE m.order_id = shop_orders.id AND m.status = 'failed'
			AND CASE m.kind WHEN 'shipment' THEN shop_orders.status = 'shipped' ELSE shop_orders.status <> 'cancelled' END) AS mail_failed FROM shop_orders) o
		WHERE status <> 'pending' AND (status IN (SELECT value FROM json_each(?)) OR (? AND (needs_review = 1 OR mail_failed = 1)))
		ORDER BY paid_at DESC, id DESC LIMIT ? OFFSET ?`, string(statuses), filter.Marked, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []orderRow
	for rows.Next() {
		var o orderRow
		var paid int64
		if err := rows.Scan(&o.ID, &o.Number, &o.Status, &o.NeedsReview, &o.MailFailed, &o.MethodName, &o.NeedsAddress, &o.Pref, &o.TotalYen, &paid,
			&o.FirstItem, &o.Lines, &o.MadeToOrder, &o.AfterOrder); err != nil {
			return nil, err
		}
		o.PaidAt = time.Unix(paid, 0)
		out = append(out, o)
	}
	return out, rows.Err()
}

// HasOrders は、決済待ちでない注文が1つでもあるかです（一覧が空のときの文の出し分け）。
func (s *Store) HasOrders(ctx context.Context) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM shop_orders WHERE status <> 'pending')`).Scan(&has)
	return has, err
}

// orderDetail は、注文の詳細に出す、注文の値です。届け先は持ちません（Stripe が正本。SHOP-INV-29）。
type orderDetail struct {
	ID          int64
	Number      string
	Status      string
	NeedsReview bool
	MethodName  string
	// MethodDescription は、受け取り方の説明の写しです（住所の要らない受け取り方では引渡時期。SHOP-INV-58）。
	MethodDescription string
	NeedsAddress      bool
	Pref              int
	ItemsTotal        int
	Shipping          int
	Total             int
	SessionID         string
	PaymentID         string // Stripe の支払いの識別子（無ければ空）
	Carrier           string
	Consent           bool
	ConsentAt         time.Time
	CreatedAt         time.Time
	PaidAt            time.Time
	ShippedAt         time.Time // 発送済みの注文だけ
	UpdatedAt         time.Time
	Lines             []orderLine
	Parcels           []string
}

// Order は、注文を1つ読みます。無いものと決済待ちのものは、どちらも errNotFound です（Q-38）。
// 不変条件: SHOP-INV-30、SHOP-INV-31
func (s *Store) Order(ctx context.Context, id int64) (orderDetail, error) {
	o := orderDetail{ID: id}
	var consentAt, created, paid, shipped, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT number, status, needs_review, method_name, method_description, needs_address, COALESCE(pref_code, 0), items_total_yen, shipping_yen, total_yen,
			stripe_session_id, COALESCE(stripe_payment_intent_id, ''), carrier, consent, COALESCE(consent_at, 0), created_at, COALESCE(paid_at, 0), COALESCE(shipped_at, 0), updated_at
		FROM shop_orders WHERE id = ? AND status <> 'pending'`, id).
		Scan(&o.Number, &o.Status, &o.NeedsReview, &o.MethodName, &o.MethodDescription, &o.NeedsAddress, &o.Pref, &o.ItemsTotal, &o.Shipping, &o.Total,
			&o.SessionID, &o.PaymentID, &o.Carrier, &o.Consent, &consentAt, &created, &paid, &shipped, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return orderDetail{}, errNotFound
	}
	if err != nil {
		return orderDetail{}, err
	}
	o.ConsentAt, o.CreatedAt, o.PaidAt, o.ShippedAt, o.UpdatedAt = time.Unix(consentAt, 0), time.Unix(created, 0), time.Unix(paid, 0), time.Unix(shipped, 0), time.Unix(updated, 0)
	if o.Lines, err = s.orderLines(ctx, id); err != nil {
		return orderDetail{}, err
	}
	o.Parcels, err = orderParcels(ctx, s.db, id)
	return o, err
}

func (s *Store) orderLines(ctx context.Context, id int64) ([]orderLine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, unit_price_yen, quantity, made_to_order, lead_time, after_order, stock_taken,
			made_to_order = 0 AND EXISTS (SELECT 1 FROM shop_item_terms t WHERE t.item_id = l.item_id AND t.on_hand IS NOT NULL)
		FROM shop_order_lines l WHERE order_id = ? ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []orderLine
	for rows.Next() {
		var l orderLine
		if err := rows.Scan(&l.Name, &l.UnitPrice, &l.Quantity, &l.MadeToOrder, &l.LeadTime, &l.AfterOrder, &l.StockTaken, &l.Counted); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// queryer は、トランザクションの中でも外でも読めるようにする口です。
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func orderParcels(ctx context.Context, q queryer, id int64) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT tracking_no FROM shop_parcels WHERE order_id = ? ORDER BY rowid`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
