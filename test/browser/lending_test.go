package browser

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/lending"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

// 貸出の記録の画面（Go＋HTMLの版、JSなし）を、キーボードで操作する。
// 絞り込む → 行を選ぶ → 行を足す（足した行へフォーカスが移り、選んだ行が残る） → 入力欄で Enter（最初の送信ボタン「貸し出す」）。
// 返却の予定日だけは、日付の欄へのキーの入力がブラウザごとに違うため、値を直接入れる。
func TestLending_KeyboardFlowWithoutJS(t *testing.T) {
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
	srv := httptest.NewServer(routes)
	t.Cleanup(srv.Close)
	items := lending.NewStore(core.DB(), time.Now)
	staff := lending.Actor{ID: 1, Staff: true}
	for _, in := range []lending.ItemInput{
		{Name: "プロジェクター", AssetNumber: "PJ-001"},
		{Name: "プロジェクター", AssetNumber: "PJ-002"},
		{Name: "ノートPC", AssetNumber: "PC-001"},
	} {
		if _, err := items.AddItem(context.Background(), staff, in); err != nil {
			t.Fatal(err)
		}
	}
	// 窓口型: 担当者が、ほかの人を借りる人に選んで記録する
	cookie, _ := authtest.NewAccountSession(t, core.DB(), "site_admin")
	_, borrower := authtest.NewAccountSession(t, core.DB(), "user")

	b := newBrowser(t)
	b.do(t, disableScripts(), setCookie(srv.URL, cookie), chromedp.Navigate(srv.URL+"/admin/lending/new"))
	b.waitFor(t, `document.getElementById("line-3-item")`)
	b.do(t, chromedp.SetValue("#lending-borrower", strconv.FormatInt(borrower, 10)), chromedp.SetValue("#lending-due", "2099-01-01"))

	// 絞り込む: 語を入れ、Tab で「絞り込む」へ移って押す
	b.do(t, chromedp.Focus("#lending-q"))
	b.typeText(t, "PJ")
	b.press(t, "Tab", "Tab")
	if got := evaluate[string](t, b, `document.activeElement.textContent.trim()`); got != "絞り込む" {
		t.Fatalf("Tab の先が「絞り込む」でない: %q", got)
	}
	b.press(t, "Enter")
	b.waitFor(t, `document.getElementById("lending-q") && document.getElementById("lending-q").value === "PJ" && document.getElementById("line-1-item").options.length === 3`)
	if got := evaluate[string](t, b, `Array.from(document.getElementById("line-1-item").options).map(o => o.text).join(",")`); strings.Contains(got, "PC-001") {
		t.Fatalf("絞り込まれない: %s", got)
	}

	// 行を選ぶ: 1行目で下のキーを押して、最初の備品を選ぶ
	b.do(t, chromedp.Focus("#line-1-item"))
	b.press(t, "ArrowDown")
	chosen := evaluate[string](t, b, `document.getElementById("line-1-item").value`)
	if chosen == "" {
		t.Fatal("キーで選べない")
	}

	// 行を足す: 足した4行目へフォーカスが移り、選んだ1行目と予定日が残る
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Tab")
	if got := evaluate[string](t, b, `document.activeElement.textContent.trim()`); got != "行を足す" {
		t.Fatalf("Tab の先が「行を足す」でない: %q", got)
	}
	b.press(t, "Enter")
	b.waitFor(t, `document.getElementById("line-4-item")`)
	b.waitFor(t, `(`+focused+`) === "line-4-item"`)
	if got := evaluate[string](t, b, `location.hash`); got != "#line-4-item" {
		t.Errorf("足した行の位置へ移らない: %q", got)
	}
	if got := evaluate[string](t, b, `document.getElementById("line-1-item").value + " " + document.getElementById("lending-due").value`); got != chosen+" 2099-01-01" {
		t.Fatalf("入力が残らない: %q", got)
	}

	// 入力欄で Enter: 最初の送信ボタン「貸し出す」が押され、伝票の詳細へ移る
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `/^\/admin\/lending\/\d+$/.test(location.pathname)`)
	if got := evaluate[string](t, b, `document.querySelector("main").textContent`); !strings.Contains(got, "PJ-00") {
		t.Fatalf("伝票に備品が無い: %s", got)
	}
	b.noErrors(t)
}

// JSなしの版で「貸し出す」の通信が失敗したときの、ブラウザの動きを確かめる（画面の作り方の比較の前提。
// docs/plans/lending-ui-comparison.md）。Chrome では、失敗の画面が入力の画面の履歴を置き換え、「戻る」では
// 入力の画面に戻れない。通信が戻った後の「再読み込み」で、ブラウザが同じ送信をやり直し、伝票は1つできる。
// ブラウザの動きが変わってこの試験が落ちたら、比較の記録を見直す。
func TestLending_InputAfterNetworkFailure(t *testing.T) {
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
	// failPost の間は、POST の接続を応答なしで切る（通信の失敗）。画面の取得は通す。
	var failPost atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failPost.Load() && r.Method == http.MethodPost {
			if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
				conn.Close()
			}
			return
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	if _, err := lending.NewStore(core.DB(), time.Now).AddItem(context.Background(), lending.Actor{ID: 1, Staff: true}, lending.ItemInput{Name: "プロジェクター", AssetNumber: "PJ-001"}); err != nil {
		t.Fatal(err)
	}
	cookie, _ := authtest.NewAccountSession(t, core.DB(), "site_admin")
	_, borrower := authtest.NewAccountSession(t, core.DB(), "user")

	b := newBrowser(t)
	b.do(t, disableScripts(), setCookie(srv.URL, cookie), chromedp.Navigate(srv.URL+"/admin/lending/new"))
	b.waitFor(t, `document.getElementById("line-1-item")`)
	b.do(t, chromedp.SetValue("#lending-borrower", strconv.FormatInt(borrower, 10)), chromedp.SetValue("#lending-due", "2099-01-01"), chromedp.Focus("#line-1-item"))
	b.press(t, "ArrowDown")
	failPost.Store(true)
	b.do(t, chromedp.Focus("#lending-q"))
	b.press(t, "Enter")
	b.waitFor(t, `location.protocol === "chrome-error:"`) // ブラウザの通信の失敗の画面
	var urls []string
	b.do(t, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		h, err := cdp.Call(ctx, target, page.GetNavigationHistory, cdp.Empty{})
		for _, e := range h.Entries {
			urls = append(urls, e.URL)
		}
		return err
	}))
	if len(urls) != 2 || urls[1] != srv.URL+"/admin/lending/new" {
		t.Fatalf("失敗の画面が入力の画面を置き換えていない（戻れるかもしれない）: %v", urls)
	}
	// 通信が戻った後の「再読み込み」で、同じ送信がやり直される
	failPost.Store(false)
	b.do(t, chromedp.Reload())
	b.waitFor(t, `/^\/admin\/lending\/\d+$/.test(location.pathname)`)
	var n int
	if err := core.DB().QueryRow("SELECT COUNT(*) FROM lending_lines").Scan(&n); err != nil || n != 1 {
		t.Fatalf("明細の数 %d %v", n, err)
	}
}
