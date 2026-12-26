package shop

// 送料の設定の管理画面のうち、地域（SCR-16・SCR-17・SCR-21）、地域の見本で置き換える確認（SCR-18）、
// 送料の表（SCR-19）と、送料の設定の一覧の不足の案内（SCR-11）。

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
)

// 地域と送料の表の欄の誤りの文。都道府県の2つは screens.md の SCR-17、ほかは実装で決めた文（verification.md の TASK-5）。
const (
	prefRequiredMessage = "都道府県を1つ以上選んでください。"
	rateMessage         = "送料は、半角の数字で0から9,999,999までで入れてください。空欄の組み合わせへはお送りしません。"
	zoneDuplicateMsg    = "同じ名前の地域があります。別の名前にしてください。"
	maxRateCellsShown   = 3 // 不足の案内に、受け取り方ごとに並べる額の無い組み合わせの数
)

// prefTakenMessage は、ほかの地域にある都道府県を送ったときの文です（prefecture_taken。screens.md の SCR-17）。
func prefTakenMessage(code int, zone string) string {
	return fmt.Sprintf("%sは「%s」に入っています。先に「%s」から外してください。", prefectureName(code), zone, zone)
}

// joinPrefs は、都道府県の名前を sep で並べます。
func joinPrefs(codes []int, sep string) string {
	names := make([]string, 0, len(codes))
	for _, c := range codes {
		names = append(names, prefectureName(c))
	}
	return strings.Join(names, sep)
}

// missingPrefectures は、どの地域にも入っていない都道府県のコードです。
func missingPrefectures(zones []ShipZone) []int {
	in := map[int]bool{}
	for _, z := range zones {
		for _, c := range z.Codes {
			in[c] = true
		}
	}
	var out []int
	for _, p := range prefectures {
		if !in[p.Code] {
			out = append(out, p.Code)
		}
	}
	return out
}

// missingLabel は、足りない都道府県の並びです。全部なら「47都道府県すべて」。
func missingLabel(codes []int) string {
	if len(codes) == len(prefectures) {
		return "47都道府県すべて"
	}
	return joinPrefs(codes, "、")
}

// shortfallLink は、不足の案内の行から直す画面へのリンクです。
type shortfallLink struct{ Label, Href string }

// shortfallLine は、不足の案内の1行です。
type shortfallLine struct {
	Text  string
	Links []shortfallLink
}

// shortfall は、送料の設定の一覧（SCR-11）に出す不足の案内です。足りている行は出さず、はじめて開いて何も無いときは4行とも出す
// （screens.md の SCR-11）。見出しの文と行を返し、不足が無ければ行は空です。
// 不変条件: SHOP-INV-13、SHOP-INV-14
func shortfall(zones []ShipZone, classes []ShipClass, methods []ShipMethod, rates map[int64]map[rateCell]int) (string, []shortfallLine) {
	first := len(zones) == 0 && len(methods) == 0
	var lines []shortfallLine
	if missing := missingPrefectures(zones); len(missing) > 0 {
		lines = append(lines, shortfallLine{Text: "1. 地域: どの地域にも入っていない都道府県があります（" + missingLabel(missing) + "） →", Links: []shortfallLink{{"地域の管理", "/admin/shop/zones"}}})
	}
	if first {
		def := ""
		for _, c := range classes {
			if c.IsDefault {
				def = c.Name
			}
		}
		lines = append(lines, shortfallLine{Text: "2. 送料区分: 既定の区分「" + def + "」があります。長い商品などは区分を足します →", Links: []shortfallLink{{"送料区分の管理", "/admin/shop/classes"}}})
	}
	if len(methods) == 0 {
		lines = append(lines, shortfallLine{Text: "3. 受け取り方: まだありません →", Links: []shortfallLink{{"受け取り方を作成する", "/admin/shop/methods/new"}}})
	}
	if first {
		lines = append(lines, shortfallLine{Text: "4. 送料の表: 受け取り方を作ると入れられます"})
	}
	var rateLinks []shortfallLink
	for _, m := range methods {
		if !m.NeedsAddress {
			continue
		}
		var cells []string
		for _, z := range zones {
			for _, c := range classes {
				if _, ok := rates[m.ID][rateCell{z.ID, c.ID}]; !ok {
					cells = append(cells, c.Name+" × "+z.Name)
				}
			}
		}
		if len(cells) == 0 {
			continue
		}
		label := m.Name + "の " + strings.Join(cells[:min(len(cells), maxRateCellsShown)], "、")
		if len(cells) > maxRateCellsShown {
			label += fmt.Sprintf(" ほか%d件", len(cells)-maxRateCellsShown)
		}
		rateLinks = append(rateLinks, shortfallLink{label, fmt.Sprintf("/admin/shop/rates/%d", m.ID)})
	}
	if len(rateLinks) > 0 {
		lines = append(lines, shortfallLine{Text: "4. 送料の表: 額の無い組み合わせがあります（その組み合わせへは送れません）:", Links: rateLinks})
	}
	if first {
		return "はじめに、次の順に設定します。", lines
	}
	return "設定に足りないところがあります。", lines
}

// zoneRow は、地域の一覧の1行です（SCR-16）。
type zoneRow struct {
	ShipZone
	Prefs string
}

// handleZones は、地域の一覧（SCR-16）です。
func (f *Feature) handleZones(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	zones, err := f.store.Zones(r.Context())
	if !f.result(w, r, err) {
		return
	}
	rows := make([]zoneRow, 0, len(zones))
	for _, z := range zones {
		rows = append(rows, zoneRow{ShipZone: z, Prefs: joinPrefs(z.Codes, "、")})
	}
	data := f.adminData(s, "地域の管理", r)
	data["Zones"] = rows
	if missing := missingPrefectures(zones); len(missing) > 0 {
		data["Missing"] = missingLabel(missing)
	}
	data["Presets"] = presets
	f.renderAdmin(w, http.StatusOK, "admin_zones.html", data)
}

// prefChoice は、地域の画面の都道府県の1つの選択肢です。Invalid は、ほかの地域にあるのに送られてきた県。
type prefChoice struct {
	Code    int
	Name    string
	Checked bool
	Invalid bool
}

// areaGroup は、地域の画面の地方の1つです。選べる県が無い地方は、文だけを出す（SCR-17）。
type areaGroup struct {
	Name    string
	Choices []prefChoice
	Others  string // ほかの地域の県: 「秋田県（東北）、山形県（東北）」
	Error   string
	Field   form.Choices
}

// zoneForm は、地域の作成・編集の画面の値です。
type zoneForm struct {
	ID     int64
	Name   string
	Codes  []int
	Errors fieldErrors
	Taken  *prefectureTaken
}

func (v zoneForm) NameField() form.Field {
	return form.Field{ID: "zone-name", Name: "name", Label: "名前", Value: v.Name, Required: true, MaxLength: maxSettingNameRunes, Error: v.Errors["name"], Hint: "1〜50文字、改行なし。カートには出ません。"}
}

// areaGroups は、都道府県の選択肢を地方ごとにまとめます。ほかの地域の県はチェックボックスにせず、文で並べる。
// ほかの地域の県を送ってきたとき（Taken）は、その県をチェックボックスにして誤りを付ける。
func (v zoneForm) areaGroups(zones []ShipZone) ([]areaGroup, bool) {
	owner := map[int]string{}
	for _, z := range zones {
		if z.ID == v.ID {
			continue
		}
		for _, c := range z.Codes {
			owner[c] = z.Name
		}
	}
	selectable := false
	var out []areaGroup
	for i, a := range areas {
		g := areaGroup{Name: a.Name}
		var others []string
		for code := a.From; code <= a.To; code++ {
			invalid := v.Taken != nil && v.Taken.Code == code
			if zone, taken := owner[code]; taken && !invalid {
				others = append(others, prefectureName(code)+"（"+zone+"）")
				continue
			}
			g.Choices = append(g.Choices, prefChoice{Code: code, Name: prefectureName(code), Checked: slices.Contains(v.Codes, code), Invalid: invalid})
			if invalid {
				g.Error = prefTakenMessage(code, v.Taken.ZoneName)
			}
		}
		if len(others) > 0 {
			g.Others = "ほかの地域の県: " + strings.Join(others, "、")
		}
		g.Field = form.Choices{ID: fmt.Sprintf("zone-area-%d", i), Name: "pref", Legend: a.Name, Hint: g.Others, Error: g.Error, Multiple: true, Inline: true}
		for _, c := range g.Choices {
			g.Field.Options = append(g.Field.Options, form.Option{Value: strconv.Itoa(c.Code), Label: c.Name, Selected: c.Checked, Invalid: c.Invalid})
		}
		selectable = selectable || len(g.Choices) > 0
		out = append(out, g)
	}
	return out, selectable
}

func (f *Feature) zonePage(w http.ResponseWriter, r *http.Request, s features.AdminSession, v zoneForm, status int, deleting bool) {
	title := "地域の編集"
	switch {
	case v.ID == 0:
		title = "地域の作成"
	case deleting:
		title = "地域の削除"
	}
	zones, err := f.store.Zones(r.Context())
	if !f.result(w, r, err) {
		return
	}
	groups, selectable := v.areaGroups(zones)
	data := f.adminData(s, title, r)
	data["Zone"] = v
	data["Areas"] = groups
	data["Selectable"] = selectable
	data["Deleting"] = deleting
	data["Prefs"] = joinPrefs(v.Codes, "・")
	data["PrefCount"] = len(v.Codes)
	data["PrefError"] = v.Errors["pref"]
	f.renderAdmin(w, status, "admin_zone.html", data)
}

func (f *Feature) handleNewZone(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.zonePage(w, r, s, zoneForm{Errors: fieldErrors{}}, http.StatusOK, false)
}

func (f *Feature) handleZone(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	z, err := f.store.Zone(r.Context(), id)
	if !f.result(w, r, err) {
		return
	}
	f.zonePage(w, r, s, zoneForm{ID: z.ID, Name: z.Name, Codes: z.Codes, Errors: fieldErrors{}}, http.StatusOK, strings.HasSuffix(r.URL.Path, "/delete"))
}

// parseZone は、地域の名前と都道府県を検査します。
func parseZone(posted map[string][]string, id int64) (zoneForm, bool) {
	v := zoneForm{ID: id, Errors: fieldErrors{}}
	if names := posted["name"]; len(names) > 0 {
		v.Name = names[0]
	}
	if name, err := form.Line(v.Name, maxSettingNameRunes, true); err != nil {
		v.Errors["name"] = nameMessage
	} else {
		v.Name = name
	}
	for _, raw := range posted["pref"] {
		code, err := strconv.Atoi(raw)
		if err != nil || prefectureName(code) == "" {
			v.Errors["pref"] = prefRequiredMessage
			continue
		}
		if !slices.Contains(v.Codes, code) {
			v.Codes = append(v.Codes, code)
		}
	}
	slices.Sort(v.Codes)
	if len(v.Codes) == 0 {
		v.Errors["pref"] = prefRequiredMessage
	}
	return v, len(v.Errors) == 0
}

// handleSaveZone は、地域を作るか変えます（SCR-17）。
// 不変条件: SHOP-INV-13
func (f *Feature) handleSaveZone(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = web.PathID(w, r, "id"); !ok {
			return
		}
		if _, err := f.store.Zone(r.Context(), id); !f.result(w, r, err) {
			return
		}
	}
	v, ok := parseZone(r.PostForm, id)
	if !ok {
		f.zonePage(w, r, s, v, http.StatusBadRequest, false)
		return
	}
	_, err := f.store.SaveZone(r.Context(), id, v.Name, v.Codes)
	var taken *prefectureTaken
	switch {
	case errors.As(err, &taken):
		v.Taken = taken
		f.zonePage(w, r, s, v, http.StatusBadRequest, false)
		return
	case errors.Is(err, errDuplicateName):
		v.Errors["name"] = zoneDuplicateMsg
		f.zonePage(w, r, s, v, http.StatusBadRequest, false)
		return
	case !f.result(w, r, err):
		return
	}
	action := actionUpdate
	if id == 0 {
		action = actionCreate
	}
	f.logSettings(s, "zone", action)
	notice.Redirect(w, r, "/admin/shop/zones", "saved")
}

func (f *Feature) handleDeleteZone(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	if !f.result(w, r, f.store.DeleteZone(r.Context(), id)) {
		return
	}
	f.logSettings(s, "zone", actionDelete)
	notice.Redirect(w, r, "/admin/shop/zones", "deleted")
}

// handlePresetConfirm は、地域の見本で置き換える確認の画面（SCR-18）です。地域が無いときは、置き換えるものが無いので一覧へ戻す。
// 不変条件: SHOP-INV-18
func (f *Feature) handlePresetConfirm(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	p, ok := presetByKey(r.PathValue("preset"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	zones, err := f.store.Zones(r.Context())
	if !f.result(w, r, err) {
		return
	}
	if len(zones) == 0 {
		http.Redirect(w, r, "/admin/shop/zones", http.StatusSeeOther)
		return
	}
	classes, err := f.store.Classes(r.Context())
	if !f.result(w, r, err) {
		return
	}
	methods, err := f.store.Methods(r.Context())
	if !f.result(w, r, err) {
		return
	}
	rates, err := f.store.AllRates(r.Context())
	if !f.result(w, r, err) {
		return
	}
	names := make([]string, 0, len(zones))
	for _, z := range zones {
		names = append(names, z.Name)
	}
	var tables, addressMethods []string
	for _, m := range methods {
		if !m.NeedsAddress {
			continue
		}
		addressMethods = append(addressMethods, m.Name)
		if n := len(rates[m.ID]); n > 0 {
			tables = append(tables, fmt.Sprintf("%s（地域%d件 × 送料区分%d件、額の入った枠%d件）", m.Name, len(zones), len(classes), n))
		}
	}
	made := make([]string, 0, len(p.Zones))
	for _, z := range p.Zones {
		made = append(made, fmt.Sprintf("%s（%d都道府県）", z.Name, len(z.Codes)))
	}
	data := f.adminData(s, "地域の置き換えの確認", r)
	data["Preset"] = p
	data["OldZones"] = fmt.Sprintf("消える地域（%d件）: %s", len(zones), strings.Join(names, "、"))
	data["OldTables"] = "消える送料の表: ありません"
	if len(tables) > 0 {
		data["OldTables"] = "消える送料の表: " + strings.Join(tables, "、")
	}
	data["NewZones"] = "作られる地域: " + strings.Join(made, "、")
	data["AddressMethods"] = strings.Join(addressMethods, "、")
	data["Confirm"] = form.Confirm{Action: "/admin/shop/zone-presets/" + p.Key, Back: "/admin/shop/zones", CSRFToken: s.CSRFToken(), Submit: "置き換える", BackText: "置き換えずに戻る", Primary: true,
		Hidden: []form.Hidden{{Name: "confirm", Value: "1"}}}
	f.renderAdmin(w, http.StatusOK, "admin_zone_preset.html", data)
}

// handleApplyPreset は、地域の見本を当てます。地域があるときは、確認の画面からの要求（confirm=1）だけを受け付け、
// それ以外は何も変えずに確認の画面へ移す。
// 不変条件: SHOP-INV-18
func (f *Feature) handleApplyPreset(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	p, ok := presetByKey(r.PathValue("preset"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	zones, err := f.store.Zones(r.Context())
	if !f.result(w, r, err) {
		return
	}
	replacing := len(zones) > 0
	if replacing && r.PostForm.Get("confirm") != "1" {
		http.Redirect(w, r, "/admin/shop/zone-presets/"+p.Key, http.StatusSeeOther)
		return
	}
	if !f.result(w, r, f.store.ApplyPreset(r.Context(), p)) {
		return
	}
	action, key := actionCreate, "zones_created"
	if replacing {
		action, key = actionUpdate, "replaced"
	}
	f.logSettings(s, "preset", action)
	notice.Redirect(w, r, "/admin/shop/zones", key)
}

// rateCellMessage は、送料の表の誤った枠に添える短い文です。直す欄は画面の上の文にも並べる。
const rateCellMessage = "0〜9999999の半角数字"

// rateRow は、送料の表の1行（地域）です。枠は共通の部品の欄で、ラベルは「地域・区分」を読み上げソフトにだけ伝える（SCR-19）。
type rateRow struct {
	Zone  string
	Cells []form.Field
}

func rateField(zoneID, classID int64) string { return fmt.Sprintf("rate-%d-%d", zoneID, classID) }

// ratesPage は、送料の表の編集の画面（SCR-19）です。posted が nil なら保存済みの額を出す。
func (f *Feature) ratesPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, m ShipMethod, posted map[string][]string, invalid map[string]bool, status int) {
	zones, err := f.store.Zones(r.Context())
	if !f.result(w, r, err) {
		return
	}
	classes, err := f.store.Classes(r.Context())
	if !f.result(w, r, err) {
		return
	}
	saved := map[rateCell]int{}
	if posted == nil {
		all, err := f.store.AllRates(r.Context())
		if !f.result(w, r, err) {
			return
		}
		saved = all[m.ID]
	}
	var rows []rateRow
	var wrong []string
	for _, z := range zones {
		row := rateRow{Zone: z.Name}
		for _, c := range classes {
			id := rateField(z.ID, c.ID)
			in := form.Field{ID: id, Name: id, Label: z.Name + "・" + c.Name, LabelHidden: true, MaxLength: 7}
			if invalid[id] {
				in.Error = rateCellMessage
			}
			if posted != nil {
				if v := posted[id]; len(v) > 0 {
					in.Value = v[0]
				}
			} else if yen, ok := saved[rateCell{z.ID, c.ID}]; ok {
				in.Value = strconv.Itoa(yen)
			}
			if in.Error != "" {
				wrong = append(wrong, in.Label)
			}
			row.Cells = append(row.Cells, in)
		}
		rows = append(rows, row)
	}
	data := f.adminData(s, "送料の表: "+m.Name, r)
	data["Method"] = m
	data["Classes"] = classes
	data["Rows"] = rows
	data["Unit"] = "1箱あたりの送料"
	if m.Counting == CountPerItem {
		data["Unit"] = "商品1つあたりの送料"
	}
	if len(wrong) > 0 {
		data["RateError"] = rateMessage + "直す欄: " + strings.Join(wrong, "、")
	}
	f.renderAdmin(w, status, "admin_rates.html", data)
}

// addressMethod は、経路の受け取り方を読み、住所の要る受け取り方でなければ 404 にします（送料の表は住所の要る受け取り方だけ）。
func (f *Feature) addressMethod(w http.ResponseWriter, r *http.Request) (ShipMethod, bool) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return ShipMethod{}, false
	}
	m, err := f.store.Method(r.Context(), id)
	if err == nil && !m.NeedsAddress {
		err = errNotFound
	}
	return m, f.result(w, r, err)
}

func (f *Feature) handleRates(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	if m, ok := f.addressMethod(w, r); ok {
		f.ratesPage(w, r, s, m, nil, nil, http.StatusOK)
	}
}

// handleSaveRates は、1つの受け取り方の送料の表を置き換えます（SCR-19）。空欄の枠は行を作らない（送れない）。
// 不変条件: SHOP-INV-14
func (f *Feature) handleSaveRates(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	m, ok := f.addressMethod(w, r)
	if !ok {
		return
	}
	zones, err := f.store.Zones(r.Context())
	if !f.result(w, r, err) {
		return
	}
	classes, err := f.store.Classes(r.Context())
	if !f.result(w, r, err) {
		return
	}
	rates := map[rateCell]int{}
	invalid := map[string]bool{}
	for _, z := range zones {
		for _, c := range classes {
			id := rateField(z.ID, c.ID)
			raw := strings.TrimSpace(r.PostForm.Get(id))
			if raw == "" {
				continue
			}
			yen, ok := parseYen(raw, 0, maxPriceYen)
			if !ok {
				invalid[id] = true
				continue
			}
			rates[rateCell{z.ID, c.ID}] = yen
		}
	}
	if len(invalid) > 0 {
		f.ratesPage(w, r, s, m, r.PostForm, invalid, http.StatusBadRequest)
		return
	}
	if !f.result(w, r, f.store.SaveRates(r.Context(), m.ID, rates)) {
		return
	}
	f.logSettings(s, "rate", actionUpdate)
	notice.Redirect(w, r, "/admin/shop/methods", "saved")
}
