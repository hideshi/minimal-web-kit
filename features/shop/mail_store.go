package shop

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"minimal-web-kit/internal/store"
)

// 送信の行（shop_mails）の読み書き。宛先・件名・本文は持ちません（SHOP-INV-45）。

// メールの種類（shop_mails の kind）。
const (
	mailAcceptance = "acceptance" // 承諾等の通知
	mailShipment   = "shipment"   // 出荷の知らせ
)

const (
	mailMaxAttempts  = 6      // 最初の送信と5回の送り直し（SHOP-INV-44）
	mailLeaseSeconds = 5 * 60 // 実行の権利。Stripe の読み取りと送信の時間切れの和より長い
	mailBatch        = 20     // 1回に送る数。残りは次の回
)

// mailJob は、送る（送った）1通の行です。
type mailJob struct {
	ID, OrderID  int64
	Number, Kind string
	Attempt      int
}

// addAcceptance は、承諾等の通知の待ちの行を作ります。支払い済みにする保存と同じトランザクションで呼びます。
// 不変条件: SHOP-INV-40
func addAcceptance(ctx context.Context, c *sql.Conn, order, now int64) error {
	_, err := c.ExecContext(ctx, `INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'acceptance', 'waiting', ?, ?, ?)`, order, now, now, now)
	return err
}

// requeueAcceptance は、取り消した承諾等の通知を、新しい1通として待ちに戻し、戻したかを返します（TR-23）。前の失敗の回数と時刻は持ち越しません。
// 不変条件: SHOP-INV-69
func requeueAcceptance(ctx context.Context, c *sql.Conn, order, now int64) (bool, error) {
	res, err := c.ExecContext(ctx, `UPDATE shop_mails SET status = 'waiting', attempts = 0, next_at = ?, lease_until = NULL, last_failure = NULL, updated_at = ?
		WHERE order_id = ? AND kind = 'acceptance' AND status = 'cancelled'`, now, now, order)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// addShipment は、出荷の知らせの待ちの行を作り、作ったかを返します。初めて発送済みにしたときの1通です。前に取り消した行は、新しい1通として
// 待ちに戻します（TR-21）。送った行・失敗した行・手で知らせた行は変えません（送り直しは運営者の操作）。発送済みにする保存と同じトランザクションで呼びます。
// 不変条件: SHOP-INV-40、SHOP-INV-64
func addShipment(ctx context.Context, c *sql.Conn, order, now int64) (bool, error) {
	res, err := c.ExecContext(ctx, `INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?1, 'shipment', 'waiting', ?2, ?2, ?2)
		ON CONFLICT (order_id, kind) DO UPDATE SET status = 'waiting', attempts = 0, next_at = ?2, lease_until = NULL, last_failure = NULL, updated_at = ?2
		WHERE shop_mails.status = 'cancelled'`, order, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// errMailSending は、出荷の知らせを送っている最中で、発送済みから戻せないことです。
var errMailSending = errors.New("shop: the shipment mail is being sent")

// cancelShipment は、発送済みから戻す注文の、待ちの出荷の知らせを取り消し、取り消したかを返します（TR-20）。送っている最中
// （実行の権利が残っている）なら errMailSending です。戻す保存と同じトランザクションで呼びます。
// 不変条件: SHOP-INV-64
func cancelShipment(ctx context.Context, c *sql.Conn, order, now int64) (bool, error) {
	var sending bool
	err := c.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM shop_mails WHERE order_id = ? AND kind = 'shipment' AND status = 'waiting' AND lease_until >= ?)`, order, now).Scan(&sending)
	if err != nil {
		return false, err
	}
	if sending {
		return false, errMailSending
	}
	res, err := c.ExecContext(ctx, `UPDATE shop_mails SET status = 'cancelled', lease_until = NULL, updated_at = ? WHERE order_id = ? AND kind = 'shipment' AND status = 'waiting'`, now, order)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// errShipmentChanged は、送り直しの確認の画面を開いた後に、運送会社か送り状番号が変わったことです。
var errShipmentChanged = errors.New("shop: the shipment changed since the confirmation")

// ResendShipment は、送り終わった（送信済み・失敗・手で知らせた）出荷の知らせを、新しい1通として待ちに戻し、戻したかを返します（TR-16）。
// 注文の運送会社と送り状番号が、確認の画面に出した carrier・parcels と違えば、何も変えずに errShipmentChanged です（Q-79）。
// 注文の条件（発送済み、同意、住所）も同じ更新で確かめます。設定が「送る」かは呼ぶ側が確かめます。待ちの間は変えないので、2回押しても1通です。
// 不変条件: SHOP-INV-57
func (s *Store) ResendShipment(ctx context.Context, order int64, carrier string, parcels []string, now int64) (bool, error) {
	var queued bool
	err := store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		var nowCarrier string
		if err := c.QueryRowContext(ctx, `SELECT carrier FROM shop_orders WHERE id = ?`, order).Scan(&nowCarrier); err != nil {
			return err
		}
		nowParcels, err := orderParcels(ctx, c, order)
		if err != nil {
			return err
		}
		if nowCarrier != carrier || !slices.Equal(nowParcels, parcels) {
			return errShipmentChanged
		}
		res, err := c.ExecContext(ctx, `UPDATE shop_mails SET status = 'waiting', attempts = 0, next_at = ?1, lease_until = NULL, last_failure = NULL, updated_at = ?1
		WHERE order_id = ?2 AND kind = 'shipment' AND status IN ('sent', 'failed', 'manual')
			AND EXISTS (SELECT 1 FROM shop_orders o WHERE o.id = ?2 AND o.status = 'shipped' AND o.consent = 1 AND o.needs_address = 1)`, now, order)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		queued = n > 0
		return err
	})
	return queued && err == nil, err
}

// mailHurrySeconds は、起動の時に早めても、最後に試してからあける時間です。落ちて起動し直すことが続いても、同じメールを続けて送らないためです。
const mailHurrySeconds = 60

// HurryMails は、送り直しを待っている行を、最後に試してから1分たった時刻（過ぎていれば今）に早めます（起動の時。Q-73）。早めて試す分は、
// 起動し直しただけで「失敗」にならないように、回数に数えません（1つ戻し、試すときに足す。Q-76）。早め終えた行は、また起動しても変えません。
// 送信サービスが待ち時間を示した行は早めません。updated_at は最後に試した時刻なので、ここでは変えません。
// 不変条件: SHOP-INV-44
func (s *Store) HurryMails(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE shop_mails SET next_at = MAX(?, updated_at + ?), attempts = MAX(attempts - 1, 0)
		WHERE status = 'waiting' AND lease_until IS NULL AND next_at > MAX(?, updated_at + ?) AND COALESCE(last_failure, '') <> ?`,
		now, mailHurrySeconds, now, mailHurrySeconds, mailRateLimited)
	return err
}

// StopMails は、メールを送らない設定のときに、待ちの行を送らずに失敗にします（Q-76）。interrupted は、送っている最中に止まり、
// 届いたか分からない行です。off は、そのほかの行です。
// 不変条件: SHOP-INV-44
func (s *Store) StopMails(ctx context.Context, now int64) (interrupted, off []mailJob, err error) {
	const stop = `UPDATE shop_mails SET status = 'failed', lease_until = NULL, last_failure = ?, updated_at = ? WHERE status = 'waiting' AND (? OR lease_until IS NOT NULL)
		RETURNING id, order_id, (SELECT number FROM shop_orders WHERE id = shop_mails.order_id), kind, attempts`
	if interrupted, err = s.closeMails(ctx, stop, mailAbandoned, now, false); err != nil {
		return interrupted, nil, err
	}
	off, err = s.closeMails(ctx, stop, mailOff, now, true)
	return interrupted, off, err
}

// CancelMails は、送ってはいけなくなった待ちの行（承諾等の通知で注文がキャンセル、出荷の知らせで注文が発送済みでない）を取り消しにします。
// 送っている最中（実行の権利が残っている）の行には触りません。
// 不変条件: SHOP-INV-64、SHOP-INV-69
func (s *Store) CancelMails(ctx context.Context, now int64) ([]mailJob, error) {
	return s.closeMails(ctx, `UPDATE shop_mails SET status = 'cancelled', lease_until = NULL, updated_at = ?
		WHERE status = 'waiting' AND (lease_until IS NULL OR lease_until < ?) AND NOT EXISTS (SELECT 1 FROM shop_orders o WHERE o.id = shop_mails.order_id
			AND CASE shop_mails.kind WHEN 'shipment' THEN o.status = 'shipped' ELSE o.status <> 'cancelled' END)
		RETURNING id, order_id, (SELECT number FROM shop_orders WHERE id = shop_mails.order_id), kind, attempts`, now, now)
}

// AbandonMails は、上限の回で送り始めた担当が落ち、回数を使い切ったまま残った行を、送らずに失敗にします（Q-39）。
// 注文の状態に合わない行は失敗にしません（CancelMails が取り消しにする）。
// 不変条件: SHOP-INV-44
func (s *Store) AbandonMails(ctx context.Context, now int64) ([]mailJob, error) {
	return s.closeMails(ctx, `UPDATE shop_mails SET status = 'failed', lease_until = NULL, last_failure = ?, updated_at = ?
		WHERE status = 'waiting' AND attempts >= ? AND lease_until < ? AND EXISTS (SELECT 1 FROM shop_orders o WHERE o.id = shop_mails.order_id
			AND CASE shop_mails.kind WHEN 'shipment' THEN o.status = 'shipped' ELSE o.status <> 'cancelled' END)
		RETURNING id, order_id, (SELECT number FROM shop_orders WHERE id = shop_mails.order_id), kind, attempts`, mailAbandoned, now, mailMaxAttempts, now)
}

func (s *Store) closeMails(ctx context.Context, query string, args ...any) ([]mailJob, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mailJob
	for rows.Next() {
		var m mailJob
		if err := rows.Scan(&m.ID, &m.OrderID, &m.Number, &m.Kind, &m.Attempt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DueMails は、今送ってよい行の識別子を、時刻の早い順に返します。
func (s *Store) DueMails(ctx context.Context, now int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM shop_mails WHERE status = 'waiting' AND attempts < ? AND next_at <= ?
		AND (lease_until IS NULL OR lease_until < ?) ORDER BY next_at, id LIMIT ?`, mailMaxAttempts, now, now, mailBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ClaimMail は、行の実行の権利を取り、試した回数を1つ足します。取れた者だけが送ります。取れなければ found が偽です。
// 注文の状態も同じ更新の条件で確かめるので、選んだ後にキャンセルされた注文には送りません。
// 不変条件: SHOP-INV-40、SHOP-INV-44、SHOP-INV-69
func (s *Store) ClaimMail(ctx context.Context, id, now int64) (m mailJob, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `UPDATE shop_mails SET lease_until = ?, attempts = attempts + 1, updated_at = ?
		WHERE id = ? AND status = 'waiting' AND attempts < ? AND next_at <= ? AND (lease_until IS NULL OR lease_until < ?)
			AND EXISTS (SELECT 1 FROM shop_orders o WHERE o.id = shop_mails.order_id AND CASE shop_mails.kind WHEN 'shipment' THEN o.status = 'shipped' ELSE o.status <> 'cancelled' END)
		RETURNING id, order_id, (SELECT number FROM shop_orders WHERE id = shop_mails.order_id), kind, attempts`,
		now+mailLeaseSeconds, now, id, mailMaxAttempts, now, now).Scan(&m.ID, &m.OrderID, &m.Number, &m.Kind, &m.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return mailJob{}, false, nil
	}
	return m, err == nil, err
}

// FinishMail は、送った結果を残し、実行の権利を返します。権利が切れて別の担当が取り直した行（回数が違う）は変えません。
func (s *Store) FinishMail(ctx context.Context, m mailJob, status, failure string, nextAt, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE shop_mails SET status = ?, last_failure = NULLIF(?, ''), next_at = ?, lease_until = NULL, updated_at = ?
		WHERE id = ? AND status = 'waiting' AND attempts = ?`, status, failure, nextAt, now, m.ID, m.Attempt)
	return err
}

// MarkMailManual は、失敗した送信を「手で知らせた」にし、変えたかを返します。注文は変えません。
// 不変条件: SHOP-INV-62
func (s *Store) MarkMailManual(ctx context.Context, order int64, kind string, now int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE shop_mails SET status = 'manual', updated_at = ? WHERE order_id = ? AND kind = ? AND status = 'failed'`, now, order, kind)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// mailState は、注文の1つの送信の今です。Sending は、担当が送っている最中（実行の権利がある）ことです。
type mailState struct {
	Status, Failure string
	Attempts        int
	Sending         bool
}

// OrderMails は、注文の送信の状態を、種類ごとに返します。
func (s *Store) OrderMails(ctx context.Context, order int64) (map[string]mailState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, status, COALESCE(last_failure, ''), attempts, lease_until IS NOT NULL FROM shop_mails WHERE order_id = ?`, order)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]mailState{}
	for rows.Next() {
		var kind string
		var m mailState
		if err := rows.Scan(&kind, &m.Status, &m.Failure, &m.Attempts, &m.Sending); err != nil {
			return nil, err
		}
		out[kind] = m
	}
	return out, rows.Err()
}
