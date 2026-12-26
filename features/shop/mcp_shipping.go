package shop

// AI エージェント（MCP）から、送料の設定（送料区分・地域・受け取り方・送料の表）をまとめて変える道具です。
// 今の設定に渡された分を重ねて「変えた後の全部」を作り、画面と同じ検査を通し、今との差だけを確認に出して保存します。
// 削除の道具は作りません（管理画面だけ）。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
)

const shippingUpdateDescription = "送料の設定を、渡した分だけまとめて変えます。先に shop_shipping で今の設定を読んでください。" +
	"id を渡すと編集で、省いた欄は変えません。id を省くと作成です。rates の名前は、この呼び出しで変えた後の名前で指定し、同じ呼び出しで作るものも指定できます。" +
	"rates で渡さなかった組み合わせの額は変えません。削除はできません（管理画面で行う）。額は運営者が決めたものか、運営者に示して了承を得たものを使ってください。" +
	"カートと決済の送料に直ちに反映されます。実行の前に利用者の確認があります。"

var shippingUpdateSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{
"shipping_classes":{"type":"array","description":"送料区分の作成・編集","items":{"type":"object","additionalProperties":false,"properties":{
 "id":{"type":"integer","minimum":1,"description":"編集する区分の番号。省くと作成"},
 "name":{"type":"string","maxLength":50,"description":"作成では必須。同じ名前は使えない"},
 "per_box":{"type":["integer","null"],"minimum":1,"maximum":999,"description":"1箱に入る数。null なら数量によらず1箱"}}}},
"zones":{"type":"array","description":"地域の作成・編集","items":{"type":"object","additionalProperties":false,"properties":{
 "id":{"type":"integer","minimum":1,"description":"編集する地域の番号。省くと作成"},
 "name":{"type":"string","maxLength":50,"description":"作成では必須。同じ名前は使えない"},
 "prefectures":{"type":"array","minItems":1,"items":{"type":"string"},"description":"入れる都道府県の全部（例: 東京都）。渡した並びに置き換える。作成では必須。1つの都道府県は1つの地域だけに入る。別の地域から移すときは、元の地域も同じ呼び出しで直す"}}}},
"methods":{"type":"array","description":"受け取り方の作成・編集","items":{"type":"object","additionalProperties":false,"properties":{
 "id":{"type":"integer","minimum":1,"description":"編集する受け取り方の番号。省くと作成"},
 "name":{"type":"string","maxLength":50,"description":"作成では必須。同じ名前は使えない。カートに出る"},
 "description":{"type":"string","maxLength":500,"description":"カートと受付のメールに出る説明。住所の要らない受け取り方では必須で、お渡しの決め方といつまでに渡すかを書く"},
 "needs_address":{"type":"boolean","description":"住所の入力が要るか（宅配便は true、手渡しは false）。作成では必須で、後から変えられない"},
 "counting":{"type":"string","enum":["per_class","max_class","per_item"],"description":"送料の数え方。住所の要る受け取り方だけで使い、作成では必須"},
 "flat_yen":{"type":"integer","minimum":0,"maximum":9999999,"description":"定額の送料（円）。住所の要らない受け取り方だけで使い、作成では必須"},
 "free_from_yen":{"type":["integer","null"],"minimum":1,"maximum":9999999,"description":"商品の合計がこの額（円）以上なら送料無料。null なら無料にしない"}}}},
"rates":{"type":"array","description":"送料の表の額","items":{"type":"object","additionalProperties":false,"required":["method","shipping_class","yen_by_zone"],"properties":{
 "method":{"type":"string","description":"住所の要る受け取り方の名前"},
 "shipping_class":{"type":"string","description":"送料区分の名前"},
 "yen_by_zone":{"type":"object","additionalProperties":{"type":["integer","null"],"minimum":0,"maximum":9999999},"description":"地域の名前ごとの額（円）。例: {\"関東\":800,\"沖縄\":1500}。0 は送料無料。null にすると、その組み合わせへは送れない"}}}}}}`)

type shippingArgs struct {
	Classes []classArgs  `json:"shipping_classes,omitempty"`
	Zones   []zoneArgs   `json:"zones,omitempty"`
	Methods []methodArgs `json:"methods,omitempty"`
	Rates   []rateArgs   `json:"rates,omitempty"`
}

// 省いた欄と null を分けるため、null を許す数は生のまま受けます。
type classArgs struct {
	ID     *int64          `json:"id,omitempty"`
	Name   *string         `json:"name,omitempty"`
	PerBox json.RawMessage `json:"per_box,omitempty"`
}

type zoneArgs struct {
	ID          *int64   `json:"id,omitempty"`
	Name        *string  `json:"name,omitempty"`
	Prefectures []string `json:"prefectures,omitempty"`
}

type methodArgs struct {
	ID           *int64          `json:"id,omitempty"`
	Name         *string         `json:"name,omitempty"`
	Description  *string         `json:"description,omitempty"`
	NeedsAddress *bool           `json:"needs_address,omitempty"`
	Counting     *string         `json:"counting,omitempty"`
	FlatYen      *int            `json:"flat_yen,omitempty"`
	FreeFromYen  json.RawMessage `json:"free_from_yen,omitempty"`
}

type rateArgs struct {
	Method    string          `json:"method"`
	Class     string          `json:"shipping_class"`
	YenByZone map[string]*int `json:"yen_by_zone"`
}

// shipping は、送料の設定の全部です。まだ保存していない行の番号は負の数です。
type shipping struct {
	Methods []ShipMethod
	Classes []ShipClass
	Zones   []ShipZone
	Rates   map[int64]map[rateCell]int
}

func shippingOf(ctx context.Context, q rowsQuerier) (s shipping, err error) {
	if s.Methods, err = methodsOf(ctx, q); err != nil {
		return s, err
	}
	if s.Classes, err = classesOf(ctx, q); err != nil {
		return s, err
	}
	if s.Zones, err = zonesOf(ctx, q); err != nil {
		return s, err
	}
	s.Rates, err = ratesOf(ctx, q)
	return s, err
}

// state は、確認の照合に使う今の設定の状態です。区分を選んだ商品の数は、設定ではないので含めません。
func (s shipping) state() string {
	classes := slices.Clone(s.Classes)
	for i := range classes {
		classes[i].Items = 0
	}
	type rate struct {
		Method, Zone, Class int64
		Yen                 int
	}
	var rates []rate
	for _, m := range s.Methods {
		for _, z := range s.Zones {
			for _, c := range s.Classes {
				if yen, ok := s.Rates[m.ID][rateCell{z.ID, c.ID}]; ok {
					rates = append(rates, rate{m.ID, z.ID, c.ID, yen})
				}
			}
		}
	}
	return features.MCPState("shipping", s.Methods, classes, s.Zones, rates)
}

type missingCell struct {
	Method int64
	Cell   rateCell
}

// missingCells は、額が無くて送れない組み合わせです。
func (s shipping) missingCells() map[missingCell]bool {
	out := map[missingCell]bool{}
	for _, m := range s.Methods {
		if !m.NeedsAddress {
			continue
		}
		for _, z := range s.Zones {
			for _, c := range s.Classes {
				if s.yenAt(m.ID, rateCell{z.ID, c.ID}) == nil {
					out[missingCell{m.ID, rateCell{z.ID, c.ID}}] = true
				}
			}
		}
	}
	return out
}

func (s shipping) missing() int { return len(s.missingCells()) }

// yenAt は、送料の表の1枠の額です。額が無ければ nil です。
func (s shipping) yenAt(method int64, c rateCell) *int {
	if yen, ok := s.Rates[method][c]; ok {
		return &yen
	}
	return nil
}

// zoneOf は、都道府県の入っている地域の番号です。どこにも入っていなければ 0 です（作成中の地域は負の数）。
func (s shipping) zoneOf(code int) int64 {
	for _, z := range s.Zones {
		if slices.Contains(z.Codes, code) {
			return z.ID
		}
	}
	return 0
}

func inputError(at, message string) error {
	return features.MCPInputError{Message: at + ": " + message}
}

// formError は、画面の検査の誤りを、道具の欄の名前を付けて返します。欄の順に最初の1つだけを返します。
func formError(at string, errs fieldErrors, fields ...string) error {
	for _, f := range fields {
		if msg := errs[f]; msg != "" {
			if f == "pref" {
				f = "prefectures"
			}
			return inputError(at+"."+f, msg)
		}
	}
	return inputError(at, "入力が正しくありません。")
}

// setNumber は、渡された数か null を、画面の欄の値にします。省かれていれば変えません。
func setNumber(posted url.Values, name, at string, raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	var n *int
	if json.Unmarshal(raw, &n) != nil {
		return inputError(at+"."+name, "整数か null で入れてください。")
	}
	posted.Set(name, onHandText(n))
	return nil
}

// editing は、編集する行の位置を探します。id が無ければ作成で、-1 を返します。
func editing[T any](at string, id *int64, rows []T, idOf func(T) int64, seen map[int64]bool) (int, error) {
	if id == nil {
		return -1, nil
	}
	i := slices.IndexFunc(rows, func(r T) bool { return idOf(r) == *id && *id > 0 })
	if i < 0 {
		return 0, inputError(at+".id", "その番号はありません。shop_shipping で確かめてください。")
	}
	if seen[*id] {
		return 0, inputError(at+".id", "同じ番号が2回あります。1つにまとめてください。")
	}
	seen[*id] = true
	return i, nil
}

// put は、編集なら置き換え、作成なら足します。
func put[T any](rows []T, i int, row T) []T {
	if i < 0 {
		return append(rows, row)
	}
	rows[i] = row
	return rows
}

const duplicateNameText = "同じ名前がすでにあります。別の名前にしてください。名前を入れ替えるときは、2回に分けてください。"

// nameUsed は、同じ名前の別の行があるかです。1行ずつ保存しても名前がぶつからないよう、変える前の名前とも比べます。
func nameUsed[T any](id int64, name string, now, next []T, of func(T) (int64, string)) bool {
	same := func(r T) bool {
		other, n := of(r)
		return other != id && n == name
	}
	return slices.ContainsFunc(now, same) || slices.ContainsFunc(next, same)
}

// overlayShipping は、今の設定に渡された分を重ねて、画面と同じ検査を通します。
// 不変条件: SHOP-INV-13、SHOP-INV-14、SHOP-INV-58、SHOP-INV-61
func overlayShipping(now shipping, in shippingArgs) (shipping, error) {
	next := shipping{Methods: slices.Clone(now.Methods), Classes: slices.Clone(now.Classes), Zones: slices.Clone(now.Zones), Rates: map[int64]map[rateCell]int{}}
	for id, cells := range now.Rates {
		next.Rates[id] = maps.Clone(cells)
	}
	for _, step := range []func(shipping, *shipping, shippingArgs) error{overlayClasses, overlayZones, overlayMethods, overlayRates} {
		if err := step(now, &next, in); err != nil {
			return next, err
		}
	}
	return next, nil
}

func overlayClasses(now shipping, next *shipping, in shippingArgs) error {
	seen := map[int64]bool{}
	of := func(c ShipClass) (int64, string) { return c.ID, c.Name }
	for i, a := range in.Classes {
		at := fmt.Sprintf("shipping_classes[%d]", i)
		pos, err := editing(at, a.ID, next.Classes, func(c ShipClass) int64 { return c.ID }, seen)
		if err != nil {
			return err
		}
		base := ShipClass{ID: -int64(i) - 1}
		if pos >= 0 {
			base = next.Classes[pos]
		}
		posted := url.Values{"name": {base.Name}, "per_box": {numberText(base.PerBox)}}
		if a.Name != nil {
			posted.Set("name", *a.Name)
		}
		if err := setNumber(posted, "per_box", at, a.PerBox); err != nil {
			return err
		}
		v, ok := parseClass(posted, base)
		if !ok {
			return formError(at, v.Errors, "name", "per_box")
		}
		if nameUsed(base.ID, v.Name, now.Classes, next.Classes, of) {
			return inputError(at+".name", duplicateNameText)
		}
		next.Classes = put(next.Classes, pos, v.ShipClass)
	}
	return nil
}

func overlayZones(now shipping, next *shipping, in shippingArgs) error {
	seen := map[int64]bool{}
	of := func(z ShipZone) (int64, string) { return z.ID, z.Name }
	for i, a := range in.Zones {
		at := fmt.Sprintf("zones[%d]", i)
		pos, err := editing(at, a.ID, next.Zones, func(z ShipZone) int64 { return z.ID }, seen)
		if err != nil {
			return err
		}
		base := ShipZone{ID: -int64(i) - 1}
		if pos >= 0 {
			base = next.Zones[pos]
		}
		posted := url.Values{"name": {base.Name}}
		if a.Name != nil {
			posted.Set("name", *a.Name)
		}
		codes := base.Codes
		if a.Prefectures != nil {
			codes = nil
			for _, name := range a.Prefectures {
				p := slices.IndexFunc(prefectures, func(p Prefecture) bool { return p.Name == name })
				if p < 0 {
					return inputError(at+".prefectures", "都道府県の名前が正しくありません。「東京都」のように、都・道・府・県まで書いてください。")
				}
				codes = append(codes, prefectures[p].Code)
			}
		}
		for _, c := range codes {
			posted.Add("pref", strconv.Itoa(c))
		}
		v, ok := parseZone(posted, base.ID)
		if !ok {
			return formError(at, v.Errors, "name", "pref")
		}
		if nameUsed(base.ID, v.Name, now.Zones, next.Zones, of) {
			return inputError(at+".name", duplicateNameText)
		}
		next.Zones = put(next.Zones, pos, ShipZone{ID: base.ID, Name: v.Name, Codes: v.Codes})
	}
	// 移した後の形で確かめるので、1回の呼び出しで都道府県を別の地域へ移せる
	owner := map[int]string{}
	for _, z := range next.Zones {
		for _, c := range z.Codes {
			if other, taken := owner[c]; taken {
				return inputError("zones", prefectureName(c)+"が2つの地域（"+features.MCPName(other)+"と"+features.MCPName(z.Name)+"）に入ります。1つの地域だけに入れてください。移すときは、元の地域の prefectures も同じ呼び出しで直してください。")
			}
			owner[c] = z.Name
		}
	}
	return nil
}

func overlayMethods(now shipping, next *shipping, in shippingArgs) error {
	seen := map[int64]bool{}
	of := func(m ShipMethod) (int64, string) { return m.ID, m.Name }
	for i, a := range in.Methods {
		at := fmt.Sprintf("methods[%d]", i)
		pos, err := editing(at, a.ID, next.Methods, func(m ShipMethod) int64 { return m.ID }, seen)
		if err != nil {
			return err
		}
		m, err := overlayMethod(at, a, next.Methods, pos)
		if err != nil {
			return err
		}
		if pos < 0 {
			m.ID = -int64(i) - 1
		}
		if nameUsed(m.ID, m.Name, now.Methods, next.Methods, of) {
			return inputError(at+".name", duplicateNameText)
		}
		next.Methods = put(next.Methods, pos, m)
	}
	return nil
}

func overlayMethod(at string, a methodArgs, rows []ShipMethod, pos int) (ShipMethod, error) {
	var saved *ShipMethod
	posted := url.Values{}
	if pos >= 0 {
		saved = &rows[pos]
		v := methodFormFrom(*saved)
		posted = url.Values{"name": {v.Name}, "description": {v.Description}, "needs_address": {v.NeedsAddress}, "counting": {v.Counting}, "flat_yen": {v.Flat}, "free_from_yen": {v.Free}}
	}
	if a.Name != nil {
		posted.Set("name", *a.Name)
	}
	if a.Description != nil {
		posted.Set("description", *a.Description)
	}
	if a.NeedsAddress != nil {
		if saved != nil && *a.NeedsAddress != saved.NeedsAddress {
			return ShipMethod{}, inputError(at+".needs_address", "作った後は変えられません。新しい受け取り方を作ってください。")
		}
		posted.Set("needs_address", map[bool]string{true: "1", false: "0"}[*a.NeedsAddress])
	}
	// 使わない欄は、画面では黙って捨てるが、道具では書いたつもりにさせない
	if a.Counting != nil {
		if posted.Get("needs_address") == "0" {
			return ShipMethod{}, inputError(at+".counting", "住所の要らない受け取り方では使いません。flat_yen を使ってください。")
		}
		posted.Set("counting", *a.Counting)
	}
	if a.FlatYen != nil {
		if posted.Get("needs_address") == "1" {
			return ShipMethod{}, inputError(at+".flat_yen", "住所の要る受け取り方では使いません。rates で額を入れてください。")
		}
		posted.Set("flat_yen", strconv.Itoa(*a.FlatYen))
	}
	if err := setNumber(posted, "free_from_yen", at, a.FreeFromYen); err != nil {
		return ShipMethod{}, err
	}
	v, m, ok := parseMethod(posted, saved)
	if !ok {
		return m, formError(at, v.Errors, "name", "needs_address", "description", "counting", "flat_yen", "free_from_yen")
	}
	return m, nil
}

func overlayRates(_ shipping, next *shipping, in shippingArgs) error {
	type key struct {
		method int64
		cell   rateCell
	}
	seen := map[key]bool{}
	for i, a := range in.Rates {
		at := fmt.Sprintf("rates[%d]", i)
		m := slices.IndexFunc(next.Methods, func(m ShipMethod) bool { return m.Name == a.Method })
		if m < 0 {
			return inputError(at+".method", "その名前の受け取り方はありません。shop_shipping で確かめてください。")
		}
		method := next.Methods[m]
		if !method.NeedsAddress {
			return inputError(at+".method", "住所の要らない受け取り方に送料の表はありません。methods の flat_yen を使ってください。")
		}
		c := slices.IndexFunc(next.Classes, func(c ShipClass) bool { return c.Name == a.Class })
		if c < 0 {
			return inputError(at+".shipping_class", "その名前の送料区分はありません。shop_shipping で確かめてください。")
		}
		if len(a.YenByZone) == 0 {
			return inputError(at+".yen_by_zone", "地域ごとの額を1つ以上入れてください。")
		}
		for zone, yen := range a.YenByZone {
			z := slices.IndexFunc(next.Zones, func(z ShipZone) bool { return z.Name == zone })
			if z < 0 {
				return inputError(at+".yen_by_zone", "その名前の地域はありません。shop_shipping で確かめてください。")
			}
			cell := rateCell{next.Zones[z].ID, next.Classes[c].ID}
			if seen[key{method.ID, cell}] {
				return inputError(at+".yen_by_zone", "同じ組み合わせの額が2回あります。1つにしてください。")
			}
			seen[key{method.ID, cell}] = true
			if yen == nil {
				delete(next.Rates[method.ID], cell)
				continue
			}
			if *yen < 0 || *yen > maxPriceYen {
				return inputError(at+".yen_by_zone", "額は0から9,999,999までの整数で入れてください。送らない組み合わせは null にします。")
			}
			if next.Rates[method.ID] == nil {
				next.Rates[method.ID] = map[rateCell]int{}
			}
			next.Rates[method.ID][cell] = *yen
		}
	}
	return nil
}

// ---- 今との差 ----

// rateChange は、送料の表の1枠の変更です。nil は額が無い（送れない）ことです。
type rateChange struct {
	Method        int64
	Cell          rateCell
	Zone          string
	Before, After *int
}

// rateGroup は、受け取り方と送料区分ごとの、額の変わる枠です。
type rateGroup struct {
	Method, Class string
	Cells         []rateChange
}

// prefMove は、入る地域が変わった都道府県のうち、受け取り方と送料区分ごとの額が同じように変わるものです。
// 額の枠（rateChange）は変わらなくても、買う人の送料は変わるので分けて数えます。
type prefMove struct {
	Method, Class string
	Before, After *int
	Codes         []int
}

type shippingDiff struct {
	Classes []ShipClass
	Zones   []ShipZone
	Methods []ShipMethod
	Rates   []rateGroup
	Moves   []prefMove
}

// changed は、作るか変える行だけを返します。
func changed[T any](now, next []T, same func(a, b T) bool) []T {
	var out []T
	for i, r := range next {
		if i >= len(now) || !same(now[i], r) { // 編集は位置を変えず、作成は後ろに足す
			out = append(out, r)
		}
	}
	return out
}

func diffShipping(now, next shipping) shippingDiff {
	d := shippingDiff{
		Classes: changed(now.Classes, next.Classes, func(a, b ShipClass) bool { return a == b }),
		Zones:   changed(now.Zones, next.Zones, func(a, b ShipZone) bool { return a.Name == b.Name && slices.Equal(a.Codes, b.Codes) }),
		Methods: changed(now.Methods, next.Methods, func(a, b ShipMethod) bool { return a == b }),
	}
	for _, m := range next.Methods {
		for _, c := range next.Classes {
			g := rateGroup{Method: m.Name, Class: c.Name}
			for _, z := range next.Zones {
				cell := rateCell{z.ID, c.ID}
				before, after := now.yenAt(m.ID, cell), next.yenAt(m.ID, cell)
				if !sameYen(before, after) {
					g.Cells = append(g.Cells, rateChange{m.ID, cell, z.Name, before, after})
				}
			}
			if len(g.Cells) > 0 {
				d.Rates = append(d.Rates, g)
			}
		}
	}
	d.Moves = prefMoves(now, next)
	return d
}

func sameYen(a, b *int) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// prefMoves は、入る地域が変わった都道府県の、前からある受け取り方と送料区分での額の変化です。
func prefMoves(now, next shipping) []prefMove {
	var out []prefMove
	for _, m := range now.Methods {
		for _, c := range now.Classes {
			first := len(out)
			for _, p := range prefectures {
				from, to := now.zoneOf(p.Code), next.zoneOf(p.Code)
				before, after := now.yenAt(m.ID, rateCell{from, c.ID}), next.yenAt(m.ID, rateCell{to, c.ID})
				if from == to || sameYen(before, after) {
					continue
				}
				i := slices.IndexFunc(out[first:], func(o prefMove) bool { return sameYen(o.Before, before) && sameYen(o.After, after) })
				if i < 0 {
					out = append(out, prefMove{m.Name, c.Name, before, after, []int{p.Code}})
					continue
				}
				out[first+i].Codes = append(out[first+i].Codes, p.Code)
			}
		}
	}
	return out
}

func (d shippingDiff) rateCount() int {
	n := 0
	for _, g := range d.Rates {
		n += len(g.Cells)
	}
	return n
}

func (d shippingDiff) empty() bool {
	return len(d.Classes)+len(d.Zones)+len(d.Methods)+len(d.Rates) == 0
}

func rateText(yenOrNil *int) string {
	if yenOrNil == nil {
		return "なし（送れない）"
	}
	return yen(*yenOrNil)
}

func freeText(n int) string {
	if n == 0 {
		return "なし"
	}
	return yen(n) + "以上"
}

func perBoxText(n int) string {
	if n == 0 {
		return "決めない（数量によらず1箱）"
	}
	return strconv.Itoa(n)
}

// yenRange は、額の幅です。同じなら1つだけ書きます。
func yenRange(list []int) string {
	low, high := slices.Min(list), slices.Max(list)
	if low == high {
		return yen(low)
	}
	return yen(low) + "〜" + yen(high)
}

// target は、確認の文の2行目です。変える物ごとの件数を出します。
func (d shippingDiff) target() string {
	var parts []string
	for _, p := range []struct {
		label string
		n     int
	}{{"送料の表", d.rateCount()}, {"受け取り方", len(d.Methods)}, {"送料区分", len(d.Classes)}, {"地域", len(d.Zones)}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d件", p.label, p.n))
		}
	}
	return "対象: " + strings.Join(parts, "、")
}

// warnings は、確認の文の3行目の先頭に置く、損や売り逃しになりやすい変更です。クライアントは行の後ろを切ることがあるので、
// 額や名前より先に置きます。
func (d shippingDiff) warnings() []string {
	zero, stopped := 0, 0
	for _, g := range d.Rates {
		for _, c := range g.Cells {
			if c.After == nil {
				stopped++
			} else if *c.After == 0 {
				zero++
			}
		}
	}
	var out []string
	if codes := d.movedTo(func(m prefMove) bool { return m.After == nil }); len(codes) > 0 {
		out = append(out, "【送れなくなる都道府県 "+fewPrefs(codes)+"】")
	}
	if codes := d.movedTo(func(m prefMove) bool { return m.After != nil && *m.After == 0 }); len(codes) > 0 {
		out = append(out, "【送料が¥0になる都道府県 "+fewPrefs(codes)+"】")
	}
	if zero > 0 {
		out = append(out, fmt.Sprintf("【送料が¥0になる組み合わせ %d件】", zero))
	}
	if stopped > 0 {
		out = append(out, fmt.Sprintf("【送れなくなる組み合わせ %d件】", stopped))
	}
	if codes := d.movedTo(func(m prefMove) bool { return m.Before != nil && m.After != nil && *m.After != 0 }); len(codes) > 0 {
		out = append(out, "【地域が変わり送料が変わる都道府県 "+fewPrefs(codes)+"】")
	}
	return out
}

// movedTo は、地域が変わって額が変わる都道府県のうち、match に当たる組み合わせを持つものです。
func (d shippingDiff) movedTo(match func(prefMove) bool) []int {
	var codes []int
	for _, m := range d.Moves {
		if match(m) {
			codes = append(codes, m.Codes...)
		}
	}
	slices.Sort(codes)
	return slices.Compact(codes)
}

// fewPrefs は、3つまでなら名前を、多ければ数を書きます。
func fewPrefs(codes []int) string {
	if len(codes) > 3 {
		return fmt.Sprintf("%d件", len(codes))
	}
	return joinPrefs(codes, "・")
}

// rateChanges は、送料の表の額の変更の要点です。
func (d shippingDiff) rateChanges() []string {
	var added, before, after []int
	var one string
	for _, g := range d.Rates {
		for _, c := range g.Cells {
			switch {
			case c.After == nil:
			case c.Before == nil:
				added = append(added, *c.After)
			default:
				before, after = append(before, *c.Before), append(after, *c.After)
				one = fmt.Sprintf("送料 %s → %s（%sの%s・%s）", yen(*c.Before), yen(*c.After), features.MCPName(g.Method), features.MCPName(g.Class), features.MCPName(c.Zone))
			}
		}
	}
	var out []string
	switch {
	case len(after) == 1:
		out = append(out, one)
	case len(after) > 1:
		out = append(out, fmt.Sprintf("送料を変える %d件（%s → %s）", len(after), yenRange(before), yenRange(after)))
	}
	if len(added) > 0 {
		out = append(out, fmt.Sprintf("送料を新しく入れる %d件（%s）", len(added), yenRange(added)))
	}
	return out
}

// describeShipping は、確認の文の3行目と本文を作ります。本文には、変わるものを省かずに全部書きます（MCP-INV-9）。
func describeShipping(now, next shipping, d shippingDiff) (changes []string, details string) {
	changes = append(d.warnings(), d.rateChanges()...)
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	for _, m := range d.Methods {
		i := slices.IndexFunc(now.Methods, func(o ShipMethod) bool { return o.ID == m.ID })
		if i < 0 {
			changes = append(changes, "受け取り方"+features.MCPName(m.Name)+"を作成")
			how := "住所が要る、数え方: " + countingLabels[m.Counting]
			if !m.NeedsAddress {
				how = "住所は要らない、定額の送料: " + yen(m.FlatYen)
			}
			line("受け取り方の作成: %s（%s、送料無料: %s）", features.MCPName(m.Name), how, freeText(m.FreeFromYen))
			if m.Description != "" {
				line("説明:\n%s", features.MCPQuote(m.Description))
			}
			continue
		}
		old := now.Methods[i]
		line("受け取り方の編集: %s", features.MCPName(old.Name))
		change := func(label, before, after string) {
			if before != after {
				changes = append(changes, features.MCPName(old.Name)+"の"+label+" "+before+" → "+after)
				line("%s: %s → %s", label, before, after)
			}
		}
		change("定額の送料", yen(old.FlatYen), yen(m.FlatYen))
		change("送料無料", freeText(old.FreeFromYen), freeText(m.FreeFromYen))
		change("数え方", countingLabels[old.Counting], countingLabels[m.Counting])
		change("名前", features.MCPName(old.Name), features.MCPName(m.Name))
		if old.Description != m.Description {
			changes = append(changes, features.MCPName(old.Name)+"の説明")
			line("説明:\n%s", features.MCPQuote(m.Description))
		}
	}
	for _, c := range d.Classes {
		i := slices.IndexFunc(now.Classes, func(o ShipClass) bool { return o.ID == c.ID })
		if i < 0 {
			changes = append(changes, "送料区分"+features.MCPName(c.Name)+"を作成")
			line("送料区分の作成: %s（1箱に入る数: %s）", features.MCPName(c.Name), perBoxText(c.PerBox))
			continue
		}
		old := now.Classes[i]
		if old.PerBox != c.PerBox {
			changes = append(changes, features.MCPName(old.Name)+"の1箱に入る数 "+perBoxText(old.PerBox)+" → "+perBoxText(c.PerBox))
			line("送料区分の編集: %sの1箱に入る数: %s → %s", features.MCPName(old.Name), perBoxText(old.PerBox), perBoxText(c.PerBox))
		}
		if old.Name != c.Name {
			changes = append(changes, "送料区分の改名")
			line("送料区分の改名: %s → %s", features.MCPName(old.Name), features.MCPName(c.Name))
		}
	}
	made := 0
	for _, z := range d.Zones {
		i := slices.IndexFunc(now.Zones, func(o ShipZone) bool { return o.ID == z.ID })
		if i < 0 {
			made++
			line("地域の作成: %s %s", features.MCPName(z.Name), joinPrefs(z.Codes, "、"))
			continue
		}
		old := now.Zones[i]
		if old.Name != z.Name {
			line("地域の改名: %s → %s", features.MCPName(old.Name), features.MCPName(z.Name))
		}
		if !slices.Equal(old.Codes, z.Codes) {
			line("地域の都道府県: %s %s → %s", features.MCPName(z.Name), joinPrefs(old.Codes, "、"), joinPrefs(z.Codes, "、"))
		}
	}
	if made > 0 {
		changes = append(changes, fmt.Sprintf("地域を作成 %d件", made))
	}
	if n := len(d.Zones) - made; n > 0 {
		changes = append(changes, fmt.Sprintf("地域を編集 %d件", n))
	}
	for _, g := range d.Rates {
		cells := make([]string, 0, len(g.Cells))
		for _, c := range g.Cells {
			cells = append(cells, features.MCPName(c.Zone)+" "+rateText(c.Before)+" → "+rateText(c.After))
		}
		line("送料の表%sの%s: %s", features.MCPName(g.Method), features.MCPName(g.Class), strings.Join(cells, "、"))
	}
	for _, m := range d.Moves {
		line("地域が変わる都道府県の送料 %sの%s: %s %s → %s", features.MCPName(m.Method), features.MCPName(m.Class), joinPrefs(m.Codes, "、"), rateText(m.Before), rateText(m.After))
	}
	had, has := now.missingCells(), next.missingCells()
	maps.DeleteFunc(has, func(c missingCell, _ bool) bool { return had[c] })
	if len(has) > 0 {
		line("この変更で、額が無くて送れない組み合わせが%d件増えます。", len(has))
	}
	if n := next.missing() - len(has); n > 0 {
		line("前から、額が無くて送れない組み合わせが%d件あります。", n)
	}
	out, before := missingPrefectures(next.Zones), missingPrefectures(now.Zones)
	if codes := slices.DeleteFunc(slices.Clone(out), func(c int) bool { return slices.Contains(before, c) }); len(codes) > 0 {
		line("この変更で、どの地域にも入らなくなる都道府県（送れなくなる）: %s", missingLabel(codes))
	}
	if codes := slices.DeleteFunc(out, func(c int) bool { return !slices.Contains(before, c) }); len(codes) > 0 {
		line("前から、どの地域にも入っていない都道府県（送れない）: %s", missingLabel(codes))
	}
	return changes, b.String()
}

// ---- 保存 ----

// UpdateShipping は、確認の時点から設定が変わっていなければ、渡された分をまとめて保存します。1つでも保存できなければ何も変えません。
// 不変条件: SHOP-INV-89
func (s *Store) UpdateShipping(ctx context.Context, in shippingArgs, state string) (next shipping, d shippingDiff, err error) {
	err = store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		now, err := shippingOf(ctx, c)
		if err != nil {
			return err
		}
		if now.state() != state {
			return features.ErrMCPConflict
		}
		if next, err = overlayShipping(now, in); err != nil {
			return err
		}
		d = diffShipping(now, next)
		return writeShipping(ctx, c, d)
	})
	return next, d, err
}

// writeShipping は、差だけを書きます。作った行の番号（負の数）を、保存した番号に読み替えます。
func writeShipping(ctx context.Context, c *sql.Conn, d shippingDiff) error {
	classIDs, zoneIDs, methodIDs := map[int64]int64{}, map[int64]int64{}, map[int64]int64{}
	saved := func(ids map[int64]int64, id int64) int64 {
		if id < 0 {
			return ids[id]
		}
		return id
	}
	for _, k := range d.Classes {
		id, err := saveClass(ctx, c, max(k.ID, 0), k.Name, k.PerBox)
		if err != nil {
			return err
		}
		classIDs[k.ID] = id
	}
	// 都道府県を地域の間で移せるよう、変える地域の割り当てを先に全部外す
	for _, z := range d.Zones {
		if _, err := c.ExecContext(ctx, `DELETE FROM shop_zone_prefectures WHERE zone_id = ?`, z.ID); err != nil {
			return err
		}
	}
	for _, z := range d.Zones {
		id, err := saveZone(ctx, c, max(z.ID, 0), z.Name, z.Codes)
		if err != nil {
			return err
		}
		zoneIDs[z.ID] = id
	}
	for _, m := range d.Methods {
		if m.ID > 0 {
			if err := updateMethod(ctx, c, m); err != nil {
				return err
			}
			continue
		}
		id, err := createMethod(ctx, c, m)
		if err != nil {
			return err
		}
		methodIDs[m.ID] = id
	}
	for _, g := range d.Rates {
		for _, r := range g.Cells {
			method, zone, class := saved(methodIDs, r.Method), saved(zoneIDs, r.Cell.ZoneID), saved(classIDs, r.Cell.ClassID)
			var err error
			if r.After == nil {
				_, err = c.ExecContext(ctx, `DELETE FROM shop_rates WHERE method_id = ? AND zone_id = ? AND class_id = ?`, method, zone, class)
			} else {
				_, err = c.ExecContext(ctx, `INSERT INTO shop_rates (method_id, zone_id, class_id, yen) VALUES (?, ?, ?, ?)
					ON CONFLICT(method_id, zone_id, class_id) DO UPDATE SET yen = excluded.yen`, method, zone, class, *r.After)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- 道具 ----

func (f *Feature) shippingUpdateTool() features.MCPTool {
	return features.MCPTool{
		Name: "shop_shipping_update", Title: "送料の設定の変更", Description: shippingUpdateDescription, InputSchema: shippingUpdateSchema,
		Prepare: func(ctx context.Context, _ features.AgentPrincipal, args json.RawMessage) (features.MCPPlan, error) {
			var plan features.MCPPlan
			var in shippingArgs
			if err := features.MCPDecode(args, &in); err != nil {
				return plan, err
			}
			if err := features.MCPNoNull("", args, "per_box", "free_from_yen", "yen_by_zone"); err != nil {
				return plan, err
			}
			var now shipping
			// 4つの表を同じ時点で読む
			err := store.Atomic(ctx, f.store.db, func(c *sql.Conn) (err error) {
				now, err = shippingOf(ctx, c)
				return err
			})
			if err != nil {
				return plan, err
			}
			next, err := overlayShipping(now, in)
			if err != nil {
				return plan, err
			}
			d := diffShipping(now, next)
			if d.empty() {
				return plan, features.MCPInputError{Message: "今の設定と同じで、変わる所がありません。"}
			}
			if plan.Canonical, err = json.Marshal(in); err != nil {
				return plan, err
			}
			changes, details := describeShipping(now, next, d)
			plan.State = now.state()
			plan.Summary = features.MCPSummary("送料の設定を変えます。【カートと決済の送料に直ちに反映されます】", d.target(), changes, details)
			return plan, nil
		},
		Apply: func(ctx context.Context, p features.AgentPrincipal, canonical json.RawMessage, state string) (any, error) {
			var in shippingArgs
			if err := features.MCPDecode(canonical, &in); err != nil {
				return nil, err
			}
			next, d, err := f.store.UpdateShipping(ctx, in, state)
			if errors.Is(err, errDuplicateName) {
				return nil, features.MCPInputError{Message: duplicateNameText}
			}
			if err != nil {
				return nil, err
			}
			f.logShippingUpdate(p.AccountID, d)
			return map[string]any{"saved": true, "missing_rates": next.missing(), "prefectures_without_zone": prefectureNames(missingPrefectures(next.Zones))}, nil
		},
	}
}

// logShippingUpdate は、画面の操作と同じ出来事を、変えた物と作成・編集の組ごとに1行残します。
func (f *Feature) logShippingUpdate(account int64, d shippingDiff) {
	log := func(target string, created, all int) {
		if created > 0 {
			f.logSettingsOf(account, target, actionCreate)
		}
		if all > created {
			f.logSettingsOf(account, target, actionUpdate)
		}
	}
	log("class", countNew(d.Classes, func(c ShipClass) int64 { return c.ID }), len(d.Classes))
	log("zone", countNew(d.Zones, func(z ShipZone) int64 { return z.ID }), len(d.Zones))
	log("method", countNew(d.Methods, func(m ShipMethod) int64 { return m.ID }), len(d.Methods))
	log("rate", 0, len(d.Rates))
}

func countNew[T any](rows []T, idOf func(T) int64) int {
	n := 0
	for _, r := range rows {
		if idOf(r) < 0 {
			n++
		}
	}
	return n
}
