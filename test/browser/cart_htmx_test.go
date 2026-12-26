package browser

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/catalog"
	"minimal-web-kit/features/shop"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

// cartFixture は、カートの送料と合計を htmx で計算し直す試験（docs/plans/shop/tasks.md の TASK-22。Q-45）の構成です。
// htmx の送信は本当の Origin を付けるので、AUTH_ORIGIN と SITE_URL を試験のサーバーのオリジンにして起動する。
type cartFixture struct {
	origin       string
	cookie       *http.Cookie
	glove, stick int64
	qty          func(item int64) int
	orders       func(status string) int // その状態の注文の数
	db           *sql.DB
	shop         *shop.Feature
	// slow と fail は、カートの POST を遅らせる・500 で返す切り替えです（送信中の操作と失敗を作る。再レビューの RR-4）
	slow, fail *atomic.Bool
	// failed は、fail で 500 を返した数です（失敗の応答が返ったことを待つ。再々レビューの R3-3）
	failed *atomic.Int32
}

// newCartFixture は、試験のサーバーを起動します。override は、設定の名前と値の組で、既定の設定を差し替えます。
func newCartFixture(t *testing.T, override ...string) cartFixture {
	t.Helper()
	return newCartFixtureWith(t, nil, override...)
}

// newCartFixtureWith は、物販の試験の差し替え（時刻・乱数・Stripe の時間切れ）を入れて newCartFixture と同じものを作ります。
func newCartFixtureWith(t *testing.T, hooks *shop.TestHooks, override ...string) cartFixture {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := fmt.Sprintf("http://localhost:%d", ln.Addr().(*net.TCPAddr).Port)
	dir := t.TempDir()
	env := map[string]string{
		"AUTH_ORIGIN": origin, "AUTH_RP_ID": "localhost", "SITE_URL": origin, "SITE_NAME": "見本のサイト",
		"SHOP_STRIPE_API_BASE": "", "SHOP_STOCK_LEAD_TIME": "ご入金の確認後、5日以内に発送します。", "SHOP_LEGAL_PAGE_PATH": "/legal",
		"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_SHIPMENT_MAIL": "", "SHOP_STRIPE_CHECKOUT_HOSTS": "checkout.stripe.com",
		"SHOP_MAIL_FROM": "shop@example.test", "SHOP_SELLER_NAME": "見本の工房",
		"SHOP_SELLER_ADDRESS": "東京都見本区見本1-2-3", "SHOP_SELLER_PHONE": "03-0000-0000", "MAIL_PROVIDER": "sendgrid", "SHOP_MAIL_API_BASE": "https://mail.invalid",
	}
	for name, value := range map[string]string{"SHOP_STRIPE_SECRET_KEY_FILE": "sk_test_cart", "MAIL_API_KEY_FILE": "mailkey_sample", "SHOP_STRIPE_WEBHOOK_SECRET_FILE": "whsec_cart"} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		env[name] = file
	}
	for i := 0; i+1 < len(override); i += 2 {
		env[override[i]] = override[i+1]
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	core, err := store.NewSQLiteStore(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := features.NewRegistry()
	reg.Register(auth.NewFeature(logger))
	reg.Register(catalog.NewFeature(logger))
	sf := shop.NewFeature(logger)
	if hooks != nil {
		sf.SetTestHooks(*hooks)
	}
	reg.Register(sf)
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	slow, fail, failed := &atomic.Bool{}, &atomic.Bool{}, &atomic.Int32{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/cart" {
			if fail.Load() {
				failed.Add(1)
				http.Error(w, "試験の失敗", http.StatusInternalServerError)
				return
			}
			if slow.Load() {
				time.Sleep(800 * time.Millisecond)
			}
		}
		routes.ServeHTTP(w, r)
	})
	srv := httptest.NewUnstartedServer(handler)
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	db := core.DB()
	items := catalog.NewStore(db)
	ctx := context.Background()
	f := cartFixture{origin: origin, slow: slow, fail: fail, failed: failed, db: db, shop: sf}
	f.glove, _ = items.Save(ctx, 0, catalog.Input{Title: "試験の手袋"})
	f.stick, _ = items.Save(ctx, 0, catalog.Input{Title: "試験の棒"})
	token := "0123456789abcdef0123456789abcdef"
	sum := sha256.Sum256([]byte(token))
	for _, q := range []string{
		`INSERT INTO shop_methods (id, name, needs_address, counting, free_from_yen, sort) VALUES (1, '宅配便', 1, 'per_class', 30000, 1)`,
		`INSERT INTO shop_methods (id, name, description, needs_address, flat_yen, sort) VALUES (2, '手渡し', 'ご注文の後、メールで日時と場所をご相談します。', 0, 500, 2)`,
		`INSERT INTO shop_zones (id, name, sort) VALUES (1, '関東', 1)`,
		`INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (13, 1)`,
		`INSERT INTO shop_rates (method_id, zone_id, class_id, yen) VALUES (1, 1, 1, 800)`,
		fmt.Sprintf(`INSERT INTO shop_item_terms (item_id, price_yen) VALUES (%d, 3000), (%d, 9000)`, f.glove, f.stick),
		`INSERT INTO owners (id, created_at) VALUES ('cart-owner', 0)`,
		`INSERT INTO sessions (token_hash, owner_id, created_at, last_seen_at) VALUES ('` + hex.EncodeToString(sum[:]) + `', 'cart-owner', strftime('%s','now'), strftime('%s','now'))`,
		fmt.Sprintf(`INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('cart-owner', %d, 1, 3000, 1, 1), ('cart-owner', %d, 1, 9000, 2, 2)`, f.glove, f.stick),
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int64{f.glove, f.stick} {
		if err := items.SetPublished(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	f.cookie = &http.Cookie{Name: "session", Value: token}
	f.qty = func(item int64) int {
		var n int
		_ = db.QueryRow(`SELECT COALESCE((SELECT quantity FROM shop_cart_lines WHERE owner_id = 'cart-owner' AND item_id = ?), 0)`, item).Scan(&n)
		return n
	}
	f.orders = func(status string) int {
		var n int
		_ = db.QueryRow(`SELECT count(*) FROM shop_orders WHERE status = ?`, status).Scan(&n)
		return n
	}
	return f
}

// change は、欄の値を変え、利用者が変えたときと同じ change の出来事を起こします（選択の欄の開いた一覧はブラウザの標準の動き）。
func change(id, value string) string {
	return fmt.Sprintf(`(() => { const e = document.getElementById(%q); e.value = %q; e.dispatchEvent(new Event("change", {bubbles: true})); })()`, id, value)
}

// idle は、htmx の送信が終わっていることです（送信中は送った要素に htmx-request が付く）。
const idle = `!document.querySelector(".htmx-request")`

// headerCart は、ヘッダーの「カート」のリンクの文字です（SHOP-INV-12）。
const headerCart = `document.querySelector('header a[href="/cart"]').textContent`

const totalCell = `[...document.querySelectorAll("#cart-total th")].find(th => th.textContent === "送料").nextElementSibling.textContent`

// TestCartHTMX_RecalculatesWhenFieldsChange は、受け取り方・都道府県・数量・同意を変えると、ボタンを押さずに
// 送料と合計・要約の箱・カートの中身が差し替わり、フォーカスと同意の印が残り、読み上げの領域に合計が入ることを確かめます（TC-232）。
func TestCartHTMX_RecalculatesWhenFieldsChange(t *testing.T) {
	f := newCartFixture(t)
	b := newBrowser(t)
	b.do(t, setCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `window.htmx && document.getElementById("cart-fields")`)

	// 受け取り方を選ぶ: 住所の要る受け取り方なので、都道府県を待つ文に変わる
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	b.waitFor(t, `(`+totalCell+`) === "お届け先の都道府県を選ぶと計算します"`)
	if got := evaluate[string](t, b, `document.activeElement.name`); got != "method" {
		t.Errorf("focus after choosing a method: %q", got)
	}

	// 都道府県を選ぶ: 送料と合計が出て、要約の箱と読み上げの領域も変わり、フォーカスは都道府県の欄のまま
	b.do(t, chromedp.Focus("#cart-pref"))
	_ = evaluate[any](t, b, change("cart-pref", "13"))
	b.waitFor(t, `(`+totalCell+`) === "¥800（東京都）"`)
	b.waitFor(t, `document.getElementById("cart-status").textContent === "合計 ¥12,800（税込）・2点。送料: ¥800"`)
	if got := evaluate[string](t, b, headerCart); got != "カート 2点" {
		t.Errorf("header = %q", got)
	}
	if got := evaluate[string](t, b, `document.getElementById("cart-summary").textContent`); !strings.Contains(got, "合計 ¥12,800（税込）・2点") {
		t.Errorf("summary = %q", got)
	}
	if got := evaluate[string](t, b, focused); got != "cart-pref" {
		t.Errorf("focus after choosing a prefecture: %q", got)
	}

	// 同意に印を付けてから数量を変える: 印は残り、数量はカートに保存され、フォーカスは数量の欄に戻る
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, `document.getElementById("cart-consent") && document.getElementById("cart-consent").checked`)
	qty := fmt.Sprintf("qty-%d", f.glove)
	b.waitFor(t, idle)
	_ = evaluate[any](t, b, `document.getElementById("`+qty+`").focus()`)
	_ = evaluate[any](t, b, change(qty, "3"))
	b.waitFor(t, `document.getElementById("cart-status").textContent.startsWith("合計 ¥18,800")`)
	b.waitFor(t, `(`+focused+`) === "`+qty+`"`)
	if !evaluate[bool](t, b, `document.getElementById("cart-consent").checked`) {
		t.Error("the consent was cleared by the update")
	}
	if got := f.qty(f.glove); got != 3 {
		t.Errorf("glove quantity = %d, want 3", got)
	}
	if got := evaluate[string](t, b, headerCart); got != "カート 4点" {
		t.Errorf("header after the change = %q", got)
	}
	if strings.Contains(evaluate[string](t, b, `location.href`), "consent") {
		t.Error("the consent is in the URL")
	}

	// 0 で外すと、その行が消える。最後の行を外すと、空のカートの画面を開き直す
	_ = evaluate[any](t, b, change(qty, "0"))
	b.waitFor(t, `!document.getElementById("`+qty+`")`)
	_ = evaluate[any](t, b, change(fmt.Sprintf("qty-%d", f.stick), "0"))
	b.waitFor(t, `document.body.textContent.includes("カートに商品はありません。")`)
	if got := evaluate[string](t, b, headerCart); got != "カート" {
		t.Errorf("header of the empty cart = %q", got)
	}
	b.noErrors(t)
}

// TestCartHTMX_WorksWithoutScript は、JavaScript を止めたブラウザでも、ボタンで送料と合計が出ることを確かめます（TC-31 のブラウザでの確かめ）。
func TestCartHTMX_WorksWithoutScript(t *testing.T) {
	f := newCartFixture(t)
	b := newBrowser(t)
	b.do(t, disableScripts(), setCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `document.readyState === "complete"`)
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	_ = evaluate[any](t, b, `document.getElementById("cart-pref").value = "13"`)
	b.do(t, chromedp.Click(`#cart-form .action-bar button.btn-secondary`))
	b.waitFor(t, `location.search.includes("notice=updated") && (`+totalCell+`) === "¥800（東京都）"`)
}

// TestCartHTMX_ChangesDuringASlowRequestAreKept は、送信が遅いあいだに変えた別の行の数量と、外した同意の印が、
// 前の応答の差し替えで戻らないことを確かめます（再レビューの RR-1・RR-2、Q-46 の案A。TC-232）。
func TestCartHTMX_ChangesDuringASlowRequestAreKept(t *testing.T) {
	f := newCartFixture(t)
	b := newBrowser(t)
	b.do(t, setCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `window.htmx && document.getElementById("cart-fields")`)
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	b.waitFor(t, idle+` && document.getElementById("cart-status").textContent.includes("合計")`)
	_ = evaluate[any](t, b, change("cart-pref", "13"))
	b.waitFor(t, `(`+totalCell+`) === "¥800（東京都）"`)
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, idle)

	f.slow.Store(true)
	glove, stick := fmt.Sprintf("qty-%d", f.glove), fmt.Sprintf("qty-%d", f.stick)
	_ = evaluate[any](t, b, change(glove, "3"))
	b.waitFor(t, `document.querySelector(".htmx-request")`) // 1本目が送信中
	_ = evaluate[any](t, b, change(stick, "2")+`; document.getElementById("cart-consent").click()`)
	b.waitFor(t, idle+` && document.getElementById("cart-status").textContent.startsWith("合計 ¥27,800（税込）・5点")`)
	f.slow.Store(false)
	if got := evaluate[string](t, b, `document.getElementById("`+stick+`").value`); got != "2" {
		t.Errorf("the stick quantity on the screen = %s, want 2", got)
	}
	if f.qty(f.glove) != 3 || f.qty(f.stick) != 2 {
		t.Errorf("cart = glove %d, stick %d, want 3 and 2", f.qty(f.glove), f.qty(f.stick))
	}
	if evaluate[bool](t, b, `document.getElementById("cart-consent").checked`) {
		t.Error("the consent the visitor cleared came back")
	}
	b.noErrors(t)
}

// TestCartHTMX_FailureLeavesTheButton は、送信が失敗しても入力の欄とボタンが残り、
// ボタンで計算し直せることを確かめます（再レビューの RR-2、Q-46 の案A。TC-232）。
func TestCartHTMX_FailureLeavesTheButton(t *testing.T) {
	f := newCartFixture(t)
	b := newBrowser(t)
	b.do(t, setCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `window.htmx && document.getElementById("cart-fields")`)
	f.fail.Store(true)
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	_ = evaluate[any](t, b, change("cart-pref", "13"))
	// 2つの送信の失敗の応答が返り、送信が終わるまで待つ（送信が起きずに通らないように。再々レビューの R3-3）
	deadline := time.Now().Add(10 * time.Second)
	for f.failed.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := f.failed.Load(); n < 2 {
		t.Fatalf("failed requests = %d, want 2", n)
	}
	b.waitFor(t, idle)
	if got := evaluate[string](t, b, `(`+totalCell+`)`); got != "受け取り方を選ぶと計算します" {
		t.Errorf("the failed request changed the total: %q", got)
	}
	// 案内の文は置かない。古い合計のまま進もうとしても、決済へ進むときの照らし合わせ（TASK-8）で止める（Q-47）
	if evaluate[bool](t, b, `document.body.textContent.includes("変わらないときは")`) {
		t.Error("the hint about the button is back")
	}
	f.fail.Store(false)
	b.do(t, chromedp.Click(`#cart-form .action-bar button.btn-secondary`))
	b.waitFor(t, `location.search.includes("notice=updated") && (`+totalCell+`) === "¥800（東京都）"`)
}

// TestCartHTMX_ConsentChangesWithTheMethod は、出荷の知らせを送る構成で、受け取り方を変えて同意の文が変わると、
// 印を外した新しい欄に差し替わり、文が変わらない送信では印が残ることを確かめます（TC-236 のブラウザでの確かめ。再々レビューの R3-4）。
func TestCartHTMX_ConsentChangesWithTheMethod(t *testing.T) {
	f := newCartFixture(t, "SHOP_SHIPMENT_MAIL", "on")
	b := newBrowser(t)
	b.do(t, setCookie(f.origin, f.cookie), chromedp.Navigate(f.origin+"/cart"))
	b.waitFor(t, `window.htmx && document.getElementById("cart-fields")`)
	const text = `document.getElementById("cart-consent-block").textContent`
	// 手渡し: 受付のお知らせだけの文。印を付ける
	b.do(t, chromedp.Click(`input[name="method"][value="2"]`))
	b.waitFor(t, idle+` && document.getElementById("cart-status").textContent.includes("合計")`)
	if got := evaluate[string](t, b, text); strings.Contains(got, "発送のお知らせ") {
		t.Errorf("hand delivery consent = %q", got)
	}
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, idle)
	// 宅配便: 発送のお知らせを含む文に変わり、印は外れる
	b.do(t, chromedp.Click(`input[name="method"][value="1"]`))
	b.waitFor(t, idle+` && (`+text+`).includes("発送のお知らせ（運送会社と送り状番号）")`)
	if evaluate[bool](t, b, `document.getElementById("cart-consent").checked`) {
		t.Error("the consent to the old text was kept for the new text")
	}
	// 文の変わらない送信（都道府県）では、付けた印が残る
	b.do(t, chromedp.Click("#cart-consent"))
	b.waitFor(t, idle)
	_ = evaluate[any](t, b, change("cart-pref", "13"))
	b.waitFor(t, idle+` && (`+totalCell+`) === "¥800（東京都）"`)
	if !evaluate[bool](t, b, `document.getElementById("cart-consent").checked`) {
		t.Error("the consent was cleared although the text did not change")
	}
	b.noErrors(t)
}
