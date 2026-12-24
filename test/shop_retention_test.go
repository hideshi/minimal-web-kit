package test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/internal/store"
)

// カートと注文の記録の保持（TASK-17）の試験。

const retentionDays = 30

// agedOrder は、最後の更新が age 前の注文です。
func (e *checkoutShop) agedOrder(o orderSeed, age time.Duration) string {
	e.t.Helper()
	id := e.seedOrder(o)
	if _, err := e.run.db.Exec(`UPDATE shop_orders SET updated_at = ? WHERE id = ?`, e.now.Add(-age).Unix(), id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func newRetentionShop(t *testing.T, days string) *checkoutShop {
	t.Helper()
	e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ORDER_RETENTION_DAYS": days}})
	e.sweep() // 起動の時の片づけ。注文は次の回から消す（Q-81）
	return e
}

// TestShopRetention_NothingIsRemovedAtStart は、起動の時の片づけでは注文を消さず、日数と対象の件数を記録に出し、次の回から消すことを
// 確かめます（TC-266）。日数を打ち間違えても、消える前に気づけるようにするためです。
// 不変条件: SHOP-INV-49
func TestShopRetention_NothingIsRemovedAtStart(t *testing.T) {
	for _, c := range []struct {
		name string
		old  int
		want string
	}{
		{"対象がある", 2, "level=WARN msg=\"shop retention\" days=30 due=2"},
		{"対象が無い", 0, "level=INFO msg=\"shop retention\" days=30 due=0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCheckoutShop(t, checkoutOpts{env: map[string]string{"SHOP_ORDER_RETENTION_DAYS": "30"}})
			for i := range c.old {
				e.agedOrder(orderSeed{number: "T-OLD" + itoa(int64(i)), status: "shipped"}, 31*24*time.Hour)
			}
			// 対象でない注文は、件数に入れない
			e.agedOrder(orderSeed{number: "T-REVIEW", status: "shipped", review: true}, 31*24*time.Hour)
			e.agedOrder(orderSeed{number: "T-PAID"}, 31*24*time.Hour)
			e.agedOrder(orderSeed{number: "T-NEW", status: "shipped"}, 30*24*time.Hour)
			e.sweep()
			if n := e.count(`SELECT count(*) FROM shop_orders`); n != c.old+3 {
				t.Errorf("%d orders after the start, want %d", n, c.old+3)
			}
			if l := e.logLines("shop retention"); len(l) != 1 || !strings.Contains(l[0], c.want) {
				t.Errorf("the log = %q, want one line with %q", l, c.want)
			}
			e.sweep()
			if n := e.count(`SELECT count(*) FROM shop_orders`); n != 3 {
				t.Errorf("%d orders after the next run, want 3", n)
			}
			if l := e.logLines("shop retention"); len(l) != 1 {
				t.Errorf("the notice is repeated: %q", l)
			}
		})
	}
}

// TestShopRetention_RemovesOldFinishedOrders は、保持の日数を過ぎた終わった状態の注文だけが、明細・送り状番号・送信の行ごと消え、
// 一覧と詳細に出ないことを確かめます（TC-177、TC-178、E2E-8）。
// 不変条件: SHOP-INV-48、SHOP-INV-49
func TestShopRetention_RemovesOldFinishedOrders(t *testing.T) {
	e := newRetentionShop(t, "30")
	admin := e.session("admin")
	limit := retentionDays * 24 * time.Hour
	var gone, kept []string
	for _, status := range []string{"shipped", "handed_over", "cancelled"} {
		for i, c := range []struct {
			age  time.Duration
			keep bool
		}{{limit + time.Second, false}, {limit, true}, {limit - time.Minute, true}} {
			o := orderSeed{number: "T-" + strings.ToUpper(strings.ReplaceAll(status, "_", "")) + itoa(int64(i)), status: status, mail: "sent", carrier: "ヤマト運輸", parcels: []string{"N-" + status + itoa(int64(i))}}
			id := e.agedOrder(o, c.age)
			if c.keep {
				kept = append(kept, id)
			} else {
				gone = append(gone, id)
			}
		}
	}
	// 終わっていない注文と、要確認の注文は、古くても残す
	old := 100 * 24 * time.Hour
	for _, o := range []orderSeed{{number: "T-PENDING", status: "pending"}, {number: "T-PAID"}, {number: "T-MAKING", status: "making"}, {number: "T-REVIEW", review: true}, {number: "T-SHIPREVIEW", status: "shipped", review: true}} {
		kept = append(kept, e.agedOrder(o, old))
	}
	e.sweep()
	for _, id := range gone {
		if n := e.count(`SELECT count(*) FROM shop_orders WHERE id = ?`, id); n != 0 {
			t.Errorf("order %s is left", id)
		}
		if w := e.getAs(admin, orderDetailPath(id)); w.Code != http.StatusNotFound {
			t.Errorf("detail of the removed order = %d", w.Code)
		}
		for _, table := range []string{"shop_order_lines", "shop_parcels", "shop_mails"} {
			if n := e.count(`SELECT count(*) FROM `+table+` WHERE order_id = ?`, id); n != 0 {
				t.Errorf("%s has %d rows of the removed order", table, n)
			}
		}
	}
	for _, id := range kept {
		if n := e.count(`SELECT count(*) FROM shop_orders WHERE id = ?`, id); n != 1 {
			t.Errorf("order %s is removed", id)
		}
	}
	body := e.page(admin, ordersPath+"?f=1&status=shipped&status=handed_over&status=cancelled")
	mustContain(t, body, "T-SHIPPED1", "T-HANDEDOVER1", "T-CANCELLED1", "T-SHIPREVIEW")
	mustNotContain(t, body, "T-SHIPPED0", "T-HANDEDOVER0", "T-CANCELLED0")
	lines := e.logLines("shop sweep")
	if len(lines) != 1 || !strings.Contains(lines[0], " purged=3 ") {
		t.Fatalf("L-13 = %q, want one line with purged=3", lines)
	}
	mustNotContain(t, lines[0], "T-", "N-")
	e.sweep()
	if n := len(e.logLines("shop sweep")); n != 1 {
		t.Errorf("%d sweep lines after an idle run, want 1", n)
	}
}

// TestShopRetention_RemovesInBatches は、1回に消すのは古い順に500件までで、残りを次の回に消すことを確かめます（TC-265）。
// 不変条件: SHOP-INV-49
func TestShopRetention_RemovesInBatches(t *testing.T) {
	e := newRetentionShop(t, "30")
	old := e.now.Add(-31 * 24 * time.Hour).Unix()
	if _, err := e.run.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 501)
		INSERT INTO shop_orders (number, status, method_name, needs_address, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, paid_at, updated_at)
		SELECT 'B-' || i, 'cancelled', '手渡し', 0, 1, 0, 1, 'cs_b_' || i, 0, 0, 0, 0, ? - i FROM n`, old); err != nil {
		t.Fatal(err)
	}
	e.sweep()
	if n, newest := e.count(`SELECT count(*) FROM shop_orders`), e.count(`SELECT count(*) FROM shop_orders WHERE number = 'B-1'`); n != 1 || newest != 1 {
		t.Errorf("%d left (the newest %d), want only the newest", n, newest)
	}
	e.sweep()
	if n := e.count(`SELECT count(*) FROM shop_orders`); n != 0 {
		t.Errorf("%d left after the second run", n)
	}
}

// TestShopRetention_OffByDefault は、保持の日数を設定しなければ、どの注文も自動で消さないことを確かめます（TC-179）。
// 不変条件: SHOP-INV-48
func TestShopRetention_OffByDefault(t *testing.T) {
	e := newRetentionShop(t, "")
	for _, status := range []string{"shipped", "handed_over", "cancelled"} {
		e.agedOrder(orderSeed{number: "T-" + status, status: status}, 1000*24*time.Hour)
	}
	e.sweep()
	if n := e.count(`SELECT count(*) FROM shop_orders`); n != 3 {
		t.Errorf("%d orders, want 3", n)
	}
	if n := len(e.logLines("shop sweep")) + len(e.logLines("shop retention")); n != 0 {
		t.Errorf("%d sweep lines, want 0", n)
	}
}

// TestShopRetention_InvalidDaysDoNotStart は、保持の日数が1以上の整数でなければ起動しないことを確かめます（TC-175）。
// 大きすぎる値は、時刻の計算があふれて全部の注文が「古い」になるので、受けない。
// 不変条件: SHOP-INV-49
func TestShopRetention_InvalidDaysDoNotStart(t *testing.T) {
	for _, v := range []string{"0", "-1", "abc", "1.5", "+5", " 30", "30d", "36501", "106751991167301", "99999999999999999999"} {
		_, logs, err := startShop(t, shopStart{env: map[string]string{"SHOP_ORDER_RETENTION_DAYS": v}})
		// 起動した人が見るのはログだけなので、どの設定かをログにも出す
		if !strings.Contains(logs, "shop config invalid") || !strings.Contains(logs, "SHOP_ORDER_RETENTION_DAYS") {
			t.Errorf("%q: the log does not name the setting:\n%s", v, logs)
		}
		if err == nil || !strings.Contains(err.Error(), "config_invalid") || !strings.Contains(err.Error(), "SHOP_ORDER_RETENTION_DAYS") {
			t.Errorf("%q: error = %v, want config_invalid naming the setting", v, err)
		}
	}
	for _, v := range []string{"", "1", "36500"} {
		if _, _, err := startShop(t, shopStart{env: map[string]string{"SHOP_ORDER_RETENTION_DAYS": v}}); err != nil {
			t.Errorf("%q did not start: %v", v, err)
		}
	}
}

// TestShopRetention_EditAndRemovalTogether は、編集で戻す保存と保持の削除が重なったとき、先に通った方で決まることを確かめます（TC-180）。
// 不変条件: SHOP-INV-49
func TestShopRetention_EditAndRemovalTogether(t *testing.T) {
	s := newSharedShopEnv(t, map[string]string{"SHOP_ORDER_RETENTION_DAYS": "30"})
	s.sweep() // 起動の時の片づけ
	old := 31 * 24 * time.Hour
	back := editForm("shipped", "making", "ヤマト運輸", "", "N-1")

	// 削除が先: 保存は受けず、注文は戻らない
	first := s.agedOrder(orderSeed{number: "T-FIRST", status: "shipped", carrier: "ヤマト運輸", parcels: []string{"N-1"}}, old)
	s.hook = func() { s.hook = nil; s.sweep() }
	if w := s.postAs(s.admin, editPath(first), back); w.Code != http.StatusNotFound {
		t.Errorf("save after the removal = %d, want 404", w.Code)
	}
	if n := s.count(`SELECT count(*) FROM shop_orders WHERE id = ?`, first) + s.count(`SELECT count(*) FROM shop_parcels WHERE order_id = ?`, first); n != 0 {
		t.Errorf("%d rows of the removed order", n)
	}

	// 保存が先: 終わった状態でなくなり、消えない
	second := s.agedOrder(orderSeed{number: "T-SECOND", status: "shipped", carrier: "ヤマト運輸", parcels: []string{"N-1"}}, old)
	s.savedEdit(s.admin, second, back)
	s.sweep()
	if st := s.orderState(second); st.status != "making" {
		t.Errorf("status = %s, want making", st.status)
	}
}

// TestShopCart_GoneAfterThirtyDays は、最後の利用から30日を過ぎたカートだけが消え、前の Cookie で来ても戻らないことを確かめます
// （TC-21 の (2)、TC-22）。
// 不変条件: SHOP-INV-9
func TestShopCart_GoneAfterThirtyDays(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	limit := store.MaxSessionAgeSec * time.Second
	add := func(idle time.Duration) *shopBrowser {
		b := e.browser()
		b.add(a, "1")
		if _, err := e.run.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, time.Now().Add(-idle).Unix(), sessionHash(b.cookie.Value)); err != nil {
			t.Fatal(err)
		}
		return b
	}
	gone, near, other := add(limit+time.Second), add(limit-time.Minute), add(0)
	if _, err := e.run.core.PurgeExpiredSessions(t.Context(), limit); err != nil {
		t.Fatal(err)
	}
	if len(gone.lines()) != 0 || near.lines()[a] != 1 || other.lines()[a] != 1 || e.allLines() != 2 {
		t.Errorf("lines: gone %v, near %v, other %v", gone.lines(), near.lines(), other.lines())
	}
	w := gone.get("/cart")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "cart-fields") || e.allLines() != 2 {
		t.Errorf("the old cookie brought the cart back: %d", w.Code)
	}
}

// TestShopCart_UseExtendsTheCookie は、カートを開く・入れる・直すたびに、同じ Cookie の期限が30日に延びることを確かめます（TC-264）。
// 不変条件: SHOP-INV-9
func TestShopCart_UseExtendsTheCookie(t *testing.T) {
	e := newShopCatalog(t, true)
	a, other := e.item("項目 A", url.Values{"price": {"3000"}}, true), e.item("項目 B", url.Values{"price": {"800"}}, true)
	b := e.browser()
	b.add(a, "1")
	token := b.cookie.Value
	for name, use := range map[string]func() *http.Response{
		"開く":  func() *http.Response { return b.get("/cart").Result() },
		"入れる": func() *http.Response { return b.add(other, "1").Result() },
		"直す":  func() *http.Response { return b.update(url.Values{}).Result() },
	} {
		var got []*http.Cookie
		for _, c := range use().Cookies() {
			if c.Name == "session" {
				got = append(got, c)
			}
		}
		if len(got) != 1 || got[0].Value != token || got[0].MaxAge != store.MaxSessionAgeSec || !got[0].HttpOnly {
			t.Errorf("%s: cookies %v, want the same one for 30 days", name, got)
		}
	}
}
