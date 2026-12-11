package lending

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
	"minimal-web-kit/internal/web/page"
)

var pageNames = []string{
	"slips.html", "slip_form.html", "slip.html", "slip_cancel.html",
	"items.html", "item.html", "item_form.html", "item_delete.html",
}

const (
	pageSize    = 30
	maxPage     = 1000
	root        = "/admin/lending"
	itemsRoot   = "/admin/lending-items"
	defaultRows = 3
)

var messages = notice.Messages{
	"lent": "貸出を記録しました。", "returned": "返却を記録しました。", "canceled": "貸出を取り消しました。",
	"return_done": "返却は記録済みです。", "cancel_done": "取消は記録済みです。", "conflict": conflictMessage,
	"item_added": "備品を追加しました。", "item_saved": "備品の変更を保存しました。", "item_deleted": "備品を削除しました。",
}

var fieldErrors = form.FieldErrors{
	"name":         "名前は1〜100文字で、改行を含めずに入力してください。",
	"asset_number": "管理番号は1〜50文字で、改行を含めずに入力してください。",
	"asset_taken":  "同じ管理番号の備品があります。別の管理番号にしてください。",
	"asset_locked": "貸出の記録がある備品の管理番号は変えられません。",
	"memo":         "メモは500文字以内で入力してください。",
	"due":          "返却の予定日を、今日以降の日付で入力してください。",
	"borrower":     "借りる人を選び直してください。停止中・削除済みのアカウントは選べません。",
	"lines":        "備品を1〜20件選んでください。",
	"items":        "返却する備品を選んでください。",
}

const (
	conflictMessage    = "画面を開いた後に内容が変わりました。今の内容を確かめてから、もう一度操作してください。"
	unavailableMessage = "貸し出せない備品です。"
	duplicateMessage   = "同じ備品をほかの行でも選んでいます。"
	busyMessage        = "ほかの書き込みと重なりました。少し待ってから、もう一度「貸し出す」を押してください。"
)

// RegisterIsolatedRoutes は経路を登録します。経路は文字列のリテラルで書きます。
// 全ての経路にログインが要り、変更はPOSTだけで行います。備品の追加・編集はサイト管理者以上、削除はシステム管理者だけの経路にします。
// 伝票と備品の根を分けるのは、/admin/lending/{id}/cancel と /admin/lending/items/{id} が衝突するためです。
// 不変条件: LENDING-INV-1、LENDING-INV-17
func (f *Feature) RegisterIsolatedRoutes(mux *web.IsolatedMux) {
	if f.admin == nil {
		return
	}
	page, submit := f.admin.AccountPage, f.admin.AccountForm
	mux.HandleFunc("GET /admin/lending", page(f.handleList))
	mux.HandleFunc("GET /admin/lending/new", page(f.handleNew))
	mux.HandleFunc("GET /lending/static/lending-solid.js", f.handleSolidScript) // 試作 E3
	mux.HandleFunc("POST /admin/lending/new", submit(f.handleLend))
	mux.HandleFunc("GET /admin/lending/{id}", page(f.handleShow))
	mux.HandleFunc("POST /admin/lending/{id}/return", submit(f.handleReturn))
	mux.HandleFunc("GET /admin/lending/{id}/cancel", page(f.handleCancelPage))
	mux.HandleFunc("POST /admin/lending/{id}/cancel", submit(f.handleCancel))
	mux.HandleFunc("GET /admin/lending-items", page(f.handleItems))
	mux.HandleFunc("POST /admin/lending-items", f.admin.Form(f.handleAddItem))
	mux.HandleFunc("GET /admin/lending-items/{id}", page(f.handleItem))
	mux.HandleFunc("GET /admin/lending-items/{id}/edit", f.admin.Page(f.handleEditItem))
	mux.HandleFunc("POST /admin/lending-items/{id}/edit", f.admin.Form(f.handleSaveItem))
	mux.HandleFunc("GET /admin/lending-items/{id}/delete", f.admin.AdminPage(f.handleDeleteItemPage))
	mux.HandleFunc("POST /admin/lending-items/{id}/delete", f.admin.AdminForm(f.handleDeleteItem))
}

func actor(s features.AdminSession) Actor {
	return Actor{ID: s.AccountID(), Staff: s.Role().CanManageSite(), Admin: s.IsAdmin()}
}

func (f *Feature) render(w http.ResponseWriter, status int, name string, data map[string]any) {
	var buf bytes.Buffer
	if err := f.pages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		f.logger.Error("lending render failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if name == "slip_form.html" {
		// 試作 E3: 貸出の記録の画面の応答だけ、自サイトのJS（lending-solid.js）を許す
		web.AllowScripts(w)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// failed はエラーの応答を書きます。備品の名前・メモ、呼び名、検索の語はログに出しません。不変条件: LENDING-INV-11
func (f *Feature) failed(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, ErrForbidden):
		http.Error(w, "Forbidden", http.StatusForbidden)
	case errors.Is(err, ErrConflict):
		http.Error(w, conflictMessage, http.StatusConflict)
	case store.Busy(err):
		web.WriteBusy(w)
	default:
		f.logger.Error("lending failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
	return true
}

func slipPath(id int64) string { return root + "/" + strconv.FormatInt(id, 10) }
func itemPath(id int64) string { return itemsRoot + "/" + strconv.FormatInt(id, 10) }

// people はアカウントの呼び名と状態の引き当てです。
type people struct {
	all  []features.DirectoryAccount
	byID map[int64]features.DirectoryAccount
	self int64
	// staff でなければ、自分以外の呼び名は出さない（呼び名を引くのは担当者の画面だけ）
	staff bool
}

func (f *Feature) people(ctx context.Context, a Actor) (people, error) {
	all, err := f.directory.Accounts(ctx)
	if err != nil {
		return people{}, err
	}
	p := people{all: all, byID: map[int64]features.DirectoryAccount{}, self: a.ID, staff: a.Staff}
	for _, acc := range all {
		p.byID[acc.ID] = acc
	}
	return p, nil
}

// Name は表示する呼び名です。担当者でない人には、自分以外の呼び名を出しません。不変条件: LENDING-INV-8
func (p people) Name(id int64) string {
	if id == p.self {
		return "自分"
	}
	if !p.staff {
		return "担当者"
	}
	acc, ok := p.byID[id]
	switch {
	case !ok:
		return "削除済みのアカウント"
	case acc.Disabled:
		return acc.Name + "（停止中）"
	}
	return acc.Name
}

func (p people) activeIDs() []int64 {
	out := []int64{}
	for _, acc := range p.all {
		if !acc.Disabled {
			out = append(out, acc.ID)
		}
	}
	return out
}

// usable は、借りる人が有効なアカウントかを、その時点のアカウントの一覧で確かめます。
func (f *Feature) usable(ctx context.Context) func(id int64) (bool, error) {
	return func(id int64) (bool, error) {
		all, err := f.directory.Accounts(ctx)
		if err != nil {
			return false, err
		}
		for _, acc := range all {
			if acc.ID == id {
				return !acc.Disabled, nil
			}
		}
		return false, nil
	}
}

// ---- 伝票の一覧 ----

func (f *Feature) handleList(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	a := actor(s)
	p, ok := page.Parse(r, pageSize, maxPage)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	filter := SlipFilter{State: q.Get("state"), Overdue: q.Get("overdue") == "1", Unusable: a.Staff && q.Get("unusable") == "1"}
	switch filter.State {
	case "", stateOpen, stateClosed, stateCanceled:
	default:
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	ppl, err := f.people(r.Context(), a)
	if f.failed(w, r, err) {
		return
	}
	filter.Active = ppl.activeIDs()
	rows, err := f.store.Slips(r.Context(), a, filter, p)
	if f.failed(w, r, err) {
		return
	}
	rows = page.Trim(&p, rows)
	p.Base, p.Label, p.PrevText, p.NextText = root, "貸出の一覧のページ送り", "新しい貸出", "過去の貸出"
	for _, param := range []page.Param{{Name: "state", Value: filter.State}, {Name: "overdue", Value: flag(filter.Overdue)}, {Name: "unusable", Value: flag(filter.Unusable)}} {
		if param.Value != "" {
			p.Params = append(p.Params, param)
		}
	}
	data := s.PageData("備品の貸出", root)
	data["Rows"] = rows
	data["Page"] = p
	data["People"] = ppl
	data["Today"] = f.store.Today()
	data["Notice"] = messages.From(r)
	data["Staff"] = a.Staff
	state := form.Field{ID: "lending-state", Name: "state", Label: "状態", Optional: true, Options: []form.Option{
		{Value: "", Label: "全て"}, {Value: stateOpen, Label: "貸出中"}, {Value: stateClosed, Label: "返却済み"}, {Value: stateCanceled, Label: "取消"},
	}}
	for i := range state.Options {
		state.Options[i].Selected = state.Options[i].Value == filter.State
	}
	data["Search"] = []form.Field{state}
	checks := []form.Field{{ID: "lending-overdue", Name: "overdue", Label: "返却の予定日を過ぎたものだけ", Type: "checkbox", Checked: filter.Overdue}}
	if a.Staff {
		checks = append(checks, form.Field{ID: "lending-unusable", Name: "unusable", Label: "借りる人が停止中・削除済みのものだけ", Type: "checkbox", Checked: filter.Unusable})
	}
	data["Checks"] = checks
	data["Filtered"] = filter.State != "" || filter.Overdue || filter.Unusable
	f.render(w, http.StatusOK, "slips.html", data)
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return ""
}

// ---- 貸出の作成 ----

// lendForm は作成の画面の入力と誤りです。
type lendForm struct {
	In       LendInput
	Query    string
	Err      *LendError
	Focus    int   // 0でなければ、この行（1から）の欄に autofocus を付ける
	Recorded int64 // 二重送信の案内の伝票
}

type lineRow struct {
	N      int
	Field  form.Field
	Recent int64
}

func (f *Feature) handleNew(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.renderLend(w, r, s, lendForm{In: LendInput{Items: make([]int64, defaultRows)}}, http.StatusOK)
}

// handleLend は、作成の画面の3つのボタン（貸し出す・行を足す・絞り込む）を受けます。
// 「行を足す」「絞り込む」は保存も検査もせず、入力を残して200で描き直します。
func (f *Feature) handleLend(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	a := actor(s)
	in, ok := readLend(r)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	query := strings.TrimSpace(r.PostForm.Get("q"))
	if len([]rune(query)) > maxQueryRunes {
		query = string([]rune(query)[:maxQueryRunes])
	}
	v := lendForm{In: in, Query: query}
	switch r.PostForm.Get("action") {
	case "add":
		if len(in.Items) < maxLines {
			v.In.Items = append(v.In.Items, 0)
			v.Focus = len(v.In.Items)
		}
		f.renderLend(w, r, s, v, http.StatusOK)
		return
	case "filter":
		f.renderLend(w, r, s, v, http.StatusOK)
		return
	}
	id, err := f.store.Lend(r.Context(), a, in, f.usable(r.Context()))
	var lerr *LendError
	var recorded *RecordedError
	if solidClient(r) {
		// 試作 E3: Solid の画面の送信には JSON で答える。それ以外の失敗（403・409・500）は今の応答のまま
		switch {
		case errors.As(err, &recorded):
			writeLendReply(w, http.StatusOK, lendReply{Recorded: recorded.SlipID})
			return
		case errors.As(err, &lerr):
			writeLendReply(w, http.StatusBadRequest, lendErrorReply(lerr))
			return
		case store.Busy(err):
			w.Header().Set("Retry-After", "1")
			writeLendReply(w, http.StatusServiceUnavailable, lendReply{Error: busyMessage})
			return
		case err == nil:
			writeLendReply(w, http.StatusOK, lentReply(id))
			return
		}
	}
	switch {
	case errors.As(err, &recorded):
		v.Recorded = recorded.SlipID
		f.renderLend(w, r, s, v, http.StatusOK)
		return
	case errors.As(err, &lerr):
		v.Err = lerr
		f.renderLend(w, r, s, v, http.StatusBadRequest)
		return
	case store.Busy(err):
		w.Header().Set("Retry-After", "1")
		v.Err = &LendError{Field: "busy"}
		f.renderLend(w, r, s, v, http.StatusServiceUnavailable)
		return
	}
	if f.failed(w, r, err) {
		return
	}
	notice.Redirect(w, r, slipPath(id), "lent")
}

// readLend は送られた入力を読みます。行は「item」の繰り返しで、空は選んでいない行です。
func readLend(r *http.Request) (LendInput, bool) {
	in := LendInput{DueDate: r.PostForm.Get("due_date")}
	if raw := r.PostForm.Get("borrower"); raw != "" {
		id, ok := form.ID(raw)
		if !ok {
			return in, false
		}
		in.Borrower = id
	}
	values := r.PostForm["item"]
	if len(values) > maxLines {
		return in, false
	}
	for _, raw := range values {
		if raw == "" {
			in.Items = append(in.Items, 0)
			continue
		}
		id, ok := form.ID(raw)
		if !ok {
			return in, false
		}
		in.Items = append(in.Items, id)
	}
	if len(in.Items) == 0 {
		in.Items = make([]int64, defaultRows)
	}
	return in, true
}

func (f *Feature) renderLend(w http.ResponseWriter, r *http.Request, s features.AdminSession, v lendForm, status int) {
	ctx := r.Context()
	a := actor(s)
	candidates, err := f.store.Candidates(ctx, v.Query)
	if f.failed(w, r, err) {
		return
	}
	e := v.Err
	if e == nil {
		e = &LendError{}
	}
	var rows []lineRow
	for i, chosen := range v.In.Items {
		n := i + 1
		fld := form.Field{ID: fmt.Sprintf("line-%d-item", n), Name: "item", Label: fmt.Sprintf("%d行目の備品", n), LabelHidden: true, Autofocus: n == v.Focus}
		fld.Options = append(fld.Options, form.Option{Value: "", Label: "選ばない", Selected: chosen == 0})
		found := false
		for _, it := range candidates {
			if it.ID == chosen {
				found = true
			}
			fld.Options = append(fld.Options, form.Option{Value: strconv.FormatInt(it.ID, 10), Label: it.Label(), Selected: it.ID == chosen})
		}
		if chosen != 0 && !found {
			// 選んだ後に貸出中・使わない印になった備品も、選んだまま残す（誤りの行として示す）
			label := "選び直してください"
			if it, err := f.store.Item(ctx, chosen); err == nil {
				label = it.Label()
			}
			fld.Options = append(fld.Options, form.Option{Value: strconv.FormatInt(chosen, 10), Label: label, Selected: true})
		}
		switch e.Rows[i] {
		case rowUnavailable:
			fld.Error = unavailableMessage
		case rowDuplicate:
			fld.Error = duplicateMessage
		}
		if n == 1 && e.Field == "lines" {
			fld.Error = fieldErrors["lines"]
		}
		rows = append(rows, lineRow{N: n, Field: fld, Recent: e.Recent[i]})
	}
	data := s.PageData("貸出の記録", root)
	data["Lines"] = rows
	data["CanAdd"] = len(v.In.Items) < maxLines
	data["AddAction"] = fmt.Sprintf("%s/new#line-%d-item", root, len(v.In.Items)+1)
	data["Recorded"] = v.Recorded
	data["SolidScriptURL"] = solidScriptURL // 試作 E3
	if e.Field == "busy" {
		data["Error"] = busyMessage
	}
	due := v.In.DueDate
	data["Due"] = form.Field{ID: "lending-due", Name: "due_date", Label: "返却の予定日", Type: "date", Required: true, Value: due, Hint: "今日以降の日付。", Error: fieldErrors.For(e.Field, "due")}
	data["Query"] = form.Field{ID: "lending-q", Name: "q", Label: "備品を絞り込む語", Optional: true, Value: v.Query, MaxLength: maxQueryRunes, Hint: "名前か管理番号の一部。「絞り込む」で、各行の候補を絞ります。入力した内容は残ります。"}
	if a.Staff {
		ppl, err := f.people(ctx, a)
		if f.failed(w, r, err) {
			return
		}
		borrower := v.In.Borrower
		if borrower == 0 {
			borrower = a.ID
		}
		bf := form.Field{ID: "lending-borrower", Name: "borrower", Label: "借りる人", Required: true, Error: fieldErrors.For(e.Field, "borrower")}
		for _, acc := range ppl.all {
			if acc.Disabled && acc.ID != borrower {
				continue
			}
			label := acc.Name
			if acc.ID == a.ID {
				label += "（自分）"
			}
			bf.Options = append(bf.Options, form.Option{Value: strconv.FormatInt(acc.ID, 10), Label: label, Selected: acc.ID == borrower})
		}
		data["Borrower"] = bf
	}
	f.render(w, status, "slip_form.html", data)
}

// ---- 伝票の詳細・返却・取消 ----

func (f *Feature) slipFor(w http.ResponseWriter, r *http.Request, s features.AdminSession) (Slip, people, bool) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return Slip{}, people{}, false
	}
	a := actor(s)
	sl, err := f.store.Slip(r.Context(), a, id)
	if f.failed(w, r, err) {
		return Slip{}, people{}, false
	}
	ppl, err := f.people(r.Context(), a)
	if f.failed(w, r, err) {
		return Slip{}, people{}, false
	}
	return sl, ppl, true
}

func (f *Feature) handleShow(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	sl, ppl, ok := f.slipFor(w, r, s)
	if !ok {
		return
	}
	f.renderSlip(w, r, s, sl, ppl, "", http.StatusOK)
}

func (f *Feature) renderSlip(w http.ResponseWriter, r *http.Request, s features.AdminSession, sl Slip, ppl people, errMsg string, status int) {
	a := actor(s)
	var options []form.Option
	for _, l := range sl.Lines {
		if !l.Released() {
			options = append(options, form.Option{Value: strconv.FormatInt(l.ItemID, 10), Label: l.ItemName + "（" + l.AssetNumber + "）"})
		}
	}
	data := s.PageData(fmt.Sprintf("貸出 %d", sl.ID), root)
	data["Slip"] = sl
	data["People"] = ppl
	data["Today"] = f.store.Today()
	data["Notice"] = messages.From(r)
	data["Error"] = errMsg
	data["Staff"] = a.Staff
	data["Return"] = form.Choices{ID: "lending-return", Name: "item", Legend: "返却する備品", Multiple: true, Options: options, Hint: "返却された備品を選んでください。"}
	data["CanCancel"] = sl.Open() && !hasReturned(sl) && CanCancel(a, sl)
	f.render(w, status, "slip.html", data)
}

func readRevision(r *http.Request) (int64, bool) {
	return form.ID(r.PostForm.Get("revision"))
}

func (f *Feature) handleReturn(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	revision, ok := readRevision(r)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	var items []int64
	for _, raw := range r.PostForm["item"] {
		item, ok := form.ID(raw)
		if !ok || len(items) >= maxLines {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		items = append(items, item)
	}
	err := f.store.Return(r.Context(), actor(s), id, revision, items)
	switch {
	case err == nil:
		notice.Redirect(w, r, slipPath(id), "returned")
		return
	case errors.Is(err, ErrDone):
		notice.Redirect(w, r, slipPath(id), "return_done")
		return
	}
	var input InputError
	if errors.As(err, &input) || errors.Is(err, ErrConflict) {
		sl, ppl, ok := f.slipFor(w, r, s)
		if !ok {
			return
		}
		if errors.As(err, &input) {
			f.renderSlip(w, r, s, sl, ppl, fieldErrors[input.Field], http.StatusBadRequest)
		} else {
			f.renderSlip(w, r, s, sl, ppl, conflictMessage, http.StatusConflict)
		}
		return
	}
	f.failed(w, r, err)
}

func (f *Feature) handleCancelPage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	sl, ppl, ok := f.slipFor(w, r, s)
	if !ok {
		return
	}
	if !sl.Open() || hasReturned(sl) {
		// 取り消せない伝票では確認の画面を出さず、詳細へ戻す（取消の操作は詳細に出ない）
		http.Redirect(w, r, slipPath(sl.ID), http.StatusSeeOther)
		return
	}
	f.renderCancel(w, r, s, sl, ppl, "", http.StatusOK)
}

func (f *Feature) renderCancel(w http.ResponseWriter, r *http.Request, s features.AdminSession, sl Slip, ppl people, errMsg string, status int) {
	if !CanCancel(actor(s), sl) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	data := s.PageData("貸出の取消の確認", root)
	data["Slip"] = sl
	data["People"] = ppl
	data["Error"] = errMsg
	data["Confirm"] = form.Confirm{
		Action: slipPath(sl.ID) + "/cancel", Back: slipPath(sl.ID), CSRFToken: s.CSRFToken(),
		Submit: "取り消す", BackText: "取り消さずに戻る", Primary: true, Hidden: []form.Hidden{{Name: "revision", Value: strconv.FormatInt(sl.Revision, 10)}},
	}
	f.render(w, status, "slip_cancel.html", data)
}

func (f *Feature) handleCancel(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	revision, ok := readRevision(r)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	err := f.store.Cancel(r.Context(), actor(s), id, revision)
	switch {
	case err == nil:
		notice.Redirect(w, r, slipPath(id), "canceled")
		return
	case errors.Is(err, ErrDone):
		notice.Redirect(w, r, slipPath(id), "cancel_done")
		return
	case errors.Is(err, ErrConflict), errors.Is(err, ErrReturned):
		sl, ppl, ok := f.slipFor(w, r, s)
		if !ok {
			return
		}
		msg := conflictMessage
		if errors.Is(err, ErrReturned) {
			msg = "返却した備品がある貸出は取り消せません。"
		}
		f.renderSlip(w, r, s, sl, ppl, msg, http.StatusConflict)
		return
	}
	f.failed(w, r, err)
}

// ---- 備品 ----

func (f *Feature) handleItems(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.renderItems(w, r, s, itemForm{}, http.StatusOK)
}

type itemForm struct {
	In       ItemInput
	Invalid  string
	Conflict bool
}

func (v itemForm) err(names ...string) string { return fieldErrors.For(v.Invalid, names...) }

func (v itemForm) fields() []form.Field {
	return []form.Field{
		{ID: "item-name", Name: "name", Label: "名前", Value: v.In.Name, Required: true, MaxLength: maxNameRunes, Error: v.err("name"), Hint: "1〜100文字、改行なし。全員に見えます。"},
		{ID: "item-asset-number", Name: "asset_number", Label: "管理番号", Value: v.In.AssetNumber, Required: true, MaxLength: maxAssetRunes, Error: v.err("asset_number", "asset_taken", "asset_locked"), Hint: "現物に貼る番号。重複できません。貸出の記録がある間は変えられません。"},
		{ID: "item-memo", Name: "memo", Label: "メモ", Value: v.In.Memo, Optional: true, Rows: 3, MaxLength: maxMemoRunes, Error: v.err("memo"), Hint: "保管場所など。500文字以内。全員に見えます。個人の情報は書かないでください。"},
		{ID: "item-retired", Name: "retired", Label: "使わない（新しい貸出に出さない）", Type: "checkbox", Checked: v.In.Retired},
	}
}

func (f *Feature) renderItems(w http.ResponseWriter, r *http.Request, s features.AdminSession, v itemForm, status int) {
	a := actor(s)
	p, ok := page.Parse(r, pageSize, maxPage)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(query)) > maxQueryRunes {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	items, err := f.store.Items(r.Context(), query, p)
	if f.failed(w, r, err) {
		return
	}
	items = page.Trim(&p, items)
	p.Base, p.Label, p.PrevText, p.NextText = itemsRoot, "備品の一覧のページ送り", "前の備品", "次の備品"
	if query != "" {
		p.Params = append(p.Params, page.Param{Name: "q", Value: query})
	}
	data := s.PageData("備品の一覧", itemsRoot)
	data["Items"] = items
	data["Page"] = p
	data["Notice"] = messages.From(r)
	data["Staff"] = a.Staff
	data["Search"] = form.Field{ID: "items-q", Name: "q", Label: "検索", Optional: true, Value: query, MaxLength: maxQueryRunes, Hint: "名前か管理番号の一部。"}
	data["Filtered"] = query != ""
	if a.Staff {
		data["Fields"] = v.fields()
		if status == http.StatusBadRequest && v.Invalid == "" {
			data["Error"] = "入力を確認してください。"
		}
	}
	f.render(w, status, "items.html", data)
}

func readItem(r *http.Request) ItemInput {
	return ItemInput{Name: r.PostForm.Get("name"), AssetNumber: r.PostForm.Get("asset_number"), Memo: r.PostForm.Get("memo"), Retired: r.PostForm.Get("retired") == "1"}
}

func (f *Feature) handleAddItem(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	in := readItem(r)
	_, err := f.store.AddItem(r.Context(), actor(s), in)
	var input InputError
	if errors.As(err, &input) {
		f.renderItems(w, r, s, itemForm{In: in, Invalid: input.Field}, http.StatusBadRequest)
		return
	}
	if f.failed(w, r, err) {
		return
	}
	notice.Redirect(w, r, itemsRoot, "item_added")
}

func (f *Feature) itemFor(w http.ResponseWriter, r *http.Request) (Item, bool) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return Item{}, false
	}
	it, err := f.store.Item(r.Context(), id)
	if f.failed(w, r, err) {
		return Item{}, false
	}
	return it, true
}

func (f *Feature) handleItem(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	it, ok := f.itemFor(w, r)
	if !ok {
		return
	}
	a := actor(s)
	history, err := f.store.History(r.Context(), a, it.ID)
	if f.failed(w, r, err) {
		return
	}
	ppl, err := f.people(r.Context(), a)
	if f.failed(w, r, err) {
		return
	}
	data := s.PageData("備品: "+it.Name, itemsRoot)
	data["Item"] = it
	data["History"] = history
	data["People"] = ppl
	data["Notice"] = messages.From(r)
	data["Staff"] = a.Staff
	data["Admin"] = a.Admin
	f.render(w, http.StatusOK, "item.html", data)
}

func (f *Feature) handleEditItem(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	it, ok := f.itemFor(w, r)
	if !ok {
		return
	}
	f.renderItemForm(w, s, it, itemForm{In: ItemInput{Name: it.Name, AssetNumber: it.AssetNumber, Memo: it.Memo, Retired: it.Retired}}, http.StatusOK)
}

func (f *Feature) renderItemForm(w http.ResponseWriter, s features.AdminSession, it Item, v itemForm, status int) {
	data := s.PageData("備品の編集", itemsRoot)
	data["Item"] = it
	data["Fields"] = v.fields()
	if status == http.StatusBadRequest && v.Invalid == "" {
		data["Error"] = "入力を確認してください。"
	}
	if v.Conflict {
		data["Error"] = conflictMessage
	}
	f.render(w, status, "item_form.html", data)
}

func (f *Feature) handleSaveItem(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	it, ok := f.itemFor(w, r)
	if !ok {
		return
	}
	revision, ok := readRevision(r)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	in := readItem(r)
	err := f.store.EditItem(r.Context(), actor(s), it.ID, revision, in)
	var input InputError
	switch {
	case errors.As(err, &input):
		f.renderItemForm(w, s, it, itemForm{In: in, Invalid: input.Field}, http.StatusBadRequest)
		return
	case errors.Is(err, ErrConflict):
		f.renderItemForm(w, s, it, itemForm{In: in, Conflict: true}, http.StatusConflict)
		return
	}
	if f.failed(w, r, err) {
		return
	}
	notice.Redirect(w, r, itemPath(it.ID), "item_saved")
}

func (f *Feature) handleDeleteItemPage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	it, ok := f.itemFor(w, r)
	if !ok {
		return
	}
	f.renderDeleteItem(w, s, it, "", http.StatusOK)
}

func (f *Feature) renderDeleteItem(w http.ResponseWriter, s features.AdminSession, it Item, errMsg string, status int) {
	data := s.PageData("備品の削除", itemsRoot)
	data["Item"] = it
	data["Error"] = errMsg
	data["Confirm"] = form.Confirm{
		Action: itemPath(it.ID) + "/delete", Back: itemPath(it.ID), CSRFToken: s.CSRFToken(),
		Hidden: []form.Hidden{{Name: "revision", Value: strconv.FormatInt(it.Revision, 10)}},
	}
	f.render(w, status, "item_delete.html", data)
}

func (f *Feature) handleDeleteItem(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	it, ok := f.itemFor(w, r)
	if !ok {
		return
	}
	revision, ok := readRevision(r)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	err := f.store.DeleteItem(r.Context(), actor(s), it.ID, revision)
	switch {
	case errors.Is(err, ErrInUse):
		f.renderDeleteItem(w, s, it, "貸出の記録がある備品は削除できません。編集の画面で「使わない」の印を付けてください。", http.StatusConflict)
		return
	case errors.Is(err, ErrConflict):
		f.renderDeleteItem(w, s, it, conflictMessage, http.StatusConflict)
		return
	}
	if f.failed(w, r, err) {
		return
	}
	notice.Redirect(w, r, itemsRoot, "item_deleted")
}
