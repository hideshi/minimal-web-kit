package browser

import (
	"context"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/media"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/features/site"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

// TestVideo_WholeFrameOpensTheLink は、動画の枠（docs/richtext.md 2.6節）が、見出し・説明・サムネイル・ボタンのどこを押しても
// ボタンの行き先を指し、キーボードでは1回だけ止まって枠の全体にフォーカスの枠が出て、狭い幅でもはみ出さないことを確かめます。
//
// 不変条件: PAGES-INV-28
func TestVideo_WholeFrameOpensTheLink(t *testing.T) {
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
	core, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := features.NewRegistry()
	reg.Register(site.NewFeature(logger))
	reg.Register(auth.NewFeature(logger))
	reg.Register(pages.NewFeature(logger))
	reg.Register(media.NewFeature(logger))
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	// 画像の応答は、読み込みの前の大きさを測り終わるまで止める
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/media/") {
			<-release
		}
		routes.ServeHTTP(w, r)
	}))
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	t.Cleanup(srv.Close)
	t.Cleanup(free) // srv.Close は応答の終わりを待つので、先に放す
	file := addSampleImage(t, core.DB(), strings.Repeat("a", 32), 1280, 720)
	body := "前の段落です。\n\n動画: 51秒の紹介動画 | YouTubeで開きます。再生すると音楽が流れます。\n![紹介動画の一場面](/media/" + file + ")\nボタン: [動画を見る（YouTube）](https://video.invalid/v)\n\n続きの段落です。"
	if _, err := core.DB().Exec("INSERT INTO pages (slug, title, body, status, created_at, updated_at) VALUES ('movie', '動画の見本', ?, 'published', 1, 1)", body); err != nil {
		t.Fatal(err)
	}
	if err := app.RunStartup(context.Background(), reg, logger); err != nil {
		t.Fatal(err)
	}

	b := newBrowser(t)
	if err := os.MkdirAll("shots", 0o700); err != nil {
		t.Fatal(err)
	}
	b.do(t, chromedp.Navigate(srv.URL+"/movie"))
	// 画像が届く前から、width・height の比で高さを取る（届いたときに下の文がずれない）
	const thumbHeight = `document.querySelector('.video-thumb').getBoundingClientRect().height`
	b.do(t, chromedp.EmulateViewport(1100, 900))
	before := evaluate[float64](t, b, thumbHeight)
	if evaluate[bool](t, b, `document.querySelector('.video-thumb').naturalWidth > 0`) {
		t.Fatal("the image loaded before it was measured")
	}
	free()
	b.waitFor(t, `document.querySelector('.video-thumb').naturalWidth === 1280`)
	if after := evaluate[float64](t, b, thumbHeight); before < 100 || math.Abs(before-after) > 2 {
		t.Errorf("the thumbnail height changes when it loads: %v to %v", before, after)
	}
	for _, width := range []int64{1100, 360, 320} {
		b.do(t, chromedp.EmulateViewport(width, 900))
		// 遅延の読み込みを始めさせ、終わるまで待つ
		_ = evaluate[bool](t, b, `(document.querySelector('.video-banner').scrollIntoView({block: 'start'}), true)`)
		b.waitFor(t, `(i => i.complete && i.naturalWidth === 1280)(document.querySelector('.video-thumb'))`)
		if over := evaluate[int](t, b, `document.documentElement.scrollWidth - document.documentElement.clientWidth`); over > 0 {
			t.Errorf("%dpx: the page scrolls sideways by %dpx", width, over)
		}
		// 枠の中の要素のまん中と、枠の隅が、どれもボタンのリンクに当たる
		missed := evaluate[string](t, b, `(() => {
			const frame = document.querySelector('.video-banner'), link = frame.querySelector('a');
			const missed = [];
			for (const sel of ['h2', 'p', '.video-thumb', '.btn-video', 'corner']) {
				const e = sel === 'corner' ? frame : frame.querySelector(sel);
				e.scrollIntoView({block: 'center'});
				const r = e.getBoundingClientRect();
				const [x, y] = sel === 'corner' ? [r.left + 12, r.top + 12] : [r.left + r.width / 2, r.top + r.height / 2];
				if (document.elementFromPoint(x, y)?.closest('a') !== link) missed.push(sel);
			}
			return missed.join(',');
		})()`)
		if missed != "" {
			t.Errorf("%dpx: these parts do not open the link: %s", width, missed)
		}
		_ = evaluate[bool](t, b, `(document.querySelector('.video-banner').scrollIntoView({block: 'center'}), true)`)
		shot, err := chromedp.Run(b.ctx, chromedp.CaptureScreenshot())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join("shots", "67-video-"+strconv.FormatInt(width, 10)+".png"), shot, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// 空白の無い長い英字でも、狭い画面ではみ出さない
	if over := evaluate[int](t, b, `(() => {
		const long = 'a'.repeat(80);
		document.querySelector('.video-banner h2').textContent = long;
		document.querySelector('.btn-video').append(long);
		return document.documentElement.scrollWidth - document.documentElement.clientWidth;
	})()`); over > 0 {
		t.Errorf("long words scroll the page sideways by %dpx", over)
	}

	// 枠の中で止まるのは1回だけで、フォーカスの枠は枠の全体に出る
	if n := evaluate[int](t, b, `document.querySelectorAll('.video-banner :is(a, button, input, iframe, video)').length`); n != 1 {
		t.Errorf("controls in the frame: %d", n)
	}
	b.do(t, chromedp.Navigate(srv.URL+"/movie"))
	for range 30 {
		if evaluate[bool](t, b, `document.activeElement.matches('.btn-video')`) {
			break
		}
		b.press(t, "Tab")
	}
	if got := evaluate[string](t, b, `document.activeElement.matches('.btn-video') ? getComputedStyle(document.querySelector('.video-banner')).outlineStyle : 'not focused'`); got != "solid" {
		t.Errorf("focus outline of the frame: %s", got)
	}
	b.press(t, "Tab")
	if evaluate[bool](t, b, `!!document.activeElement.closest('.video-banner')`) {
		t.Error("the frame has more than one stop")
	}
	b.noErrors(t)

	// サムネイルを実際に押すと、外部の行き先が新しいタブで開き、元のページは残る
	_ = evaluate[bool](t, b, `(document.querySelector('.video-thumb').scrollIntoView({block: 'center'}), true)`)
	p := evaluate[[]float64](t, b, `(r => [r.left + r.width / 2, r.top + r.height / 2])(document.querySelector('.video-thumb').getBoundingClientRect())`)
	b.do(t, chromedp.MouseClickXY(p[0], p[1]))
	opened := false
	for deadline := time.Now().Add(5 * time.Second); !opened && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		tabs, err := chromedp.Targets(b.ctx)
		if err != nil {
			t.Fatal(err)
		}
		opened = slices.ContainsFunc(tabs, func(i *target.Info) bool {
			return i.Type == "page" && strings.HasPrefix(i.URL, "https://video.invalid/v")
		})
	}
	if !opened {
		t.Error("the video did not open in a new tab")
	}
	if got := evaluate[string](t, b, `location.pathname`); got != "/movie" {
		t.Errorf("the page moved to %s", got)
	}
}
