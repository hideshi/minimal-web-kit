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

// 貸出の記録の画面の htmx（docs/ui-guidelines.md の6.2節）を、計画の要件 U1〜U8a で確かめる。
// 比較の記録は docs/plans/lending-ui-comparison.md。
// htmx の送信は本当の Origin を付けるので、本番と同じく AUTH_ORIGIN を設定して起動する。
func TestLendingHTMX_Requirements(t *testing.T) {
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
	// 窓口型: 担当者が、ほかの人を借りる人に選んで記録する
	cookie, _ := authtest.NewAccountSession(t, core.DB(), "site_admin")
	_, borrower := authtest.NewAccountSession(t, core.DB(), "user")

	b := newBrowser(t)
	b.do(t, setCookie(origin, cookie), chromedp.Navigate(origin+"/admin/lending/new"))
	b.waitFor(t, `window.htmx && document.getElementById("line-3-item")`)
	if !strings.Contains(evaluate[string](t, b, `document.querySelector('meta[name="htmx-config"]').content`), `"allowEval":false`) {
		t.Error("eval を止める設定が無い（U8a）")
	}
	b.do(t, chromedp.SetValue("#lending-borrower", fmt.Sprint(borrower)), chromedp.SetValue("#lending-due", "2099-01-01"))
	loaded := func() int32 { return posts.Load() }

	// 絞り込む: 画面を描き直さずに差し替え、フォーカスは「絞り込む」に戻る（U3 の一部）
	b.do(t, chromedp.Focus("#lending-q"))
	b.typeText(t, "PJ")
	b.press(t, "Tab", "Tab", "Enter")
	b.waitFor(t, `document.getElementById("line-1-item").options.length === 3`)
	b.waitFor(t, `(`+focused+`) === "lending-filter"`) // 差し替えの後の落ち着きを待ってから次へ進む
	if got := evaluate[string](t, b, `document.getElementById("lending-due").value`); got != "2099-01-01" {
		t.Fatalf("予定日が消えた: %q", got)
	}

	// 行を足す（U1・U2）: 1行目と2行目を選び、足した行へフォーカスが移る
	// 選択の欄のキーでの選び方は、ブラウザの標準の動き（JSなしの試験で確かめた）。ここでは値を直接入れる
	b.do(t, chromedp.SetValue("#line-1-item", evaluate[string](t, b, `document.getElementById("line-1-item").options[1].value`)),
		chromedp.SetValue("#line-2-item", evaluate[string](t, b, `document.getElementById("line-2-item").options[2].value`)))
	before := loaded()
	b.do(t, chromedp.Focus("#lending-add"))
	b.press(t, "Enter")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if evaluate[bool](t, b, `!!document.getElementById("line-4-item")`) {
			break
		}
	}
	if !evaluate[bool](t, b, `!!document.getElementById("line-4-item")`) {
		t.Fatalf("行が足されない: 送信 %d 回、フォーカス %q、失敗の表示 %q", loaded()-before, evaluate[string](t, b, focused), evaluate[string](t, b, `document.getElementById("lending-failure").textContent`))
	}
	b.waitFor(t, `(`+focused+`) === "line-4-item"`)
	if !evaluate[bool](t, b, `document.getElementById("line-1-item").value !== "" && document.getElementById("line-2-item").value !== "" && document.getElementById("lending-due").value === "2099-01-01"`) {
		t.Fatalf("行を足したら入力が消えた: %s", evaluate[string](t, b, `["line-1-item","line-2-item","lending-due"].map(id => document.getElementById(id).value).join("|")`))
	}

	b.noErrors(t) // ここまでは、失敗の応答を起こしていない

	// 入力の誤り（U5）: 同じ備品を2行に入れて送ると、誤りの行へフォーカスが移り、入力が残る
	b.do(t, chromedp.SetValue("#line-2-item", evaluate[string](t, b, `document.getElementById("line-1-item").value`)))
	before = loaded()
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `document.querySelector("#lending-form [aria-invalid=true]")`)
	b.waitFor(t, `document.activeElement.getAttribute("aria-invalid") === "true"`)
	if loaded() != before+1 {
		t.Fatalf("送信の数 %d", loaded()-before)
	}

	// 通信の失敗（U5）: 記録はされたが応答が届かない。画面と入力が残り、失敗を知らせる
	b.do(t, chromedp.SetValue("#line-2-item", ""))
	failPost.Store(true)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `!document.getElementById("lending-failure").hidden && document.activeElement.id === "lending-failure"`)
	if !evaluate[bool](t, b, `location.pathname === "/admin/lending/new" && document.getElementById("line-1-item").value !== "" && document.getElementById("lending-due").value === "2099-01-01"`) {
		t.Fatal("通信の失敗で入力が残らない")
	}

	// 二重送信（U7）: 通信が戻ってもう一度押すと、誤りでなく「記録済み」の案内が出て、伝票は増えない
	failPost.Store(false)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `document.querySelector("#lending-form [role=status]") && document.querySelector("#lending-form [role=status]").textContent.includes("記録済み")`)
	b.waitFor(t, `document.activeElement.closest("[role=status]")`)
	var n int
	if err := core.DB().QueryRow("SELECT COUNT(*) FROM lending_slips").Scan(&n); err != nil || n != 1 {
		t.Fatalf("伝票の数 %d %v", n, err)
	}
	b.do(t, chromedp.Click(`#lending-form [role=status] a`))
	b.waitFor(t, `/^\/admin\/lending\/\d+$/.test(location.pathname)`)
	// わざと起こした 400 と通信の失敗は、ブラウザと htmx がコンソールに出す。CSP の違反（U8a）が無いことだけを見る
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	for _, e := range b.errors {
		if strings.Contains(e, "Content Security Policy") || strings.Contains(e, "Refused") {
			t.Errorf("CSP の違反: %s", e)
		}
	}
	b.mu.Unlock()
}
