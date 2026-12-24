package shop

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"fmt"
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
// 「数量は…選んでください。」と完了の案内と、上限の違う行が2つ以上のときのお問い合わせの文は、
// 実装で決めた文（verification.md の TASK-6・TASK-21）。
const (
	crossOriginMessage   = "お使いのブラウザでは購入できません。新しいブラウザでお試しください。"
	staleCartMessage     = "カートの画面が古くなっています。カートを開き直してから、もう一度お試しください。"
	unavailableMessage   = "この商品は、今はお求めいただけません。"
	soldOutAddMessage    = "売り切れのため、カートに入れられませんでした。"
	lineSoldOutNote      = "売り切れました。「カートから外す」を押してください。"
	lineUnavailableNote  = "今はお求めいただけません。「カートから外す」を押してください。"
	goneItemTitle        = "取り扱いを終えた商品"
	addQuantityMessage   = "数量は選択肢から選んでください。"
	contactAskMixed      = "上限より多くご希望のときは、お問い合わせください。"
	cartFormMessage      = "送られた内容を読めませんでした。カートを開き直してください。"
	maxCartFormBytes     = 16 << 10
	maxCartFormLines     = 200
	maxPostedPriceDigits = 7
)

// cartMessages は、カートの完了の案内です。
var cartMessages = notice.Messages{"added": "カートに入れました。", "updated": "カートを更新しました。", cartRemoved: "商品をカートから外しました。"}

// cartRemoved は、商品を1つ外したときの案内の名前です。
const cartRemoved = "removed"

// limitIntro は、上限の案内の最初の文です（SCR-1。数はその商品の上限。Q-44）。
func limitIntro(limit int) string {
	return fmt.Sprintf("この商品は1回のご注文で%dつまでです。", limit)
}

// contactAskText は、上限より多い数の相談をお問い合わせへ案内する文です（数は上限に1を足した数）。
func contactAskText(limit int) string {
	return fmt.Sprintf("%dつ以上ご希望のときは、お問い合わせください。", limit+1)
}

// overLimitNote は、運営者が上限を下げた後に、上限より多い行に出す案内です（SCR-3。SHOP-INV-70）。
func overLimitNote(limit int) string {
	return fmt.Sprintf("この商品は1回のご注文で%dつまでになりました。数量を%d以下にしてください。", limit, limit)
}

// text は、上限を超えたときのエラーの文です。
func (e limitError) text(fromCart bool) string {
	if e.ByStock {
		return leftText(e.Limit, e.InCart, fromCart)
	}
	return limitText(e.Limit, e.InCart, fromCart)
}

// limitText は、上限の数量のエラーの文です（SCR-1。カートの画面では今の数だけを言う）。
func limitText(limit, inCart int, fromCart bool) string {
	switch {
	case fromCart:
		return limitIntro(limit) + "カートに" + strconv.Itoa(inCart) + "つ入っています。"
	case inCart >= limit:
		return limitIntro(limit) + "カートに" + strconv.Itoa(inCart) + "つ入っているので、これ以上は入れられません。"
	case inCart > 0:
		return limitIntro(limit) + "カートに" + strconv.Itoa(inCart) + "つ入っているので、あと" + strconv.Itoa(limit-inCart) + "つまで入れられます。"
	default:
		return limitIntro(limit)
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
	f.reject(w, r, route, "購入できません", crossOriginMessage)
}

// reject は、公開の POST を 403 で拒み、記録を1行残します。
func (f *Feature) reject(w http.ResponseWriter, r *http.Request, route, title, message string) {
	f.logger.Info("shop request rejected", web.RequestIDAttr(w), slog.String("route", route))
	f.renderMessage(w, r, http.StatusForbidden, title, message)
}

// handleAdd は、カタログの詳細の「カートに入れる」を受けます（POST /cart/items）。
// 匿名のセッションを作るのはここだけです（DD-10 の G-2）。
// 不変条件: SHOP-INV-3、SHOP-INV-6、SHOP-INV-8、SHOP-INV-21、SHOP-INV-80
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
	owner := web.GetOwnerID(r.Context())
	item, err := purchasable(r.Context(), f.store.db, itemID, string(owner), now)
	if err != nil {
		f.addFail(w, r, itemID, item.Price, err)
		return
	}
	if qty < 1 || qty > item.Limit {
		inCart := 0
		if owner != "" {
			if inCart, err = f.store.CartQuantity(r.Context(), string(owner), itemID); err != nil {
				f.cartFail(w, err)
				return
			}
		}
		f.renderLimit(w, r, itemID, item.Price, limitError{InCart: inCart, Limit: item.Limit, ByStock: item.ByStock}, qty)
		return
	}
	if owner == "" {
		if owner, _, err = f.sm.EnsureSession(w, r); err != nil {
			f.cartFail(w, err)
			return
		}
	}
	var over *limitError
	switch err := f.store.AddToCart(r.Context(), string(owner), itemID, qty, now); {
	case errors.As(err, &over):
		f.renderLimit(w, r, itemID, item.Price, *over, qty)
	case err != nil:
		f.addFail(w, r, itemID, item.Price, err)
	default:
		notice.Redirect(w, r, "/cart", "added")
	}
}

// addFail は、カートに入れられなかった理由（買えない、売り切れ、技術の障害）を出します。
// 売り切れなら、価格と「売り切れ」だけの購入の節を、知らせつきで出します（SCR-1）。
func (f *Feature) addFail(w http.ResponseWriter, r *http.Request, itemID int64, price int, err error) {
	switch {
	case errors.Is(err, errUnavailable):
		f.renderMessage(w, r, http.StatusOK, "カートに入れられませんでした", unavailableMessage)
	case errors.Is(err, errSoldOut):
		title, terr := f.store.ItemTitle(r.Context(), itemID)
		if terr != nil {
			f.cartFail(w, terr)
			return
		}
		f.renderCartPage(w, r, http.StatusOK, "cart_add.html", map[string]any{"Title": title, "ItemHref": "/catalog/" + strconv.FormatInt(itemID, 10), "Price": yen(price), "SoldOut": soldOutAddMessage})
	default:
		f.cartFail(w, err)
	}
}

// renderLimit は、上限を超えたときの購入の欄を、数量のエラーつきで出します（SCR-1 の上限の状態）。
// 上限が1の商品は数量の欄を出さず、文を欄の外に出します。
func (f *Feature) renderLimit(w http.ResponseWriter, r *http.Request, itemID int64, price int, over limitError, qty int) {
	title, err := f.store.ItemTitle(r.Context(), itemID)
	if err != nil {
		f.cartFail(w, err)
		return
	}
	quantity := detailQuantity(over.Limit, qty)
	text := over.text(false)
	data := map[string]any{
		"Title":    title,
		"ItemHref": "/catalog/" + strconv.FormatInt(itemID, 10),
		"ItemID":   itemID,
		"Price":    yen(price),
	}
	if !over.ByStock {
		data["Ask"] = f.contactAsk(contactAskText(over.Limit))
	}
	if quantity.Options != nil {
		quantity.Error = text
	} else {
		data["LimitError"] = text
	}
	data["Quantity"] = quantity
	f.renderCartPage(w, r, http.StatusOK, "cart_add.html", data)
}

// contactAskView は、上限より多い数の相談の行き先と文です。
type contactAskView struct {
	web.ContactLink
	Text string
}

// contactAsk は、お問い合わせが有効なときだけ、上限より多い数の相談の行き先を返します（SCR-1 の AC-6）。
func (f *Feature) contactAsk(text string) *contactAskView {
	link := f.ContactTarget()
	if link == nil {
		return nil
	}
	return &contactAskView{ContactLink: *link, Text: text}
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
	LeadNote   string // 行ごとの発送の目安（受注生産の目安か、在庫品の目安。SHOP-INV-54・65）
	ShipNote   string // 選んだ受け取り方と都道府県では送れない行の文（SHOP-INV-14）
	NoteID     string // 行の誤りの文の id の頭（数量の欄の aria-describedby に結ぶ。CR-3）
	Quantity   form.Field
	ShownQty   int    // 表示した時の数量（「決済へ進む」で今のカートと比べる。SHOP-INV-56）
	PriceInput int    // 今の単価（見せた価格として送り返す）。0なら送らない
	OverNote   string // 上限を下げた後に上限より多い行・売れる数より多い行・買えない行の案内（SHOP-INV-70・80）
	Error      string
}

// cartView は、カートの画面の値です。
type cartView struct {
	Rows       []cartRow
	ItemsTotal string
	Count      int
	CSRFToken  string
	Totals     cartTotals
	LegalPath  string
}

// buildCart は、カートの行から画面の値を作ります。errs は行ごとの数量のエラー、posted は送られた数量です。
// 不変条件: SHOP-INV-6、SHOP-INV-10、SHOP-INV-11、SHOP-INV-52、SHOP-INV-70、SHOP-INV-80
func buildCart(lines []cartLine, errs map[int64]string, stockLead string) cartView {
	var v cartView
	var calc []Line
	hasMTO := false
	for _, l := range lines {
		hasMTO = hasMTO || (l.Buyable && l.MadeToOrder)
	}
	for _, l := range lines {
		id := strconv.FormatInt(l.ItemID, 10)
		row := cartRow{ItemID: l.ItemID, Title: l.Title, Buyable: l.Buyable, Error: errs[l.ItemID], ShownQty: l.Quantity}
		if !l.Exists {
			row.Title = goneItemTitle
		}
		if l.Exists && l.Published {
			row.Href = "/catalog/" + id
		}
		row.NoteID = "qty-" + id + "-note"
		field := form.Field{ID: "qty-" + id, Name: "qty-" + id, Label: "数量（" + row.Title + "）", LabelHidden: true, Error: row.Error}
		if l.Buyable {
			row.UnitPrice = yen(l.PriceYen)
			row.Subtotal = yen(LineSubtotal(l.PriceYen, l.Quantity))
			row.PriceInput = l.PriceYen
			if l.SeenPrice != l.PriceYen {
				row.OldPrice = yen(l.SeenPrice)
			}
			switch {
			case l.MadeToOrder:
				row.LeadNote = "受注生産: " + l.LeadTime
			case hasMTO:
				row.LeadNote = stockWithMTOText
			default:
				row.LeadNote = "在庫品: " + stockLead
			}
			// 上限より多い行は、今の数のまま送れるように今の数までを選択肢に出す（増やす送り方は UpdateCart が拒む）
			field.Options = quantityOptions(0, max(l.Limit, l.Quantity), l.Quantity)
			if l.Quantity > l.Limit {
				row.OverNote = l.overNote()
			}
			v.Count += l.Quantity
		} else {
			row.Subtotal = "—"
			row.OverNote = l.overNote()
			field.Options = []form.Option{{Value: strconv.Itoa(l.Quantity), Label: strconv.Itoa(l.Quantity), Selected: true}, {Value: "0", Label: "0（カートから外す）"}}
		}
		// 行の文（価格の変化・送れない・上限・買えない）は、いつもある1つの入れ物に入れ、数量の欄をその入れ物に結ぶ。
		// 欄を変えたときの自動の計算し直しで、欄を書き戻さずに文だけを差し替えられるように（CR-3、Q-46 の案A）
		field.DescribedBy = row.NoteID
		row.Quantity = field
		v.Rows = append(v.Rows, row)
		calc = append(calc, Line{ItemID: l.ItemID, CartPriceYen: l.SeenPrice, PriceYen: l.PriceYen, Quantity: l.Quantity, Buyable: l.Buyable})
	}
	v.ItemsTotal = yen(ItemsTotal(calc))
	return v
}

// overNote は、行の数量のままでは決済へ進めないときの案内です。
func (l cartLine) overNote() string {
	switch {
	case l.SoldOut:
		return lineSoldOutNote
	case !l.Buyable:
		return lineUnavailableNote
	case l.ByStock:
		return shortNote(l.Limit)
	default:
		return overLimitNote(l.Limit)
	}
}

// focus は、「決済へ進む」で進めなかったとき、最初の誤りの欄へフォーカスを移します（注文の編集と同じ動き）。
// 額や条件が変わったこと（欄の無い原因）があれば移しません。一番上の知らせを先に読んでもらうためです。
func (v *cartView) focus(failures []checkoutFailure) {
	for _, x := range failures {
		if x.Href == cartTotalHref {
			return
		}
	}
	if len(failures) == 0 {
		return
	}
	switch id := strings.TrimPrefix(failures[0].Href, "#"); id {
	case v.Totals.Methods.ID:
		v.Totals.Methods.Autofocus = true
	case v.Totals.Pref.ID:
		v.Totals.Pref.Autofocus = true
	case "cart-consent":
		if v.Totals.Consent != nil {
			v.Totals.Consent.Autofocus = true
		}
	default:
		for i := range v.Rows {
			v.Rows[i].Quantity.Autofocus = v.Rows[i].Quantity.ID == id
		}
	}
}

// handleCart は、カートの画面を出します（GET /cart）。Cookie が無ければ空のカートで、セッションを作りません（SHOP-INV-8）。
// 不変条件: SHOP-INV-7、SHOP-INV-8
func (f *Feature) handleCart(w http.ResponseWriter, r *http.Request) {
	f.showCart(w, r, http.StatusOK, nil, cartMessages.From(r), "", choiceFromQuery(r.URL.Query()))
}

// showCart は、カートの画面を出します。over は上限を超えた行（あれば、行のエラーとお問い合わせの案内を出す）です。
func (f *Feature) showCart(w http.ResponseWriter, r *http.Request, status int, over cartLimitError, notice, formError string, choice cartChoice) {
	f.renderCart(w, r, cartPage{status: status, over: over, notice: notice, formError: formError, choice: choice})
}

// cartPage は、カートの画面を出すときの値です。
type cartPage struct {
	status    int
	over      cartLimitError
	notice    string
	formError string
	choice    cartChoice
	// lines は読み込み済みのカートの行です（loaded が真のとき。読み込みを1回にする。review-brief-9 の R4-3）。
	lines  []cartLine
	loaded bool
	// failures は「決済へ進む」で進めなかった原因の一覧です（SCR-3 の「失敗」）。fieldErrs は欄のエラーを出す欄です。
	failures  []checkoutFailure
	fieldErrs checkoutFieldErrors
	// previousPaid は、前の決済の画面が支払われていたことです（SCR-3 の「お支払いの確認中」。この応答だけ「決済へ進む」を出さない）。
	previousPaid bool
}

// renderCart は、カートの画面を出します。
func (f *Feature) renderCart(w http.ResponseWriter, r *http.Request, p cartPage) {
	status, over, choice := p.status, p.over, p.choice
	lines := p.lines
	if owner := web.GetOwnerID(r.Context()); owner != "" && !p.loaded {
		var err error
		if lines, err = f.store.CartLines(r.Context(), string(owner), f.now()); err != nil {
			f.cartFail(w, err)
			return
		}
	}
	live := isHTMX(r)
	if live && len(lines) == 0 {
		// 最後の行を外した。差し替える節が無くなるので、画面ごと開き直させる
		w.Header().Set("HX-Redirect", updatedCartURL())
		w.WriteHeader(http.StatusOK)
		return
	}
	errs := map[int64]string{}
	askText := ""
	for id, e := range over {
		errs[id] = e.text(true)
		if e.ByStock {
			continue // 売れる数が足りないときは、お問い合わせへ案内しない
		}
		if text := contactAskText(e.Limit); askText == "" || askText == text {
			askText = text
		} else {
			askText = contactAskMixed // 上限の違う行が2つ以上
		}
	}
	v := buildCart(lines, errs, f.cfg.StockLeadTime)
	v.CSRFToken = web.GetCSRFToken(r.Context())
	v.LegalPath = f.cfg.LegalPagePath
	if len(lines) > 0 {
		set, err := f.store.ShippingSettings(r.Context())
		if err != nil {
			f.cartFail(w, err)
			return
		}
		notes := map[int64]string{}
		v.Totals = buildTotals(f.cfg, lines, set, choice, notes)
		for i := range v.Rows {
			row := &v.Rows[i]
			row.ShipNote = notes[row.ItemID]
		}
		p.fieldErrs.apply(&v.Totals)
		v.focus(p.failures)
	}
	var ask *contactAskView
	if askText != "" {
		ask = f.contactAsk(askText)
	}
	// 外した案内は、移った先から見えるように商品の並びの見出しの下に出す（Q-89）。空のカートでは一番上のまま
	removed := ""
	if len(lines) > 0 && p.notice == cartMessages[cartRemoved] {
		removed, p.notice = p.notice, ""
	}
	data := map[string]any{"Title": "カート", "Cart": v, "Notice": p.notice, "Removed": removed, "FormError": p.formError, "Failures": p.failures, "HideCheckout": p.previousPaid, "Ask": ask, "Live": live, "Scripts": len(v.Rows) > 0}
	if live {
		// 欄を変えたときの自動の計算し直しでは、入力の欄をサーバーから書き戻さない（送信中に変えた値と同意の印を消さない。Q-46 の案A）。
		// 数量の欄を書き戻すのは、何も変えなかった応答（上限・形の誤り）だけ。保存したカートの数量を見せる
		data["WriteBackQty"] = len(errs) > 0 || status != http.StatusOK
		// 同意の欄は、文か必須・任意が変わったときだけ、印を外して差し替える（新しい文への同意を本人に付け直してもらう。RR-1）
		if v.Totals.ConsentKey != choice.ConsentKey {
			data["ConsentChanged"] = true
			if v.Totals.Consent != nil {
				v.Totals.Consent.Checked = false
			}
		}
	}
	if live && len(errs) > 0 {
		// 欄を変えたときの読み上げに、変えられなかったことを合計より先に入れる（欄の説明の変化は読まれないことが多い。RR-7）
		var said []string
		for _, row := range v.Rows {
			if text := errs[row.ItemID]; text != "" {
				said = append(said, row.Title+": "+text)
			}
		}
		data["LiveError"] = strings.Join(said, " ")
	}
	if len(v.Rows) > 0 && status != http.StatusBadRequest {
		// 「決済へ進む」の後に Stripe の決済の画面へ 303 で移すため、決済へ進むフォームのある応答だけ form-action を広げる（DD-10 の G-10。CR-16）。
		// 決済の画面を開けなかった応答（503）も、もう一度押せるように同じにする（AC-29）
		data["checkoutForm"] = true
	}
	f.renderCartPage(w, r, status, "cart.html", data)
}

// handleUpdate は、カートの画面の数量を受けます（POST /cart）。0 の行は外します。所有者のカートにある行だけを変えます。
// 不変条件: SHOP-INV-6、SHOP-INV-7、SHOP-INV-10、SHOP-INV-21、SHOP-INV-70
func (f *Feature) handleUpdate(w http.ResponseWriter, r *http.Request) {
	const route = "POST /cart"
	if f.rejectForeign(w, r, route) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCartFormBytes)
	if err := r.ParseForm(); err != nil {
		f.showCart(w, r, http.StatusBadRequest, nil, "", cartFormMessage, cartChoice{})
		return
	}
	choice := parseChoice(r.PostForm)
	owner := web.GetOwnerID(r.Context())
	if owner == "" {
		// カートが無い（Cookie が無いか失効した）。変えるものが無いので、空のカートを開き直させる。
		// htmx の送信も、差し替える節が無いので画面ごと開き直させる（RR-3）
		if isHTMX(r) {
			w.Header().Set("HX-Redirect", "/cart")
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/cart", http.StatusSeeOther)
		return
	}
	if token := r.PostForm.Get("csrf_token"); token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(web.GetCSRFToken(r.Context()))) != 1 {
		// 出どころは同じ。前のセッションの画面からの送信などなので、開き直させる（CR-11）。htmx の送信は画面ごと開き直させる（Q-46）
		if isHTMX(r) {
			f.logger.Info("shop request rejected", web.RequestIDAttr(w), slog.String("route", route))
			w.Header().Set("HX-Redirect", "/cart")
			w.WriteHeader(http.StatusOK)
			return
		}
		f.reject(w, r, route, "カートを更新できませんでした", staleCartMessage)
		return
	}
	changes, ok := parseCartForm(r.PostForm)
	if !ok {
		f.showCart(w, r, http.StatusBadRequest, nil, "", cartFormMessage, choice)
		return
	}
	var over cartLimitError
	switch err := f.store.UpdateCart(r.Context(), string(owner), changes, f.now()); {
	case errors.As(err, &over):
		// 上限を超える数量は、今カートにある数を添えて戻す（何も変えない）
		lines, err := f.store.CartLines(r.Context(), string(owner), f.now())
		if err != nil {
			f.cartFail(w, err)
			return
		}
		if isHTMX(r) && !sameLineSet(changes, lines) {
			// 送られた行の集まりが今のカートと違う（ほかのタブで外した・足した）。差し替えでは行が増減しないので、
			// 誤りの応答でも画面ごと開き直させる（review-brief-9 の R4-2）
			w.Header().Set("HX-Redirect", "/cart")
			w.WriteHeader(http.StatusOK)
			return
		}
		f.renderCart(w, r, cartPage{status: http.StatusOK, over: over, choice: choice, lines: lines, loaded: true})
		return
	case err != nil:
		f.cartFail(w, err)
		return
	}
	if isHTMX(r) {
		target := updatedCartURL()
		if q := choice.query(); q != "" {
			target += "&" + q
		}
		reopen := false
		for _, ch := range changes {
			if ch.Quantity == 0 {
				// 行を外した。行の並びが変わるので、画面ごと開き直させる（Q-46 の案A。同意は運ばない）
				reopen = true
			}
		}
		var lines []cartLine
		if !reopen {
			// 送られた行の集まりが今のカートと違う（ほかのタブで外した・足した）。差し替えでは行が増減しないので、
			// 画面ごと開き直させる（再々レビューの R3-2。決済へ進むときも同じ違いで止める。TASK-8）。
			// 読んだ行は画面にも使う（読み込みを1回にする。review-brief-9 の R4-3）
			var err error
			if lines, err = f.store.CartLines(r.Context(), string(owner), f.now()); err != nil {
				f.cartFail(w, err)
				return
			}
			reopen = !sameLineSet(changes, lines)
		}
		if reopen {
			w.Header().Set("HX-Redirect", target)
			w.WriteHeader(http.StatusOK)
			return
		}
		// htmx の送信には、移動でなく計算し直した画面を返す。差し替えるのは表示の部分だけ（TASK-22、Q-46）
		f.renderCart(w, r, cartPage{status: http.StatusOK, choice: choice, lines: lines, loaded: true})
		return
	}
	// 選んだ受け取り方・都道府県は保存せず、移る先の URL で運ぶ（保存データを増やさない。同意は運ばない。Q-45）
	target, at := updatedCartURL(), "#cart-total"
	if len(changes) == 1 && changes[0].Quantity == 0 {
		// 「カートから外す」。続けて外せるように、残りの商品の並びへ移す（Q-88）
		target, at = notice.URL("/cart", cartRemoved), "#cart-lines"
	}
	if q := choice.query(); q != "" {
		target += "&" + q
	}
	http.Redirect(w, r, target+at, http.StatusSeeOther)
}

// sameLineSet は、送られた行の項目の集まりが、カートの行の項目の集まりと同じかです。
func sameLineSet(changes []cartChange, lines []cartLine) bool {
	if len(changes) != len(lines) {
		return false
	}
	posted := make(map[int64]bool, len(changes))
	for _, ch := range changes {
		posted[ch.ItemID] = true
	}
	for _, l := range lines {
		if !posted[l.ItemID] {
			return false
		}
	}
	return true
}

// parseCartForm は、qty-{項目} と price-{項目} の組を読みます。形の誤りは ok が false です。
// 上限は項目ごとに違うので、範囲は UpdateCart が確かめます。
func parseCartForm(posted map[string][]string) (changes []cartChange, ok bool) {
	for key, values := range posted {
		raw, isQty := strings.CutPrefix(key, "qty-")
		if !isQty {
			continue
		}
		id, okID := form.ID(raw)
		if !okID || len(values) != 1 || len(changes) >= maxCartFormLines {
			return nil, false
		}
		qty, okQty := parseQuantity(values[0])
		if !okQty {
			return nil, false
		}
		ch := cartChange{ItemID: id, Quantity: qty}
		if prices := posted["price-"+raw]; len(prices) > 0 {
			p := prices[0]
			if len(prices) != 1 || p == "" || len(p) > maxPostedPriceDigits || strings.TrimLeft(p, "0123456789") != "" {
				return nil, false
			}
			ch.ShownPrice, _ = strconv.Atoi(p)
		}
		changes = append(changes, ch)
	}
	return changes, true
}

// renderMessage は、短い文だけの画面を出します（出どころの違い・形の誤り・買えない項目）。項目の名前は出しません。
func (f *Feature) renderMessage(w http.ResponseWriter, r *http.Request, status int, title, message string) {
	f.renderCartPage(w, r, status, "cart_message.html", map[string]any{"Title": title, "Message": message})
}

// renderCartPage は、カートと完了の案内の画面を、サイトのレイアウトで描きます。応答は保存させません（DD-10 の G-8）。
func (f *Feature) renderCartPage(w http.ResponseWriter, r *http.Request, status int, page string, data map[string]any) {
	data["NoIndex"] = true
	if data["CanonicalPath"] == nil {
		data["CanonicalPath"] = "/cart"
	}
	f.AddNavigation(data)
	if f.layout.Data != nil {
		f.layout.Data(data)
	}
	var b bytes.Buffer
	if err := f.publicPages[page].ExecuteTemplate(&b, "layout", data); err != nil {
		f.cartFail(w, err)
		return
	}
	if page == "cart.html" && data["checkoutForm"] == true {
		web.AllowFormAction(w, f.cfg.CheckoutOrigins...)
	}
	if page == "cart.html" && data["Scripts"] == true {
		// 行のあるカートの画面だけ、htmx を読み込むため自サイトのJSを許す（TASK-22。Q-45 で承認。AGENTS.md）
		web.AllowScripts(w)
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
	// 値を含まないエラーの種類（型の名前）だけを出す（CR-12）
	f.logger.Error("shop cart failed", web.RequestIDAttr(w), slog.String("error_kind", fmt.Sprintf("%T", err)))
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// updatedCartURL は、更新の案内つきのカートの画面の URL です。
func updatedCartURL() string { return notice.URL("/cart", "updated") }

// isHTMX は、カートの画面の htmx からの送信かです（その応答は移動でなく画面を返す。見出しは偽れるが、変わるのは応答の形だけ）。
func isHTMX(r *http.Request) bool {
	return r.Method == http.MethodPost && r.Header.Get("HX-Request") == "true"
}

// now は今の時刻（UNIX 秒）です。
func (f *Feature) now() int64 {
	if f.clock != nil {
		return f.clock().Unix()
	}
	return time.Now().Unix()
}
