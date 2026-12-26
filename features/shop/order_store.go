package shop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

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
	Counted     bool   // 商品が今、在庫を数えていて、受注生産として売れた行でない（注文の詳細を読んだときだけ）
	StockTaken  int    // 発送済みか受け渡し済みにした時に、在庫数から減らした数（注文の詳細を読んだときだけ）
	AfterOrder  string // 在庫が足りず、ご注文後に用意すると約束した行の用意のしかた（whenOutMake・whenOutOrder）。空は在庫品か受注生産
}

// Later は、支払いの後に用意する行か（受注生産か、ご注文後に用意する行）です。行の目安（LeadTime）を引渡時期として出します。
func (l orderLine) Later() bool { return l.MadeToOrder || l.AfterOrder != "" }

// errStockMoved は、注文を保存する時に、在庫が足りないか、行の売り方（在庫品か、ご注文後に用意するか）が見積もった時と違ったことです。
var errStockMoved = errors.New("shop stock changed before the order was saved")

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

// DeletePendingOrder は、終わらせた決済の画面の注文を消します。決済待ちのままのときだけ消し（行は CASCADE）、
// 終わりに注文が残っていないかを返します。残っていれば、終わらせる間に支払いが反映されています（review-brief-12 の R7-3）。
func (s *Store) DeletePendingOrder(ctx context.Context, owner, number string) (gone bool, err error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM shop_orders WHERE owner_id = ? AND number = ? AND status = 'pending'`, owner, number); err != nil {
		return false, err
	}
	taken, err := s.OrderNumberTaken(ctx, number)
	return !taken, err
}

// paidEvent は、読み直して支払い済みと分かった決済の画面です。EventID は通知の出来事の識別子で、定期の片づけの照会では空です。DeliveredPref は届け先の都道府県のコード（読めなければ0）で、保存しません。
type paidEvent struct {
	EventID         string
	SessionID       string
	PaymentIntentID string
	DeliveredPref   int
}

// 支払いの反映の結果です。
const (
	paidAlready = iota // 受けたことのある出来事か、もう決済待ちでない注文。何も変えなかった
	paidNow            // 支払い済みにした
	paidNoOrder        // 決済の画面の注文が無い
)

// paidResult は、支払いの反映の結果です。Number・Review・Mail（承諾等の通知を作ったか）は paidNow のときだけ入ります。
type paidResult struct {
	Outcome int
	Number  string
	Review  bool
	Mail    bool
}

// MarkPaid は、出来事の記録・注文を支払い済みにすること・所有者のカートから注文した分を減らすこと・承諾等の通知の待ちの行を作ることを、
// 1つのトランザクションで行います。通知は、同意があり、sendsAcceptance（受注生産か、ご注文後に用意する行があるかを受け取る）が真の注文だけに作ります。
// 記録したことのある出来事では何もせず、注文は決済待ちのときだけ変えます。
// 不変条件: SHOP-INV-25、SHOP-INV-27、SHOP-INV-28、SHOP-INV-37、SHOP-INV-40
func (s *Store) MarkPaid(ctx context.Context, e paidEvent, sendsAcceptance func(madeToOrder bool) bool, now int64) (paidResult, error) {
	var out paidResult
	err := store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		out = paidResult{Outcome: paidAlready}
		if fresh, err := recordEvent(ctx, c, e.EventID, now); err != nil || !fresh {
			return err
		}
		var id int64
		var number, status string
		var needsAddress, consent, madeToOrder bool
		var owner sql.NullString
		var pref sql.NullInt64
		err := c.QueryRowContext(ctx, `SELECT id, number, status, needs_address, owner_id, pref_code, consent,
				EXISTS (SELECT 1 FROM shop_order_lines l WHERE l.order_id = shop_orders.id AND (l.made_to_order = 1 OR l.after_order <> ''))
			FROM shop_orders WHERE stripe_session_id = ?`, e.SessionID).
			Scan(&id, &number, &status, &needsAddress, &owner, &pref, &consent, &madeToOrder)
		if errors.Is(err, sql.ErrNoRows) {
			out.Outcome = paidNoOrder
			return nil
		}
		if err != nil || status != "pending" {
			return err
		}
		review := needsReview(needsAddress, int(pref.Int64), e.DeliveredPref)
		if _, err := c.ExecContext(ctx, `UPDATE shop_orders SET status = 'paid', needs_review = ?, stripe_payment_intent_id = ?, paid_at = ?, updated_at = ? WHERE id = ? AND status = 'pending'`,
			review, sql.NullString{String: e.PaymentIntentID, Valid: e.PaymentIntentID != ""}, now, now, id); err != nil {
			return err
		}
		if owner.Valid {
			if err := takeOrderedFromCart(ctx, c, owner.String, id, now); err != nil {
				return err
			}
		}
		mail := consent && sendsAcceptance(madeToOrder)
		if mail {
			if err := addAcceptance(ctx, c, id, now); err != nil {
				return err
			}
		}
		out = paidResult{Outcome: paidNow, Number: number, Review: review, Mail: mail}
		return nil
	})
	return out, err
}

// recordEvent は、通知の出来事の識別子を記録し、初めて受けたかを返します。識別子が空（定期の片づけの照会）なら何も記録せず真です。
// 不変条件: SHOP-INV-25
func recordEvent(ctx context.Context, c *sql.Conn, eventID string, now int64) (fresh bool, err error) {
	if eventID == "" {
		return true, nil
	}
	res, err := c.ExecContext(ctx, `INSERT INTO shop_stripe_events (event_id, received_at) VALUES (?, ?) ON CONFLICT (event_id) DO NOTHING`, eventID, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ExpirePending は、出来事の記録と、期限の切れた（か、Stripe に無い）決済の画面の決済待ちの注文を消すことを、1つのトランザクションで行い、
// 消した注文の番号を返します（消さなければ空）。決済待ちでない注文は消しません。
// 不変条件: SHOP-INV-25、SHOP-INV-26
func (s *Store) ExpirePending(ctx context.Context, eventID, sessionID string, now int64) (number string, err error) {
	err = store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		number = ""
		if fresh, err := recordEvent(ctx, c, eventID, now); err != nil || !fresh {
			return err
		}
		err := c.QueryRowContext(ctx, `DELETE FROM shop_orders WHERE stripe_session_id = ? AND status = 'pending' RETURNING number`, sessionID).Scan(&number)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return number, nil
}

// overdueOrder は、期限を過ぎた決済待ちの注文の、決済の画面の識別子と期限です。
type overdueOrder struct {
	sessionID string
	expiresAt int64
}

// OverduePending は、期限を過ぎた決済待ちの注文を、最後に照会した（無ければ作った）のが古い順に limit 件まで返します。
func (s *Store) OverduePending(ctx context.Context, now int64, limit int) ([]overdueOrder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT stripe_session_id, stripe_expires_at FROM shop_orders WHERE status = 'pending' AND stripe_expires_at < ? ORDER BY updated_at, id LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []overdueOrder
	for rows.Next() {
		var o overdueOrder
		if err := rows.Scan(&o.sessionID, &o.expiresAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// PostponePending は、照会しても終わったと分からなかった決済待ちの注文の更新時刻を進めます。次の回はほかの注文の後に照会され、
// 照会できない注文が続いても、後ろの注文に順番が回ります。
func (s *Store) PostponePending(ctx context.Context, sessionID string, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE shop_orders SET updated_at = ? WHERE stripe_session_id = ? AND status = 'pending'`, now, sessionID)
	return err
}

// UnlinkOwners は、before までに支払われた注文から、匿名の所有者との結びつきを古い順に limit 件まで外し、外した数を返します（DD-7 の J-3）。
// 更新時刻は変えません（保持の日数は、注文の最後の更新から数える）。
// 不変条件: SHOP-INV-27
func (s *Store) UnlinkOwners(ctx context.Context, before int64, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE shop_orders SET owner_id = NULL WHERE id IN (
			SELECT id FROM shop_orders WHERE owner_id IS NOT NULL AND paid_at <= ? ORDER BY paid_at LIMIT ?)`, before, limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ownOrder は、完了の案内に出す、始めたブラウザの注文です。
type ownOrder struct {
	Number            string
	Status            string
	MethodName        string
	MethodDescription string
	NeedsAddress      bool
	Pref              int // お届け先の都道府県（住所の要らない注文は0）
	Consent           bool
	ShippingYen       int
	TotalYen          int
	AcceptanceMail    bool        // 承諾等の通知が、これから送られるか、送り終えた
	Lines             []orderLine // 名前と数量、売り方と目安だけ
}

// OwnOrder は、決済の画面の識別子の注文を、その所有者が始めたもので、支払いが paidAfter より後（か、まだ決済待ち）のときだけ返します。
// 無いものと、ほかの人のものと、1日を過ぎたものは、どれも found が偽です。
// 不変条件: SHOP-INV-59
func (s *Store) OwnOrder(ctx context.Context, owner, sessionID string, paidAfter int64) (o ownOrder, found bool, err error) {
	var id int64
	err = s.db.QueryRowContext(ctx, `SELECT id, number, status, method_name, method_description, needs_address, COALESCE(pref_code, 0), consent, shipping_yen, total_yen,
			EXISTS (SELECT 1 FROM shop_mails m WHERE m.order_id = shop_orders.id AND m.kind = 'acceptance' AND m.status IN ('waiting', 'sent'))
		FROM shop_orders
		WHERE stripe_session_id = ? AND owner_id = ? AND (paid_at IS NULL OR paid_at > ?)`, sessionID, owner, paidAfter).
		Scan(&id, &o.Number, &o.Status, &o.MethodName, &o.MethodDescription, &o.NeedsAddress, &o.Pref, &o.Consent, &o.ShippingYen, &o.TotalYen, &o.AcceptanceMail)
	if errors.Is(err, sql.ErrNoRows) {
		return ownOrder{}, false, nil
	}
	if err != nil {
		return ownOrder{}, false, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT name, quantity, made_to_order, lead_time, after_order FROM shop_order_lines WHERE order_id = ? ORDER BY line_no`, id)
	if err != nil {
		return ownOrder{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var l orderLine
		if err := rows.Scan(&l.Name, &l.Quantity, &l.MadeToOrder, &l.LeadTime, &l.AfterOrder); err != nil {
			return ownOrder{}, false, err
		}
		o.Lines = append(o.Lines, l)
	}
	return o, true, rows.Err()
}

// PendingChoice は、所有者の決済待ちの注文で選んだ受け取り方と都道府県です。注文が無いか、同じ名前の受け取り方が今は無ければ、
// その分は選んでいない扱いにします。同意は返しません（本人がその画面で付けた印だけを使う。CR-1）。
// 不変条件: SHOP-INV-24
func (s *Store) PendingChoice(ctx context.Context, owner string) (cartChoice, error) {
	var c cartChoice
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(m.id, 0), COALESCE(o.pref_code, 0)
		FROM shop_orders o LEFT JOIN shop_methods m ON m.name = o.method_name
		WHERE o.owner_id = ? AND o.status = 'pending'`, owner).Scan(&c.MethodID, &c.Pref)
	if errors.Is(err, sql.ErrNoRows) {
		return cartChoice{}, nil
	}
	return c, err
}

// takeOrderedFromCart は、所有者のカートから、注文した商品と数量の分だけを減らします。決済の画面を開いた後に足した商品と、
// 注文より多い数は残します（Q-57）。注文した数以下の行は消します。
// 不変条件: SHOP-INV-27
func takeOrderedFromCart(ctx context.Context, c *sql.Conn, owner string, orderID, now int64) error {
	if _, err := c.ExecContext(ctx, `DELETE FROM shop_cart_lines WHERE owner_id = ? AND EXISTS (
			SELECT 1 FROM shop_order_lines l WHERE l.order_id = ? AND l.item_id = shop_cart_lines.item_id AND l.quantity >= shop_cart_lines.quantity)`,
		owner, orderID); err != nil {
		return err
	}
	// 残った行のうち注文した商品のものは、注文より数が多い
	_, err := c.ExecContext(ctx, `UPDATE shop_cart_lines SET updated_at = ?, quantity = quantity - (
			SELECT l.quantity FROM shop_order_lines l WHERE l.order_id = ? AND l.item_id = shop_cart_lines.item_id)
		WHERE owner_id = ? AND item_id IN (SELECT item_id FROM shop_order_lines WHERE order_id = ?)`,
		now, orderID, owner, orderID)
	return err
}

// dueOrders は、保持の日数で消す注文の条件です（終わった状態で、最後の更新が ? より前で、要確認の印が無い）。
const dueOrders = `status IN ('shipped', 'handed_over', 'cancelled') AND updated_at < ? AND needs_review = 0`

// CountDueOrders は、PurgeOrders が消す対象の数です。
// 不変条件: SHOP-INV-49
func (s *Store) CountDueOrders(ctx context.Context, before int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM shop_orders WHERE `+dueOrders, before).Scan(&n)
	return n, err
}

// PurgeOrders は、最後の更新が before より前の、終わった注文（発送済み・受け渡し済み・キャンセル）を、古い順に limit 件まで消し、消した数を
// 返します（DD-7 の J-4）。要確認の印のある注文は残します。明細・送り状番号・メールの行は、外部キーで一緒に消えます。
// 不変条件: SHOP-INV-48、SHOP-INV-49
func (s *Store) PurgeOrders(ctx context.Context, before int64, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shop_orders WHERE id IN (SELECT id FROM shop_orders
		WHERE `+dueOrders+` ORDER BY updated_at LIMIT ?)`, before, limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeStripeEvents は、before より前に受けた出来事の記録を、古い順に limit 件まで消し、消した数を返します（DD-7 の J-5）。
func (s *Store) PurgeStripeEvents(ctx context.Context, before int64, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shop_stripe_events WHERE event_id IN (SELECT event_id FROM shop_stripe_events WHERE received_at < ? ORDER BY received_at LIMIT ?)`, before, limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// OrderNumberTaken は、その注文番号の注文が既にあるかです（作り直しの判断。SHOP-INV-53）。
func (s *Store) OrderNumberTaken(ctx context.Context, number string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM shop_orders WHERE number = ?`, number).Scan(&n)
	return n > 0, err
}

// SavePendingOrder は、決済待ちの注文と行を1つのトランザクションで保存します。同じトランザクションの中で、
// 所有者のカートの行が見積もった行（商品と数量）と同じことを確かめ、違えば保存しません（errCartMoved。DD-8 の手順4、形式モデルの I-1）。
// 在庫も数え直し、足りないか、行の売り方が見せた時と違えば保存しません（errStockMoved。DD-17、DD-22）。
// 不変条件: SHOP-INV-53、SHOP-INV-55、SHOP-INV-75、SHOP-INV-86、SHOP-INV-87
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
				_ = rows.Close()
				return err
			}
			inCart[id] = q
		}
		_ = rows.Close()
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
		if err := checkStock(ctx, c, o); err != nil {
			return err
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
			if _, err := c.ExecContext(ctx, `INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time, after_order)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, i+1, l.ItemID, l.Name, l.UnitPrice, l.Quantity, l.MadeToOrder, l.LeadTime, l.AfterOrder); err != nil {
				return err
			}
		}
		return nil
	})
}

// checkStock は、どの行も今の在庫で足り、売り方が見積もった時（客に見せた時）と同じかを確かめます。
// 注文を保存するトランザクションの中で呼びます。保存した決済待ちの注文が、そのまま在庫の押さえになります。
// 不変条件: SHOP-INV-75、SHOP-INV-87
func checkStock(ctx context.Context, c *sql.Conn, o newOrder) error {
	ids := make([]int64, len(o.Lines))
	for i, l := range o.Lines {
		ids[i] = l.ItemID
	}
	stocks, err := stockOf(ctx, c, ids, o.Owner)
	if err != nil {
		return err
	}
	for _, l := range o.Lines {
		if s := stocks[l.ItemID]; s.short(l.Quantity) || s.afterOrder(l.Quantity) != l.AfterOrder {
			return errStockMoved
		}
	}
	return nil
}

// errOrderMoved は、保存しようとした注文の状態が、画面を開いたときと変わっていたことです。
var errOrderMoved = errors.New("shop: the order status changed")

// sharedOrder は、同じ運送会社・同じ送り状番号の、ほかの注文です。
type sharedOrder struct {
	Tracking  string // 保存しようとした番号（ほかの注文の番号は、横棒の有無が違うことがある）
	ID        int64
	Number    string
	SessionID string
}

// errOrderShared は、比べていないほかの注文に、同じ送り状番号が入っていたことです。
type errOrderShared struct{ With sharedOrder }

func (errOrderShared) Error() string { return "shop: another order has the same tracking number" }

// sharedWindow は、同じ送り状番号を比べる相手の範囲です。発送済みにしてからこの時間の内の注文とだけ比べます（Q-36 の P-8）。
const sharedWindow = 30 * 24 * 60 * 60

// SharedOrders は、ch の運送会社と送り状番号のどれかを持つほかの注文を、ch の番号の順、注文の順に返します。比べなくてよい保存なら空です。
func (s *Store) SharedOrders(ctx context.Context, o orderDetail, ch orderChange, now int64) ([]sharedOrder, error) {
	if !needsCompare(o.Status, o.Carrier, o.Parcels, ch) {
		return nil, nil
	}
	return sharedOrders(ctx, s.db, o.ID, ch, now)
}

// sharedOrders の SQL の式は、trackingKey・carrierKey と同じそろえ方です。
func sharedOrders(ctx context.Context, q queryer, id int64, ch orderChange, now int64) ([]sharedOrder, error) {
	keys := make([]string, len(ch.Parcels))
	for i, n := range ch.Parcels {
		keys[i] = trackingKey(n)
	}
	numbers, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT n.key, o.id, o.number, o.stripe_session_id
		FROM shop_orders o JOIN shop_parcels p ON p.order_id = o.id JOIN json_each(?) n ON n.value = replace(p.tracking_no, '-', '')
		WHERE o.shipped_at >= ? AND replace(replace(o.carrier, ' ', ''), '　', '') = ? AND o.id <> ? ORDER BY n.key, o.id`, string(numbers), now-sharedWindow, carrierKey(ch.Carrier), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sharedOrder
	for rows.Next() {
		var o sharedOrder
		var i int
		if err := rows.Scan(&i, &o.ID, &o.Number, &o.SessionID); err != nil {
			return nil, err
		}
		o.Tracking = ch.Parcels[i]
		out = append(out, o)
	}
	return out, rows.Err()
}

// orderSaved は、注文の保存で起きたことです。Queued は待ちにしたメールの種類、Cancelled は出荷の知らせを取り消したか、
// Stock は在庫数の増減の合計です。
type orderSaved struct {
	Stock     int
	Changed   bool
	Queued    string
	Cancelled bool
}

// SaveOrder は、注文の状態・運送会社・送り状番号を1つのトランザクションで保存し、何が起きたかを返します。遷移の可否は呼ぶ側が
// ch.Before について確かめておきます。今の状態が ch.Before でなければ errOrderMoved で、何も書きません。
// compared は、同じ送り状番号で、届け先が同じと確かめたほかの注文です。保存のトランザクションの中で読み直し、確かめていない注文が
// あれば errOrderShared で、何も書きません。
// 発送の時刻は、発送済みになったときに入れ、発送済みから戻したら消します。
// メールの行も同じトランザクションで変えます。キャンセルから戻したら、取り消した承諾等の通知を待ちに戻します。発送済みにしたら、
// 出荷の知らせを送る設定（shipmentMail）で、同意があり住所の要る注文に、出荷の知らせを作ります。発送済みから戻したら、待ちの出荷の知らせを
// 取り消します。送っている最中なら errMailSending で、何も書きません。
// 在庫数も同じトランザクションで変えます。在庫数から減らした分のある注文を、商品が手元にあるかを選ばずにキャンセルにするなら
// errGoodsUnknown で、何も書きません。
// 不変条件: SHOP-INV-32、SHOP-INV-40、SHOP-INV-41、SHOP-INV-64、SHOP-INV-65、SHOP-INV-66、SHOP-INV-69、SHOP-INV-77、SHOP-INV-84
func (s *Store) SaveOrder(ctx context.Context, id int64, ch orderChange, compared []sharedOrder, shipmentMail bool, now int64) (orderSaved, error) {
	var out orderSaved
	err := store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		out = orderSaved{}
		var status, carrier string
		var consent, needsAddress bool
		err := c.QueryRowContext(ctx, `SELECT status, carrier, consent, needs_address FROM shop_orders WHERE id = ? AND status <> 'pending'`, id).Scan(&status, &carrier, &consent, &needsAddress)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != ch.Before {
			return errOrderMoved
		}
		parcels, err := orderParcels(ctx, c, id)
		if err != nil {
			return err
		}
		if status == ch.Status && carrier == ch.Carrier && slices.Equal(parcels, ch.Parcels) {
			return nil
		}
		if needsCompare(status, carrier, parcels, ch) {
			shared, err := sharedOrders(ctx, c, id, ch, now)
			if err != nil {
				return err
			}
			for _, o := range shared {
				if !slices.Contains(compared, o) {
					return errOrderShared{o}
				}
			}
		}
		if _, err := c.ExecContext(ctx, `UPDATE shop_orders SET status = ?, carrier = ?, updated_at = ?,
				shipped_at = CASE WHEN ? <> 'shipped' THEN NULL WHEN status = 'shipped' THEN shipped_at ELSE ? END
			WHERE id = ?`, ch.Status, ch.Carrier, now, ch.Status, now, id); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, `DELETE FROM shop_parcels WHERE order_id = ?`, id); err != nil {
			return err
		}
		for _, n := range ch.Parcels {
			if _, err := c.ExecContext(ctx, `INSERT INTO shop_parcels (order_id, tracking_no) VALUES (?, ?)`, id, n); err != nil {
				return err
			}
		}
		if status == statusCancelled && ch.Status != statusCancelled {
			queued, err := requeueAcceptance(ctx, c, id, now)
			if err != nil {
				return err
			}
			if queued {
				out.Queued = mailAcceptance
			}
		}
		switch {
		case status == statusShipped && ch.Status != statusShipped:
			if out.Cancelled, err = cancelShipment(ctx, c, id, now); err != nil {
				return err
			}
		case status != statusShipped && ch.Status == statusShipped && shipmentMail && consent && needsAddress:
			queued, err := addShipment(ctx, c, id, now)
			if err != nil {
				return err
			}
			if queued {
				out.Queued = mailShipment
			}
		}
		if out.Stock, err = moveStock(ctx, c, id, ch); err != nil {
			return err
		}
		out.Changed = true
		return nil
	})
	if err != nil {
		return orderSaved{}, err
	}
	return out, nil
}

// ClearReview は、注文の要確認の印を外し、外したかを返します。
func (s *Store) ClearReview(ctx context.Context, id, now int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE shop_orders SET needs_review = 0, updated_at = ? WHERE id = ? AND needs_review = 1 AND status <> 'pending'`, now, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
