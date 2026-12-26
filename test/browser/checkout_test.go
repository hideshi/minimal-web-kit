package browser

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/shop"
)

// checkoutStripe は、決済の画面の作成を受け、決済の画面（支払わずに戻るリンクだけ）を出す偽の Stripe です（TASK-8 の E2E-4・E2E-5）。
// ブラウザは本物と同じ https://checkout.stripe.com/… へ移り、Chrome の名前の引き方の差し替えで、このサーバーに着く。
type checkoutStripe struct {
	srv *httptest.Server

	mu      sync.Mutex
	creates int
	cancel  map[string]string // 決済の画面の識別子 → cancel_url
	success map[string]string // 決済の画面の識別子 → success_url（識別子を入れたもの）
	status  int               // 0 でなければ、作成の要求にこの状態コードを返す
	delay   time.Duration     // 作成の応答を返すまで待つ
	states  map[string]string // 決済の画面の状態（open・expired・complete。TASK-20 の E2E-6）
	expired int               // 終わらせた決済の画面の数
	expires int               // 終了の要求の数（拒んだものを含む）
	deliver string            // 空でなければ、状態を読む応答の届け先の都道府県（TASK-11 の E2E-11）
	numbers map[string]string // 決済の画面の識別子 → metadata の注文番号
	broken  bool              // 状態を読む要求に 503 を返す
	line1   map[string]string // 決済の画面の識別子 → 届け先の番地（ある画面だけ。TASK-13 の E2E-12）
}

func newCheckoutStripe(t *testing.T) *checkoutStripe {
	t.Helper()
	s := &checkoutStripe{cancel: map[string]string{}, success: map[string]string{}, states: map[string]string{}, numbers: map[string]string{}}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *checkoutStripe) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
		_ = r.ParseForm()
		s.mu.Lock()
		s.creates++
		id := "cs_test_" + strconv.Itoa(s.creates)
		status, delay := s.status, s.delay
		if status == 0 && delay == 0 {
			s.cancel[id] = r.PostForm.Get("cancel_url")
			s.success[id] = strings.Replace(r.PostForm.Get("success_url"), "{CHECKOUT_SESSION_ID}", id, 1)
			s.states[id] = "open"
			s.numbers[id] = r.PostForm.Get("metadata[order_number]")
		}
		s.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		total := 0
		for i := 0; r.PostForm.Has(fmt.Sprintf("line_items[%d][quantity]", i)); i++ {
			u, _ := strconv.Atoi(r.PostForm.Get(fmt.Sprintf("line_items[%d][price_data][unit_amount]", i)))
			q, _ := strconv.Atoi(r.PostForm.Get(fmt.Sprintf("line_items[%d][quantity]", i)))
			total += u * q
		}
		ship, _ := strconv.Atoi(r.PostForm.Get("shipping_options[0][shipping_rate_data][fixed_amount][amount]"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": "https://checkout.stripe.com/c/pay/" + id, "amount_total": total + ship, "currency": "jpy", "status": "open"})
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/") && strings.HasSuffix(r.URL.Path, "/expire"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/"), "/expire")
		s.mu.Lock()
		s.expires++
		open := s.states[id] == "open"
		if open {
			s.states[id] = "expired"
			s.expired++
		}
		s.mu.Unlock()
		if !open {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "expired"})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")
		s.mu.Lock()
		state, deliver, broken, number, line1 := s.states[id], s.deliver, s.broken, s.numbers[id], s.line1[id]
		s.mu.Unlock()
		if broken {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		body := map[string]any{"id": id, "status": state, "metadata": map[string]any{"order_number": number}}
		if state == "complete" {
			body["payment_status"], body["payment_intent"] = "paid", "pi_"+id
		}
		if line1 == "" {
			line1 = "見本町1-2-3"
		}
		if deliver != "" {
			body["collected_information"] = map[string]any{"shipping_details": map[string]any{"name": "見本 花子",
				"address": map[string]any{"country": "JP", "postal_code": "100-0001", "state": deliver, "city": "見本市中央区", "line1": line1, "line2": "見本ビル 405"}}}
			body["customer_details"] = map[string]any{"name": "見本 花子", "email": "hanako@example.test", "phone": "+819000000000"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/c/pay/"):
		// 支払う（偽）。通知は送らず、状態だけを支払い済みにする
		s.mu.Lock()
		id := strings.TrimPrefix(r.URL.Path, "/c/pay/")
		s.states[id] = "complete"
		done := s.success[id]
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!DOCTYPE html><html lang="ja"><title>支払いました</title><h1 id="paid">支払いました</h1><a id="done" href="%s">サイトへ戻る</a></html>`, html.EscapeString(done))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/c/pay/"):
		id := strings.TrimPrefix(r.URL.Path, "/c/pay/")
		s.mu.Lock()
		back, state := s.cancel[id], s.states[id]
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if state != "open" {
			fmt.Fprint(w, `<!DOCTYPE html><html lang="ja"><title>期限切れ</title><h1 id="expired">この決済の画面は期限切れです</h1></html>`)
			return
		}
		fmt.Fprintf(w, `<!DOCTYPE html><html lang="ja"><title>偽の決済の画面</title><h1>偽の決済の画面</h1><a id="back" href="%s">戻る</a><form method="post"><button id="pay">支払う</button></form></html>`, html.EscapeString(back))
	default:
		http.NotFound(w, r)
	}
}

// newCheckoutBrowser は、checkout.stripe.com を偽の Stripe に向けた Chrome です（偽のサーバーの証明書は checkout.stripe.com のものではないので、証明書の誤りを無視する）。
func newCheckoutBrowser(t *testing.T, s *checkoutStripe) *browser {
	t.Helper()
	u, _ := url.Parse(s.srv.URL)
	return newBrowserWith(t,
		chromedp.Flag("host-resolver-rules", "MAP checkout.stripe.com "+u.Host),
		chromedp.Flag("ignore-certificate-errors", true),
		chromedp.Flag("no-proxy-server", true),
	)
}

// readyToPay は、E2E-1 と同じカートで、宅配便・東京都を選び、同意に印を付けます。
func readyToPay(t *testing.T, b *browser) {
	t.Helper()
	b.waitFor(t, `window.htmx && document.getElementById("cart-fields")`)
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	b.waitFor(t, idle+` && document.getElementById("cart-status").textContent.length > 0`)
	_ = evaluate[any](t, b, change("cart-pref", "13"))
	b.waitFor(t, idle+` && (`+totalCell+`) === "¥800（東京都）"`)
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, idle)
}

// siteCookie は、キットのセッションの Cookie と同じ SameSite=Lax で Cookie を置きます（決済の画面から戻る移動は別のサイトからの移動なので、
// Strict の Cookie は送られない。キットの Cookie が Lax であることで、戻った時にカートが見える）。
func siteCookie(serverURL string, c *http.Cookie) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		if _, err := cdp.Call(ctx, target, network.Enable, network.EnableParams{}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, target, network.SetCookie, network.SetCookieParams{Name: c.Name, Value: c.Value, URL: serverURL, SameSite: network.CookieSameSiteLax})
		return err
	})
}

const pressCheckout = `document.querySelector('#cart-form button[formaction="/cart/checkout"]').click()`

// TestCheckout_BackFromStripeChangesNothing は、「決済へ進む」で偽の Stripe の決済の画面へ移り、支払わずに戻ると、
// カートの画面に戻って中身が前のままで、支払い済みの注文が無いことを確かめます（E2E-4。AC-27）。
func TestCheckout_BackFromStripeChangesNothing(t *testing.T) {
	s := newCheckoutStripe(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	b := newCheckoutBrowser(t, s)
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)
	b.do(t, chromedp.Click("#back"))
	b.waitFor(t, `location.href === "`+f.origin+`/cart?back=1" && document.getElementById("cart-fields")`)
	if !evaluate[bool](t, b, `document.querySelector('input[name="method"][value="1"]').checked && document.getElementById("cart-pref").value === "13" && !document.getElementById("cart-consent").checked`) {
		t.Error("the choice was not kept, or the consent was")
	}
	if f.qty(f.glove) != 1 || f.qty(f.stick) != 1 {
		t.Errorf("cart = glove %d, stick %d", f.qty(f.glove), f.qty(f.stick))
	}
	if paid, pending := f.orders("paid"), f.orders("pending"); paid != 0 || pending != 1 {
		t.Errorf("paid %d, pending %d", paid, pending)
	}
}

// TestCheckout_RetryAfterStripeFails は、偽の Stripe が作成の要求に 500 を返し、次に時間切れにしたとき、そのたびにカートの画面で
// 開けなかったことを示し、戻した後の3回目で決済の画面へ移り、決済待ちの注文が1件だけであることを確かめます（E2E-5。AC-29）。
func TestCheckout_RetryAfterStripeFails(t *testing.T) {
	s := newCheckoutStripe(t)
	f := newCartFixtureWith(t, &shop.TestHooks{StripeTimeout: 500 * time.Millisecond}, "SHOP_STRIPE_API_BASE", s.srv.URL)
	b := newCheckoutBrowser(t, s)
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	const failed = `document.querySelector("#cart-alert [role=alert]") && document.querySelector("#cart-alert").textContent.includes("決済の画面を開けませんでした。カートの中身はそのままで、請求は起きていません。少し時間をおいて、もう一度「決済へ進む」を押してください。")`

	s.mu.Lock()
	s.status = http.StatusInternalServerError
	s.mu.Unlock()
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, failed)

	s.mu.Lock()
	s.status, s.delay = 0, 2*time.Second
	s.mu.Unlock()
	_ = evaluate[any](t, b, `document.getElementById("cart-alert").textContent = ""`)
	// 失敗の画面でも、同意の印は送った時のまま残る
	if !evaluate[bool](t, b, `document.getElementById("cart-consent").checked`) {
		t.Error("the consent was cleared by the failure")
		b.do(t, chromedp.Click("#cart-consent"))
	}
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, failed)
	if f.orders("pending") != 0 || f.qty(f.glove) != 1 || f.qty(f.stick) != 1 {
		t.Errorf("after failures: pending %d, cart glove %d stick %d", f.orders("pending"), f.qty(f.glove), f.qty(f.stick))
	}

	s.mu.Lock()
	s.delay = 0
	s.mu.Unlock()
	if !evaluate[bool](t, b, `document.getElementById("cart-consent").checked`) {
		b.do(t, chromedp.Click("#cart-consent"))
	}
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href.startsWith("https://checkout.stripe.com/c/pay/")`)
	if paid, pending := f.orders("paid"), f.orders("pending"); paid != 0 || pending != 1 {
		t.Errorf("paid %d, pending %d", paid, pending)
	}
}

// TestCheckout_RestartExpiresThePrevious は、「決済へ進む」→ ブラウザで戻る →「決済へ進む」で前の決済の画面が期限切れになり、
// 新しい決済の画面で支払った後にカートの画面で「決済へ進む」を押すと、新しい決済の画面を作らず「お支払いの確認中」を出すことを
// 確かめます（E2E-6。AC-61）。
func TestCheckout_RestartExpiresThePrevious(t *testing.T) {
	s := newCheckoutStripe(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	b := newCheckoutBrowser(t, s)
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)

	// ブラウザで戻り、もう一度「決済へ進む」
	b.do(t, chromedp.NavigateBack())
	b.waitFor(t, `location.href.startsWith("`+f.origin+`/cart") && document.getElementById("cart-fields")`)
	b.do(t, chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_2"`)
	if f.orders("pending") != 1 {
		t.Errorf("pending = %d", f.orders("pending"))
	}

	// 前の決済の画面は期限切れ
	b.do(t, chromedp.Navigate("https://checkout.stripe.com/c/pay/cs_test_1"))
	b.waitFor(t, `document.getElementById("expired") !== null`)

	// 新しい決済の画面で支払い、カートの画面で「決済へ進む」
	b.do(t, chromedp.Navigate("https://checkout.stripe.com/c/pay/cs_test_2"))
	b.do(t, chromedp.Click("#pay"))
	b.waitFor(t, `document.getElementById("paid") !== null`)
	b.do(t, chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.pathname === "/cart/checkout" && document.body.textContent.includes("前の決済の画面で、お支払いが済んでいます。")`)
	if evaluate[bool](t, b, `document.querySelector('button[formaction="/cart/checkout"]') !== null`) {
		t.Error("決済へ進む is offered while the payment is being confirmed")
	}
	s.mu.Lock()
	creates, expired, expires := s.creates, s.expired, s.expires
	s.mu.Unlock()
	// 終わった画面は1つ。終了の要求は2回で、支払い済みの画面への2回目は拒まれる（Q-55）
	if creates != 2 || expired != 1 || expires != 2 || f.orders("pending") != 1 {
		t.Errorf("creates %d, expired %d, expire requests %d, pending %d", creates, expired, expires, f.orders("pending"))
	}
}

// TestCheckout_ReturnShowsThanks は、偽の Stripe で支払って戻ると、セッションの Cookie が送られて完了の案内に注文番号が出て、
// 通知の前は確認中、支払い済みになった後に開き直すとお礼を出し、別のブラウザの Cookie では番号を出さないことを確かめます（AC-28・AC-63）。
func TestCheckout_ReturnShowsThanks(t *testing.T) {
	s := newCheckoutStripe(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	b := newCheckoutBrowser(t, s)
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)
	b.do(t, chromedp.Click("#pay"))
	b.waitFor(t, `document.getElementById("done") !== null`)
	b.do(t, chromedp.Click("#done"))
	back := f.origin + "/shop/thanks?session_id=cs_test_1"
	b.waitFor(t, `location.href === "`+back+`" && document.querySelector("h1").textContent === "お支払いを確認しています"`)
	number := evaluate[string](t, b, `document.querySelector("main .card strong").textContent`)
	if !strings.HasPrefix(number, "ORD-") {
		t.Errorf("order number = %q", number)
	}
	if _, err := f.db.Exec(`UPDATE shop_orders SET status = 'paid', paid_at = ?`, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	b.do(t, chromedp.Navigate(back))
	b.waitFor(t, `document.querySelector("h1").textContent === "ご注文ありがとうございます" && document.querySelector("main").textContent.includes("`+number+`")`)
	b.do(t, siteCookie(f.origin, &http.Cookie{Name: f.cookie.Name, Value: strings.Repeat("0", 32)}), chromedp.Navigate(back))
	b.waitFor(t, `document.querySelector("h1").textContent === "ご注文の完了の案内" && !document.querySelector("main").textContent.includes("`+number+`")`)
}

// notify は、決済の画面の出来事の通知（kind は checkout.session.completed など）を、署名を付けてサイトへ送ります。
func (f cartFixture) notify(t *testing.T, kind, session string) {
	t.Helper()
	event := `{"id":"evt_` + session + `","type":"` + kind + `","data":{"object":{"id":"` + session + `"}}}`
	at := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte("whsec_cart"))
	fmt.Fprintf(mac, "%d.%s", at, event)
	req, _ := http.NewRequest(http.MethodPost, f.origin+"/shop/stripe/webhook", strings.NewReader(event))
	req.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%s", at, hex.EncodeToString(mac.Sum(nil))))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook = %d", resp.StatusCode)
	}
}

// notifyPaid は、決済の画面が支払われた通知を送り、支払い済みの注文が1件になったことを確かめます。
func (f cartFixture) notifyPaid(t *testing.T, session string) {
	t.Helper()
	f.notify(t, "checkout.session.completed", session)
	if n := f.orders("paid"); n != 1 {
		t.Fatalf("paid %d, want 1", n)
	}
}

// buyMadeToOrder は、受注生産の商品を詳細から2つカートに入れ、宅配便・東京都・同意で決済へ進んで支払い、サイトに戻ります（E2E-1 の途中まで）。
func buyMadeToOrder(t *testing.T, b *browser, f cartFixture) (thanks string) {
	t.Helper()
	for _, q := range []string{`DELETE FROM shop_cart_lines`, `UPDATE shop_item_terms SET made_to_order = 1, lead_time = '入金から3週間以内に発送' WHERE price_yen = 9000`} {
		if _, err := f.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(fmt.Sprintf("%s/catalog/%d", f.origin, f.stick)))
	b.waitFor(t, `document.querySelector('select[name="quantity"]') !== null`)
	_ = evaluate[any](t, b, `document.querySelector('select[name="quantity"]').value = "2"`)
	b.do(t, chromedp.Click(`form[action^="/cart"] button[type=submit]`))
	b.waitFor(t, `location.pathname === "/cart" && window.htmx && document.getElementById("cart-fields") && document.querySelector("main").textContent.includes("¥18,000")`)
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	b.waitFor(t, idle+` && document.getElementById("cart-status").textContent.length > 0`)
	_ = evaluate[any](t, b, change("cart-pref", "13"))
	b.waitFor(t, idle+` && (`+totalCell+`) === "¥800（東京都）" && document.getElementById("cart-total").textContent.includes("¥18,800")`)
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, idle)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)
	b.do(t, chromedp.Click("#pay"))
	b.waitFor(t, `document.getElementById("done") !== null`)
	b.do(t, chromedp.Click("#done"))
	thanks = f.origin + "/shop/thanks?session_id=cs_test_1"
	b.waitFor(t, `location.href === "`+thanks+`" && document.querySelector("h1").textContent === "お支払いを確認しています"`)
	return thanks
}

// TestCheckout_BuyAndGetTheNotice は、詳細から入れた受注生産の商品を買うと、通知の後の完了の案内に注文番号と流れが出て、カートが空になり、
// 承諾等の通知が1通だけ、決済の画面で入れた宛先へ届き、運営者の一覧に出ることを確かめます（E2E-1。運営者への新着の通知は test/ の側で確かめる）。
func TestCheckout_BuyAndGetTheNotice(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver = "東京都"
	mail := newMailServer(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL, "SHOP_MAIL_API_BASE", mail.srv.URL, "SHOP_ACCEPTANCE_MAIL", "made_to_order")
	b := newCheckoutBrowser(t, s)
	thanks := buyMadeToOrder(t, b, f)
	if err := f.shop.RunMailOnce(context.Background()); err != nil || len(mail.sent()) != 0 {
		t.Fatalf("before the payment is known: %v, %d mails", err, len(mail.sent()))
	}
	f.notifyPaid(t, "cs_test_1")
	b.do(t, chromedp.Navigate(thanks))
	b.waitFor(t, `document.querySelector("h1").textContent === "ご注文ありがとうございます"`)
	text := evaluate[string](t, b, `document.querySelector("main").textContent`)
	number := evaluate[string](t, b, `document.querySelector("main .card strong").textContent`)
	for _, want := range []string{"受け取り方: 宅配便", "試験の棒は入金から3週間以内に発送", "ご注文受付のお知らせを、決済の画面で入力したメールアドレスへお送りします。"} {
		if !strings.Contains(text, want) {
			t.Errorf("the thanks page lacks %q", want)
		}
	}
	for range 2 {
		if err := f.shop.RunMailOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	sent := mail.sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d mails, want 1", len(sent))
	}
	for _, want := range []string{"hanako@example.test", number, "・試験の棒 × 2  18,000円", "18,800円（税込）", "お届けの時期: 入金から3週間以内に発送", "見本の工房", "東京都見本区見本1-2-3", "03-0000-0000"} {
		if !strings.Contains(sent[0], want) {
			t.Errorf("the mail lacks %q:\n%s", want, sent[0])
		}
	}
	b.do(t, chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `document.querySelector("main") && !document.getElementById("cart-fields")`)
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin), chromedp.Navigate(f.origin+"/admin/shop/orders"))
	b.waitFor(t, `document.querySelector("tbody tr") && document.querySelector("tbody tr").textContent.includes("`+number+`")`)
}

// shipInBrowser は、注文の詳細から編集を開き、ヤマト運輸の番号 numbers で「発送済み」にして保存します。
func shipInBrowser(t *testing.T, b *browser, numbers string) {
	t.Helper()
	b.do(t, chromedp.Click(".action-bar a.btn-primary"))
	b.waitFor(t, `document.querySelector("h1").textContent === "注文の編集"`)
	b.do(t, chromedp.Click(`input[name="status"][value="shipped"]`), chromedp.Click(`input[name="carrier"][value="ヤマト運輸"]`))
	_ = evaluate[any](t, b, fmt.Sprintf(`document.querySelector('textarea[name="tracking"]').value = %q`, numbers))
	b.do(t, chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.querySelector("h1").textContent.startsWith("注文: ORD-")`)
}

// openFirstOrder は、システム管理者で注文の一覧を開き、先頭の注文の詳細へ進みます。
func openFirstOrder(t *testing.T, b *browser, f cartFixture) {
	t.Helper()
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin), chromedp.Navigate(f.origin+"/admin/shop/orders"))
	b.waitFor(t, `document.querySelector("tbody tr a") !== null`)
	b.do(t, chromedp.Click("tbody tr a"))
	b.waitFor(t, `document.querySelector("h1").textContent.startsWith("注文: ORD-")`)
}

// TestCheckout_CopyEmail は、注文の詳細のアイコンのボタンで、メールアドレスがクリップボードに入り、結果を知らせてフォーカスが残ることと、
// クリップボードに書けないときは、書けないことを知らせることを確かめます。
// 不変条件: SHOP-INV-88
func TestCheckout_CopyEmail(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver = "東京都"
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL, "SHOP_ACCEPTANCE_MAIL", "none", "SHOP_SHIPMENT_MAIL", "on")
	b := newCheckoutBrowser(t, s)
	_ = buyMadeToOrder(t, b, f)
	f.notifyPaid(t, "cs_test_1")
	openFirstOrder(t, b, f)
	const button, status = `button[data-copy="order-email"]`, `document.getElementById("order-email-status").textContent`
	b.waitFor(t, `!document.querySelector('`+button+`').hidden`)
	_ = evaluate[any](t, b, `window.copied = "", navigator.clipboard.writeText = async v => { window.copied = v }, null`)
	// 知らせの文が出ても、表の列の幅と行の高さが動かない
	const box = `(() => { const r = document.getElementById("order-email").closest("tr"); return [r.cells[0].getBoundingClientRect().width, r.getBoundingClientRect().height, document.documentElement.scrollWidth].join(" ") })()`
	for _, width := range []int64{1000, 360} {
		_ = evaluate[any](t, b, `document.getElementById("order-email-status").textContent = "", null`)
		b.do(t, chromedp.EmulateViewport(width, 700))
		before := evaluate[string](t, b, box)
		b.do(t, chromedp.Click(button))
		b.waitFor(t, status+` === "コピーしました"`)
		if after := evaluate[string](t, b, box); after != before {
			t.Errorf("%dpx: the table moved from %s to %s", width, before, after)
		}
	}
	if got := evaluate[string](t, b, `window.copied`); got != "hanako@example.test" {
		t.Errorf("copied %q", got)
	}
	if !evaluate[bool](t, b, `document.activeElement === document.querySelector('`+button+`')`) {
		t.Error("the focus left the button")
	}
	_ = evaluate[any](t, b, `navigator.clipboard.writeText = async () => { throw new Error("denied") }, null`)
	b.do(t, chromedp.Click(button))
	b.waitFor(t, status+`.startsWith("コピーできませんでした。")`)
}

const shipmentCell = `[...document.querySelectorAll("th")].find(e => e.textContent === "発送のお知らせ").nextElementSibling.textContent`

// TestCheckout_ShipAndNotify は、支払い済みの注文を、送り状番号2つで発送済みにすると、出荷の知らせが1通届き、番号を直した後の送り直しで、
// 確認の画面を経てもう1通届くことを確かめます（E2E-2。AC-38・AC-39・AC-56・AC-58・AC-74）。
func TestCheckout_ShipAndNotify(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver = "東京都"
	mail := newMailServer(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL, "SHOP_MAIL_API_BASE", mail.srv.URL, "SHOP_ACCEPTANCE_MAIL", "none", "SHOP_SHIPMENT_MAIL", "on")
	b := newCheckoutBrowser(t, s)
	_ = buyMadeToOrder(t, b, f)
	f.notifyPaid(t, "cs_test_1")
	run := func(want int) {
		t.Helper()
		if err := f.shop.RunMailOnce(context.Background()); err != nil || len(mail.sent()) != want {
			t.Fatalf("%v, %d mails, want %d", err, len(mail.sent()), want)
		}
	}
	run(0)
	openFirstOrder(t, b, f)
	b.waitFor(t, shipmentCell+` === "発送済みにしたときに送ります"`)
	shipInBrowser(t, b, "1111-2222-3333\n1111-2222-3344")
	b.waitFor(t, `document.body.textContent.includes("保存しました。発送のお知らせの送信を受け付けました。") && `+shipmentCell+` === "送信中"`)
	run(1)
	number := evaluate[string](t, b, `document.querySelector("h1").textContent.replace("注文: ", "")`)
	first := mail.sent()[0]
	for _, want := range []string{"hanako@example.test", number, "・試験の棒 × 2", "運送会社: ヤマト運輸", "送り状番号（2個口）:", "・1111-2222-3333", "・1111-2222-3344"} {
		if !strings.Contains(first, want) {
			t.Errorf("the mail lacks %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "http") {
		t.Errorf("the mail has a link:\n%s", first)
	}
	b.do(t, chromedp.Reload())
	b.waitFor(t, shipmentCell+` === "送信済み"`)
	text := evaluate[string](t, b, `document.querySelector("main").textContent`)
	for _, want := range []string{"送り状番号（2個口）", "1111-2222-33331111-2222-3344", "¥18,000", "¥800", "¥18,800", "宅配便（東京都）", "発送済み", "見本 花子"} {
		if !strings.Contains(text, want) {
			t.Errorf("the detail lacks %q", want)
		}
	}

	// 番号を直して保存しても届かず、送り直すと、確認の画面に出た宛先へ、直した番号で届く
	shipInBrowser(t, b, "5555-6666-7777")
	b.waitFor(t, `document.body.textContent.includes("5555-6666-7777")`)
	run(1)
	b.do(t, chromedp.EmulateViewport(320, 640), chromedp.Click(`a[href$="/resend"]`))
	b.waitFor(t, `document.querySelector("h1").textContent === "発送のお知らせの送り直しの確認" && document.querySelector("main").textContent.includes("hanako@example.test") && document.querySelector(".card").textContent.includes("5555-6666-7777") && document.documentElement.scrollWidth <= innerWidth`)
	// 確認の画面を開いている間に番号が変わると、送らずに今の中身を出し直す（TC-263）
	if _, err := f.db.Exec(`UPDATE shop_parcels SET tracking_no = '5555-6666-8888'`); err != nil {
		t.Fatal(err)
	}
	b.do(t, chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.querySelector('[role="alert"]')?.textContent.includes("運送会社か送り状番号が変わりました。") && document.querySelector(".card").textContent.includes("5555-6666-8888") && document.documentElement.scrollWidth <= innerWidth`)
	run(1)
	b.do(t, chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.body.textContent.includes("発送のお知らせの送信を受け付けました。") && !document.querySelector('a[href$="/resend"]')`)
	run(2)
	run(2)
	if second := mail.sent()[1]; !strings.Contains(second, "送り状番号: 5555-6666-8888") || strings.Contains(second, "1111-2222-3333") {
		t.Errorf("the second mail:\n%s", second)
	}
}

// TestCheckout_ShipmentTakenBack は、発送済みにした直後、送られる前に製作中へ戻すと、出荷の知らせが届かず、取り消しと出ることを確かめます
// （E2E-10。AC-72）。
func TestCheckout_ShipmentTakenBack(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver = "東京都"
	mail := newMailServer(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL, "SHOP_MAIL_API_BASE", mail.srv.URL, "SHOP_ACCEPTANCE_MAIL", "none", "SHOP_SHIPMENT_MAIL", "on")
	b := newCheckoutBrowser(t, s)
	_ = buyMadeToOrder(t, b, f)
	f.notifyPaid(t, "cs_test_1")
	openFirstOrder(t, b, f)
	shipInBrowser(t, b, "1111-2222-3333")
	b.do(t, chromedp.Click(".action-bar a.btn-primary"))
	b.waitFor(t, `document.querySelector("main").textContent.includes("まだ送っていない発送のお知らせは取り消します（送りません）。")`)
	b.do(t, chromedp.Click(`input[name="status"][value="making"]`), chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.body.textContent.includes("まだ送っていなかった発送のお知らせは取り消しました。") && `+shipmentCell+` === "取り消し（発送済みから戻したため）"`)
	if err := f.shop.RunMailOnce(context.Background()); err != nil || len(mail.sent()) != 0 {
		t.Errorf("%v, %d mails, want 0", err, len(mail.sent()))
	}
}

// TestCheckout_HandOverWithoutMail は、在庫品を手渡しで買うと、都道府県も同意も聞かれず、完了の案内に受け取り方の説明が出て、
// 受け渡し済みにしてもメールが届かないことを確かめます（E2E-3。AC-14・AC-54・AC-57・AC-64）。
func TestCheckout_HandOverWithoutMail(t *testing.T) {
	s := newCheckoutStripe(t)
	mail := newMailServer(t)
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL, "SHOP_MAIL_API_BASE", mail.srv.URL, "SHOP_ACCEPTANCE_MAIL", "made_to_order", "SHOP_SHIPMENT_MAIL", "on")
	var hand int
	if err := f.db.QueryRow(`SELECT id FROM shop_methods WHERE needs_address = 0`).Scan(&hand); err != nil {
		t.Fatal(err)
	}
	const how = "大会の会場で、当日にお渡しします"
	if _, err := f.db.Exec(`UPDATE shop_methods SET description = ? WHERE id = ?`, how, hand); err != nil {
		t.Fatal(err)
	}
	b := newCheckoutBrowser(t, s)
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `window.htmx && document.getElementById("cart-fields") !== null`)
	b.do(t, chromedp.Click(fmt.Sprintf(`input[name="method"][value="%d"]`, hand)))
	b.waitFor(t, idle+` && document.querySelector("main").textContent.includes("`+how+`") && !document.getElementById("cart-consent")`)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)
	b.do(t, chromedp.Click("#pay"))
	b.waitFor(t, `document.getElementById("done") !== null`)
	f.notifyPaid(t, "cs_test_1")
	b.do(t, chromedp.Click("#done"))
	b.waitFor(t, `document.querySelector("h1").textContent === "ご注文ありがとうございます" && document.querySelector("main").textContent.includes("`+how+`")`)
	openFirstOrder(t, b, f)
	b.do(t, chromedp.Click(".action-bar a.btn-primary"))
	b.waitFor(t, `document.querySelector("h1").textContent === "注文の編集" && !document.querySelector('textarea[name="tracking"]')`)
	b.do(t, chromedp.Click(`input[name="status"][value="handed_over"]`), chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.body.textContent.includes("保存しました。") && `+shipmentCell+` === "送らない（理由: 手渡し）" && !document.querySelector('a[href$="/resend"]')`)
	if err := f.shop.RunMailOnce(context.Background()); err != nil || len(mail.sent()) != 0 || f.orders("handed_over") != 1 {
		t.Errorf("%v, %d mails, want 0", err, len(mail.sent()))
	}
}

// TestCheckout_NoticeFailsAndIsSentByHand は、送信サービスが 503 を返し続けて送れなかった注文で、運営者が詳細のひな形を開き、
// 自分で知らせたことを記録すると、印とひな形が消え、注文は支払い済みのままで、それ以上送られないことを確かめます（E2E-9。AC-50・AC-69・AC-70）。
func TestCheckout_NoticeFailsAndIsSentByHand(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver = "東京都"
	mail := newMailServer(t)
	mail.status.Store(http.StatusServiceUnavailable)
	var ahead atomic.Int64
	now := func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
	f := newCartFixtureWith(t, &shop.TestHooks{Now: now}, "SHOP_STRIPE_API_BASE", s.srv.URL, "SHOP_MAIL_API_BASE", mail.srv.URL)
	b := newCheckoutBrowser(t, s)
	_ = buyMadeToOrder(t, b, f)
	f.notifyPaid(t, "cs_test_1")
	for range 8 {
		if err := f.shop.RunMailOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		ahead.Add(int64(6*time.Hour + time.Minute))
	}
	if n := len(mail.sent()); n != 6 {
		t.Fatalf("tried %d times, want 6", n)
	}
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin), chromedp.Navigate(f.origin+"/admin/shop/orders"))
	b.waitFor(t, `document.querySelector("tbody tr") && document.querySelector("tbody tr").textContent.includes("送信に失敗")`)
	b.do(t, chromedp.Click("tbody tr a"))
	b.waitFor(t, `document.querySelector(".alert-warning") && document.querySelector(".alert-warning").textContent.includes("ご注文受付のお知らせを送れませんでした。")`)
	// キーボードで注意書きのリンクからひな形へ移れ、狭い幅でも画面からはみ出さない（移った位置は1px未満の丸めのずれを許す）
	b.do(t, chromedp.EmulateViewport(360, 640), chromedp.Click(`.alert-warning a[href="#acceptance-template"]`))
	b.waitFor(t, `(() => { const r = document.getElementById("acceptance-template").getBoundingClientRect(); return r.top > -1 && r.top < innerHeight && r.left >= 0 && r.right <= innerWidth && document.documentElement.scrollWidth <= innerWidth; })()`)
	// 狭い幅でも、文の最後まで欄の中に見える（Q-76）
	for _, width := range []int64{360, 320} {
		b.do(t, chromedp.EmulateViewport(width, 640))
		b.waitFor(t, fmt.Sprintf(`innerWidth === %d && (() => { const a = document.getElementById("acceptance-template"); return a.scrollHeight <= a.clientHeight; })()`, width))
	}
	text := evaluate[string](t, b, `document.getElementById("acceptance-template").value`)
	for _, want := range []string{"（お名前）様\n", "商品と数量: 試験の棒 × 2\n", "お受けした金額（合計）: 18,800円（税込）\n  内訳 商品 18,000円、送料 800円\n", "お届けの時期: 入金から3週間以内に発送\n（ご注文の商品は、まとめて1回でお送りします）\n", "住所: 東京都見本区見本1-2-3", "電話番号: 03-0000-0000"} {
		if !strings.Contains(text, want) {
			t.Errorf("the template lacks %q:\n%s", want, text)
		}
	}
	if !evaluate[bool](t, b, `document.getElementById("acceptance-template").readOnly && document.getElementById("acceptance-template").labels.length === 1`) {
		t.Error("the template is not a labelled read-only field")
	}
	b.do(t, chromedp.EmulateViewport(1100, 900), chromedp.Click(".alert-warning button"))
	b.waitFor(t, `document.body.textContent.includes("自分で知らせたことを記録しました。") && document.body.textContent.includes("手で知らせた") && !document.querySelector(".alert-warning") && !document.getElementById("acceptance-template")`)
	b.do(t, chromedp.Navigate(f.origin+"/admin/shop/orders"))
	b.waitFor(t, `document.querySelector("tbody tr") && !document.querySelector("tbody tr").textContent.includes("送信に失敗")`)
	mail.status.Store(0)
	if err := f.shop.RunMailOnce(context.Background()); err != nil || len(mail.sent()) != 6 || f.orders("paid") != 1 {
		t.Errorf("after the record: %v, %d mails, paid %d", err, len(mail.sent()), f.orders("paid"))
	}
}

// mailServer は、送信の要求の本文を覚える偽の送信サービス（SendGrid の形）です。
type mailServer struct {
	srv    *httptest.Server
	status atomic.Int64 // 0 でなければ、この状態コードを返す
	mu     sync.Mutex
	bodies []string
}

func newMailServer(t *testing.T) *mailServer {
	t.Helper()
	m := &mailServer{}
	m.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body strings.Builder
		var decoded map[string]any
		_ = json.NewDecoder(r.Body).Decode(&decoded)
		var walk func(any)
		walk = func(v any) {
			switch v := v.(type) {
			case string:
				body.WriteString(v + "\n")
			case []any:
				for _, x := range v {
					walk(x)
				}
			case map[string]any:
				for _, x := range v {
					walk(x)
				}
			}
		}
		walk(decoded)
		m.mu.Lock()
		m.bodies = append(m.bodies, body.String())
		m.mu.Unlock()
		status := int(m.status.Load())
		if status == 0 {
			status = http.StatusAccepted
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mailServer) sent() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.bodies...)
}

// TestCheckout_ReviewIsShownToTheAdmin は、選んだ都道府県と違う都道府県へ届ける支払いの通知を受けた後、運営者が一覧を開くと要確認の印が、
// 注文番号から詳細を開くと両方の都道府県と地域と、送料が変わる可能性が出て、注意書きに額が無いことを確かめます（E2E-11。AC-36・AC-73）。
func TestCheckout_ReviewIsShownToTheAdmin(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver = "福岡県"
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	for _, q := range []string{`INSERT INTO shop_zones (id, name, sort) VALUES (2, '九州', 2)`, `INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (40, 2)`} {
		if _, err := f.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	b := newCheckoutBrowser(t, s)
	b.do(t, siteCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	readyToPay(t, b)
	_ = evaluate[any](t, b, pressCheckout)
	b.waitFor(t, `location.href === "https://checkout.stripe.com/c/pay/cs_test_1"`)
	b.do(t, chromedp.Click("#pay"))
	b.waitFor(t, `document.getElementById("done") !== null`)

	f.notifyPaid(t, "cs_test_1")

	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin), chromedp.Navigate(f.origin+"/admin/shop/orders"))
	b.waitFor(t, `document.querySelector("tbody tr") && document.querySelector("tbody tr").textContent.includes("要確認")`)
	b.do(t, chromedp.Click("tbody tr a"))
	b.waitFor(t, `document.querySelector("h1").textContent.startsWith("注文: ORD-") && document.querySelector(".alert-warning")`)
	text := evaluate[string](t, b, `document.querySelector(".alert-warning").textContent`)
	for _, want := range []string{"選んだ都道府県（東京都）", "お届け先の都道府県（福岡県）", "「関東」から「九州」", "送料が変わることがあります。"} {
		if !strings.Contains(text, want) {
			t.Errorf("the note %q lacks %q", text, want)
		}
	}
	if strings.ContainsAny(text, "¥円") {
		t.Errorf("the note has an amount: %q", text)
	}
	// 要確認を外し、編集で発送済みにして、詳細へ戻る（TASK-12）
	b.do(t, chromedp.Click(".alert-warning button"))
	b.waitFor(t, `document.body.textContent.includes("要確認を外しました。") && !document.querySelector(".alert-warning")`)
	b.do(t, chromedp.Click(".action-bar a.btn-primary"))
	b.waitFor(t, `document.querySelector("h1").textContent === "注文の編集"`)
	// スマホの幅で保存できなかったとき、開いた位置に、誤りのある最初の欄の文が見える
	b.do(t, chromedp.EmulateViewport(360, 640), chromedp.Click(`input[name="status"][value="shipped"]`), chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `(() => { const e = document.getElementById("order-carrier-error"); if (!e) return false; const r = e.getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight && document.activeElement.id === "order-carrier"; })()`)
	b.do(t, chromedp.EmulateViewport(1100, 900))
	b.do(t, chromedp.Click(`input[name="status"][value="shipped"]`), chromedp.Click(`input[name="carrier"][value="ヤマト運輸"]`),
		chromedp.SendKeys(`textarea[name="tracking"]`, "1111-2222-3333"), chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.body.textContent.includes("保存しました。") && document.body.textContent.includes("1111-2222-3333")`)
	if f.orders("shipped") != 1 {
		t.Error("the order is not shipped")
	}
}

// TestCheckout_SharedTrackingNumber は、発送済みの注文 A と同じ運送会社と送り状番号を、届け先が同じ注文 B には保存でき、違う注文 C には
// 保存できず、Stripe から読めないときは確かめられなかったことが出ることを確かめます（E2E-12。AC-75・AC-77・AC-78）。
func TestCheckout_SharedTrackingNumber(t *testing.T) {
	s := newCheckoutStripe(t)
	s.deliver, s.line1 = "東京都", map[string]string{"cs_e2e_C": "見本町1-2-4"}
	f := newCartFixture(t, "SHOP_STRIPE_API_BASE", s.srv.URL)
	now, ids := time.Now().Unix(), map[string]int64{}
	for _, name := range []string{"A", "B", "C"} {
		res, err := f.db.Exec(`INSERT INTO shop_orders (number, status, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, paid_at, updated_at)
			VALUES (?, 'paid', '宅配便', 1, 13, 3000, 800, 3800, ?, ?, 0, ?, ?, ?)`, "ORD-E2E-"+name, "cs_e2e_"+name, now, now, now, now)
		if err != nil {
			t.Fatal(err)
		}
		ids[name], _ = res.LastInsertId()
	}
	b := newCheckoutBrowser(t, s)
	admin, _ := authtest.NewAccountSession(t, f.db, "admin")
	b.do(t, siteCookie(f.origin, admin))
	ship := func(name string) {
		b.do(t, chromedp.Navigate(fmt.Sprintf("%s/admin/shop/orders/%d/edit", f.origin, ids[name])),
			chromedp.Click(`input[name="status"][value="shipped"]`), chromedp.Click(`input[name="carrier"][value="ヤマト運輸"]`),
			chromedp.SendKeys(`textarea[name="tracking"]`, "1111-2222-3333"), chromedp.Click("main form button[type=submit]"))
	}
	for _, name := range []string{"A", "B"} {
		ship(name)
		b.waitFor(t, `document.body.textContent.includes("保存しました。") && document.body.textContent.includes("1111-2222-3333")`)
	}
	refused := func(want string) {
		ship("C")
		b.waitFor(t, `document.getElementById("order-tracking-error") && document.getElementById("order-tracking-error").textContent.includes("`+want+`")`)
		page := evaluate[string](t, b, `document.body.textContent`)
		if !strings.Contains(page, "注文 ORD-E2E-A") || strings.Contains(page, "見本 花子") || strings.Contains(page, "見本町") {
			t.Errorf("the page lacks the other order or has its addressee: %q", page)
		}
		if f.orders("shipped") != 2 || f.orders("paid") != 1 {
			t.Error("the refused order changed")
		}
	}
	refused("お届け先の氏名か住所が違うため、まとめられません。")
	s.mu.Lock()
	s.broken = true
	s.mu.Unlock()
	refused("Stripe から確かめられなかったため、保存していません。")
}
