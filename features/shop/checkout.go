package shop

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"minimal-web-kit/internal/web"
)

// 「決済へ進む」で進めなかったときの文（screens.md の SCR-3 の「失敗」、design.md の DD-5。Q-50）。
const (
	checkoutMethodRequired = "受け取り方を選んでください。"
	checkoutPrefRequired   = "お届け先の都道府県を選んでください。"
	checkoutConsentNeeded  = "お知らせをメールで受け取ることへの同意が必要です。"
	checkoutChanged        = "数量・受け取り方・都道府県・価格・在庫のどれかが、表示した時と変わったため、計算し直しました。送料と合計とご注文の条件を確かめて、もう一度「決済へ進む」を押してください。"
	checkoutConsentChanged = "お知らせのメールの説明が変わったため、同意の印を外しました。説明を確かめて、受け取る場合はもう一度印を付けてください。"
	checkoutPreviousPaid   = "前の決済の画面で、お支払いが済んでいます。確認できると、お支払い済みの商品はこのカートから外れます。少し待ってから、この画面を開き直してください。"
	checkoutBelowMinimum   = "合計が50円に届かないため、このままではご注文いただけません。"
	checkoutUnavailable    = "決済の画面を開けませんでした。カートの中身はそのままで、請求は起きていません。少し時間をおいて、もう一度「決済へ進む」を押してください。"
	checkoutPreviousOpen   = "さきほど開いた決済の画面を閉じられませんでした。その画面がまだ開いていれば、そこでお支払いいただけます（二重に請求されることはありません）。ただし、その画面で払うと、その画面を開いた時の商品と金額でのご注文になります。今のカートの内容で進むには、少し時間をおいて、もう一度「決済へ進む」を押してください（長いときは1時間ほどかかります）。"
)

// 決済の画面の期限（秒）です（DD-8 の13。Q-36 の P-9）。在庫を数える商品を含む注文は、決済中の間ほかの人に売れないので短くします。
// Stripe が受け付けるのは30分以上で、サーバーの時計の遅れで拒まれないように5分の余裕を見ます（DD-17。Q-99）。
const (
	checkoutExpiresIn     = 60 * 60
	checkoutHoldExpiresIn = 35 * 60
)

// stripeMinimumYen は、Stripe が受け付ける円の支払いの最低額です（PS-46。SHOP-INV-71）。
const stripeMinimumYen = 50

// 決済の画面に出す文の上限（PS-45）と、上限を超えるときのお届けの時期の文（Q-51。SHOP-INV-72）。
const (
	submitTextMaxRunes = 1200
	deliveryTimeLong   = "商品ごとに異なります。カートの画面の各商品の目安をご確認ください"
)

// numberTries は、注文番号がぶつかったときに作り直す回数の上限です（SHOP-INV-53）。
const numberTries = 3

// checkoutFailure は、「失敗」の一覧の1行です。Href は直す欄へのページ内のリンクです（無ければ空）。
type checkoutFailure struct {
	Text string
	Href string
}

// cartTotalHref は、特定の欄に当たらない原因（額や条件の変化、最低の額）のリンクの先です。
const cartTotalHref = "#cart-total"

// checkoutFieldErrors は、「失敗」の一覧と一緒に欄にもエラーを出す欄です。
type checkoutFieldErrors struct {
	method, pref, consent bool
}

func (e checkoutFieldErrors) apply(t *cartTotals) {
	if e.method {
		t.Methods.Error = checkoutMethodRequired
	}
	if e.pref {
		t.Pref.Error = checkoutPrefRequired
	}
	if e.consent && t.Consent != nil {
		t.Consent.Error = checkoutConsentNeeded
	}
}

// handleCheckout は、「決済へ進む」を受けます（POST /cart/checkout）。添えた表示の値を今のカートと計算に照らし、
// 合えば注文番号を作って Stripe の決済の画面を作り、決済待ちの注文を保存して、決済の画面へ移します（DD-8）。
// 不変条件: SHOP-INV-10、SHOP-INV-11、SHOP-INV-14、SHOP-INV-20、SHOP-INV-21、SHOP-INV-22、SHOP-INV-23、SHOP-INV-38、SHOP-INV-53、SHOP-INV-55、SHOP-INV-56、SHOP-INV-67、SHOP-INV-70、SHOP-INV-75、SHOP-INV-86、SHOP-INV-87
func (f *Feature) handleCheckout(w http.ResponseWriter, r *http.Request) {
	const route = "POST /cart/checkout"
	if f.rejectForeign(w, r, route) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCartFormBytes)
	if err := r.ParseForm(); err != nil {
		f.showCart(w, r, http.StatusBadRequest, nil, "", cartFormMessage, cartChoice{})
		return
	}
	choice := parseChoice(r.PostForm)
	owner := string(web.GetOwnerID(r.Context()))
	if owner == "" {
		// カートが無い（Cookie が無いか失効した）。進めるものが無いので、空のカートを開き直させる
		http.Redirect(w, r, "/cart", http.StatusSeeOther)
		return
	}
	if token := r.PostForm.Get("csrf_token"); token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(web.GetCSRFToken(r.Context()))) != 1 {
		f.reject(w, r, route, "決済へ進めませんでした", staleCartMessage)
		return
	}
	changes, ok := parseCartForm(r.PostForm)
	if !ok {
		f.showCart(w, r, http.StatusBadRequest, nil, "", cartFormMessage, choice)
		return
	}

	// 同じ所有者の決済の開始は1つずつ（SHOP-INV-55。DD-8 の手順1）
	unlock, ok := f.lockCheckout(r.Context(), owner)
	if !ok {
		// 同じ所有者の前の「決済へ進む」がまだ続いている。長く待たずに返す（review-brief-11 の R6-1）
		f.renderCart(w, r, cartPage{status: http.StatusServiceUnavailable, choice: choice, failures: []checkoutFailure{{Text: checkoutUnavailable}}})
		return
	}
	defer unlock()

	// 始め直しと作成と保存を合わせた全体に、1つの期限を掛ける（待ち3秒と合わせて、書き込みの時間切れ15秒に収める。
	// review-brief-12 の R7-2）
	deadline := f.checkoutDeadline
	if deadline <= 0 {
		deadline = checkoutDeadline
	}
	ctx, cancel := context.WithTimeout(r.Context(), deadline)
	defer cancel()
	now := f.now()
	before, err := f.store.CartLines(ctx, owner, now)
	if err != nil {
		f.cartFail(w, err)
		return
	}
	sameSet := sameLineSet(changes, before)
	// 送った数量は保存し、新しい額で出す（SCR-3 の画面の流れ）。上限を超える数量は何も変えない
	var over cartLimitError
	switch err := f.store.UpdateCart(ctx, owner, changes, now); {
	case errors.As(err, &over):
	case err != nil:
		f.cartFail(w, err)
		return
	}
	lines, err := f.store.CartLines(ctx, owner, now)
	if err != nil {
		f.cartFail(w, err)
		return
	}
	if len(lines) == 0 {
		// 数量0で全部外した
		http.Redirect(w, r, updatedCartURL(), http.StatusSeeOther)
		return
	}
	set, err := f.store.ShippingSettings(ctx)
	if err != nil {
		f.cartFail(w, err)
		return
	}
	notes := map[int64]string{}
	totals := buildTotals(f.cfg, lines, set, choice, notes)
	consentChanged := totals.ConsentKey != choice.ConsentKey
	if consentChanged || totals.Consent == nil {
		// 違う版の欄への同意は受けない（同意の欄が無ければ同意は無い。T-29）
		choice.Consent = false
	}
	changed := consentChanged || !sameSet || !shownMatches(r.PostForm, changes, lines, totals)

	page := cartPage{status: http.StatusOK, over: over, choice: choice, lines: lines, loaded: true}
	page.failures, page.fieldErrs = checkoutFailures(lines, totals, notes, over, choice, changed, consentChanged)
	if len(page.failures) > 0 {
		f.renderCart(w, r, page)
		return
	}

	unavailable := func(status int) {
		page.status = status
		page.failures = []checkoutFailure{{Text: checkoutUnavailable}}
		f.renderCart(w, r, page)
	}

	// 前の決済待ちの注文があれば、前の決済の画面を終わらせてから作る（DD-8 の手順2。SHOP-INV-55）
	switch f.restart(ctx, w, owner) {
	case restartPaid:
		// 支払いの反映でカートの行が減っていることがあるので、行を読み直して出す
		f.renderCart(w, r, cartPage{status: http.StatusOK, choice: choice, notice: checkoutPreviousPaid, previousPaid: true})
		return
	case restartOpen:
		page.failures = []checkoutFailure{{Text: checkoutPreviousOpen}}
		f.renderCart(w, r, page)
		return
	case restartFailed:
		unavailable(http.StatusServiceUnavailable)
		return
	}
	number, err := f.freshOrderNumber(ctx)
	if err != nil {
		f.logCheckoutFailed(w, "", stageStore, err)
		unavailable(http.StatusServiceUnavailable)
		return
	}

	order := f.newOrder(owner, number, lines, totals, choice, now)
	session, err := f.stripe.createSession(ctx, "order-"+number, f.checkoutForm(order))
	if err != nil {
		f.logCheckoutFailed(w, number, stageStripeCreate, err)
		unavailable(http.StatusServiceUnavailable)
		return
	}
	if !f.sessionMatches(session, order.Total) {
		// 額か移す先が合わない。作った画面は URL を渡さずに終わらせる（DD-8 の決済の作成の要求、G-9）
		f.logCheckoutFailed(w, number, stageStripeCreate, &stripeError{Kind: kindUnexpected})
		f.compensate(ctx, w, number, session.ID)
		unavailable(http.StatusServiceUnavailable)
		return
	}
	order.SessionID = session.ID
	switch err := f.store.SavePendingOrder(ctx, order, now); {
	case errors.Is(err, errCartMoved), errors.Is(err, errStockMoved):
		// 見積もった後にカートか、在庫が変わった（DD-8 の手順4。形式モデルの I-1。DD-17、DD-22）。画面を終わらせ、計算し直した画面を出す
		f.logCheckoutFailed(w, number, stageStore, err)
		f.compensate(ctx, w, number, session.ID)
		f.renderMoved(w, r, owner, set, choice)
		return
	case err != nil:
		f.logCheckoutFailed(w, number, stageStore, err)
		f.compensate(ctx, w, number, session.ID)
		unavailable(http.StatusServiceUnavailable)
		return
	}
	f.logger.Info("shop checkout started", web.RequestIDAttr(w), slog.String("order", number), slog.Int("items", len(order.Lines)), slog.Int("total", order.Total))
	http.Redirect(w, r, session.URL, http.StatusSeeOther)
}

// renderMoved は、見積もった後に変わったカートの画面を、計算し直して出します。売り切れた行などの原因も一覧に出し、
// 同意の欄の文が変わっていれば、印を外して知らせます（T-29）。
func (f *Feature) renderMoved(w http.ResponseWriter, r *http.Request, owner string, set shippingSettings, choice cartChoice) {
	lines, err := f.store.CartLines(r.Context(), owner, f.now())
	if err != nil {
		f.cartFail(w, err)
		return
	}
	notes := map[int64]string{}
	totals := buildTotals(f.cfg, lines, set, choice, notes)
	consentChanged := totals.ConsentKey != choice.ConsentKey
	if consentChanged {
		choice.Consent = false
	}
	page := cartPage{status: http.StatusOK, choice: choice, lines: lines, loaded: true}
	page.failures, page.fieldErrs = checkoutFailures(lines, totals, notes, nil, choice, true, consentChanged)
	f.renderCart(w, r, page)
}

// shownMatches は、添えた表示の値（数量・単価・売り方・受け取り方・都道府県・合計）が、今のカートと計算と同じかです（SHOP-INV-56・87）。
// 添えた値が無いときも違うとします（黙って計算し直した値で決済を作らない。DD-4 の計算済みの値）。
func shownMatches(posted url.Values, changes []cartChange, lines []cartLine, t cartTotals) bool {
	byID := make(map[int64]cartLine, len(lines))
	for _, l := range lines {
		byID[l.ItemID] = l
	}
	for _, ch := range changes {
		id := strconv.FormatInt(ch.ItemID, 10)
		if shown := posted.Get("shown_qty-" + id); shown != strconv.Itoa(ch.Quantity) {
			return false
		}
		if l, ok := byID[ch.ItemID]; ok && l.Buyable && (!posted.Has("price-"+id) || ch.ShownPrice != l.PriceYen || posted.Get("shown_kind-"+id) != l.AfterOrder) {
			return false
		}
	}
	return posted.Get("shown_method") == t.ShownMethod && posted.Get("shown_pref") == t.ShownPref && posted.Get("shown_total") == t.ShownTotal
}

// checkoutFailures は、決済へ進めない原因を、画面の上から順に並べます（SCR-3 の「失敗」）。
func checkoutFailures(lines []cartLine, t cartTotals, notes map[int64]string, over cartLimitError, choice cartChoice, changed, consentChanged bool) ([]checkoutFailure, checkoutFieldErrors) {
	var out []checkoutFailure
	var fe checkoutFieldErrors
	outOfStock := false
	if t.Chosen == nil {
		out = append(out, checkoutFailure{Text: checkoutMethodRequired, Href: "#cart-method"})
		fe.method = true
	} else if t.Chosen.NeedsAddress && choice.Pref == 0 {
		out = append(out, checkoutFailure{Text: checkoutPrefRequired, Href: "#cart-pref"})
		fe.pref = true
	}
	for _, l := range lines {
		href := "#qty-" + strconv.FormatInt(l.ItemID, 10)
		title := l.Title
		if !l.Exists {
			title = goneItemTitle
		}
		switch {
		case l.SoldOut:
			outOfStock = true
			out = append(out, checkoutFailure{Text: title + "は" + lineSoldOutNote, Href: href})
		case !l.Buyable:
			out = append(out, checkoutFailure{Text: title + "は、" + lineUnavailableNote, Href: href})
		case notes[l.ItemID] != "":
			out = append(out, checkoutFailure{Text: title + "は、" + notes[l.ItemID], Href: href})
		}
		limit, byStock := l.Limit, l.ByStock
		e, isOver := over[l.ItemID]
		if isOver {
			limit, byStock = e.Limit, e.ByStock
		}
		if l.Buyable && (l.Quantity > l.Limit || isOver) {
			text := "1回のご注文で" + strconv.Itoa(limit) + "つまでです。数量を" + strconv.Itoa(limit) + "以下にしてください。"
			if byStock {
				text, outOfStock = shortNote(limit), true
			}
			out = append(out, checkoutFailure{Text: title + "は" + text, Href: href})
		}
	}
	if t.ConsentRequired && !choice.Consent {
		out = append(out, checkoutFailure{Text: checkoutConsentNeeded, Href: "#cart-consent"})
		fe.consent = true
	}
	if t.Computed && t.TotalYen < stripeMinimumYen {
		out = append(out, checkoutFailure{Text: checkoutBelowMinimum, Href: cartTotalHref})
	}
	if !changed && len(out) == 0 && !t.Computed {
		// 送料と合計を計算できなかった（上の原因に当たらない設定の不備）。決済を始めない
		changed = true
	}
	// 在庫が足りないときは、直す前に押し直しても進めないので、もう一度押すようには言わない（Q-106）
	var texts []string
	if changed && !outOfStock {
		texts = append(texts, checkoutChanged)
	}
	if changed && consentChanged {
		texts = append(texts, checkoutConsentChanged)
	}
	if len(texts) > 0 {
		out = append(out, checkoutFailure{Text: strings.Join(texts, " "), Href: cartTotalHref})
	}
	return out, fe
}

// 決済の始め直しの結果（DD-8 の手順2）。
const (
	restartGo     = iota // 前の注文が無いか、前の画面を終わらせて注文を消した。作ってよい
	restartPaid          // 前の画面が支払われていた（checkout_previous_paid）
	restartOpen          // 前の画面を終わらせたと確かめられない（checkout_previous_open）
	restartFailed        // DB の失敗（checkout_unavailable）
)

// restart は、所有者の決済待ちの注文の決済の画面を終わらせ、注文を消します。終わらせる要求が拒まれたか失敗したときは、
// 状態を読んで決めます（期限切れなら消して進む、支払い済みなら止める、開いているか読めなければ止める。レビューの D-1）。
func (f *Feature) restart(ctx context.Context, w http.ResponseWriter, owner string) int {
	number, sessionID, found, err := f.store.PendingOrder(ctx, owner)
	if err != nil {
		f.logCheckoutFailed(w, "", stageStore, err)
		return restartFailed
	}
	if !found {
		return restartGo
	}
	// 終わったとするのは、応答が同じ画面の expired を示したときだけ（200 でも中身を確かめる。review-brief-12 の R7-1）
	ended, expireErr := f.stripe.expireSession(ctx, sessionID)
	if expireErr == nil && (ended.ID != sessionID || ended.Status != "expired") {
		expireErr = &stripeError{Kind: kindUnexpected}
	}
	if expireErr != nil {
		s, readErr := f.stripe.readSession(ctx, sessionID)
		if readErr == nil && s.ID != sessionID {
			readErr = &stripeError{Kind: kindUnexpected}
		}
		switch {
		case readErr == nil && s.Status == "complete":
			f.logCheckoutFailed(w, number, stageStripeExpire, errPreviousPaid)
			return restartPaid
		case readErr != nil || s.Status != "expired":
			f.logCheckoutFailed(w, number, stageStripeExpire, expireErr)
			return restartOpen
		}
	}
	gone, err := f.store.DeletePendingOrder(ctx, owner, number)
	if err != nil {
		f.logCheckoutFailed(w, number, stageStore, err)
		return restartFailed
	}
	if !gone {
		// 終わらせてから消すまでの間に、支払いの通知が反映された。支払い済みの注文を残して止める（review-brief-12 の R7-3）
		f.logCheckoutFailed(w, number, stageStripeExpire, errPreviousPaid)
		return restartPaid
	}
	return restartGo
}

// errPreviousPaid は、前の決済の画面が支払われていたことです（記録の種類は already_complete）。
var errPreviousPaid = errors.New("shop previous checkout already complete")

// errRandom は、注文番号の乱数を読めなかったことです（記録の種類は internal）。
var errRandom = errors.New("shop random read failed")

// ownerLock は、1人の所有者の決済の開始の排他（1つだけ入る通り道）と、それを使っている要求の数です。
type ownerLock struct {
	slot  chan struct{}
	users int
}

// checkoutLockWait は、同じ所有者の前の「決済へ進む」を待つ時間の既定です（review-brief-11 の R6-1。
// 書き込みの時間切れ15秒より十分短くし、待った後の Stripe への要求で応答を返せなくならないようにする）。
const checkoutLockWait = 3 * time.Second

// checkoutDeadline は、排他を取った後の「決済へ進む」全体の期限の既定です（review-brief-12 の R7-2）。
const checkoutDeadline = 10 * time.Second

// lockCheckout は、所有者の決済の開始の排他を取り、外す関数を返します。決めた時間のうちに取れなければ ok は偽です。
// 違う所有者は待たせない。使う要求がいなくなったら所有者の欄を消す。
func (f *Feature) lockCheckout(ctx context.Context, owner string) (unlock func(), ok bool) {
	f.checkoutMu.Lock()
	if f.checkoutLocks == nil {
		f.checkoutLocks = map[string]*ownerLock{}
	}
	l := f.checkoutLocks[owner]
	if l == nil {
		l = &ownerLock{slot: make(chan struct{}, 1)}
		f.checkoutLocks[owner] = l
	}
	l.users++
	f.checkoutMu.Unlock()

	release := func() {
		f.checkoutMu.Lock()
		l.users--
		if l.users == 0 {
			delete(f.checkoutLocks, owner)
		}
		f.checkoutMu.Unlock()
	}
	wait := f.lockWait
	if wait <= 0 {
		wait = checkoutLockWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case l.slot <- struct{}{}:
		return func() {
			<-l.slot
			release()
		}, true
	case <-timer.C:
	case <-ctx.Done():
	}
	release()
	return nil, false
}

// freshOrderNumber は、まだ使っていない注文番号を作ります。ぶつかったら作り直し、numberTries 回までにします（SHOP-INV-53）。
// 決済の画面を作る前に確かめるので、ぶつかっても Stripe に要求を送りません。
func (f *Feature) freshOrderNumber(ctx context.Context) (string, error) {
	random := f.random
	if random == nil {
		random = rand.Reader
	}
	for range numberTries {
		n, err := newOrderNumber(f.cfg.OrderPrefix, random)
		if err != nil {
			return "", fmt.Errorf("%w: %w", errRandom, err)
		}
		taken, err := f.store.OrderNumberTaken(ctx, n)
		if err != nil {
			return "", err
		}
		if !taken {
			return n, nil
		}
	}
	return "", errNumberTaken
}

// newOrder は、決済待ちの注文の値を作ります。行は決済の作成の時の名前・価格・目安を写します。在庫品の目安は、その時の設定（S-6）です。
// 不変条件: SHOP-INV-30、SHOP-INV-82
func (f *Feature) newOrder(owner, number string, lines []cartLine, t cartTotals, choice cartChoice, now int64) newOrder {
	o := newOrder{Number: number, Owner: owner, MethodName: t.Chosen.Name, MethodDescription: t.Chosen.Description, NeedsAddress: t.Chosen.NeedsAddress,
		ZoneName: t.ZoneName, ItemsTotal: t.ItemsYen, Shipping: t.ShippingYen, Total: t.TotalYen, ExpiresAt: now + checkoutExpiresIn, Consent: choice.Consent}
	if t.Chosen.NeedsAddress {
		o.Pref = choice.Pref
	}
	for _, l := range lines {
		if l.Counted {
			o.ExpiresAt = now + checkoutHoldExpiresIn
		}
		line := orderLine{ItemID: l.ItemID, Name: l.Title, UnitPrice: l.PriceYen, Quantity: l.Quantity, MadeToOrder: l.MadeToOrder, LeadTime: f.cfg.StockLeadTime, AfterOrder: l.AfterOrder}
		if line.Later() {
			line.LeadTime = l.LeadTime
		}
		o.Lines = append(o.Lines, line)
	}
	return o
}

// checkoutForm は、決済の画面の作成の要求の中身です（DD-8 の決済の作成の要求）。届け先とメールアドレスは送りません。
func (f *Feature) checkoutForm(o newOrder) url.Values {
	v := url.Values{}
	v.Set("mode", "payment")
	v.Set("client_reference_id", o.Number)
	v.Set("metadata[order_number]", o.Number)
	v.Set("expires_at", strconv.FormatInt(o.ExpiresAt, 10))
	v.Set("success_url", f.cfg.SiteURL+"/shop/thanks?session_id={CHECKOUT_SESSION_ID}")
	v.Set("cancel_url", f.cfg.SiteURL+"/cart?back=1") // 受け取り方と都道府県は載せず、handleCart が注文から読む
	for i, l := range o.Lines {
		p := "line_items[" + strconv.Itoa(i) + "]"
		v.Set(p+"[price_data][currency]", "jpy")
		v.Set(p+"[price_data][unit_amount]", itoa(l.UnitPrice))
		v.Set(p+"[price_data][product_data][name]", l.Name)
		v.Set(p+"[quantity]", itoa(l.Quantity))
	}
	const ship = "shipping_options[0][shipping_rate_data]"
	v.Set(ship+"[type]", "fixed_amount")
	v.Set(ship+"[fixed_amount][amount]", itoa(o.Shipping))
	v.Set(ship+"[fixed_amount][currency]", "jpy")
	v.Set(ship+"[display_name]", o.MethodName)
	if o.NeedsAddress {
		v.Set("shipping_address_collection[allowed_countries][0]", "JP")
	}
	v.Set("allowed_payment_method_types[0]", "card")
	if !f.cfg.StripeLink {
		v.Set("wallet_options[link][display]", "never") // SHOP-INV-67
	}
	v.Set("adaptive_pricing[enabled]", "false") // 円の合計のまま払ってもらう。省くと Stripe の管理画面の設定に従う（PS-49）
	v.Set("phone_number_collection[enabled]", "true")
	v.Set("custom_text[submit][message]", f.submitText(o))
	return v
}

// submitText は、決済の画面の支払いのボタンの近くに出す文です（DD-13 の「Stripe の決済の画面に出す文」。SHOP-INV-23、SHOP-INV-58）。
func (f *Feature) submitText(o newOrder) string {
	when := "お受け渡しの時期: " + strings.TrimSuffix(o.MethodDescription, "。")
	if o.NeedsAddress {
		when = "お届けの時期: " + strings.TrimSuffix(strings.Join(leadTimes(o.Lines, f.cfg.StockLeadTime), ""), "。")
	}
	rest := "。返品とキャンセルの条件は " + f.cfg.SiteURL + f.cfg.LegalPagePath + " をご覧ください。"
	if o.NeedsAddress && utf8.RuneCountInString(when+rest) > submitTextMaxRunes {
		when = "お届けの時期: " + deliveryTimeLong
	}
	return when + rest
}

// leadTimes は、住所の要る受け取り方の引渡時期の文です。受注生産か、ご注文後に用意する行があればその目安を全部（末尾の「。」の有無だけが違う文は1つ）、
// 無ければ在庫品の目安（S-6）です（DD-13）。続けて読めるように、最後のほかの文は「。」で終えます。
func leadTimes(lines []orderLine, stock string) []string {
	var texts []string
	seen := map[string]bool{}
	for _, l := range lines {
		if key := strings.TrimSuffix(l.LeadTime, "。"); l.Later() && !seen[key] {
			seen[key] = true
			texts = append(texts, l.LeadTime)
		}
	}
	if len(texts) == 0 {
		return []string{stock}
	}
	for i := range texts[:len(texts)-1] {
		texts[i] = strings.TrimSuffix(texts[i], "。") + "。"
	}
	return texts
}

// sessionMatches は、作成の応答の額と通貨がサーバーの計算と同じで、URL が https で S-4 のホストかです（DD-8、DD-10）。
func (f *Feature) sessionMatches(s checkoutSession, total int) bool {
	if s.AmountTotal != total || s.Currency != "jpy" || !stripeObjectID.MatchString(s.ID) {
		return false
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return false
	}
	for _, origin := range f.cfg.CheckoutOrigins {
		if origin == "https://"+u.Host {
			return true
		}
	}
	return false
}

// compensate は、作った決済の画面を終わらせます（補償。DD-8 の7）。失敗しても URL を渡していないので払えず、期限で消えます。
func (f *Feature) compensate(ctx context.Context, w http.ResponseWriter, number, sessionID string) {
	if _, err := f.stripe.expireSession(context.WithoutCancel(ctx), sessionID); err != nil {
		f.logCheckoutFailed(w, number, stageStripeCompensate, err)
	}
}

// logCheckoutFailed は、出来事 L-2 を1行出します。決済の画面の識別子・URL・相手の本文は出しません（DD-9）。
func (f *Feature) logCheckoutFailed(w http.ResponseWriter, number, stage string, err error) {
	attrs := []any{web.RequestIDAttr(w), slog.String("stage", stage)}
	if number != "" {
		attrs = append(attrs, slog.String("order", number))
	}
	f.logger.Warn("shop checkout failed", append(attrs, failureAttrs(err)...)...)
}
