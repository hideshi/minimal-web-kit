package lending

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web/form"
)

func uniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func foreignKeyViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

// ---- 貸し出す ----

// LendInput は貸出の入力です。Items は画面の行の順で、0 は備品を選んでいない行です（無視する）。
type LendInput struct {
	Borrower int64
	DueDate  string
	Items    []int64
}

func (LendInput) LogValue() slog.Value { return slog.StringValue("[lending input]") }

// 行の誤りの種類です。
const (
	rowUnavailable = "unavailable" // 使わない印・無い・貸出中（LENDING-INV-3。文言を1つにする）
	rowDuplicate   = "duplicate"   // 同じ伝票の中で同じ備品
)

// LendError は貸出の入力の誤りです。Field は行でない欄（"due"・"borrower"・"lines"）、Rows は行の番号（0から）ごとの誤り、
// Recent は、その行の備品が入っている、直前に自分が作った伝票の番号です（LENDING-INV-12 の案内）。
type LendError struct {
	Field  string
	Rows   map[int]string
	Recent map[int]int64
}

func (e *LendError) Error() string { return "lending: invalid lend input" }

// RecordedError は、全部の行の備品が、直前に自分が作った1つの伝票に入っていることを表します（二重送信）。何も保存していません。
type RecordedError struct{ SlipID int64 }

func (e *RecordedError) Error() string { return "lending: already lent" }

// Lend は、伝票と明細を作ります。担当者でない人の借りる人は、送られた値に関係なく本人にします。
// usable は、担当者が選んだ借りる人が有効なアカウントかを、書き込みの権利を得た後に確かめます。
// 不変条件: LENDING-INV-2、LENDING-INV-3、LENDING-INV-5、LENDING-INV-12、LENDING-INV-13
func (s *Store) Lend(ctx context.Context, a Actor, in LendInput, usable func(id int64) (bool, error)) (int64, error) {
	if !a.Staff || in.Borrower == 0 {
		in.Borrower = a.ID
	}
	lerr := &LendError{Rows: map[int]string{}, Recent: map[int]int64{}}
	due, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(in.DueDate), time.Local)
	switch {
	case err != nil || due.Format(time.DateOnly) < s.Today():
		lerr.Field = "due"
	}
	rows := map[int]int64{}
	seen := map[int64]bool{}
	for i, id := range in.Items {
		if id == 0 {
			continue
		}
		if seen[id] {
			lerr.Rows[i] = rowDuplicate
			continue
		}
		seen[id] = true
		rows[i] = id
	}
	if lerr.Field == "" && (len(rows) == 0 || len(in.Items) > maxLines) {
		lerr.Field = "lines"
	}
	if lerr.Field != "" || len(lerr.Rows) > 0 {
		return 0, lerr
	}
	var slipID int64
	err = s.atomic(ctx, func(c *sql.Conn) error {
		if in.Borrower != a.ID {
			ok, err := usable(in.Borrower)
			if err != nil {
				return err
			}
			if !ok {
				lerr.Field = "borrower"
				return lerr
			}
		}
		for i, id := range rows {
			var retired, onLoan bool
			err := c.QueryRowContext(ctx, `SELECT i.retired, EXISTS (SELECT 1 FROM lending_lines l WHERE l.item_id = i.id AND l.released_at IS NULL)
				FROM lending_items i WHERE i.id = ?`, id).Scan(&retired, &onLoan)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if errors.Is(err, sql.ErrNoRows) || retired || onLoan {
				lerr.Rows[i] = rowUnavailable
			}
			if onLoan {
				recent, err := s.recentSlipFor(ctx, c, a, id)
				if err != nil {
					return err
				}
				if recent != 0 {
					lerr.Recent[i] = recent
				}
			}
		}
		if len(lerr.Rows) > 0 {
			if done := sameRecent(lerr, len(rows)); done != 0 {
				same, err := sameContent(ctx, c, done, in.Borrower, due.Format(time.DateOnly), len(rows))
				if err != nil {
					return err
				}
				if same {
					return &RecordedError{SlipID: done}
				}
			}
			return lerr
		}
		now := s.now().Unix()
		res, err := c.ExecContext(ctx, `INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, revision, created_at) VALUES (?, ?, ?, 'open', 1, ?)`,
			in.Borrower, a.ID, due.Format(time.DateOnly), now)
		if err != nil {
			return err
		}
		if slipID, err = res.LastInsertId(); err != nil {
			return err
		}
		n := 0
		for i := range in.Items {
			id, ok := rows[i]
			if !ok {
				continue
			}
			if _, err := c.ExecContext(ctx, "INSERT INTO lending_lines (slip_id, item_id) VALUES (?, ?)", slipID, id); err != nil {
				if uniqueViolation(err) {
					lerr.Rows[i] = rowUnavailable
					return lerr
				}
				return err
			}
			n++
			if s.lineHook != nil {
				if err := s.lineHook(n); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return slipID, nil
}

// sameRecent は、誤りの行の全部が、全部の選んだ行で、同じ直前の伝票を指すならその番号を返します。
func sameRecent(e *LendError, chosen int) int64 {
	if len(e.Rows) != chosen || len(e.Recent) != chosen {
		return 0
	}
	var id int64
	for _, r := range e.Recent {
		if id != 0 && r != id {
			return 0
		}
		id = r
	}
	return id
}

// sameContent は、伝票の借りる人・返却の予定日が送られた値と同じで、解放していない明細が送られた行と同じ数かを返します。
// 送られた行は全部この伝票の解放していない明細なので、数が同じなら備品の集合も同じです。
// 不変条件: LENDING-INV-12
func sameContent(ctx context.Context, q querier, slipID, borrower int64, due string, lines int) (bool, error) {
	var same bool
	err := q.QueryRowContext(ctx, `SELECT s.borrower_account = ? AND s.due_date = ?
		AND (SELECT COUNT(*) FROM lending_lines l WHERE l.slip_id = s.id AND l.released_at IS NULL) = ?
		FROM lending_slips s WHERE s.id = ?`, borrower, due, lines, slipID).Scan(&same)
	return same, err
}

// recentSlipFor は、備品の解放していない明細を持つ伝票のうち、直前に作られ、操作する人が借りる人か、
// 担当者として記録した人であるものの番号を返します。どちらでもない伝票（読めない伝票を含む）は返しません。
// 不変条件: LENDING-INV-7、LENDING-INV-12
func (s *Store) recentSlipFor(ctx context.Context, q querier, a Actor, itemID int64) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT s.id FROM lending_lines l JOIN lending_slips s ON s.id = l.slip_id
		WHERE l.item_id = ? AND l.released_at IS NULL AND s.state = 'open' AND s.created_at >= ?
		AND (s.borrower_account = ? OR (? AND s.recorded_by = ?))`,
		itemID, s.now().Add(-recentWindow).Unix(), a.ID, a.Staff, a.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ---- 返却・取消 ----

// affected は、1行だけ変わったことを確かめます。0行なら ErrConflict です。
func affected(res sql.Result, err error) error { return store.AffectedOne(res, err, ErrConflict) }

// bumpSlip は伝票の版の数を進め、closed なら閉じます。明細を書いた後に呼びます（閉じた伝票は書き換えられないため）。
func bumpSlip(ctx context.Context, c *sql.Conn, id int64, state string, now int64) error {
	if state == stateOpen {
		return affected(c.ExecContext(ctx, "UPDATE lending_slips SET revision = revision + 1 WHERE id = ? AND state = 'open'", id))
	}
	return affected(c.ExecContext(ctx, "UPDATE lending_slips SET revision = revision + 1, state = ?, closed_at = ? WHERE id = ? AND state = 'open'", state, now, id))
}

// Return は、選んだ備品の明細を返却にします。全部の明細を返したら、伝票を閉じます。
// 選んだ明細が全部、既に返却されていれば ErrDone です（二重送信）。
// 不変条件: LENDING-INV-4、LENDING-INV-5、LENDING-INV-6、LENDING-INV-7、LENDING-INV-14
func (s *Store) Return(ctx context.Context, a Actor, slipID, revision int64, items []int64) error {
	return s.atomic(ctx, func(c *sql.Conn) error {
		sl, err := readableSlip(ctx, c, a, slipID)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return InputError{"items"}
		}
		type target struct {
			id   int64
			kind string
		}
		var targets []target
		returned := 0
		seen := map[int64]bool{}
		for _, item := range items {
			if seen[item] {
				continue // 同じ備品を2回送っても1回と同じ
			}
			seen[item] = true
			var t target
			err := c.QueryRowContext(ctx, "SELECT id, COALESCE(release_kind, '') FROM lending_lines WHERE slip_id = ? AND item_id = ?", slipID, item).Scan(&t.id, &t.kind)
			if errors.Is(err, sql.ErrNoRows) {
				return InputError{"items"}
			}
			if err != nil {
				return err
			}
			if t.kind == kindReturned {
				returned++
			}
			targets = append(targets, t)
		}
		if returned == len(targets) {
			return ErrDone
		}
		if sl.State != stateOpen || sl.Revision != revision {
			return ErrConflict
		}
		if returned > 0 {
			// 今の版の画面では返却済みの備品を選べないので、入力の誤りとして扱う
			return InputError{"items"}
		}
		now := s.now().Unix()
		for _, t := range targets {
			if err := affected(c.ExecContext(ctx, "UPDATE lending_lines SET released_at = ?, release_kind = 'returned' WHERE id = ? AND released_at IS NULL", now, t.id)); err != nil {
				return err
			}
		}
		if err := s.hook("return"); err != nil {
			return err
		}
		var left int
		if err := c.QueryRowContext(ctx, "SELECT COUNT(*) FROM lending_lines WHERE slip_id = ? AND released_at IS NULL", slipID).Scan(&left); err != nil {
			return err
		}
		next := stateOpen
		if left == 0 {
			next = stateClosed
		}
		return bumpSlip(ctx, c, slipID, next, now)
	})
}

// CanCancel は、伝票を取り消せる人かを返します（状態は見ません）。
func CanCancel(a Actor, sl Slip) bool {
	return a.Staff || (sl.Borrower == a.ID && sl.RecordedBy == a.ID)
}

// Cancel は、返却の無い伝票を取り消し、全部の明細を取消で解放します。
// 不変条件: LENDING-INV-4、LENDING-INV-5、LENDING-INV-6、LENDING-INV-7、LENDING-INV-14
func (s *Store) Cancel(ctx context.Context, a Actor, slipID, revision int64) error {
	return s.atomic(ctx, func(c *sql.Conn) error {
		sl, err := readableSlip(ctx, c, a, slipID)
		if err != nil {
			return err
		}
		if !CanCancel(a, sl) {
			return ErrForbidden
		}
		if sl.State == stateCanceled {
			return ErrDone
		}
		if sl.State != stateOpen || sl.Revision != revision {
			return ErrConflict
		}
		var returned bool
		if err := c.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM lending_lines WHERE slip_id = ? AND release_kind = 'returned')", slipID).Scan(&returned); err != nil {
			return err
		}
		if returned {
			return ErrReturned
		}
		now := s.now().Unix()
		if _, err := c.ExecContext(ctx, "UPDATE lending_lines SET released_at = ?, release_kind = 'canceled' WHERE slip_id = ? AND released_at IS NULL", now, slipID); err != nil {
			return err
		}
		if err := s.hook("cancel"); err != nil {
			return err
		}
		return bumpSlip(ctx, c, slipID, stateCanceled, now)
	})
}

// ---- 備品 ----

// ItemInput は備品の追加・編集の入力です。
type ItemInput struct {
	Name, AssetNumber, Memo string
	Retired                 bool
}

func (ItemInput) LogValue() slog.Value { return slog.StringValue("[lending item input]") }

func normalizeItem(in ItemInput) (ItemInput, error) {
	var err error
	if in.Name, err = form.Line(in.Name, maxNameRunes, true); err != nil {
		return in, InputError{"name"}
	}
	if in.AssetNumber, err = form.Line(in.AssetNumber, maxAssetRunes, true); err != nil {
		return in, InputError{"asset_number"}
	}
	if in.Memo, err = form.Text(in.Memo, maxMemoRunes, false); err != nil {
		return in, InputError{"memo"}
	}
	return in, nil
}

// AddItem は備品を足します。担当者だけができます。
func (s *Store) AddItem(ctx context.Context, a Actor, in ItemInput) (int64, error) {
	if !a.Staff {
		return 0, ErrForbidden
	}
	in, err := normalizeItem(in)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, "INSERT INTO lending_items (name, asset_number, memo, retired, revision, updated_at) VALUES (?, ?, ?, ?, 1, ?)",
		in.Name, in.AssetNumber, in.Memo, in.Retired, s.now().Unix())
	if uniqueViolation(err) {
		return 0, InputError{"asset_taken"}
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// EditItem は備品を変えます。担当者だけができます。管理番号は、明細から指されている間は変えられません。
// 貸出の状態は備品に無いので、この操作では変わりません。
// 不変条件: LENDING-INV-4、LENDING-INV-5、LENDING-INV-16
func (s *Store) EditItem(ctx context.Context, a Actor, id, revision int64, in ItemInput) error {
	if !a.Staff {
		return ErrForbidden
	}
	in, err := normalizeItem(in)
	if err != nil {
		return err
	}
	return s.atomic(ctx, func(c *sql.Conn) error {
		it, err := getItem(ctx, c, id)
		if err != nil {
			return err
		}
		if it.Revision != revision {
			return ErrConflict
		}
		if it.Referenced && it.AssetNumber != in.AssetNumber {
			return InputError{"asset_locked"}
		}
		_, err = c.ExecContext(ctx, "UPDATE lending_items SET name = ?, asset_number = ?, memo = ?, retired = ?, revision = revision + 1, updated_at = ? WHERE id = ?",
			in.Name, in.AssetNumber, in.Memo, in.Retired, s.now().Unix(), id)
		if uniqueViolation(err) {
			return InputError{"asset_taken"}
		}
		return err
	})
}

// DeleteItem は、伝票から指されていない備品を消します。システム管理者だけができます。
// 不変条件: LENDING-INV-5、LENDING-INV-9、LENDING-INV-16
func (s *Store) DeleteItem(ctx context.Context, a Actor, id, revision int64) error {
	if !a.Admin {
		return ErrForbidden
	}
	return s.atomic(ctx, func(c *sql.Conn) error {
		it, err := getItem(ctx, c, id)
		if err != nil {
			return err
		}
		if it.Revision != revision {
			return ErrConflict
		}
		if it.Referenced {
			return ErrInUse
		}
		err = affected(c.ExecContext(ctx, "DELETE FROM lending_items WHERE id = ?", id))
		if foreignKeyViolation(err) {
			return ErrInUse
		}
		return err
	})
}
