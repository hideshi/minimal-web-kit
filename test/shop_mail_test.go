package test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
	"minimal-web-kit/internal/store"
)

// メールの送信（TASK-14）の試験。送信の行は試験が DB に作り、偽の送信サービスで受ける。本物へは送らない。

const (
	mailTo             = "hanako@example.test"
	acceptanceFailed   = "ご注文受付のお知らせを送れませんでした。"
	shipmentFailed     = "発送のお知らせを送れませんでした。"
	listFailedMark     = "<strong>送信に失敗</strong>"
	markManualButton   = "自分で知らせたことを記録する"
	markManualNotice   = "自分で知らせたことを記録しました。"
	cloudflareMailPath = "/client/v4/accounts/" + shopTestMailAccount + "/email/sending/send"
	sendgridMailPath   = "/v3/mail/send"
)

// mailCall は、偽の送信サービスが受けた要求です。
type mailCall struct {
	path   string
	header http.Header
	raw    string
}

// fakeMail は、Cloudflare と SendGrid の両方の経路を持つ偽の送信サービスです。
type fakeMail struct {
	srv *httptest.Server

	mu         sync.Mutex
	calls      []mailCall
	statuses   []int // 先頭から1つずつ返す。空なら、そのサービスの成功の状態コード
	always     int   // 0 でなければ、いつもこの状態コード
	retryAfter string
	reset      string // X-RateLimit-Reset（SendGrid）
	delay      time.Duration
	location   string
	onSend     func()
	reply      string // 空でなければ、応答の本文
	stall      bool   // 見出しだけ返し、本文を送り終えない
}

func newFakeMail(t *testing.T) *fakeMail {
	t.Helper()
	f := &fakeMail{}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeMail) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, mailCall{path: r.URL.Path, header: r.Header.Clone(), raw: string(body)})
	status := f.always
	if len(f.statuses) > 0 {
		status, f.statuses = f.statuses[0], f.statuses[1:]
	}
	retryAfter, reset, delay, location, hook, stall := f.retryAfter, f.reset, f.delay, f.location, f.onSend, f.stall
	if f.reply != "" {
		body = []byte(f.reply)
	}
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
	if status == 0 {
		status = http.StatusOK
		if r.URL.Path == sendgridMailPath {
			status = http.StatusAccepted
		}
	}
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	if reset != "" {
		w.Header().Set("X-RateLimit-Reset", reset)
	}
	if location != "" {
		w.Header().Set("Location", location)
	}
	w.WriteHeader(status)
	if stall {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return
	}
	// 相手の応答に宛先と本文が入っていても、サイトは残さない
	_, _ = w.Write(body)
}

func (f *fakeMail) set(change func(*fakeMail)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeMail) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// sentMail は、受けた要求から読んだ1通です。
type sentMail struct{ to, from, subject, text string }

// last は、最後に受けた1通（Cloudflare の形）です。
func (f *fakeMail) last(t *testing.T) sentMail {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("no mail was sent")
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(f.calls[len(f.calls)-1].raw), &m); err != nil {
		t.Fatalf("mail body: %v", err)
	}
	return sentMail{to: m["to"], from: m["from"], subject: m["subject"], text: m["text"]}
}

// mailShop は、偽の Stripe と偽の送信サービスにつないだ物販です。
type mailShop struct {
	*checkoutShop
	mail *fakeMail
}

func newMailShop(t *testing.T, env map[string]string, more func(*shop.TestHooks)) *mailShop {
	t.Helper()
	fake := newFakeMail(t)
	all := map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_MAIL_API_BASE": fake.srv.URL, "SITE_NAME": "見本のサイト"}
	for k, v := range env {
		all[k] = v
	}
	e := &mailShop{mail: fake}
	e.checkoutShop = newCheckoutShopHooks(t, checkoutOpts{env: all}, func(h *shop.TestHooks) {
		h.MailTimeout = 500 * time.Millisecond
		if more != nil {
			more(h)
		}
	})
	e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"name": "見本 花子", "email": mailTo} })
	return e
}

// waiting は、承諾等の通知が待ちの注文を1つ作り、識別子を返します。
func (e *mailShop) waiting(number string) string {
	e.t.Helper()
	return e.seedOrder(orderSeed{number: number, mail: "waiting"})
}

func (e *mailShop) runOnce() {
	e.t.Helper()
	if err := e.run.shop.RunMailOnce(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *mailShop) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.run.db.Exec(query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// mailRow は、注文の送信の行です。
type mailRow struct {
	status   string
	attempts int
	nextAt   int64
	lease    any
	failure  string
}

func (e *mailShop) row(order, kind string) mailRow {
	e.t.Helper()
	var r mailRow
	if err := e.run.db.QueryRow(`SELECT status, attempts, next_at, lease_until, COALESCE(last_failure, '') FROM shop_mails WHERE order_id = ? AND kind = ?`, order, kind).
		Scan(&r.status, &r.attempts, &r.nextAt, &r.lease, &r.failure); err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *mailShop) wantStatus(order, kind, status string, attempts int) {
	e.t.Helper()
	if r := e.row(order, kind); r.status != status || r.attempts != attempts {
		e.t.Errorf("%s = %s after %d attempts, want %s after %d", kind, r.status, r.attempts, status, attempts)
	}
}

func orderDetailPath(id string) string { return ordersPath + "/" + id }

// TestShopMail_AcceptanceMessage は、承諾等の通知に法定の事項が全部あり、宛先が Stripe から読んだアドレスであることを確かめます（TC-140）。
// 不変条件: SHOP-INV-39、SHOP-INV-58
func TestShopMail_AcceptanceMessage(t *testing.T) {
	e := newMailShop(t, nil, nil)
	id := e.waiting("T-MADE")
	e.exec(`UPDATE shop_orders SET items_total_yen = 12000, shipping_yen = 2400, total_yen = 14400, paid_at = ? WHERE id = ?`,
		time.Date(2026, 12, 20, 9, 30, 0, 0, time.Local).Unix(), id)
	e.exec(`UPDATE shop_order_lines SET name = '試験の棒', unit_price_yen = 9000, made_to_order = 1, lead_time = 'ご入金から3週間以内に発送します。' WHERE order_id = ?`, id)
	e.exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 2, 2, '試験の布', 1500, 2, 0, '5日以内に発送')`, id)
	e.runOnce()
	m := e.mail.last(t)
	if m.to != mailTo || m.from != "shop@example.test" || m.subject != "【見本のサイト】ご注文を承りました（ご注文番号 T-MADE）" {
		t.Errorf("to = %q, from = %q, subject = %q", m.to, m.from, m.subject)
	}
	const want = `見本のサイトをご利用いただき、ありがとうございます。
次のご注文を承りました。代金のお支払いを受け付けましたので、お知らせします。

ご注文番号: T-MADE
お支払いを受け付けた日: 2026年12月20日
お支払いを受け付けた額（合計）: 14,400円（税込）
  内訳 商品 12,000円、送料 2,400円

ご注文の商品:
・試験の棒 × 1  9,000円
・試験の布 × 2  3,000円
受け取り方: 宅配便
お届けの時期: ご入金から3週間以内に発送します。
（ご注文の商品は、まとめて1回でお送りします）

販売業者: 見本の工房
住所: 東京都見本区見本1-2-3
電話番号: 03-0000-0000

このメールは、ご注文のときに、注文に関するメールを電子メールで
受け取ることに同意いただいた方に、テキストの形式でお送りしています。
返品とキャンセルの条件は、次のページをご覧ください。
https://shop.example.test/legal
`
	if m.text != want {
		t.Errorf("text =\n%s\nwant\n%s", m.text, want)
	}
	e.wantStatus(id, "acceptance", "sent", 1)
	body := e.page(e.session("admin"), orderDetailPath(id))
	mustContain(t, body, `<th scope="row">ご注文受付のお知らせ</th><td>送信済み</td>`)
	mustNotContain(t, body, acceptanceFailed, markManualButton)
	if n := e.count(`SELECT count(*) FROM shop_orders WHERE id = ? AND status = 'paid'`, id); n != 1 {
		t.Error("sending changed the order's status")
	}
	if e.runOnce(); e.mail.count() != 1 {
		t.Errorf("sent %d times, want 1", e.mail.count())
	}

	// 在庫品だけの注文は、在庫品の目安（S-6）
	e.waiting("T-STOCK")
	e.runOnce()
	mustContain(t, e.mail.last(t).text, "お届けの時期: ご入金の確認後、5日以内に発送します。\n（ご注文の商品は、まとめて1回でお送りします）\n")

	// 受注生産の目安が2つ以上あれば、在庫品も含めて商品ごとに書く（Q-72）
	id = e.waiting("T-TWO")
	e.exec(`UPDATE shop_order_lines SET made_to_order = 1, lead_time = '3週間以内。' WHERE order_id = ?`, id)
	e.exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 2, 2, '乙', 1, 1, 1, '1か月以内'), (?, 3, 3, '丙', 1, 1, 1, '3週間以内'), (?, 4, 4, '丁', 1, 1, 0, '5日以内に発送')`, id, id, id)
	e.runOnce()
	if text := e.mail.last(t).text; strings.Count(text, "まとめて1回") != 1 || !strings.Contains(text, "受け取り方: 宅配便\n"+
		"お届けの時期: 全部の商品がそろってから、まとめて1回でお送りします。発送は、次のうち、いちばん遅い目安に合わせます。\n"+
		"・試験の手袋: 3週間以内。\n・乙: 1か月以内\n・丙: 3週間以内\n・丁: 5日以内に発送\n\n販売業者: ") {
		t.Errorf("the lead times are not listed per item:\n%s", text)
	}

	// 受注生産の目安が1つなら、その1つだけ（末尾の「。」だけの違いは同じとみなす）
	id = e.waiting("T-SAME")
	e.exec(`UPDATE shop_order_lines SET made_to_order = 1, lead_time = '3週間以内。' WHERE order_id = ?`, id)
	e.exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 2, 2, '乙', 1, 1, 1, '3週間以内')`, id)
	e.runOnce()
	mustContain(t, e.mail.last(t).text, "お届けの時期: 3週間以内。\n（ご注文の商品は、まとめて1回でお送りします）\n")

	// 住所の要らない受け取り方は、説明を引渡時期として出し、発送の文を出さない
	id = e.seedOrder(orderSeed{number: "T-HAND", method: "手渡し", mail: "waiting"})
	e.exec(`UPDATE shop_orders SET method_description = '1月10日の練習会の会場でお渡しします。', shipping_yen = 0, total_yen = 3000 WHERE id = ?`, id)
	e.runOnce()
	text := e.mail.last(t).text
	mustContain(t, text, "受け取り方: 手渡し\nお受け渡しの時期: 1月10日の練習会の会場でお渡しします。\n", "送料 0円")
	mustNotContain(t, text, "お届けの時期", "まとめて1回", "発送します")
}

// TestShopMail_TemporaryFailuresAreRetried は、一時的な失敗が間隔をあけて送り直され、6回目で失敗になることを確かめます（TC-153）。
// 不変条件: SHOP-INV-44
func TestShopMail_TemporaryFailuresAreRetried(t *testing.T) {
	waits := []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}
	for _, c := range []struct {
		name   string
		set    func(*fakeMail)
		first  time.Duration // 1回目の失敗の後の間隔（空なら表のとおり）
		kind   string        // 失敗の種類の語（空なら temporary）
		refuse bool
	}{
		{name: "接続拒否", refuse: true},
		{name: "409", set: func(f *fakeMail) { f.always = http.StatusConflict }},
		{name: "429", set: func(f *fakeMail) { f.always, f.retryAfter = http.StatusTooManyRequests, "120" }, first: 2 * time.Minute, kind: "rate_limited"},
		{name: "503", set: func(f *fakeMail) { f.always = http.StatusServiceUnavailable }},
		{name: "401", set: func(f *fakeMail) { f.always = http.StatusUnauthorized }},
		{name: "403", set: func(f *fakeMail) { f.always = http.StatusForbidden }},
		{name: "404", set: func(f *fakeMail) { f.always = http.StatusNotFound }},
		{name: "500", set: func(f *fakeMail) { f.always = http.StatusInternalServerError }},
		{name: "時間切れ", set: func(f *fakeMail) { f.delay = 3 * time.Second }},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := map[string]string{}
			if c.refuse {
				closed := httptest.NewTLSServer(http.NotFoundHandler())
				env["SHOP_MAIL_API_BASE"] = closed.URL
				closed.Close()
			}
			e := newMailShop(t, env, func(h *shop.TestHooks) { h.MailTimeout = 200 * time.Millisecond })
			if c.set != nil {
				e.mail.set(c.set)
			}
			if c.kind == "" {
				c.kind = "temporary"
			}
			id := e.waiting("T-RETRY")
			for i, wait := range waits {
				if i == 0 && c.first > 0 {
					wait = c.first
				}
				e.runOnce()
				r := e.row(id, "acceptance")
				if want := e.now.Add(wait).Unix(); r.status != "waiting" || r.attempts != i+1 || r.nextAt != want || r.lease != nil || r.failure != c.kind {
					t.Fatalf("after failure %d: %+v, want waiting with next at +%s", i+1, r, wait)
				}
				// 次の時刻の1秒前には送らない
				e.now = e.now.Add(wait - time.Second)
				e.runOnce()
				if r := e.row(id, "acceptance"); r.attempts != i+1 {
					t.Fatalf("retried before the interval passed (%s)", wait)
				}
				e.now = e.now.Add(time.Second)
			}
			admin := e.session("admin")
			mustContain(t, e.page(admin, orderDetailPath(id)), `<th scope="row">ご注文受付のお知らせ</th><td>送り直しを待っています（5回失敗）</td>`)
			e.runOnce()
			e.wantStatus(id, "acceptance", "failed", 6)
			e.now = e.now.Add(48 * time.Hour)
			e.runOnce()
			if n := e.mail.count(); !c.refuse && n != 6 {
				t.Errorf("sent %d times, want 6", n)
			}
			body := e.page(admin, orderDetailPath(id))
			mustContain(t, body, acceptanceFailed, markManualButton, `<th scope="row">ご注文受付のお知らせ</th><td>失敗</td>`, "支払い済み")
			mustContain(t, e.page(admin, ordersPath), listFailedMark)
			lines := e.logLines("shop mail failed")
			if len(lines) != 6 {
				t.Fatalf("L-10 has %d lines, want 6", len(lines))
			}
			mustContain(t, lines[0], "order=T-RETRY", "mail=acceptance", "attempt=1", "kind="+c.kind, "final=false")
			mustContain(t, lines[5], "attempt=6", "kind="+c.kind, "final=true")
		})
	}
}

// TestShopMail_PermanentFailureStops は、恒久的な失敗を1回で失敗にすることを確かめます（TC-154）。転送の応答も追わずに失敗にします。
// 不変条件: SHOP-INV-44
func TestShopMail_PermanentFailureStops(t *testing.T) {
	for _, status := range []int{400, 413, 422, 307, 201} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			e := newMailShop(t, nil, nil)
			other := newFakeMail(t)
			e.mail.set(func(f *fakeMail) { f.always, f.location = status, other.srv.URL+"/elsewhere" })
			id := e.waiting("T-REFUSED")
			e.runOnce()
			e.now = e.now.Add(48 * time.Hour)
			e.runOnce()
			e.wantStatus(id, "acceptance", "failed", 1)
			if e.mail.count() != 1 || other.count() != 0 {
				t.Errorf("sent %d times (and %d to the redirect target), want 1", e.mail.count(), other.count())
			}
			if r := e.row(id, "acceptance"); r.failure != "permanent" {
				t.Errorf("last failure = %q", r.failure)
			}
			mustContain(t, e.page(e.session("admin"), orderDetailPath(id)), acceptanceFailed, "支払い済み")
			lines := e.logLines("shop mail failed")
			if len(lines) != 1 {
				t.Fatalf("L-10 has %d lines", len(lines))
			}
			mustContain(t, lines[0], "attempt=1", "kind=permanent", "status="+strconv.Itoa(status), "final=true")
		})
	}
}

// TestShopMail_SentAfterATemporaryFailure は、一時的な失敗の後に受け付けられたら送信済みになることを確かめます（TC-155、TC-182 の L-9）。
// 不変条件: SHOP-INV-44
func TestShopMail_SentAfterATemporaryFailure(t *testing.T) {
	e := newMailShop(t, nil, nil)
	e.mail.set(func(f *fakeMail) { f.statuses = []int{http.StatusServiceUnavailable} })
	id := e.waiting("T-LATER")
	e.runOnce()
	if len(e.logLines("shop mail sent")) != 0 {
		t.Error("L-9 was written for a failure")
	}
	e.now = e.now.Add(time.Minute)
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 2)
	if e.mail.count() != 2 {
		t.Errorf("sent %d times, want 2", e.mail.count())
	}
	if r := e.row(id, "acceptance"); r.failure != "" || r.lease != nil {
		t.Errorf("a sent mail keeps %+v", r)
	}
	mustContain(t, e.page(e.session("admin"), orderDetailPath(id)), `<th scope="row">ご注文受付のお知らせ</th><td>送信済み</td>`)
	lines := e.logLines("shop mail sent")
	if len(lines) != 1 {
		t.Fatalf("L-9 has %d lines", len(lines))
	}
	mustContain(t, lines[0], "order=T-LATER", "mail=acceptance", "attempt=2")
}

// TestShopMail_RetryAfterIsBounded は、429 の待ち時間が間隔より短ければ間隔を使い、長すぎる値は1日で止めることを確かめます。
func TestShopMail_RetryAfterIsBounded(t *testing.T) {
	for value, want := range map[string]time.Duration{"5": time.Minute, "": time.Minute, "abc": time.Minute, "-1": time.Minute, "99999999999": 24 * time.Hour, "7200": 2 * time.Hour} {
		e := newMailShop(t, nil, nil)
		e.mail.set(func(f *fakeMail) { f.always, f.retryAfter = http.StatusTooManyRequests, value })
		id := e.waiting("T-WAIT")
		e.runOnce()
		if r := e.row(id, "acceptance"); r.nextAt != e.now.Add(want).Unix() {
			t.Errorf("Retry-After %q: next in %ds, want %s", value, r.nextAt-e.now.Unix(), want)
		}
	}
	e := newMailShop(t, nil, nil)
	e.mail.set(func(f *fakeMail) {
		f.always, f.retryAfter = http.StatusTooManyRequests, e.now.Add(10*time.Minute).UTC().Format(http.TimeFormat)
	})
	id := e.waiting("T-DATE")
	e.runOnce()
	if r := e.row(id, "acceptance"); r.nextAt != e.now.Add(10*time.Minute).Unix() {
		t.Errorf("Retry-After date: next in %ds, want 600", r.nextAt-e.now.Unix())
	}
}

// TestShopMail_RateLimitReset は、SendGrid が 429 で示す、制限が戻る時刻（X-RateLimit-Reset。UNIX 秒。PS-36）まで待つことを確かめます。
// 時計がずれていて過ぎた時刻なら間隔を、遠すぎる時刻なら1日を使います。
func TestShopMail_RateLimitReset(t *testing.T) {
	for name, c := range map[string]struct {
		reset func(now time.Time) string
		retry string
		want  time.Duration
	}{
		"later":    {func(now time.Time) string { return strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10) }, "", 10 * time.Minute},
		"past":     {func(now time.Time) string { return strconv.FormatInt(now.Add(-time.Hour).Unix(), 10) }, "", time.Minute},
		"far":      {func(time.Time) string { return "99999999999999999" }, "", 24 * time.Hour},
		"not time": {func(time.Time) string { return "soon" }, "", time.Minute},
		"both":     {func(now time.Time) string { return strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10) }, "1200", 20 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMailShop(t, map[string]string{"MAIL_PROVIDER": "sendgrid"}, nil)
			e.mail.set(func(f *fakeMail) {
				f.always, f.retryAfter, f.reset = http.StatusTooManyRequests, c.retry, c.reset(e.now)
			})
			id := e.waiting("T-RESET")
			e.runOnce()
			if r := e.row(id, "acceptance"); r.nextAt != e.now.Add(c.want).Unix() {
				t.Errorf("next in %ds, want %s", r.nextAt-e.now.Unix(), c.want)
			}
		})
	}
}

// TestShopMail_StopsAtASharedFailure は、残りでも同じになる失敗でその回をやめ、残りの行の回数を減らさないことを確かめます。
// 1通だけの失敗（400）では、残りを続けます。
func TestShopMail_StopsAtASharedFailure(t *testing.T) {
	for _, c := range []struct{ status, sent int }{{503, 3}, {429, 1}, {401, 1}, {403, 1}, {404, 1}, {400, 3}} {
		e := newMailShop(t, nil, nil)
		e.mail.set(func(f *fakeMail) { f.always = c.status })
		var ids []string
		for i := range 3 {
			ids = append(ids, e.waiting("T-"+strconv.Itoa(i)))
		}
		e.runOnce()
		if e.mail.count() != c.sent {
			t.Errorf("%d: sent %d times in one run, want %d", c.status, e.mail.count(), c.sent)
		}
		if c.sent == 1 {
			e.wantStatus(ids[1], "acceptance", "waiting", 0)
			e.wantStatus(ids[2], "acceptance", "waiting", 0)
			// 次の回からも、誤りが続くだけでは失敗にしない。直せば全部送る（R17-1）
			for range 3 {
				e.now = e.now.Add(time.Minute)
				e.runOnce()
			}
			if n := e.count(`SELECT count(*) FROM shop_mails WHERE status = 'waiting'`); n != 3 {
				t.Errorf("%d: %d mails are still waiting after 4 runs, want 3", c.status, n)
			}
			e.mail.set(func(f *fakeMail) { f.always = 0 })
			e.now = e.now.Add(time.Hour)
			e.runOnce()
			if n := e.count(`SELECT count(*) FROM shop_mails WHERE status = 'sent'`); n != 3 {
				t.Errorf("%d: %d mails were sent after the fix, want 3", c.status, n)
			}
		}
	}
}

// TestShopMail_BlockedIsLoggedOnce は、鍵か設定の誤りでは最初の失敗で「shop mail blocked」を1行だけ残し、続く間は繰り返さず、
// 直って送れた後にまた誤れば、もう1行残すことを確かめます。時間をおけば直る失敗と、1通だけの失敗では残しません。
// 不変条件: SHOP-INV-90
func TestShopMail_BlockedIsLoggedOnce(t *testing.T) {
	const event = "shop mail blocked"
	for _, status := range []int{503, 429, 400} {
		e := newMailShop(t, nil, nil)
		e.mail.set(func(f *fakeMail) { f.always = status })
		e.waiting("T-OTHER")
		e.runOnce()
		if n := len(e.logLines(event)); n != 0 {
			t.Errorf("%d: logged %d times", status, n)
		}
	}
	for _, status := range []int{401, 403, 404} {
		e := newMailShop(t, nil, nil)
		fail := func(code int) { e.mail.set(func(f *fakeMail) { f.always = code }) }
		run := func(want int) {
			t.Helper()
			e.now = e.now.Add(time.Hour)
			e.runOnce()
			lines := e.logLines(event)
			if len(lines) != want {
				t.Fatalf("%d: logged %d times, want %d", status, len(lines), want)
			}
			if !strings.Contains(lines[0], "service=mail") || !strings.Contains(lines[0], "status="+strconv.Itoa(status)) {
				t.Errorf("line = %q", lines[0])
			}
		}
		fail(status)
		e.waiting("T-ONE")
		run(1)
		run(1)
		fail(0)
		run(1)
		fail(status)
		e.waiting("T-TWO")
		run(2)
	}
	// 宛先を読む Stripe の鍵の誤りでも、メールは全部止まる
	e := newMailShop(t, nil, nil)
	e.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusUnauthorized })
	e.waiting("T-STRIPE")
	e.runOnce()
	if lines := e.logLines(event); len(lines) != 1 || !strings.Contains(lines[0], "service=stripe") {
		t.Errorf("stripe: %q", lines)
	}
}

// TestShopMail_MarkedManual は、送信に失敗した注文で自分で知らせたことを記録すると、印が消え、注文の状態が変わらないことを確かめます（TC-159）。
// 不変条件: SHOP-INV-62
func TestShopMail_MarkedManual(t *testing.T) {
	e := newMailShop(t, map[string]string{"SHOP_SHIPMENT_MAIL": "on"}, nil)
	admin := e.session("admin")
	accepted := e.seedOrder(orderSeed{number: "T-ACC", mail: "failed"})
	shipped := e.seedOrder(orderSeed{number: "T-SHIP", status: "shipped", mail: "failed", carrier: "ヤマト運輸", parcels: []string{"1"}})
	e.exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'shipment', 'failed', 0, 0, 0)`, shipped)
	e.exec(`UPDATE shop_orders SET consent = 1, consent_at = 1 WHERE id = ?`, shipped)
	mustContain(t, e.page(admin, ordersPath), listFailedMark)

	record := func(id, kind string) string {
		t.Helper()
		body := e.page(admin, orderDetailPath(id))
		mustContain(t, body, `action="/admin/shop/orders/`+id+`/manual"`, `<input type="hidden" name="mail" value="`+kind+`">`, markManualButton)
		w := e.postAs(admin, orderDetailPath(id)+"/manual", url.Values{"mail": {kind}})
		if w.Code != http.StatusSeeOther {
			t.Fatalf("record = %d", w.Code)
		}
		return e.page(admin, w.Header().Get("Location"))
	}
	body := record(accepted, "acceptance")
	mustContain(t, body, markManualNotice, `<th scope="row">ご注文受付のお知らせ</th><td>手で知らせた</td>`, "支払い済み")
	mustNotContain(t, body, acceptanceFailed, markManualButton)
	mustContain(t, e.page(admin, orderDetailPath(shipped)), "お客さまへ、ご自分のメールで送ってください。送ったら「自分で知らせたことを記録する」を押してください。",
		"送り直すか、ご自分のメールで知らせてください。")

	// 両方が失敗の注文では、1つずつ記録する。片方が残る間は、一覧の印も残る
	body = record(shipped, "shipment")
	mustContain(t, body, `<th scope="row">発送のお知らせ</th><td>手で知らせた</td>`, acceptanceFailed, `<td>発送済み</td>`)
	mustNotContain(t, body, shipmentFailed)
	mustContain(t, e.page(admin, ordersPath), "T-SHIP", listFailedMark)
	body = record(shipped, "acceptance")
	mustNotContain(t, body, acceptanceFailed, shipmentFailed, markManualButton)
	mustNotContain(t, e.page(admin, ordersPath), listFailedMark)
	e.runOnce()
	if e.mail.count() != 0 {
		t.Error("recording sent a mail")
	}
	lines := e.logLines("shop mail marked manual")
	if len(lines) != 3 {
		t.Fatalf("L-11 has %d lines, want 3", len(lines))
	}
	mustContain(t, lines[0], "order=T-ACC", "mail=acceptance", "account=")
}

// TestShopMail_OnlyFailedCanBeMarked は、失敗でない送信には操作が出ず、要求でも変わらず、「記録しました」と出さないことを確かめます（TC-160）。
// 不変条件: SHOP-INV-62
func TestShopMail_OnlyFailedCanBeMarked(t *testing.T) {
	e := newMailShop(t, nil, nil)
	admin := e.session("admin")
	for _, status := range []string{"waiting", "sent", "cancelled", "manual", ""} {
		id := e.seedOrder(orderSeed{number: "T-" + strings.ToUpper(status+"x"), mail: status})
		mustNotContain(t, e.page(admin, orderDetailPath(id)), markManualButton)
		w := e.postAs(admin, orderDetailPath(id)+"/manual", url.Values{"mail": {"acceptance"}})
		if w.Code != http.StatusSeeOther {
			t.Fatalf("%q: code = %d", status, w.Code)
		}
		body := e.page(admin, w.Header().Get("Location"))
		if got := strings.Contains(body, markManualNotice); got != (status == "manual") {
			t.Errorf("%q: notice shown = %v", status, got)
		}
		if status != "" {
			e.wantStatus(id, "acceptance", status, 0)
		}
	}
	id := e.seedOrder(orderSeed{number: "T-BAD", mail: "failed"})
	for _, kind := range []string{"", "other", "shipment"} {
		w := e.postAs(admin, orderDetailPath(id)+"/manual", url.Values{"mail": {kind}})
		if want := map[bool]int{true: http.StatusSeeOther, false: http.StatusBadRequest}[kind == "shipment"]; w.Code != want {
			t.Errorf("mail=%q: code = %d, want %d", kind, w.Code, want)
		}
	}
	pending := e.seedOrder(orderSeed{number: "T-PEND", status: "pending", mail: "failed"})
	if w := e.postAs(admin, orderDetailPath(pending)+"/manual", url.Values{"mail": {"acceptance"}}); w.Code != http.StatusNotFound {
		t.Errorf("pending order = %d, want 404", w.Code)
	}
	for role, who := range map[string]shopAdmin{"site_admin": e.session("site_admin"), "anonymous": {}} {
		w := e.postAs(who, orderDetailPath(id)+"/manual", url.Values{"mail": {"acceptance"}})
		if w.Code != http.StatusForbidden && w.Code != http.StatusSeeOther {
			t.Errorf("%s = %d", role, w.Code)
		}
	}
	e.wantStatus(id, "acceptance", "failed", 0)
	if n := len(e.logLines("shop mail marked manual")); n != 0 {
		t.Errorf("L-11 has %d lines, want 0", n)
	}
}

// TestShopMail_OneSendPerRow は、2つの処理が同じ行を同時に拾っても1通で、権利の切れた行は次の回に拾われることを確かめます（TC-166）。
// 不変条件: SHOP-INV-40
func TestShopMail_OneSendPerRow(t *testing.T) {
	e := newMailShop(t, nil, func(h *shop.TestHooks) { h.MailTimeout = 5 * time.Second })
	id := e.waiting("T-ONCE")
	// 1つ目が送っている最中に、2つ目を流す
	e.mail.set(func(f *fakeMail) {
		f.onSend = func() {
			f.set(func(f *fakeMail) { f.onSend = nil })
			e.runOnce()
		}
	})
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 1)
	if e.mail.count() != 1 {
		t.Errorf("sent %d times, want 1", e.mail.count())
	}
	// 同時に流す
	id = e.waiting("T-RACE")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.run.shop.RunMailOnce(context.Background())
		}()
	}
	wg.Wait()
	e.wantStatus(id, "acceptance", "sent", 1)
	if e.mail.count() != 2 {
		t.Errorf("sent %d times in total, want 2", e.mail.count())
	}
	// 担当が落ちて権利が残った行は、権利の時刻までは拾わず、過ぎたら送る
	id = e.waiting("T-LEASE")
	e.exec(`UPDATE shop_mails SET attempts = 1, lease_until = ? WHERE order_id = ?`, e.now.Add(5*time.Minute).Unix(), id)
	e.now = e.now.Add(5 * time.Minute)
	e.runOnce()
	e.wantStatus(id, "acceptance", "waiting", 1)
	e.now = e.now.Add(time.Second)
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 2)
}

// TestShopMail_ClaimLastsFiveMinutes は、送っている間、行の権利が5分あることを確かめます（送信の時間切れ10秒より長い）。
func TestShopMail_ClaimLastsFiveMinutes(t *testing.T) {
	e := newMailShop(t, nil, func(h *shop.TestHooks) { h.MailTimeout = 5 * time.Second })
	id := e.waiting("T-CLAIM")
	var during mailRow
	e.mail.set(func(f *fakeMail) { f.onSend = func() { during = e.row(id, "acceptance") } })
	e.runOnce()
	if lease, _ := during.lease.(int64); during.status != "waiting" || during.attempts != 1 || lease != e.now.Add(5*time.Minute).Unix() {
		t.Errorf("while sending: %+v", during)
	}
}

// TestShopMail_Providers は、選んだ送信サービスの API の形で送ることを確かめます（TC-167）。
// 不変条件: SHOP-INV-46
func TestShopMail_Providers(t *testing.T) {
	for provider, path := range map[string]string{"cloudflare": cloudflareMailPath, "sendgrid": sendgridMailPath} {
		t.Run(provider, func(t *testing.T) {
			env := map[string]string{"MAIL_PROVIDER": provider}
			if provider == "sendgrid" {
				env["MAIL_CLOUDFLARE_ACCOUNT_ID"] = ""
			}
			e := newMailShop(t, env, nil)
			id := e.waiting("T-API")
			e.runOnce()
			e.wantStatus(id, "acceptance", "sent", 1)
			if len(e.mail.calls) != 1 {
				t.Fatalf("%d requests, want 1", len(e.mail.calls))
			}
			c := e.mail.calls[0]
			if c.path != path || c.header.Get("Authorization") != "Bearer "+shopTestMailKey || c.header.Get("Content-Type") != "application/json" {
				t.Errorf("request = %s %v", c.path, c.header)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(c.raw), &got); err != nil {
				t.Fatal(err)
			}
			const subject = "【見本のサイト】ご注文を承りました（ご注文番号 T-API）"
			if got["subject"] != subject {
				t.Errorf("subject = %v", got["subject"])
			}
			text, _ := got["text"].(string)
			delete(got, "text")
			want := `{"from":"shop@example.test","subject":"` + subject + `","to":"` + mailTo + `"}`
			if provider == "sendgrid" {
				content, _ := got["content"].([]any)
				if len(content) != 1 {
					t.Fatalf("content = %v", got["content"])
				}
				part, _ := content[0].(map[string]any)
				if part["type"] != "text/plain" {
					t.Errorf("type = %v", part["type"])
				}
				text, _ = part["value"].(string)
				delete(got, "content")
				// 開封とリンクの追跡、配信停止の文の付け足しは止める
				want = `{"from":{"email":"shop@example.test"},"personalizations":[{"to":[{"email":"` + mailTo + `"}]}],"subject":"` + subject +
					`","tracking_settings":{"click_tracking":{"enable":false,"enable_text":false},"open_tracking":{"enable":false},"subscription_tracking":{"enable":false}}}`
			}
			mustContain(t, text, "ご注文番号: T-API\n", "販売業者: 見本の工房\n")
			if b, _ := json.Marshal(got); string(b) != want {
				t.Errorf("body = %s\nwant %s", b, want)
			}
		})
	}
}

// TestShopMail_SettingsRefuseToStart は、送る設定なのに送信の設定に不備があれば起動しないことを確かめます（TC-168）。
// 不変条件: SHOP-INV-39、SHOP-INV-46
func TestShopMail_SettingsRefuseToStart(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing-mail.key")
	readable := writeShopKey(t, dir, "readable-mail.key", shopTestMailKey, 0o644)
	empty := writeShopKey(t, dir, "empty-mail.key", " \n", 0o600)
	broken := writeShopKey(t, dir, "two-lines-mail.key", shopTestMailKey+"\nX: y", 0o600)
	for _, c := range []struct{ setting, value string }{
		{"MAIL_PROVIDER", ""}, {"MAIL_PROVIDER", "ses"}, {"MAIL_PROVIDER", "Cloudflare"},
		{"MAIL_API_KEY_FILE", ""}, {"MAIL_API_KEY_FILE", missing}, {"MAIL_API_KEY_FILE", readable}, {"MAIL_API_KEY_FILE", empty}, {"MAIL_API_KEY_FILE", broken},
		{"MAIL_CLOUDFLARE_ACCOUNT_ID", ""}, {"MAIL_CLOUDFLARE_ACCOUNT_ID", "../../x"},
		{"SHOP_MAIL_API_BASE", "http://127.0.0.1:1"},
		{"SHOP_MAIL_FROM", ""}, {"SHOP_MAIL_FROM", "見本の工房 <shop@example.test>"}, {"SHOP_MAIL_FROM", "a@example.test,b@example.test"}, {"SHOP_MAIL_FROM", "shop"},
		{"SHOP_SELLER_NAME", ""}, {"SHOP_SELLER_ADDRESS", ""}, {"SHOP_SELLER_PHONE", " "}, {"SHOP_SELLER_ADDRESS", "一行目\n二行目"}, {"SHOP_SELLER_PHONE", strings.Repeat("0", 201)},
	} {
		for _, scope := range []map[string]string{{"SHOP_ACCEPTANCE_MAIL": "all"}, {"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "on"}} {
			env := map[string]string{c.setting: c.value}
			for k, v := range scope {
				env[k] = v
			}
			_, logs, err := startShop(t, shopStart{env: env})
			if err == nil || !strings.Contains(err.Error(), "config_invalid: "+c.setting+" ") {
				t.Errorf("%s=%q: err = %v", c.setting, c.value, err)
				continue
			}
			mustNotContain(t, err.Error()+logs, shopTestMailKey, dir)
			if len(c.value) > len("shop") {
				mustNotContain(t, err.Error()+logs, c.value)
			}
		}
	}
	off := map[string]string{"SHOP_ACCEPTANCE_MAIL": "none", "SHOP_SHIPMENT_MAIL": "off"}
	for _, name := range []string{"MAIL_PROVIDER", "MAIL_API_KEY_FILE", "MAIL_CLOUDFLARE_ACCOUNT_ID", "SHOP_MAIL_API_BASE", "SHOP_MAIL_FROM", "SHOP_SELLER_NAME", "SHOP_SELLER_ADDRESS", "SHOP_SELLER_PHONE"} {
		off[name] = ""
	}
	if _, _, err := startShop(t, shopStart{env: off}); err != nil {
		t.Errorf("no mail: %v", err)
	}
	if _, _, err := startShop(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_MAIL_API_BASE": ""}}); err != nil {
		t.Errorf("default API: %v", err)
	}
}

// TestShopMail_ReadsTheAddressJustBefore は、送る前に Stripe から1回だけアドレスを読み、読めなければ一時的な失敗にして送らないことを確かめます（TC-169）。
// 不変条件: SHOP-INV-45
func TestShopMail_ReadsTheAddressJustBefore(t *testing.T) {
	e := newMailShop(t, nil, nil)
	readsAtSend := -1
	e.mail.set(func(f *fakeMail) { f.onSend = func() { readsAtSend = e.stripe.readCount() } })
	e.waiting("T-READ")
	e.runOnce()
	if readsAtSend != 1 || e.stripe.readCount() != 1 {
		t.Errorf("read %d times before sending, %d in total; want 1 and 1", readsAtSend, e.stripe.readCount())
	}
	for name, set := range map[string]func(*fakeStripe){
		"503":     func(f *fakeStripe) { f.readStatus = http.StatusServiceUnavailable },
		"アドレス無し":  func(f *fakeStripe) { f.customer = map[string]any{"name": "見本 花子"} },
		"改行":      func(f *fakeStripe) { f.customer = map[string]any{"email": "a@example.test\r\nBcc: b@example.test"} },
		"2つのアドレス": func(f *fakeStripe) { f.customer = map[string]any{"email": "a@example.test,b@example.test"} },
		"別の画面の応答": func(f *fakeStripe) {
			f.readBody = `{"id":"cs_test_other","customer_details":{"email":"other@example.test"}}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMailShop(t, nil, nil)
			e.stripe.set(set)
			id := e.waiting("T-NOADDR")
			e.runOnce()
			if r := e.row(id, "acceptance"); r.status != "waiting" || r.attempts != 1 || r.failure != "recipient_unreadable" || r.nextAt != e.now.Add(time.Minute).Unix() {
				t.Errorf("row = %+v", r)
			}
			if e.mail.count() != 0 {
				t.Error("sent without the address")
			}
			failed, read := e.logLines("shop mail failed"), e.logLines("shop stripe read failed")
			if len(failed) != 1 || len(read) != 1 {
				t.Fatalf("L-10 %d lines, L-12 %d lines; want 1 and 1", len(failed), len(read))
			}
			mustContain(t, failed[0], "kind=recipient_unreadable", "final=false")
			mustContain(t, read[0], "order=T-NOADDR", "stage=mail", "kind=")
			mustNotContain(t, e.run.logs.String(), "@example.test", "cs_test_")
		})
	}
}

// TestShopMail_LegacyAddress は、@ の前に点が続く昔の携帯電話のアドレスにも送ることを確かめます。
func TestShopMail_LegacyAddress(t *testing.T) {
	e := newMailShop(t, nil, nil)
	e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"email": "a..b.@example.test"} })
	e.waiting("T-OLD")
	e.runOnce()
	if got := e.mail.last(t).to; got != "a..b.@example.test" {
		t.Errorf("to = %q", got)
	}
}

// TestShopMail_LineBreaksInValues は、差し込む値に改行があっても、件名・宛先・見出し・本文の行が増えないことを確かめます（TC-171）。
func TestShopMail_LineBreaksInValues(t *testing.T) {
	const evil = "手袋\r\nBcc: evil@example.test\u2028販売業者: 偽の工房"
	for _, provider := range []string{"cloudflare", "sendgrid"} {
		e := newMailShop(t, map[string]string{"MAIL_PROVIDER": provider}, nil)
		id := e.waiting("T-EVIL")
		e.exec(`UPDATE shop_order_lines SET name = ?, made_to_order = 1, lead_time = ? WHERE order_id = ?`, evil, evil, id)
		e.exec(`UPDATE shop_orders SET method_name = ? WHERE id = ?`, evil, id)
		e.runOnce()
		raw := e.mail.calls[0].raw
		var got struct {
			To, Cc, Bcc, Headers any
			Subject, Text        string
			Personalizations     []map[string]any
			Content              []struct{ Value string }
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		text := got.Text
		if provider == "sendgrid" {
			text = got.Content[0].Value
			if len(got.Personalizations) != 1 || len(got.Personalizations[0]) != 1 {
				t.Errorf("personalizations = %v", got.Personalizations)
			}
		} else if got.To != mailTo {
			t.Errorf("to = %v", got.To)
		}
		if got.Cc != nil || got.Bcc != nil || got.Headers != nil || strings.ContainsAny(got.Subject, "\r\n") || strings.Contains(got.Subject, "Bcc") {
			t.Errorf("request = %s", raw)
		}
		mustNotContain(t, text, "\r", "\u2028", "\nBcc:", "\n販売業者: 偽")
		mustContain(t, text, "・手袋  Bcc: evil@example.test 販売業者: 偽の工房 × 1")
	}
}

// TestShopMail_AbandonedAttempt は、上限の回で担当が落ちた行を、送らずに失敗にし、注文の状態が条件に合わない行は取り消しにすることを確かめます
// （TC-211 のひな形のほか、TC-212 の判定の部分）。
// 不変条件: SHOP-INV-44、SHOP-INV-64、SHOP-INV-69
func TestShopMail_AbandonedAttempt(t *testing.T) {
	e := newMailShop(t, nil, nil)
	stuck := func(number, status, kind string, attempts int) string {
		id := e.seedOrder(orderSeed{number: number, status: status})
		e.exec(`INSERT INTO shop_mails (order_id, kind, status, attempts, next_at, lease_until, created_at, updated_at) VALUES (?, ?, 'waiting', ?, 0, ?, 0, 0)`,
			id, kind, attempts, e.now.Add(-time.Second).Unix())
		return id
	}
	last := stuck("T-SIX", "paid", "acceptance", 6)
	next := stuck("T-FIVE", "making", "acceptance", 5)
	cancelled := stuck("T-CANCEL", "cancelled", "acceptance", 6)
	shipLast := stuck("T-SHIPPED", "shipped", "shipment", 6)
	shipBack := stuck("T-BACK", "making", "shipment", 6)
	early := e.seedOrder(orderSeed{number: "T-NEW", status: "cancelled", mail: "waiting"})
	busy := stuck("T-BUSY", "paid", "acceptance", 6)
	e.exec(`UPDATE shop_mails SET lease_until = ? WHERE order_id = ?`, e.now.Unix(), busy)
	e.runOnce()

	e.wantStatus(last, "acceptance", "failed", 6)
	e.wantStatus(next, "acceptance", "sent", 6)
	e.wantStatus(cancelled, "acceptance", "cancelled", 6)
	e.wantStatus(shipLast, "shipment", "failed", 6)
	e.wantStatus(shipBack, "shipment", "cancelled", 6)
	e.wantStatus(early, "acceptance", "cancelled", 0)
	e.wantStatus(busy, "acceptance", "waiting", 6) // まだ権利が残っている
	if e.mail.count() != 1 {
		t.Errorf("sent %d times, want 1", e.mail.count())
	}
	failed := e.logLines("shop mail failed")
	if len(failed) != 2 {
		t.Fatalf("L-10 has %d lines, want 2", len(failed))
	}
	mustContain(t, failed[0], "order=T-SIX", "mail=acceptance", "attempt=6", "kind=abandoned", "final=true")
	if n := len(e.logLines("shop mail cancelled")); n != 3 {
		t.Errorf("L-11 cancelled has %d lines, want 3", n)
	}
	admin := e.session("admin")
	mustContain(t, e.page(admin, orderDetailPath(last)), "ご注文受付のお知らせを送れたかどうかを、確かめられませんでした。")
	body := e.page(admin, orderDetailPath(cancelled))
	mustContain(t, body, `<th scope="row">ご注文受付のお知らせ</th><td>取り消し（注文をキャンセルしたため）</td>`)
	mustNotContain(t, body, acceptanceFailed, markManualButton)
	mustContain(t, e.page(admin, orderDetailPath(shipBack)), `<th scope="row">発送のお知らせ</th><td>取り消し（発送済みから戻したため）</td>`)
}

// TestShopMail_BackgroundLoop は、裏の繰り返しが起動の時に待ちの行を送り、止める合図で戻ることを確かめます。
func TestShopMail_BackgroundLoop(t *testing.T) {
	e := newMailShop(t, nil, nil)
	sent := make(chan struct{})
	e.mail.set(func(f *fakeMail) { f.onSend = func() { close(sent) } })
	id := e.waiting("T-LOOP")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.run.shop.Run(ctx); close(done) }()
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not send")
	}
	cancel() // 送っている最中に止めても、結果を残してから戻る
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not stop")
	}
	e.wantStatus(id, "acceptance", "sent", 1)
}

// TestShopMail_LoopReportsStoreFailure は、送信の行を読み書きできない回を記録し、送らないことを確かめます。
func TestShopMail_LoopReportsStoreFailure(t *testing.T) {
	e := newMailShop(t, nil, nil)
	e.waiting("T-DB")
	e.exec(`CREATE TEMP TRIGGER fail_mail BEFORE UPDATE ON shop_mails BEGIN SELECT RAISE(ABORT, 'canary-trigger'); END`)
	if err := e.run.shop.RunMailOnce(context.Background()); err == nil {
		t.Error("RunMailOnce hid a database failure")
	}
	if e.mail.count() != 0 {
		t.Error("sent without the claim")
	}
}

// TestShopMail_KeepsNothing は、送った後（成功と失敗）に、宛先・本文・鍵がログ・DB のどこにも残らないことを確かめます（TC-170 の承諾等の通知の部分）。
// 不変条件: SHOP-INV-45
func TestShopMail_KeepsNothing(t *testing.T) {
	const address, item = "canary-mail@example.invalid", "カナリアの商品名"
	e := newMailShop(t, nil, nil)
	e.stripe.set(func(f *fakeStripe) {
		f.customer = map[string]any{"name": "カナリア太郎", "email": address, "phone": "+819099999999"}
	})
	var ids []string
	for i, status := range []int{0, 503, 400, 429, 401} {
		id := e.waiting("T-C" + strconv.Itoa(i))
		e.exec(`UPDATE shop_order_lines SET name = ? WHERE order_id = ?`, item, id)
		e.mail.set(func(f *fakeMail) { f.always = status })
		e.runOnce()
		ids = append(ids, id)
	}
	if raw := e.mail.calls[0].raw; !strings.Contains(raw, address) || !strings.Contains(raw, item) {
		t.Fatal("the mail does not have the canaries")
	}
	secrets := []string{address, "カナリア太郎", "9099999999", shopTestMailKey, "ご注文を承りました", "代金のお支払いを受け付けました"}
	mustNotContain(t, e.run.logs.String(), append(secrets, item)...)
	rows, err := e.run.db.Query(`SELECT kind || '|' || status || '|' || COALESCE(last_failure, '') FROM shop_mails`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		mustNotContain(t, s, append(secrets, item)...)
	}
	path := filepath.Join(t.TempDir(), "backup.db")
	mustNotContain(t, backupBytes(t, e.run.db, path), secrets...)
	for _, id := range ids {
		mustNotContain(t, e.page(e.session("admin"), orderDetailPath(id)), shopTestMailKey)
	}
}

// backupBytes は、DB の複製の中身です（全部の表の今の値を含む）。
func backupBytes(t *testing.T, db *sql.DB, path string) string {
	t.Helper()
	if err := store.Backup(context.Background(), db, path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestShopMail_ListedButAlreadyClaimed は、1つ目の処理が選んだ行を、2つ目が先に取って送っている最中なら、1つ目は送らないことを確かめます（TC-166）。
// 不変条件: SHOP-INV-40
func TestShopMail_ListedButAlreadyClaimed(t *testing.T) {
	e := newMailShop(t, nil, func(h *shop.TestHooks) { h.MailTimeout = 10 * time.Second })
	first, second := e.waiting("T-A"), e.waiting("T-B")
	sending, release, other := make(chan struct{}), make(chan struct{}), make(chan struct{})
	e.mail.set(func(f *fakeMail) {
		f.onSend = func() {
			switch f.count() {
			case 1: // 1つ目が T-A を送っている間に、2つ目が T-B を取る
				go func() { defer close(other); _ = e.run.shop.RunMailOnce(context.Background()) }()
				<-sending
			case 2:
				close(sending)
				<-release
			}
		}
	})
	e.runOnce()
	close(release)
	<-other
	if e.mail.count() != 2 {
		t.Errorf("sent %d times, want 2", e.mail.count())
	}
	e.wantStatus(first, "acceptance", "sent", 1)
	e.wantStatus(second, "acceptance", "sent", 1)
}

// TestShopMail_UndeliveredInTheReply は、Cloudflare が受け付けた応答の中で、宛先に届かなかったと示したら、送り直さずに失敗にすることを確かめます（TC-248）。
// ほかの待ちの行は、その回のうちに送ります。
// 不変条件: SHOP-INV-44, SHOP-INV-45
func TestShopMail_UndeliveredInTheReply(t *testing.T) {
	for name, reply := range map[string]string{
		"bounced":    `{"success":true,"errors":[],"messages":[],"result":{"delivered":[],"permanent_bounces":["` + mailTo + `"],"queued":[],"suppressed_recipients":[]}}`,
		"suppressed": `{"success":true,"errors":[],"messages":[],"result":{"delivered":[],"permanent_bounces":[],"queued":[],"suppressed_recipients":["` + mailTo + `"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newMailShop(t, nil, nil)
			e.mail.set(func(f *fakeMail) { f.reply = reply })
			first, second := e.waiting("T-A"), e.waiting("T-B")
			e.runOnce()
			if e.mail.count() != 2 {
				t.Errorf("the first run sent %d mails, want 2", e.mail.count())
			}
			e.now = e.now.Add(48 * time.Hour)
			e.runOnce()
			e.wantStatus(first, "acceptance", "failed", 1)
			e.wantStatus(second, "acceptance", "failed", 1)
			if e.mail.count() != 2 {
				t.Errorf("sent %d times, want 2", e.mail.count())
			}
			if r := e.row(first, "acceptance"); r.failure != "undelivered" {
				t.Errorf("last failure = %q", r.failure)
			}
			mustContain(t, e.page(e.session("admin"), orderDetailPath(first)), "ご注文受付のお知らせが、お客さまに届きませんでした。", "電話で正しいメールアドレスを確かめて送るか、書面で知らせてください。", markManualButton, "支払い済み", listStatus("失敗"))
			if lines := e.logLines("shop mail sent"); len(lines) != 0 {
				t.Errorf("L-9 was written: %v", lines)
			}
			lines := e.logLines("shop mail failed")
			if len(lines) != 2 {
				t.Fatalf("L-10 has %d lines, want 2", len(lines))
			}
			mustContain(t, lines[0], "attempt=1", "kind=undelivered", "status=200", "final=true")
			mustNotContain(t, e.run.logs.String(), mailTo)
		})
	}
}

// TestShopMail_AcceptedWhateverTheReply は、受け付けた応答の本文に不達が無いか、本文を読めなければ、送信済みにすることを確かめます
// （失敗や送り直しにすると、届いたお客さんに2通目を送りうる。TC-248）。SendGrid の応答の本文は読みません。
// 不変条件: SHOP-INV-44
func TestShopMail_AcceptedWhateverTheReply(t *testing.T) {
	bounced := `{"success":true,"result":{"permanent_bounces":["` + mailTo + `"]}}`
	for name, c := range map[string]struct {
		reply    string
		stall    bool
		provider string
	}{
		"delivered":    {reply: `{"success":true,"result":{"delivered":["` + mailTo + `"],"permanent_bounces":[],"queued":[],"suppressed_recipients":[]}}`},
		"queued":       {reply: `{"success":true,"result":{"delivered":[],"permanent_bounces":[],"queued":["` + mailTo + `"]}}`},
		"null":         {reply: `{"success":true,"result":{"permanent_bounces":null,"suppressed_recipients":null}}`},
		"no result":    {reply: `{"success":true,"result":null}`},
		"other shape":  {reply: `{"result":{"permanent_bounces":"none"}}`},
		"not json":     {reply: `<html>`},
		"too long":     {reply: `{"messages":["` + strings.Repeat("a", 1<<20) + `"],"result":{"permanent_bounces":["x"]}}`},
		"never ending": {stall: true},
		"sendgrid":     {reply: bounced, provider: "sendgrid"},
	} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{}
			if c.provider != "" {
				env["MAIL_PROVIDER"] = c.provider
			}
			e := newMailShop(t, env, func(h *shop.TestHooks) { h.MailTimeout = 500 * time.Millisecond })
			e.mail.set(func(f *fakeMail) { f.reply, f.stall = c.reply, c.stall })
			id := e.waiting("T-OK")
			e.runOnce()
			e.now = e.now.Add(48 * time.Hour)
			e.runOnce()
			e.wantStatus(id, "acceptance", "sent", 1)
			if e.mail.count() != 1 {
				t.Errorf("sent %d times, want 1", e.mail.count())
			}
			if n := len(e.logLines("shop mail sent")); n != 1 {
				t.Errorf("L-9 has %d lines, want 1", n)
			}
		})
	}
}

// listStatus は、詳細のメールの表の、承諾等の通知の行です。
func listStatus(status string) string {
	return `<th scope="row">ご注文受付のお知らせ</th><td>` + status + `</td>`
}

// TestShopMail_StatusOnTheDetail は、送信の状態と失敗の理由ごとに、詳細の表示と注意書きが分かれることを確かめます（TC-250、Q-72）。
// 不変条件: SHOP-INV-62
func TestShopMail_StatusOnTheDetail(t *testing.T) {
	const (
		undelivered = "ご注文受付のお知らせが、お客さまに届きませんでした。"
		unknown     = "ご注文受付のお知らせを送れたかどうかを、確かめられませんでした。"
		recordIt    = "送ったら「自分で知らせたことを記録する」を押してください。"
	)
	e := newMailShop(t, nil, nil)
	id := e.waiting("T-VIEW")
	admin := e.session("admin")
	for _, c := range []struct {
		set, label string
		warning    []string
	}{
		{"status = 'waiting', attempts = 0", "送信中", nil},
		{"status = 'waiting', attempts = 1, last_failure = 'temporary'", "送り直しを待っています（1回失敗）", nil},
		{"status = 'waiting', attempts = 2, last_failure = 'temporary', lease_until = 1", "送信中", nil}, // 3回目を送っている
		{"status = 'failed', attempts = 6, last_failure = 'temporary', lease_until = NULL", "失敗", []string{acceptanceFailed, "お客さまへ、ご自分のメールで送ってください。"}},
		{"status = 'failed', attempts = 6, last_failure = 'recipient_unreadable'", "失敗", []string{acceptanceFailed, "お客さまへ、ご自分のメールで送ってください。"}},
		{"status = 'failed', attempts = 1, last_failure = 'permanent'", "失敗", []string{acceptanceFailed, "お客さまへ、ご自分のメールで送ってください。"}},
		{"status = 'failed', attempts = 1, last_failure = 'undelivered'", "失敗", []string{undelivered, "メールアドレスが違うか、受信できない状態のおそれがあります。電話で正しいメールアドレスを確かめて送るか、書面で知らせてください。"}},
		{"status = 'failed', attempts = 6, last_failure = 'abandoned'", "失敗", []string{unknown, "届いていないかもしれないので、ご自分のメールで送ってください。"}},
	} {
		e.exec(`UPDATE shop_mails SET `+c.set+` WHERE order_id = ?`, id)
		body := e.page(admin, orderDetailPath(id))
		mustContain(t, body, listStatus(c.label))
		shown := 0
		for _, text := range []string{acceptanceFailed, undelivered, unknown} {
			shown += strings.Count(body, text)
		}
		if c.warning == nil {
			if shown != 0 {
				t.Errorf("%s: a warning is shown", c.set)
			}
			mustNotContain(t, body, markManualButton)
			continue
		}
		if shown != 1 {
			t.Errorf("%s: %d warnings, want 1", c.set, shown)
		}
		mustContain(t, body, append(c.warning, recordIt, markManualButton)...)
	}
}
