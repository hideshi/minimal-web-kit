package lending

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web/page"
)

var (
	base    = time.Unix(1_800_000_000, 0)
	staff   = Actor{ID: 1, Staff: true}
	admin   = Actor{ID: 2, Staff: true, Admin: true}
	alice   = Actor{ID: 3}
	bob     = Actor{ID: 4}
	stopped = int64(5)
	staff2  = Actor{ID: 6, Staff: true}
	due     = "2099-01-01"
	first   = page.Page{Number: 1, Size: 30}
)

func usable(id int64) (bool, error) { return id != stopped, nil }

func newStore(t testing.TB) (*Store, *sql.DB) {
	t.Helper()
	s, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "lending.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.DB().Exec(migrationSQL); err != nil {
		t.Fatal(err)
	}
	return NewStore(s.DB(), func() time.Time { return base }), s.DB()
}

// at は、同じDBを、base から d 後の時刻で扱う保存先です。
func at(db *sql.DB, d time.Duration) *Store {
	return NewStore(db, func() time.Time { return base.Add(d) })
}

func addItem(t *testing.T, s *Store, asset string) int64 {
	t.Helper()
	id, err := s.AddItem(context.Background(), staff, ItemInput{Name: "ノートPC", AssetNumber: asset})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func lend(t *testing.T, s *Store, a Actor, borrower int64, items ...int64) int64 {
	t.Helper()
	id, err := s.Lend(context.Background(), a, LendInput{Borrower: borrower, DueDate: due, Items: items}, usable)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func lendErr(t *testing.T, err error) *LendError {
	t.Helper()
	var e *LendError
	if !errors.As(err, &e) {
		t.Fatalf("LendError のはず: %v", err)
	}
	return e
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func slipOf(t *testing.T, s *Store, id int64) Slip {
	t.Helper()
	sl, err := s.Slip(context.Background(), staff, id)
	if err != nil {
		t.Fatal(err)
	}
	return sl
}

func wantInput(t *testing.T, err error, field, what string) {
	t.Helper()
	var input InputError
	if !errors.As(err, &input) || input.Field != field {
		t.Fatalf("%s: %v（%s のはず）", what, err, field)
	}
}

// 同じ備品を同時に貸し出しても、1件だけが通り、ほかは行の誤りになる。
// 不変条件: LENDING-INV-2
func TestLend_ConcurrentSameItem(t *testing.T) {
	s, db := newStore(t)
	item := addItem(t, s, "A-001")
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, rejected := 0, 0
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := Actor{ID: int64(100 + i), Staff: true}
			_, err := s.Lend(context.Background(), a, LendInput{Borrower: alice.ID, DueDate: due, Items: []int64{item}}, usable)
			mu.Lock()
			defer mu.Unlock()
			var e *LendError
			switch {
			case err == nil:
				ok++
			case errors.As(err, &e) && e.Rows[0] == rowUnavailable:
				rejected++
			case store.Busy(err):
				rejected++
			default:
				t.Errorf("想定外: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || ok+rejected != 8 {
		t.Fatalf("成功 %d、断り %d", ok, rejected)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE item_id = ? AND released_at IS NULL", item); n != 1 {
		t.Fatalf("解放していない明細 %d", n)
	}
	// DBの部分一意索引だけでも守られる
	slip := count(t, db, "SELECT id FROM lending_slips LIMIT 1")
	if _, err := db.Exec("INSERT INTO lending_lines (slip_id, item_id) VALUES (?, ?)", slip, item); err == nil {
		t.Fatal("一意索引が2つ目の貸出を拒まない")
	}
}

// 使わない印・無い・貸出中の備品は同じ誤りで、同じ伝票に同じ備品は入れられない。予定日は今日以降、行は1件以上。
// 不変条件: LENDING-INV-3
func TestLend_RejectsUnavailable(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	retired, _ := s.AddItem(ctx, staff, ItemInput{Name: "古いPC", AssetNumber: "A-900", Retired: true})
	loaned := addItem(t, s, "A-002")
	free := addItem(t, s, "A-003")
	lend(t, s, staff, bob.ID, loaned)
	try := func(in LendInput) error {
		in.Borrower = alice.ID
		_, err := s.Lend(ctx, staff2, in, usable)
		return err
	}
	e := lendErr(t, try(LendInput{DueDate: due, Items: []int64{retired, 999, loaned, free}}))
	for i := range 3 {
		if e.Rows[i] != rowUnavailable {
			t.Errorf("行 %d: %q", i, e.Rows[i])
		}
	}
	if _, bad := e.Rows[3]; bad || len(e.Recent) != 0 {
		t.Errorf("貸せる行や、ほかの担当者の伝票への案内が誤り: %+v", e)
	}
	if e := lendErr(t, try(LendInput{DueDate: due, Items: []int64{free, 0, free}})); e.Rows[2] != rowDuplicate {
		t.Errorf("重複の行: %+v", e)
	}
	for _, d := range []string{base.AddDate(0, 0, -1).Format(time.DateOnly), "2099/01/01"} {
		if e := lendErr(t, try(LendInput{DueDate: d, Items: []int64{free}})); e.Field != "due" {
			t.Errorf("%q: %+v", d, e)
		}
	}
	if e := lendErr(t, try(LendInput{DueDate: due, Items: []int64{0, 0}})); e.Field != "lines" {
		t.Errorf("行なし: %+v", e)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips"); n != 1 {
		t.Fatalf("断った貸出で伝票ができた: %d", n)
	}
}

// 2行目の書き込みで失敗すると、伝票も明細も残らない。
// 不変条件: LENDING-INV-5
func TestLend_FailureMidwayChangesNothing(t *testing.T) {
	s, db := newStore(t)
	a, b, c := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	boom := errors.New("injected")
	s.lineHook = func(n int) error {
		if n == 2 {
			return boom
		}
		return nil
	}
	if _, err := s.Lend(context.Background(), staff, LendInput{Borrower: alice.ID, DueDate: due, Items: []int64{a, b, c}}, usable); !errors.Is(err, boom) {
		t.Fatalf("失敗が伝わらない: %v", err)
	}
	if n := count(t, db, "SELECT (SELECT COUNT(*) FROM lending_slips) + (SELECT COUNT(*) FROM lending_lines)"); n != 0 {
		t.Fatalf("途中の書き込みが残った: %d", n)
	}
}

// 返却・取消・記録の取消・追加で、明細を書いた後に失敗すると、明細も伝票も元のまま。
// 不変条件: LENDING-INV-5
func TestReturnCancel_FailureMidwayChangesNothing(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, c := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	id := lend(t, s, staff, alice.ID, a, b)
	boom := errors.New("injected")
	var ops []string
	s.stepHook = func(op string) error { ops = append(ops, op); return boom }
	if err := s.Return(ctx, staff, id, 1, []int64{a, b}); !errors.Is(err, boom) {
		t.Fatalf("返却: %v", err)
	}
	if err := s.Cancel(ctx, staff, id, 1); !errors.Is(err, boom) {
		t.Fatalf("取消: %v", err)
	}
	if err := s.CancelLines(ctx, staff, id, 1, []int64{a, b}); !errors.Is(err, boom) {
		t.Fatalf("記録の取消: %v", err)
	}
	if err := s.AddLine(ctx, staff, id, 1, c); !errors.Is(err, boom) {
		t.Fatalf("追加: %v", err)
	}
	if len(ops) != 4 {
		t.Fatalf("失敗を入れた操作: %v", ops)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE slip_id = ? AND released_at IS NULL", id); n != 2 || count(t, db, "SELECT COUNT(*) FROM lending_lines") != 2 {
		t.Fatalf("明細が変わった: 残り %d", n)
	}
	if sl := slipOf(t, s, id); sl.State != stateOpen || sl.Revision != 1 {
		t.Fatalf("伝票が変わった: %+v", sl)
	}
}

// 貸出を記録できるのは担当者だけ。借りる人は選ぶ必要があり、自分は選べない。停止中のアカウントは断る。
// 不変条件: LENDING-INV-13、LENDING-INV-21
func TestLend_Borrower(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a := addItem(t, s, "A-001")
	if _, err := s.Lend(ctx, alice, LendInput{Borrower: bob.ID, DueDate: due, Items: []int64{a}}, usable); !errors.Is(err, ErrForbidden) {
		t.Fatalf("一般ユーザーの記録: %v", err)
	}
	for borrower, field := range map[int64]string{0: "borrower_missing", staff.ID: "borrower_self", stopped: "borrower"} {
		if e := lendErr(t, func() error {
			_, err := s.Lend(ctx, staff, LendInput{Borrower: borrower, DueDate: due, Items: []int64{a}}, usable)
			return err
		}()); e.Field != field {
			t.Errorf("借りる人 %d: %+v", borrower, e)
		}
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips"); n != 0 {
		t.Fatalf("断った貸出で伝票ができた: %d", n)
	}
	id := lend(t, s, staff, bob.ID, a)
	if sl, err := s.Slip(ctx, bob, id); err != nil || sl.Borrower != bob.ID || sl.RecordedBy != staff.ID {
		t.Fatalf("担当者の記録: %+v %v", sl, err)
	}
}

// 二度目の送信は、全部の行が直前の自分の記録した伝票にあれば案内になり、伝票は増えない。
// ほかの担当者が記録した伝票と、10分より前の伝票は案内しない。
// 不変条件: LENDING-INV-7、LENDING-INV-12
func TestLend_DoubleSubmit(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, c := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	id := lend(t, s, staff, alice.ID, a, b)
	try := func(s *Store, by Actor, borrower int64, d string, items ...int64) error {
		_, err := s.Lend(ctx, by, LendInput{Borrower: borrower, DueDate: d, Items: items}, usable)
		return err
	}
	var rec *RecordedError
	if err := try(s, staff, alice.ID, due, a, 0, b); !errors.As(err, &rec) || rec.SlipID != id {
		t.Fatalf("案内にならない: %v", err)
	}
	// 一部の行だけ当たるときは、その行の誤りと案内
	if e := lendErr(t, try(s, staff, alice.ID, due, a, c)); e.Rows[0] != rowUnavailable || e.Recent[0] != id || len(e.Rows) != 1 {
		t.Fatalf("一部の行: %+v", e)
	}
	// 備品の一部だけ・予定日の違う・借りる人の違う送信は、記録済みではなく行の誤り（同じ伝票へのリンクは添える）
	if e := lendErr(t, try(s, staff, alice.ID, due, b)); e.Rows[0] != rowUnavailable || e.Recent[0] != id {
		t.Fatalf("一部の備品: %+v", e)
	}
	if e := lendErr(t, try(s, staff, alice.ID, "2099-02-01", a, b)); len(e.Rows) != 2 || e.Recent[0] != id {
		t.Fatalf("予定日が違う: %+v", e)
	}
	if e := lendErr(t, try(s, staff, bob.ID, due, a, b)); len(e.Rows) != 2 || e.Recent[1] != id {
		t.Fatalf("借りる人が違う: %+v", e)
	}
	// ほかの担当者には案内しない
	if e := lendErr(t, try(s, staff2, alice.ID, due, a, b)); len(e.Recent) != 0 {
		t.Fatalf("ほかの担当者の伝票を案内した: %+v", e)
	}
	// 10分を過ぎたら案内しない
	if e := lendErr(t, try(at(db, 11*time.Minute), staff, alice.ID, due, a, b)); len(e.Recent) != 0 {
		t.Fatalf("古い伝票を案内した: %+v", e)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips"); n != 1 {
		t.Fatalf("伝票の数 %d", n)
	}
}

// 返却は担当者が明細ごとにでき、全部を解放すると閉じる。二度目は記録済み、古い版は競合、他の伝票の明細と取消した明細は選べない。
// 自分が借りる人の伝票は返却できない。
// 不変条件: LENDING-INV-4、LENDING-INV-6、LENDING-INV-7、LENDING-INV-14、LENDING-INV-21、LENDING-INV-22
func TestReturn(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, c, other := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003"), addItem(t, s, "A-004")
	id := lend(t, s, staff, alice.ID, a, b, c)
	others := lend(t, s, staff, staff2.ID, other)
	for _, by := range []Actor{alice, bob} {
		if err := s.Return(ctx, by, id, 1, []int64{a}); !errors.Is(err, ErrForbidden) {
			t.Fatalf("一般ユーザーの返却: %v", err)
		}
	}
	if err := s.Return(ctx, staff2, others, 1, []int64{other}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("自分が借りる人の伝票: %v", err)
	}
	wantInput(t, s.Return(ctx, staff, id, 1, []int64{a, other}), "items", "他の伝票の備品を混ぜた")
	wantInput(t, s.Return(ctx, staff, id, 1, nil), "items", "0件")
	if err := s.CancelLines(ctx, staff, id, 1, []int64{c}); err != nil {
		t.Fatal(err)
	}
	wantInput(t, s.Return(ctx, staff, id, 2, []int64{c}), "items", "取消した明細")
	if err := s.Return(ctx, staff, id, 2, []int64{a, a}); err != nil {
		t.Fatalf("同じ備品を2回送った: %v", err)
	}
	if err := s.Return(ctx, staff, id, 2, []int64{a}); !errors.Is(err, ErrDone) {
		t.Fatalf("二度目: %v", err)
	}
	wantInput(t, s.Return(ctx, staff, id, 3, []int64{a, b}), "items", "今の版で返却済みを混ぜた")
	if err := s.Return(ctx, staff, id, 2, []int64{b}); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if err := s.Return(ctx, staff2, id, 3, []int64{b}); err != nil {
		t.Fatal(err)
	}
	sl := slipOf(t, s, id)
	if sl.State != stateClosed || sl.ClosedAt.IsZero() || sl.Revision != 4 {
		t.Fatalf("閉じない（取消した明細があっても返却済み）: %+v", sl)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE slip_id = ? AND released_at IS NULL", others); n != 1 {
		t.Fatal("他の伝票の明細が変わった")
	}
}

// 記録の取消は、担当者が、自分が借りる人でない貸出中の伝票で、作ってから24時間以内だけできる。
// 全部を取消したら伝票は取消、返却が1つでもあれば返却済みで閉じる。
// 不変条件: LENDING-INV-4、LENDING-INV-6、LENDING-INV-20、LENDING-INV-21、LENDING-INV-22
func TestCancelLines(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, x, y, other := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003"), addItem(t, s, "A-004"), addItem(t, s, "A-005")
	id := lend(t, s, staff, alice.ID, a, b)
	own := lend(t, s, staff, staff2.ID, other)
	if err := s.CancelLines(ctx, alice, id, 1, []int64{a}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("一般ユーザー: %v", err)
	}
	if err := s.CancelLines(ctx, staff2, own, 1, []int64{other}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("自分が借りる人の伝票: %v", err)
	}
	if err := s.CancelLines(ctx, Actor{ID: staff.ID}, id, 1, []int64{a}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ロールを下げた後: %v", err)
	}
	wantInput(t, s.CancelLines(ctx, staff, id, 1, nil), "cancel_items", "0件")
	wantInput(t, s.CancelLines(ctx, staff, id, 1, []int64{a, other}), "cancel_items", "他の伝票の備品")
	if err := s.CancelLines(ctx, staff, id, 1, []int64{a}); err != nil {
		t.Fatal(err)
	}
	if sl := slipOf(t, s, id); sl.State != stateOpen || sl.Revision != 2 {
		t.Fatalf("1件の取消: %+v", sl)
	}
	if err := s.CancelLines(ctx, staff, id, 1, []int64{a}); !errors.Is(err, ErrDone) {
		t.Fatalf("二度目: %v", err)
	}
	if err := s.CancelLines(ctx, staff, id, 1, []int64{b}); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	// 24時間ちょうどで締め切る
	if err := at(db, 24*time.Hour).CancelLines(ctx, staff, id, 2, []int64{b}); !errors.Is(err, ErrExpired) {
		t.Fatalf("24時間後: %v", err)
	}
	if err := at(db, 24*time.Hour-time.Second).CancelLines(ctx, staff, id, 2, []int64{b}); err != nil {
		t.Fatalf("24時間の直前: %v", err)
	}
	if sl := slipOf(t, s, id); sl.State != stateCanceled || sl.ClosedAt.IsZero() {
		t.Fatalf("全部を取消したのに取消で閉じない: %+v", sl)
	}
	if err := s.CancelLines(ctx, staff, id, 3, []int64{b}); !errors.Is(err, ErrDone) {
		t.Fatalf("閉じた後の二度目: %v", err)
	}
	lend(t, s, staff, bob.ID, a) // 取り消した備品は貸し出せる
	mixed := lend(t, s, staff, bob.ID, x, y)
	if err := s.Return(ctx, staff, mixed, 1, []int64{x}); err != nil {
		t.Fatal(err)
	}
	wantInput(t, s.CancelLines(ctx, staff, mixed, 2, []int64{x, y}), "cancel_items", "返却した明細を混ぜた")
	if err := s.CancelLines(ctx, staff, mixed, 2, []int64{y}); err != nil {
		t.Fatal(err)
	}
	if sl := slipOf(t, s, mixed); sl.State != stateClosed {
		t.Fatalf("返却があるのに返却済みで閉じない: %+v", sl)
	}
	if n, _ := s.Inconsistent(ctx); n != 0 {
		t.Fatalf("食い違い: %d", n)
	}
}

// 備品の追加は、担当者が、貸出中の伝票に、作ってから24時間以内だけできる。貸せない備品・この伝票に既にある備品・21件目は断る。
// 不変条件: LENDING-INV-2、LENDING-INV-3、LENDING-INV-6、LENDING-INV-20、LENDING-INV-21
func TestAddLine(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, loaned := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	retired, _ := s.AddItem(ctx, staff, ItemInput{Name: "古いPC", AssetNumber: "A-900", Retired: true})
	id := lend(t, s, staff, alice.ID, a)
	lend(t, s, staff, bob.ID, loaned)
	own := lend(t, s, staff, staff2.ID, addItem(t, s, "A-004"))
	if err := s.AddLine(ctx, alice, id, 1, b); !errors.Is(err, ErrForbidden) {
		t.Fatalf("一般ユーザー: %v", err)
	}
	// 認可は入力の誤りより先（選んでいない送信でも403）。ロールを下げた後も断る
	for _, item := range []int64{b, 0} {
		if err := s.AddLine(ctx, staff2, own, 1, item); !errors.Is(err, ErrForbidden) {
			t.Fatalf("自分が借りる人の伝票（備品 %d）: %v", item, err)
		}
	}
	if err := s.AddLine(ctx, Actor{ID: staff.ID}, id, 1, b); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ロールを下げた後: %v", err)
	}
	wantInput(t, s.AddLine(ctx, staff, id, 1, 0), "item_missing", "選んでいない")
	for _, item := range []int64{loaned, retired, 999} {
		wantInput(t, s.AddLine(ctx, staff, id, 1, item), "item_unavailable", fmt.Sprintf("備品 %d", item))
	}
	if err := s.AddLine(ctx, staff, id, 1, b); err != nil {
		t.Fatal(err)
	}
	if sl := slipOf(t, s, id); len(sl.Lines) != 2 || sl.Revision != 2 || sl.State != stateOpen {
		t.Fatalf("足した後: %+v", sl)
	}
	if err := s.AddLine(ctx, staff, id, 1, b); !errors.Is(err, ErrDone) {
		t.Fatalf("二度目: %v", err)
	}
	c := addItem(t, s, "A-005")
	if err := s.AddLine(ctx, staff, id, 1, c); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if err := s.CancelLines(ctx, staff, id, 2, []int64{b}); err != nil {
		t.Fatal(err)
	}
	wantInput(t, s.AddLine(ctx, staff, id, 3, b), "item_in_slip", "取消した備品を同じ伝票に戻す")
	if err := at(db, 24*time.Hour).AddLine(ctx, staff, id, 3, c); !errors.Is(err, ErrExpired) {
		t.Fatalf("24時間後: %v", err)
	}
	// 20件で満ちる（取消した明細も数える）
	var many []int64
	for i := range maxLines {
		many = append(many, addItem(t, s, fmt.Sprintf("M-%02d", i)))
	}
	full := lend(t, s, staff, bob.ID, many...)
	if err := s.CancelLines(ctx, staff, full, 1, many[:1]); err != nil {
		t.Fatal(err)
	}
	wantInput(t, s.AddLine(ctx, staff, full, 2, c), "lines_full", "21件目")
	// 閉じた伝票には足せない（DBでも）
	if err := s.Return(ctx, staff, id, 3, []int64{a}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLine(ctx, staff, id, 4, c); !errors.Is(err, ErrConflict) {
		t.Fatalf("閉じた伝票: %v", err)
	}
	if _, err := db.Exec("INSERT INTO lending_lines (slip_id, item_id) VALUES (?, ?)", id, c); err == nil {
		t.Fatal("閉じた伝票に明細が入った")
	}
}

// 同じ備品を、同時にいくつもの伝票へ足しても、1件だけが通る。
// 不変条件: LENDING-INV-2
func TestAddLine_ConcurrentSameItem(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	target := addItem(t, s, "T-001")
	var slips []int64
	for i := range 8 {
		slips = append(slips, lend(t, s, staff, alice.ID, addItem(t, s, fmt.Sprintf("S-%d", i))))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, rejected := 0, 0
	for _, slip := range slips {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.AddLine(ctx, staff2, slip, 1, target)
			mu.Lock()
			defer mu.Unlock()
			var input InputError
			switch {
			case err == nil:
				ok++
			case errors.As(err, &input) && input.Field == "item_unavailable", store.Busy(err):
				rejected++
			default:
				t.Errorf("想定外: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || ok+rejected != len(slips) {
		t.Fatalf("成功 %d、断り %d", ok, rejected)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE item_id = ?", target); n != 1 {
		t.Fatalf("足した明細 %d", n)
	}
}

// 返却の予定日は、担当者が、貸出中の伝票で、期限なく今日以降に変えられる。同じ日付は記録済み。
// 不変条件: LENDING-INV-5、LENDING-INV-6、LENDING-INV-21
func TestChangeDue(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a := addItem(t, s, "A-001")
	id := lend(t, s, staff, alice.ID, a)
	own := lend(t, s, staff, staff2.ID, addItem(t, s, "A-002"))
	if err := s.ChangeDue(ctx, alice, id, 1, "2099-02-01"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("一般ユーザー: %v", err)
	}
	for _, d := range []string{"2099-02-01", "bad"} {
		if err := s.ChangeDue(ctx, staff2, own, 1, d); !errors.Is(err, ErrForbidden) {
			t.Fatalf("自分が借りる人の伝票（%s）: %v", d, err)
		}
	}
	if err := s.ChangeDue(ctx, Actor{ID: staff.ID}, id, 1, "2099-02-01"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ロールを下げた後: %v", err)
	}
	for _, d := range []string{"2099/02/01", "", base.AddDate(0, 0, -1).Format(time.DateOnly)} {
		wantInput(t, s.ChangeDue(ctx, staff, id, 1, d), "due", d)
	}
	if err := s.ChangeDue(ctx, staff, id, 1, due); !errors.Is(err, ErrDone) {
		t.Fatalf("同じ日付: %v", err)
	}
	if err := s.ChangeDue(ctx, staff, id, 1, s.Today()); err != nil {
		t.Fatalf("今日: %v", err)
	}
	if err := s.ChangeDue(ctx, staff, id, 1, "2099-03-01"); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	// 24時間を過ぎても変えられる
	if err := at(db, 48*time.Hour).ChangeDue(ctx, staff, id, 2, "2099-03-01"); err != nil {
		t.Fatalf("48時間後: %v", err)
	}
	if sl := slipOf(t, s, id); sl.DueDate != "2099-03-01" || sl.Revision != 3 || len(sl.Lines) != 1 {
		t.Fatalf("変えた後: %+v", sl)
	}
	if err := s.Return(ctx, staff, id, 3, []int64{a}); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeDue(ctx, staff, id, 4, "2099-04-01"); !errors.Is(err, ErrConflict) {
		t.Fatalf("閉じた伝票: %v", err)
	}
}

// 伝票ごとの取消は、担当者が、自分が借りる人でない伝票で、作ってから24時間以内、返却が無いときだけできる。
// 不変条件: LENDING-INV-5、LENDING-INV-6、LENDING-INV-7、LENDING-INV-20、LENDING-INV-21
func TestCancel(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, c, d := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003"), addItem(t, s, "A-004")
	byStaff := lend(t, s, staff, alice.ID, a)
	for _, by := range []Actor{alice, {ID: staff.ID}} {
		if err := s.Cancel(ctx, by, byStaff, 1); !errors.Is(err, ErrForbidden) {
			t.Fatalf("一般ユーザー・ロールを下げた後: %v", err)
		}
	}
	own := lend(t, s, staff, staff2.ID, d)
	if err := s.Cancel(ctx, staff2, own, 1); !errors.Is(err, ErrForbidden) {
		t.Fatalf("自分が借りる人の伝票: %v", err)
	}
	returned := lend(t, s, staff, bob.ID, b, c)
	if err := s.Return(ctx, staff, returned, 1, []int64{b}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, staff, returned, 2); !errors.Is(err, ErrReturned) {
		t.Fatalf("返却がある: %v", err)
	}
	if err := s.Cancel(ctx, staff, byStaff, 9); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if err := at(db, 24*time.Hour).Cancel(ctx, staff, byStaff, 1); !errors.Is(err, ErrExpired) {
		t.Fatalf("24時間後: %v", err)
	}
	if err := s.Cancel(ctx, staff2, byStaff, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, staff, byStaff, 1); !errors.Is(err, ErrDone) {
		t.Fatalf("二度目: %v", err)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE item_id = ? AND release_kind = 'canceled'", a); n != 1 {
		t.Fatal("明細が取消にならない")
	}
	lend(t, s, staff, bob.ID, a) // 取り消した備品は貸し出せる
}

// 解放した明細と閉じた伝票は、DBでも書き換えられず、閉じた伝票には明細を足せない。値の組み合わせもDBで絞る。
// 不変条件: LENDING-INV-14
func TestFrozenRows(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a := addItem(t, s, "A-001")
	id := lend(t, s, staff, alice.ID, a)
	if err := s.Return(ctx, staff, id, 1, []int64{a}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE lending_lines SET released_at = NULL, release_kind = NULL WHERE slip_id = ?",
		"UPDATE lending_slips SET state = 'open', closed_at = NULL WHERE id = ?",
		"UPDATE lending_slips SET borrower_account = 99 WHERE id = ?",
	} {
		if _, err := db.Exec(q, id); err == nil {
			t.Errorf("書き換えられた: %s", q)
		}
	}
	if _, err := db.Exec("INSERT INTO lending_lines (slip_id, item_id) VALUES (?, ?)", id, addItem(t, s, "A-010")); err == nil {
		t.Error("閉じた伝票に明細が入った")
	}
	for _, q := range []string{
		"INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'lost', 1)",
		"INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at, closed_at) VALUES (1, 1, '2099-01-01', 'open', 1, 1)",
		"INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'closed', 1)",
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("入った: %s", q)
		}
	}
	open := lend(t, s, staff, alice.ID, addItem(t, s, "A-002"))
	if _, err := db.Exec("UPDATE lending_lines SET released_at = 1 WHERE slip_id = ?", open); err == nil {
		t.Error("解放の日時だけが入った")
	}
	canceled := lend(t, s, staff, alice.ID, addItem(t, s, "A-003"))
	if err := s.Cancel(ctx, staff, canceled, 1); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE lending_slips SET state = 'open', closed_at = NULL WHERE id = ?",
		"UPDATE lending_slips SET due_date = '2099-12-31' WHERE id = ?",
		"UPDATE lending_lines SET release_kind = 'returned' WHERE slip_id = ?",
	} {
		if _, err := db.Exec(q, canceled); err == nil {
			t.Errorf("取り消した伝票が書き換えられた: %s", q)
		}
	}
}

// 閉じてから保持の期間を過ぎた返却済み（1年）・取消（30日）の伝票だけを明細ごと消す。貸出中は消さない。
// 不変条件: LENDING-INV-10
func TestPurge(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	items := []int64{addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003"), addItem(t, s, "A-004")}
	closed := lend(t, s, staff, alice.ID, items[0])
	canceled := lend(t, s, staff, alice.ID, items[1])
	open := lend(t, s, staff, alice.ID, items[2])
	if err := s.Return(ctx, staff, closed, 1, []int64{items[0]}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, staff, canceled, 1); err != nil {
		t.Fatal(err)
	}
	if err := at(db, 31*24*time.Hour).Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips"); n != 2 {
		t.Fatalf("31日後: %d", n)
	}
	if err := at(db, 400*24*time.Hour).Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips WHERE id = ?", open); n != 1 || count(t, db, "SELECT COUNT(*) FROM lending_slips") != 1 {
		t.Fatal("貸出中を消したか、返却済みを残した")
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines"); n != 1 {
		t.Fatalf("明細が残った: %d", n)
	}
	// 伝票が消えた後は、備品を消せる
	it, _ := s.Item(ctx, items[0])
	if err := s.DeleteItem(ctx, admin, items[0], it.Revision); err != nil {
		t.Fatal(err)
	}
}

// 指されている備品は消せず、管理番号も変えられない。編集は貸出の状態を変えない。版が古ければ競合。権限は担当者・システム管理者。
// 不変条件: LENDING-INV-4、LENDING-INV-9、LENDING-INV-16
func TestItems(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a := addItem(t, s, "A-001")
	if _, err := s.AddItem(ctx, staff, ItemInput{Name: "同じ番号", AssetNumber: "A-001"}); !errors.Is(err, InputError{"asset_taken"}) {
		t.Fatalf("重複: %v", err)
	}
	if _, err := s.AddItem(ctx, alice, ItemInput{Name: "x", AssetNumber: "B"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("一般ユーザーの追加: %v", err)
	}
	lend(t, s, staff, alice.ID, a)
	if err := s.EditItem(ctx, staff, a, 1, ItemInput{Name: "名前を変える", AssetNumber: "A-999"}); !errors.Is(err, InputError{"asset_locked"}) {
		t.Fatalf("管理番号: %v", err)
	}
	if err := s.EditItem(ctx, staff, a, 1, ItemInput{Name: "名前を変える", AssetNumber: "A-001", Retired: true}); err != nil {
		t.Fatal(err)
	}
	it, _ := s.Item(ctx, a)
	if !it.OnLoan || !it.Retired || it.Revision != 2 {
		t.Fatalf("編集で貸出の状態が変わった: %+v", it)
	}
	if err := s.EditItem(ctx, staff, a, 1, ItemInput{Name: "x", AssetNumber: "A-001"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if err := s.DeleteItem(ctx, staff, a, 2); !errors.Is(err, ErrForbidden) {
		t.Fatalf("サイト管理者の削除: %v", err)
	}
	if err := s.DeleteItem(ctx, admin, a, 2); !errors.Is(err, ErrInUse) {
		t.Fatalf("指されている: %v", err)
	}
	if _, err := db.Exec("DELETE FROM lending_items WHERE id = ?", a); err == nil {
		t.Fatal("外部キーが削除を拒まない")
	}
	free := addItem(t, s, "A-002")
	if err := s.DeleteItem(ctx, admin, free, 1); err != nil {
		t.Fatal(err)
	}
}

// 一覧と履歴は、一般ユーザーには自分が借りる人の伝票だけを返す。一覧の備品には、記録の誤りとして取り消した明細を出さない。
// 不変条件: LENDING-INV-7、LENDING-INV-8
func TestReadScope(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	a, b, c := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	mine := lend(t, s, staff, alice.ID, a, c)
	lend(t, s, staff, bob.ID, b)
	if err := s.CancelLines(ctx, staff, mine, 1, []int64{c}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Slips(ctx, alice, SlipFilter{}, first)
	if err != nil || len(rows) != 1 || rows[0].ID != mine {
		t.Fatalf("一般ユーザーの一覧: %+v %v", rows, err)
	}
	if rows[0].Count != 1 || strings.Contains(rows[0].Items, "A-003") {
		t.Fatalf("取消した明細が一覧に出た: %+v", rows[0])
	}
	if rows, _ := s.Slips(ctx, staff, SlipFilter{}, first); len(rows) != 2 {
		t.Fatalf("担当者の一覧: %d", len(rows))
	}
	if h, _ := s.History(ctx, alice, b); len(h) != 0 {
		t.Fatalf("他人の履歴: %+v", h)
	}
	if h, _ := s.History(ctx, staff, b); len(h) != 1 {
		t.Fatalf("担当者の履歴: %+v", h)
	}
	if rows, _ := s.Slips(ctx, staff, SlipFilter{Unusable: true, Active: []int64{alice.ID}}, first); len(rows) != 1 || rows[0].Borrower != bob.ID {
		t.Fatalf("使えない借りる人の絞り込み: %+v", rows)
	}
	if c, _ := s.Candidates(ctx, ""); len(c) != 1 || c[0].AssetNumber != "A-003" {
		t.Fatalf("候補（取消した備品だけが貸せる）: %+v", c)
	}
}

// 伝票と明細の食い違いを件数で見つける。
// 不変条件: LENDING-INV-15、LENDING-INV-22
func TestInconsistent(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	if _, err := db.Exec("INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'open', 1)"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Inconsistent(ctx); err != nil || n != 1 {
		t.Fatalf("明細の無い open: %d %v", n, err)
	}
	// 明細を作ってから、伝票だけを閉じる（閉じた伝票には明細を足せないため）
	slipWith := func(state, kind string) {
		t.Helper()
		res, err := db.Exec("INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'open', 1)")
		if err != nil {
			t.Fatal(err)
		}
		slip, _ := res.LastInsertId()
		item := addItem(t, s, fmt.Sprintf("X-%d", slip))
		if kind == "" {
			_, err = db.Exec("INSERT INTO lending_lines (slip_id, item_id) VALUES (?, ?)", slip, item)
		} else {
			_, err = db.Exec("INSERT INTO lending_lines (slip_id, item_id, released_at, release_kind) VALUES (?, ?, 1, ?)", slip, item, kind)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE lending_slips SET state = ?, closed_at = 1 WHERE id = ?", state, slip); err != nil {
			t.Fatal(err)
		}
	}
	slipWith(stateClosed, "")             // 解放していない明細がある
	slipWith(stateCanceled, "")           // 同上
	slipWith(stateCanceled, kindReturned) // 返却があるのに取消
	slipWith(stateClosed, kindCanceled)   // 返却が無いのに返却済み
	if n, err := s.Inconsistent(ctx); err != nil || n != 5 {
		t.Fatalf("食い違い: %d %v", n, err)
	}
	// 食い違いの無い伝票は数えない
	slipWith(stateClosed, kindReturned)
	slipWith(stateCanceled, kindCanceled)
	lend(t, s, staff, alice.ID, addItem(t, s, "A-001"))
	if n, _ := s.Inconsistent(ctx); n != 5 {
		t.Fatalf("正しい伝票を数えた: %d", n)
	}
}
