package test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// 承諾等の通知の規則（TASK-15）の試験。送信の行は、支払いの通知と注文の編集から作る。

const (
	templateHead = "ご注文受付のお知らせの文のひな形"
	templateLink = `<a href="#acceptance-template">お知らせの文のひな形へ</a>`
)

// bought は、カートから決済へ進んで支払い、通知を受けた注文の識別子です。method は受け取り方、mto なら項目 A を受注生産にします。
func (e *mailShop) bought(consent bool, method string, mto bool) (id, session string, b *shopBrowser) {
	e.t.Helper()
	b, session = e.pendingOrder(consent, method, mto)
	e.completed("evt_"+session, session, http.StatusOK)
	return e.orderID(session), session, b
}

// pendingOrder は、カートから決済へ進んだ（まだ支払っていない）注文を作ります。
func (e *mailShop) pendingOrder(consent bool, method string, mto bool) (*shopBrowser, string) {
	e.t.Helper()
	if mto {
		e.exec(`UPDATE shop_item_terms SET made_to_order = 1, lead_time = 'ご入金から3週間以内に発送します。' WHERE item_id = ?`, e.it.A)
	}
	b := e.browser()
	b.add(e.it.A, "2")
	pref := "13"
	if method == "4" {
		pref = ""
	}
	_, form := b.ready(method, pref)
	if consent {
		form.Set("consent", "1")
	}
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		e.t.Fatalf("checkout = %d", w.Code)
	}
	creates, _ := e.stripe.counts()
	return b, "cs_test_" + itoa(int64(creates))
}

func (e *mailShop) mails() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_mails")
}

// TestShopAcceptance_Scope は、送る範囲と同意のとおりに、支払いの通知で承諾等の通知の行ができて1通送られることを確かめます（TC-138、TC-139）。
// 不変条件: SHOP-INV-37、SHOP-INV-38
func TestShopAcceptance_Scope(t *testing.T) {
	for _, c := range []struct {
		name, scope  string
		consent, mto bool
		want         int
	}{
		{"全注文で在庫品", "all", true, false, 1},
		{"受注生産だけで受注生産", "made_to_order", true, true, 1},
		{"受注生産だけで在庫品", "made_to_order", true, false, 0},
		{"送らないで受注生産", "none", true, true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newMailShop(t, map[string]string{"SHOP_ACCEPTANCE_MAIL": c.scope, "SHOP_SHIPMENT_MAIL": "on"}, nil)
			b, session := e.pendingOrder(c.consent, "1", c.mto)
			if e.mails() != 0 {
				t.Fatal("a mail exists before the payment")
			}
			e.completed("evt_1", session, http.StatusOK)
			if n := e.mails(); n != c.want {
				t.Fatalf("mails = %d, want %d", n, c.want)
			}
			if c.want == 1 {
				if r := e.row(e.orderID(session), "acceptance"); r.status != "waiting" || r.attempts != 0 || r.nextAt != e.now.Unix() || r.lease != nil {
					t.Errorf("row = %+v", r)
				}
			}
			paid := e.logLines("shop order paid")
			if len(paid) != 1 || !strings.Contains(paid[0], map[int]string{0: "mail=false", 1: "mail=true"}[c.want]) {
				t.Errorf("L-4 = %q", paid)
			}
			e.runOnce()
			e.runOnce()
			if e.mail.count() != c.want {
				t.Errorf("sent %d, want %d", e.mail.count(), c.want)
			}
			if c.want == 1 {
				if m := e.mail.last(t); m.to != mailTo || !strings.Contains(m.text, "・試験の手袋 × 2  6,000円\n") {
					t.Errorf("mail to %q:\n%s", m.to, m.text)
				}
			} else {
				mustNotContain(t, b.thanks(session), thanksAcceptMail)
			}
		})
	}
	// 決済へ進んだ後に送る範囲が広がっても、同意していない注文には送らない
	t.Run("同意が無い", func(t *testing.T) {
		e := newMailShop(t, nil, nil)
		_, session := e.pendingOrder(true, "1", false)
		e.exec(`UPDATE shop_orders SET consent = 0, consent_at = NULL`)
		e.completed("evt_1", session, http.StatusOK)
		if e.paid() != 1 || e.mails() != 0 {
			t.Errorf("paid %d, mails %d, want 1 and 0", e.paid(), e.mails())
		}
	})
}

// TestShopAcceptance_OncePerPayment は、同じ支払いを通知2回・別の出来事・定期の照会で受けても、行も送信も1つだけのことを確かめます
// （TC-142、TC-95・TC-96 の送信の行の部分）。
// 不変条件: SHOP-INV-25、SHOP-INV-40
func TestShopAcceptance_OncePerPayment(t *testing.T) {
	e := newMailShop(t, nil, nil)
	id, session, _ := e.bought(true, "1", false)
	e.completed("evt_"+session, session, http.StatusOK)
	e.completed("evt_other", session, http.StatusOK)
	if e.mails() != 1 {
		t.Fatalf("mails = %d, want 1", e.mails())
	}
	e.runOnce()
	e.now = e.now.Add(2 * time.Hour)
	e.sweep()
	e.completed("evt_after", session, http.StatusOK)
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 1)
	if e.mail.count() != 1 {
		t.Errorf("sent %d, want 1", e.mail.count())
	}
	if _, err := e.run.db.Exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'acceptance', 'waiting', 0, 0, 0)`, id); err == nil {
		t.Error("a second acceptance row was accepted")
	}
}

// TestShopAcceptance_SweepMakesTheMail は、通知が届かず定期の照会で支払いが分かったときも、承諾等の通知の行ができることを確かめます
// （TC-101 の (1) の送信の行の部分）。
// 不変条件: SHOP-INV-26、SHOP-INV-40
func TestShopAcceptance_SweepMakesTheMail(t *testing.T) {
	e := newMailShop(t, nil, nil)
	_, session := e.pendingOrder(true, "1", false)
	e.stripe.setState(session, "complete")
	e.now = e.now.Add(time.Hour + time.Second)
	e.sweep()
	if e.paid() != 1 || e.mails() != 1 {
		t.Fatalf("paid %d, mails %d", e.paid(), e.mails())
	}
	e.completed("evt_late", session, http.StatusOK)
	e.sweep()
	e.runOnce()
	e.wantStatus(e.orderID(session), "acceptance", "sent", 1)
	if e.mails() != 1 || e.mail.count() != 1 {
		t.Errorf("mails %d, sent %d", e.mails(), e.mail.count())
	}
}

// TestShopAcceptance_SavedTogether は、送信の行を作れなければ支払いの反映も残らず、通知の再送で両方がそろうことを確かめます（TC-166 の保存の失敗）。
// 不変条件: SHOP-INV-40
func TestShopAcceptance_SavedTogether(t *testing.T) {
	e := newMailShop(t, nil, nil)
	b, session := e.pendingOrder(true, "1", false)
	e.exec(`CREATE TEMP TRIGGER fail_mail BEFORE INSERT ON shop_mails BEGIN SELECT RAISE(ABORT, 'test'); END`)
	e.completed("evt_1", session, http.StatusInternalServerError)
	if e.pending() != 1 || e.mails() != 0 || e.events() != 0 || len(b.lines()) != 1 {
		t.Fatalf("pending %d, mails %d, events %d, cart %v", e.pending(), e.mails(), e.events(), b.lines())
	}
	e.exec(`DROP TRIGGER fail_mail`)
	e.exec(`CREATE TEMP TRIGGER fail_paid BEFORE UPDATE ON shop_orders BEGIN SELECT RAISE(ABORT, 'test'); END`)
	e.completed("evt_1", session, http.StatusInternalServerError)
	if e.mails() != 0 {
		t.Error("the mail was saved without the payment")
	}
	e.exec(`DROP TRIGGER fail_paid`)
	e.completed("evt_1", session, http.StatusOK)
	if e.paid() != 1 || e.mails() != 1 {
		t.Errorf("paid %d, mails %d", e.paid(), e.mails())
	}
}

// TestShopAcceptance_HandOver は、住所の要らない受け取り方で買うと、カート・決済の画面・承諾等の通知・ひな形のどれにも説明が受け渡しの時期として出て、
// 発送の文が出ないことを確かめます（TC-60）。
// 不変条件: SHOP-INV-58
func TestShopAcceptance_HandOver(t *testing.T) {
	e := newMailShop(t, map[string]string{"SHOP_ACCEPTANCE_MAIL": "made_to_order"}, nil)
	e.exec(`UPDATE shop_item_terms SET made_to_order = 1, lead_time = '3週間' WHERE item_id = ?`, e.it.B)
	b := e.browser()
	b.add(e.it.A, "1")
	b.add(e.it.B, "1")
	cart, form := b.ready("4", "")
	mustContain(t, cart, methodFourText)
	mustNotContain(t, cart, "まとめてお送りします", "まとめて1回で")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	text := e.stripe.lastCreate(t).form.Encode()
	mustNotContain(t, text, "%E7%99%BA%E9%80%81%E3%81%97%E3%81%BE%E3%81%99") // 発送します
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	e.runOnce()
	want := "お受け渡しの時期: " + methodFourText
	mail := e.mail.last(t).text
	mustContain(t, mail, want)
	mustNotContain(t, mail, "発送します", "まとめて")
	id := e.orderID("cs_test_1")
	e.exec(`UPDATE shop_mails SET status = 'failed', last_failure = 'permanent'`)
	body := e.page(e.session("admin"), orderDetailPath(id))
	mustContain(t, body, want, "宛先は「ご連絡先」のメールアドレスです。")
	_, template, _ := strings.Cut(body, "<h2>"+templateHead)
	mustNotContain(t, template, "お届けの時期", "発送します", "まとめて", "書き換えて")
	e.exec(`UPDATE shop_orders SET status = 'handed_over'`)
	mustContain(t, e.page(e.session("admin"), orderDetailPath(id)), "この注文はお渡し済みです。文中の「お受け渡しの時期」を、「12月20日にお渡ししました」のように書き換えてから送ってください。")
}

// TestShopAcceptance_Template は、承諾等の通知に失敗した注文の詳細にだけ、法定の事項を埋めたひな形が出ることを確かめます（TC-157、TC-158）。
// 不変条件: SHOP-INV-39、SHOP-INV-60
func TestShopAcceptance_Template(t *testing.T) {
	e := newMailShop(t, nil, nil)
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-FAIL", mail: "waiting"})
	e.exec(`UPDATE shop_orders SET items_total_yen = 12000, shipping_yen = 2400, total_yen = 14400, paid_at = ? WHERE id = ?`,
		time.Date(2026, 12, 20, 9, 30, 0, 0, time.Local).Unix(), id)
	e.exec(`UPDATE shop_order_lines SET name = ?, unit_price_yen = 9000, made_to_order = 1, lead_time = 'ご入金から3週間以内に発送します。' WHERE order_id = ?`, "試験の<棒>\n改行", id)
	e.exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 2, 2, '試験の布', 1500, 2, 0, '5日以内に発送')`, id)
	e.mail.set(func(f *fakeMail) { f.always = http.StatusBadRequest })
	e.runOnce()
	e.wantStatus(id, "acceptance", "failed", 1)
	body := e.page(admin, orderDetailPath(id))
	mustContain(t, body, templateLink, "<h2>"+templateHead+"</h2>",
		"宛先は「お届け先」のメールアドレスです。（お名前）を直して、ご自分のメールで送ってください。",
		"件名: 【見本のサイト】ご注文をお受けしました（ご注文番号 T-FAIL）",
		`<label for="acceptance-template">お知らせの文</label>`, `<textarea id="acceptance-template" name="template" rows="26" readonly>（お名前）様

見本の工房です。このたびはご注文いただき、ありがとうございます。
次のとおり、ご注文をお受けしました。

ご注文番号: T-FAIL
商品と数量: 試験の&lt;棒&gt; 改行 × 1、試験の布 × 2
お受けした金額（合計）: 14,400円（税込）
  内訳 商品 12,000円、送料 2,400円
お受けした日: 2026年12月20日
お届けの時期: ご入金から3週間以内に発送します。
（ご注文の商品は、まとめて1回でお送りします）

販売業者: 見本の工房
住所: 東京都見本区見本1-2-3
電話番号: 03-0000-0000
</textarea>`)
	// 目安が2つ以上なら、自動のメールと同じく、まとめて送ることと商品ごとの目安を書く（Q-75）
	e.exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 3, 3, '丙', 1, 1, 1, '1か月以内')`, id)
	mustContain(t, e.page(admin, orderDetailPath(id)), `
お届けの時期: 全部の商品がそろってから、まとめて1回でお送りします。発送は、次のうち、いちばん遅い目安に合わせます。
・試験の&lt;棒&gt; 改行: ご入金から3週間以内に発送します。
・試験の布: 5日以内に発送
・丙: 1か月以内

販売業者: `)
	// 届かなかったときは、届かなかったアドレスでなく、確かめ直したアドレスへ送るように案内する（Q-75）
	const correct = "お客さまに電話で確かめた、正しいメールアドレスへ送ってください。（お名前）を直して、ご自分のメールで送ってください。"
	mustNotContain(t, body, correct)
	e.exec(`UPDATE shop_mails SET last_failure = 'undelivered' WHERE order_id = ?`, id)
	undelivered := e.page(admin, orderDetailPath(id))
	mustContain(t, undelivered, correct, templateHead)
	mustNotContain(t, undelivered, "のメールアドレスです。（お名前）")
	// 発送した後に送るときは、時期の予定を書き換えるように案内する（Q-76）
	const rewrite = "書き換えてから送ってください。"
	mustNotContain(t, undelivered, rewrite)
	e.exec(`UPDATE shop_orders SET status = 'shipped', shipped_at = ? WHERE id = ?`, time.Date(2026, 12, 5, 0, 30, 0, 0, time.Local).Unix(), id)
	mustContain(t, e.page(admin, orderDetailPath(id)), "この注文は発送済みです。文中の「お届けの時期」を、「12月5日に発送しました」のように書き換えてから送ってください。", templateHead)
	e.exec(`UPDATE shop_orders SET status = 'paid', shipped_at = NULL WHERE id = ?`, id)
	for _, status := range []string{"waiting", "sent", "manual", "cancelled"} {
		e.exec(`UPDATE shop_mails SET status = ?, last_failure = NULL WHERE order_id = ?`, status, id)
		mustNotContain(t, e.page(admin, orderDetailPath(id)), templateHead, templateLink, "<textarea")
	}
	// 出荷の知らせだけが失敗した注文と、送信の行の無い注文には出ない
	shipped := e.seedOrder(orderSeed{number: "T-SHIP", status: "shipped"})
	e.exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'shipment', 'failed', 0, 0, 0)`, shipped)
	mustNotContain(t, e.page(admin, orderDetailPath(shipped)), templateHead, templateLink)
	mustNotContain(t, e.page(admin, orderDetailPath(e.seedOrder(orderSeed{number: "T-NONE"}))), templateHead, templateLink)
}

// TestShopAcceptance_FailedThenCancelled は、送信に失敗した注文をキャンセルにすると、注意書き・ひな形・一覧の印が消え、戻すとまた出ることを
// 確かめます（Q-75）。
// 不変条件: SHOP-INV-60
func TestShopAcceptance_FailedThenCancelled(t *testing.T) {
	e := newMailShop(t, nil, nil)
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-FAILED", mail: "failed"})
	e.exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'shipment', 'failed', 0, 0, 0)`, id)
	guide := []string{acceptanceFailed, markManualButton, templateHead, templateLink}
	mustContain(t, e.page(admin, orderDetailPath(id)), guide...)
	mustContain(t, e.page(admin, ordersPath), listFailedMark, "T-FAILED")

	e.savedEdit(admin, id, editForm("paid", "cancelled", "", "", ""))
	body := e.page(admin, orderDetailPath(id))
	mustNotContain(t, body, append(guide, shipmentFailed)...)
	mustContain(t, body, listStatus("失敗"))
	mustNotContain(t, e.page(admin, ordersPath), "T-FAILED") // 印でも拾わない
	cancelled := e.page(admin, ordersPath+"?f=1&status=cancelled")
	mustContain(t, cancelled, "T-FAILED")
	mustNotContain(t, cancelled, listFailedMark)

	e.savedEdit(admin, id, editForm("cancelled", "making", "", "", ""))
	mustContain(t, e.page(admin, orderDetailPath(id)), guide...)
	mustContain(t, e.page(admin, ordersPath), listFailedMark, "T-FAILED")
}

// TestShopAcceptance_CancelledAndBack は、送る前にキャンセルした注文には送らず、キャンセルから戻すと新しい1通として送ることを確かめます
// （TC-164、TC-165、TC-209）。
// 不変条件: SHOP-INV-69
func TestShopAcceptance_CancelledAndBack(t *testing.T) {
	e := newMailShop(t, nil, nil)
	admin := e.session("admin")
	for i, to := range []string{"paid", "making"} {
		id, _, _ := e.bought(true, "1", false)
		// 一時的な失敗で先に延びた時刻と回数は、戻した後に持ち越さない
		e.mail.set(func(f *fakeMail) { f.statuses = []int{http.StatusServiceUnavailable} })
		e.runOnce()
		e.wantStatus(id, "acceptance", "waiting", 1)
		before := e.mail.count()
		e.savedEdit(admin, id, editForm("paid", "cancelled", "", "", ""))
		e.runOnce()
		e.wantStatus(id, "acceptance", "cancelled", 1)
		mustContain(t, e.page(admin, orderDetailPath(id)), listStatus("取り消し（注文をキャンセルしたため）"))
		e.now = e.now.Add(24 * time.Hour)
		e.runOnce()
		if e.mail.count() != before {
			t.Fatal("sent for a cancelled order")
		}
		e.exec(`UPDATE shop_mails SET next_at = ? WHERE order_id = ?`, e.now.Add(6*time.Hour).Unix(), id)
		e.savedEdit(admin, id, editForm("cancelled", to, "", "", ""))
		if r := e.row(id, "acceptance"); r.status != "waiting" || r.attempts != 0 || r.nextAt != e.now.Unix() || r.lease != nil || r.failure != "" {
			t.Errorf("back to %s: %+v", to, r)
		}
		queued := e.logLines("shop mail queued")
		if len(queued) != i+1 {
			t.Fatalf("L-11 = %q", queued)
		}
		mustContain(t, queued[i], "mail=acceptance", "account="+admin.id, "order=ORD-")
		e.runOnce()
		e.runOnce()
		e.wantStatus(id, "acceptance", "sent", 1)
		if e.mail.count() != before+1 {
			t.Errorf("sent %d, want 1", e.mail.count()-before)
		}
		mustContain(t, e.page(admin, orderDetailPath(id)), listStatus("送信済み"))
	}
	// キャンセルを取り消しの前に戻した注文は、元の1通のまま送る
	id, _, _ := e.bought(true, "1", false)
	e.savedEdit(admin, id, editForm("paid", "cancelled", "", "", ""))
	e.savedEdit(admin, id, editForm("cancelled", "paid", "", "", ""))
	if len(e.logLines("shop mail queued")) != 2 {
		t.Error("a waiting mail was queued again")
	}
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 1)
}

// TestShopAcceptance_BackChangesNothingElse は、キャンセルのままの注文、送り終えた・失敗した・手で知らせた行、行の無い注文、出荷の知らせの行では、
// キャンセルから戻しても承諾等の通知を送り直さないことを確かめます（TC-210、TC-199、TC-141）。
// 不変条件: SHOP-INV-39、SHOP-INV-69
func TestShopAcceptance_BackChangesNothingElse(t *testing.T) {
	e := newMailShop(t, nil, nil)
	admin := e.session("admin")
	stay := e.seedOrder(orderSeed{number: "T-STAY", status: "cancelled", mail: "cancelled"})
	for _, status := range []string{"sent", "failed", "manual"} {
		id := e.seedOrder(orderSeed{number: "T-" + strings.ToUpper(status), mail: status})
		e.savedEdit(admin, id, editForm("paid", "cancelled", "", "", ""))
		e.savedEdit(admin, id, editForm("cancelled", "paid", "", "", ""))
		e.wantStatus(id, "acceptance", status, 0)
	}
	none := e.seedOrder(orderSeed{number: "T-NONE", status: "cancelled"})
	e.savedEdit(admin, none, editForm("cancelled", "making", "", "", ""))
	ship := e.seedOrder(orderSeed{number: "T-SHIP", status: "cancelled"})
	e.exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'shipment', 'cancelled', 0, 0, 0)`, ship)
	e.savedEdit(admin, ship, editForm("cancelled", "paid", "", "", ""))
	e.runOnce()
	e.wantStatus(stay, "acceptance", "cancelled", 0)
	e.wantStatus(ship, "shipment", "cancelled", 0)
	if n := e.count(`SELECT count(*) FROM shop_mails WHERE order_id = ?`, none); n != 0 {
		t.Errorf("%d mails for the order without one", n)
	}
	// ほかの状態の変更では、取り消しの行に触らない
	odd := e.seedOrder(orderSeed{number: "T-ODD", mail: "cancelled"})
	e.savedEdit(admin, odd, editForm("paid", "making", "", "", ""))
	e.wantStatus(odd, "acceptance", "cancelled", 0)
	if e.mail.count() != 0 || len(e.logLines("shop mail queued")) != 0 {
		t.Errorf("sent %d, queued %q", e.mail.count(), e.logLines("shop mail queued"))
	}

	// 送っている最中のキャンセルは受け、送信済みになる。戻しても送り直さない
	id := e.waiting("T-DURING")
	e.mail.set(func(f *fakeMail) {
		f.onSend = func() { e.savedEdit(admin, id, editForm("paid", "cancelled", "", "", "")) }
	})
	e.runOnce()
	e.mail.set(func(f *fakeMail) { f.onSend = nil })
	e.wantStatus(id, "acceptance", "sent", 1)
	e.savedEdit(admin, id, editForm("cancelled", "paid", "", "", ""))
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 1)
	if e.mail.count() != 1 {
		t.Errorf("sent %d, want 1", e.mail.count())
	}
}

// TestShopAcceptance_QueuedWithTheOrder は、待ちに戻せなければ、キャンセルから戻す保存も残らないことを確かめます（TC-209 の同じトランザクション）。
// 不変条件: SHOP-INV-69
func TestShopAcceptance_QueuedWithTheOrder(t *testing.T) {
	e := newMailShop(t, nil, nil)
	id := e.seedOrder(orderSeed{number: "T-BACK", status: "cancelled", mail: "cancelled"})
	e.exec(`CREATE TEMP TRIGGER fail_mail BEFORE UPDATE ON shop_mails BEGIN SELECT RAISE(ABORT, 'test'); END`)
	if w := e.postAs(e.session("admin"), editPath(id), editForm("cancelled", "paid", "", "", "")); w.Code != http.StatusInternalServerError {
		t.Errorf("edit = %d", w.Code)
	}
	if n := e.count(`SELECT count(*) FROM shop_orders WHERE id = ? AND status = 'cancelled'`, id); n != 1 {
		t.Error("the order moved without its mail")
	}
}

// TestShopThanks_AcceptanceFollowsTheMail は、完了の案内の「ご注文受付のお知らせを…」が、今の設定でなく、その注文の送信の行に従うことを確かめます（R11-3）。
// 不変条件: SHOP-INV-37
func TestShopThanks_AcceptanceFollowsTheMail(t *testing.T) {
	e := newMailShop(t, nil, nil)
	id, session, b := e.bought(true, "1", false)
	for status, want := range map[string]bool{"waiting": true, "sent": true, "failed": false, "manual": false, "cancelled": false} {
		e.exec(`UPDATE shop_mails SET status = ? WHERE order_id = ?`, status, id)
		if got := strings.Contains(b.thanks(session), thanksAcceptMail); got != want {
			t.Errorf("%s: shown = %v, want %v", status, got, want)
		}
	}
	e.exec(`DELETE FROM shop_mails`)
	mustNotContain(t, b.thanks(session), thanksAcceptMail)
}

// startLoop は、裏の送信を起動し、1回目の送信の回が終わるまで待って止めます。
func (e *mailShop) startLoop(done func() bool) {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { e.run.shop.Run(ctx); close(stopped) }()
	for deadline := time.Now().Add(5 * time.Second); !done() && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		e.t.Fatal("the loop did not stop")
	}
}

// TestShopMail_TriedAgainAtStart は、設定を直して起動し直すと、送り直しを待っている行を次の時刻を待たずに試し、その分は回数に数えず、
// 最後に試してから1分たっていない行と、相手が待ち時間を示した行は、早めないことを確かめます（Q-73、Q-76）。
// 不変条件: SHOP-INV-44
func TestShopMail_TriedAgainAtStart(t *testing.T) {
	e := newMailShop(t, nil, nil)
	limited := e.waiting("T-429")
	e.mail.set(func(f *fakeMail) { f.always, f.retryAfter = http.StatusTooManyRequests, "7200" })
	e.runOnce()
	until := e.row(limited, "acceptance").nextAt
	e.mail.set(func(f *fakeMail) { f.always, f.retryAfter = http.StatusServiceUnavailable, "" })
	start := e.now
	id, other := e.waiting("T-LAST"), e.waiting("T-SECOND")
	for _, c := range []struct {
		id       string
		attempts int
	}{{id, 5}, {other, 2}} {
		e.exec(`UPDATE shop_mails SET attempts = ?, last_failure = 'temporary', next_at = ?, updated_at = ? WHERE order_id = ?`,
			c.attempts, start.Add(6*time.Hour).Unix(), start.Unix(), c.id)
	}

	// 続けて起動し直しても、最後に試してから1分たつまでは送らない
	sent := e.mail.count()
	for range 3 {
		e.now = e.now.Add(15 * time.Second)
		e.start()
	}
	if n := e.mail.count() - sent; n != 0 {
		t.Fatalf("sent %d times within a minute of the last try", n)
	}
	// 1分たてば試す。何度起動し直しても、早めた分は回数に数えない
	for i := range 7 {
		e.now = e.now.Add(time.Minute)
		e.start()
		if n := e.mail.count() - sent; n != 2*(i+1) {
			t.Fatalf("start %d: sent %d times, want %d", i, n, 2*(i+1))
		}
		e.wantStatus(id, "acceptance", "waiting", 5)
		e.wantStatus(other, "acceptance", "waiting", 2)
	}
	// 早めた回の後の間隔は、同じ回数の失敗の後と同じ
	if r := e.row(other, "acceptance"); r.nextAt != e.now.Add(5*time.Minute).Unix() {
		t.Errorf("the next try is at %d, want 5 minutes later", r.nextAt)
	}
	// 時刻どおりの送り直しは数えるので、上限は変わらない
	e.now = e.now.Add(6 * time.Hour)
	if r := e.row(limited, "acceptance"); r.status != "waiting" || r.attempts != 1 || r.nextAt != until || until != start.Unix()+7200 {
		t.Errorf("the limited mail = %+v, want untouched until %d", r, start.Unix()+7200)
	}
	e.runOnce()
	e.wantStatus(id, "acceptance", "failed", 6)
	e.wantStatus(other, "acceptance", "waiting", 3)
	e.wantStatus(limited, "acceptance", "waiting", 2)
}

// TestShopAcceptance_TemplateWithoutSeller は、販売業者の設定が無いとき、ひな形の空いた所に直す所の印を入れ、直してから送るように案内することを
// 確かめます（Q-77）。
// 不変条件: SHOP-INV-39、SHOP-INV-60
func TestShopAcceptance_TemplateWithoutSeller(t *testing.T) {
	const guide = "販売業者の名称・住所・電話番号が設定されていません。文中の（　）を直してから送ってください。"
	for _, c := range []struct {
		name string
		env  map[string]string
		want []string
	}{
		{name: "全部無い", env: map[string]string{"SHOP_SELLER_NAME": "", "SHOP_SELLER_ADDRESS": "", "SHOP_SELLER_PHONE": ""},
			want: []string{guide, "（販売業者の名称）です。このたびは", "販売業者: （販売業者の名称）\n住所: （販売業者の住所）\n電話番号: （販売業者の電話番号）\n"}},
		{name: "電話番号だけ無い", env: map[string]string{"SHOP_SELLER_PHONE": ""},
			want: []string{guide, "販売業者: 見本の工房\n住所: 東京都見本区見本1-2-3\n電話番号: （販売業者の電話番号）\n"}},
		{name: "全部ある", want: []string{"電話番号: 03-0000-0000\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := map[string]string{"SHOP_ACCEPTANCE_MAIL": "none"}
			for k, v := range c.env {
				env[k] = v
			}
			e := newMailShop(t, env, nil)
			body := e.page(e.session("admin"), orderDetailPath(e.seedOrder(orderSeed{number: "T-SELLER", mail: "failed"})))
			mustContain(t, body, c.want...)
			if c.env == nil {
				mustNotContain(t, body, guide, "（販売業者の")
			}
		})
	}
}

// start は、サーバーを起動し直したときと同じく裏の送信を起動し、最初の回を終えてから止めます。最初の回に入ったことは、
// キャンセルの注文の待ちの行（取り消しになる）で見て、終えたことは、今送れる行と送っている最中の行が無いことで見ます。
func (e *mailShop) start() {
	e.t.Helper()
	e.exec(`DELETE FROM shop_orders WHERE number = 'T-MARK'`)
	e.seedOrder(orderSeed{number: "T-MARK", status: "cancelled", mail: "waiting"})
	e.startLoop(func() bool {
		return e.count(`SELECT count(*) FROM shop_mails m JOIN shop_orders o ON o.id = m.order_id WHERE o.number = 'T-MARK' AND m.status = 'cancelled'`) == 1 &&
			e.count(`SELECT count(*) FROM shop_mails WHERE status = 'waiting' AND (lease_until IS NOT NULL OR next_at <= ?)`, e.now.Unix()) == 0
	})
}

// TestShopMail_TurnedOff は、送信待ちが残ったままメールを送らない設定で起動すると、待ちの行を失敗にして案内を出し、
// キャンセルの注文は取り消し、送っている最中に止まった行は届いたか分からないと示すことを確かめます（Q-76）。
// 不変条件: SHOP-INV-44、SHOP-INV-60
func TestShopMail_TurnedOff(t *testing.T) {
	e := newMailShop(t, map[string]string{"SHOP_ACCEPTANCE_MAIL": "none"}, nil)
	admin := e.session("admin")
	fresh, retry, cut := e.waiting("T-FRESH"), e.waiting("T-RETRY"), e.waiting("T-CUT")
	e.exec(`UPDATE shop_mails SET attempts = 2, last_failure = 'rate_limited', next_at = ? WHERE order_id = ?`, e.now.Add(time.Hour).Unix(), retry)
	e.exec(`UPDATE shop_mails SET attempts = 1, lease_until = ? WHERE order_id = ?`, e.now.Add(time.Minute).Unix(), cut)
	cancelled := e.seedOrder(orderSeed{number: "T-CANCELLED", status: "cancelled", mail: "waiting"})
	sent := e.seedOrder(orderSeed{number: "T-SENT", mail: "sent"})

	e.startLoop(func() bool { return e.count(`SELECT count(*) FROM shop_mails WHERE status = 'waiting'`) == 0 })
	e.wantStatus(fresh, "acceptance", "failed", 0)
	e.wantStatus(retry, "acceptance", "failed", 2)
	e.wantStatus(cut, "acceptance", "failed", 1)
	e.wantStatus(cancelled, "acceptance", "cancelled", 0)
	e.wantStatus(sent, "acceptance", "sent", 0)
	if e.mail.count() != 0 {
		t.Error("a mail was sent though the shop sends none")
	}
	mustContain(t, e.page(admin, orderDetailPath(fresh)), acceptanceFailed, templateHead)
	mustContain(t, e.page(admin, orderDetailPath(cut)), "ご注文受付のお知らせ（承諾等の通知）を送れたかどうかを、確かめられませんでした。", templateHead)
	mustContain(t, e.page(admin, ordersPath), listFailedMark)
	logs := strings.Join(e.logLines("shop mail failed"), "\n")
	for _, want := range []string{"order=T-CUT mail=acceptance attempt=1 kind=abandoned final=true", "order=T-FRESH mail=acceptance attempt=0 kind=mail_off final=true",
		"order=T-RETRY mail=acceptance attempt=2 kind=mail_off final=true"} {
		if !strings.Contains(logs, want) {
			t.Errorf("the logs lack %q:\n%s", want, logs)
		}
	}
	if n := strings.Count(logs, "\n") + 1; n != 3 {
		t.Errorf("%d failures logged, want 3", n)
	}
}
