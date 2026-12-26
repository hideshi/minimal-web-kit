package test

// ほかの注文と同じ送り状番号の照らし合わせの試験（TASK-13）。

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
)

const (
	sharedYamato = "ヤマト運輸"
	sharedNumber = "1111-2222-3333"
)

// sharedShop は、F-3 の注文の見本です。A は発送済み（10日前）、B は A と同じ届け先（書き方だけ違う）、C は番地が1文字違う届け先です。
type sharedShop struct {
	*checkoutShop
	admin   shopAdmin
	a, b, c string
	hook    func() // 照らし合わせの後、保存の前に呼ぶ
}

func addresseeOf(name, postal, line1 string) map[string]any {
	return map[string]any{"name": name, "address": map[string]any{"country": "JP", "postal_code": postal, "state": "東京都", "city": "カナリア市", "line1": line1, "line2": nil}}
}

func newSharedShop(t *testing.T) *sharedShop {
	t.Helper()
	return newSharedShopHooks(t, func(*shop.TestHooks) {})
}

// newSharedShopEnv は、設定を重ねて起動します。
func newSharedShopEnv(t *testing.T, env map[string]string) *sharedShop {
	t.Helper()
	return newSharedShopWith(t, checkoutOpts{env: env}, func(*shop.TestHooks) {})
}

func newSharedShopHooks(t *testing.T, more func(*shop.TestHooks)) *sharedShop {
	t.Helper()
	return newSharedShopWith(t, checkoutOpts{}, more)
}

func newSharedShopWith(t *testing.T, o checkoutOpts, more func(*shop.TestHooks)) *sharedShop {
	t.Helper()
	s := &sharedShop{}
	s.checkoutShop = newCheckoutShopHooks(t, o, func(h *shop.TestHooks) {
		more(h)
		h.BeforeOrderSave = func() {
			if s.hook != nil {
				s.hook()
			}
		}
	})
	s.admin = s.session("admin")
	s.a = s.seedOrder(orderSeed{number: "T-A", status: "shipped", carrier: sharedYamato, parcels: []string{sharedNumber}})
	s.b, s.c = s.seedOrder(orderSeed{number: "T-B"}), s.seedOrder(orderSeed{number: "T-C"})
	s.shippedAgo(s.a, 10*24*time.Hour)
	s.stripe.set(func(f *fakeStripe) {
		f.ships = map[string]map[string]any{"cs_test_T_A": addresseeOf("金糸雀 花子", "999-9999", "見本町1-2-3"),
			"cs_test_T_B": addresseeOf("金糸雀　花子", "９９９９９９９", "見本町１－２－３"), "cs_test_T_C": addresseeOf("金糸雀 花子", "999-9999", "見本町1-2-4")}
	})
	return s
}

func (s *sharedShop) shippedAgo(id string, ago time.Duration) {
	s.t.Helper()
	if _, err := s.run.db.Exec(`UPDATE shop_orders SET shipped_at = ? WHERE id = ?`, s.now.Add(-ago).Unix(), id); err != nil {
		s.t.Fatal(err)
	}
}

func sharedMismatch(numbers string) string {
	return `id="order-tracking-error">送り状番号 ` + sharedNumber + ` は注文 ` + numbers + ` にも入っています。お届け先の氏名か住所が違うため、まとめられません。書き方が違うだけでも、まとめられません。別々に梱包し、別の送り状番号を入れてください。`
}

// sharedNever は、待っても確かめられない（届け先に氏名か番地が無い、Stripe に無い）ときの文です（Q-69）。
func sharedNever(number string) string {
	return `id="order-tracking-error">送り状番号 ` + sharedNumber + ` は注文 ` + number + ` にも入っています。お届け先が同じかを確かめられないため、まとめられません。別々に梱包し、別の送り状番号を入れてください。`
}

func sharedUnreadable(number string) string {
	return `id="order-tracking-error">送り状番号 ` + sharedNumber + ` は注文 ` + number + ` にも入っています。お届け先が同じかを Stripe から確かめられなかったため、保存していません。時間をおいて、もう一度保存してください。`
}

func sharedChanged(number string) string {
	return `id="order-tracking-error">送り状番号 ` + sharedNumber + ` は、ほかの方が注文 ` + number + ` に先に保存しました。保存していません。お届け先が同じかを確かめ直すため、もう一度保存してください。`
}

// noAddressee は、比べた氏名と住所が、応答にもログにも残っていないことを確かめます。
func (s *sharedShop) noAddressee(body string) {
	s.t.Helper()
	for _, where := range []string{body, s.run.logs.String()} {
		mustNotContain(s.t, where, "金糸雀", "見本町", "カナリア市", "999-9999")
	}
}

// rejected は、L-8 の行が、その理由と相手の注文番号で1行増えていて、送り状番号と運送会社を含まないことを確かめます。
func (s *sharedShop) rejected(n int, reason, number, with string) {
	s.t.Helper()
	lines := s.logLines("shop order update rejected")
	if len(lines) != n {
		s.t.Fatalf("%d rejections, want %d: %v", len(lines), n, lines)
	}
	mustContain(s.t, lines[n-1], "order="+number, "account="+s.admin.id, "reason="+reason, "with="+with)
	mustNotContain(s.t, s.run.logs.String(), sharedNumber, sharedYamato)
}

// TestShopOrderShared_SameAddressee は、届け先が同じ注文には同じ送り状番号を保存できることを確かめます（TC-128）。
// 不変条件: SHOP-INV-29、SHOP-INV-66
func TestShopOrderShared_SameAddressee(t *testing.T) {
	s := newSharedShop(t)
	w := s.postAs(s.admin, editPath(s.b), editForm("paid", "shipped", sharedYamato, "", sharedNumber))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("save = %d", w.Code)
	}
	if n := s.stripe.readCount(); n != 2 {
		t.Errorf("read the addressee %d times, want 2", n)
	}
	s.noAddressee(w.Body.String())
	for _, id := range []string{s.a, s.b} {
		mustContain(t, s.page(s.admin, ordersPath+"/"+id), "<td>"+sharedNumber+"</td>")
	}
	if n := len(s.logLines("shop order update rejected")); n != 0 {
		t.Errorf("%d rejections", n)
	}
	// 保存した番号と運送会社を変えない保存は、比べ直さない（Stripe が止まっていても戻せる）
	s.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusServiceUnavailable })
	reads := s.stripe.readCount()
	for _, step := range [][2]string{{"shipped", "shipped"}, {"shipped", "making"}, {"making", "cancelled"}} {
		if w := s.postAs(s.admin, editPath(s.b), editForm(step[0], step[1], sharedYamato, "", sharedNumber)); w.Code != http.StatusSeeOther {
			t.Errorf("%v = %d", step, w.Code)
		}
	}
	if n := s.stripe.readCount(); n != reads {
		t.Errorf("read the addressee %d more times", n-reads)
	}
}

// TestShopOrderShared_OtherAddressee は、届け先が違う注文と同じ番号を保存せず、注文番号だけを示すことを確かめます（TC-129、TC-196、TC-197）。
// 不変条件: SHOP-INV-29、SHOP-INV-66
func TestShopOrderShared_OtherAddressee(t *testing.T) {
	s := newSharedShop(t)
	body := s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", "9999\n"+sharedNumber), sharedMismatch("T-A"), ">9999\n"+sharedNumber+"</textarea>")
	s.noAddressee(body)
	s.rejected(1, "shared_mismatch", "T-C", "T-A")
	// 発送済みにしない保存でも比べる
	s.refusedEdit(s.admin, s.c, editForm("paid", "making", sharedYamato, "", sharedNumber), sharedMismatch("T-A"))
	s.shippedAgo(s.a, 30*24*time.Hour-time.Minute)
	s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", sharedNumber), sharedMismatch("T-A"))

	// 当たる注文はすべて比べる
	s.savedEdit(s.admin, s.b, editForm("paid", "shipped", sharedYamato, "", sharedNumber))
	s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", sharedNumber), sharedMismatch("T-A、T-B"))
	s.rejected(4, "shared_mismatch", "T-C", "T-A,T-B")

	// 運送会社が違えば比べない
	reads := s.stripe.readCount()
	if w := s.postAs(s.admin, editPath(s.c), editForm("paid", "shipped", "佐川急便", "", sharedNumber)); w.Code != http.StatusSeeOther {
		t.Errorf("another carrier = %d", w.Code)
	}
	if n := s.stripe.readCount(); n != reads {
		t.Errorf("read the addressee %d more times", n-reads)
	}
	// 運送会社だけを変えて同じになるときも比べる
	s.refusedEdit(s.admin, s.c, editForm("shipped", "shipped", sharedYamato, "", sharedNumber), sharedMismatch("T-A、T-B"))
}

// TestShopOrderShared_NotYetShipped は、発送済みにする前に番号だけを保存した注文どうしは比べず、後で発送済みにするときに比べることを
// 確かめます。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_NotYetShipped(t *testing.T) {
	s := newSharedShop(t)
	number := "5555"
	s.savedEdit(s.admin, s.b, editForm("paid", "making", sharedYamato, "", number))
	s.savedEdit(s.admin, s.c, editForm("paid", "making", sharedYamato, "", number))
	s.savedEdit(s.admin, s.b, editForm("making", "shipped", sharedYamato, "", number))
	s.refusedEdit(s.admin, s.c, editForm("making", "shipped", sharedYamato, "", number), "送り状番号 5555 は注文 T-B にも入っています。お届け先の氏名か住所が違う")
}

// TestShopOrderShared_OldOrders は、発送済みにしてから30日より前の注文とは比べないことを確かめます（TC-131）。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_OldOrders(t *testing.T) {
	s := newSharedShop(t)
	s.shippedAgo(s.a, 30*24*time.Hour+time.Second)
	if w := s.postAs(s.admin, editPath(s.c), editForm("paid", "shipped", sharedYamato, "", sharedNumber)); w.Code != http.StatusSeeOther {
		t.Errorf("save = %d", w.Code)
	}
	if n := s.stripe.readCount(); n != 0 {
		t.Errorf("read the addressee %d times", n)
	}
}

// TestShopOrderShared_Unreadable は、どちらかの届け先を Stripe から読めないときに保存しないことを確かめます（TC-130）。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_Unreadable(t *testing.T) {
	noName := addresseeOf("", "999-9999", "見本町1-2-3")
	for _, c := range []struct {
		name  string
		order string // 失敗を記録する注文
		want  func(string) string
		fail  func(f *fakeStripe)
	}{
		{"503", "T-B", sharedUnreadable, func(f *fakeStripe) { f.readStatus = http.StatusServiceUnavailable }},
		{"400", "T-B", sharedUnreadable, func(f *fakeStripe) { f.readStatus = http.StatusBadRequest }},
		{"応答の形が違う", "T-B", sharedUnreadable, func(f *fakeStripe) { f.readBody = "<html>" }},
		{"時間切れ", "T-B", sharedUnreadable, func(f *fakeStripe) { f.readDelay = 3 * time.Second }},
		{"相手の注文だけ読めない", "T-A", sharedUnreadable, func(f *fakeStripe) { f.readFail = map[string]int{"cs_test_T_A": http.StatusBadGateway} }},
		{"相手の決済が Stripe に無い", "T-A", sharedNever, func(f *fakeStripe) { f.readFail = map[string]int{"cs_test_T_A": http.StatusNotFound} }},
		{"氏名が無い", "T-B", sharedNever, func(f *fakeStripe) { f.ships["cs_test_T_A"], f.ships["cs_test_T_B"] = noName, noName }},
		{"届け先が無い", "T-A", sharedNever, func(f *fakeStripe) { f.ships["cs_test_T_A"] = map[string]any{} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSharedShop(t)
			s.stripe.set(c.fail)
			s.noAddressee(s.refusedEdit(s.admin, s.b, editForm("paid", "shipped", sharedYamato, "", sharedNumber), c.want("T-A")))
			s.rejected(1, "shared_unreadable", "T-B", "T-A")
			if lines := s.logLines("shop stripe read failed"); len(lines) != 1 || !strings.Contains(lines[0], "stage=compare") || !strings.Contains(lines[0], "order="+c.order) {
				t.Errorf("L-12 = %v", lines)
			}
		})
	}
}

// TestShopOrderShared_AtTheSameTime は、照らし合わせの後、保存の前に、届け先の違う注文へ同じ番号が保存されたら、保存しないことを
// 確かめます（TC-132。どちらが先の順も、同時の要求も）。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_AtTheSameTime(t *testing.T) {
	form := func() (string, string) { return "paid", "7777" }
	both := func(s *sharedShop) int {
		return s.count(`SELECT count(*) FROM shop_parcels WHERE tracking_no = '7777'`)
	}
	for _, order := range []string{"BC", "CB"} {
		s := newSharedShop(t)
		first, second, winner := s.b, s.c, "T-C"
		if order == "CB" {
			first, second, winner = s.c, s.b, "T-B"
		}
		from, number := form()
		s.hook = func() {
			s.hook = nil
			if w := s.postAs(s.admin, editPath(second), editForm(from, "shipped", sharedYamato, "", number)); w.Code != http.StatusSeeOther {
				t.Errorf("%s: the save in between = %d", order, w.Code)
			}
		}
		w := s.postAs(s.admin, editPath(first), editForm(from, "shipped", sharedYamato, "", number))
		if w.Code != http.StatusBadRequest || both(s) != 1 || s.orderState(first).status != "paid" {
			t.Errorf("%s: %d, %d orders have the number", order, w.Code, both(s))
		}
		mustContain(t, w.Body.String(), strings.ReplaceAll(sharedChanged(winner), sharedNumber, number))
		s.rejected(1, "shared_changed", map[string]string{"T-B": "T-C", "T-C": "T-B"}[winner], winner)
		// もう一度保存すると、比べて断る
		s.refusedEdit(s.admin, first, editForm(from, "shipped", sharedYamato, "", number), strings.ReplaceAll(sharedMismatch(winner), sharedNumber, number))
	}

	s := newSharedShop(t)
	var gate sync.WaitGroup
	gate.Add(2)
	s.hook = func() { gate.Done(); gate.Wait() }
	codes := make([]int, 2)
	var done sync.WaitGroup
	for i, id := range []string{s.b, s.c} {
		done.Go(func() {
			codes[i] = s.postAs(s.admin, editPath(id), editForm("paid", "shipped", sharedYamato, "", "7777")).Code
		})
	}
	done.Wait()
	if codes[0]+codes[1] != http.StatusSeeOther+http.StatusBadRequest || both(s) != 1 {
		t.Errorf("codes = %v, %d orders have the number", codes, both(s))
	}
}

// TestShopOrderShared_ParcelsChangedBeforeSaving は、画面の値は今と同じで比べなかったが、保存の前にほかの人が自分の注文の番号を変えて
// いたとき、比べていない番号を書き戻さないことを確かめます。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_ParcelsChangedBeforeSaving(t *testing.T) {
	s := newSharedShop(t)
	s.shippedAgo(s.a, 40*24*time.Hour)
	s.savedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", sharedNumber))
	s.hook = func() {
		s.hook = nil
		s.savedEdit(s.admin, s.c, editForm("shipped", "shipped", sharedYamato, "", "8888"))
		s.shippedAgo(s.a, time.Hour)
	}
	w := s.postAs(s.admin, editPath(s.c), editForm("shipped", "shipped", sharedYamato, "", sharedNumber))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("save = %d", w.Code)
	}
	mustContain(t, w.Body.String(), sharedChanged("T-A"))
	if p := s.orderState(s.c).parcels; p != "8888" {
		t.Errorf("parcels = %q", p)
	}
}

// TestShopOrderShared_WritingOfTheNumber は、横棒の有無だけが違う送り状番号と、空白だけが違う運送会社の名前も、同じとして比べることを
// 確かめます（review-brief-20 の R15-1・R15-2）。画面には、入れた番号を出します。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_WritingOfTheNumber(t *testing.T) {
	s := newSharedShop(t)
	plain := strings.ReplaceAll(sharedNumber, "-", "")
	s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", plain), strings.ReplaceAll(sharedMismatch("T-A"), sharedNumber, plain))
	s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", plain+"\n"+sharedNumber), editTrackingTwice)

	// 相手の番号に横棒が無いときも、同じ届け先なら保存でき、違えば断る
	if _, err := s.run.db.Exec(`UPDATE shop_parcels SET tracking_no = ? WHERE order_id = ?`, plain, s.a); err != nil {
		t.Fatal(err)
	}
	s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", sharedYamato, "", sharedNumber), sharedMismatch("T-A"))
	s.savedEdit(s.admin, s.b, editForm("paid", "shipped", sharedYamato, "", sharedNumber))

	if _, err := s.run.db.Exec(`UPDATE shop_orders SET carrier = 'エコ配' WHERE id = ?`, s.a); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"エコ配", "エコ 配", "エコ　配"} {
		s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", "other", name, sharedNumber), sharedMismatch("T-A"))
	}
	if _, err := s.run.db.Exec(`UPDATE shop_orders SET carrier = 'エコ　配' WHERE id = ?`, s.a); err != nil {
		t.Fatal(err)
	}
	s.refusedEdit(s.admin, s.c, editForm("paid", "shipped", "other", "エコ配", sharedNumber), sharedMismatch("T-A"))
}

// TestShopOrderShared_Deadline は、1件ずつは期限の内に読めても、照らし合わせ全体の期限を過ぎたら、保存せずに返すことを確かめます
// （TC-130 の全体の期限。R15-7）。
// 不変条件: SHOP-INV-66
func TestShopOrderShared_Deadline(t *testing.T) {
	s := newSharedShopHooks(t, func(h *shop.TestHooks) { h.CompareDeadline = 300 * time.Millisecond })
	s.stripe.set(func(f *fakeStripe) { f.readDelay = 200 * time.Millisecond })
	s.refusedEdit(s.admin, s.b, editForm("paid", "shipped", sharedYamato, "", sharedNumber), sharedUnreadable("T-A"))
	if n := s.stripe.readCount(); n != 2 {
		t.Errorf("read the addressee %d times, want 2", n)
	}
}
