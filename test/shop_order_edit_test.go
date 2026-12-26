package test

// 注文の編集（SCR-9）と、要確認を外す操作の試験（TASK-12）。

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	editNotAllowed    = `id="order-status-error">ほかの方が先に状態を変えたか、今の状態からは選べない状態です。`
	editCarrier       = `<p class="field-error" id="order-carrier-error">運送会社を選んでください。`
	editCarrierName   = `id="order-carrier-other-error">運送会社の名前を入れてください。`
	editTracking      = `id="order-tracking-error">送り状番号を入れてください。`
	editTrackingTwice = `id="order-tracking-error">同じ送り状番号が2回入っています。`
	editTrackingForm  = "送り状番号は、1行に1つ、半角の英数字と「-」で40文字まで、50個まで入れてください。"
	editRefund        = "キャンセルにしても、返金はされません。返金は Stripe の管理画面で行ってください。"
)

// orderState は、注文の編集で変わりうる、DB の値です。
type orderState struct {
	status, carrier, parcels   string
	review, shipped, updated   int64
	number                     string
	mails, events, orders, all int
}

func (e *checkoutShop) orderState(id string) orderState {
	e.t.Helper()
	var s orderState
	if err := e.run.db.QueryRow(`SELECT status, carrier, needs_review, COALESCE(shipped_at, 0), updated_at, number,
			COALESCE((SELECT group_concat(tracking_no, ',') FROM (SELECT tracking_no FROM shop_parcels WHERE order_id = o.id ORDER BY rowid)), '')
		FROM shop_orders o WHERE id = ?`, id).Scan(&s.status, &s.carrier, &s.review, &s.shipped, &s.updated, &s.number, &s.parcels); err != nil {
		e.t.Fatal(err)
	}
	s.mails, s.events, s.orders, s.all = e.count(`SELECT count(*) FROM shop_mails`), e.count(`SELECT count(*) FROM shop_stripe_events`), e.count(`SELECT count(*) FROM shop_orders`), e.count(`SELECT count(*) FROM shop_parcels`)
	return s
}

func editForm(before, status, carrier, other, tracking string) url.Values {
	return url.Values{"before": {before}, "status": {status}, "carrier": {carrier}, "carrier_other": {other}, "tracking": {tracking}}
}

func editPath(id string) string { return ordersPath + "/" + id + "/edit" }

// saved は、編集を送り、詳細へ移ったことを確かめて、開き直した詳細を返します。
func (e *checkoutShop) savedEdit(who shopAdmin, id string, values url.Values) string {
	e.t.Helper()
	w := e.postAs(who, editPath(id), values)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), ordersPath+"/"+id+"?notice=saved") {
		e.t.Fatalf("save %v = %d %q", values, w.Code, w.Header().Get("Location"))
	}
	return e.page(who, w.Header().Get("Location"))
}

// refusedEdit は、編集を送り、保存されず、何も変わらず、文が出ることを確かめて、応答を返します。
func (e *checkoutShop) refusedEdit(who shopAdmin, id string, values url.Values, wants ...string) string {
	e.t.Helper()
	before, logs := e.orderState(id), len(e.logLines("shop order updated"))
	w := e.postAs(who, editPath(id), values)
	if w.Code != http.StatusBadRequest {
		e.t.Errorf("save %v = %d, want 400", values, w.Code)
	}
	mustContain(e.t, w.Body.String(), append([]string{"<h1>注文の編集</h1>"}, wants...)...)
	if after := e.orderState(id); after != before {
		e.t.Errorf("save %v changed the order: %+v, want %+v", values, after, before)
	}
	if n := len(e.logLines("shop order updated")); n != logs {
		e.t.Errorf("save %v was logged as saved", values)
	}
	return w.Body.String()
}

// TestShopOrderEdit_Transitions は、状態×操作の表の全部の組を保存し、許す組だけが保存され、画面が許す組だけを選ばせることを確かめます
// （TC-117、TC-118 の表の部分、TC-124）。
// 不変条件: SHOP-INV-32、SHOP-INV-34
func TestShopOrderEdit_Transitions(t *testing.T) {
	statuses := []string{"paid", "making", "shipped", "handed_over", "cancelled"}
	labels := map[string]string{"paid": "支払い済み", "making": "製作中", "shipped": "発送済み", "handed_over": "受け渡し済み", "cancelled": "キャンセル"}
	allowed := map[string][]string{ // 表の「許す」。発送済みと受け渡し済みは受け取り方で決まる
		"paid": {"making", "shipped", "handed_over", "cancelled"}, "making": {"paid", "shipped", "handed_over", "cancelled"},
		"shipped": {"paid", "making", "cancelled"}, "handed_over": {"paid", "making", "cancelled"}, "cancelled": {"paid", "making"},
	}
	for _, method := range []string{"宅配便", "手渡し"} {
		t.Run(method, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{})
			admin := e.session("admin")
			wrong, end := "handed_over", "shipped" // この受け取り方で選べない状態と、終わりの状態
			if method == "手渡し" {
				wrong, end = end, wrong
			}
			for _, from := range statuses {
				if from == wrong {
					continue
				}
				id := e.seedOrder(orderSeed{number: "T-" + strings.ToUpper(from), status: from, method: method})
				reset := func() {
					if _, err := e.run.db.Exec(`UPDATE shop_orders SET status = ?, shipped_at = NULL WHERE id = ?`, from, id); err != nil {
						t.Fatal(err)
					}
				}
				page := e.page(admin, editPath(id))
				for _, to := range append(slices.Clone(statuses), "pending", "") {
					reset()
					form := editForm(from, to, "ヤマト運輸", "", "1111-2222-3333")
					ok := to == from || (slices.Contains(allowed[from], to) && to != wrong)
					if got := strings.Contains(page, `name="status" value="`+to+`"`); got != ok {
						t.Errorf("%s: the page offers %q = %v, want %v", from, to, got, ok)
					}
					if ok {
						mustContain(t, e.savedEdit(admin, id, form), "保存しました。", `<th scope="row">状態</th><td>`+labels[to]+`</td>`)
						if got := e.orderState(id).status; got != to {
							t.Errorf("%s to %s saved %s", from, to, got)
						}
						mustContain(t, e.page(admin, ordersPath+"?f=1&status="+to), "T-"+strings.ToUpper(from))
						continue
					}
					want := editNotAllowed
					if to == wrong && (from == "paid" || from == "making") {
						want = "この受け取り方の注文は、「" + labels[wrong] + "」にできません。「" + labels[end] + "」を選んでください。"
					}
					e.refusedEdit(admin, id, form, want)
				}
			}
		})
	}
}

// TestShopOrderEdit_StaleStatus は、開いた後にほかの人が状態を変えていたら保存せず、今の状態から選び直せることを確かめます（TC-118）。
// 不変条件: SHOP-INV-32
func TestShopOrderEdit_StaleStatus(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE", status: "making"})
	for _, before := range []string{"paid", "", "x"} {
		body := e.refusedEdit(admin, id, editForm(before, "cancelled", "", "", "1234"), editNotAllowed, "今の状態は「製作中」です。", `name="before" value="making"`, `value="making" checked`, ">1234</textarea>")
		mustNotContain(t, body, `value="cancelled" checked`)
	}
	// 状態を変えない保存でも、前の状態が違えば受けない
	e.refusedEdit(admin, id, editForm("paid", "making", "ヤマト運輸", "", ""), editNotAllowed)
}

// TestShopOrderEdit_AtTheSameTime は、同じ注文を開いた人たちが同時に保存しても、1人の分だけが保存されることを確かめます（DD-6）。
// 不変条件: SHOP-INV-32
func TestShopOrderEdit_AtTheSameTime(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	var who []shopAdmin
	for range 4 {
		who = append(who, e.session("admin"))
	}
	for i := range 15 {
		id := e.seedOrder(orderSeed{number: "T-" + itoa(int64(i))})
		codes := make([]int, len(who))
		start, done := make(chan struct{}), sync.WaitGroup{}
		for n, to := range []string{"making", "cancelled", "shipped", "making"} {
			done.Go(func() {
				<-start
				codes[n] = e.postAs(who[n], editPath(id), editForm("paid", to, "ヤマト運輸", "", "N-"+itoa(int64(n)))).Code
			})
		}
		close(start)
		done.Wait()
		slices.Sort(codes)
		if !slices.Equal(codes, []int{http.StatusSeeOther, http.StatusBadRequest, http.StatusBadRequest, http.StatusBadRequest}) {
			t.Fatalf("codes = %v, want one saved", codes)
		}
		if n := e.count(`SELECT count(*) FROM shop_parcels WHERE order_id = ?`, id); n != 1 {
			t.Fatalf("%d parcels, want 1", n)
		}
	}
}

// TestShopOrderEdit_PendingIsMissing は、決済待ちの注文の編集と要確認を外す経路が、注文が無いときと同じ 404 で、何も変えないことを確かめます
// （TC-118、Q-38）。
func TestShopOrderEdit_PendingIsMissing(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-PENDING", status: "pending", review: true})
	before := e.orderState(id)
	missing := e.getAs(admin, editPath("999999")).Body.String()
	for _, path := range []string{id, "999999", "0", "x"} {
		w := e.getAs(admin, editPath(path))
		if w.Code != http.StatusNotFound || w.Body.String() != missing {
			t.Errorf("GET edit %s = %d %q", path, w.Code, w.Body.String())
		}
		for _, values := range []url.Values{editForm("pending", "paid", "", "", ""), editForm("pending", "pending", "", "", "")} {
			if w := e.postAs(admin, editPath(path), values); w.Code != http.StatusNotFound {
				t.Errorf("POST edit %s = %d", path, w.Code)
			}
		}
		if w := e.postAs(admin, ordersPath+"/"+path+"/review", url.Values{}); w.Code != http.StatusNotFound {
			t.Errorf("POST review %s = %d", path, w.Code)
		}
	}
	if after := e.orderState(id); after != before {
		t.Errorf("changed to %+v, want %+v", after, before)
	}
	if n := len(e.logLines("shop order updated")); n != 0 {
		t.Errorf("logged %d updates", n)
	}
}

// TestShopOrderEdit_ShippingFields は、住所の要る注文を発送済みにするのに、運送会社と送り状番号が要ることを確かめます（TC-122、TC-123、TC-127）。
// 不変条件: SHOP-INV-33、SHOP-INV-66
// ユースケース: UC-SHOP-6
func TestShopOrderEdit_ShippingFields(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	body := e.refusedEdit(admin, id, editForm("paid", "shipped", "", "", "1111-2222-3333"), editCarrier, `value="shipped" checked`, ">1111-2222-3333</textarea>")
	mustNotContain(t, body, editTracking)
	for _, blank := range []string{"", "  ", " \r\n　\r\n"} {
		body := e.refusedEdit(admin, id, editForm("paid", "shipped", "ヤマト運輸", "", blank), editTracking, `value="ヤマト運輸" checked`)
		mustNotContain(t, body, editCarrier)
	}
	e.refusedEdit(admin, id, editForm("paid", "shipped", "", "", ""), editCarrier, editTracking)

	detail := e.savedEdit(admin, id, editForm("paid", "shipped", "ヤマト運輸", "", "1111-2222-3333\r\n"))
	mustContain(t, detail, "<td>発送済み</td>", "<td>ヤマト運輸</td>", `<th scope="row">送り状番号</th><td>1111-2222-3333</td>`)
	if s := e.orderState(id); s.shipped != e.now.Unix() || s.updated != e.now.Unix() {
		t.Errorf("shipped_at %d, updated_at %d, want %d", s.shipped, s.updated, e.now.Unix())
	}
	// 発送済みのまま欄を空にすることもできない
	e.refusedEdit(admin, id, editForm("shipped", "shipped", "ヤマト運輸", "", ""), editTracking)

	two := e.seedOrder(orderSeed{number: "T-TWO", status: "making"})
	detail = e.savedEdit(admin, two, editForm("making", "shipped", "ヤマト運輸", "", "4444-5555-6666\n\n１１１１－２２２２－３３３３"))
	mustContain(t, detail, `<th scope="row">送り状番号（2個口）</th><td>4444-5555-6666<br>1111-2222-3333</td>`)
	// 開き直した編集の画面に、今の値が入っている
	mustContain(t, e.page(admin, editPath(two)), `value="shipped" checked`, `value="ヤマト運輸" checked`, ">4444-5555-6666\n1111-2222-3333</textarea>")
}

// TestShopOrderEdit_FieldsWithoutShipping は、発送済みにしない間も運送会社と送り状番号を先に保存でき、空のままでも保存できることを確かめます（AC-39）。
func TestShopOrderEdit_FieldsWithoutShipping(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	e.savedEdit(admin, id, editForm("paid", "making", "", "", ""))
	mustContain(t, e.savedEdit(admin, id, editForm("making", "making", "佐川急便", "", "1234")), "<td>製作中</td>", "<td>佐川急便</td>", "<td>1234</td>")
	if s := e.orderState(id); s.shipped != 0 {
		t.Errorf("shipped_at = %d", s.shipped)
	}
	e.savedEdit(admin, id, editForm("making", "making", "佐川急便", "", ""))
	if s := e.orderState(id); s.parcels != "" {
		t.Errorf("parcels = %q, want none", s.parcels)
	}
}

// TestShopOrderEdit_TrackingNumbers は、送り状番号の形と、同じ注文の中の重なりを確かめます（TC-126）。
// 不変条件: SHOP-INV-66
func TestShopOrderEdit_TrackingNumbers(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	for _, twice := range []string{"1111-2222\n1111-2222", "1111-2222\n１１１１－２２２２", "AB12\n3333\nＡＢ１２", "AB12\nab12", " 1111 \n1111"} {
		e.refusedEdit(admin, id, editForm("paid", "shipped", "ヤマト運輸", "", twice), editTrackingTwice)
	}
	// 日本語の入力と写し取りで混ざる横棒は半角に、英字は大文字にそろえる。空白で2つ並んだ番号は、つながずに拒む
	for _, dash := range []string{"-", "－", "−", "‐", "‑", "–", "—", "―", "ー", "ｰ"} {
		mustContain(t, e.savedEdit(admin, id, editForm("paid", "paid", "ヤマト運輸", "", "ab"+dash+"12")), "<td>AB-12</td>")
	}
	var many []string
	for i := range 51 {
		many = append(many, "N-"+itoa(int64(i)))
	}
	for _, bad := range []string{strings.Repeat("1", 41), "1111 2222", "1111　2222", "番号1", "1111_2222", "1111\x002222", "<b>", strings.Join(many, "\n")} {
		body := e.refusedEdit(admin, id, editForm("paid", "shipped", "ヤマト運輸", "", bad), editTrackingForm)
		mustNotContain(t, body, "<b>")
	}
	e.savedEdit(admin, id, editForm("paid", "making", "ヤマト運輸", "", strings.Repeat("1", 40)+"\n"+strings.Join(many[:49], "\n")))
	if n := e.count(`SELECT count(*) FROM shop_parcels`); n != 50 {
		t.Errorf("%d parcels, want 50", n)
	}
}

// TestShopOrderEdit_Carriers は、一覧の5社と「その他」の名前を保存でき、一覧に無い値と空の名前を保存しないことを確かめます（TC-134、TC-135）。
// 不変条件: SHOP-INV-68
func TestShopOrderEdit_Carriers(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	carriers := []string{"ヤマト運輸", "佐川急便", "日本郵便", "西濃運輸", "福山通運"}
	page := e.page(admin, editPath(id))
	if n := strings.Count(page, `type="radio"`) - strings.Count(page, `name="status"`); n != 6 || strings.Contains(page, `name="carrier" value="ヤマト運輸" checked`) {
		t.Errorf("the page has %d carriers or a carrier chosen already", n)
	}
	for _, name := range carriers {
		mustContain(t, page, `name="carrier" value="`+name+`"`)
		// ほかを選んだときは、「その他」の名前を使わない
		body := e.savedEdit(admin, id, editForm("paid", "paid", name, "使わない名前", "1234"))
		mustContain(t, body, "<td>"+name+"</td>")
		mustNotContain(t, body, "使わない名前")
	}
	mustContain(t, e.savedEdit(admin, id, editForm("paid", "paid", "other", " 試験運送 ", "1234")), "<td>試験運送</td>")
	mustContain(t, e.page(admin, editPath(id)), `name="carrier" value="other" checked`, `value="試験運送"`)
	for _, blank := range []string{"", "  ", "　"} {
		e.refusedEdit(admin, id, editForm("paid", "paid", "other", blank, "1234"), editCarrierName, `value="other" checked`)
	}
	for _, bad := range []string{strings.Repeat("あ", 41), "試験\n運送", "試験\x07運送"} {
		e.refusedEdit(admin, id, editForm("paid", "paid", "other", bad, "1234"), "運送会社の名前は、1〜40文字で、改行を含めずに入れてください。")
	}
	e.refusedEdit(admin, id, editForm("paid", "paid", "ヤマト", "", "1234"), editCarrier)
}

// TestShopOrderEdit_HandOver は、手渡しの注文の編集の画面に運送会社と送り状番号の欄が無く、送られても保存しないことを確かめます（SCR-9）。
// 不変条件: SHOP-INV-34
func TestShopOrderEdit_HandOver(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-HAND", method: "手渡し"})
	mustContain(t, e.page(admin, ordersPath+"/"+id), `href="`+editPath(id)+`" class="btn btn-primary">状態を編集する</a>`)
	page := e.page(admin, editPath(id))
	mustContain(t, page, "T-HAND", "試験の手袋 × 1", "<td>手渡し</td>", editRefund)
	mustNotContain(t, page, "運送会社", "送り状番号", `name="tracking"`)
	e.savedEdit(admin, id, editForm("paid", "handed_over", "ヤマト運輸", "", "1234"))
	if s := e.orderState(id); s.carrier != "" || s.parcels != "" || s.shipped != 0 || s.status != "handed_over" {
		t.Errorf("saved %+v", s)
	}
}

// TestShopOrderEdit_ShippedOnce は、発送済みのまま送り状番号を直しても発送の時刻が変わらず、戻して発送し直すと新しい時刻になることを確かめます
// （TC-72、DD-6）。
// 不変条件: SHOP-INV-65
func TestShopOrderEdit_ShippedOnce(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	e.savedEdit(admin, id, editForm("paid", "shipped", "ヤマト運輸", "", "1111"))
	first := e.orderState(id)
	e.now = e.now.Add(time.Hour)
	e.savedEdit(admin, id, editForm("shipped", "shipped", "佐川急便", "", "2222"))
	s := e.orderState(id)
	if s.status != "shipped" || s.shipped != first.shipped || s.parcels != "2222" || s.carrier != "佐川急便" || s.updated != e.now.Unix() || s.mails != 0 {
		t.Errorf("saved %+v after %+v", s, first)
	}
	e.savedEdit(admin, id, editForm("shipped", "making", "佐川急便", "", "2222"))
	if s := e.orderState(id); s.shipped != 0 || s.parcels != "2222" {
		t.Errorf("back to making: %+v", s)
	}
	e.savedEdit(admin, id, editForm("making", "shipped", "佐川急便", "", "2222"))
	if s := e.orderState(id); s.shipped != e.now.Unix() {
		t.Errorf("shipped again at %d, want %d", s.shipped, e.now.Unix())
	}
}

// TestShopOrderEdit_NothingChanged は、同じ値の保存が何も書かず、記録もしないことを確かめます（状態×操作の表の「変えない」）。
func TestShopOrderEdit_NothingChanged(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE", status: "making", carrier: "ヤマト運輸", parcels: []string{"1", "2"}})
	before := e.orderState(id)
	e.now = e.now.Add(time.Hour)
	e.savedEdit(admin, id, editForm("making", "making", "ヤマト運輸", "", "1\n2"))
	if after := e.orderState(id); after != before {
		t.Errorf("changed to %+v, want %+v", after, before)
	}
	if n := len(e.logLines("shop order updated")); n != 0 {
		t.Errorf("logged %d updates", n)
	}
}

// TestShopOrderEdit_FocusesTheFirstError は、保存できなかった画面が、誤りのある最初の欄だけにフォーカスを置き、
// 初めに開いた画面は置かないことを確かめます（狭い幅では、誤りの欄が画面の下にあるため）。
func TestShopOrderEdit_FocusesTheFirstError(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	focused := func(body string) string {
		var ids []string
		parseHTML(t, body).walk(func(n *node) {
			if _, ok := n.attr["autofocus"]; ok {
				ids = append(ids, n.attr["id"])
			}
		})
		return strings.Join(ids, ",")
	}
	if got := focused(e.page(admin, editPath(id))); got != "" {
		t.Errorf("the page focuses %q before an error", got)
	}
	for _, c := range []struct {
		form url.Values
		want string
	}{
		{editForm("making", "shipped", "", "", ""), "order-status"},
		{editForm("paid", "handed_over", "", "", "a b"), "order-status"},
		{editForm("paid", "shipped", "", "", ""), "order-carrier"},
		{editForm("paid", "shipped", "other", "", ""), "order-carrier-other"},
		{editForm("paid", "shipped", "ヤマト運輸", "", ""), "order-tracking"},
	} {
		if got := focused(e.refusedEdit(admin, id, c.form)); got != c.want {
			t.Errorf("%v focuses %q, want %q", c.form, got, c.want)
		}
	}
}

// TestShopOrderEdit_Log は、保存ごとに決めた欄だけの1行が残り、運送会社と送り状番号が残らないことを確かめます（TC-182 の L-7）。
func TestShopOrderEdit_Log(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE", review: true})
	e.savedEdit(admin, id, editForm("paid", "shipped", "other", "試験運送", "TRACK-1\nTRACK-2"))
	if w := e.postAs(admin, ordersPath+"/"+id+"/review", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("review = %d", w.Code)
	}
	lines := e.logLines("shop order updated")
	if len(lines) != 2 {
		t.Fatalf("%d lines: %v", len(lines), lines)
	}
	mustContain(t, lines[0], "edit", "T-ONE", admin.id, "paid", "shipped", "2")
	mustContain(t, lines[1], "review", "T-ONE", admin.id, "shipped")
	mustNotContain(t, e.run.logs.String(), "TRACK-", "試験運送")
}

// TestShopOrderEdit_ClearReview は、要確認を外すと印が一覧と詳細から消え、状態は変わらず、もう一度送っても何も起きないことを確かめます（TC-137）。
func TestShopOrderEdit_ClearReview(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE", review: true})
	detail := e.page(admin, ordersPath+"/"+id)
	mustContain(t, detail, "お届け先を確かめたら、要確認を外してください。", `action="`+ordersPath+"/"+id+`/review"`, "要確認を外す</button>")
	mustContain(t, e.page(admin, ordersPath), "<strong>要確認</strong>")
	for range 2 {
		w := e.postAs(admin, ordersPath+"/"+id+"/review", url.Values{})
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != ordersPath+"/"+id+"?notice=reviewed" {
			t.Fatalf("review = %d %q", w.Code, w.Header().Get("Location"))
		}
	}
	detail = e.page(admin, ordersPath+"/"+id+"?notice=reviewed")
	mustContain(t, detail, "要確認を外しました。", `<th scope="row">要確認</th><td>なし</td>`, "<td>支払い済み</td>")
	mustNotContain(t, detail, "alert-warning", "要確認を外す</button>")
	mustNotContain(t, e.page(admin, ordersPath), "<strong>要確認</strong>")
	if s := e.orderState(id); s.status != "paid" || s.review != 0 {
		t.Errorf("saved %+v", s)
	}
	if n := len(e.logLines("shop order updated")); n != 1 {
		t.Errorf("logged %d updates, want 1", n)
	}
}

// TestShopOrderEdit_Roles は、編集と要確認を外す経路が、設定で開くことにした役割だけに開き、開けない人の要求で何も変わらないことを確かめます
// （TC-119・TC-120 の編集の部分）。
// 不変条件: SHOP-INV-31
func TestShopOrderEdit_Roles(t *testing.T) {
	for _, c := range []struct {
		setting   string
		siteAdmin bool
	}{{"", false}, {"admin,site_admin", true}} {
		t.Run("roles="+c.setting, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ORDER_ROLES": c.setting}})
			id := e.seedOrder(orderSeed{number: "T-ONE", review: true})
			for _, who := range []struct {
				name string
				s    shopAdmin
				ok   bool
			}{{"anonymous", shopAdmin{}, false}, {"user", e.session("user"), false}, {"site_admin", e.session("site_admin"), c.siteAdmin}, {"admin", e.session("admin"), true}} {
				before := e.orderState(id)
				page := e.getAs(who.s, editPath(id))
				if (page.Code == http.StatusOK) != who.ok || strings.Contains(page.Body.String(), "T-ONE") != who.ok {
					t.Errorf("%s: GET edit = %d", who.name, page.Code)
				}
				review := e.postAs(who.s, ordersPath+"/"+id+"/review", url.Values{})
				edit := e.postAs(who.s, editPath(id), editForm(before.status, map[string]string{"paid": "making", "making": "paid"}[before.status], "", "", ""))
				moved := strings.HasPrefix(edit.Header().Get("Location"), ordersPath) && strings.HasPrefix(review.Header().Get("Location"), ordersPath)
				if changed := e.orderState(id) != before; moved != who.ok || changed != who.ok {
					t.Errorf("%s: edit = %d, review = %d, changed %v", who.name, edit.Code, review.Code, changed)
				}
			}
			// CSRF の値の無い要求は受けない
			before, admin := e.orderState(id), e.session("admin")
			admin.csrf = "x"
			for _, path := range []string{editPath(id), ordersPath + "/" + id + "/review"} {
				if w := e.postAs(admin, path, editForm(before.status, "cancelled", "", "", "")); w.Code != http.StatusForbidden {
					t.Errorf("%s without the token = %d", path, w.Code)
				}
			}
			if after := e.orderState(id); after != before {
				t.Errorf("changed to %+v", after)
			}
		})
	}
}

// TestShopOrderEdit_NotStored は、注文の画面の応答をキャッシュさせず、form-action を足さないことを確かめます（TC-91 の注文の部分）。
func TestShopOrderEdit_NotStored(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	for _, path := range []string{ordersPath, ordersPath + "/" + id, editPath(id)} {
		h := e.getAs(admin, path).Header()
		if !strings.HasPrefix(h.Get("Cache-Control"), "no-store") {
			t.Errorf("%s: Cache-Control = %q", path, h.Get("Cache-Control"))
		}
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") && !strings.HasSuffix(csp, "form-action 'self'") {
			t.Errorf("%s: CSP = %q", path, csp)
		}
	}
}

// TestShopThanks_AfterTheOrderMoved は、支払いから1日の内に発送・受け渡し・キャンセルした注文の完了の案内が、これからの流れを出さず、
// 今の状態を伝えることを確かめます（SCR-4、TASK-10 の V-2）。
// 不変条件: SHOP-INV-59
func TestShopThanks_AfterTheOrderMoved(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_SHIPMENT_MAIL": "on"}})
	b := e.browser()
	b.add(e.it.A, "1")
	_, form := b.ready("1", "13")
	form.Set("consent", "1")
	if w := b.checkout(form); w.Code != http.StatusSeeOther {
		t.Fatalf("checkout = %d", w.Code)
	}
	number := e.orderNumber("cs_test_1")
	e.completed("evt_1", "cs_test_1", http.StatusOK)
	flow := []string{thanksShip, thanksShipMail, thanksAcceptMail, "この後の流れ"}
	for _, c := range []struct {
		status, head, want string
	}{
		{"shipped", thanksPaidHead, "ご注文の商品は発送しました。"},
		{"handed_over", thanksPaidHead, "ご注文の商品はお渡ししました。"},
		{"cancelled", "<h1>ご注文はキャンセルになりました</h1>", "このご注文はキャンセルになりました。"},
	} {
		if _, err := e.run.db.Exec(`UPDATE shop_orders SET status = ?`, c.status); err != nil {
			t.Fatal(err)
		}
		body := b.thanks("cs_test_1")
		mustContain(t, body, c.head, c.want, "ご注文番号: <strong>"+number+"</strong>")
		mustNotContain(t, body, flow...)
		if c.status == "cancelled" {
			mustNotContain(t, body, "ありがとうございます")
		}
	}
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET status = 'making'`); err != nil {
		t.Fatal(err)
	}
	mustContain(t, b.thanks("cs_test_1"), thanksPaidHead, thanksShip, "この後の流れ")
}

// TestShopOrderEdit_RefundNoteIsNextToTheChoice は、返金されないことの注意が、キャンセルを選べるときだけ、状態の組の説明として出ることを
// 確かめます（SCR-9、Q-66）。
func TestShopOrderEdit_RefundNoteIsNextToTheChoice(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	for status, want := range map[string]bool{"paid": true, "making": true, "shipped": true, "cancelled": false} {
		id := e.seedOrder(orderSeed{number: "T-" + strings.ToUpper(status), status: status})
		var notes []string
		parseHTML(t, e.page(admin, editPath(id))).walk(func(n *node) {
			if n.name == "p" && strings.Contains(n.textContent(), editRefund) {
				notes = append(notes, n.attr["id"])
			}
		})
		if got := strings.Join(notes, ","); (want && got != "order-status-hint") || (!want && got != "") {
			t.Errorf("%s: the note is in %q", status, got)
		}
	}
}

// TestShopOrders_StripeLink は、詳細に、その支払いを Stripe の管理画面で開くリンクが、本番とテストの別に合わせて出ることと、
// 支払いの識別子が無いか形が違う注文には出ないことを確かめます（SCR-8、Q-67）。
func TestShopOrders_StripeLink(t *testing.T) {
	e := newCheckoutShop(t, checkoutOpts{})
	admin := e.session("admin")
	id := e.seedOrder(orderSeed{number: "T-ONE"})
	for _, c := range []struct{ session, intent, want string }{
		{"cs_test_a1", "pi_3Abc", "https://dashboard.stripe.com/test/payments/pi_3Abc"},
		{"cs_live_a1", "pi_3Abc", "https://dashboard.stripe.com/payments/pi_3Abc"},
		{"cs_live_a1", "", ""},
		{"cs_live_a1", "pi_3/../x", ""},
	} {
		if _, err := e.run.db.Exec(`UPDATE shop_orders SET stripe_session_id = ?, stripe_payment_intent_id = NULLIF(?, '') WHERE id = ?`, c.session, c.intent, id); err != nil {
			t.Fatal(err)
		}
		body := e.page(admin, ordersPath+"/"+id)
		if c.want == "" {
			mustNotContain(t, body, "dashboard.stripe.com")
			continue
		}
		mustContain(t, body, `<a href="`+c.want+`" target="_blank" rel="noopener noreferrer">Stripe でこの支払いを開く（新しいタブで開きます）</a>`)
	}
}
