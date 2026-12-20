package shop

// 送料の設定の管理画面のうち、受け取り方（SCR-11・SCR-12・SCR-20）と送料区分（SCR-13〜SCR-15）。
// 地域と送料の表（SCR-16〜SCR-19・SCR-21）と、設定の不足の案内は TASK-5 で足す。

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
)

// settingsMessages は、送料の設定の完了の案内です（screens.md の画面の流れ）。
var settingsMessages = notice.Messages{"saved": "保存しました。", "added": "追加しました。", "deleted": "削除しました。"}

// 送料の設定の欄の誤りの文。description_required の文は screens.md の SCR-12、ほかは実装で決めた文（verification.md の TASK-4）。
const (
	nameMessage            = "名前は1〜50文字で、改行を含めずに入れてください。"
	descriptionMessage     = "説明は500文字以内で入れてください。"
	descriptionRequiredMsg = "お渡しの時期として出すので、説明を入れてください。決め方と、いつまでに渡すかを書いてください。"
	addressMessage         = "住所の入力を選んでください。"
	countingMessage        = "数え方を選んでください。"
	flatMessage            = "定額の送料は、半角の数字で0から9,999,999までで入れてください。"
	freeMessage            = "送料無料になる商品の合計は、半角の数字で1から9,999,999までで入れてください。空なら無料にしません。"
	perBoxMessage          = "1箱に入る数は、半角の数字で1から999までで入れてください。空なら、数量によらず1箱と数えます。"
	maxPerBox              = 999
	maxDescriptionRunes    = 500
	maxSettingNameRunes    = 50
)

var countingLabels = map[Counting]string{CountPerClass: "区分ごとに1回", CountMaxClass: "いちばん高い区分の1回", CountPerItem: "1つずつ"}

// settingsAction は、記録の出来事 `shop settings changed` の action の語です（design.md の DD-9 の L-14）。
type settingsAction string

const (
	actionCreate settingsAction = "create"
	actionUpdate settingsAction = "update"
	actionDelete settingsAction = "delete"
)

// logSettings は、送料の設定を変えた操作を1行残します。値（名前・額）は残しません。
func (f *Feature) logSettings(s features.AdminSession, target string, action settingsAction) {
	f.logger.Info("shop settings changed", slog.Int64("account", s.AccountID()), slog.String("target", target), slog.String("action", string(action)))
}

// fieldErrors は、欄の名前ごとの誤りの文です。
type fieldErrors map[string]string

// parseYen は、半角の数字だけの額を読みます。空なら ok が真で0を返します（空を許すかは呼ぶ側が決める）。
func parseYen(raw string, min, max int) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

// methodForm は、受け取り方の作成・編集の画面の値です。
type methodForm struct {
	ID           int64
	New          bool
	Name         string
	Description  string
	NeedsAddress string // "1"・"0"
	Counting     string
	Flat         string
	Free         string
	Errors       fieldErrors
}

func methodFormFrom(m ShipMethod) methodForm {
	v := methodForm{ID: m.ID, Name: m.Name, Description: m.Description, NeedsAddress: "0", Counting: string(m.Counting), Errors: fieldErrors{}}
	if m.NeedsAddress {
		v.NeedsAddress = "1"
	} else {
		v.Flat = strconv.Itoa(m.FlatYen)
	}
	if m.FreeFromYen > 0 {
		v.Free = strconv.Itoa(m.FreeFromYen)
	}
	return v
}

// parseMethod は、送られた値を検査して受け取り方にします。編集では住所の要否を送られた値から取らず、保存済みの値（saved）を使います。
// 不変条件: SHOP-INV-58、SHOP-INV-61
func parseMethod(posted map[string][]string, saved *ShipMethod) (methodForm, ShipMethod, bool) {
	get := func(k string) string {
		if v := posted[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	v := methodForm{New: saved == nil, Name: get("name"), Description: get("description"), NeedsAddress: get("needs_address"), Counting: get("counting"), Flat: get("flat_yen"), Free: get("free_from_yen"), Errors: fieldErrors{}}
	var m ShipMethod
	if saved != nil {
		v.ID, m.ID = saved.ID, saved.ID
		v.NeedsAddress = "0"
		if saved.NeedsAddress {
			v.NeedsAddress = "1"
		}
	}
	var err error
	if m.Name, err = form.Line(v.Name, maxSettingNameRunes, true); err != nil {
		v.Errors["name"] = nameMessage
	}
	if m.Description, err = form.Text(v.Description, maxDescriptionRunes, false); err != nil {
		v.Errors["description"] = descriptionMessage
	}
	m.Description = strings.TrimSpace(m.Description)
	switch v.NeedsAddress {
	case "1":
		m.NeedsAddress = true
		m.Counting = Counting(v.Counting)
		if _, ok := countingLabels[m.Counting]; !ok {
			v.Errors["counting"] = countingMessage
		}
	case "0":
		flat, ok := parseYen(v.Flat, 0, maxPriceYen)
		if !ok || strings.TrimSpace(v.Flat) == "" {
			v.Errors["flat_yen"] = flatMessage
		}
		m.FlatYen = flat
		if m.Description == "" && v.Errors["description"] == "" {
			v.Errors["description"] = descriptionRequiredMsg
		}
	default:
		v.Errors["needs_address"] = addressMessage
	}
	free, ok := parseYen(v.Free, 1, maxPriceYen)
	if !ok {
		v.Errors["free_from_yen"] = freeMessage
	}
	m.FreeFromYen = free
	return v, m, len(v.Errors) == 0
}

// Fields は、受け取り方の画面の欄です。作成では数え方と定額の両方を出し、編集では要否に合う欄だけを出します（SCR-12）。
func (v methodForm) Fields() map[string]any {
	name := form.Field{ID: "method-name", Name: "name", Label: "名前", Value: v.Name, Required: true, MaxLength: maxSettingNameRunes, Error: v.Errors["name"], Hint: "カートと決済の画面に出ます。1〜50文字、改行なし。同じ名前は使えません。"}
	desc := form.Field{ID: "method-description", Name: "description", Label: "説明", Value: v.Description, Rows: 3, MaxLength: maxDescriptionRunes, Error: v.Errors["description"],
		Hint: "カート・決済の画面・完了の案内・受付のメールに出します。住所の要らない受け取り方（手渡しなど）では、お渡しの時期として出すので必ず書いてください。日時と場所を後で決める場合は、決め方と、いつまでに渡すかを書いてください。受注生産の商品の目安より早い期限は書かないでください。例: ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。"}
	address := form.Choices{ID: "method-address", Name: "needs_address", Legend: "住所の入力", Required: true, Error: v.Errors["needs_address"], Hint: "作った後は変えられません。",
		Options: []form.Option{{Value: "1", Label: "要る（宅配便など）", Selected: v.NeedsAddress != "0"}, {Value: "0", Label: "要らない（手渡しなど）", Selected: v.NeedsAddress == "0"}}}
	counting := form.Choices{ID: "method-counting", Name: "counting", Legend: "数え方", Error: v.Errors["counting"],
		Hint: "住所の要る受け取り方で使います。例（小物2つと長物1つ）: 区分ごとに1回は小物の送料1回＋長物の送料1回（1箱に入る数を超えると、その箱の数だけ）。いちばん高い区分の1回は長物の送料1回。1つずつは小物の送料2回＋長物の送料1回。"}
	for _, c := range []Counting{CountPerClass, CountMaxClass, CountPerItem} {
		counting.Options = append(counting.Options, form.Option{Value: string(c), Label: countingLabels[c], Selected: v.Counting == string(c) || (v.Counting == "" && c == CountPerClass)})
	}
	flat := form.Field{ID: "method-flat", Name: "flat_yen", Label: "定額の送料", Value: v.Flat, MaxLength: 7, Error: v.Errors["flat_yen"], Hint: "円。住所の要らない受け取り方で使います。0 で無料。"}
	free := form.Field{ID: "method-free", Name: "free_from_yen", Label: "送料無料になる商品の合計", Value: v.Free, Optional: true, MaxLength: 7, Error: v.Errors["free_from_yen"], Hint: "円。この額以上のご注文は送料0円。空なら無料にしません。"}
	out := map[string]any{"Name": name, "Description": desc, "Free": free}
	if v.New {
		out["Address"], out["Counting"], out["Flat"] = address, counting, flat
	} else if v.NeedsAddress == "1" {
		out["Counting"] = counting
	} else {
		out["Flat"] = flat
	}
	return out
}

// methodRow は、受け取り方の一覧の1行です（SCR-11）。
type methodRow struct {
	ShipMethod
	CountingLabel, FlatLabel, FreeLabel string
}

func (f *Feature) adminData(s features.AdminSession, title string, r *http.Request) map[string]any {
	data := s.PageData(title, "/admin/shop/methods")
	data["Notice"] = settingsMessages.From(r)
	return data
}

func (f *Feature) renderAdmin(w http.ResponseWriter, status int, name string, data map[string]any) {
	var b bytes.Buffer
	if err := f.adminPages[name].ExecuteTemplate(&b, "layout", data); err != nil {
		f.logger.Error("shop render failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}

// result は、読み書きの誤りを応答にします。誤りが無ければ真です。
func (f *Feature) result(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case store.Busy(err):
		web.WriteBusy(w)
	case errors.Is(err, errNotFound):
		http.NotFound(w, r)
	default:
		f.logger.Error("shop settings failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
	return false
}

// handleMethods は、送料の管理の画面（SCR-11）です。
func (f *Feature) handleMethods(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	methods, err := f.store.Methods(r.Context())
	if !f.result(w, r, err) {
		return
	}
	classes, err := f.store.Classes(r.Context())
	if !f.result(w, r, err) {
		return
	}
	rows := make([]methodRow, 0, len(methods))
	for _, m := range methods {
		row := methodRow{ShipMethod: m, CountingLabel: "—", FlatLabel: "—", FreeLabel: "—"}
		if m.NeedsAddress {
			row.CountingLabel = countingLabels[m.Counting]
		} else {
			row.FlatLabel = yen(m.FlatYen)
		}
		if m.FreeFromYen > 0 {
			row.FreeLabel = yen(m.FreeFromYen) + "以上"
		}
		rows = append(rows, row)
	}
	data := f.adminData(s, "送料の管理", r)
	data["Methods"] = rows
	data["ClassCount"] = len(classes)
	f.renderAdmin(w, http.StatusOK, "admin_shipping.html", data)
}

func (f *Feature) methodPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, v methodForm, status int, deleting bool, pageError string) {
	title := "受け取り方の編集"
	switch {
	case v.New:
		title = "受け取り方の作成"
	case deleting:
		title = "受け取り方の削除"
	}
	data := f.adminData(s, title, r)
	data["Method"] = v
	data["Fields"] = v.Fields()
	data["Deleting"] = deleting
	data["Error"] = pageError
	if deleting {
		methods, err := f.store.Methods(r.Context())
		if !f.result(w, r, err) {
			return
		}
		data["Last"] = len(methods) == 1
	}
	f.renderAdmin(w, status, "admin_method.html", data)
}

func (f *Feature) handleNewMethod(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.methodPage(w, r, s, methodForm{New: true, NeedsAddress: "1", Errors: fieldErrors{}}, http.StatusOK, false, "")
}

func (f *Feature) handleMethod(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	m, err := f.store.Method(r.Context(), id)
	if !f.result(w, r, err) {
		return
	}
	f.methodPage(w, r, s, methodFormFrom(m), http.StatusOK, strings.HasSuffix(r.URL.Path, "/delete"), "")
}

// handleSaveMethod は、受け取り方を作るか変えます（SCR-12）。
func (f *Feature) handleSaveMethod(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	var saved *ShipMethod
	if r.PathValue("id") != "" {
		id, ok := web.PathID(w, r, "id")
		if !ok {
			return
		}
		m, err := f.store.Method(r.Context(), id)
		if !f.result(w, r, err) {
			return
		}
		saved = &m
	}
	v, m, ok := parseMethod(r.PostForm, saved)
	if !ok {
		f.methodPage(w, r, s, v, http.StatusBadRequest, false, "")
		return
	}
	var err error
	action := actionUpdate
	if saved == nil {
		action = actionCreate
		_, err = f.store.CreateMethod(r.Context(), m)
	} else {
		err = f.store.UpdateMethod(r.Context(), m)
	}
	if errors.Is(err, errDuplicateName) {
		v.Errors["name"] = "同じ名前の受け取り方があります。別の名前にしてください。"
		f.methodPage(w, r, s, v, http.StatusBadRequest, false, "")
		return
	}
	if !f.result(w, r, err) {
		return
	}
	f.logSettings(s, "method", action)
	notice.Redirect(w, r, "/admin/shop/methods", "saved")
}

func (f *Feature) handleDeleteMethod(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	if !f.result(w, r, f.store.DeleteMethod(r.Context(), id)) {
		return
	}
	f.logSettings(s, "method", actionDelete)
	notice.Redirect(w, r, "/admin/shop/methods", "deleted")
}

// classForm は、送料区分の追加・編集の値です。
type classForm struct {
	ShipClass
	PerBoxText string
	Errors     fieldErrors
}

func (v classForm) NameField() form.Field {
	return form.Field{ID: "class-name", Name: "name", Label: "名前", Value: v.Name, Required: true, MaxLength: maxSettingNameRunes, Error: v.Errors["name"], Hint: "1〜50文字、改行なし。同じ名前は使えません。"}
}

func (v classForm) PerBoxField() form.Field {
	return form.Field{ID: "class-per-box", Name: "per_box", Label: "1箱に入る数", Value: v.PerBoxText, Optional: true, MaxLength: 3, Error: v.Errors["per_box"], Hint: "空なら、数量によらず1箱と数えます。"}
}

func classFormFrom(c ShipClass) classForm {
	v := classForm{ShipClass: c, Errors: fieldErrors{}}
	if c.PerBox > 0 {
		v.PerBoxText = strconv.Itoa(c.PerBox)
	}
	return v
}

func parseClass(posted map[string][]string, base ShipClass) (classForm, bool) {
	get := func(k string) string {
		if v := posted[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	v := classForm{ShipClass: base, PerBoxText: get("per_box"), Errors: fieldErrors{}}
	v.Name = get("name")
	if name, err := form.Line(v.Name, maxSettingNameRunes, true); err != nil {
		v.Errors["name"] = nameMessage
	} else {
		v.Name = name
	}
	n, ok := parseYen(v.PerBoxText, 1, maxPerBox)
	if !ok {
		v.Errors["per_box"] = perBoxMessage
	}
	v.PerBox = n
	return v, len(v.Errors) == 0
}

func (f *Feature) classesPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, add classForm, status int) {
	classes, err := f.store.Classes(r.Context())
	if !f.result(w, r, err) {
		return
	}
	data := f.adminData(s, "送料区分の管理", r)
	data["Classes"] = classes
	data["Add"] = add
	f.renderAdmin(w, status, "admin_classes.html", data)
}

func (f *Feature) classPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, v classForm, status int, deleting bool) {
	title := "送料区分の編集"
	if deleting {
		title = "送料区分の削除"
	}
	data := f.adminData(s, title, r)
	data["Class"] = v
	data["Deleting"] = deleting
	if deleting {
		classes, err := f.store.Classes(r.Context())
		if !f.result(w, r, err) {
			return
		}
		for _, c := range classes {
			if c.IsDefault {
				data["DefaultName"] = c.Name
			}
		}
	}
	f.renderAdmin(w, status, "admin_class.html", data)
}

// handleClasses は、送料区分の一覧と追加の画面（SCR-13）です。
func (f *Feature) handleClasses(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.classesPage(w, r, s, classForm{Errors: fieldErrors{}}, http.StatusOK)
}

func (f *Feature) handleClass(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	c, err := f.store.Class(r.Context(), id)
	if !f.result(w, r, err) {
		return
	}
	deleting := strings.HasSuffix(r.URL.Path, "/delete")
	if deleting && c.IsDefault {
		http.NotFound(w, r) // 既定の区分には削除の画面を出さない（SHOP-INV-17）
		return
	}
	f.classPage(w, r, s, classFormFrom(c), http.StatusOK, deleting)
}

// handleSaveClass は、送料区分を追加するか変えます（SCR-13・SCR-14）。既定の印は受け取りません。
func (f *Feature) handleSaveClass(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	var base ShipClass
	if r.PathValue("id") != "" {
		id, ok := web.PathID(w, r, "id")
		if !ok {
			return
		}
		c, err := f.store.Class(r.Context(), id)
		if !f.result(w, r, err) {
			return
		}
		base = c
	}
	v, ok := parseClass(r.PostForm, base)
	show := func() {
		if base.ID == 0 {
			f.classesPage(w, r, s, v, http.StatusBadRequest)
		} else {
			f.classPage(w, r, s, v, http.StatusBadRequest, false)
		}
	}
	if !ok {
		show()
		return
	}
	_, err := f.store.SaveClass(r.Context(), base.ID, v.Name, v.PerBox)
	if errors.Is(err, errDuplicateName) {
		v.Errors["name"] = "同じ名前の送料区分があります。別の名前にしてください。"
		show()
		return
	}
	if !f.result(w, r, err) {
		return
	}
	if base.ID == 0 {
		f.logSettings(s, "class", actionCreate)
		notice.Redirect(w, r, "/admin/shop/classes", "added")
		return
	}
	f.logSettings(s, "class", actionUpdate)
	notice.Redirect(w, r, "/admin/shop/classes", "saved")
}

// handleDeleteClass は、送料区分を消します（SCR-15）。既定の区分は消さない（default_class_undeletable。SHOP-INV-17）。
func (f *Feature) handleDeleteClass(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	err := f.store.DeleteClass(r.Context(), id)
	if errors.Is(err, errDefaultClassUndeletable) {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if !f.result(w, r, err) {
		return
	}
	f.logSettings(s, "class", actionDelete)
	notice.Redirect(w, r, "/admin/shop/classes", "deleted")
}

// registerAdmin は、送料の設定の管理画面を登録します。どれもシステム管理者とサイト管理者だけ（SHOP-INV-19）。
// 経路は文字列のリテラルで書く（管理画面の検査が、ソースに書いた経路と登録された経路を突き合わせる）。
func (f *Feature) registerAdmin(mux *web.IsolatedMux) {
	mux.HandleFunc("GET /admin/shop/methods", f.admin.Page(f.handleMethods))
	mux.HandleFunc("GET /admin/shop/methods/new", f.admin.Page(f.handleNewMethod))
	mux.HandleFunc("POST /admin/shop/methods", f.admin.Form(f.handleSaveMethod))
	mux.HandleFunc("GET /admin/shop/methods/{id}", f.admin.Page(f.handleMethod))
	mux.HandleFunc("POST /admin/shop/methods/{id}", f.admin.Form(f.handleSaveMethod))
	mux.HandleFunc("GET /admin/shop/methods/{id}/delete", f.admin.Page(f.handleMethod))
	mux.HandleFunc("POST /admin/shop/methods/{id}/delete", f.admin.Form(f.handleDeleteMethod))
	mux.HandleFunc("GET /admin/shop/classes", f.admin.Page(f.handleClasses))
	mux.HandleFunc("POST /admin/shop/classes", f.admin.Form(f.handleSaveClass))
	mux.HandleFunc("GET /admin/shop/classes/{id}", f.admin.Page(f.handleClass))
	mux.HandleFunc("POST /admin/shop/classes/{id}", f.admin.Form(f.handleSaveClass))
	mux.HandleFunc("GET /admin/shop/classes/{id}/delete", f.admin.Page(f.handleClass))
	mux.HandleFunc("POST /admin/shop/classes/{id}/delete", f.admin.Form(f.handleDeleteClass))
}
