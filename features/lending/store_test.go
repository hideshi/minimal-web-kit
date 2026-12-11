package lending

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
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
			a := Actor{ID: int64(100 + i)}
			_, err := s.Lend(context.Background(), a, LendInput{DueDate: due, Items: []int64{item}}, usable)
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
	lend(t, s, bob, 0, loaned)
	_, err := s.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{retired, 999, loaned, free}}, usable)
	e := lendErr(t, err)
	for i := range 3 {
		if e.Rows[i] != rowUnavailable {
			t.Errorf("行 %d: %q", i, e.Rows[i])
		}
	}
	if _, bad := e.Rows[3]; bad || len(e.Recent) != 0 {
		t.Errorf("貸せる行や、他人の伝票への案内が誤り: %+v", e)
	}
	e = lendErr(t, func() error {
		_, err := s.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{free, 0, free}}, usable)
		return err
	}())
	if e.Rows[2] != rowDuplicate {
		t.Errorf("重複の行: %+v", e)
	}
	for _, in := range []LendInput{
		{DueDate: base.AddDate(0, 0, -1).Format(time.DateOnly), Items: []int64{free}},
		{DueDate: "2099/01/01", Items: []int64{free}},
	} {
		if e := lendErr(t, func() error { _, err := s.Lend(ctx, alice, in, usable); return err }()); e.Field != "due" {
			t.Errorf("%q: %+v", in.DueDate, e)
		}
	}
	if e := lendErr(t, func() error {
		_, err := s.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{0, 0}}, usable)
		return err
	}()); e.Field != "lines" {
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
	if _, err := s.Lend(context.Background(), alice, LendInput{DueDate: due, Items: []int64{a, b, c}}, usable); !errors.Is(err, boom) {
		t.Fatalf("失敗が伝わらない: %v", err)
	}
	if n := count(t, db, "SELECT (SELECT COUNT(*) FROM lending_slips) + (SELECT COUNT(*) FROM lending_lines)"); n != 0 {
		t.Fatalf("途中の書き込みが残った: %d", n)
	}
}

// 返却・取消で、明細を書いた後に失敗すると、明細も伝票も元のまま。
// 不変条件: LENDING-INV-5
func TestReturnCancel_FailureMidwayChangesNothing(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b := addItem(t, s, "A-001"), addItem(t, s, "A-002")
	id := lend(t, s, alice, 0, a, b)
	boom := errors.New("injected")
	s.stepHook = func(string) error { return boom }
	if err := s.Return(ctx, alice, id, 1, []int64{a, b}); !errors.Is(err, boom) {
		t.Fatalf("返却: %v", err)
	}
	if err := s.Cancel(ctx, alice, id, 1); !errors.Is(err, boom) {
		t.Fatalf("取消: %v", err)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE slip_id = ? AND released_at IS NULL", id); n != 2 {
		t.Fatalf("明細が解放された: 残り %d", n)
	}
	if sl, _ := s.Slip(ctx, alice, id); sl.State != stateOpen || sl.Revision != 1 {
		t.Fatalf("伝票が変わった: %+v", sl)
	}
}

// 担当者でない人の借りる人は、送った値に関係なく本人になる。担当者が停止中のアカウントを選ぶと断る。
// 不変条件: LENDING-INV-13
func TestLend_Borrower(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	a, b := addItem(t, s, "A-001"), addItem(t, s, "A-002")
	called := false
	id, err := s.Lend(ctx, alice, LendInput{Borrower: bob.ID, DueDate: due, Items: []int64{a}}, func(int64) (bool, error) { called = true; return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	sl, err := s.Slip(ctx, alice, id)
	if err != nil || sl.Borrower != alice.ID || sl.RecordedBy != alice.ID || called {
		t.Fatalf("本人に固定されない: %+v %v 確認=%v", sl, err, called)
	}
	if e := lendErr(t, func() error {
		_, err := s.Lend(ctx, staff, LendInput{Borrower: stopped, DueDate: due, Items: []int64{b}}, usable)
		return err
	}()); e.Field != "borrower" {
		t.Fatalf("停止中: %+v", e)
	}
	id = lend(t, s, staff, bob.ID, b)
	if sl, err := s.Slip(ctx, bob, id); err != nil || sl.Borrower != bob.ID || sl.RecordedBy != staff.ID {
		t.Fatalf("担当者の記録: %+v %v", sl, err)
	}
}

// 二度目の送信は、全部の行が直前の自分の伝票にあれば案内になり、伝票は増えない。
// 読めない伝票（他人の伝票、ロールを下げた後の記録）への案内は出さない。
// 不変条件: LENDING-INV-7、LENDING-INV-12
func TestLend_DoubleSubmit(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, c := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	id := lend(t, s, alice, 0, a, b)
	_, err := s.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{a, 0, b}}, usable)
	var rec *RecordedError
	if !errors.As(err, &rec) || rec.SlipID != id {
		t.Fatalf("案内にならない: %v", err)
	}
	// 一部の行だけ当たるときは、その行の誤りと案内
	e := lendErr(t, func() error {
		_, err := s.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{a, c}}, usable)
		return err
	}())
	if e.Rows[0] != rowUnavailable || e.Recent[0] != id || len(e.Rows) != 1 {
		t.Fatalf("一部の行: %+v", e)
	}
	// 備品の一部だけ・予定日の違う送信は、記録済みではなく行の誤り（同じ伝票へのリンクは添える）
	e = lendErr(t, func() error {
		_, err := s.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{b}}, usable)
		return err
	}())
	if e.Rows[0] != rowUnavailable || e.Recent[0] != id {
		t.Fatalf("一部の備品: %+v", e)
	}
	e = lendErr(t, func() error {
		_, err := s.Lend(ctx, alice, LendInput{DueDate: "2099-02-01", Items: []int64{a, b}}, usable)
		return err
	}())
	if len(e.Rows) != 2 {
		t.Fatalf("予定日が違う: %+v", e)
	}
	// 担当者が別の借りる人で送り直すと、記録済みにしない
	staffSlip := lend(t, s, staff, alice.ID, c)
	e = lendErr(t, func() error {
		_, err := s.Lend(ctx, staff, LendInput{Borrower: bob.ID, DueDate: due, Items: []int64{c}}, usable)
		return err
	}())
	if e.Recent[0] != staffSlip {
		t.Fatalf("借りる人が違う: %+v", e)
	}
	if _, err := s.Lend(ctx, staff, LendInput{Borrower: alice.ID, DueDate: due, Items: []int64{c}}, usable); !errors.As(err, &rec) || rec.SlipID != staffSlip {
		t.Fatalf("担当者の二度目: %v", err)
	}
	if err := s.Cancel(ctx, staff, staffSlip, 1); err != nil {
		t.Fatal(err)
	}
	// 他人には案内しない
	e = lendErr(t, func() error {
		_, err := s.Lend(ctx, bob, LendInput{DueDate: due, Items: []int64{a}}, usable)
		return err
	}())
	if len(e.Recent) != 0 {
		t.Fatalf("他人の伝票を案内した: %+v", e)
	}
	// 担当者が他人の分を記録し、一般ユーザーへ下がった後は案内しない
	staffID := lend(t, s, staff, bob.ID, c)
	demoted := Actor{ID: staff.ID}
	e = lendErr(t, func() error {
		_, err := s.Lend(ctx, demoted, LendInput{DueDate: due, Items: []int64{c}}, usable)
		return err
	}())
	if len(e.Recent) != 0 {
		t.Fatalf("読めない伝票 %d を案内した: %+v", staffID, e)
	}
	// 10分を過ぎたら案内しない
	later := NewStore(db, func() time.Time { return base.Add(11 * time.Minute) })
	e = lendErr(t, func() error {
		_, err := later.Lend(ctx, alice, LendInput{DueDate: due, Items: []int64{a, b}}, usable)
		return err
	}())
	if len(e.Recent) != 0 {
		t.Fatalf("古い伝票を案内した: %+v", e)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips"); n != 3 {
		t.Fatalf("伝票の数 %d", n)
	}
}

// 返却は明細ごとにでき、全部返すと閉じる。二度目は記録済み、古い版は競合、他の伝票の明細は返却されない。
// 不変条件: LENDING-INV-4、LENDING-INV-6、LENDING-INV-7、LENDING-INV-14
func TestReturn(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, other := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	id := lend(t, s, alice, 0, a, b)
	bobs := lend(t, s, bob, 0, other)
	if err := s.Return(ctx, bob, id, 1, []int64{a}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他人の伝票: %v", err)
	}
	if err := s.Return(ctx, alice, bobs, 1, []int64{other}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他人の伝票の番号: %v", err)
	}
	var input InputError
	if err := s.Return(ctx, alice, id, 1, []int64{a, other}); !errors.As(err, &input) {
		t.Fatalf("他の伝票の備品を混ぜた: %v", err)
	}
	if err := s.Return(ctx, alice, id, 1, nil); !errors.As(err, &input) {
		t.Fatalf("0件: %v", err)
	}
	if err := s.Return(ctx, alice, id, 1, []int64{a, a}); err != nil {
		t.Fatalf("同じ備品を2回送った: %v", err)
	}
	if err := s.Return(ctx, alice, id, 1, []int64{a}); !errors.Is(err, ErrDone) {
		t.Fatalf("二度目: %v", err)
	}
	if err := s.Return(ctx, alice, id, 2, []int64{a, b}); !errors.As(err, &input) {
		t.Fatalf("今の版で返却済みを混ぜた: %v", err)
	}
	if err := s.Return(ctx, alice, id, 1, []int64{b}); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if err := s.Return(ctx, staff, id, 2, []int64{b}); err != nil {
		t.Fatal(err)
	}
	sl, _ := s.Slip(ctx, alice, id)
	if sl.State != stateClosed || sl.ClosedAt.IsZero() || sl.Revision != 3 {
		t.Fatalf("閉じない: %+v", sl)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE slip_id = ? AND released_at IS NULL", bobs); n != 1 {
		t.Fatal("他の伝票の明細が変わった")
	}
}

// 取消は、読める伝票で、担当者か「自分が借りて自分が記録した」人だけができる。返却があればできない。
// 不変条件: LENDING-INV-5、LENDING-INV-6、LENDING-INV-7
func TestCancel(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a, b, c := addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003")
	byStaff := lend(t, s, staff, alice.ID, a)
	if err := s.Cancel(ctx, alice, byStaff, 1); !errors.Is(err, ErrForbidden) {
		t.Fatalf("担当者が記録した伝票: %v", err)
	}
	demoted := Actor{ID: staff.ID}
	if err := s.Cancel(ctx, demoted, byStaff, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ロールを下げた後: %v", err)
	}
	own := lend(t, s, alice, 0, b, c)
	if err := s.Return(ctx, alice, own, 1, []int64{b}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, alice, own, 2); !errors.Is(err, ErrReturned) {
		t.Fatalf("返却がある: %v", err)
	}
	if err := s.Cancel(ctx, staff, byStaff, 9); !errors.Is(err, ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if err := s.Cancel(ctx, staff, byStaff, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, staff, byStaff, 1); !errors.Is(err, ErrDone) {
		t.Fatalf("二度目: %v", err)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_lines WHERE item_id = ? AND release_kind = 'canceled'", a); n != 1 {
		t.Fatal("明細が取消にならない")
	}
	lend(t, s, bob, 0, a) // 取り消した備品は貸し出せる
}

// 解放した明細と閉じた伝票は、DBでも書き換えられない。値の組み合わせもDBで絞る。
// 不変条件: LENDING-INV-14
func TestFrozenRows(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	a := addItem(t, s, "A-001")
	id := lend(t, s, alice, 0, a)
	if err := s.Return(ctx, alice, id, 1, []int64{a}); err != nil {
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
	for _, q := range []string{
		"INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'lost', 1)",
		"INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at, closed_at) VALUES (1, 1, '2099-01-01', 'open', 1, 1)",
		"INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'closed', 1)",
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("入った: %s", q)
		}
	}
	open := lend(t, s, alice, 0, addItem(t, s, "A-002"))
	if _, err := db.Exec("UPDATE lending_lines SET released_at = 1 WHERE slip_id = ?", open); err == nil {
		t.Error("解放の日時だけが入った")
	}
	canceled := lend(t, s, alice, 0, addItem(t, s, "A-003"))
	if err := s.Cancel(ctx, alice, canceled, 1); err != nil {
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

// 保持の期間を過ぎた返却済み（1年）・取消（30日）の伝票だけを明細ごと消す。貸出中は消さない。
// 不変条件: LENDING-INV-10
func TestPurge(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	items := []int64{addItem(t, s, "A-001"), addItem(t, s, "A-002"), addItem(t, s, "A-003"), addItem(t, s, "A-004")}
	closed := lend(t, s, alice, 0, items[0])
	canceled := lend(t, s, alice, 0, items[1])
	open := lend(t, s, alice, 0, items[2])
	if err := s.Return(ctx, alice, closed, 1, []int64{items[0]}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, alice, canceled, 1); err != nil {
		t.Fatal(err)
	}
	at := func(d time.Duration) *Store { return NewStore(db, func() time.Time { return base.Add(d) }) }
	if err := at(31 * 24 * time.Hour).Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM lending_slips"); n != 2 {
		t.Fatalf("31日後: %d", n)
	}
	if err := at(400 * 24 * time.Hour).Purge(ctx); err != nil {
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
	lend(t, s, alice, 0, a)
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

// 一覧と履歴は、一般ユーザーには自分が借りる人の伝票だけを返す。
// 不変条件: LENDING-INV-7、LENDING-INV-8
func TestReadScope(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	a, b := addItem(t, s, "A-001"), addItem(t, s, "A-002")
	mine := lend(t, s, alice, 0, a)
	lend(t, s, staff, bob.ID, b)
	rows, err := s.Slips(ctx, alice, SlipFilter{}, first)
	if err != nil || len(rows) != 1 || rows[0].ID != mine {
		t.Fatalf("一般ユーザーの一覧: %+v %v", rows, err)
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
	if c, _ := s.Candidates(ctx, ""); len(c) != 0 {
		t.Fatalf("貸出中が候補に出た: %+v", c)
	}
}

// 伝票と明細の食い違いを件数で見つける。
// 不変条件: LENDING-INV-15
func TestInconsistent(t *testing.T) {
	ctx := context.Background()
	s, db := newStore(t)
	if _, err := db.Exec("INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at) VALUES (1, 1, '2099-01-01', 'open', 1)"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Inconsistent(ctx); err != nil || n != 1 {
		t.Fatalf("明細の無い open: %d %v", n, err)
	}
	// 閉じた・取り消した伝票に、解放していない明細がある
	for _, state := range []string{stateClosed, stateCanceled} {
		res, err := db.Exec("INSERT INTO lending_slips (borrower_account, recorded_by, due_date, state, created_at, closed_at) VALUES (1, 1, '2099-01-01', ?, 1, 1)", state)
		if err != nil {
			t.Fatal(err)
		}
		slip, _ := res.LastInsertId()
		if _, err := db.Exec("INSERT INTO lending_lines (slip_id, item_id) VALUES (?, ?)", slip, addItem(t, s, "X-"+state)); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.Inconsistent(ctx); err != nil || n != 3 {
		t.Fatalf("解放していない明細のある閉じた伝票: %d %v", n, err)
	}
	// 食い違いの無い伝票は数えない
	lend(t, s, alice, 0, addItem(t, s, "A-001"))
	if n, _ := s.Inconsistent(ctx); n != 3 {
		t.Fatalf("正しい伝票を数えた: %d", n)
	}
}
