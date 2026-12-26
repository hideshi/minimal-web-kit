package test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
)

// 決済の始め直し（TASK-20。design.md の DD-8 の「決済の始め直し」の手順2）の試験です。

const (
	checkoutPreviousPaid = "前の決済の画面で、お支払いが済んでいます。確認できると、お支払い済みの商品はこのカートから外れます。少し待ってから、この画面を開き直してください。"
	checkoutPreviousOpen = "さきほど開いた決済の画面を閉じられませんでした。"
)

// pendingSession は、決済待ちの注文の決済の画面の識別子を、古い順に返します。
func (e *checkoutShop) pendingSessions() []string {
	e.t.Helper()
	rows, err := e.run.db.Query(`SELECT stripe_session_id FROM shop_orders WHERE status = 'pending' ORDER BY id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// startedCheckout は、A×1 のカートで「決済へ進む」を押し、決済の画面へ移ったことを確かめます。
func (e *checkoutShop) startedCheckout(b *shopBrowser) {
	e.t.Helper()
	_, form := b.ready("1", "13")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		e.t.Fatalf("checkout = %d", w.Code)
	}
}

// TestShopRestart_ExpiresThePrevious は、決済待ちの注文がある同じカートでもう一度「決済へ進む」と、
// 前の決済の画面を終わらせ、前の注文を消して新しく作ることを確かめます（TC-78）。
// 不変条件: SHOP-INV-55
func TestShopRestart_ExpiresThePrevious(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	e.startedCheckout(b)
	e.startedCheckout(b)
	if c, x := e.stripe.counts(); c != 2 || x != 1 {
		t.Errorf("creates %d, expires %d", c, x)
	}
	if got := e.stripe.expires[0].path; got != "/v1/checkout/sessions/cs_test_1/expire" {
		t.Errorf("expired %s", got)
	}
	if got := e.pendingSessions(); len(got) != 1 || got[0] != "cs_test_2" {
		t.Errorf("pending = %v", got)
	}
	if n := e.orders(); n != 1 {
		t.Errorf("orders = %d (the previous one was not removed)", n)
	}
}

// TestShopRestart_PaidPreviousStops は、前の決済の画面が支払われていたら、新しく作らず「お支払いの確認中」を出し、
// 前の注文を決済待ちのまま残すことを確かめます（TC-79）。
// 不変条件: SHOP-INV-55
func TestShopRestart_PaidPreviousStops(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	e.startedCheckout(b)
	e.stripe.setState("cs_test_1", "complete")
	_, form := b.ready("1", "13")
	w := b.checkout(form)
	if w.Code != http.StatusOK {
		t.Fatalf("checkout = %d", w.Code)
	}
	body := w.Body.String()
	mustContain(t, body, checkoutPreviousPaid)
	if strings.Contains(body, `formaction="/cart/checkout"`) || strings.Contains(body, `action="/cart/checkout"`) {
		t.Error("the page offers 決済へ進む while the previous payment is being confirmed")
	}
	if c, x := e.stripe.counts(); c != 1 || x != 1 || e.stripe.readCount() != 1 {
		t.Errorf("creates %d, expires %d, reads %d", c, x, e.stripe.readCount())
	}
	if got := e.pendingSessions(); len(got) != 1 || got[0] != "cs_test_1" {
		t.Errorf("pending = %v", got)
	}
	failed := e.logLines("shop checkout failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "stage=stripe_expire") || !strings.Contains(failed[0], "kind=already_complete") {
		t.Errorf("L-2 = %q", failed)
	}
}

// TestShopRestart_UnclearPrevious は、前の決済の画面を終わらせる要求が時間切れか拒否のとき、状態を読んで決めることを確かめます
// （TC-80。期限の切れた決済待ちで詰まらないこと: review-brief-10 の R5-3）。
// 不変条件: SHOP-INV-55
func TestShopRestart_UnclearPrevious(t *testing.T) {
	cases := []struct {
		name     string
		set      func(e *checkoutShop)
		proceeds bool
	}{
		{"時間切れで期限切れ", func(e *checkoutShop) {
			e.stripe.set(func(f *fakeStripe) { f.expireDelay = time.Second })
			e.stripe.setState("cs_test_1", "expired")
		}, true},
		{"時間切れで開いている", func(e *checkoutShop) {
			e.stripe.set(func(f *fakeStripe) { f.expireDelay = time.Second })
		}, false},
		{"時間切れで読めない", func(e *checkoutShop) {
			e.stripe.set(func(f *fakeStripe) { f.expireDelay, f.readStatus = time.Second, 500 })
		}, false},
		{"Stripe が期限で消した", func(e *checkoutShop) {
			e.stripe.setState("cs_test_1", "expired")
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{timeout: 300 * time.Millisecond})
			b := e.browser()
			b.add(e.it.A, "1")
			e.startedCheckout(b)
			c.set(e)
			_, form := b.ready("1", "13")
			w := b.checkout(form)
			creates, _ := e.stripe.counts()
			if e.stripe.readCount() != 1 {
				t.Errorf("reads = %d", e.stripe.readCount())
			}
			if c.proceeds {
				if w.Code != http.StatusSeeOther || creates != 2 {
					t.Fatalf("checkout = %d, creates %d", w.Code, creates)
				}
				if got := e.pendingSessions(); len(got) != 1 || got[0] != "cs_test_2" {
					t.Errorf("pending = %v", got)
				}
				return
			}
			if w.Code != http.StatusOK || creates != 1 {
				t.Fatalf("checkout = %d, creates %d", w.Code, creates)
			}
			mustContain(t, w.Body.String(), checkoutPreviousOpen, "決済へ進む")
			if got := e.pendingSessions(); len(got) != 1 || got[0] != "cs_test_1" {
				t.Errorf("pending = %v", got)
			}
			failed := e.logLines("shop checkout failed")
			if len(failed) != 1 || !strings.Contains(failed[0], "stage=stripe_expire") || !strings.Contains(failed[0], "kind=timeout") {
				t.Errorf("L-2 = %q", failed)
			}
		})
	}
}

// TestShopRestart_TwoTabs は、同じカートの「決済へ進む」を2つ同時に送っても、1つずつ処理され、決済待ちの注文は
// 最後に1件だけで、終了の要求が1回、作成の要求が2回であることを確かめます（TC-81）。
// 不変条件: SHOP-INV-55
func TestShopRestart_TwoTabs(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{timeout: 2 * time.Second})
	e.stripe.set(func(f *fakeStripe) { f.delay = 100 * time.Millisecond })
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	other := *b
	var wg sync.WaitGroup
	res := make([]*httptest.ResponseRecorder, 2)
	for i, br := range []*shopBrowser{b, &other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = br.checkout(form)
		}()
	}
	wg.Wait()
	if res[0].Code != http.StatusSeeOther || res[1].Code != http.StatusSeeOther {
		t.Fatalf("codes %d %d", res[0].Code, res[1].Code)
	}
	if c, x := e.stripe.counts(); c != 2 || x != 1 {
		t.Errorf("creates %d, expires %d", c, x)
	}
	pending := e.pendingSessions()
	if len(pending) != 1 {
		t.Fatalf("pending = %v", pending)
	}
	// 開いている決済の画面は、残った注文のものだけ
	for _, id := range []string{"cs_test_1", "cs_test_2"} {
		e.stripe.mu.Lock()
		state := e.stripe.states[id]
		e.stripe.mu.Unlock()
		if (state == "open") != (id == pending[0]) {
			t.Errorf("%s is %s (pending %s)", id, state, pending[0])
		}
	}
}

// TestShopRestart_NothingToExpire は、決済待ちの無いカートでは、終了の要求も状態を読む要求も送らないことを確かめます（TC-82）。
// 不変条件: SHOP-INV-55
func TestShopRestart_NothingToExpire(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	e.startedCheckout(b)
	if c, x := e.stripe.counts(); c != 1 || x != 0 || e.stripe.readCount() != 0 {
		t.Errorf("creates %d, expires %d, reads %d", c, x, e.stripe.readCount())
	}
}

// TestShopRestart_CartEmptiedBeforeSave は、作成の要求の後、保存の前にカートが空にされたら（前の画面の支払いの反映）、
// 注文を保存せず、作った決済の画面を終わらせることを確かめます（TC-191。形式モデルの I-1）。
// 不変条件: SHOP-INV-55
func TestShopRestart_CartEmptiedBeforeSave(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	e.stripe.set(func(f *fakeStripe) {
		f.onCreate = func() {
			if _, err := e.run.db.Exec(`DELETE FROM shop_cart_lines`); err != nil {
				t.Error(err)
			}
		}
	})
	w := b.checkout(form)
	if w.Code == http.StatusSeeOther {
		t.Fatalf("moved to %s", w.Header().Get("Location"))
	}
	if e.orders() != 0 {
		t.Error("an order was saved")
	}
	if _, x := e.stripe.counts(); x != 1 {
		t.Errorf("expires = %d", x)
	}
}

// TestShopRestart_SaveFailureCompensates は、注文の保存に失敗したら、作った決済の画面を終わらせ、カートを変えず、
// 決済の画面へ移さないことを確かめます（TC-192）。
// 不変条件: SHOP-INV-22
func TestShopRestart_SaveFailureCompensates(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	b := e.browser()
	b.add(e.it.A, "2")
	_, form := b.ready("1", "13")
	e.stripe.set(func(f *fakeStripe) {
		f.onCreate = func() {
			if _, err := e.run.db.Exec(`CREATE TEMP TRIGGER fail_order BEFORE INSERT ON shop_orders BEGIN SELECT RAISE(ABORT, 'test'); END`); err != nil {
				t.Error(err)
			}
		}
	})
	w := b.checkout(form)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("checkout = %d", w.Code)
	}
	mustContain(t, w.Body.String(), checkoutUnavailable)
	if e.orders() != 0 {
		t.Error("an order was saved")
	}
	if _, x := e.stripe.counts(); x != 1 {
		t.Errorf("expires = %d", x)
	}
	if n := e.count("SELECT coalesce(sum(quantity), 0) FROM shop_cart_lines"); n != 2 {
		t.Errorf("cart quantity = %d", n)
	}
	failed := e.logLines("shop checkout failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "stage=store") || !strings.Contains(failed[0], "kind=db") {
		t.Errorf("L-2 = %q", failed)
	}
}

// TestShopRestart_OtherOwnersUntouched は、決済の始め直しが、ほかの所有者の決済待ちの注文に触れないことを確かめます（TC-200）。
// 不変条件: SHOP-INV-55
func TestShopRestart_OtherOwnersUntouched(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	first, second := e.browser(), e.browser()
	first.add(e.it.A, "1")
	second.add(e.it.A, "1")
	e.startedCheckout(first)
	e.startedCheckout(second)
	if c, x := e.stripe.counts(); c != 2 || x != 0 || e.stripe.readCount() != 0 {
		t.Errorf("creates %d, expires %d, reads %d", c, x, e.stripe.readCount())
	}
	if got := e.pendingSessions(); len(got) != 2 {
		t.Errorf("pending = %v", got)
	}
}

// TestShopRestart_BusyOwnerDoesNotWait は、同じ所有者の前の要求が長く続くとき、2つ目の要求は決めた時間より長く待たず、
// 開けなかった文で返すことを確かめます（review-brief-11 の R6-1）。
// 不変条件: SHOP-INV-55
func TestShopRestart_BusyOwnerDoesNotWait(t *testing.T) {
	e := newCheckoutShopHooks(t, checkoutOpts{timeout: 3 * time.Second}, func(h *shop.TestHooks) { h.LockWait = 200 * time.Millisecond })
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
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
	other := *b
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- b.checkout(form) }()
	<-entered
	start := time.Now()
	w := other.checkout(form)
	waited := time.Since(start)
	close(release)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("second checkout = %d", w.Code)
	}
	mustContain(t, w.Body.String(), checkoutUnavailable)
	if waited > time.Second {
		t.Errorf("waited %v", waited)
	}
	if w1 := <-done; w1.Code != http.StatusSeeOther {
		t.Errorf("first checkout = %d", w1.Code)
	}
	if c, _ := e.stripe.counts(); c != 1 {
		t.Errorf("creates = %d", c)
	}
}

// TestShopRestart_TestHooksOnlyFromTests は、試験の差し替えの口（SetTestHooks）を、製品のコードが呼ばないことを確かめます
// （OOP-CKO-1。design.md の DD-2 の「試験のための入口」）。
func TestShopRestart_TestHooksOnlyFromTests(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), ".SetTestHooks(") {
			t.Errorf("%s calls SetTestHooks", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestShopRestart_ExpireAnswerMustSayExpired は、前の画面を終わらせる要求が 200 でも、応答が「同じ画面が終わった」と
// 言わなければ終わったとせず、状態を読み、読んだ応答も同じ画面のものでなければ作らないことを確かめます（review-brief-12 の R7-1）。
// 不変条件: SHOP-INV-55
func TestShopRestart_ExpireAnswerMustSayExpired(t *testing.T) {
	cases := []struct {
		name, expire, read string
		proceeds           bool
	}{
		{"終了が open のまま", `{"id":"cs_test_1","status":"open"}`, "", false},
		{"終了の本文が空", `{}`, "", false},
		{"終了が別の画面", `{"id":"cs_test_9","status":"expired"}`, "", false},
		{"読んだのが別の画面", `{"id":"cs_test_1","status":"open"}`, `{"id":"cs_test_9","status":"expired"}`, false},
		{"終了は空だが読むと期限切れ", `{}`, `{"id":"cs_test_1","status":"expired"}`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			b := e.browser()
			b.add(e.it.A, "1")
			e.startedCheckout(b)
			e.stripe.set(func(f *fakeStripe) { f.expireBody, f.readBody = c.expire, c.read })
			_, form := b.ready("1", "13")
			w := b.checkout(form)
			creates, _ := e.stripe.counts()
			if c.proceeds {
				if w.Code != http.StatusSeeOther || creates != 2 {
					t.Fatalf("checkout = %d, creates %d", w.Code, creates)
				}
				return
			}
			if w.Code != http.StatusOK || creates != 1 {
				t.Fatalf("checkout = %d, creates %d", w.Code, creates)
			}
			mustContain(t, w.Body.String(), checkoutPreviousOpen)
			if got := e.pendingSessions(); len(got) != 1 || got[0] != "cs_test_1" {
				t.Errorf("pending = %v", got)
			}
		})
	}
}

// TestShopRestart_OneDeadlineForAll は、前の画面の終了と作成がどちらも遅いとき、「決済へ進む」全体の期限で止め、
// 注文を残さずに開けなかった文で返すことを確かめます（review-brief-12 の R7-2）。
// 不変条件: SHOP-INV-22
func TestShopRestart_OneDeadlineForAll(t *testing.T) {
	e := newCheckoutShopHooks(t, checkoutOpts{timeout: 4 * time.Second}, func(h *shop.TestHooks) { h.CheckoutDeadline = 1500 * time.Millisecond })
	b := e.browser()
	b.add(e.it.A, "1")
	e.startedCheckout(b)
	e.stripe.set(func(f *fakeStripe) { f.expireDelay, f.delay = time.Second, time.Second })
	_, form := b.ready("1", "13")
	start := time.Now()
	w := b.checkout(form)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("checkout = %d", w.Code)
	}
	mustContain(t, w.Body.String(), checkoutUnavailable)
	if got := e.pendingSessions(); len(got) != 0 {
		t.Errorf("pending = %v", got)
	}
}

// slowReader は、読むたびに待ってから決まったバイトを返す乱数の読み手です。
type slowReader struct{ wait time.Duration }

func (r slowReader) Read(p []byte) (int, error) {
	time.Sleep(r.wait)
	for i := range p {
		p[i] = 0x11
	}
	return len(p), nil
}

// TestShopRestart_DeadlineInStoreIsTimeout は、全体の期限が DB の処理の途中で切れたとき、開けなかった文で返し、
// 記録の種類を timeout にすることを確かめます（review-brief-13 の R8-2）。
// 不変条件: SHOP-INV-22
func TestShopRestart_DeadlineInStoreIsTimeout(t *testing.T) {
	e := newCheckoutShopHooks(t, checkoutOpts{random: slowReader{wait: 500 * time.Millisecond}}, func(h *shop.TestHooks) { h.CheckoutDeadline = 200 * time.Millisecond })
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
	if len(failed) != 1 || !strings.Contains(failed[0], "stage=store") || !strings.Contains(failed[0], "kind=timeout") {
		t.Errorf("L-2 = %q", failed)
	}
}
