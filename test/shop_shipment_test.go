package test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
)

// 出荷の知らせ（TASK-16）の試験。送信の行は、注文の編集と送り直しの操作から作る。

const (
	resendLink      = "発送のお知らせを送り直す</a>"
	resendButton    = "送り直す</button>"
	shipmentQueued  = "保存しました。発送のお知らせの送信を受け付けました。"
	resendAccepted  = `role="status">発送のお知らせの送信を受け付けました。</p>`
	resendRefused   = `role="status">発送のお知らせは送信中です。</p>`
	resendWaiting   = "発送のお知らせは送信中です。"
	shipmentTakenUp = "保存しました。まだ送っていなかった発送のお知らせは取り消しました。"
	shipmentNote    = "発送済みにして保存すると、お客さまに発送のお知らせ（運送会社と送り状番号）をメールで送ります。"
	sendingRefused  = "発送のお知らせを送っている最中のため、状態を変えられませんでした。数秒〜数分おいて、もう一度保存してください。"
	resendChanged   = "この画面を開いた後に、運送会社か送り状番号が変わりました。今の中身を確かめて、もう一度「送り直す」を押してください。"
	resendFixed     = "<p>送り状番号を直したときは、発送のお知らせをもう一度送れます。</p>"
	resendFailed    = "<p>発送のお知らせをもう一度送れます。</p>"
	resendBounced   = "<p>お客さまがメールを受け取れるようになったときは、発送のお知らせをもう一度送れます。</p>"
	recipientFailed = "お客さまのメールアドレスを Stripe から読めませんでした。時間をおいて、この画面を開き直してください。"
)

func shipmentCell(text string) string {
	return `<th scope="row">発送のお知らせ</th><td>` + text + `</td>`
}

func resendPath(id string) string { return orderDetailPath(id) + "/resend" }

func newShipmentShop(t *testing.T, env map[string]string, more func(*shop.TestHooks)) *mailShop {
	t.Helper()
	all := map[string]string{"SHOP_SHIPMENT_MAIL": "on"}
	for k, v := range env {
		all[k] = v
	}
	return newMailShop(t, all, more)
}

// consented は、メールに同意した注文を1つ作ります。
func (e *mailShop) consented(o orderSeed) string {
	e.t.Helper()
	id := e.seedOrder(o)
	e.exec(`UPDATE shop_orders SET consent = 1, consent_at = created_at WHERE id = ?`, id)
	return id
}

// ship は、注文をヤマト運輸の番号 numbers で発送済みにして保存し、開き直した詳細を返します。
func (e *mailShop) ship(who shopAdmin, id, before, numbers string) string {
	e.t.Helper()
	return e.savedEdit(who, id, editForm(before, "shipped", "ヤマト運輸", "", numbers))
}

// shippedWith は、出荷の知らせの行が status の、発送済みの注文です。
func (e *mailShop) shippedWith(number, status string) string {
	e.t.Helper()
	id := e.consented(orderSeed{number: number, status: "shipped", carrier: "ヤマト運輸", parcels: []string{"1111-2222-3333"}})
	e.exec(`UPDATE shop_orders SET shipped_at = ? WHERE id = ?`, e.now.Unix(), id)
	if status != "" {
		e.exec(`INSERT INTO shop_mails (order_id, kind, status, attempts, next_at, last_failure, created_at, updated_at) VALUES (?, 'shipment', ?, 3, 0, 'temporary', 0, 0)`, id, status)
	}
	return id
}

func (e *mailShop) shipmentRows(id string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM shop_mails WHERE kind = 'shipment' AND order_id = ?`, id)
}

// resend は、送り直しの確認の画面を開いてすぐ「送り直す」を押した応答です。
func (e *mailShop) resend(who shopAdmin, id string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.postAs(who, resendPath(id), e.shownShipment(id))
}

// shownShipment は、いま送り直しの確認の画面を開いたら、フォームに添えられる値です。
func (e *checkoutShop) shownShipment(id string) url.Values {
	e.t.Helper()
	o := e.orderState(id)
	return url.Values{"carrier": {o.carrier}, "number": strings.Split(o.parcels, ",")}
}

// TestShopShipment_SentOnceWhenShipped は、発送済みにすると出荷の知らせが1通送られ、保存し直しや、戻した後の発送済みでは作り直さず、
// 運営者の送り直しで、直した番号の2通目が送られることを確かめます（TC-143・TC-144・TC-145・TC-198）。
// 不変条件: SHOP-INV-40、SHOP-INV-41、SHOP-INV-57
func TestShopShipment_SentOnceWhenShipped(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.consented(orderSeed{number: "T-SHIP"})
	mustContain(t, e.page(admin, orderDetailPath(id)), shipmentCell("発送済みにしたときに送ります"))
	mustContain(t, e.page(admin, editPath(id)), shipmentNote)
	body := e.ship(admin, id, "paid", "1111-2222-3333")
	mustContain(t, body, shipmentQueued, shipmentCell("送信中"), resendWaiting+"送り終わると、送り直せるようになります。")
	mustNotContain(t, body, resendLink)
	e.wantStatus(id, "shipment", "waiting", 0)
	if lines := e.logLines("shop mail queued"); len(lines) != 1 {
		t.Errorf("L-11 queued has %d lines, want 1", len(lines))
	} else {
		mustContain(t, lines[0], "order=T-SHIP", "mail=shipment", "account=")
	}
	e.runOnce()
	if m := e.mail.last(t); e.mail.count() != 1 || m.to != mailTo {
		t.Fatalf("%d mails, the last to %q", e.mail.count(), m.to)
	}
	mustContain(t, e.page(admin, orderDetailPath(id)), shipmentCell("送信済み"), `href="`+resendPath(id)+`"`, resendLink)

	// 送り状番号を直して保存しても、自動では送らない
	body = e.ship(admin, id, "shipped", "4444-5555-6666")
	mustNotContain(t, body, shipmentQueued)
	e.runOnce()
	// 発送済みから戻して、もう一度発送済みにしても、送信済みの知らせは作り直さない（TC-198）
	body = e.savedEdit(admin, id, editForm("shipped", "making", "ヤマト運輸", "", "4444-5555-6666"))
	mustNotContain(t, body, shipmentTakenUp, resendLink)
	mustContain(t, body, shipmentCell("送信済み"))
	edit := e.page(admin, editPath(id))
	mustContain(t, edit, "もう一度発送済みにしても、発送のお知らせは自動では送りません。送るときは、保存した後、注文の詳細から送り直してください。")
	mustNotContain(t, edit, shipmentNote)
	e.now = e.now.Add(time.Hour)
	mustNotContain(t, e.ship(admin, id, "making", "4444-5555-6666"), shipmentQueued)
	if n := e.count(`SELECT shipped_at FROM shop_orders WHERE id = ?`, id); int64(n) != e.now.Unix() {
		t.Errorf("shipped_at = %d, want now", n)
	}
	e.runOnce()
	e.wantStatus(id, "shipment", "sent", 1)
	if e.mail.count() != 1 {
		t.Fatalf("%d mails before the resend, want 1", e.mail.count())
	}

	// 運営者が送り直すと、直した番号で1通
	confirm := e.page(admin, resendPath(id))
	mustContain(t, confirm, "4444-5555-6666", mailTo)
	w := e.resend(admin, id)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("resend = %d", w.Code)
	}
	mustContain(t, e.page(admin, w.Header().Get("Location")), resendAccepted, shipmentCell("送信中"))
	e.wantStatus(id, "shipment", "waiting", 0)
	e.runOnce()
	e.runOnce()
	if m := e.mail.last(t); e.mail.count() != 2 || !strings.Contains(m.text, "4444-5555-6666") || strings.Contains(m.text, "1111-2222-3333") {
		t.Errorf("%d mails, the last: %s", e.mail.count(), m.text)
	}
	if lines := e.logLines("shop mail resend requested"); len(lines) != 1 {
		t.Errorf("L-11 resend has %d lines, want 1", len(lines))
	} else {
		mustContain(t, lines[0], "order=T-SHIP", "mail=shipment", "account=")
	}
	if n := e.shipmentRows(id); n != 1 {
		t.Errorf("%d rows, want 1", n)
	}
	if n := len(e.logLines("shop mail queued")); n != 1 {
		t.Errorf("L-11 queued has %d lines, want 1", n)
	}
}

// TestShopShipment_NotForTheseOrders は、同意が無い、設定が「送らない」、手渡しの注文では、発送済み・受け渡し済みにしても送らず、
// 詳細に理由が出て、送り直しも受けないことを確かめます（TC-125・TC-146・TC-150）。
// 不変条件: SHOP-INV-41、SHOP-INV-57
func TestShopShipment_NotForTheseOrders(t *testing.T) {
	for _, c := range []struct {
		name, setting, method string
		consent               bool
		reason                string
	}{
		{"同意なし", "on", "宅配便", false, "送らない（理由: 同意なし）"},
		{"設定", "off", "宅配便", true, "送らない（理由: 設定）"},
		{"手渡し", "on", "手渡し", true, "送らない（理由: 手渡し）"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newShipmentShop(t, map[string]string{"SHOP_SHIPMENT_MAIL": c.setting}, nil)
			admin := e.session("admin")
			id := e.seedOrder(orderSeed{number: "T-NONE", method: c.method})
			if c.consent {
				e.exec(`UPDATE shop_orders SET consent = 1, consent_at = 1 WHERE id = ?`, id)
			}
			mustNotContain(t, e.page(admin, editPath(id)), "発送のお知らせ")
			var body string
			if c.method == "手渡し" {
				body = e.savedEdit(admin, id, editForm("paid", "handed_over", "", "", ""))
			} else {
				body = e.ship(admin, id, "paid", "1")
			}
			mustContain(t, body, "保存しました。", shipmentCell(c.reason))
			mustNotContain(t, body, shipmentQueued, resendLink, resendWaiting)
			mustNotContain(t, e.page(admin, editPath(id)), "発送のお知らせ")
			// 前に送った行が残っていても、条件に合わなければ送り直しを受けない
			for _, status := range []string{"", "sent", "failed", "manual"} {
				if status != "" {
					e.exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?1, 'shipment', ?2, 0, 0, 0) ON CONFLICT (order_id, kind) DO UPDATE SET status = ?2`, id, status)
				}
				body := e.page(admin, orderDetailPath(id))
				mustNotContain(t, body, resendLink, "送り直すか")
				if w := e.getAs(admin, resendPath(id)); w.Code != http.StatusSeeOther || w.Header().Get("Location") != orderDetailPath(id) {
					t.Errorf("%q: GET resend = %d %q", status, w.Code, w.Header().Get("Location"))
				}
				if w := e.resend(admin, id); w.Code != http.StatusSeeOther || w.Header().Get("Location") != orderDetailPath(id) {
					t.Errorf("%q: resend = %d %q", status, w.Code, w.Header().Get("Location"))
				}
				if status != "" {
					e.wantStatus(id, "shipment", status, 0)
				} else if n := e.shipmentRows(id); n != 0 {
					t.Errorf("%d rows, want 0", n)
				}
			}
			e.runOnce()
			if e.mail.count() != 0 {
				t.Errorf("%d mails, want 0", e.mail.count())
			}
			if n := len(e.logLines("shop mail resend requested")); n != 0 {
				t.Errorf("L-11 resend has %d lines, want 0", n)
			}
		})
	}
}

// TestShopShipment_ResendNeedsAShippedOrder は、発送済みでない注文と、出荷の知らせをまだ作っていない注文、決済待ちの注文では、
// 送り直しを受けないことを確かめます（TC-150）。
// 不変条件: SHOP-INV-57
func TestShopShipment_ResendNeedsAShippedOrder(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	for _, status := range []string{"paid", "making", "cancelled"} {
		for _, mail := range []string{"sent", "failed", "manual"} {
			id := e.shippedWith("T-"+status+"-"+mail, mail)
			e.exec(`UPDATE shop_orders SET status = ?, shipped_at = NULL WHERE id = ?`, status, id)
			body := e.page(admin, orderDetailPath(id))
			// 送れなかった知らせも、発送済みでない間は、知らせるように案内しない
			mustNotContain(t, body, resendLink, shipmentFailed, markManualButton)
			if w := e.resend(admin, id); w.Header().Get("Location") != orderDetailPath(id) {
				t.Errorf("%s %s: resend = %d %q", status, mail, w.Code, w.Header().Get("Location"))
			}
			e.wantStatus(id, "shipment", mail, 3)
		}
	}
	mustNotContain(t, e.page(admin, ordersPath+"?f=1&status=paid&status=making&status=cancelled"), listFailedMark)
	for _, mail := range []string{"", "cancelled"} { // 設定が「送らない」の間に発送済みにした注文
		id := e.shippedWith("T-OFF"+mail, mail)
		body := e.page(admin, orderDetailPath(id))
		mustContain(t, body, map[string]string{"": shipmentCell("送っていません"), "cancelled": shipmentCell("取り消し（発送済みから戻したため）")}[mail])
		mustNotContain(t, body, resendLink)
		if w := e.resend(admin, id); w.Header().Get("Location") != orderDetailPath(id) {
			t.Errorf("%q: resend = %d %q", mail, w.Code, w.Header().Get("Location"))
		}
	}
	pending := e.consented(orderSeed{number: "T-WAIT", status: "pending"})
	if w := e.getAs(admin, resendPath(pending)); w.Code != http.StatusNotFound {
		t.Errorf("GET resend of a pending order = %d", w.Code)
	}
	if w := e.resend(admin, pending); w.Code != http.StatusNotFound {
		t.Errorf("resend of a pending order = %d", w.Code)
	}
	e.runOnce()
	if e.mail.count() != 0 {
		t.Errorf("%d mails, want 0", e.mail.count())
	}
}

// TestShopShipment_Message は、出荷の知らせの件名と本文の全文を、荷物が1つと2つの場合で確かめます。どの運送会社でも、リンクを書きません
// （TC-147・TC-148）。
// 不変条件: SHOP-INV-42
func TestShopShipment_Message(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.consented(orderSeed{number: "T-TWO"})
	e.exec(`UPDATE shop_order_lines SET name = '試験の' || char(10) || '棒', quantity = 2 WHERE order_id = ?`, id)
	e.exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 2, 2, '試験の布', 1500, 1, 0, '5日以内に発送')`, id)
	e.savedEdit(admin, id, editForm("paid", "shipped", "other", "試験運送", "1111-2222-3333\n1111-2222-3344"))
	confirm := e.count(`SELECT count(*) FROM shop_mails WHERE order_id = ?`, id)
	e.runOnce()
	m := e.mail.last(t)
	if m.to != mailTo || m.from != "shop@example.test" || m.subject != "【見本のサイト】ご注文の商品を発送しました（ご注文番号 T-TWO）" || confirm != 1 {
		t.Errorf("to = %q, from = %q, subject = %q", m.to, m.from, m.subject)
	}
	const want = `ご注文の商品を発送しました。

ご注文番号: T-TWO
ご注文の商品:
・試験の 棒 × 2
・試験の布 × 1
運送会社: 試験運送
送り状番号（2個口）:
・1111-2222-3333
・1111-2222-3344
（前にも発送のお知らせが届いている場合は、このメールの送り状番号をお使いください）

荷物の届き具合は、運送会社の荷物のお問い合わせで、送り状番号を入れると調べられます。
荷物が届かないときは、見本の工房（電話 03-0000-0000）までお問い合わせください。

見本の工房
`
	if m.text != want {
		t.Errorf("text =\n%s\nwant\n%s", m.text, want)
	}
	for i, carrier := range []string{"ヤマト運輸", "佐川急便", "日本郵便", "西濃運輸", "福山通運"} {
		one := e.consented(orderSeed{number: "T-ONE-" + itoa(int64(i))})
		e.savedEdit(admin, one, editForm("paid", "shipped", carrier, "", "9000-"+itoa(int64(i))))
		e.runOnce()
		m := e.mail.last(t)
		mustContain(t, m.text, "・試験の手袋 × 1\n運送会社: "+carrier+"\n送り状番号: 9000-"+itoa(int64(i))+"\n")
		mustNotContain(t, m.text+m.subject, "http", "個口", "円", "見本 花子")
	}
	if e.mail.count() != 6 {
		t.Errorf("%d mails, want 6", e.mail.count())
	}
}

// TestShopShipment_ResendConfirm は、送信済み・失敗・手で知らせたの知らせを、宛先と文面を出す確認の画面を経て1通ずつ送り直せ、
// その画面を残させないことを確かめます（TC-149・TC-207）。
// 不変条件: SHOP-INV-57
// ユースケース: UC-SHOP-8
func TestShopShipment_ResendConfirm(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	for i, status := range []string{"sent", "failed", "manual"} {
		id := e.shippedWith("T-"+strings.ToUpper(status), status)
		lead := map[string]string{"sent": resendFixed, "failed": resendFailed, "manual": resendFixed}[status]
		mustContain(t, e.page(admin, orderDetailPath(id)), `href="`+resendPath(id)+`"`, resendLink, lead)
		w := e.getAs(admin, resendPath(id))
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("%s: GET = %d, Cache-Control %q", status, w.Code, w.Header().Get("Cache-Control"))
		}
		mustContain(t, body, "<h1>発送のお知らせの送り直しの確認</h1>", "次のメールを、お客さまにもう一度送ります。送ると取り消せません。", mailTo,
			"【見本のサイト】ご注文の商品を発送しました（ご注文番号 T-"+strings.ToUpper(status)+"）", "送り状番号: 1111-2222-3333", resendButton, "送らずに戻る")
		e.wantStatus(id, "shipment", status, 3) // 開いただけでは変わらない
		if w := e.resend(admin, id); w.Code != http.StatusSeeOther {
			t.Fatalf("%s: resend = %d", status, w.Code)
		}
		if r := e.row(id, "shipment"); r.status != "waiting" || r.attempts != 0 || r.nextAt != e.now.Unix() || r.lease != nil || r.failure != "" {
			t.Errorf("%s: row = %+v, want a new mail", status, r)
		}
		e.runOnce()
		e.wantStatus(id, "shipment", "sent", 1)
		if e.mail.count() != i+1 {
			t.Errorf("%s: %d mails, want %d", status, e.mail.count(), i+1)
		}
		// 送った文面は、確認の画面に出した文面と同じ
		for _, l := range strings.Split(strings.TrimSpace(e.mail.last(t).text), "\n") {
			mustContain(t, body, l)
		}
		// 空の行の区切りは、段落で分ける
		mustContain(t, body, "</p><p>ご注文番号: T-"+strings.ToUpper(status))
	}
}

// TestShopShipment_NoSecondWhileWaiting は、待ちの間は送り直しの操作を出さず、要求を2回送っても1通だけなことを確かめます（TC-151）。
// 不変条件: SHOP-INV-57
func TestShopShipment_NoSecondWhileWaiting(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.shippedWith("T-WAITING", "waiting")
	body := e.page(admin, orderDetailPath(id))
	mustContain(t, body, shipmentCell("送り直しを待っています（3回失敗）"))
	mustNotContain(t, body, resendLink, resendWaiting)
	sent := e.shippedWith("T-TWICE", "sent")
	for i := range 2 {
		for _, w := range []*httptest.ResponseRecorder{e.getAs(admin, resendPath(id)), e.resend(admin, id)} {
			if w.Code != http.StatusSeeOther {
				t.Fatalf("resend = %d", w.Code)
			}
			mustContain(t, e.page(admin, w.Header().Get("Location")), resendRefused)
		}
		want := map[int]string{0: resendAccepted, 1: resendRefused}[i]
		mustContain(t, e.page(admin, e.resend(admin, sent).Header().Get("Location")), want)
	}
	e.wantStatus(id, "shipment", "waiting", 3)
	if n := len(e.logLines("shop mail resend requested")); n != 1 {
		t.Errorf("L-11 resend has %d lines, want 1", n)
	}
	e.runOnce()
	e.runOnce()
	if e.mail.count() != 2 {
		t.Errorf("%d mails, want 1 for each order", e.mail.count())
	}
}

// TestShopShipment_ResendRecipientUnreadable は、宛先を読めないと、文面も「送り直す」も出さず、送信の行を変えないことを確かめます（TC-152）。
func TestShopShipment_ResendRecipientUnreadable(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.shippedWith("T-DARK", "sent")
	e.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusServiceUnavailable })
	w := e.getAs(admin, resendPath(id))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Errorf("GET = %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	mustContain(t, body, recipientFailed, "送らずに戻る")
	mustNotContain(t, body, resendButton, "発送しました（", "1111-2222-3333", "次のメールを")
	e.wantStatus(id, "shipment", "sent", 3)
	lines := e.logLines("shop stripe read failed")
	if len(lines) != 1 {
		t.Fatalf("L-12 has %d lines, want 1", len(lines))
	}
	mustContain(t, lines[0], "order=T-DARK", "stage=resend", "status=503")
}

// TestShopShipment_FailsAfterSixTries は、出荷の知らせも6回で失敗になり、注文は発送済みのままで、理由に合う案内が出ることを確かめます
// （TC-156）。
// 不変条件: SHOP-INV-44
func TestShopShipment_FailsAfterSixTries(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.consented(orderSeed{number: "T-FAIL"})
	e.ship(admin, id, "paid", "1")
	e.mail.set(func(f *fakeMail) { f.always = http.StatusServiceUnavailable })
	for i := range 8 {
		e.runOnce()
		if i == 0 {
			body := e.page(admin, orderDetailPath(id))
			mustContain(t, body, shipmentCell("送り直しを待っています（1回失敗）"))
			mustNotContain(t, body, resendLink)
		}
		e.now = e.now.Add(7 * time.Hour)
	}
	e.wantStatus(id, "shipment", "failed", 6)
	if e.mail.count() != 6 {
		t.Errorf("%d tries, want 6", e.mail.count())
	}
	body := e.page(admin, orderDetailPath(id))
	mustContain(t, body, shipmentFailed, "送り直すか、ご自分のメールで知らせてください。", shipmentCell("失敗"), "<td>発送済み</td>", resendLink)
	mustContain(t, e.page(admin, ordersPath+"?f=1&status=shipped"), listFailedMark)

	for failure, want := range map[string][]string{
		"undelivered": {"発送のお知らせが、お客さまに届きませんでした。", "メールアドレスが違うか、受信できない状態のおそれがあり、送り直しても同じ宛先に送ります。電話などで、運送会社と送り状番号を知らせてください。"},
		"abandoned":   {"発送のお知らせを送れたかどうかを、確かめられませんでした。", "届いていないかもしれないので、送り直すか、ご自分のメールで知らせてください。"},
	} {
		e.exec(`UPDATE shop_mails SET last_failure = ? WHERE order_id = ?`, failure, id)
		body := e.page(admin, orderDetailPath(id))
		mustContain(t, body, append(want, "ご自分で知らせたら「自分で知らせたことを記録する」を押してください。")...)
		mustContain(t, body, map[string]string{"undelivered": resendBounced, "abandoned": resendFailed}[failure])
		mustNotContain(t, body, shipmentFailed, resendFixed)
	}
}

// TestShopShipment_NoResendAdviceWhenOff は、設定を「送らない」に変えた後の、送れなかった出荷の知らせの注意書きが、できない送り直しを
// 勧めないことを確かめます（TC-260）。
func TestShopShipment_NoResendAdviceWhenOff(t *testing.T) {
	e := newMailShop(t, map[string]string{"SHOP_SHIPMENT_MAIL": "off"}, nil)
	admin := e.session("admin")
	for failure, want := range map[string]string{
		"temporary":   "<strong>" + shipmentFailed + "</strong>ご自分のメールで知らせてください。",
		"abandoned":   "届いていないかもしれないので、ご自分のメールで知らせてください。",
		"undelivered": "電話などで、運送会社と送り状番号を知らせてください。",
	} {
		id := e.shippedWith("T-OFF-"+failure, "failed")
		e.exec(`UPDATE shop_mails SET last_failure = ? WHERE order_id = ?`, failure, id)
		body := e.page(admin, orderDetailPath(id))
		mustContain(t, body, want, markManualButton)
		mustNotContain(t, body, "送り直すか、", resendLink, "もう一度送れます。")
	}
}

// TestShopShipment_ResendChangedSinceShown は、確認の画面を開いた後に運送会社か送り状番号が変わっていたら、送らずに今の中身で画面を出し直し、
// その画面からは送れることを確かめます（TC-263）。
// 不変条件: SHOP-INV-57
func TestShopShipment_ResendChangedSinceShown(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	for name, change := range map[string][2]string{"carrier": {"佐川急便", "1111-2222-3333"}, "number": {"ヤマト運輸", "4444"}, "more": {"ヤマト運輸", "1111-2222-3333\n4444"}} {
		id := e.shippedWith("T-CHANGED-"+name, "sent")
		shown := e.shownShipment(id)
		page := e.page(admin, resendPath(id))
		mustContain(t, page, `name="carrier" value="ヤマト運輸"`, `name="number" value="1111-2222-3333"`)
		mustNotContain(t, page, resendChanged)
		e.savedEdit(admin, id, editForm("shipped", "shipped", change[0], "", change[1]))
		for _, old := range []url.Values{shown, {"carrier": {change[0]}}, {}} { // 値の無い要求も、見せていない中身として扱う
			w := e.postAs(admin, resendPath(id), old)
			body := w.Body.String()
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
				t.Errorf("%s: resend = %d, Cache-Control %q", name, w.Code, w.Header().Get("Cache-Control"))
			}
			mustContain(t, body, `role="alert"`, resendChanged, "運送会社: "+change[0], strings.Split(change[1], "\n")[0], `name="carrier" value="`+change[0]+`"`, resendButton)
			e.wantStatus(id, "shipment", "sent", 3)
		}
		if n := len(e.logLines("shop mail resend requested")); n != 0 {
			t.Errorf("%s: L-11 resend has %d lines, want 0", name, n)
		}
	}
	e.runOnce()
	if e.mail.count() != 0 {
		t.Fatalf("%d mails, want 0", e.mail.count())
	}
	// 出し直した画面の値で押せば送る。待ちになった後の古い画面は、送信中と知らせる
	id := e.shippedWith("T-CHANGED-then", "sent")
	shown := e.shownShipment(id)
	e.savedEdit(admin, id, editForm("shipped", "shipped", "佐川急便", "", "5555\n6666"))
	if w := e.resend(admin, id); w.Code != http.StatusSeeOther {
		t.Fatalf("resend = %d", w.Code)
	}
	mustContain(t, e.page(admin, e.postAs(admin, resendPath(id), shown).Header().Get("Location")), resendRefused)
	e.runOnce()
	mustContain(t, e.mail.last(t).text, "運送会社: 佐川急便\n送り状番号（2個口）:\n・5555\n・6666\n")
}

// TestShopShipment_TakenBack は、送られる前に発送済みから戻すと取り消し、もう一度発送済みにすると新しい1通として送ることを確かめます
// （TC-161・TC-162）。
// 不変条件: SHOP-INV-64
func TestShopShipment_TakenBack(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.consented(orderSeed{number: "T-BACK"})
	e.ship(admin, id, "paid", "1")
	mustContain(t, e.page(admin, editPath(id)), "送り状番号を直しても、発送のお知らせは自動では送り直しません。直した後、注文の詳細から送り直してください。",
		"発送済みから戻すと、まだ送っていない発送のお知らせは取り消します（送りません）。")
	e.mail.set(func(f *fakeMail) { f.always = http.StatusServiceUnavailable })
	e.runOnce() // 1回失敗して、送り直しを待っている
	e.wantStatus(id, "shipment", "waiting", 1)
	body := e.savedEdit(admin, id, editForm("shipped", "making", "ヤマト運輸", "", "1"))
	mustContain(t, body, shipmentTakenUp, shipmentCell("取り消し（発送済みから戻したため）"))
	e.wantStatus(id, "shipment", "cancelled", 1)
	if lines := e.logLines("shop mail cancelled"); len(lines) != 1 {
		t.Errorf("L-11 cancelled has %d lines, want 1", len(lines))
	} else {
		mustContain(t, lines[0], "order=T-BACK", "mail=shipment", "account=")
	}
	e.mail.set(func(f *fakeMail) { f.always = 0 })
	e.now = e.now.Add(time.Hour)
	e.runOnce()
	if e.mail.count() != 1 {
		t.Fatalf("%d tries, want only the one before", e.mail.count())
	}
	mustContain(t, e.page(admin, editPath(id)), shipmentNote)
	mustContain(t, e.ship(admin, id, "making", "2"), shipmentQueued)
	if r := e.row(id, "shipment"); r.status != "waiting" || r.attempts != 0 || r.nextAt != e.now.Unix() || r.lease != nil || r.failure != "" {
		t.Errorf("row = %+v, want a new mail", r)
	}
	e.runOnce()
	e.wantStatus(id, "shipment", "sent", 1)
	mustContain(t, e.mail.last(t).text, "送り状番号: 2\n")
	mustContain(t, e.page(admin, orderDetailPath(id)), shipmentCell("送信済み"))
}

// TestShopShipment_NotTakenBackWhileSending は、送っている最中は発送済みから戻す保存を受けず、権利が切れた後は戻せることを確かめます
// （TC-163）。
// 不変条件: SHOP-INV-64
func TestShopShipment_NotTakenBackWhileSending(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.consented(orderSeed{number: "T-BUSY"})
	e.ship(admin, id, "paid", "1")
	back := editForm("shipped", "paid", "ヤマト運輸", "", "1")
	e.mail.set(func(f *fakeMail) {
		f.always = http.StatusServiceUnavailable
		f.onSend = func() { // 送信の要求が出ている間に、戻す保存をする
			w := e.postAs(admin, editPath(id), back)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), sendingRefused) {
				t.Errorf("save while sending = %d", w.Code)
			}
			e.ship(admin, id, "shipped", "2") // 発送済みのままの保存は受ける
		}
	})
	e.runOnce()
	if s := e.orderState(id); s.status != "shipped" {
		t.Errorf("status = %s, want shipped", s.status)
	}
	e.wantStatus(id, "shipment", "waiting", 1)

	// 担当が落ちて権利が残った: 5分の間は受けず、過ぎたら取り消して戻す
	e.exec(`UPDATE shop_mails SET lease_until = ? WHERE order_id = ?`, e.now.Unix()+300, id)
	e.now = e.now.Add(300 * time.Second)
	back.Set("tracking", "2")
	body := e.refusedEdit(admin, id, back, sendingRefused)
	mustContain(t, body, `id="order-status-error"`)
	mustNotContain(t, body, "知らせはお客さんに届いています")
	e.wantStatus(id, "shipment", "waiting", 1)
	e.now = e.now.Add(time.Second)
	mustContain(t, e.savedEdit(admin, id, back), shipmentTakenUp)
	e.wantStatus(id, "shipment", "cancelled", 1)
}

// TestShopShipment_SavedTogether は、注文の保存が失敗したら出荷の知らせの行も残らず、行を作れなければ注文も変わらないことを確かめます。
// 不変条件: SHOP-INV-40
func TestShopShipment_SavedTogether(t *testing.T) {
	e := newShipmentShop(t, nil, nil)
	admin := e.session("admin")
	id := e.consented(orderSeed{number: "T-ATOM"})
	before := e.orderState(id)
	e.exec(`CREATE TEMP TRIGGER fail_mail BEFORE INSERT ON shop_mails BEGIN SELECT RAISE(ABORT, 'test'); END`)
	if w := e.postAs(admin, editPath(id), editForm("paid", "shipped", "ヤマト運輸", "", "1")); w.Code != http.StatusInternalServerError {
		t.Errorf("save = %d, want 500", w.Code)
	}
	if after := e.orderState(id); after != before || e.shipmentRows(id) != 0 {
		t.Errorf("order = %+v, %d rows", after, e.shipmentRows(id))
	}
	if n := len(e.logLines("shop mail queued")); n != 0 {
		t.Errorf("L-11 queued has %d lines, want 0", n)
	}
}

// TestShopShipment_Roles は、注文の管理を開けない役割と CSRF の値の無い要求が、送り直しの確認も送り直しもできないことを確かめます
// （TC-119 の送り直しの部分）。
// 不変条件: SHOP-INV-31
func TestShopShipment_Roles(t *testing.T) {
	for setting, siteAdmin := range map[string]bool{"": false, "admin,site_admin": true} {
		e := newShipmentShop(t, map[string]string{"SHOP_ORDER_ROLES": setting}, nil)
		id := e.shippedWith("T-ROLE", "sent")
		noToken := e.session("admin")
		noToken.csrf = "x"
		if w := e.resend(noToken, id); w.Code != http.StatusForbidden {
			t.Errorf("without the token = %d", w.Code)
		}
		for _, who := range []struct {
			name string
			s    shopAdmin
			ok   bool
		}{{"anonymous", shopAdmin{}, false}, {"user", e.session("user"), false}, {"site_admin", e.session("site_admin"), siteAdmin}, {"admin", e.session("admin"), true}} {
			e.exec(`UPDATE shop_mails SET status = 'sent'`)
			reads := e.stripe.readCount()
			w := e.getAs(who.s, resendPath(id))
			if (w.Code == http.StatusOK) != who.ok || strings.Contains(w.Body.String(), "T-ROLE") != who.ok || (e.stripe.readCount() > reads) != who.ok {
				t.Errorf("%q %s: GET = %d", setting, who.name, w.Code)
			}
			e.resend(who.s, id)
			if got := e.row(id, "shipment").status; (got == "waiting") != who.ok {
				t.Errorf("%q %s: the mail is %s", setting, who.name, got)
			}
		}
		if e.mail.count() != 0 {
			t.Errorf("%d mails, want 0", e.mail.count())
		}
	}
}
