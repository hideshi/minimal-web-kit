package browser

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/lending"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

// 試作 E3（Solid）を、計画の5.3節の要件 U1〜U8a で確かめる。docs/plans/lending-ui-comparison.md の材料。
// Solid の送信は fetch で、本当の Origin を付けるので、本番と同じく AUTH_ORIGIN を設定して起動する。
func TestLendingSolid_Requirements(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := fmt.Sprintf("http://localhost:%d", ln.Addr().(*net.TCPAddr).Port)
	t.Setenv("AUTH_ORIGIN", origin)
	t.Setenv("AUTH_RP_ID", "localhost")
	core, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := features.NewRegistry()
	reg.Register(auth.NewFeature(logger))
	reg.Register(lending.NewFeature(logger))
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	// failPost の間は、POST を処理してから応答を返さずに接続を切る（記録はされたが、応答が届かない通信の失敗）
	var failPost atomic.Bool
	var posts atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
			if failPost.Load() {
				routes.ServeHTTP(httptest.NewRecorder(), r)
				if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
					conn.Close()
				}
				return
			}
		}
		routes.ServeHTTP(w, r)
	}))
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	st := lending.NewStore(core.DB(), time.Now)
	for _, in := range []lending.ItemInput{
		{Name: "プロジェクター", AssetNumber: "PJ-001"},
		{Name: "プロジェクター", AssetNumber: "PJ-002"},
		{Name: "ノートPC", AssetNumber: "PC-001"},
	} {
		if _, err := st.AddItem(context.Background(), lending.Actor{ID: 1, Staff: true}, in); err != nil {
			t.Fatal(err)
		}
	}
	cookie, _ := authtest.NewAccountSession(t, core.DB(), "user")
	slips := func() int {
		var n int
		if err := core.DB().QueryRow("SELECT COUNT(*) FROM lending_slips").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	b := newBrowser(t)
	// Solid は入力のイベントで状態を持つので、値を入れたらイベントも送る（人の操作と同じ）
	set := func(id, value, event string) {
		t.Helper()
		js := fmt.Sprintf(`(() => { const el = document.getElementById(%q); el.value = %q; el.dispatchEvent(new Event(%q, {bubbles: true})); return el.value; })()`, id, value, event)
		if got := evaluate[string](t, b, js); got != value {
			t.Fatalf("%s に %q を入れられない（%q）", id, value, got)
		}
	}
	option := func(id string, n int) string {
		return evaluate[string](t, b, fmt.Sprintf(`document.getElementById(%q).options[%d].value`, id, n))
	}

	b.do(t, setCookie(origin, cookie), chromedp.Navigate(origin+"/admin/lending/new"))
	b.waitFor(t, `document.getElementById("lending-app") && document.getElementById("line-3-item")`)
	set("lending-due", "2099-01-01", "input")

	// 絞り込み（U3 の一部）: 入力するたびに各行の候補を絞る。送信せず、フォーカスは入力欄に残る
	before := posts.Load()
	b.do(t, chromedp.Focus("#lending-q"))
	b.typeText(t, "PJ")
	b.waitFor(t, `document.getElementById("line-1-item").options.length === 3 && document.getElementById("line-3-item").options.length === 3`)
	if posts.Load() != before || evaluate[string](t, b, focused) != "lending-q" {
		t.Fatalf("絞り込みで送信した、またはフォーカスが動いた: 送信 %d、%q", posts.Load()-before, evaluate[string](t, b, focused))
	}

	// 行を足す（U1・U2）: 選んだ行と予定日が残り、足した行へフォーカスが移る。送信しない
	set("line-1-item", option("line-1-item", 1), "change")
	set("line-2-item", option("line-2-item", 2), "change")
	b.waitFor(t, `document.getElementById("lending-count").textContent.includes("2台")`)
	b.do(t, chromedp.Focus("#lending-add"))
	b.press(t, "Enter")
	b.waitFor(t, `(`+focused+`) === "line-4-item"`)
	if !evaluate[bool](t, b, `document.getElementById("line-1-item").value !== "" && document.getElementById("line-2-item").value !== "" && document.getElementById("lending-due").value === "2099-01-01"`) {
		t.Fatal("行を足したら入力が消えた")
	}
	if posts.Load() != before {
		t.Fatalf("行を足すのに送信した: %d", posts.Load()-before)
	}

	// 送信の前の重複の確かめ（U4）: 同じ備品を2行に入れると、その行に誤りが付き、「貸し出す」を止めて誤りの行へフォーカスを移す
	set("line-2-item", evaluate[string](t, b, `document.getElementById("line-1-item").value`), "change")
	b.waitFor(t, `document.getElementById("line-2-item").getAttribute("aria-invalid") === "true" && document.getElementById("line-2-item-error")`)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `(`+focused+`) === "line-2-item"`)
	if posts.Load() != before {
		t.Fatal("重複のまま送信した")
	}
	set("line-2-item", "", "change")

	b.noErrors(t) // ここまでは、失敗の応答を起こしていない

	// サーバーの入力の誤り（U5）: 過去の予定日は送信の後に分かる。入力が残り、誤りの欄へフォーカスが移る
	set("lending-due", "2000-01-01", "input")
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `document.getElementById("lending-due").getAttribute("aria-invalid") === "true" && document.getElementById("lending-due-error")`)
	b.waitFor(t, `(`+focused+`) === "lending-due"`)
	if posts.Load() != before+1 || evaluate[string](t, b, `document.getElementById("line-1-item").value`) == "" {
		t.Fatalf("送信の数 %d、または入力が消えた", posts.Load()-before)
	}
	set("lending-due", "2099-01-01", "input")
	b.waitFor(t, `!document.getElementById("lending-due").hasAttribute("aria-invalid")`)

	// 通信の失敗（U5）: 記録はされたが応答が届かない。画面と入力が残り、失敗を知らせる
	failPost.Store(true)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `!document.getElementById("lending-failure").hidden && document.activeElement.id === "lending-failure"`)
	if !evaluate[bool](t, b, `location.pathname === "/admin/lending/new" && document.getElementById("line-1-item").value !== "" && document.getElementById("lending-due").value === "2099-01-01"`) {
		t.Fatal("通信の失敗で入力が残らない")
	}
	if slips() != 1 {
		t.Fatalf("応答の届かなかった送信が記録されていない: %d", slips())
	}

	// 二重送信（U7）: 通信が戻ってもう一度押すと、誤りでなく「記録済み」の案内が出て、伝票は増えない
	failPost.Store(false)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `document.activeElement.id === "lending-recorded" && document.getElementById("lending-recorded").textContent.includes("記録済み")`)
	if !evaluate[bool](t, b, `document.getElementById("lending-failure").hidden`) {
		t.Error("前の失敗の知らせが残った")
	}
	if slips() != 1 {
		t.Fatalf("伝票の数 %d", slips())
	}

	// 成功: 別の備品を選んで送ると、伝票の詳細へ移る
	set("lending-q", "", "input")
	b.waitFor(t, `document.getElementById("line-1-item").options.length === 4`)
	set("line-1-item", evaluate[string](t, b, `[...document.getElementById("line-1-item").options].find(o => o.textContent.includes("PC-001")).value`), "change")
	set("line-2-item", "", "change")
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `/^\/admin\/lending\/\d+$/.test(location.pathname) && document.body.textContent.includes("貸出を記録しました")`)
	if slips() != 2 {
		t.Fatalf("伝票の数 %d", slips())
	}
	// わざと起こした 400 と通信の失敗は、ブラウザがコンソールに出す。CSP の違反（U8a）が無いことだけを見る
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	for _, e := range b.errors {
		if strings.Contains(e, "Content Security Policy") || strings.Contains(e, "Refused") {
			t.Errorf("CSP の違反: %s", e)
		}
	}
	b.mu.Unlock()
}
