package lending

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web/page"
)

const (
	maxNameRunes  = 100
	maxAssetRunes = 50
	maxMemoRunes  = 500
	maxQueryRunes = 50
	maxLines      = 20
	maxCandidates = 50
	maxHistory    = 50

	stateOpen     = "open"
	stateClosed   = "closed"
	stateCanceled = "canceled"

	kindReturned = "returned"
	kindCanceled = "canceled"

	// recentWindow は、二重送信の案内に使う「直前」の長さです（LENDING-INV-12）。
	recentWindow = 10 * time.Minute
	// correctionWindow は、記録の誤りを直せる（明細・伝票の取消と明細の追加）、伝票を作ってからの長さです（LENDING-INV-20）。
	correctionWindow = 24 * time.Hour
)

var (
	// ErrNotFound は、対象が無いか、読む権限が無いことを表します。どちらかは区別しません。
	ErrNotFound = errors.New("lending: not found")
	// ErrForbidden は、読める対象への、許されない操作を表します。
	ErrForbidden = errors.New("lending: forbidden")
	// ErrConflict は、画面を開いた後に対象が変わっていて、操作が当たらないことを表します。何も変えていません。
	ErrConflict = errors.New("lending: state changed")
	// ErrDone は、同じ操作が既に記録済みであることを表します（返却・取消の二重送信）。何も変えていません。
	ErrDone = errors.New("lending: already recorded")
	// ErrReturned は、返却した明細がある伝票を取り消そうとしたことを表します。
	ErrReturned = errors.New("lending: has returned lines")
	// ErrInUse は、伝票から指されている備品を消そうとしたことを表します。
	ErrInUse = errors.New("lending: item in use")
	// ErrExpired は、記録の誤りを直せる期間（伝票を作ってから24時間）を過ぎたことを表します。
	ErrExpired = errors.New("lending: correction window passed")
)

// InputError は、どの欄の入力が誤りかを示します。
type InputError struct{ Field string }

func (e InputError) Error() string { return "lending: invalid " + e.Field }

// Actor は操作する人です。ロールは要求ごとのセッションの検証で読んだ値です。
type Actor struct {
	ID    int64
	Staff bool // サイト管理者かシステム管理者
	Admin bool // システム管理者
}

// Item は備品です。
type Item struct {
	ID          int64
	Name        string
	AssetNumber string
	Memo        string
	Retired     bool
	OnLoan      bool
	Referenced  bool // 伝票から指されている（管理番号を変えられず、消せない）
	Revision    int64
	UpdatedAt   time.Time
}

func (Item) LogValue() slog.Value { return slog.StringValue("[lending item]") }

// Label は、候補や明細に出す「名前（管理番号）」です。
func (i Item) Label() string { return i.Name + "（" + i.AssetNumber + "）" }

// Slip は貸出伝票です。
type Slip struct {
	ID         int64
	Borrower   int64
	RecordedBy int64
	DueDate    string
	State      string
	Revision   int64
	CreatedAt  time.Time
	ClosedAt   time.Time
	Lines      []Line
}

func (Slip) LogValue() slog.Value { return slog.StringValue("[lending slip]") }

// StateLabel は画面に出す伝票の状態です。
func (s Slip) StateLabel() string {
	switch s.State {
	case stateClosed:
		return "返却済み"
	case stateCanceled:
		return "取消"
	}
	return "貸出中"
}

// Open は、伝票が貸出中かを返します。
func (s Slip) Open() bool { return s.State == stateOpen }

// Overdue は、貸出中で返却の予定日を過ぎているかを返します。today は "YYYY-MM-DD" です。
func (s Slip) Overdue(today string) bool { return s.State == stateOpen && s.DueDate < today }

// Correctable は、貸出中で、伝票を作ってから24時間以内か（記録の誤りを直せるか）を返します。不変条件: LENDING-INV-20
func (s Slip) Correctable(now time.Time) bool {
	return s.State == stateOpen && now.Before(s.CreatedAt.Add(correctionWindow))
}

// CanOperate は、伝票の記録・返却・取消・訂正ができる人かを返します（状態は見ません）。
// 担当者だけができ、自分が借りる人の伝票は扱えません（職務の分離）。不変条件: LENDING-INV-13、LENDING-INV-21
func CanOperate(a Actor, sl Slip) bool { return a.Staff && sl.Borrower != a.ID }

// operable は、CanOperate でなければ ErrForbidden を返します。
func operable(a Actor, sl Slip) error {
	if !CanOperate(a, sl) {
		return ErrForbidden
	}
	return nil
}

// Line は貸出の明細です。
type Line struct {
	ItemID      int64
	ItemName    string
	AssetNumber string
	ReleasedAt  time.Time
	ReleaseKind string
}

func (Line) LogValue() slog.Value { return slog.StringValue("[lending line]") }

// Released は、明細が解放済みかを返します。
func (l Line) Released() bool { return l.ReleaseKind != "" }

// hasReturned は、伝票に返却した明細があるかを返します（あれば取り消せない）。
func hasReturned(sl Slip) bool {
	for _, l := range sl.Lines {
		if l.ReleaseKind == kindReturned {
			return true
		}
	}
	return false
}

// ReleaseLabel は画面に出す明細の状態です。
func (l Line) ReleaseLabel() string {
	switch l.ReleaseKind {
	case kindReturned:
		return "返却済み"
	case kindCanceled:
		return "取消（記録の誤り）"
	}
	return "貸出中"
}

// Store は貸出の保存先です。伝票を読む関数と操作は、すべて操作する人を受け取ります。
type Store struct {
	db  *sql.DB
	now func() time.Time
	// lineHook は試験で、明細を n 件書いた後に失敗を入れる口です。本番では nil です。
	lineHook func(n int) error
	// stepHook は試験で、返却・取消の明細を書いた後、伝票を書く前に失敗を入れる口です。本番では nil です。
	stepHook func(op string) error
}

func NewStore(db *sql.DB, now func() time.Time) *Store { return &Store{db: db, now: now} }

func (s *Store) hook(op string) error {
	if s.stepHook == nil {
		return nil
	}
	return s.stepHook(op)
}

// querier は、接続とDBのどちらからでも読むための口です。業務の操作の下の関数は、これを受けて自分ではトランザクションを開きません。
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *Store) atomic(ctx context.Context, fn func(c *sql.Conn) error) error {
	return store.Atomic(ctx, s.db, fn)
}

// snapshot は、1つの読み取りの取引の中で fn を実行します。認可と内容の読み取りの間に、変更が割り込まないようにします。
func (s *Store) snapshot(ctx context.Context, fn func(q querier) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	return fn(tx)
}

func timeOf(unix int64) time.Time {
	if unix == 0 {
		return time.Time{}
	}
	return time.Unix(unix, 0).In(time.Local)
}

// Today は、サーバーの時間帯での今日の日付（YYYY-MM-DD）です。
func (s *Store) Today() string { return s.now().In(time.Local).Format(time.DateOnly) }

// ---- 伝票 ----

const slipColumns = "s.id, s.borrower_account, s.recorded_by, s.due_date, s.state, s.revision, s.created_at, COALESCE(s.closed_at, 0)"

func scanSlip(row interface{ Scan(...any) error }) (Slip, error) {
	var sl Slip
	var created, closed int64
	err := row.Scan(&sl.ID, &sl.Borrower, &sl.RecordedBy, &sl.DueDate, &sl.State, &sl.Revision, &created, &closed)
	if errors.Is(err, sql.ErrNoRows) {
		return sl, ErrNotFound
	}
	sl.CreatedAt, sl.ClosedAt = timeOf(created), timeOf(closed)
	return sl, err
}

// readableSlip は、操作する人が読める伝票を返します。読めない伝票と無い伝票は、同じ1つの文で ErrNotFound になります。
// 不変条件: LENDING-INV-7
func readableSlip(ctx context.Context, q querier, a Actor, id int64) (Slip, error) {
	return scanSlip(q.QueryRowContext(ctx, "SELECT "+slipColumns+" FROM lending_slips s WHERE s.id = ? AND (? OR s.borrower_account = ?)", id, a.Staff, a.ID))
}

// slipLines は伝票の明細を返します。明細は必ず伝票の番号と組で読みます。
func slipLines(ctx context.Context, q querier, slipID int64) ([]Line, error) {
	rows, err := q.QueryContext(ctx, `SELECT l.item_id, i.name, i.asset_number, COALESCE(l.released_at, 0), COALESCE(l.release_kind, '')
		FROM lending_lines l JOIN lending_items i ON i.id = l.item_id WHERE l.slip_id = ? ORDER BY l.id`, slipID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Line
	for rows.Next() {
		var l Line
		var released int64
		if err := rows.Scan(&l.ItemID, &l.ItemName, &l.AssetNumber, &released, &l.ReleaseKind); err != nil {
			return nil, err
		}
		l.ReleasedAt = timeOf(released)
		out = append(out, l)
	}
	return out, rows.Err()
}

// Slip は、読める伝票を明細とともに返します。不変条件: LENDING-INV-7
func (s *Store) Slip(ctx context.Context, a Actor, id int64) (sl Slip, err error) {
	err = s.snapshot(ctx, func(q querier) error {
		if sl, err = readableSlip(ctx, q, a, id); err != nil {
			return err
		}
		sl.Lines, err = slipLines(ctx, q, id)
		return err
	})
	return sl, err
}

// SlipFilter は伝票の一覧の絞り込みです。
type SlipFilter struct {
	State   string // 空なら全部
	Overdue bool   // 貸出中で、予定日を過ぎたもの
	// Unusable は、借りる人が停止中か削除済みの伝票だけにします（担当者だけ）。Active は有効なアカウントのIDです。
	Unusable bool
	Active   []int64
}

// SlipRow は一覧の1行です。
type SlipRow struct {
	Slip
	Items string // 「名前（管理番号）」をつないだもの
	Count int
}

// Slips は、読める伝票の新しい順の一覧です。全体の件数は数えません。
// 備品の名前と数には、記録の誤りとして取り消した明細を含めません（伝票ごと取り消した伝票では全部を出します）。
// 不変条件: LENDING-INV-7
func (s *Store) Slips(ctx context.Context, a Actor, f SlipFilter, p page.Page) ([]SlipRow, error) {
	active := "[]"
	if f.Unusable && a.Staff && len(f.Active) > 0 {
		b, err := json.Marshal(f.Active)
		if err != nil {
			return nil, err
		}
		active = string(b)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+slipColumns+`,
		(SELECT group_concat(i.name || '（' || i.asset_number || '）', '、') FROM lending_lines l JOIN lending_items i ON i.id = l.item_id
			WHERE l.slip_id = s.id AND (s.state = 'canceled' OR l.release_kind IS NOT 'canceled')),
		(SELECT COUNT(*) FROM lending_lines l WHERE l.slip_id = s.id AND (s.state = 'canceled' OR l.release_kind IS NOT 'canceled'))
		FROM lending_slips s
		WHERE (? OR s.borrower_account = ?)
		AND (? = '' OR s.state = ?)
		AND (NOT ? OR (s.state = 'open' AND s.due_date < ?))
		AND (NOT ? OR s.borrower_account NOT IN (SELECT value FROM json_each(?)))
		ORDER BY s.id DESC LIMIT ? OFFSET ?`,
		a.Staff, a.ID, f.State, f.State, f.Overdue, s.Today(), f.Unusable && a.Staff, active, p.Limit(), p.Offset())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SlipRow
	for rows.Next() {
		var r SlipRow
		var created, closed int64
		var items sql.NullString
		if err := rows.Scan(&r.ID, &r.Borrower, &r.RecordedBy, &r.DueDate, &r.State, &r.Revision, &created, &closed, &items, &r.Count); err != nil {
			return nil, err
		}
		r.CreatedAt, r.ClosedAt, r.Items = timeOf(created), timeOf(closed), items.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- 備品 ----

const itemColumns = `i.id, i.name, i.asset_number, i.memo, i.retired, i.revision, i.updated_at,
	EXISTS (SELECT 1 FROM lending_lines l WHERE l.item_id = i.id AND l.released_at IS NULL),
	EXISTS (SELECT 1 FROM lending_lines l WHERE l.item_id = i.id)`

func scanItem(row interface{ Scan(...any) error }) (Item, error) {
	var it Item
	var updated int64
	err := row.Scan(&it.ID, &it.Name, &it.AssetNumber, &it.Memo, &it.Retired, &it.Revision, &updated, &it.OnLoan, &it.Referenced)
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	it.UpdatedAt = timeOf(updated)
	return it, err
}

func getItem(ctx context.Context, q querier, id int64) (Item, error) {
	return scanItem(q.QueryRowContext(ctx, "SELECT "+itemColumns+" FROM lending_items i WHERE i.id = ?", id))
}

// Item は備品を返します。備品は全員が読めます。貸出中かだけを持ち、誰が借りているかは持ちません。
func (s *Store) Item(ctx context.Context, id int64) (Item, error) { return getItem(ctx, s.db, id) }

// likePattern は、LIKE の特別な文字を逃がした部分一致の型です。
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// Items は、備品の一覧（管理番号の順）です。q は名前か管理番号の一部です。
func (s *Store) Items(ctx context.Context, q string, p page.Page) ([]Item, error) {
	return s.queryItems(ctx, "SELECT "+itemColumns+` FROM lending_items i
		WHERE (? = '' OR i.name LIKE ? ESCAPE '\' OR i.asset_number LIKE ? ESCAPE '\')
		ORDER BY i.asset_number LIMIT ? OFFSET ?`, q, likePattern(q), likePattern(q), p.Limit(), p.Offset())
}

// Candidates は、貸し出せる備品（使わない印が無く、貸出中でない）を、q で絞って返します。
func (s *Store) Candidates(ctx context.Context, q string) ([]Item, error) {
	return s.queryItems(ctx, "SELECT "+itemColumns+` FROM lending_items i
		WHERE i.retired = 0 AND NOT EXISTS (SELECT 1 FROM lending_lines l WHERE l.item_id = i.id AND l.released_at IS NULL)
		AND (? = '' OR i.name LIKE ? ESCAPE '\' OR i.asset_number LIKE ? ESCAPE '\')
		ORDER BY i.asset_number LIMIT ?`, q, likePattern(q), likePattern(q), maxCandidates)
}

func (s *Store) queryItems(ctx context.Context, query string, args ...any) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// History は、備品の貸出の履歴（新しい順）のうち、操作する人が読める伝票だけを返します。
// 一般ユーザーには、自分が借りる人の伝票だけです。不変条件: LENDING-INV-8
func (s *Store) History(ctx context.Context, a Actor, itemID int64) ([]SlipRow, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+slipColumns+`, COALESCE(l.release_kind, '') FROM lending_lines l JOIN lending_slips s ON s.id = l.slip_id
		WHERE l.item_id = ? AND (? OR s.borrower_account = ?) ORDER BY s.id DESC LIMIT ?`, itemID, a.Staff, a.ID, maxHistory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SlipRow
	for rows.Next() {
		var r SlipRow
		var created, closed int64
		var kind string
		if err := rows.Scan(&r.ID, &r.Borrower, &r.RecordedBy, &r.DueDate, &r.State, &r.Revision, &created, &closed, &kind); err != nil {
			return nil, err
		}
		r.CreatedAt, r.ClosedAt = timeOf(created), timeOf(closed)
		r.Items = Line{ReleaseKind: kind}.ReleaseLabel()
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- 起動時の照合と掃除 ----

// Inconsistent は、伝票の状態と明細の解放が食い違う伝票の件数です。値は出さず、件数だけを返します。
// 食い違いは、open で解放していない明細が無い、閉じたのに解放していない明細がある、canceled なのに返却した明細がある、
// closed なのに返却した明細が無い、のどれかです。
// 不変条件: LENDING-INV-15
func (s *Store) Inconsistent(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lending_slips s WHERE
		(s.state = 'open' AND NOT EXISTS (SELECT 1 FROM lending_lines l WHERE l.slip_id = s.id AND l.released_at IS NULL))
		OR (s.state != 'open' AND EXISTS (SELECT 1 FROM lending_lines l WHERE l.slip_id = s.id AND l.released_at IS NULL))
		OR (s.state = 'canceled' AND EXISTS (SELECT 1 FROM lending_lines l WHERE l.slip_id = s.id AND l.release_kind = 'returned'))
		OR (s.state = 'closed' AND NOT EXISTS (SELECT 1 FROM lending_lines l WHERE l.slip_id = s.id AND l.release_kind = 'returned'))`).Scan(&n)
	return n, err
}

const (
	// closedRetention は返却済みの伝票の保持期間です。
	closedRetention = 365 * 24 * time.Hour
	// canceledRetention は取り消した伝票の保持期間です。
	canceledRetention = 30 * 24 * time.Hour
)

// Purge は、閉じてから保持期間を過ぎた返却済み・取消の伝票を、明細ごと消します。貸出中の伝票は消しません。
// 不変条件: LENDING-INV-10
func (s *Store) Purge(ctx context.Context) error {
	now := s.now()
	_, err := s.db.ExecContext(ctx, `DELETE FROM lending_slips WHERE (state = 'closed' AND closed_at < ?) OR (state = 'canceled' AND closed_at < ?)`,
		now.Add(-closedRetention).Unix(), now.Add(-canceledRetention).Unix())
	return err
}
