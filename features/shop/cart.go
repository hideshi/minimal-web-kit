package shop

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/guard"
	"minimal-web-kit/internal/web/notice"
)

// カートの画面の文。screens.md の SCR-1・SCR-3 と design.md の DD-5 の文。
// 「数量は…で選んでください。」と完了の案内は実装で決めた文（verification.md の TASK-6）。
const (
	crossOriginMessage   = "お使いのブラウザでは購入できません。新しいブラウザでお試しください。"
	limitIntroMessage    = "この商品は1回のご注文で3つまでです。"
	contactAskMessage    = "4つ以上ご希望のときは、お問い合わせください。"
	unavailableMessage   = "この商品は、今はお求めいただけません。"
	lineUnavailableNote  = "今はお求めいただけません。数量を0にして外してください。"
	goneItemTitle        = "取り扱いを終えた商品"
	addQuantityMessage   = "数量は1から3で選んでください。"
	cartQuantityMessage  = "数量は0から3で選んでください。"
	cartFormMessage      = "送られた内容を読めませんでした。カートを開き直してください。"
	maxCartFormBytes     = 16 << 10
	maxCartFormLines     = 200
	maxPostedPriceDigits = 7
)

// cartMessages は、カートの完了の案内です。
var cartMessages = notice.Messages{"added": "カートに入れました。", "updated": "カートを更新しました。"}

// limitText は、上限の数量のエラーの文です（SCR-1。カートの画面では今の数だけを言う）。
func limitText(inCart int, fromCart bool) string {
	switch {
	case fromCart:
		return limitIntroMessage + "カートに" + strconv.Itoa(inCart) + "つ入っています。"
	case inCart >= maxQuantity:
		return limitIntroMessage + "カートに" + strconv.Itoa(inCart) + "つ入っているので、これ以上は入れられません。"
	case inCart > 0:
		return limitIntroMessage + "カートに" + strconv.Itoa(inCart) + "つ入っているので、あと" + strconv.Itoa(maxQuantity-inCart) + "つまで入れられます。"
	default:
		return limitIntroMessage
	}
}

// parseQuantity は、数量の欄の値を読みます。半角の数字でなければ ok が false（形の誤り。DD-10 の G-4）です。
// 範囲は呼ぶ側が上限の規則で確かめます（形の誤りと上限の誤りを分ける。TC-193）。
func parseQuantity(raw string) (n int, ok bool) {
	if raw == "" || len(raw) > 2 || strings.TrimLeft(raw, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil
}

// rejectForeign は、出どころの違う公開の POST を 403 で拒み、記録を1行残します（DD-10 の G-1、L-15）。
// 不変条件: SHOP-INV-21
func (f *Feature) rejectForeign(w http.ResponseWriter, r *http.Request, route string) bool {
	if guard.SameOrigin(r, f.cfg.Origin) {
		return false
	}
	f.forbid(w, r, route)
	return true
}

func (f *Feature) forbid(w http.ResponseWriter, r *http.Request, route string) {
	f.logger.Info("shop request rejected", web.RequestIDAttr(w), slog.String("route", route))
	f.renderMessage(w, r, http.StatusForbidden, "購入できません", crossOriginMessage)
}

// handleAdd は、カタログの詳細の「カートに入れる」を受けます（POST /cart/items）。
// 匿名のセッションを作るのはここだけです（DD-10 の G-2）。
// 不変条件: SHOP-INV-3、SHOP-INV-6、SHOP-INV-8、SHOP-INV-21
func (f *Feature) handleAdd(w http.ResponseWriter, r *http.Request) {
	if f.rejectForeign(w, r, "POST /cart/items") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCartFormBytes)
	if err := r.ParseForm(); err != nil {
		f.renderMessage(w, r, http.StatusBadRequest, "カートに入れられませんでした", addQuantityMessage)
		return
	}
	itemID, okID := form.ID(r.PostForm.Get("item_id"))
	qty, okQty := parseQuantity(r.PostForm.Get("quantity"))
	if !okID || !okQty {
		f.renderMessage(w, r, http.StatusBadRequest, "カートに入れられませんでした", addQuantityMessage)
		return
	}
	now := f.now()
	price, err := purchasablePrice(r.Context(), f.store.db, itemID, now)
	if errors.Is(err, errUnavailable) {
		f.renderMessage(w, r, http.StatusOK, "カートに入れられませんでした", unavailableMessage)
		return
	}
	if err != nil {
		f.cartFail(w, err)
		return
	}
	owner := web.GetOwnerID(r.Context())
	if qty < 1 || qty > maxQuantity {
		inCart := 0
		if owner != "" {
			if inCart, err = f.store.CartQuantity(r.Context(), string(owner), itemID); err != nil {
				f.cartFail(w, err)
				return
			}
		}
		f.renderLimit(w, r, itemID, price, qty, inCart)
		return
	}
	if owner == "" {
		if owner, _, err = f.sm.EnsureSession(w, r); err != nil {
			f.cartFail(w, err)
			return
		}
	}
	var limit *limitError
	switch err := f.store.AddToCart(r.Context(), string(owner), itemID, qty, now); {
	case errors.As(err, &limit):
		f.renderLimit(w, r, itemID, price, qty, limit.InCart)
	case errors.Is(err, errUnavailable):
		f.renderMessage(w, r, http.StatusOK, "カートに入れられませんでした", unavailableMessage)
	case err != nil:
		f.cartFail(w, err)
	default:
		notice.Redirect(w, r, "/cart", "added")
	}
}

// renderLimit は、上限を超えたときの購入の欄を、数量のエラーつきで出します（SCR-1 の上限の状態）。
func (f *Feature) renderLimit(w http.ResponseWriter, r *http.Request, itemID int64, price, qty, inCart int) {
	title, err := f.store.ItemTitle(r.Context(), itemID)
	if err != nil {
		f.cartFail(w, err)
		return
	}
	options := quantityOptions(1, maxQuantity, qty)
	data := map[string]any{
		"Title":    title,
		"ItemHref": "/catalog/" + strconv.FormatInt(itemID, 10),
		"ItemID":   itemID,
		"Price":    yen(price),
		"Quantity": form.Field{ID: "cart-qty", Name: "quantity", Label: "数量", Options: options, Error: limitText(inCart, false)},
		"Ask":      f.contactAsk(),
	}
	f.renderCartPage(w, r, http.StatusOK, "cart_add.html", data)
}

// contactAsk は、お問い合わせが有効なときだけ、4つ以上の相談の行き先を返します（SCR-1 の AC-6）。
func (f *Feature) contactAsk() *web.ContactLink {
	return f.ContactTarget()
}

// quantityOptions は、from から to までの数量の選択肢です。0 は「カートから外す」と書きます。
func quantityOptions(from, to, selected int) []form.Option {
	var out []form.Option
	for q := from; q <= to; q++ {
		label := strconv.Itoa(q)
		if q == 0 {
			label = "0（カートから外す）"
		}
		out = append(out, form.Option{Value: strconv.Itoa(q), Label: label, Selected: q == selected})
	}
	return out
}

// cartRow は、カートの表の1行です。
type cartRow struct {
	ItemID     int64
	Title      string
	Href       string // 公開中の項目だけ詳細へリンクする
	Buyable    bool
	UnitPrice  string
	Subtotal   string
	OldPrice   string // 価格が変わったとき、前の単価
	LeadTime   string
	Quantity   form.Field
	PriceInput int // 今の単価（見せた価格として送り返す）。0なら送らない
	Error      string
}

// cartView は、カートの画面の値です。
type cartView struct {
	Rows       []cartRow
	ItemsTotal string
	Count      int
	CSRFToken  string
}

// buildCart は、カートの行から画面の値を作ります。errs は行ごとの数量のエラー、posted は送られた数量です。
// 不変条件: SHOP-INV-10、SHOP-INV-11、SHOP-INV-52
func buildCart(lines []cartLine, errs map[int64]string) cartView {
	var v cartView
	var calc []Line
	for _, l := range lines {
		id := strconv.FormatInt(l.ItemID, 10)
		row := cartRow{ItemID: l.ItemID, Title: l.Title, Buyable: l.Buyable, Error: errs[l.ItemID]}
		if !l.Exists {
			row.Title = goneItemTitle
		}
		if l.Exists && l.Published {
			row.Href = "/catalog/" + id
		}
		field := form.Field{ID: "qty-" + id, Name: "qty-" + id, Label: "数量（" + row.Title + "）", LabelHidden: true, Error: row.Error}
		if l.Buyable {
			row.UnitPrice = yen(l.PriceYen)
			row.Subtotal = yen(LineSubtotal(l.PriceYen, l.Quantity))
			row.PriceInput = l.PriceYen
			if l.SeenPrice != l.PriceYen {
				row.OldPrice = yen(l.SeenPrice)
			}
			if l.MadeToOrder {
				row.LeadTime = l.LeadTime
			}
			field.Options = quantityOptions(0, maxQuantity, l.Quantity)
			v.Count += l.Quantity
		} else {
			row.Subtotal = "—"
			field.Options = []form.Option{{Value: strconv.Itoa(l.Quantity), Label: strconv.Itoa(l.Quantity), Selected: true}, {Value: "0", Label: "0（カートから外す）"}}
		}
		row.Quantity = field
		v.Rows = append(v.Rows, row)
		calc = append(calc, Line{ItemID: l.ItemID, CartPriceYen: l.SeenPrice, PriceYen: l.PriceYen, Quantity: l.Quantity, Buyable: l.Buyable})
	}
	v.ItemsTotal = yen(ItemsTotal(calc))
	return v
}

// handleCart は、カートの画面を出します（GET /cart）。Cookie が無ければ空のカートで、セッションを作りません（SHOP-INV-8）。
// 不変条件: SHOP-INV-7、SHOP-INV-8
func (f *Feature) handleCart(w http.ResponseWriter, r *http.Request) {
	f.showCart(w, r, http.StatusOK, nil, cartMessages.From(r), "")
}

func (f *Feature) showCart(w http.ResponseWriter, r *http.Request, status int, errs map[int64]string, notice, formError string) {
	var lines []cartLine
	if owner := web.GetOwnerID(r.Context()); owner != "" {
		var err error
		if lines, err = f.store.CartLines(r.Context(), string(owner), f.now()); err != nil {
			f.cartFail(w, err)
			return
		}
	}
	v := buildCart(lines, errs)
	v.CSRFToken = web.GetCSRFToken(r.Context())
	var ask *web.ContactLink
	for _, msg := range errs {
		if strings.HasPrefix(msg, limitIntroMessage) {
			ask = f.contactAsk()
		}
	}
	f.renderCartPage(w, r, status, "cart.html", map[string]any{"Title": "カート", "Cart": v, "Notice": notice, "FormError": formError, "Ask": ask})
}

// handleUpdate は、カートの画面の数量を受けます（POST /cart）。0 の行は外します。所有者のカートにある行だけを変えます。
// 不変条件: SHOP-INV-6、SHOP-INV-7、SHOP-INV-10、SHOP-INV-21
func (f *Feature) handleUpdate(w http.ResponseWriter, r *http.Request) {
	const route = "POST /cart"
	if f.rejectForeign(w, r, route) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCartFormBytes)
	if err := r.ParseForm(); err != nil {
		f.showCart(w, r, http.StatusBadRequest, nil, "", cartFormMessage)
		return
	}
	owner := web.GetOwnerID(r.Context())
	if owner == "" {
		// カートが無い（Cookie が無いか失効した）。変えるものが無いので、空のカートを開き直させる
		http.Redirect(w, r, "/cart", http.StatusSeeOther)
		return
	}
	if token := r.PostForm.Get("csrf_token"); token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(web.GetCSRFToken(r.Context()))) != 1 {
		f.forbid(w, r, route)
		return
	}
	changes, errs, ok := parseCartForm(r.PostForm)
	if !ok {
		f.showCart(w, r, http.StatusBadRequest, nil, "", cartFormMessage)
		return
	}
	if len(errs) > 0 {
		// 上限を超える数量は、今カートにある数を添えて戻す（何も変えない）
		for id := range errs {
			inCart, err := f.store.CartQuantity(r.Context(), string(owner), id)
			if err != nil {
				f.cartFail(w, err)
				return
			}
			errs[id] = limitText(inCart, true)
		}
		f.showCart(w, r, http.StatusOK, errs, "", "")
		return
	}
	if err := f.store.UpdateCart(r.Context(), string(owner), changes, f.now()); err != nil {
		f.cartFail(w, err)
		return
	}
	http.Redirect(w, r, notice.URL("/cart", "updated")+"#cart-total", http.StatusSeeOther)
}

// parseCartForm は、qty-{項目} と price-{項目} の組を読みます。形の誤りは ok が false、範囲の外（4以上）は errs に入れます。
func parseCartForm(posted map[string][]string) (changes []cartChange, errs map[int64]string, ok bool) {
	errs = map[int64]string{}
	for key, values := range posted {
		raw, isQty := strings.CutPrefix(key, "qty-")
		if !isQty {
			continue
		}
		id, okID := form.ID(raw)
		if !okID || len(values) != 1 || len(changes) >= maxCartFormLines {
			return nil, nil, false
		}
		qty, okQty := parseQuantity(values[0])
		if !okQty {
			return nil, nil, false
		}
		if qty > maxQuantity {
			errs[id] = cartQuantityMessage
			continue
		}
		ch := cartChange{ItemID: id, Quantity: qty}
		if prices := posted["price-"+raw]; len(prices) > 0 {
			p := prices[0]
			if len(prices) != 1 || p == "" || len(p) > maxPostedPriceDigits || strings.TrimLeft(p, "0123456789") != "" {
				return nil, nil, false
			}
			ch.ShownPrice, _ = strconv.Atoi(p)
		}
		changes = append(changes, ch)
	}
	return changes, errs, true
}

// renderMessage は、短い文だけの画面を出します（出どころの違い・形の誤り・買えない項目）。項目の名前は出しません。
func (f *Feature) renderMessage(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	f.renderCartPage(w, r, status, "cart_message.html", map[string]any{"Title": title, "Message": message})
}

// renderCartPage は、カートの画面を、サイトのレイアウトで描きます。応答は保存させません（DD-10 の G-8）。
func (f *Feature) renderCartPage(w http.ResponseWriter, r *http.Request, status int, page string, data map[string]any) {
	data["NoIndex"] = true
	data["CanonicalPath"] = "/cart"
	f.AddNavigation(data)
	if f.layout.Data != nil {
		f.layout.Data(data)
	}
	var b bytes.Buffer
	if err := f.publicPages[page].ExecuteTemplate(&b, "layout", data); err != nil {
		f.cartFail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}

// cartFail は、DB に届かないなどの技術の障害です。内部の情報を出しません。
func (f *Feature) cartFail(w http.ResponseWriter, err error) {
	if store.Busy(err) {
		web.WriteBusy(w)
		return
	}
	f.logger.Error("shop cart failed", web.RequestIDAttr(w))
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// now は今の時刻（UNIX 秒）です。
func (f *Feature) now() int64 {
	if f.clock != nil {
		return f.clock().Unix()
	}
	return time.Now().Unix()
}
