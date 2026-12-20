package shop

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
)

//go:embed views/*.html
var viewsFS embed.FS

// 項目の販売条件の欄の誤りの文（screens.md の SCR-6）。
const (
	priceFormatMessage   = "カンマや「円」を付けず、半角の数字だけで入れてください（1〜9,999,999）。"
	priceRangeMessage    = "価格は1から9,999,999までで入れてください。"
	leadRequiredMessage  = "受注生産の商品は、発送までの目安を入れてください。"
	leadTooLongMessage   = "発送までの目安は200文字以内で、改行を含めずに入れてください。"
	classMessage         = "送料区分は一覧から選んでください。"
	maxQuantityMessage   = "1から10までの半角の数字で入れてください。空なら3つまでです。"
	maxQuantityHint      = "1つのご注文で買える数です。空なら3つまで。1〜10の半角の数字で入れます。"
	maxPriceYen          = 9999999
	maxLeadTimeRunes     = 200
	madeToOrderHintPlain = "支払いの後に作る商品です。"
)

// itemTerms は、項目の販売条件です（ENT-1）。PriceYen が0なら価格は空（売らない）。
type itemTerms struct {
	PriceYen    int
	MadeToOrder bool
	LeadTime    string
	ClassID     int64 // 0なら既定の区分（class_id は NULL）
	MaxQuantity int   // 1回の注文の上限。0なら決めていない（上限は defaultMaxQuantity）
}

// 1回の注文の上限（SHOP-INV-6。Q-44）。決めていない項目は defaultMaxQuantity。
const (
	defaultMaxQuantity = 3
	maxMaxQuantity     = 10
)

// limitOf は、上限の列の値（0は決めていない）から、その項目の上限を返します。
func limitOf(stored int) int {
	if stored <= 0 {
		return defaultMaxQuantity
	}
	return stored
}

// parseMaxQuantity は、上限の欄の値を検査します。空なら0（決めていない）を返します。
// 不変条件: SHOP-INV-6
func parseMaxQuantity(raw string) (int, *features.CatalogFieldError) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	if len(raw) > 2 || strings.TrimLeft(raw, "0123456789") != "" {
		return 0, &features.CatalogFieldError{Field: "max_quantity", Message: maxQuantityMessage}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maxMaxQuantity {
		return 0, &features.CatalogFieldError{Field: "max_quantity", Message: maxQuantityMessage}
	}
	return n, nil
}

// parsePrice は、価格の欄の値を検査します。空なら0（売らない）を返します。
// 不変条件: SHOP-INV-1
func parsePrice(raw string) (int, *features.CatalogFieldError) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, &features.CatalogFieldError{Field: "price", Message: priceFormatMessage}
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maxPriceYen {
		return 0, &features.CatalogFieldError{Field: "price", Message: priceRangeMessage}
	}
	return n, nil
}

// parseItemTerms は、カタログの作成・編集の画面から送られた販売条件を検査します。
// 不変条件: SHOP-INV-1、SHOP-INV-5、SHOP-INV-6
func parseItemTerms(posted url.Values) (itemTerms, *features.CatalogFieldError) {
	var t itemTerms
	var invalid *features.CatalogFieldError
	if t.PriceYen, invalid = parsePrice(posted.Get("price")); invalid != nil {
		return t, invalid
	}
	t.MadeToOrder = posted.Get("made_to_order") == "1"
	lead, err := form.Line(posted.Get("lead_time"), maxLeadTimeRunes, false)
	if err != nil {
		return t, &features.CatalogFieldError{Field: "lead_time", Message: leadTooLongMessage}
	}
	t.LeadTime = strings.TrimSpace(lead) // 全角の空白も除く（unicode.IsSpace）
	if t.MadeToOrder && t.LeadTime == "" {
		return t, &features.CatalogFieldError{Field: "lead_time", Message: leadRequiredMessage}
	}
	if t.MaxQuantity, invalid = parseMaxQuantity(posted.Get("max_quantity")); invalid != nil {
		return t, invalid
	}
	return t, nil
}

// yen は、金額を「¥5,000」の形にします。
func yen(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	b.WriteString("¥")
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// catalogExtension は、カタログの項目に販売条件の欄を足す拡張です。カタログは物販を知らず、この口を通して呼びます。
type catalogExtension struct {
	store     *Store
	views     *template.Template
	stockLead string // 在庫品の発送の目安（S-6）
}

func newCatalogExtension(store *Store, stockLead string) (*catalogExtension, error) {
	views, err := web.ParseWithComponents(viewsFS, "views/item_card.html", "views/item_detail.html")
	if err != nil {
		return nil, err
	}
	return &catalogExtension{store: store, views: views, stockLead: stockLead}, nil
}

func (*catalogExtension) ExtensionName() string { return "shop" }

// ItemFieldset は、作成・編集の画面の「販売」の欄の組です（SCR-6）。送料区分は選択（select）で、既定の区分が先頭です。
func (e *catalogExtension) ItemFieldset(ctx context.Context, itemID int64, posted url.Values, invalid *features.CatalogFieldError) (features.CatalogFieldset, error) {
	price, mto, lead, class, maxQty := "", false, "", "", ""
	if posted != nil {
		price, mto, lead, class, maxQty = posted.Get("price"), posted.Get("made_to_order") == "1", posted.Get("lead_time"), posted.Get("class_id"), posted.Get("max_quantity")
	} else if itemID > 0 {
		t, err := e.store.ItemTerms(ctx, itemID)
		if err != nil {
			return features.CatalogFieldset{}, err
		}
		if t.PriceYen > 0 {
			price = strconv.Itoa(t.PriceYen)
		}
		mto, lead = t.MadeToOrder, t.LeadTime
		if t.ClassID > 0 {
			class = strconv.FormatInt(t.ClassID, 10)
		}
		if t.MaxQuantity > 0 {
			maxQty = strconv.Itoa(t.MaxQuantity)
		}
	}
	classes, err := e.store.Classes(ctx)
	if err != nil {
		return features.CatalogFieldset{}, err
	}
	var options []form.Option
	for _, c := range classes {
		id := strconv.FormatInt(c.ID, 10)
		label := c.Name
		if c.IsDefault {
			label += "（既定）"
		}
		options = append(options, form.Option{Value: id, Label: label, Selected: id == class || (class == "" && c.IsDefault)})
	}
	fieldError := func(name string) string {
		if invalid != nil && invalid.Field == name {
			return invalid.Message
		}
		return ""
	}
	return features.CatalogFieldset{Legend: "販売", Fields: []form.Field{
		{ID: "item-price", Name: "price", Label: "価格", Optional: true, Value: price, MaxLength: 7, Error: fieldError("price"), Hint: "税込の円。空にすると販売しません。"},
		{ID: "item-made-to-order", Name: "made_to_order", Label: "受注生産", Type: "checkbox", Checked: mto, Hint: madeToOrderHintPlain},
		{ID: "item-lead-time", Name: "lead_time", Label: "発送までの目安（受注生産のとき必須）", Value: lead, MaxLength: maxLeadTimeRunes, Error: fieldError("lead_time"), Hint: "期間か期限で書きます。例: 入金から3週間以内に発送"},
		{ID: "item-class", Name: "class_id", Label: "送料区分", Options: options, Error: fieldError("class_id"), Hint: "送料の表で、この区分の額を使います。区分は「送料の管理」の「送料区分の管理」で足します。"},
		{ID: "item-max-quantity", Name: "max_quantity", Label: "1回のご注文の上限", Optional: true, Value: maxQty, MaxLength: 2, Error: fieldError("max_quantity"), Hint: maxQuantityHint},
	}}, nil
}

// ParseItem は、販売条件と送料区分を検査します。送料区分は、ある区分の識別子だけを受け付けます（空は既定の区分）。
func (e *catalogExtension) ParseItem(ctx context.Context, posted url.Values) (any, error) {
	t, invalid := parseItemTerms(posted)
	if invalid != nil {
		return nil, invalid
	}
	if raw := strings.TrimSpace(posted.Get("class_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, &features.CatalogFieldError{Field: "class_id", Message: classMessage}
		}
		ok, err := e.store.ClassExists(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, &features.CatalogFieldError{Field: "class_id", Message: classMessage}
		}
		t.ClassID = id
	}
	return t, nil
}

// SaveItem は、カタログの項目と同じトランザクションで販売条件を書きます（CATALOG-INV-4 の範囲を広げた所）。
func (e *catalogExtension) SaveItem(ctx context.Context, c *sql.Conn, itemID int64, value any) error {
	t, ok := value.(itemTerms)
	if !ok {
		return errUnexpectedValue
	}
	return e.store.SaveItemTerms(ctx, c, itemID, t)
}

// itemView は、公開の画面に出す販売条件です。StockLead は、受注生産でない項目の発送の目安（S-6。SHOP-INV-54）です。
type itemView struct {
	ItemID      int64
	Price       string
	MadeToOrder bool
	LeadTime    string
	StockLead   string
	Quantity    form.Field // 上限が1なら選択肢が無く、詳細は数量1を隠して送る
}

// detailQuantity は、詳細の数量の選択（1〜上限）です。上限が1なら選択肢を持ちません（数量の欄を出さない。Q-44）。
func detailQuantity(limit, selected int) form.Field {
	f := form.Field{ID: "cart-qty", Name: "quantity", Label: "数量"}
	if limit > 1 {
		f.Options = quantityOptions(1, limit, selected)
	}
	return f
}

// ItemViews は、価格のある項目にだけ、カードの価格と詳細の「購入」の節を返します（SHOP-INV-2・3）。
// 公開中かどうかはカタログが決める（カタログは公開中の項目だけを渡す）。
func (e *catalogExtension) ItemViews(ctx context.Context, itemIDs []int64) (map[int64]features.CatalogItemView, error) {
	terms, err := e.store.ItemTermsFor(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]features.CatalogItemView{}
	for id, t := range terms {
		if t.PriceYen <= 0 {
			continue
		}
		v := itemView{ItemID: id, Price: yen(t.PriceYen), MadeToOrder: t.MadeToOrder, LeadTime: t.LeadTime, StockLead: e.stockLead,
			Quantity: detailQuantity(limitOf(t.MaxQuantity), 1)}
		card, err := e.render("item_card", v)
		if err != nil {
			return nil, err
		}
		detail, err := e.render("item_detail", v)
		if err != nil {
			return nil, err
		}
		out[id] = features.CatalogItemView{Card: card, Detail: detail}
	}
	return out, nil
}

func (e *catalogExtension) render(name string, v itemView) (template.HTML, error) {
	var b bytes.Buffer
	if err := e.views.ExecuteTemplate(&b, name, v); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil // html/template で描いた値
}

// ItemFacts は、MCP の読み取りの道具に足す欄です（DD-11）。一覧は価格だけ、詳細は価格・送料区分の名前・受注生産の印・目安・1回の注文の上限。
// 価格が空なら price_yen を省く。注文と届け先は返さない。
func (e *catalogExtension) ItemFacts(ctx context.Context, itemIDs []int64, detail bool) (map[int64]map[string]any, error) {
	terms, err := e.store.ItemTermsFor(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]any{}
	for id, t := range terms {
		facts := map[string]any{}
		if t.PriceYen > 0 {
			facts["price_yen"] = t.PriceYen
		}
		if detail {
			if t.ClassName != "" {
				facts["shipping_class"] = t.ClassName
			}
			facts["made_to_order"] = t.MadeToOrder
			facts["lead_time"] = t.LeadTime
			facts["max_quantity"] = limitOf(t.MaxQuantity)
		}
		if len(facts) > 0 {
			out[id] = facts
		}
	}
	return out, nil
}
