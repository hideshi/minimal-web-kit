package test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/federatedauth"
	"minimal-web-kit/features/lending"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
)

type lendEnv struct {
	*docsEnv
	store *lending.Store
}

func newLendEnv(t *testing.T, logger *slog.Logger) *lendEnv {
	t.Helper()
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
	core, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	reg := features.NewRegistry()
	reg.Register(auth.NewFeature(logger))
	reg.Register(lending.NewFeature(logger))
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	return &lendEnv{docsEnv: &docsEnv{t: t, routes: routes, core: core}, store: lending.NewStore(core.DB(), time.Now)}
}

// named は、呼び名を決めたアカウントを作る。
func (e *lendEnv) named(role, name string) docsUser {
	e.t.Helper()
	u := e.user(role)
	if _, err := e.core.DB().Exec("UPDATE auth_accounts SET name = ? WHERE id = ?", name, u.id); err != nil {
		e.t.Fatal(err)
	}
	return u
}

func (e *lendEnv) item(asset string) int64 {
	e.t.Helper()
	id, err := e.store.AddItem(context.Background(), lending.Actor{ID: 1, Staff: true}, lending.ItemInput{Name: "備品" + asset, AssetNumber: asset})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// lend は、担当者 by が borrower に貸し出し、伝票の番号を返す。
func (e *lendEnv) lend(by, borrower docsUser, items ...int64) string {
	e.t.Helper()
	values := url.Values{"borrower": {itoa64(borrower.id)}, "due_date": {"2099-01-01"}}
	for _, it := range items {
		values.Add("item", itoa64(it))
	}
	return slipFromLocation(e.t, e.post(by, "/admin/lending/new", values).Result())
}

// age は、伝票を作った日時を d だけ前にずらす（訂正の期限の試験）。
func (e *lendEnv) age(slip string, d time.Duration) {
	e.t.Helper()
	if _, err := e.core.DB().Exec("UPDATE lending_slips SET created_at = created_at - ? WHERE id = ?", int64(d/time.Second), slip); err != nil {
		e.t.Fatal(err)
	}
}

func itoa64(id int64) string { return strconv.FormatInt(id, 10) }

func slipFromLocation(t *testing.T, w *http.Response) string {
	t.Helper()
	loc := w.Header.Get("Location")
	parts := strings.Split(strings.SplitN(loc, "?", 2)[0], "/")
	if w.StatusCode != http.StatusSeeOther || len(parts) != 4 || parts[2] != "lending" {
		t.Fatalf("伝票へ移らない: %d %s", w.StatusCode, loc)
	}
	return parts[3]
}

// noticeOf は、303 の移り先の完了メッセージの鍵を返す。
func noticeOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if w.Code != http.StatusSeeOther {
		t.Fatalf("移らない: %d\n%s", w.Code, w.Body.String())
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range u.Query() {
		return v[0]
	}
	return ""
}

// ログインしていない要求には、内容も有無も出さない。変更はPOSTだけで、CSRFトークンが要る。
// 不変条件: LENDING-INV-1、LENDING-INV-17
func TestLending_LoginRequired(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff := e.user("site_admin")
	alice := e.named("user", "秘密の呼び名")
	item := e.item("A-001")
	slip := e.lend(staff, alice, item)
	for _, path := range []string{"/admin/lending", "/admin/lending/" + slip, "/admin/lending/new", "/admin/lending/" + slip + "/edit",
		"/admin/lending/" + slip + "/cancel-lines?revision=1&item=" + itoa64(item), "/admin/lending-items", "/admin/lending-items/" + itoa64(item)} {
		w := e.get(docsUser{}, path)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/login" || strings.Contains(w.Body.String(), "秘密") {
			t.Errorf("%s: %d %s", path, w.Code, w.Header().Get("Location"))
		}
	}
	for _, op := range []string{"return", "due", "lines"} {
		if w := e.get(staff, "/admin/lending/"+slip+"/"+op); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", op, w.Code)
		}
	}
	bad := staff
	bad.csrf = "wrong"
	for _, op := range []string{"cancel", "cancel-lines", "due", "lines", "return"} {
		if w := e.post(bad, "/admin/lending/"+slip+"/"+op, url.Values{"revision": {"1"}, "item": {itoa64(item)}, "due_date": {"2099-02-01"}}); w.Code != http.StatusForbidden {
			t.Errorf("CSRFトークンの無いPOST %s: %d", op, w.Code)
		}
	}
}

// 一般ユーザー（借りる本人）は、自分の伝票を読むだけ。記録・返却・取消・訂正と、備品の追加・編集・削除の経路には入れない。
// 不変条件: LENDING-INV-13、LENDING-INV-17
// ユースケース: UC-LENDING-1, UC-LENDING-3
func TestLending_UserReadsOnly(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff := e.user("site_admin")
	alice, bob := e.user("user"), e.user("user")
	a, b := e.item("A-001"), e.item("A-002")
	slip := e.lend(staff, alice, a, b)
	page := e.get(alice, "/admin/lending/"+slip).Body.String()
	if !strings.Contains(page, "借りる人</dt><dd>自分") || !strings.Contains(page, "備品A-001") {
		t.Fatalf("自分の伝票が読めない:\n%s", page)
	}
	for _, s := range []string{"返却する", "取り消す", "/edit", "cancel-lines", `action="/admin/lending/`} {
		if strings.Contains(page, s) {
			t.Errorf("一般ユーザーの詳細に操作 %q が出た", s)
		}
	}
	list := e.get(alice, "/admin/lending").Body.String()
	if strings.Contains(list, "/admin/lending/new") || !strings.Contains(list, "/admin/lending/"+slip) {
		t.Fatalf("一般ユーザーの一覧:\n%s", list)
	}
	if w := e.get(bob, "/admin/lending/"+slip); w.Code != http.StatusNotFound {
		t.Fatalf("他人の伝票: %d", w.Code)
	}
	values := url.Values{"borrower": {itoa64(alice.id)}, "due_date": {"2099-02-01"}, "revision": {"1"}, "item": {itoa64(a)}, "name": {"x"}, "asset_number": {"x"}}
	for _, c := range []struct{ method, path string }{
		{"GET", "/admin/lending/new"}, {"POST", "/admin/lending/new"},
		{"POST", "/admin/lending/" + slip + "/return"},
		{"GET", "/admin/lending/" + slip + "/cancel"}, {"POST", "/admin/lending/" + slip + "/cancel"},
		{"GET", "/admin/lending/" + slip + "/edit"}, {"POST", "/admin/lending/" + slip + "/due"}, {"POST", "/admin/lending/" + slip + "/lines"},
		{"GET", "/admin/lending/" + slip + "/cancel-lines?revision=1&item=" + itoa64(a)}, {"POST", "/admin/lending/" + slip + "/cancel-lines"},
		{"POST", "/admin/lending-items"}, {"GET", "/admin/lending-items/" + itoa64(a) + "/edit"}, {"POST", "/admin/lending-items/" + itoa64(a) + "/edit"},
		{"GET", "/admin/lending-items/" + itoa64(a) + "/delete"}, {"POST", "/admin/lending-items/" + itoa64(a) + "/delete"},
	} {
		var code int
		if c.method == "GET" {
			code = e.get(alice, c.path).Code
		} else {
			code = e.post(alice, c.path, url.Values(cloneValues(values))).Code
		}
		if code != http.StatusForbidden {
			t.Errorf("%s %s: %d", c.method, c.path, code)
		}
	}
	sl, err := e.store.Slip(context.Background(), lending.Actor{ID: staff.id, Staff: true}, mustID(t, slip))
	if err != nil || sl.Revision != 1 || sl.DueDate != "2099-01-01" || len(sl.Lines) != 2 || sl.Lines[0].Released() || sl.Lines[1].Released() {
		t.Fatalf("断った操作で伝票が変わった: %+v %v", sl, err)
	}
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func mustID(t *testing.T, s string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// 一般ユーザーには、他人の呼び名と貸出の履歴を出さない。読めない伝票の番号は、無い番号と同じ応答。
// 備品の編集の入力に状態の欄を足しても、貸出の状態は変わらない。
// 不変条件: LENDING-INV-4、LENDING-INV-7、LENDING-INV-8
// ユースケース: UC-LENDING-2, UC-LENDING-4, UC-LENDING-6
func TestLending_StaffRecordsAndUserSeesNoOthers(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff := e.named("site_admin", "窓口の担当")
	bob := e.named("user", "借りた人の呼び名")
	alice := e.user("user")
	w := e.post(staff, "/admin/lending-items", url.Values{"name": {"プロジェクター"}, "asset_number": {"PJ-001"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("備品の追加: %d", w.Code)
	}
	items, _ := e.store.Candidates(context.Background(), "PJ")
	if len(items) != 1 {
		t.Fatalf("候補: %+v", items)
	}
	item := itoa64(items[0].ID)
	if page := e.get(staff, "/admin/lending/new").Body.String(); !strings.Contains(page, "借りた人の呼び名") {
		t.Fatal("担当者に借りる人の候補が出ない")
	}
	slip := e.lend(staff, bob, items[0].ID)
	if page := e.get(staff, "/admin/lending?overdue=&state=open").Body.String(); !strings.Contains(page, "借りた人の呼び名") {
		t.Fatal("担当者の一覧に借りる人が出ない")
	}
	if page := e.get(bob, "/admin/lending/"+slip).Body.String(); !strings.Contains(page, "記録した人</dt><dd>担当者") || strings.Contains(page, "窓口の担当") || strings.Contains(page, "取り消す") {
		t.Fatalf("借りた本人の画面:\n%s", page)
	}
	for _, path := range []string{"/admin/lending-items/" + item, "/admin/lending-items", "/admin/lending"} {
		body := e.get(alice, path).Body.String()
		if strings.Contains(body, "借りた人の呼び名") || strings.Contains(body, "窓口の担当") || strings.Contains(body, "/admin/lending/"+slip+`"`) {
			t.Errorf("%s: 他人の貸出が見えた", path)
		}
	}
	if !strings.Contains(e.get(alice, "/admin/lending-items/"+item).Body.String(), "貸出中") {
		t.Error("貸出中かが見えない")
	}
	missing, other := e.get(alice, "/admin/lending/999999"), e.get(alice, "/admin/lending/"+slip)
	if missing.Code != http.StatusNotFound || other.Code != http.StatusNotFound || missing.Body.String() != other.Body.String() {
		t.Fatalf("読めない伝票と無い伝票の応答が違う: %d %d", missing.Code, other.Code)
	}
	// 編集で状態の欄を足しても、貸出中のまま
	w = e.post(staff, "/admin/lending-items/"+item+"/edit", url.Values{"name": {"プロジェクター"}, "asset_number": {"PJ-001"}, "revision": {"1"}, "state": {"closed"}, "released_at": {"1"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("編集: %d", w.Code)
	}
	if it, _ := e.store.Item(context.Background(), items[0].ID); !it.OnLoan {
		t.Fatal("編集で貸出の状態が変わった")
	}
	// 担当者が返却して閉じる
	if key := noticeOf(t, e.post(staff, "/admin/lending/"+slip+"/return", url.Values{"revision": {"1"}, "item": {item}})); key != "returned" {
		t.Fatalf("担当者の返却: %s", key)
	}
	if key := noticeOf(t, e.post(staff, "/admin/lending/"+slip+"/return", url.Values{"revision": {"1"}, "item": {item}})); key != "return_done" {
		t.Fatalf("二度目の返却: %s", key)
	}
}

// 担当者は、借りる人を選んで記録する（既定は空で、自分は選べない）。自分が借りる人の伝票は、ほかの担当者が扱う。
// 不変条件: LENDING-INV-13、LENDING-INV-21
func TestLending_StaffCannotHandleOwnSlip(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	first, second := e.named("site_admin", "一人目の担当"), e.named("admin", "二人目の担当")
	a, b := e.item("A-001"), e.item("A-002")
	page := e.get(first, "/admin/lending/new").Body.String()
	if strings.Contains(page, "一人目の担当") || !strings.Contains(page, "二人目の担当") || !strings.Contains(page, `<option value="" selected>選んでください</option>`) {
		t.Fatalf("借りる人の欄（既定は空、自分は出さない）:\n%s", page)
	}
	for borrower, msg := range map[string]string{"": "借りる人を選んでください。", itoa64(first.id): "自分の貸出は、ほかの担当者が記録します。"} {
		w := e.post(first, "/admin/lending/new", url.Values{"borrower": {borrower}, "due_date": {"2099-01-01"}, "item": {itoa64(a)}})
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), msg) {
			t.Errorf("借りる人 %q: %d", borrower, w.Code)
		}
	}
	slip := e.lend(first, second, a, b)
	own := e.get(second, "/admin/lending/"+slip).Body.String()
	if !strings.Contains(own, "自分の貸出は、ほかの担当者が扱います。") || strings.Contains(own, "返却する") || strings.Contains(own, "/edit") {
		t.Fatalf("自分が借りる人の伝票の詳細:\n%s", own)
	}
	// 入力が誤っていても、認可を先に判定する
	for _, path := range []string{"/edit", "/edit?q=" + strings.Repeat("あ", 200), "/cancel", "/cancel-lines?revision=1&item=" + itoa64(a), "/cancel-lines?revision=x"} {
		if w := e.get(second, "/admin/lending/"+slip+path); w.Code != http.StatusForbidden {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
	for _, op := range []string{"return", "cancel", "cancel-lines", "due", "lines"} {
		if w := e.post(second, "/admin/lending/"+slip+"/"+op, url.Values{"revision": {"1"}, "item": {itoa64(a)}, "due_date": {"2099-02-01"}}); w.Code != http.StatusForbidden {
			t.Errorf("POST %s: %d", op, w.Code)
		}
	}
	// 記録した担当者は扱える
	if key := noticeOf(t, e.post(first, "/admin/lending/"+slip+"/return", url.Values{"revision": {"1"}, "item": {itoa64(a)}})); key != "returned" {
		t.Fatalf("ほかの担当者の返却: %s", key)
	}
}

// 担当者は、24時間以内なら記録の誤りの備品を取り消し、記録し忘れた備品を足せる。予定日は期限なく変えられる。
// 二度目の送信は記録済み、古い版は競合。全部を取り消すと伝票は取消で閉じる。
// 不変条件: LENDING-INV-6、LENDING-INV-20、LENDING-INV-22
// ユースケース: UC-LENDING-5, UC-LENDING-8, UC-LENDING-9
func TestLending_CorrectSlip(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff, alice := e.user("site_admin"), e.user("user")
	a, b, c := e.item("A-001"), e.item("A-002"), e.item("A-003")
	slip := e.lend(staff, alice, a, b)
	root := "/admin/lending/" + slip
	detail := e.get(staff, root).Body.String()
	if !strings.Contains(detail, "選んだ備品の記録を取り消す") || !strings.Contains(detail, root+"/edit") || !strings.Contains(detail, "貸出ごと取り消す") {
		t.Fatalf("担当者の詳細に訂正の操作が無い:\n%s", detail)
	}
	confirm := e.get(staff, root+"/cancel-lines?revision=1&item="+itoa64(a))
	if confirm.Code != http.StatusOK || !strings.Contains(confirm.Body.String(), "記録の取消の確認") || !strings.Contains(confirm.Body.String(), `name="item" value="`+itoa64(a)+`"`) {
		t.Fatalf("記録の取消の確認: %d", confirm.Code)
	}
	if w := e.get(staff, root+"/cancel-lines?revision=9&item="+itoa64(a)); w.Code != http.StatusConflict {
		t.Fatalf("古い版の確認: %d", w.Code)
	}
	if w := e.get(staff, root+"/cancel-lines?revision=1"); w.Code != http.StatusBadRequest {
		t.Fatalf("選ばない確認: %d", w.Code)
	}
	cancel := url.Values{"revision": {"1"}, "item": {itoa64(a)}}
	if key := noticeOf(t, e.post(staff, root+"/cancel-lines", cloneValues(cancel))); key != "lines_canceled" {
		t.Fatalf("記録の取消: %s", key)
	}
	if key := noticeOf(t, e.post(staff, root+"/cancel-lines", cloneValues(cancel))); key != "lines_cancel_done" {
		t.Fatalf("二度目の記録の取消: %s", key)
	}
	if !strings.Contains(e.get(staff, root).Body.String(), "取消（記録の誤り）") {
		t.Fatal("明細の状態が「取消（記録の誤り）」にならない")
	}
	edit := e.get(staff, root+"/edit").Body.String()
	if !strings.Contains(edit, "備品A-003") || strings.Contains(edit, "備品A-001") || strings.Contains(edit, ">備品A-002") {
		t.Fatalf("足す備品の候補（この伝票の備品を外す）:\n%s", edit)
	}
	add := url.Values{"revision": {"2"}, "item": {itoa64(c)}}
	if key := noticeOf(t, e.post(staff, root+"/lines", cloneValues(add))); key != "line_added" {
		t.Fatalf("備品の追加: %s", key)
	}
	if key := noticeOf(t, e.post(staff, root+"/lines", cloneValues(add))); key != "line_add_done" {
		t.Fatalf("二度目の追加: %s", key)
	}
	if w := e.post(staff, root+"/lines", url.Values{"revision": {"3"}, "item": {itoa64(a)}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "この貸出に既にある備品です。") {
		t.Fatalf("取り消した備品を戻す: %d", w.Code)
	}
	if w := e.post(staff, root+"/due", url.Values{"revision": {"3"}, "due_date": {"2000-01-01"}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "2000-01-01") {
		t.Fatalf("過去の予定日: %d", w.Code)
	}
	due := url.Values{"revision": {"3"}, "due_date": {"2099-05-01"}}
	if key := noticeOf(t, e.post(staff, root+"/due", cloneValues(due))); key != "due_changed" {
		t.Fatalf("予定日の変更: %s", key)
	}
	if key := noticeOf(t, e.post(staff, root+"/due", cloneValues(due))); key != "due_done" {
		t.Fatalf("二度目の予定日の変更: %s", key)
	}
	if w := e.post(staff, root+"/due", url.Values{"revision": {"3"}, "due_date": {"2099-06-01"}}); w.Code != http.StatusConflict {
		t.Fatalf("古い版の予定日: %d", w.Code)
	}
	// 24時間を過ぎたら、取消と追加はできず、予定日は変えられる
	e.age(slip, 24*time.Hour)
	detail = e.get(staff, root).Body.String()
	if strings.Contains(detail, "選んだ備品の記録を取り消す") || strings.Contains(detail, "貸出ごと取り消す") || !strings.Contains(detail, "24時間を過ぎた") {
		t.Fatalf("24時間後の詳細:\n%s", detail)
	}
	if strings.Contains(e.get(staff, root+"/edit").Body.String(), root+"/lines") {
		t.Fatal("24時間後に追加のフォームが出た")
	}
	for _, path := range []string{"/cancel", "/cancel-lines?revision=4&item=" + itoa64(b)} {
		if w := e.get(staff, root+path); w.Code != http.StatusSeeOther || w.Header().Get("Location") != root {
			t.Fatalf("24時間後の確認 %s: %d", path, w.Code)
		}
	}
	if w := e.post(staff, root+"/cancel-lines", url.Values{"revision": {"4"}, "item": {itoa64(b)}}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "24時間を過ぎた") {
		t.Fatalf("24時間後の記録の取消: %d", w.Code)
	}
	if key := noticeOf(t, e.post(staff, root+"/due", url.Values{"revision": {"4"}, "due_date": {"2099-07-01"}})); key != "due_changed" {
		t.Fatalf("24時間後の予定日: %s", key)
	}
	// 全部を取り消すと、伝票は取消で閉じる
	other := e.lend(staff, alice, e.item("A-004"))
	sl, _ := e.store.Slip(context.Background(), lending.Actor{ID: staff.id, Staff: true}, mustID(t, other))
	if key := noticeOf(t, e.post(staff, "/admin/lending/"+other+"/cancel-lines", url.Values{"revision": {"1"}, "item": {itoa64(sl.Lines[0].ItemID)}})); key != "lines_canceled" {
		t.Fatalf("全部の記録の取消: %s", key)
	}
	if sl, _ := e.store.Slip(context.Background(), lending.Actor{ID: staff.id, Staff: true}, mustID(t, other)); sl.State != "canceled" {
		t.Fatalf("取消で閉じない: %+v", sl)
	}
}

// 二度目の「貸し出す」は案内になり、伝票は1つ。「行を足す」は保存せず入力を残す。
// 不変条件: LENDING-INV-12
func TestLending_DoubleSubmitAndAddRow(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff, alice := e.user("site_admin"), e.user("user")
	a := e.item("A-001")
	values := url.Values{"borrower": {itoa64(alice.id)}, "due_date": {"2099-01-01"}, "item": {itoa64(a)}}
	slip := slipFromLocation(t, e.post(staff, "/admin/lending/new", cloneValues(values)).Result())
	w := e.post(staff, "/admin/lending/new", cloneValues(values))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "記録済み") || !strings.Contains(w.Body.String(), "/admin/lending/"+slip) {
		t.Fatalf("二度目: %d", w.Code)
	}
	add := url.Values{"due_date": {"2000-01-01"}, "item": {"", ""}, "action": {"add"}}
	w = e.post(staff, "/admin/lending/new", add)
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Count(body, `name="item"`) != 3 || !strings.Contains(body, `id="line-3-item"`) || !strings.Contains(body, "autofocus") || !strings.Contains(body, "2000-01-01") || strings.Contains(body, "aria-invalid") {
		t.Fatalf("行を足す: %d\n%s", w.Code, body)
	}
	var n int
	if err := e.core.DB().QueryRow("SELECT COUNT(*) FROM lending_slips").Scan(&n); err != nil || n != 1 {
		t.Fatalf("伝票の数 %d %v", n, err)
	}
}

// JSを読み込むのは貸出の記録の画面だけ。その応答だけ script-src 'self'。htmx の送信の成功は 204 と HX-Redirect、
// 通常の送信は 303 のまま。誤りの応答はJSの有無で同じ。
// 不変条件: LENDING-INV-19
func TestLending_ScriptsOnlyOnRecordScreen(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff, alice := e.user("site_admin"), e.user("user")
	a, b := e.item("A-001"), e.item("A-002")
	htmx, err := web.AssetURL("js/htmx.min.js")
	if err != nil {
		t.Fatal(err)
	}
	form := e.get(staff, "/admin/lending/new")
	body := form.Body.String()
	if !strings.Contains(form.Header().Get("Content-Security-Policy"), "script-src 'self'") ||
		!strings.Contains(body, `<script src="`+htmx+`" defer></script>`) || !strings.Contains(body, `/lending/static/lending.js?v=`) || !strings.Contains(body, `hx-post="/admin/lending/new"`) {
		t.Fatalf("記録の画面がJSを読み込まない: %q", form.Header().Get("Content-Security-Policy"))
	}
	slip := e.lend(staff, alice, a)
	for _, path := range []string{"/admin/lending", "/admin/lending/" + slip, "/admin/lending/" + slip + "/cancel", "/admin/lending/" + slip + "/edit",
		"/admin/lending/" + slip + "/cancel-lines?revision=1&item=" + itoa64(a), "/admin/lending-items", "/admin/lending-items/" + itoa64(a)} {
		w := e.get(staff, path)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'none'") || strings.Contains(w.Body.String(), "<script") {
			t.Errorf("%s: %d %q", path, w.Code, w.Header().Get("Content-Security-Policy"))
		}
	}
	script := e.get(staff, "/lending/static/lending.js")
	if script.Code != http.StatusOK || !strings.HasPrefix(script.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("lending.js: %d", script.Code)
	}

	hx := func(values url.Values) *httptest.ResponseRecorder {
		values.Set("csrf_token", staff.csrf)
		req := httptest.NewRequest(http.MethodPost, "/admin/lending/new", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "null")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("HX-Request", "true")
		req.AddCookie(staff.cookie)
		w := httptest.NewRecorder()
		e.routes.ServeHTTP(w, req)
		return w
	}
	w := hx(url.Values{"borrower": {itoa64(alice.id)}, "due_date": {"2099-01-01"}, "item": {itoa64(b)}})
	if w.Code != http.StatusNoContent || !strings.HasPrefix(w.Header().Get("HX-Redirect"), "/admin/lending/") || w.Header().Get("Location") != "" {
		t.Fatalf("htmx の成功: %d %q", w.Code, w.Header().Get("HX-Redirect"))
	}
	bad := url.Values{"borrower": {itoa64(alice.id)}, "due_date": {"2000-01-01"}, "item": {itoa64(a)}}
	plain, viaHX := e.post(staff, "/admin/lending/new", cloneValues(bad)), hx(cloneValues(bad))
	if plain.Code != http.StatusBadRequest || viaHX.Code != http.StatusBadRequest || !strings.Contains(viaHX.Body.String(), `id="lending-form"`) {
		t.Fatalf("誤りの応答: %d %d", plain.Code, viaHX.Code)
	}
}

// 担当者が選んだ借りる人は、その時点のアカウントの一覧で確かめ、停止中・無いアカウントなら断る。
// 不変条件: LENDING-INV-13
func TestLending_BorrowerMustBeActive(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff, bob := e.user("site_admin"), e.user("user")
	item := itoa64(e.item("A-001"))
	if _, err := e.core.DB().Exec("UPDATE auth_accounts SET disabled_at = 1 WHERE id = ?", bob.id); err != nil {
		t.Fatal(err)
	}
	for _, borrower := range []string{itoa64(bob.id), "999999"} {
		w := e.post(staff, "/admin/lending/new", url.Values{"borrower": {borrower}, "due_date": {"2099-01-01"}, "item": {item}})
		if w.Code != http.StatusBadRequest {
			t.Errorf("借りる人 %s: %d", borrower, w.Code)
		}
	}
	var n int
	if err := e.core.DB().QueryRow("SELECT COUNT(*) FROM lending_slips").Scan(&n); err != nil || n != 0 {
		t.Fatalf("伝票ができた: %d %v", n, err)
	}
}

// 取り消せない伝票（返却がある・閉じた）の取消の確認は、確認の画面を出さず詳細へ戻す。
// 不変条件: LENDING-INV-6
func TestLending_CancelPageOnlyForCancelable(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	staff, alice := e.user("site_admin"), e.user("user")
	a, b := e.item("A-001"), e.item("A-002")
	slip := e.lend(staff, alice, a, b)
	if w := e.get(staff, "/admin/lending/"+slip+"/cancel"); w.Code != http.StatusOK {
		t.Fatalf("取り消せる伝票: %d", w.Code)
	}
	if w := e.post(staff, "/admin/lending/"+slip+"/return", url.Values{"revision": {"1"}, "item": {itoa64(a)}}); w.Code != http.StatusSeeOther {
		t.Fatalf("返却: %d", w.Code)
	}
	if w := e.get(staff, "/admin/lending/"+slip+"/cancel"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/lending/"+slip {
		t.Fatalf("返却のある伝票: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := e.post(staff, "/admin/lending/"+slip+"/cancel", url.Values{"revision": {"2"}}); w.Code != http.StatusConflict {
		t.Fatalf("返却後の取消: %d", w.Code)
	}
}

// システム管理者は、指されていない備品だけを消せる。
// 不変条件: LENDING-INV-9、LENDING-INV-17
// ユースケース: UC-LENDING-7
func TestLending_DeleteItem(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	admin, site := e.user("admin"), e.user("site_admin")
	used, free := e.item("A-001"), e.item("A-002")
	e.lend(admin, site, used)
	if w := e.post(site, "/admin/lending-items/"+itoa64(free)+"/delete", url.Values{"revision": {"1"}}); w.Code != http.StatusForbidden {
		t.Fatalf("サイト管理者の削除: %d", w.Code)
	}
	if w := e.post(admin, "/admin/lending-items/"+itoa64(used)+"/delete", url.Values{"revision": {"1"}}); w.Code != http.StatusConflict {
		t.Fatalf("指されている備品: %d", w.Code)
	}
	if w := e.post(admin, "/admin/lending-items/"+itoa64(free)+"/delete", url.Values{"revision": {"1"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("削除: %d", w.Code)
	}
}

// 貸出で保存する情報は、公開の /privacy に載せず、ログイン後の画面に出す。
// 不変条件: LENDING-INV-18
func TestLending_NoticeStaysBehindLogin(t *testing.T) {
	e := newLendEnv(t, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if strings.Contains(e.get(docsUser{}, "/privacy").Body.String(), "備品の貸出で保存する情報") {
		t.Fatal("/privacy に出た")
	}
	if !strings.Contains(e.get(e.user("user"), "/admin/data-notice").Body.String(), "備品の貸出で保存する情報") {
		t.Fatal("ログイン後の画面に出ない")
	}
}

// 呼び名を持たない認証と組み合わせると、起動を止める。
// 不変条件: LENDING-INV-1
func TestLending_RequiresAccountDirectory(t *testing.T) {
	t.Setenv("AUTH_ORIGIN", "https://app.example")
	t.Setenv("OIDC_ISSUER", "https://id.example")
	t.Setenv("OIDC_CLIENT_ID", "client")
	secret := filepath.Join(t.TempDir(), "client_secret")
	if err := os.WriteFile(secret, []byte(strings.Repeat("s", 40)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OIDC_CLIENT_SECRET_FILE", secret)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	core, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	reg := features.NewRegistry()
	reg.Register(federatedauth.NewFeature(logger))
	reg.Register(lending.NewFeature(logger))
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.BuildRoutes(core, reg, false, logger); err == nil || !strings.Contains(err.Error(), "account names") {
		t.Fatalf("federatedauth と起動した: %v", err)
	}
}

// 備品の名前・メモ、呼び名、絞り込みの語をログに出さない。
// 不変条件: LENDING-INV-11
func TestCanary_LendingDoesNotLeakInput(t *testing.T) {
	const canary = "CANARYlend7c2d"
	var logBuf bytes.Buffer
	e := newLendEnv(t, slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	staff := e.named("site_admin", canary)
	alice := e.named("user", canary+"-borrower")
	e.post(staff, "/admin/lending-items", url.Values{"name": {canary}, "asset_number": {canary}, "memo": {canary}})
	e.post(staff, "/admin/lending-items", url.Values{"name": {canary}, "asset_number": {canary}}) // 重複の誤り
	items, _ := e.store.Candidates(context.Background(), "")
	e.post(staff, "/admin/lending/new", url.Values{"q": {canary}, "action": {"filter"}, "due_date": {canary}})
	slip := e.lend(staff, alice, items[0].ID)
	e.get(staff, "/admin/lending/"+slip)
	e.get(staff, "/admin/lending/"+slip+"/edit?q="+canary)
	e.post(staff, "/admin/lending/"+slip+"/due", url.Values{"revision": {"1"}, "due_date": {canary}})
	e.get(staff, "/admin/lending-items?q="+canary)
	// 保存の失敗（500）の経路: DBのエラーの文に備品の名前が入っても、ログに出さない
	if _, err := e.core.DB().Exec(`CREATE TRIGGER canary_fail BEFORE INSERT ON lending_lines BEGIN
		SELECT RAISE(ABORT, (SELECT name FROM lending_items WHERE id = NEW.item_id)); END`); err != nil {
		t.Fatal(err)
	}
	e.post(staff, "/admin/lending-items", url.Values{"name": {canary}, "asset_number": {"C-002"}})
	items, _ = e.store.Candidates(context.Background(), "C-002")
	if w := e.post(staff, "/admin/lending/new", url.Values{"borrower": {itoa64(alice.id)}, "due_date": {"2099-01-01"}, "item": {itoa64(items[0].ID)}}); w.Code != http.StatusInternalServerError {
		t.Fatalf("失敗の経路を通らない: %d", w.Code)
	}
	if w := e.post(staff, "/admin/lending/"+slip+"/lines", url.Values{"revision": {"1"}, "item": {itoa64(items[0].ID)}}); w.Code != http.StatusInternalServerError {
		t.Fatalf("追加の失敗の経路を通らない: %d", w.Code)
	}
	if !strings.Contains(logBuf.String(), `"level":"ERROR"`) {
		t.Fatal("失敗がログに残らない")
	}
	if strings.Contains(logBuf.String(), canary) {
		t.Fatalf("canary found in logs:\n%s", logBuf.String())
	}
}
