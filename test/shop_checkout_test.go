package test

// 「決済へ進む」（POST /cart/checkout）の試験（TASK-8）。Stripe は TLS の偽のサーバーで受け、外へは送らない。
// 見本の送料の設定は test-cases.md の F-1。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"minimal-web-kit/features/shop"
)

// 決済へ進めなかったときの文（screens.md の SCR-3 の「失敗」、design.md の DD-5）。
const (
	checkoutFailHead       = "決済へ進めませんでした。次を確かめてください。"
	checkoutChangedText    = "数量・受け取り方・都道府県・価格・在庫のどれかが、表示した時と変わったため、計算し直しました。送料と合計とご注文の条件を確かめて、もう一度「決済へ進む」を押してください。"
	checkoutConsentChanged = "お知らせのメールの説明が変わったため、同意の印を外しました。説明を確かめて、受け取る場合はもう一度印を付けてください。"
	checkoutBelowMinimum   = "合計が50円に届かないため、このままではご注文いただけません。"
	checkoutUnavailable    = "決済の画面を開けませんでした。カートの中身はそのままで、請求は起きていません。少し時間をおいて、もう一度「決済へ進む」を押してください。"
	checkoutMethodRequired = "受け取り方を選んでください。"
	checkoutPrefRequired   = "お届け先の都道府県を選んでください。"
	checkoutConsentNeeded  = "お知らせをメールで受け取ることへの同意が必要です。"
)

// stripeCall は、偽の Stripe が受けた要求です。
type stripeCall struct {
	path   string
	form   url.Values
	header http.Header
}

// fakeStripe は、Stripe の決済の画面の作成と終了を受ける TLS の偽のサーバーです。
// 作成の応答の合計は、受けた明細と送料から計算します（本物と同じく、Stripe が合計を出す）。
type fakeStripe struct {
	srv *httptest.Server

	mu          sync.Mutex
	creates     []stripeCall
	expires     []stripeCall
	failStatus  int           // 0 でなければ、作成の要求にこの状態コードを返す
	failBody    string        // 失敗の応答の本文
	delay       time.Duration // 作成の応答を返すまで待つ
	amountDelta int           // 応答の合計に足す（合わない応答を作る）
	url         string        // 空でなければ、応答の決済の画面の URL
	onCreate    func()        // 作成の要求を受けた時に呼ぶ（作っている間にカートを変える試験）
	n           int

	states       map[string]string // 決済の画面の状態（open・expired・complete）。作成で open
	reads        []stripeCall
	expireStatus int           // 0 でなければ、終了の要求にこの状態コードを返す
	expireDelay  time.Duration // 終了の応答を返すまで待つ
	readStatus   int           // 0 でなければ、状態を読む要求にこの状態コードを返す
	expireBody   string        // 空でなければ、終了の要求に 200 でこの本文を返す（状態は変えない。review-brief-12 の R7-5）
	readBody     string        // 空でなければ、状態を読む要求に 200 でこの本文を返す
	onExpire     func(string)  // 終了の要求が成功した後、応答を返す前に呼ぶ（画面の識別子を渡す）

	numbers       map[string]string         // 決済の画面の metadata の注文番号（作成の要求で受けたもの）
	paymentStatus string                    // 空でなければ、状態を読む応答の payment_status
	shipping      map[string]any            // 状態を読む応答の届け先（nil なら届け先なし）
	customer      map[string]any            // 状態を読む応答のお客さんの連絡先
	ships         map[string]map[string]any // 決済の画面ごとの届け先（ある画面だけ。状態は支払い済みとして返す）
	readFail      map[string]int            // 決済の画面ごとに、状態を読む要求に返す失敗の状態コード
	readDelay     time.Duration             // 状態を読む応答を返すまで待つ
}

func newFakeStripe(t *testing.T) *fakeStripe {
	t.Helper()
	f := &fakeStripe{states: map[string]string{}, numbers: map[string]string{}, shipping: shippingTo("東京都")}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeStripe) serve(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	call := stripeCall{path: r.URL.Path, form: r.PostForm, header: r.Header.Clone()}
	f.mu.Lock()
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
		f.creates = append(f.creates, call)
		f.n++
		id := "cs_test_" + strconv.Itoa(f.n)
		if f.failStatus == 0 {
			f.states[id] = "open"
			f.numbers[id] = r.PostForm.Get("metadata[order_number]")
		}
		status, body, delay, delta, u, hook := f.failStatus, f.failBody, f.delay, f.amountDelta, f.url, f.onCreate
		f.mu.Unlock()
		if hook != nil {
			hook()
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		if u == "" {
			u = "https://checkout.stripe.com/c/pay/" + id
		}
		expires, _ := strconv.ParseInt(r.PostForm.Get("expires_at"), 10, 64)
		writeJSON(w, map[string]any{"id": id, "object": "checkout.session", "url": u, "amount_total": formAmount(r.PostForm) + delta,
			"currency": "jpy", "status": "open", "expires_at": expires})
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/") && strings.HasSuffix(r.URL.Path, "/expire"):
		f.expires = append(f.expires, call)
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/"), "/expire")
		status, delay, state, body, hook := f.expireStatus, f.expireDelay, f.states[id], f.expireBody, f.onExpire
		f.mu.Unlock()
		if body != "" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			return
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return // 時間切れ: 終わらせない
			}
		}
		if status == 0 && state == "open" {
			f.setState(id, "expired")
			if hook != nil {
				hook(id)
			}
		}
		switch {
		case status != 0:
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"code":"resource_missing"}}`)
		case state != "open":
			// PS-38: 開いていない画面は終わらせられない
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"checkout_session_not_open"}}`)
		default:
			writeJSON(w, map[string]any{"id": id, "object": "checkout.session", "status": "expired"})
		}
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
		f.reads = append(f.reads, call)
		id := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")
		status, state, body, delay := f.readStatus, f.states[id], f.readBody, f.readDelay
		if n := f.readFail[id]; n != 0 {
			status = n
		}
		if _, ok := f.ships[id]; ok {
			state = "complete"
		}
		full := f.sessionBody(id)
		f.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if body != "" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if state == "" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"resource_missing"}}`)
			return
		}
		writeJSON(w, full)
	default:
		f.mu.Unlock()
		http.NotFound(w, r)
	}
}

// sessionBody は、状態を読む要求の応答です（PS-20 の版の checkout.session の形。f.mu を持って呼ぶ）。
func (f *fakeStripe) sessionBody(id string) map[string]any {
	paid := f.paymentStatus
	if paid == "" {
		paid = "unpaid"
		if f.states[id] == "complete" {
			paid = "paid"
		}
	}
	shipping := f.shipping
	if own, ok := f.ships[id]; ok {
		shipping = own
	}
	body := map[string]any{"id": id, "object": "checkout.session", "status": f.states[id], "payment_status": paid, "payment_intent": nil,
		"metadata": map[string]any{}, "customer_details": f.customer, "collected_information": map[string]any{"shipping_details": shipping}}
	if n := f.numbers[id]; n != "" {
		body["metadata"] = map[string]any{"order_number": n}
	}
	if f.states[id] == "complete" {
		body["payment_intent"] = "pi_" + id
	}
	return body
}

// shippingTo は、都道府県が state の、作り物の届け先です。
func shippingTo(state string) map[string]any {
	return map[string]any{"name": "見本 花子", "address": map[string]any{"country": "JP", "postal_code": "100-0001", "state": state, "city": "見本市", "line1": "1-1-1", "line2": nil}}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// formAmount は、作成の要求の明細と送料の合計です。
func formAmount(form url.Values) int {
	total := 0
	for i := 0; ; i++ {
		p := fmt.Sprintf("line_items[%d]", i)
		unit := form.Get(p + "[price_data][unit_amount]")
		if unit == "" {
			break
		}
		u, _ := strconv.Atoi(unit)
		q, _ := strconv.Atoi(form.Get(p + "[quantity]"))
		total += u * q
	}
	s, _ := strconv.Atoi(form.Get("shipping_options[0][shipping_rate_data][fixed_amount][amount]"))
	return total + s
}

func (f *fakeStripe) set(fn func(f *fakeStripe)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// setState は、決済の画面の状態を変えます（支払った・期限が切れた）。
func (f *fakeStripe) setState(id, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[id] = state
}

// readCount は、状態を読む要求の数です。
func (f *fakeStripe) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reads)
}

func (f *fakeStripe) counts() (creates, expires int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.creates), len(f.expires)
}

func (f *fakeStripe) lastCreate(t *testing.T) stripeCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.creates) == 0 {
		t.Fatal("no create request")
	}
	return f.creates[len(f.creates)-1]
}

// checkoutShop は、偽の Stripe につないだ物販のサーバーと、F-1 の項目です。
type checkoutShop struct {
	*shopCatalog
	stripe *fakeStripe
	it     f1Items
	now    time.Time // 物販の時計。試験が進めてよい（要求を同時に送る間は変えない）
}

// checkoutOpts は、決済の試験の起動の選択肢です。
type checkoutOpts struct {
	env     map[string]string
	random  io.Reader
	timeout time.Duration
	apiBase string // 空なら偽の Stripe
	wrapLog func(slog.Handler) slog.Handler
}

func newCheckoutShop(t *testing.T, o checkoutOpts) *checkoutShop {
	t.Helper()
	return newCheckoutShopHooks(t, o, nil)
}

// newCheckoutShopHooks は、試験の差し替えをさらに変えて起動します。
func newCheckoutShopHooks(t *testing.T, o checkoutOpts, more func(*shop.TestHooks)) *checkoutShop {
	t.Helper()
	fake := newFakeStripe(t)
	base := fake.srv.URL
	if o.apiBase != "" {
		base = o.apiBase
	}
	if o.timeout == 0 {
		o.timeout = 500 * time.Millisecond
	}
	out := &checkoutShop{stripe: fake, now: time.Now().Truncate(time.Second)}
	hooks := &shop.TestHooks{Now: func() time.Time { return out.now }, Random: o.random, StripeTimeout: o.timeout}
	if more != nil {
		more(hooks)
	}
	e := newShopCatalogWith(t, shopStart{apiBase: &base, env: o.env, hooks: hooks, wrapLog: o.wrapLog})
	out.shopCatalog, out.it = e, e.seedF1()
	return out
}

func (e *checkoutShop) pending() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_orders WHERE status = 'pending'")
}

func (e *checkoutShop) orders() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_orders")
}

// logLines は、ログのうち出来事 msg の行です。
func (e *checkoutShop) logLines(msg string) []string {
	var out []string
	for _, line := range strings.Split(e.run.logs.String(), "\n") {
		if strings.Contains(line, `msg="`+msg+`"`) {
			out = append(out, line)
		}
	}
	return out
}

var (
	hiddenInput    = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)
	selectBlock    = regexp.MustCompile(`(?s)<select id="[^"]*" name="([^"]+)"[^>]*>(.*?)</select>`)
	selectedOption = regexp.MustCompile(`<option value="([^"]*)" selected>`)
	checkedInput   = regexp.MustCompile(`<input type="(?:radio|checkbox)"(?: id="[^"]*")? name="([^"]+)" value="([^"]*)" checked`)
)

// cartForm は、カートの画面のフォームを、スクリプトを動かさないブラウザが送る値にします（隠した欄、選んだ選択肢、印を付けた欄）。
func cartForm(t *testing.T, body string) url.Values {
	t.Helper()
	start := strings.Index(body, `<form id="cart-form"`)
	end := strings.Index(body[max(start, 0):], `</form>`)
	if start < 0 || end < 0 {
		t.Fatalf("the cart page has no cart form")
	}
	form := body[start : start+end]
	v := url.Values{}
	for _, m := range hiddenInput.FindAllStringSubmatch(form, -1) {
		v.Add(m[1], html.UnescapeString(m[2]))
	}
	for _, m := range selectBlock.FindAllStringSubmatch(form, -1) {
		if s := selectedOption.FindStringSubmatch(m[2]); s != nil {
			v.Set(m[1], html.UnescapeString(s[1]))
		}
	}
	for _, m := range checkedInput.FindAllStringSubmatch(form, -1) {
		v.Set(m[1], html.UnescapeString(m[2]))
	}
	return v
}

// ready は、受け取り方と都道府県を選んで計算した後のカートの画面と、そのフォームの値を返します。
func (b *shopBrowser) ready(method, pref string) (string, url.Values) {
	b.e.t.Helper()
	q := url.Values{}
	if method != "" {
		q.Set("method", method)
	}
	if pref != "" {
		q.Set("pref", pref)
	}
	w := b.get("/cart?" + q.Encode())
	if w.Code != http.StatusOK {
		b.e.t.Fatalf("cart: %d", w.Code)
	}
	body := w.Body.String()
	return body, cartForm(b.e.t, body)
}

// checkout は、「決済へ進む」と同じ要求を送ります。
func (b *shopBrowser) checkout(values url.Values) *httptest.ResponseRecorder {
	return b.send(http.MethodPost, "/cart/checkout", values, nil)
}

// failedCheckout は、決済へ進めず、作成の要求も注文も無かったことを確かめ、画面を返します。
func (e *checkoutShop) failedCheckout(w *httptest.ResponseRecorder, wants ...string) string {
	e.t.Helper()
	if w.Code != http.StatusOK {
		e.t.Fatalf("checkout = %d, want the cart page with the failures", w.Code)
	}
	body := w.Body.String()
	mustContain(e.t, body, append([]string{checkoutFailHead}, wants...)...)
	if c, _ := e.stripe.counts(); c != 0 {
		e.t.Errorf("create requests = %d, want 0", c)
	}
	if n := e.orders(); n != 0 {
		e.t.Errorf("orders = %d, want 0", n)
	}
	return body
}

// TestShopCheckout_StartsWithServerAmounts は、作成の要求の明細と送料と合計がカートの表示と同じで、決めた中身と見出しを持ち、
// 決済待ちの注文を1件保存して決済の画面へ移ることを確かめます（TC-61、TC-64、TC-24、TC-89、TC-83、TC-182 の L-1）。
// 不変条件: SHOP-INV-20、SHOP-INV-56、SHOP-INV-67
// ユースケース: UC-SHOP-1
func TestShopCheckout_StartsWithServerAmounts(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	b.add(e.it.B, "1")
	body, form := b.ready("1", "13")
	mustContain(t, body, totalRow("合計", "¥15,200"))
	w := b.checkout(form)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Fatalf("checkout = %d %q %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	call := e.stripe.lastCreate(t)
	var number, method, zone, sessionID string
	var items, ship, total, pref, consent int
	var expires int64
	if err := e.run.db.QueryRow(`SELECT number, method_name, zone_name, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent
		FROM shop_orders WHERE status = 'pending'`).Scan(&number, &method, &zone, &pref, &items, &ship, &total, &sessionID, &expires, &consent); err != nil {
		t.Fatalf("pending order: %v", err)
	}
	if method != "宅配便" || zone != "関東" || pref != 13 || items != 12000 || ship != 3200 || total != 15200 || sessionID != "cs_test_1" || expires != e.now.Unix()+3600 || consent != 0 {
		t.Errorf("order = %s %s %d %d %d %d %s %d %d", method, zone, pref, items, ship, total, sessionID, expires, consent)
	}
	if !regexp.MustCompile(`^ORD-[2-9A-HJ-NP-Z]{8}$`).MatchString(number) {
		t.Errorf("order number = %q", number)
	}
	want := map[string]string{
		"mode":                                   "payment",
		"client_reference_id":                    number,
		"metadata[order_number]":                 number,
		"expires_at":                             strconv.FormatInt(e.now.Unix()+3600, 10),
		"success_url":                            "https://shop.example.test/shop/thanks?session_id={CHECKOUT_SESSION_ID}",
		"cancel_url":                             "https://shop.example.test/cart?back=1",
		"line_items[0][price_data][currency]":    "jpy",
		"line_items[0][price_data][unit_amount]": "3000",
		"line_items[0][price_data][product_data][name]":                   "試験の手袋",
		"line_items[0][quantity]":                                         "1",
		"line_items[1][price_data][currency]":                             "jpy",
		"line_items[1][price_data][unit_amount]":                          "9000",
		"line_items[1][price_data][product_data][name]":                   "試験の棒",
		"line_items[1][quantity]":                                         "1",
		"shipping_options[0][shipping_rate_data][type]":                   "fixed_amount",
		"shipping_options[0][shipping_rate_data][fixed_amount][amount]":   "3200",
		"shipping_options[0][shipping_rate_data][fixed_amount][currency]": "jpy",
		"shipping_options[0][shipping_rate_data][display_name]":           "宅配便",
		"shipping_address_collection[allowed_countries][0]":               "JP",
		"allowed_payment_method_types[0]":                                 "card",
		"wallet_options[link][display]":                                   "never",
		"adaptive_pricing[enabled]":                                       "false",
		"phone_number_collection[enabled]":                                "true",
		"custom_text[submit][message]":                                    "お届けの時期: ご入金の確認後、5日以内に発送します。返品とキャンセルの条件は https://shop.example.test/legal をご覧ください。",
	}
	for k, v := range want {
		if got := call.form.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if len(call.form) != len(want) {
		var extra []string
		for k := range call.form {
			if _, ok := want[k]; !ok {
				extra = append(extra, k)
			}
		}
		t.Errorf("the request has other fields: %v", extra)
	}
	if formAmount(call.form) != 15200 {
		t.Errorf("request total = %d, want the shown 15,200", formAmount(call.form))
	}
	for k, v := range map[string]string{"Authorization": "Bearer " + shopTestSecretKey, "Stripe-Version": "2026-09-30.endive", "Idempotency-Key": "order-" + number,
		"Content-Type": "application/x-www-form-urlencoded"} {
		if got := call.header.Get(k); got != v {
			t.Errorf("header %s = %q", k, got)
		}
	}
	if n := e.count("SELECT count(*) FROM shop_order_lines l JOIN shop_orders o ON o.id = l.order_id WHERE o.number = ?", number); n != 2 {
		t.Errorf("order lines = %d", n)
	}
	if lines := b.lines(); lines[e.it.A] != 1 || lines[e.it.B] != 1 {
		t.Errorf("the cart changed: %v", lines)
	}
	started := e.logLines("shop checkout started")
	if len(started) != 1 || !strings.Contains(started[0], "order="+number) || !strings.Contains(started[0], "items=2") || !strings.Contains(started[0], "total=15200") {
		t.Errorf("L-1 = %q", started)
	}
	if strings.Contains(e.run.logs.String(), "cs_test_1") || strings.Contains(e.run.logs.String(), "checkout.stripe.com") {
		t.Error("the log has the checkout session id or URL")
	}
	if n := len(e.logLines("shop checkout failed")); n != 0 {
		t.Errorf("L-2 lines = %d", n)
	}
}

// TestShopCheckout_LinkSetting は、Stripe Link を有効にしても支払い方法をカードだけのままにし、Link を出さない指定だけを外すことを確かめます（TC-84）。
// 不変条件: SHOP-INV-67
func TestShopCheckout_LinkSetting(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_STRIPE_LINK": "on"}})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	call := e.stripe.lastCreate(t)
	if call.form.Has("wallet_options[link][display]") || call.form.Get("allowed_payment_method_types[0]") != "card" || call.form.Has("allowed_payment_method_types[1]") {
		t.Errorf("payment methods: %v", call.form)
	}
	for k := range call.form {
		if strings.HasPrefix(k, "automatic_payment_methods") || strings.HasPrefix(k, "payment_method_types") {
			t.Errorf("the request has %s", k)
		}
	}
}

// TestShopCheckout_IgnoresPostedAmounts は、ブラウザが足した価格・送料・小計の欄を決済の額に使わないことを確かめます（TC-62）。
// 不変条件: SHOP-INV-20
func TestShopCheckout_IgnoresPostedAmounts(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	b.add(e.it.B, "1")
	_, form := b.ready("1", "13")
	form.Set("price", "1")
	form.Set("shipping", "0")
	form.Set("subtotal", "1")
	form.Set("amount_total", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	if got := formAmount(e.stripe.lastCreate(t).form); got != 15200 {
		t.Errorf("request total = %d", got)
	}
}

// TestShopCheckout_ShownValuesMustMatch は、添えた合計・数量・単価・受け取り方・都道府県が今の計算と違えば、決済を始めず、
// 計算し直した画面と文を出すことを確かめます（TC-63）。
// 不変条件: SHOP-INV-56
func TestShopCheckout_ShownValuesMustMatch(t *testing.T) {
	cases := []struct {
		name   string
		change func(it f1Items, v url.Values)
		wants  []string
	}{
		{"合計", func(it f1Items, v url.Values) { v.Set("shown_total", "1") }, []string{totalRow("合計", "¥15,200")}},
		{"数量", func(it f1Items, v url.Values) { v.Set("qty-"+it.A, "2") }, []string{totalRow("商品の合計", "¥15,000")}},
		// 合計を書き換えて数量に合わせても、数量の違いで止める
		{"数量と合計", func(it f1Items, v url.Values) { v.Set("qty-"+it.A, "2"); v.Set("shown_total", "18200") }, []string{totalRow("合計", "¥18,200")}},
		{"都道府県", func(it f1Items, v url.Values) { v.Set("pref", "14") }, []string{totalRow("送料", "¥3,200（神奈川県）")}},
		{"受け取り方", func(it f1Items, v url.Values) { v.Set("method", "2") }, []string{`name="shown_method" value="2"`}},
		// 合計の変わらない受け取り方（1つずつ数える M3 でも 800＋2,400）
		{"合計の同じ受け取り方", func(it f1Items, v url.Values) { v.Set("method", "3") }, []string{`name="shown_method" value="3"`, totalRow("合計", "¥15,200")}},
		{"単価", func(it f1Items, v url.Values) { v.Set("price-"+it.A, "2000") }, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			b := e.browser()
			b.add(e.it.A, "1")
			b.add(e.it.B, "1")
			_, form := b.ready("1", "13")
			c.change(e.it, form)
			body := e.failedCheckout(b.checkout(form), append([]string{checkoutChangedText, `href="#cart-total"`}, c.wants...)...)
			// 計算し直した画面から押し直すと進める
			if w := b.checkout(cartForm(t, body)); w.Code != http.StatusSeeOther {
				t.Errorf("checkout from the recalculated page = %d", w.Code)
			}
		})
	}
}

// TestShopCheckout_LineSetMustMatch は、送られた行の集まりがカートの行の集まりと違えば、決済を始めないことを確かめます（TC-241、再々レビューの R3-2 の (b)）。
// 不変条件: SHOP-INV-56
func TestShopCheckout_LineSetMustMatch(t *testing.T) {
	t.Run("ほかで外した", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{})
		b := e.browser()
		b.add(e.it.A, "1")
		b.add(e.it.B, "1")
		_, form := b.ready("1", "13")
		b.update(url.Values{"qty-" + e.it.A: {"0"}, "qty-" + e.it.B: {"1"}})
		_, now := b.ready("1", "13")
		form.Set("shown_total", now.Get("shown_total")) // 添えた合計は、その時のカートの計算と同じにする
		e.failedCheckout(b.checkout(form), checkoutChangedText)
	})
	t.Run("ほかで足した", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{})
		b := e.browser()
		b.add(e.it.A, "1")
		b.add(e.it.B, "1")
		_, form := b.ready("1", "13")
		b.add(e.it.C, "1")
		_, now := b.ready("1", "13")
		form.Set("shown_total", now.Get("shown_total"))
		e.failedCheckout(b.checkout(form), checkoutChangedText)
		if lines := b.lines(); len(lines) != 3 {
			t.Errorf("lines = %v", lines)
		}
	})
}

// TestShopCheckout_ConsentVersionMustMatch は、送られた同意の欄の版が今の版と違えば、同意を受けずに決済を始めず、
// 印を外した新しい欄と文を出すことを確かめます（TC-240、再々レビューの R3-2 の (a)、Q-50）。
// 不変条件: SHOP-INV-56、SHOP-INV-38
func TestShopCheckout_ConsentVersionMustMatch(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_SHIPMENT_MAIL": "on"}})
	b := e.browser()
	b.add(e.it.A, "1")
	_, handover := b.ready("4", "")
	_, courier := b.ready("1", "13")
	if handover.Get("consent_key") == courier.Get("consent_key") {
		t.Fatal("the consent text does not change with the method")
	}
	form := courier
	form.Set("consent_key", handover.Get("consent_key"))
	form.Set("consent", "1")
	body := e.failedCheckout(b.checkout(form), checkoutChangedText+" "+checkoutConsentChanged, "ご注文受付のお知らせと、発送のお知らせ")
	if regexp.MustCompile(`id="cart-consent" name="consent" value="1" checked`).MatchString(body) {
		t.Error("the consent box is still checked")
	}
}

// TestShopCheckout_UnavailableLineBlocks は、買えない商品があるカートは決済へ進めず、外すと進めることを確かめます（TC-23）。
// 不変条件: SHOP-INV-11
func TestShopCheckout_UnavailableLineBlocks(t *testing.T) {
	for _, c := range []string{"非公開", "価格が空", "削除"} {
		t.Run(c, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			b := e.browser()
			b.add(e.it.A, "1")
			b.add(e.it.B, "1")
			switch c {
			case "非公開":
				e.post("/admin/catalog/"+e.it.B+"/unpublish", url.Values{})
			case "価格が空":
				e.setPrice(e.it.B, "")
			case "削除":
				e.post("/admin/catalog/"+e.it.B+"/delete", url.Values{})
			}
			_, form := b.ready("1", "13")
			e.failedCheckout(b.checkout(form), "は、今はお求めいただけません。「カートから外す」を押してください。", `href="#qty-`+e.it.B+`"`)
			form.Set("qty-"+e.it.B, "0")
			b.checkout(form) // 外す（行が減ったので計算し直しになる）
			_, form = b.ready("1", "13")
			if w := b.checkout(form); w.Code != http.StatusSeeOther {
				t.Errorf("checkout after removing = %d", w.Code)
			}
		})
	}
}

// TestShopCheckout_NeedsMethodAndPrefecture は、受け取り方か都道府県を選ばないと決済へ進めないことを確かめます（TC-35、TC-69）。
// 不変条件: SHOP-INV-23、SHOP-INV-15
func TestShopCheckout_NeedsMethodAndPrefecture(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("", "")
	body := e.failedCheckout(b.checkout(form), checkoutMethodRequired, `href="#cart-method"`)
	if strings.Contains(body, totalRow("合計", "¥")) {
		t.Error("a total is shown without a method")
	}
	_, form = b.ready("1", "")
	e.failedCheckout(b.checkout(form), checkoutPrefRequired, `href="#cart-pref"`)
	// 直接の要求（添えた値なし）も同じ
	m := csrfInput.FindStringSubmatch(b.get("/cart").Body.String())
	e.failedCheckout(b.checkout(url.Values{"csrf_token": {m[1]}, "qty-" + e.it.A: {"1"}}), checkoutMethodRequired)
}

// TestShopCheckout_NotShippableBlocks は、送れない組み合わせのカートは、届けられない商品を示して決済へ進めないことを確かめます（TC-43）。
// 不変条件: SHOP-INV-11、SHOP-INV-14
func TestShopCheckout_NotShippableBlocks(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.B, "3")
	b.add(e.it.A, "1")
	_, form := b.ready("1", "47")
	body := e.failedCheckout(b.checkout(form), "試験の棒は、この受け取り方では沖縄県へお送りできません。", `href="#qty-`+e.it.B+`"`)
	if strings.Contains(body, totalRow("送料", "¥0")) {
		t.Error("shipping shows 0")
	}
}

// TestShopCheckout_OverLimitBlocks は、上限を下げた後に上限より多い行のままでは決済へ進めないことを確かめます（TC-222）。
// 不変条件: SHOP-INV-70
func TestShopCheckout_OverLimitBlocks(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "3")
	if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET max_quantity = 2 WHERE item_id = ?`, e.it.A); err != nil {
		t.Fatal(err)
	}
	_, form := b.ready("1", "13")
	body := e.failedCheckout(b.checkout(form), "試験の手袋は1回のご注文で2つまでです。数量を2以下にしてください。", `href="#qty-`+e.it.A+`"`)
	mustContain(t, body, "この商品は1回のご注文で2つまでになりました。")
}

// TestShopCheckout_ConsentRequired は、承諾等の通知を送る注文は同意が無いと決済へ進めず、同意すると進めて同意の有無と時刻が残ることを確かめます（TC-73、TC-74）。
// 不変条件: SHOP-INV-38
func TestShopCheckout_ConsentRequired(t *testing.T) {
	t.Run("受注生産だけ", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order"}})
		if _, err := e.run.db.Exec(`UPDATE shop_item_terms SET made_to_order = 1, lead_time = '入金から3週間以内に発送' WHERE item_id = ?`, e.it.B); err != nil {
			t.Fatal(err)
		}
		b := e.browser()
		b.add(e.it.B, "1")
		body, form := b.ready("1", "13")
		mustContain(t, body, "宛先: 決済の画面で入力するメールアドレス", "形式: テキストのメール")
		e.failedCheckout(b.checkout(form), checkoutConsentNeeded, `href="#cart-consent"`)
		form.Set("consent", "1")
		if w := b.checkout(form); w.Code != http.StatusSeeOther {
			t.Fatalf("checkout with consent = %d", w.Code)
		}
		var consent int
		var at int64
		if err := e.run.db.QueryRow(`SELECT consent, consent_at FROM shop_orders`).Scan(&consent, &at); err != nil || consent != 1 || at != e.now.Unix() {
			t.Errorf("consent = %d at %d (%v)", consent, at, err)
		}
		if got := e.stripe.lastCreate(t).form.Get("custom_text[submit][message]"); !strings.HasPrefix(got, "お届けの時期: 入金から3週間以内に発送。") {
			t.Errorf("custom text = %q", got)
		}
	})
	t.Run("全注文", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
		b := e.browser()
		b.add(e.it.A, "1")
		_, form := b.ready("1", "13")
		e.failedCheckout(b.checkout(form), checkoutConsentNeeded)
	})
}

// TestShopCheckout_OptionalConsent は、承諾等の通知の対象でないカートでは、出荷の知らせのための同意は任意で、
// 出荷の知らせが無いか手渡しなら同意の欄を出さずに進めることを確かめます（TC-76、TC-77）。
// 不変条件: SHOP-INV-43
func TestShopCheckout_OptionalConsent(t *testing.T) {
	for _, c := range []struct {
		name, shipment, method, pref string
		field                        bool
	}{
		{"任意", "on", "1", "13", true},
		{"手渡し", "on", "4", "", false},
		{"知らせなし", "", "1", "13", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order", "SHOP_SHIPMENT_MAIL": c.shipment}})
			b := e.browser()
			b.add(e.it.A, "1")
			body, form := b.ready(c.method, c.pref)
			if got := strings.Contains(body, `id="cart-consent"`); got != c.field {
				t.Errorf("consent field shown = %v", got)
			}
			if w := b.checkout(form); w.Code != http.StatusSeeOther {
				t.Fatalf("checkout = %d %s", w.Code, w.Body.String())
			}
			if n := e.count("SELECT count(*) FROM shop_orders WHERE consent = 0 AND consent_at IS NULL"); n != 1 {
				t.Errorf("orders without consent = %d", n)
			}
			if c.method == "4" {
				call := e.stripe.lastCreate(t)
				if call.form.Has("shipping_address_collection[allowed_countries][0]") {
					t.Error("collects an address for a handover")
				}
				if got := call.form.Get("custom_text[submit][message]"); !strings.HasPrefix(got, "お受け渡しの時期: ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。返品とキャンセルの条件は ") {
					t.Errorf("custom text = %q", got)
				}
				if got := call.form.Get("shipping_options[0][shipping_rate_data][fixed_amount][amount]"); got != "500" {
					t.Errorf("handover fee = %q", got)
				}
			}
		})
	}
}

// TestShopCheckout_StripeFailureKeepsCart は、決済の画面を作れないとき、注文を残さず、カートを変えず、
// 開けなかったことの文を出して、相手の応答の本文を画面とログに出さないことを確かめます（TC-65、TC-66、TC-182 の L-2）。
// 不変条件: SHOP-INV-22
func TestShopCheckout_StripeFailureKeepsCart(t *testing.T) {
	const secretBody = `{"error":{"code":"resource_missing","message":"canary_body_5c1d"}}`
	for _, c := range []struct {
		name   string
		status int
		delay  time.Duration
		closed bool
		kind   string
		code   string
	}{
		{"500", 500, 0, false, "server", ""},
		{"429", 429, 0, false, "rate_limited", ""},
		{"400", 400, 0, false, "rejected", "resource_missing"},
		{"401", 401, 0, false, "auth", ""},
		{"時間切れ", 0, 2 * time.Second, false, "timeout", ""},
		{"接続を拒む", 0, 0, true, "network", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := checkoutOpts{}
			if c.closed {
				closed := httptest.NewTLSServer(http.NotFoundHandler())
				o.apiBase = closed.URL
				closed.Close()
			}
			e := newCheckoutShop(t, o)
			e.stripe.set(func(f *fakeStripe) { f.failStatus, f.failBody, f.delay = c.status, secretBody, c.delay })
			b := e.browser()
			b.add(e.it.A, "2")
			_, form := b.ready("1", "13")
			w := b.checkout(form)
			if w.Code != http.StatusServiceUnavailable {
				t.Fatalf("checkout = %d", w.Code)
			}
			body := w.Body.String()
			mustContain(t, body, checkoutFailHead, checkoutUnavailable, `id="cart-form"`)
			if e.orders() != 0 {
				t.Error("an order was saved")
			}
			if lines := b.lines(); len(lines) != 1 || lines[e.it.A] != 2 {
				t.Errorf("cart = %v", lines)
			}
			failed := e.logLines("shop checkout failed")
			if len(failed) != 1 || !strings.Contains(failed[0], "stage=stripe_create") || !strings.Contains(failed[0], "kind="+c.kind) {
				t.Errorf("L-2 = %q", failed)
			}
			if c.status != 0 && !strings.Contains(failed[0], "status="+strconv.Itoa(c.status)) {
				t.Errorf("L-2 has no status: %q", failed)
			}
			if c.code != "" && !strings.Contains(failed[0], "code="+c.code) {
				t.Errorf("L-2 has no code: %q", failed)
			}
			for _, s := range []string{"canary_body_5c1d", shopTestSecretKey} {
				if strings.Contains(body, s) || strings.Contains(e.run.logs.String(), s) {
					t.Errorf("page or log has %q", s)
				}
			}
			if n := len(e.logLines("shop checkout started")); n != 0 {
				t.Errorf("L-1 lines = %d", n)
			}
			if c.closed {
				return
			}
			// 戻してもう一度押すと進め、決済待ちの注文は1件だけ（TC-66）
			e.stripe.set(func(f *fakeStripe) { f.failStatus, f.delay = 0, 0 })
			if w := b.checkout(cartForm(t, body)); w.Code != http.StatusSeeOther {
				t.Fatalf("retry = %d", w.Code)
			}
			if e.pending() != 1 {
				t.Errorf("pending = %d", e.pending())
			}
		})
	}
}

// TestShopCheckout_SlowAnswerIsAccepted は、時間切れより前の遅い応答は待って受けることを確かめます（TC-65 の境界）。
func TestShopCheckout_SlowAnswerIsAccepted(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{timeout: 2 * time.Second})
	e.stripe.set(func(f *fakeStripe) { f.delay = 300 * time.Millisecond })
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
}

// TestShopCheckout_BadAnswerIsExpired は、作成の応答の合計か URL が合わないと決済の画面へ移さず、作った画面を終わらせることを確かめます（TC-90）。
func TestShopCheckout_BadAnswerIsExpired(t *testing.T) {
	for _, c := range []struct {
		name  string
		delta int
		url   string
	}{
		{"合計が違う", 1, ""},
		{"ホストが違う", 0, "https://pay.example.test/c/pay/cs_test_1"},
		{"http", 0, "http://checkout.stripe.com/c/pay/cs_test_1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			e.stripe.set(func(f *fakeStripe) { f.amountDelta, f.url = c.delta, c.url })
			b := e.browser()
			b.add(e.it.A, "1")
			_, form := b.ready("1", "13")
			w := b.checkout(form)
			if w.Code != http.StatusServiceUnavailable || w.Header().Get("Location") != "" {
				t.Fatalf("checkout = %d %q", w.Code, w.Header().Get("Location"))
			}
			mustContain(t, w.Body.String(), checkoutUnavailable)
			if creates, expires := e.stripe.counts(); creates != 1 || expires != 1 {
				t.Errorf("creates %d, expires %d", creates, expires)
			}
			e.stripe.mu.Lock()
			path := e.stripe.expires[0].path
			e.stripe.mu.Unlock()
			if path != "/v1/checkout/sessions/cs_test_1/expire" {
				t.Errorf("expire path = %q", path)
			}
			if e.orders() != 0 {
				t.Error("an order was saved")
			}
			if strings.Contains(w.Body.String(), "pay.example.test") {
				t.Error("the page shows the URL")
			}
		})
	}
}

// TestShopCheckout_CartMovedDuringCreate は、決済の画面を作っている間にカートが変わったら（支払い済みでカートが空にされたなど）、
// 注文を保存せず、作った画面を終わらせ、計算し直した画面を出すことを確かめます（DD-8 の手順4、形式モデルの I-1）。
// 不変条件: SHOP-INV-55、SHOP-INV-56
func TestShopCheckout_CartMovedDuringCreate(t *testing.T) {
	for name, change := range map[string]string{
		"外した": `DELETE FROM shop_cart_lines WHERE item_id = ?2`,
		"足した": `INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at)
			SELECT owner_id, ?1, 1, 1000, 0, 0 FROM shop_cart_lines WHERE item_id = ?2`,
		"数を変えた": `UPDATE shop_cart_lines SET quantity = 2 WHERE item_id = ?2`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			b := e.browser()
			b.add(e.it.A, "1")
			b.add(e.it.B, "1")
			_, form := b.ready("1", "13")
			e.stripe.set(func(f *fakeStripe) {
				f.onCreate = func() {
					if _, err := e.run.db.Exec(change, e.it.C, e.it.B); err != nil {
						t.Error(err)
					}
				}
			})
			w := b.checkout(form)
			if w.Code != http.StatusOK || w.Header().Get("Location") != "" {
				t.Fatalf("checkout = %d %q", w.Code, w.Header().Get("Location"))
			}
			mustContain(t, w.Body.String(), checkoutFailHead, checkoutChangedText)
			if c, x := e.stripe.counts(); c != 1 || x != 1 {
				t.Errorf("creates %d, expires %d", c, x)
			}
			if e.orders() != 0 {
				t.Error("an order was saved")
			}
			failed := e.logLines("shop checkout failed")
			if len(failed) != 1 || !strings.Contains(failed[0], "stage=store") || !strings.Contains(failed[0], "kind=conflict") {
				t.Errorf("L-2 = %q", failed)
			}
		})
	}
}

// fixedRandom は、注文番号の乱数を決めた順に返す読み手です。
func fixedRandom(blocks ...byte) io.Reader {
	var b []byte
	for _, v := range blocks {
		b = append(b, bytes.Repeat([]byte{v}, 5)...)
	}
	return bytes.NewReader(b)
}

// insertOrder は、注文番号 number の支払い済みの注文を直接入れます。
func (e *checkoutShop) insertOrder(number, session string) error {
	_, err := e.run.db.Exec(`INSERT INTO shop_orders (number, status, method_name, needs_address, items_total_yen, shipping_yen, total_yen,
		stripe_session_id, stripe_expires_at, consent, created_at, updated_at) VALUES (?, 'paid', '宅配便', 1, 1000, 0, 1000, ?, 0, 0, 0, 0)`, number, session)
	return err
}

// TestShopCheckout_NumberCollision は、注文番号がぶつかったら作り直し、3回までにすることを確かめます（TC-205）。
// 3回ともぶつかったときは、決済の画面を作る前に止める（作成の要求が0回。verification.md の TASK-8 に、テストケースの期待値を変えた理由）。
// 不変条件: SHOP-INV-53
func TestShopCheckout_NumberCollision(t *testing.T) {
	t.Run("1回作り直す", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{random: fixedRandom(0x00, 0xff)})
		if err := e.insertOrder("ORD-22222222", "cs_old_1"); err != nil {
			t.Fatal(err)
		}
		b := e.browser()
		b.add(e.it.A, "1")
		_, form := b.ready("1", "13")
		if w := b.checkout(form); w.Code != http.StatusSeeOther {
			t.Fatalf("checkout = %d", w.Code)
		}
		if n := e.count("SELECT count(*) FROM shop_orders WHERE number = 'ORD-ZZZZZZZZ' AND status = 'pending'"); n != 1 {
			t.Error("the second number was not used")
		}
		if c, _ := e.stripe.counts(); c != 1 {
			t.Errorf("creates = %d", c)
		}
	})
	t.Run("3回ともぶつかる", func(t *testing.T) {
		e := newCheckoutShop(t, checkoutOpts{random: fixedRandom(0x00, 0x00, 0x00, 0xff)})
		if err := e.insertOrder("ORD-22222222", "cs_old_1"); err != nil {
			t.Fatal(err)
		}
		b := e.browser()
		b.add(e.it.A, "1")
		_, form := b.ready("1", "13")
		w := b.checkout(form)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("checkout = %d", w.Code)
		}
		mustContain(t, w.Body.String(), checkoutUnavailable)
		if c, x := e.stripe.counts(); c != 0 || x != 0 {
			t.Errorf("creates %d, expires %d", c, x)
		}
		if e.pending() != 0 {
			t.Error("an order was saved")
		}
		failed := e.logLines("shop checkout failed")
		if len(failed) != 1 || !strings.Contains(failed[0], "stage=store") || !strings.Contains(failed[0], "kind=conflict") {
			t.Errorf("L-2 = %q", failed)
		}
	})
}

// TestShopCheckout_NumberIsUnique は、同じ注文番号の注文を2つ保存できないことを確かめます（TC-88）。
// 不変条件: SHOP-INV-53
func TestShopCheckout_NumberIsUnique(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	if err := e.insertOrder("ORD-ABCDEFGH", "cs_a"); err != nil {
		t.Fatal(err)
	}
	if err := e.insertOrder("ORD-ABCDEFGH", "cs_b"); err == nil {
		t.Error("saved two orders with the same number")
	}
}

// TestShopCheckout_RejectsForeignAndStale は、別のオリジンからの要求と、CSRF の値の無い・違う要求を拒み、作成の要求を送らないことを確かめます（TC-29、TC-30、TC-194）。
// 不変条件: SHOP-INV-21
func TestShopCheckout_RejectsForeignAndStale(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	for name, h := range map[string]map[string]string{
		"Origin だけ違う": {"Sec-Fetch-Site": "same-origin", "Origin": "https://evil.example"},
		"same-site":   {"Sec-Fetch-Site": "same-site", "Origin": "http://localhost:8080"},
		"cross-site":  {"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"},
		"見出しなし":       {},
	} {
		w := b.send(http.MethodPost, "/cart/checkout", form, h)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "お使いのブラウザでは購入できません。新しいブラウザでお試しください。") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if n := len(e.logLines("shop request rejected")); n != 4 {
		t.Errorf("rejected lines = %d", n)
	}
	for name, token := range map[string]string{"なし": "", "違う": "not-the-token"} {
		v := url.Values{}
		for k, vs := range form {
			v[k] = vs
		}
		if token == "" {
			v.Del("csrf_token")
		} else {
			v.Set("csrf_token", token)
		}
		if w := b.checkout(v); w.Code != http.StatusForbidden {
			t.Errorf("csrf %s: %d", name, w.Code)
		}
	}
	if c, _ := e.stripe.counts(); c != 0 || e.orders() != 0 {
		t.Errorf("creates %d, orders %d", c, e.orders())
	}
	// セッションの無い要求は、空のカートへ戻す
	if w := e.browser().checkout(url.Values{"method": {"1"}}); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/cart" {
		t.Errorf("no session: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Errorf("same origin: %d", w.Code)
	}
}

// TestShopCheckout_CancelChangesNothing は、決済の画面から支払わずに戻っても、カートも注文も変わらないことを確かめます（TC-67）。
// 不変条件: SHOP-INV-24
func TestShopCheckout_CancelChangesNothing(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	b.checkout(form)
	cancel := e.stripe.lastCreate(t).form.Get("cancel_url")
	u, _ := url.Parse(cancel)
	if w := b.get(u.RequestURI()); w.Code != http.StatusOK {
		t.Fatalf("cancel_url = %d", w.Code)
	}
	if lines := b.lines(); len(lines) != 1 || lines[e.it.A] != 1 {
		t.Errorf("cart = %v", lines)
	}
	if e.pending() != 1 || e.count("SELECT count(*) FROM shop_orders WHERE status <> 'pending'") != 0 {
		t.Error("the order changed")
	}
}

// TestShopCheckout_BackKeepsChoice は、決済の画面から支払わずに戻ると、決済待ちの注文の受け取り方と都道府県が選ばれたままで、
// 同意の印は付かず、そのままもう一度進めることを確かめます（TC-67）。印の無いカートと、ほかの人の画面には出しません。
// 不変条件: SHOP-INV-24
func TestShopCheckout_BackKeepsChoice(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	u, _ := url.Parse(e.stripe.lastCreate(t).form.Get("cancel_url"))
	chosen := func(b *shopBrowser, path string) url.Values {
		t.Helper()
		w := b.get(path)
		if w.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, w.Code)
		}
		return cartForm(t, w.Body.String())
	}
	got := chosen(b, u.RequestURI())
	if got.Get("method") != "1" || got.Get("pref") != "13" || got.Get("consent") != "" {
		t.Errorf("back = method %q, pref %q, consent %q", got.Get("method"), got.Get("pref"), got.Get("consent"))
	}
	if plain := chosen(b, "/cart"); plain.Get("method") != "" || plain.Get("pref") != "" {
		t.Errorf("plain cart = method %q, pref %q", plain.Get("method"), plain.Get("pref"))
	}
	other := e.browser()
	other.add(e.it.A, "1")
	if o := chosen(other, u.RequestURI()); o.Get("method") != "" || o.Get("pref") != "" {
		t.Errorf("another owner = method %q, pref %q", o.Get("method"), o.Get("pref"))
	}
	got.Set("consent", "1")
	if w := b.checkout(got); w.Code != http.StatusSeeOther {
		t.Errorf("second checkout = %d", w.Code)
	}
	// 戻る前に受け取り方が無くなっていたら、選んでいない扱いにする
	if _, err := e.run.db.Exec(`UPDATE shop_methods SET name = '改めた便' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if gone := chosen(b, u.RequestURI()); gone.Get("method") != "" {
		t.Errorf("renamed method = %q", gone.Get("method"))
	}
}

// TestShopCheckout_FollowsFormsOnly は、スクリプトを動かさずに、応答のフォームだけを辿って、入れる → 数量を変える → 計算し直す →
// 同意 → 決済へ進む まで途切れないことを確かめます（TC-32）。
// 不変条件: SHOP-INV-51
func TestShopCheckout_FollowsFormsOnly(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all"}})
	b := e.browser()
	if w := b.add(e.it.A, "1"); w.Code != http.StatusSeeOther {
		t.Fatalf("add = %d", w.Code)
	}
	form := cartForm(t, b.get("/cart").Body.String())
	form.Set("qty-"+e.it.A, "2")
	form.Set("method", "1")
	form.Set("pref", "13")
	w := b.send(http.MethodPost, "/cart", form, nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("recalc = %d", w.Code)
	}
	page := b.get(strings.SplitN(w.Header().Get("Location"), "#", 2)[0]).Body.String()
	form = cartForm(t, page)
	form.Set("consent", "1")
	w = b.checkout(form)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "https://checkout.stripe.com/") {
		t.Fatalf("checkout = %d %q", w.Code, w.Header().Get("Location"))
	}
	if got := formAmount(e.stripe.lastCreate(t).form); got != 6800 {
		t.Errorf("total = %d", got)
	}
}

// TestShopCheckout_UsesTodaysPrice は、変わる前の画面から送っても行の価格は揃えず、決済には今の価格を使うことを確かめます（TC-26）。
// 不変条件: SHOP-INV-10
func TestShopCheckout_UsesTodaysPrice(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	e.setPrice(e.it.A, "3500")
	b.update(url.Values{"qty-" + e.it.A: {"1"}, "price-" + e.it.A: {"3000"}, "method": {"1"}, "pref": {"13"}})
	body, form := b.ready("1", "13")
	mustContain(t, body, "価格が変わりました（前: ¥3,000）")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d %s", w.Code, w.Body.String())
	}
	if got := e.stripe.lastCreate(t).form.Get("line_items[0][price_data][unit_amount]"); got != "3500" {
		t.Errorf("unit amount = %q", got)
	}
}

// TestShopCheckout_ShownValuesAreSwapped は、「決済へ進む」に添える表示した時の値が htmx で差し替える節の中にあり、
// 欄を変えた応答で新しい値になることを確かめます（TC-242、再レビューの RR-8、再々レビューの R3-2 の (c)）。
// 不変条件: SHOP-INV-56
func TestShopCheckout_ShownValuesAreSwapped(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	b.hxUpdate(choose("1", "13", url.Values{"qty-" + e.it.A: {"1"}, "price-" + e.it.A: {"3000"}}))
	w := b.hxUpdate(choose("4", "13", url.Values{"qty-" + e.it.A: {"1"}, "price-" + e.it.A: {"3000"}}))
	body := w.Body.String()
	figures := regexp.MustCompile(`(?s)<div id="cart-figures" hx-swap-oob="true">.*?<h2>ご注文の条件</h2>`).FindString(body)
	mustContain(t, figures, `name="shown_method" value="4"`, `name="shown_pref" value="13"`, `name="shown_total" value="3500"`)
	info := regexp.MustCompile(`(?s)<div class="cart-line-info" id="line-` + e.it.A + `-info" hx-swap-oob="true">.*?</div>\s*</div>`).FindString(body)
	mustContain(t, info, `name="shown_qty-`+e.it.A+`" value="1"`, `name="price-`+e.it.A+`" value="3000"`)
}

// TestShopCartHTMX_ErrorReopensWhenLinesDiffer は、上限を超えた htmx の送信でも、送られた行の集まりがカートと違えば
// 画面ごと開き直させることを確かめます（review-brief-9 の R4-2）。
// 不変条件: SHOP-INV-51
func TestShopCartHTMX_ErrorReopensWhenLinesDiffer(t *testing.T) {
	e := newShopCatalog(t, true)
	it := e.seedF1()
	b := e.browser()
	b.add(it.A, "1")
	b.add(it.B, "1")
	b.hxUpdate(url.Values{"qty-" + it.A: {"0"}, "qty-" + it.B: {"1"}}) // ほかのタブで A を外した
	w := b.hxUpdate(url.Values{"qty-" + it.A: {"1"}, "qty-" + it.B: {"4"}})
	if w.Header().Get("HX-Redirect") == "" || w.Body.Len() != 0 {
		t.Errorf("over limit with other lines: code %d, HX-Redirect %q", w.Code, w.Header().Get("HX-Redirect"))
	}
	if lines := b.lines(); len(lines) != 1 || lines[it.B] != 1 {
		t.Errorf("lines = %v", lines)
	}
}

// TestShopCheckout_OtherOwnersDoNotWait は、ある人の決済の画面の作成を待っている間も、別の人の「決済へ進む」は
// 待たずに進むことを確かめます（review-brief-10 の R5-4）。
// 不変条件: SHOP-INV-55
func TestShopCheckout_OtherOwnersDoNotWait(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{timeout: 3 * time.Second})
	first, second := e.browser(), e.browser()
	first.add(e.it.A, "1")
	second.add(e.it.A, "1")
	_, f1 := first.ready("1", "13")
	_, f2 := second.ready("1", "13")

	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	var once sync.Once
	e.stripe.set(func(f *fakeStripe) {
		f.onCreate = func() {
			held := false
			once.Do(func() { held = true })
			if held {
				entered <- struct{}{}
				<-release
			}
		}
	})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- first.checkout(f1) }()
	<-entered
	start := time.Now()
	w := second.checkout(f2)
	waited := time.Since(start)
	close(release)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("second checkout = %d", w.Code)
	}
	if waited > time.Second {
		t.Errorf("the second owner waited %v for the first", waited)
	}
	if w1 := <-done; w1.Code != http.StatusSeeOther {
		t.Errorf("first checkout = %d", w1.Code)
	}
	if e.pending() != 2 {
		t.Errorf("pending = %d", e.pending())
	}
}

// TestShopCheckout_RandomFailureIsInternal は、注文番号の乱数を読めないとき、決済の画面を作らずに開けなかった文を出し、
// 記録の種類を internal にすることを確かめます（review-brief-10 の R5-5 の (b)）。
// 不変条件: SHOP-INV-22
func TestShopCheckout_RandomFailureIsInternal(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{random: bytes.NewReader(nil)})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	w := b.checkout(form)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("checkout = %d", w.Code)
	}
	mustContain(t, w.Body.String(), checkoutUnavailable)
	if c, _ := e.stripe.counts(); c != 0 || e.orders() != 0 {
		t.Errorf("creates %d, orders %d", c, e.orders())
	}
	failed := e.logLines("shop checkout failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "stage=store") || !strings.Contains(failed[0], "kind=internal") {
		t.Errorf("L-2 = %q", failed)
	}
}

// TestShopCheckout_BelowMinimumStops は、合計が Stripe の最低額（50円。PS-46）に届かないときは決済を始めず、
// 届けば始めることを確かめます（TC-243。Q-52 の案A）。
// 不変条件: SHOP-INV-71
func TestShopCheckout_BelowMinimumStops(t *testing.T) {
	for _, c := range []struct {
		price string
		stop  bool
	}{{"49", true}, {"50", false}} {
		t.Run(c.price+"円", func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			cheap := e.item("試験の小さな部品", url.Values{"price": {c.price}}, true)
			b := e.browser()
			b.add(cheap, "1")
			_, form := b.ready("5", "13") // 宅配便（近場）は関東の区分1が0円
			w := b.checkout(form)
			if c.stop {
				body := e.failedCheckout(w, checkoutBelowMinimum)
				if !strings.Contains(body, `href="#cart-total"`) {
					t.Error("the failure does not link to the total")
				}
				return
			}
			if w.Code != http.StatusSeeOther {
				t.Fatalf("checkout = %d", w.Code)
			}
			if got := e.stripe.lastCreate(t).form.Get("shipping_options[0][shipping_rate_data][fixed_amount][amount]"); got != "0" {
				t.Errorf("shipping = %q", got)
			}
		})
	}
}

// TestShopCheckout_LongDeliveryTextIsReplaced は、決済の画面に出す文が Stripe の上限（1200文字。PS-45）を超えるときだけ、
// お届けの時期の部分を決めた文に置き換えることを確かめます（TC-244。Q-51）。
// 不変条件: SHOP-INV-72
func TestShopCheckout_LongDeliveryTextIsReplaced(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{timeout: 2 * time.Second, env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "none"}})
	b := e.browser()
	for i := range 8 {
		lead := strings.Repeat("入金から"+strconv.Itoa(i+1)+"週間以内に発送します", 20)
		lead = string([]rune(lead)[:190])
		id := e.item("試験の受注品"+strconv.Itoa(i), url.Values{"price": {"1000"}, "made_to_order": {"1"}, "lead_time": {lead}}, true)
		b.add(id, "1")
	}
	_, form := b.ready("1", "13")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d %s", w.Code, w.Body.String())
	}
	got := e.stripe.lastCreate(t).form.Get("custom_text[submit][message]")
	if n := utf8.RuneCountInString(got); n > 1200 {
		t.Errorf("message has %d runes", n)
	}
	want := "お届けの時期: 商品ごとに異なります。カートの画面の各商品の目安をご確認ください。返品とキャンセルの条件は https://shop.example.test/legal をご覧ください。"
	if got != want {
		t.Errorf("message = %q", got)
	}
}
