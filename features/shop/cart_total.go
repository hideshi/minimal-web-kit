package shop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"

	"minimal-web-kit/internal/web/form"
)

// カートの画面の、受け取り方・都道府県・送料と合計・ご注文の条件・同意の欄（screens.md の SCR-3。TASK-7）。
// 送料の計算は calc.go の Shipping（業務の判断）に任せ、ここは読んだ値を渡して画面の値を作る。

// カートの画面の文（screens.md の SCR-3）。
const (
	shipUnchosenText        = "受け取り方を選ぶと計算します"
	shipNotShippable        = "お送りできません"
	freeReachedText         = "送料無料の対象です。"
	stockWithMTOText        = "在庫品（受注生産の商品とまとめて発送）"
	shipTermsAddress        = "上の「カートの中身」の商品ごとの目安のとおり。ご注文の商品は、まとめて1回で発送します（受注生産の商品を含むときは、いちばん遅い目安に合わせます）。"
	stockWithAfterOrderText = "在庫品（ご注文後に用意する商品とまとめて発送）"
	shipTermsAfterOrder     = "上の「カートの中身」の商品ごとの目安のとおり。ご注文の商品は、まとめて1回で発送します（受注生産や、ご注文後に用意する商品を含むので、いちばん遅い目安に合わせます）。"
	shipTermsUnchosen       = "受け取り方を選ぶと、ここに出ます。"
	consentAcceptance       = "ご注文受付のお知らせを、電子メールでお送りします。"
	consentBoth             = "ご注文受付のお知らせと、発送のお知らせ（運送会社と送り状番号）を、電子メールでお送りします。"
	consentShipment         = "発送のお知らせ（運送会社と送り状番号）を、電子メールでお送りします。同意しなくても、ご注文いただけます。"
	consentLabelPrefix      = "上のお知らせを電子メールで受け取ることに同意します"
	noMethodsText           = "受け取り方が設定されていないため、今はご注文いただけません。"
	noTotalText             = "—"
	nothingBuyableText      = "今お求めいただける商品はありません。"
)

// cartChoice は、カートの画面で選んだ受け取り方・都道府県・同意です。保存しない。受け取り方と都道府県は、
// 計算し直した後に移る URL のクエリでも運ぶが、同意は本人がその画面で付けた印だけを使い、URL では運ばない（Q-45 の案A。CR-1）。
type cartChoice struct {
	MethodID int64
	Pref     int // 1〜47。0は選んでいない
	Consent  bool
	// ConsentKey は、送ってきた画面の同意の欄の版です（文と必須かの組。欄が無ければ空）。欄を変えたときの自動の計算し直しで、
	// 同意の欄が変わったかを見分けるのに使う（変わらなければ欄を書き戻さない。Q-46 の案A、RR-1）。保存しない
	ConsentKey string
}

// parseChoice は、フォームの値から選んだものを読みます。形の誤った値は、選んでいないものとして扱います。
// URL のクエリから読むときは choiceFromQuery を使います（同意を読まない）。
func parseChoice(v url.Values) cartChoice {
	var c cartChoice
	if id, ok := form.ID(v.Get("method")); ok {
		c.MethodID = id
	}
	if p, err := strconv.Atoi(v.Get("pref")); err == nil && prefectureName(p) != "" {
		c.Pref = p
	}
	c.Consent = v.Get("consent") == "1"
	if k := v.Get("consent_key"); len(k) <= consentKeyLen {
		c.ConsentKey = k
	}
	return c
}

// choiceFromQuery は、URL のクエリから受け取り方と都道府県だけを読みます。同意の印は URL から受けません（CR-1）。
func choiceFromQuery(v url.Values) cartChoice {
	c := parseChoice(v)
	c.Consent = false
	return c
}

// query は、受け取り方と都道府県を、計算し直した後に移る URL のクエリにします（数字だけ。同意は載せない）。
func (c cartChoice) query() string {
	v := url.Values{}
	if c.MethodID > 0 {
		v.Set("method", strconv.FormatInt(c.MethodID, 10))
	}
	if c.Pref > 0 {
		v.Set("pref", strconv.Itoa(c.Pref))
	}
	return v.Encode()
}

// shippingSettings は、送料の計算に読む設定です。
type shippingSettings struct {
	methods   []ShipMethod
	classes   map[int64]Class
	zoneOf    map[int]int64 // 都道府県 → 地域
	zoneNames map[int64]string
	rates     map[int64]map[rateCell]int
}

// ShippingSettings は、送料の計算に使う受け取り方・区分・地域・送料の表を読みます。
func (s *Store) ShippingSettings(ctx context.Context) (shippingSettings, error) {
	var out shippingSettings
	var err error
	if out.methods, err = s.Methods(ctx); err != nil {
		return out, err
	}
	classes, err := s.Classes(ctx)
	if err != nil {
		return out, err
	}
	out.classes = map[int64]Class{}
	for _, c := range classes {
		out.classes[c.ID] = Class{ID: c.ID, PerBox: c.PerBox}
	}
	zones, err := s.Zones(ctx)
	if err != nil {
		return out, err
	}
	out.zoneOf = map[int]int64{}
	out.zoneNames = map[int64]string{}
	for _, z := range zones {
		out.zoneNames[z.ID] = z.Name
		for _, code := range z.Codes {
			out.zoneOf[code] = z.ID
		}
	}
	out.rates, err = s.AllRates(ctx)
	return out, err
}

// cartTotals は、カートの画面の受け取り方から同意の欄までの値です。
type cartTotals struct {
	Methods        form.Choices
	Pref           form.Field
	ItemsTotal     string
	Shipping       string // 合計の表の送料の欄
	Total          string // 合計の表の合計の欄。計算できないときは「—」
	SummaryLine    string // 要約の箱の1行目
	SummaryShip    string // 要約の箱の送料の行
	RepeatLine     string // 「決済へ進む」の直前の1行
	FreeHint       string
	ShipTermsHead  string
	ShipTerms      string
	ShipTermsTable bool // 送料の条件が「上の表のとおり」か
	ConsentText    string
	Consent        *form.Field
	ConsentKey     string // 同意の欄の版（cartChoice の ConsentKey）

	// 決済の開始が読む値（画面には出さない）。Computed は送料と合計を計算できたか。
	Chosen          *ShipMethod
	Computed        bool
	ItemsYen        int
	ShippingYen     int
	TotalYen        int
	ZoneName        string
	ConsentRequired bool // 承諾等の通知を送る注文で、同意が要る（SHOP-INV-38）
	// Shown は、「決済へ進む」に添える、表示した時の値です（SHOP-INV-56。htmx で差し替える節の中に置く）。
	ShownMethod string
	ShownPref   string
	ShownTotal  string
}

// consentKeyLen は、同意の欄の版の長さ（16進の文字数）です。
const consentKeyLen = 16

// consentKey は、同意の欄の文と見出しから版を作ります。文か必須・任意が変われば変わります。
func consentKey(text, label string) string {
	sum := sha256.Sum256([]byte(label + "\n" + text))
	return hex.EncodeToString(sum[:])[:consentKeyLen]
}

// buildTotals は、選んだ受け取り方・都道府県で送料と合計を計算し、画面の値を作ります。行の「送れない」の文は notes に入れます。
// 不変条件: SHOP-INV-14、SHOP-INV-15、SHOP-INV-16、SHOP-INV-37、SHOP-INV-38、SHOP-INV-43、SHOP-INV-52、SHOP-INV-65
func buildTotals(cfg Config, lines []cartLine, set shippingSettings, choice cartChoice, notes map[int64]string) cartTotals {
	var t cartTotals
	var calc []Line
	var classed []ClassedLine
	count, hasMTO, hasAfterOrder := 0, false, false
	for _, l := range lines {
		calc = append(calc, Line{ItemID: l.ItemID, CartPriceYen: l.SeenPrice, PriceYen: l.PriceYen, Quantity: l.Quantity, Buyable: l.Buyable})
		if !l.Buyable {
			continue
		}
		count += l.Quantity
		hasMTO, hasAfterOrder = hasMTO || l.MadeToOrder, hasAfterOrder || l.AfterOrder != ""
		class, ok := set.classes[l.ClassID]
		if !ok {
			class = Class{ID: l.ClassID}
		}
		classed = append(classed, ClassedLine{ItemID: l.ItemID, Class: class, Quantity: l.Quantity})
	}
	items := ItemsTotal(calc)
	t.ItemsTotal = yen(items)
	t.ItemsYen = items

	// 受け取り方の選択。1つだけなら初めから選ぶ（指摘 V-5）
	var chosen *ShipMethod
	t.Methods = form.Choices{ID: "cart-method", Name: "method", Legend: "受け取り方", Required: true, Empty: noMethodsText}
	for i, m := range set.methods {
		// 1つだけなら、URL に残った番号によらず選ぶ（指摘 V-5、CR-6）
		selected := m.ID == choice.MethodID || len(set.methods) == 1
		if selected {
			chosen = &set.methods[i]
		}
		t.Methods.Options = append(t.Methods.Options, form.Option{Value: strconv.FormatInt(m.ID, 10), Label: methodLabel(m), Selected: selected})
	}
	t.Pref = form.Field{ID: "cart-pref", Name: "pref", Label: "お届け先の都道府県", Hint: "住所の要る受け取り方（宅配便など）のときだけ使います。そのときのご住所は、決済の画面で入力します。",
		Options: []form.Option{{Value: "", Label: "選んでください", Selected: choice.Pref == 0}}}
	for _, p := range prefectures {
		t.Pref.Options = append(t.Pref.Options, form.Option{Value: strconv.Itoa(p.Code), Label: p.Name, Selected: p.Code == choice.Pref})
	}

	// 送料
	computed := false
	shipping := 0
	switch {
	case count == 0:
		// 買える行が無い。送料も合計も計算しない（CR-2）
		t.Shipping = noTotalText
	case chosen == nil:
		t.Shipping = shipUnchosenText
	case chosen.NeedsAddress && choice.Pref == 0:
		t.Shipping = "お届け先の都道府県を選ぶと計算します"
	default:
		var zone *Zone
		if id, ok := set.zoneOf[choice.Pref]; ok {
			zone = &Zone{ID: id}
			if chosen.NeedsAddress {
				t.ZoneName = set.zoneNames[id]
			}
		}
		rates := RateTable{}
		for cell, y := range set.rates[chosen.ID] {
			rates[RateKey{ClassID: cell.ClassID, ZoneID: cell.ZoneID}] = y
		}
		m := Method{NeedsAddress: chosen.NeedsAddress, Counting: chosen.Counting, FlatYen: chosen.FlatYen, FreeOverYen: chosen.FreeFromYen}
		yenShip, ok, missing := Shipping(m, zone, classed, rates, items)
		if !ok {
			t.Shipping = shipNotShippable
			for _, id := range missing {
				notes[id] = "この受け取り方では" + prefectureName(choice.Pref) + "へお送りできません。"
			}
			break
		}
		computed, shipping = true, yenShip
		t.Shipping = yen(yenShip)
		if yenShip == 0 && freeShipping(m, items) {
			t.Shipping += "（送料無料）"
		} else if chosen.NeedsAddress {
			t.Shipping += "（" + prefectureName(choice.Pref) + "）"
		}
		switch {
		case chosen.FreeFromYen <= 0:
		case items >= chosen.FreeFromYen:
			t.FreeHint = freeReachedText
		default:
			t.FreeHint = "あと " + yen(chosen.FreeFromYen-items) + " で送料無料になります（" + chosen.Name + "）。"
		}
	}
	countText := strconv.Itoa(count) + "点"
	t.Chosen = chosen
	if chosen != nil {
		t.ShownMethod = strconv.FormatInt(chosen.ID, 10)
	}
	if choice.Pref > 0 {
		t.ShownPref = strconv.Itoa(choice.Pref)
	}
	if computed {
		t.Computed, t.ShippingYen, t.TotalYen = true, shipping, Total(items, shipping)
		t.ShownTotal = strconv.Itoa(t.TotalYen)
		total := yen(Total(items, shipping))
		t.Total = total
		t.SummaryLine = "合計 " + total + "（税込）・" + countText
		t.SummaryShip = "送料: " + yen(shipping)
		t.RepeatLine = "合計 " + total + "（税込・" + countText + "）"
		t.ShipTermsTable = true
	} else {
		t.Total = noTotalText
		t.SummaryLine = "商品の合計 " + t.ItemsTotal + "（税込）・" + countText
		t.SummaryShip = "送料: " + t.Shipping
		switch t.Shipping {
		case shipNotShippable:
			t.SummaryShip = "送料: お送りできません（下の表）"
		case noTotalText:
			t.SummaryShip = ""
		}
		t.RepeatLine = t.SummaryLine
		if count == 0 {
			t.SummaryLine, t.RepeatLine = nothingBuyableText, nothingBuyableText
		}
	}

	// 発送の時期（SHOP-INV-65・58）
	switch {
	case chosen == nil:
		t.ShipTermsHead, t.ShipTerms = "発送の時期", shipTermsUnchosen
	case chosen.NeedsAddress:
		t.ShipTermsHead, t.ShipTerms = "発送の時期", shipTermsAddress
		if hasAfterOrder {
			t.ShipTerms = shipTermsAfterOrder
		}
	default:
		t.ShipTermsHead, t.ShipTerms = "お受け渡しの時期", chosen.Description
	}

	// 同意の欄（SHOP-INV-37・38・43）
	acceptance := cfg.sendsAcceptance(hasMTO || hasAfterOrder)
	shipment := cfg.ShipmentMail && chosen != nil && chosen.NeedsAddress
	if acceptance || shipment {
		text, label := consentAcceptance, consentLabelPrefix+"（必須）"
		switch {
		case acceptance && shipment:
			text = consentBoth
		case !acceptance:
			text, label = consentShipment, consentLabelPrefix+"（任意）"
		}
		t.ConsentText = text + "宛先: 決済の画面で入力するメールアドレス。送り元: " + cfg.MailFrom + "（" + cfg.SellerName + "）。形式: テキストのメール。" +
			"メールアドレスは、ご注文に関するお知らせを送るためだけに使い、ほかの目的には使いません"
		t.Consent = &form.Field{ID: "cart-consent", Name: "consent", Type: "checkbox", Label: label, Required: acceptance, Checked: choice.Consent}
		t.ConsentRequired = acceptance
		t.ConsentKey = consentKey(t.ConsentText, label)
	}
	return t
}

// methodLabel は、受け取り方の選択肢の文です（名前、送料の決まり方、無料のライン、説明）。
func methodLabel(m ShipMethod) string {
	s := m.Name + "（"
	if m.NeedsAddress {
		s += "送料は地域と商品で決まります"
	} else {
		s += "送料 " + yen(m.FlatYen)
	}
	if m.FreeFromYen > 0 {
		s += "。" + yen(m.FreeFromYen) + "以上で送料無料"
	}
	s += "）"
	if m.Description != "" {
		s += " " + m.Description
	}
	return s
}
