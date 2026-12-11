package browser

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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

// 試作 E2（素のJS、通信なし）を、計画の5.3節の要件で確かめる。docs/plans/lending-ui-comparison.md の材料。
func TestLendingJS_Requirements(t *testing.T) {
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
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
	var failPost atomic.Bool
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
			if failPost.Load() {
				if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
					conn.Close()
				}
				return
			}
		}
		routes.ServeHTTP(w, r)
	}))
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

	b := newBrowser(t)
	b.do(t, setCookie(srv.URL, cookie), chromedp.Navigate(srv.URL+"/admin/lending/new"))
	b.waitFor(t, `!document.getElementById("lending-count").hidden`) // JS の準備ができた
	b.do(t, chromedp.SetValue("#lending-due", "2099-01-01"))
	first := evaluate[string](t, b, `document.getElementById("line-1-item").options[1].value`)
	b.do(t, chromedp.SetValue("#line-1-item", first))

	// 行を足す（U1・U2）: 送信せずに行が増え、足した行へフォーカスが移り、入力が残る
	before := posts.Load()
	b.do(t, chromedp.Focus("#lending-add"))
	b.press(t, "Enter")
	b.waitFor(t, `(`+focused+`) === "line-4-item"`)
	if posts.Load() != before {
		t.Fatalf("行を足すのに送信した: %d", posts.Load()-before)
	}
	if got := evaluate[string](t, b, `document.querySelector('label[for="line-4-item"]').textContent + "|" + document.querySelector("#line-4 th").textContent + "|" + document.getElementById("line-1-item").value`); got != "4行目の備品|4|"+first {
		t.Fatalf("足した行: %q", got)
	}

	// 送信の前の確かめ（U4）: 2行目で同じ備品を選ぶと、その行に誤りが付き、台数が出る
	b.do(t, chromedp.Focus("#line-2-item"))
	b.press(t, "ArrowDown")
	b.waitFor(t, `document.getElementById("line-2-item").getAttribute("aria-invalid") === "true"`)
	if got := evaluate[string](t, b, `document.getElementById("lending-count").textContent`); got != "選んだ備品: 1台" {
		t.Errorf("台数: %q", got)
	}
	// 誤りがあると「貸し出す」は送らず、誤りの欄へフォーカス
	before = posts.Load()
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `(`+focused+`) === "line-2-item"`)
	if posts.Load() != before {
		t.Fatal("誤りがあるのに送った")
	}
	// 選び直すと誤りが消える
	b.press(t, "ArrowDown")
	b.waitFor(t, `!document.getElementById("line-2-item").hasAttribute("aria-invalid") && document.getElementById("lending-count").textContent === "選んだ備品: 2台"`)
	b.noErrors(t)

	// 通信の失敗（U5）: 送信は JS なしと同じフォームの送信なので、ブラウザの失敗の画面になり、入力は画面に残らない
	failPost.Store(true)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `location.protocol === "chrome-error:"`)

	// 通信が戻った後の再読み込みで、同じ送信がやり直される
	failPost.Store(false)
	b.do(t, chromedp.Reload())
	b.waitFor(t, `/^\/admin\/lending\/\d+$/.test(location.pathname)`)
	var n int
	if err := core.DB().QueryRow("SELECT COUNT(*) FROM lending_lines").Scan(&n); err != nil || n != 2 {
		t.Fatalf("明細の数 %d %v", n, err)
	}
}
