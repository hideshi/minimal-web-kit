package test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
)

// 注文の編集と在庫数（docs/plans/shop-stock の TASK-26。TC-309〜TC-319）の試験です。

const (
	goodsLegend   = "<legend>商品は手元にありますか</legend>"
	goodsRequired = "商品が手元にあるかを選んでください。"
)

// stocked は、商品 item を qty 個含む注文を作ります。
func (e *checkoutShop) stocked(o orderSeed, item string, qty int) string {
	e.t.Helper()
	id := e.seedOrder(o)
	if _, err := e.run.db.Exec("UPDATE shop_order_lines SET item_id=?, quantity=? WHERE order_id=?", item, qty, id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *checkoutShop) taken(order string) int {
	e.t.Helper()
	return e.count("SELECT SUM(stock_taken) FROM shop_order_lines WHERE order_id=?", order)
}

// move は、注文の状態を変える保存を送る値です。answer は「商品は手元にありますか」の答えで、空なら選びません。
func move(before, to, answer string) url.Values {
	v := editForm(before, to, "ヤマト運輸", "", "1111-2222-3333")
	if answer != "" {
		v.Set("goods", answer)
	}
	return v
}

// TestShopStockOrder_HandingOverTakesOnce は、発送済みか受け渡し済みにすると在庫数が数量だけ1回減り、売れる数は変わらないことを
// 確かめます（TC-309）。
// 不変条件: SHOP-INV-77
func TestShopStockOrder_HandingOverTakesOnce(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a := e.session("admin"), e.it.A
	e.setOnHand(a, 5)
	sent := e.stocked(orderSeed{number: "T-SEND"}, a, 2)
	handed := e.stocked(orderSeed{number: "T-HAND", method: "手渡し", status: "making"}, a, 2)
	e.wantStock(a, 5, 4, 0)
	e.savedEdit(admin, sent, move("paid", "shipped", ""))
	e.wantStock(a, 3, 2, 0)
	again := move("shipped", "shipped", "")
	e.savedEdit(admin, sent, again)
	again.Set("tracking", "9999")
	e.savedEdit(admin, sent, again)
	e.wantStock(a, 3, 2, 0)
	e.savedEdit(admin, handed, move("making", "handed_over", ""))
	e.wantStock(a, 1, 0, 0)
	if x, y := e.taken(sent), e.taken(handed); x != 2 || y != 2 {
		t.Errorf("taken = %d, %d, want 2, 2", x, y)
	}
}

// TestShopStockOrder_ShortStopsAtZero は、在庫数が足りなくても発送でき、0で止まることを確かめます（TC-310）。
// 不変条件: SHOP-INV-77
func TestShopStockOrder_ShortStopsAtZero(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a := e.session("admin"), e.it.A
	e.setOnHand(a, 1)
	first, second := e.stocked(orderSeed{number: "T-ONE"}, a, 2), e.stocked(orderSeed{number: "T-TWO"}, a, 1)
	for i, id := range []string{first, second} {
		e.savedEdit(admin, id, move("paid", "shipped", ""))
		if got := e.onHand(a); got != int64(0) {
			t.Errorf("on_hand = %v, want 0", got)
		}
		if got := e.taken(id); got != 1-i {
			t.Errorf("order %d took %d, want %d", i, got, 1-i)
		}
	}
}

// TestShopStockOrder_TwoSavesTakeOnce は、同じ注文を2人が同時に発送済みにしても、在庫数が1回だけ減ることを確かめます（TC-311）。
// 不変条件: SHOP-INV-77
func TestShopStockOrder_TwoSavesTakeOnce(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	who := []shopAdmin{e.session("admin"), e.session("admin")}
	e.setOnHand(e.it.A, 20)
	for i := range 10 {
		id := e.stocked(orderSeed{number: fmt.Sprintf("T-%d", i)}, e.it.A, 1)
		var codes [2]int
		var done sync.WaitGroup
		for n := range who {
			done.Go(func() {
				form := move("paid", "shipped", "")
				form.Set("tracking", fmt.Sprintf("N-%d-%d", i, n))
				codes[n] = e.postAs(who[n], editPath(id), form).Code
			})
		}
		done.Wait()
		if codes[0]+codes[1] != http.StatusSeeOther+http.StatusBadRequest {
			t.Fatalf("codes = %v, want one saved", codes)
		}
		if got := e.onHand(e.it.A); got != int64(19-i) {
			t.Fatalf("on_hand = %v, want %d", got, 19-i)
		}
	}
}

// TestShopStockOrder_TakingBackReturnsWhatWasTaken は、発送済みから戻すと、減らした数だけが1回戻ることを確かめます（TC-312）。
// 不変条件: SHOP-INV-77
func TestShopStockOrder_TakingBackReturnsWhatWasTaken(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a, b := e.session("admin"), e.it.A, e.it.B
	e.setOnHand(a, 1)
	orders := []string{e.stocked(orderSeed{number: "T-ONE"}, a, 1), e.stocked(orderSeed{number: "T-TWO"}, a, 1)}
	for _, id := range orders {
		e.savedEdit(admin, id, move("paid", "shipped", ""))
	}
	for _, id := range orders {
		e.savedEdit(admin, id, move("shipped", "paid", ""))
		e.savedEdit(admin, id, move("paid", "making", ""))
	}
	e.wantStock(a, 1, 2, 0)
	if x, y := e.taken(orders[0]), e.taken(orders[1]); x != 0 || y != 0 {
		t.Errorf("taken = %d, %d, want 0, 0", x, y)
	}

	// 受注生産として売れた行は、商品が後で在庫品になっていても減らさない
	mto := e.stocked(orderSeed{number: "T-MTO"}, a, 1)
	if _, err := e.run.db.Exec("UPDATE shop_order_lines SET made_to_order=1 WHERE order_id=?", mto); err != nil {
		t.Fatal(err)
	}
	mustNotContain(t, e.page(admin, editPath(mto)), "在庫数が減ります")
	for _, step := range [][2]string{{"paid", "shipped"}, {"shipped", "making"}} {
		e.savedEdit(admin, mto, move(step[0], step[1], ""))
		if got := e.onHand(a); got != int64(1) {
			t.Errorf("on_hand after a made-to-order line is %s = %v, want 1", step[1], got)
		}
	}

	// 発送の後に数えるのをやめた商品は、空のまま
	e.setOnHand(b, 3)
	stopped := e.stocked(orderSeed{number: "T-STOP"}, b, 1)
	e.savedEdit(admin, stopped, move("paid", "shipped", ""))
	e.setOnHand(b, nil)
	e.savedEdit(admin, stopped, move("shipped", "paid", ""))
	if got := e.onHand(b); got != nil {
		t.Errorf("on_hand of an uncounted item = %v, want empty", got)
	}
	if got := e.taken(stopped); got != 0 {
		t.Errorf("taken = %d, want 0", got)
	}

	// 消した項目の注文も保存できる
	gone := e.stocked(orderSeed{number: "T-GONE"}, a, 1)
	e.savedEdit(admin, gone, move("paid", "shipped", ""))
	if _, err := e.run.db.Exec("DELETE FROM catalog_items WHERE id=?", a); err != nil {
		t.Fatal(err)
	}
	e.savedEdit(admin, gone, move("shipped", "paid", ""))
	e.savedEdit(admin, gone, move("paid", "shipped", ""))
}

// TestShopStockOrder_ReturnStopsAtTheMaximum は、戻して9999を超えるときは9999で止めることを確かめます（TC-313）。
// 不変条件: SHOP-INV-73、SHOP-INV-77
func TestShopStockOrder_ReturnStopsAtTheMaximum(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a := e.session("admin"), e.it.A
	e.setOnHand(a, 5)
	id := e.stocked(orderSeed{number: "T-MAX"}, a, 2)
	e.savedEdit(admin, id, move("paid", "shipped", ""))
	e.setOnHand(a, 9998)
	e.savedEdit(admin, id, move("shipped", "paid", ""))
	if got := e.onHand(a); got != int64(9999) {
		t.Errorf("on_hand = %v, want 9999", got)
	}
	if logs := e.logLines("shop order updated"); !strings.Contains(logs[len(logs)-1], "stock=1") {
		t.Errorf("log = %q, want the real change of 1", logs[len(logs)-1])
	}
}

// TestShopStockOrder_CancelBeforeShipping は、発送の前のキャンセルで売れる数が空き、戻すと足りなくても売約済みになることを
// 確かめます（TC-314）。
// 不変条件: SHOP-INV-76
func TestShopStockOrder_CancelBeforeShipping(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a := e.session("admin"), e.it.A
	e.setOnHand(a, 1)
	id := e.stocked(orderSeed{number: "T-ONE"}, a, 1)
	e.wantStock(a, 1, 1, 0)
	e.savedEdit(admin, id, move("paid", "cancelled", ""))
	e.wantStock(a, 1, 0, 0)
	b := e.browser()
	b.add(a, "1")
	e.startedCheckout(b)
	e.completed("evt_1", e.lastSession(), http.StatusOK)
	e.savedEdit(admin, id, move("cancelled", "paid", ""))
	e.wantStock(a, 1, 2, 0)
}

// TestShopStockOrder_CancelAfterShippingFollowsTheAnswer は、発送や受け渡しの後のキャンセルで、答えのとおりに在庫数が戻るか、
// 戻らないことを確かめます（TC-315）。
// 不変条件: SHOP-INV-84
func TestShopStockOrder_CancelAfterShippingFollowsTheAnswer(t *testing.T) {
	for _, method := range []string{"宅配便", "手渡し"} {
		for answer, left := range map[string]int{"here": 5, "gone": 4} {
			t.Run(method+" "+answer, func(t *testing.T) {
				e := newCheckoutShop(t, checkoutOpts{})
				admin, a := e.session("admin"), e.it.A
				done := "shipped"
				if method == "手渡し" {
					done = "handed_over"
				}
				e.setOnHand(a, 5)
				id := e.stocked(orderSeed{number: "T-ONE", method: method}, a, 1)
				e.savedEdit(admin, id, move("paid", done, ""))
				page := e.page(admin, editPath(id))
				mustCount(t, page, goodsLegend, 1)
				mustContain(t, page, `value="here"> ある（在庫数に戻す）`, `value="gone"> ない、または傷んでいて売れない（在庫数に戻さない）`, `name="status" value="cancelled"`, editRefund)
				e.savedEdit(admin, id, move(done, "cancelled", answer))
				e.wantStock(a, left, 0, 0)
				if got := e.taken(id); got != 0 {
					t.Errorf("taken = %d, want 0", got)
				}
				e.savedEdit(admin, id, move("cancelled", "paid", "here"))
				e.wantStock(a, left, 1, 0)
			})
		}
	}
}

// TestShopStockOrder_CancelNeedsTheAnswer は、商品が手元にあるかを選ばずにキャンセルにすると保存せず、ほかの保存では要らないことを
// 確かめます（TC-316）。
// 不変条件: SHOP-INV-84
func TestShopStockOrder_CancelNeedsTheAnswer(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a := e.session("admin"), e.it.A
	e.setOnHand(a, 5)
	id := e.stocked(orderSeed{number: "T-ONE"}, a, 2)
	e.savedEdit(admin, id, move("paid", "shipped", ""))
	for _, answer := range []string{"", "x"} {
		form := move("shipped", "cancelled", answer)
		form.Set("tracking", "7777")
		body := e.refusedEdit(admin, id, form, `id="order-goods-error">`+goodsRequired, `value="cancelled" checked`, ">7777</textarea>")
		mustNotContain(t, body, `name="goods" value="here" checked`, `name="goods" value="gone" checked`, `id="order-status-error"`)
		if e.onHand(a) != int64(3) || e.taken(id) != 2 {
			t.Errorf("on_hand %v, taken %d, want 3, 2", e.onHand(a), e.taken(id))
		}
	}
	// ほかの欄の誤りで出し直しても、選んだ答えは残る
	bad := move("shipped", "cancelled", "gone")
	bad.Set("tracking", "あ")
	mustContain(t, e.refusedEdit(admin, id, bad, editTrackingForm), `name="goods" value="gone" checked`)

	form := move("shipped", "shipped", "")
	form.Set("tracking", "8888")
	e.savedEdit(admin, id, form)
	e.savedEdit(admin, id, move("shipped", "paid", "gone"))
	e.wantStock(a, 5, 2, 0)
}

// TestShopStockOrder_AnswerIsCheckedAtSave は、画面を開いた後に、ほかの人が戻して発送し直し、減らした分ができていたら、
// 選んでいないキャンセルを保存しないことを確かめます（TC-316）。
// 不変条件: SHOP-INV-84
func TestShopStockOrder_AnswerIsCheckedAtSave(t *testing.T) {
	var e *checkoutShop
	var id string
	e = newCheckoutShopHooks(t, checkoutOpts{}, func(h *shop.TestHooks) {
		h.BeforeOrderSave = func() {
			if _, err := e.run.db.Exec("UPDATE shop_order_lines SET stock_taken=1 WHERE order_id=?", id); err != nil {
				t.Error(err)
			}
		}
	})
	e.setOnHand(e.it.A, 4)
	id = e.stocked(orderSeed{number: "T-ONE", status: "shipped"}, e.it.A, 1)
	admin := e.session("admin")
	mustNotContain(t, e.page(admin, editPath(id)), goodsLegend)
	w := e.postAs(admin, editPath(id), move("shipped", "cancelled", ""))
	if w.Code != http.StatusBadRequest || e.orderState(id).status != "shipped" {
		t.Fatalf("save = %d, status %s", w.Code, e.orderState(id).status)
	}
	mustContain(t, w.Body.String(), goodsLegend, goodsRequired, `value="cancelled" checked`)
}

// TestShopStockOrder_NoQuestionWithoutTakenStock は、在庫数から減らしていない注文では、欄を出さず、そのままキャンセルに
// できることを確かめます（TC-317）。
// 不変条件: SHOP-INV-84
func TestShopStockOrder_NoQuestionWithoutTakenStock(t *testing.T) {
	for _, c := range []struct {
		name, status string
		onHand       any
		mto, ship    bool
	}{
		{"paid", "paid", 5, false, false},
		{"making", "making", 5, false, false},
		{"made to order", "paid", nil, true, true},
		{"not counted", "paid", nil, false, true},
		{"nothing left", "paid", 0, false, true},
		{"shipped by the former version", "shipped", 5, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			admin, a := e.session("admin"), e.it.A
			e.setOnHand(a, c.onHand)
			id := e.stocked(orderSeed{number: "T-ONE", status: c.status}, a, 1)
			if _, err := e.run.db.Exec("UPDATE shop_order_lines SET made_to_order=? WHERE order_id=?", c.mto, id); err != nil {
				t.Fatal(err)
			}
			status := c.status
			if c.ship {
				e.savedEdit(admin, id, move(status, "shipped", ""))
				status = "shipped"
			}
			before := e.onHand(a)
			mustNotContain(t, e.page(admin, editPath(id)), "商品は手元にありますか")
			e.savedEdit(admin, id, move(status, "cancelled", ""))
			if got := e.onHand(a); got != before {
				t.Errorf("on_hand = %v, want %v", got, before)
			}
		})
	}
}

// TestShopStockOrder_Notes は、在庫を数える商品を含む注文の編集画面にだけ、在庫数がどうなるかの注意が出ることを確かめます
// （TC-344）。
// 不変条件: SHOP-INV-76、SHOP-INV-77
func TestShopStockOrder_Notes(t *testing.T) {
	const (
		before   = "にすると、在庫数が減ります。キャンセルにすると、商品はまた売れるようになります。傷んでいて売れないときは、保存した後に在庫数を減らしてください。"
		shipped  = "支払い済みか製作中に戻すと、発送のときに減らした分だけ、在庫数が自動で増えます。発送の後に在庫数を自分で入れ直していたら、増えた後の数が実際の数と合っているか確かめてください。"
		handed   = "支払い済みか製作中に戻すと、お渡しのときに減らした分だけ、在庫数が自動で増えます。お渡しの後に在庫数を自分で入れ直していたら、増えた後の数が実際の数と合っているか確かめてください。"
		returned = "<p>返品や荷物の紛失のときは、戻さずにキャンセルにしてください。</p>"
		off      = "支払い済みか製作中に戻すと、この注文の分がまた売約済みになります。"
	)
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	e.setOnHand(e.it.A, 5)
	for i, c := range []struct{ status, method, want string }{
		{"paid", "", "<p>発送済み" + before}, {"making", "", "<p>発送済み" + before}, {"paid", "手渡し", "<p>受け渡し済み" + before},
		{"shipped", "", shipped}, {"handed_over", "手渡し", handed}, {"cancelled", "", off},
	} {
		counted := e.page(admin, editPath(e.stocked(orderSeed{number: fmt.Sprintf("T-A%d", i), status: c.status, method: c.method}, e.it.A, 1)))
		free := e.page(admin, editPath(e.stocked(orderSeed{number: fmt.Sprintf("T-B%d", i), status: c.status, method: c.method}, e.it.B, 1)))
		for _, note := range []string{before, shipped, handed, off} {
			n := 0
			if strings.HasSuffix(c.want, note) {
				n = 1
			}
			mustCount(t, counted, note, n)
			mustNotContain(t, free, note)
		}
		mustContain(t, counted, c.want)
		isDone := 0
		if c.status == "shipped" || c.status == "handed_over" {
			isDone = 1
		}
		mustCount(t, counted, returned, isDone)
		mustNotContain(t, free, returned)
	}
}

// TestShopStockOrder_CancelStopsTheShipmentMail は、発送の後のキャンセルで、待ちの出荷の知らせを取り消し、送っている最中なら
// 何も保存せず、送り終えていれば2通目を送らないことを確かめます（TC-318）。
// 不変条件: SHOP-INV-64、SHOP-INV-84
func TestShopStockOrder_CancelStopsTheShipmentMail(t *testing.T) {
	setup := func(t *testing.T) (*mailShop, shopAdmin, string) {
		e := newShipmentShop(t, nil, nil)
		admin := e.session("admin")
		e.setOnHand(e.it.A, 5)
		id := e.consented(orderSeed{number: "T-ONE"})
		e.exec("UPDATE shop_order_lines SET item_id=? WHERE order_id=?", e.it.A, id)
		e.savedEdit(admin, id, move("paid", "shipped", ""))
		e.wantStatus(id, "shipment", "waiting", 0)
		return e, admin, id
	}
	t.Run("waiting", func(t *testing.T) {
		e, admin, id := setup(t)
		mustContain(t, e.savedEdit(admin, id, move("shipped", "cancelled", "here")), shipmentTakenUp)
		e.wantStatus(id, "shipment", "cancelled", 0)
		e.runOnce()
		if n := e.mail.count(); n != 0 {
			t.Errorf("sent %d mails, want 0", n)
		}
	})
	t.Run("sending", func(t *testing.T) {
		e, admin, id := setup(t)
		e.exec("UPDATE shop_mails SET lease_until=? WHERE order_id=?", e.now.Add(time.Minute).Unix(), id)
		e.refusedEdit(admin, id, move("shipped", "cancelled", "here"), sendingRefused)
		if e.onHand(e.it.A) != int64(4) || e.taken(id) != 1 {
			t.Errorf("on_hand %v, taken %d, want 4, 1", e.onHand(e.it.A), e.taken(id))
		}
	})
	t.Run("sent", func(t *testing.T) {
		e, admin, id := setup(t)
		e.runOnce()
		e.savedEdit(admin, id, move("shipped", "cancelled", "here"))
		e.runOnce()
		if n := e.mail.count(); n != 1 {
			t.Errorf("sent %d mails, want 1", n)
		}
		e.wantStock(e.it.A, 5, 0, 0)
	})
}

// TestShopStockOrder_Log は、保存の記録に在庫数の増減が出て、商品の名前が出ないことを確かめます（TC-319）。
func TestShopStockOrder_Log(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	e.setOnHand(e.it.A, 5)
	id := e.stocked(orderSeed{number: "T-ONE"}, e.it.A, 1)
	tracking := move("paid", "paid", "")
	tracking.Set("tracking", "8888")
	for _, form := range []url.Values{move("paid", "shipped", ""), move("shipped", "paid", ""), move("paid", "shipped", ""), move("shipped", "cancelled", "here"),
		move("cancelled", "paid", ""), move("paid", "shipped", ""), move("shipped", "cancelled", "gone"), move("cancelled", "paid", ""), tracking} {
		e.savedEdit(admin, id, form)
	}
	lines := e.logLines("shop order updated")
	want := []string{"-1", "1", "-1", "1", "0", "-1", "0", "0", "0"}
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d", len(lines), len(want))
	}
	for i, l := range lines {
		if !strings.HasSuffix(strings.TrimSpace(l), " stock="+want[i]) || strings.Contains(l, "手袋") {
			t.Errorf("line %d = %q, want stock=%s", i, l, want[i])
		}
	}
}

// TestShopStockOrder_AfterOrderNote は、ご注文後に用意する商品を含む、まだ渡していない注文の編集にだけ、用意できた数を先に足すよう
// 案内することを確かめます（TC-346。Q-107）。
// 不変条件: SHOP-INV-77、SHOP-INV-86
func TestShopStockOrder_AfterOrderNote(t *testing.T) {
	const note = "ご注文後に用意した商品は、用意できた数を在庫数に足してから、注文を"
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	e.setOnHand(e.it.A, 5)
	for i, c := range []struct{ status, method, item, kind, want string }{
		{"paid", "", e.it.A, "make", "発送済みにしてください。"}, {"making", "手渡し", e.it.A, "order", "受け渡し済みにしてください。"},
		{"shipped", "", e.it.A, "make", ""}, {"handed_over", "手渡し", e.it.A, "make", ""}, {"cancelled", "", e.it.A, "make", ""},
		{"paid", "", e.it.A, "", ""}, {"paid", "", e.it.B, "make", ""}, // 在庫品の行と、数えるのをやめた商品
	} {
		id := e.stocked(orderSeed{number: fmt.Sprintf("T-C%d", i), status: c.status, method: c.method}, c.item, 1)
		if _, err := e.run.db.Exec("UPDATE shop_order_lines SET after_order=? WHERE order_id=?", c.kind, id); err != nil {
			t.Fatal(err)
		}
		body := e.page(admin, editPath(id))
		if c.want == "" {
			mustNotContain(t, body, note)
			continue
		}
		mustContain(t, body, "<p>"+note+c.want+"</p>")
	}
	// 数える在庫品と、数えるのをやめた、ご注文後に用意する商品の両方を含む注文
	mixed := e.stocked(orderSeed{number: "T-MIX"}, e.it.A, 1)
	if _, err := e.run.db.Exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time, after_order)
		VALUES (?, 2, ?, '盾', 3000, 1, 0, '3週間以内に発送', 'make')`, mixed, e.it.B); err != nil {
		t.Fatal(err)
	}
	body := e.page(admin, editPath(mixed))
	mustContain(t, body, "発送済みにすると、在庫数が減ります。")
	mustNotContain(t, body, note)
}

// 発送の後に数え直した在庫数へ、減らした分が足されることと、その前の案内（TC-347。Q-109。R30-2）。
func TestShopStockOrder_RecountedAfterShipping(t *testing.T) {
	const note = "<p>支払い済みか製作中に戻すと、発送のときに減らした分だけ、在庫数が自動で増えます。発送の後に在庫数を自分で入れ直していたら、増えた後の数が実際の数と合っているか確かめてください。</p>"
	e := newCheckoutShop(t, checkoutOpts{})
	admin, a := e.session("admin"), e.it.A
	e.setOnHand(a, 5)
	id := e.stocked(orderSeed{number: "T-RECOUNT"}, a, 2)
	mustNotContain(t, e.page(admin, editPath(id)), "入れ直していたら")
	e.savedEdit(admin, id, move("paid", "shipped", ""))
	mustContain(t, e.page(admin, editPath(id)), note)

	form := e.editForm(a)
	form.Set("on_hand", "10")
	if w := e.post("/admin/catalog/"+a, form); w.Code != http.StatusSeeOther {
		t.Fatalf("数え直しの保存: %d", w.Code)
	}
	e.savedEdit(admin, id, move("shipped", "paid", ""))
	if got := e.onHand(a); got != int64(12) {
		t.Errorf("在庫数 = %v、want 12（数え直した10に、減らした2が戻る）", got)
	}
}
