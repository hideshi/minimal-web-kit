package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/catalog"
	"minimal-web-kit/features/contact"
	"minimal-web-kit/features/news"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/features/site"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

// newPublicServer は、Siteを含む全機能を有効にした経路を作り、公開の詳細ページの見本を入れます。
// 返すのはサーバーと、タグ付きのカタログの項目のパスです。
func newPublicServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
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
	reg.Register(news.NewFeature(logger))
	reg.Register(catalog.NewFeature(logger))
	reg.Register(contact.NewFeature(logger))
	reg.Register(pages.NewFeature(logger))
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

	ctx := context.Background()
	posts := news.NewPostStore(core.DB())
	post, _ := posts.Create(ctx, "見本のお知らせ", "1段落目の本文です。\n\n2段落目の本文です。")
	_ = posts.Publish(ctx, post)
	items := catalog.NewStore(core.DB())
	category, _ := items.SaveClassification(ctx, "categories", 0, "同梱機能")
	first, _ := items.SaveClassification(ctx, "tags", 0, "公開ページ")
	second, _ := items.SaveClassification(ctx, "tags", 0, "管理画面")
	item, _ := items.Save(ctx, 0, catalog.Input{Title: "見本の項目", Body: "1段落目の本文です。\n\n2段落目の本文です。", CategoryID: category, TagIDs: []int64{first, second}})
	_ = items.SetPublished(ctx, item, true)

	// プロフィールとリンク集の見本（リンクのプレビュー。取得の結果は、通信せずにDBへ直接入れる）
	pageStore := pages.NewStore(core.DB())
	links, err := pageStore.Save(ctx, 0, pages.Input{Slug: "links", Title: "活動とリンク", Body: "ヒーロー: 小さなWebアプリを作り、作り方を発信しています。\n\n## プロダクト\nリンク: https://example.com/product\nリンク: https://example.com/" + strings.Repeat("very-long-path-segment/", 6) + "end\n\n## ブログ\nリンク: https://blog.example.com/\nリンク: https://failed.example.com/"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pageStore.SetPublished(ctx, links, true); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE page_link_previews SET status = 'ok', title = 'minimal-web-kit', description = '個人情報と依存を最小にしたWebアプリのひな形と、少数のAIスキル。' WHERE url = 'https://example.com/product'",
		"UPDATE page_link_previews SET status = 'ok', title = '" + strings.Repeat("とても長い題名の記事", 8) + "' WHERE url LIKE 'https://example.com/very-long%'",
		"UPDATE page_link_previews SET status = 'ok', title = '見本のブログ', description = '考えたことと、作りながら学んだことを書くブログです。' WHERE url = 'https://blog.example.com/'",
		"UPDATE page_link_previews SET status = 'failed', reason = 'http' WHERE url = 'https://failed.example.com/'",
	} {
		if _, err := core.DB().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return srv, fmt.Sprintf("/catalog/%d", item)
}

// TestLinkPreviews_Keyboard は、リンクのプレビューの各項目に、Tab で順にフォーカスが移り、フォーカスの枠が見え、
// 項目の中のリンクが1つだけで、読み上げの順が題名・説明・ホスト名であることを確かめます（docs/plans/link-preview-plan.md 9節）。
func TestLinkPreviews_Keyboard(t *testing.T) {
	srv, _ := newPublicServer(t)
	b := newBrowser(t)
	b.do(t, chromedp.Navigate(srv.URL+"/links"))
	if got := evaluate[int](t, b, `document.querySelectorAll('.link-previews li').length`); got != 4 {
		t.Fatalf("items: %d", got)
	}
	if got := evaluate[int](t, b, `[...document.querySelectorAll('.link-previews li')].filter(li => li.querySelectorAll('a, button, input').length !== 1).length`); got != 0 {
		t.Errorf("%d items have other than one control", got)
	}
	order := evaluate[string](t, b, `[...document.querySelector('.link-preview').children].map(c => c.className).join(',')`)
	if order != "link-preview-title,link-preview-text,link-preview-host" {
		t.Errorf("reading order: %s", order)
	}
	tab := func() {
		t.Helper()
		if _, err := chromedp.Run(b.ctx, chromedp.KeyEvent("\t")); err != nil {
			t.Fatal(err)
		}
	}
	index := func() int {
		return evaluate[int](t, b, `[...document.querySelectorAll('.link-preview')].indexOf(document.activeElement)`)
	}
	// ページの先頭から Tab だけで最初の項目まで進む
	for range 60 {
		if index() == 0 {
			break
		}
		tab()
	}
	if index() != 0 {
		t.Fatal("Tab did not reach the first link preview")
	}
	if got := evaluate[string](t, b, `getComputedStyle(document.activeElement).outlineStyle`); got != "solid" {
		t.Errorf("focus outline: %s", got)
	}
	for i := 1; i < 4; i++ {
		tab()
		if got := index(); got != i {
			t.Errorf("after %d tabs, focus is on item %d", i, got)
		}
	}
}

// TestLinkPreviews_Layout は、リンクのプレビューが、広い幅ではカードと同じく横に並んで高さがそろい、
// 狭い幅では1列になること、画像が1.91:1の枠に切り抜かれ、枠線で区切られることを確かめます。
func TestLinkPreviews_Layout(t *testing.T) {
	srv, _ := newPublicServer(t)
	b := newBrowser(t)
	const box = `(i => { const r = document.querySelectorAll('.link-previews li')[i].getBoundingClientRect(); return [r.top, r.bottom, r.height]; })`
	b.do(t, chromedp.EmulateViewport(1100, 900), chromedp.Navigate(srv.URL+"/links"))
	first, second := evaluate[[]float64](t, b, box+`(0)`), evaluate[[]float64](t, b, box+`(1)`)
	if first[0] != second[0] || first[2] != second[2] {
		t.Errorf("wide: items are not side by side with the same height: %v %v", first, second)
	}
	b.do(t, chromedp.EmulateViewport(360, 900))
	first, second = evaluate[[]float64](t, b, box+`(0)`), evaluate[[]float64](t, b, box+`(1)`)
	if second[0] < first[1] {
		t.Errorf("narrow: items are not in one column: %v %v", first, second)
	}
	img := evaluate[[]string](t, b, `(() => { const i = document.createElement('img'); i.className = 'link-preview-image'; document.querySelector('.link-preview').prepend(i); const s = getComputedStyle(i); return [s.aspectRatio, s.objectFit, s.borderTopStyle]; })()`)
	if img[0] != "1.91 / 1" || img[1] != "cover" || img[2] != "solid" {
		t.Errorf("image style: %v", img)
	}
}

// TestPublicScreens は、Siteを有効にした公開ページとログイン画面を撮り、狭い幅でページ全体が横にはみ出さないことを確かめます。
func TestPublicScreens(t *testing.T) {
	srv, itemPath := newPublicServer(t)
	b := newBrowser(t)
	dir := "shots"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"19-site-top":       "/",
		"20-site-news-show": "/news/1",
		"21-site-catalog":   "/catalog",
		"22-site-item":      itemPath,
		"23-site-contact":   "/contact",
		"24-site-not-found": "/no-such-page",
		"25-admin-login":    "/admin/login",
		"26-site-privacy":   "/privacy",
		"29-page-links":     "/links",
	} {
		b.do(t, chromedp.Navigate(srv.URL+path))
		for _, width := range []int64{1100, 360, 320} {
			ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
			if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 800)); err != nil {
				cancel()
				t.Fatal(err)
			}
			buf, err := chromedp.Run(ctx, chromedp.FullScreenshot(85))
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.jpg", name, width)), buf, 0o600); err != nil {
				t.Fatal(err)
			}
			if !evaluate[bool](t, b, `document.documentElement.scrollWidth <= document.documentElement.clientWidth`) {
				t.Errorf("%s: %dpxでページが横にはみ出す", path, width)
			}
		}
	}
}

// TestCard_Link は、一覧のカードは見出しの外を押しても開き、マウスとキーボードの反応が
// カード全体に出ることを確かめます。読み上げの対象のリンクは1つのままです。
func TestCard_Link(t *testing.T) {
	srv, itemPath := newPublicServer(t)
	b := newBrowser(t)
	for path, want := range map[string]string{"/news": "/news/1", "/catalog": itemPath} {
		b.do(t, chromedp.Navigate(srv.URL+path))
		ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
		_, err := chromedp.Run(ctx, chromedp.EmulateViewport(1100, 800))
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		const card = `document.querySelector('.card-link')`
		if got := evaluate[int](t, b, card+`.querySelectorAll("a").length`); got != 1 {
			t.Fatalf("%s: カードの中のリンクが %d 個", path, got)
		}
		// 押す位置は、見出しの文字から離れた、カードの下端の右寄り
		evaluate[any](t, b, card+`.scrollIntoView({block: "center"})`)
		pointX := evaluate[float64](t, b, `(() => { const r = `+card+`.getBoundingClientRect(); return r.right - 80 })()`)
		pointY := evaluate[float64](t, b, `(() => { const r = `+card+`.getBoundingClientRect(); return r.bottom - 8 })()`)
		movePoint(t, b, pointX, pointY)
		b.waitFor(t, card+`.matches(":hover")`)
		if got := evaluate[string](t, b, `getComputedStyle(`+card+`).outlineStyle`); got != "solid" {
			t.Errorf("%s: マウスを乗せたときの枠: %s", path, got)
		}

		b.press(t, "Tab")
		evaluate[any](t, b, card+`.querySelector("a").focus()`)
		b.waitFor(t, card+`.querySelector("a").matches(":focus-visible")`)
		if got := evaluate[string](t, b, `getComputedStyle(`+card+`).boxShadow`); got == "none" {
			t.Errorf("%s: フォーカスの枠がカードに出ない", path)
		}
		evaluate[any](t, b, `document.activeElement.blur()`)

		clickPoint(t, b, pointX, pointY)
		b.waitFor(t, `location.pathname === "`+want+`"`)
	}
	b.noErrors(t)
}

// TestButtons_Width は、狭い画面ではボタンが全幅で、広い画面では文字の幅になることを確かめます。
// フォームの直下のボタン（お問い合わせ）と、並びの中のボタン（カタログの絞り込み）の両方を見ます。
func TestButtons_Width(t *testing.T) {
	srv, _ := newPublicServer(t)
	b := newBrowser(t)
	for path, button := range map[string]string{
		"/contact": `document.querySelector('form.card > .btn')`,
		"/catalog": `document.querySelector('form.card .action-bar > .btn')`,
	} {
		b.do(t, chromedp.Navigate(srv.URL+path))
		// フォームの内側の幅（枠と余白を除く）に対するボタンの幅の割合
		ratio := `(() => { const f = ` + button + `.closest("form"); const s = getComputedStyle(f);
			return ` + button + `.getBoundingClientRect().width / (f.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight)) })()`
		for width, full := range map[int64]bool{360: true, 639: true, 640: false, 1100: false} {
			ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
			_, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 800))
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			if got := evaluate[float64](t, b, ratio); (got > 0.99) != full {
				t.Errorf("%s: 幅%dpxでボタンの割合が %.2f", path, width, got)
			}
		}
	}
}

// TestNav_States は、ナビの3つの状態（今いるページ・マウスを乗せる・フォーカス）が見分けられ、
// マウスを乗せてもリンクの大きさが変わらないことを確かめます。
func TestNav_States(t *testing.T) {
	srv, _ := newPublicServer(t)
	b := newBrowser(t)
	b.do(t, chromedp.Navigate(srv.URL+"/news"))
	ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
	defer cancel()
	if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(1100, 800)); err != nil {
		t.Fatal(err)
	}
	const current = `document.querySelector('header nav a[aria-current="page"]')`
	if got := evaluate[string](t, b, `getComputedStyle(`+current+`).fontWeight`); got != "700" {
		t.Errorf("今いるページの太さ: %s", got)
	}
	if got := evaluate[string](t, b, `getComputedStyle(`+current+`).borderTopColor`); got == "rgba(0, 0, 0, 0)" {
		t.Error("今いるページの枠線が透明")
	}

	const other = `document.querySelector('header nav a[href="/privacy"]')`
	if got := evaluate[string](t, b, `getComputedStyle(`+other+`).textDecorationLine`); got != "none" {
		t.Errorf("ふだんの下線: %s", got)
	}
	size := `(() => { const r = ` + other + `.getBoundingClientRect(); return r.width + "x" + r.height })()`
	before := evaluate[string](t, b, size)
	bgBefore := evaluate[string](t, b, `getComputedStyle(`+other+`).backgroundColor`)
	moveMouse(t, b, other)
	b.waitFor(t, other+`.matches(":hover")`)
	// 色の値はテーマで変わるため、背景が付いて変わることだけを見る
	if got := evaluate[string](t, b, `getComputedStyle(`+other+`).backgroundColor`); got == bgBefore || got == "rgba(0, 0, 0, 0)" {
		t.Errorf("マウスを乗せたときの背景: %s（前は %s）", got, bgBefore)
	}
	if got := evaluate[string](t, b, `getComputedStyle(`+other+`).textDecorationLine`); got != "underline" {
		t.Errorf("マウスを乗せたときの下線: %s", got)
	}
	if after := evaluate[string](t, b, size); after != before {
		t.Errorf("マウスを乗せると大きさが変わる: %s → %s", before, after)
	}

	// 今いるページに、マウスとキーボードのフォーカスを重ねた状態
	moveMouse(t, b, current)
	b.press(t, "Tab")
	evaluate[any](t, b, current+`.focus()`)
	b.waitFor(t, current+`.matches(":focus-visible")`)
	if got := evaluate[string](t, b, `getComputedStyle(`+current+`).outlineStyle`); got != "solid" {
		t.Errorf("フォーカスの枠: %s", got)
	}
	buf, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("shots", "27-nav-current-hover-focus-1100.png"), buf, 0o600); err != nil {
		t.Fatal(err)
	}
	b.noErrors(t)
}

// moveMouse は、式で指定した要素の中心へマウスを動かします。
func moveMouse(t *testing.T, b *browser, element string) {
	t.Helper()
	x := evaluate[float64](t, b, `(() => { const r = `+element+`.getBoundingClientRect(); return r.left + r.width / 2 })()`)
	y := evaluate[float64](t, b, `(() => { const r = `+element+`.getBoundingClientRect(); return r.top + r.height / 2 })()`)
	movePoint(t, b, x, y)
}

// movePoint は、指定した位置へマウスを動かします。
func movePoint(t *testing.T, b *browser, x, y float64) {
	t.Helper()
	b.do(t, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, input.DispatchMouseEvent, input.DispatchMouseEventParams{Type: input.DispatchMouseEventTypeMouseMoved, X: x, Y: y})
		return err
	}))
}

// clickPoint は、指定した位置を左ボタンで押します。
func clickPoint(t *testing.T, b *browser, x, y float64) {
	t.Helper()
	b.do(t, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		for _, typ := range []input.DispatchMouseEventType{input.DispatchMouseEventTypeMousePressed, input.DispatchMouseEventTypeMouseReleased} {
			p := input.DispatchMouseEventParams{Type: typ, X: x, Y: y, Button: input.MouseButtonLeft, ClickCount: 1}
			if _, err := cdp.Call(ctx, target, input.DispatchMouseEvent, p); err != nil {
				return err
			}
		}
		return nil
	}))
}

// TestPublicMenu は、同じリンクをスマホで開閉し、PCでは状態にかかわらず辿れることを確かめます。
func TestPublicMenu(t *testing.T) {
	srv, _ := newPublicServer(t)
	b := newBrowser(t)
	viewport := func(width int64) {
		t.Helper()
		ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
		defer cancel()
		if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 800)); err != nil {
			t.Fatal(err)
		}
	}
	const menu = `document.querySelector('.public-menu')`
	const summary = `document.querySelector('.public-menu > summary')`
	const first = `document.querySelector('.public-menu-links a')`
	viewport(360)
	b.do(t, chromedp.Navigate(srv.URL+"/news"))
	if evaluate[bool](t, b, menu+`.open`) {
		t.Fatal("初期状態で開いている")
	}
	if evaluate[bool](t, b, first+`.focus(); document.activeElement === `+first) {
		t.Fatal("閉じたリンクにフォーカスできる")
	}
	evaluate[bool](t, b, summary+`.focus(); document.activeElement === `+summary)
	mainTop := evaluate[float64](t, b, `document.querySelector('main').getBoundingClientRect().top`)
	// 開閉で、開閉操作の大きさと位置が変わらず、読み上げの名前は今の表示だけになる。
	const summaryBox = `(() => { const r = ` + summary + `.getBoundingClientRect(); return [r.left, r.top, r.width, r.height].join(" ") })()`
	closedBox := evaluate[string](t, b, summaryBox)
	if got := toggleNames(t, b); !slices.Equal(got, []string{"メニュー"}) {
		t.Fatalf("閉じた状態の読み上げの名前: %q", got)
	}
	b.press(t, "Enter")
	b.waitFor(t, menu+`.open`)
	if got := evaluate[string](t, b, summaryBox); got != closedBox {
		t.Fatalf("メニュー開閉で開閉操作の大きさか位置が変わった: %s -> %s", closedBox, got)
	}
	if got := toggleNames(t, b); !slices.Equal(got, []string{"閉じる"}) {
		t.Fatalf("開いた状態の読み上げの名前: %q", got)
	}
	if got := evaluate[float64](t, b, `document.querySelector('main').getBoundingClientRect().top`); got != mainTop {
		t.Fatalf("メニュー開閉で本文が動いた: %v -> %v", mainTop, got)
	}
	if evaluate[string](t, b, `getComputedStyle(document.querySelector('.public-menu-links')).position`) != "absolute" {
		t.Fatal("スマホでメニューが本文に重ならない")
	}
	if evaluate[string](t, b, `getComputedStyle(document.querySelector('.public-menu-links')).borderTopLeftRadius`) != "8px" {
		t.Fatal("スマホのメニューの角丸がカードと揃わない")
	}
	if evaluate[string](t, b, `getComputedStyle(`+summary+`).listStyleType`) != "none" {
		t.Fatal("三角マーカーが残る")
	}
	if !evaluate[bool](t, b, `(() => {
		const c = getComputedStyle(`+summary+`);
		return c.webkitTapHighlightColor === 'rgba(0, 0, 0, 0)' && c.userSelect === 'none';
	})()`) {
		t.Fatal("タップの色や文字の選択が残る")
	}
	if !evaluate[bool](t, b, `(() => { const icons=[...document.querySelectorAll('.public-menu summary svg')]; return icons.length===2 && icons.every(e=>e.getAttribute('aria-hidden')==='true') && getComputedStyle(document.querySelector('.menu-open')).visibility==='visible' && getComputedStyle(document.querySelector('.menu-closed')).visibility==='hidden'; })()`) {
		t.Fatal("アイコンまたは開閉表示が不正")
	}

	count := evaluate[int](t, b, `document.querySelectorAll('.public-menu-links a').length`)
	for i := 0; i < count; i++ {
		b.press(t, "Tab")
		if !evaluate[bool](t, b, fmt.Sprintf(`document.activeElement === document.querySelectorAll('.public-menu-links a')[%d]`, i)) {
			t.Fatalf("Tab順 %d", i)
		}
	}

	// 開いたまま本文へ進んでも、フォーカスがパネルの裏に隠れない。
	b.press(t, "Tab")
	if !evaluate[bool](t, b, `(() => {
		const a = document.activeElement, r = a.getBoundingClientRect();
		return !!a.closest('main, footer') && a.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2));
	})()`) {
		t.Fatal("メニューを出たフォーカスが隠れている")
	}
	if !evaluate[bool](t, b, menu+`.open`) {
		t.Fatal("本文へ進んだだけで開閉状態が変わった")
	}
	evaluate[bool](t, b, summary+`.focus(); true`)
	if evaluate[string](t, b, `getComputedStyle(document.querySelector('.public-menu-links')).display`) == "none" {
		t.Fatal("開閉操作へ戻ってもパネルが出ない")
	}

	// 開いた状態も撮影する（既存の公開画面テストは閉じた状態を撮る）。
	if err := os.MkdirAll("shots", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int64{360, 1100} {
		viewport(width)
		ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
		shot, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fmt.Sprintf("shots/28-public-menu-open-%d.png", width), shot, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, width := range []int64{320, 390, 639, 640, 768, 1100, 1440} {
		viewport(width)
		if !evaluate[bool](t, b, `document.documentElement.scrollWidth <= innerWidth`) {
			t.Fatalf("幅%dで横にはみ出す", width)
		}
	}
	viewport(360)
	if !evaluate[bool](t, b, menu+`.open`) {
		t.Fatal("幅変更で開閉状態が変わった")
	}
	evaluate[bool](t, b, summary+`.focus(); true`)
	b.press(t, "Space")
	b.waitFor(t, `!`+menu+`.open`)
	viewport(1100)
	if evaluate[string](t, b, `getComputedStyle(`+summary+`).display`) != "none" {
		t.Fatal("PCでsummaryが残っている")
	}
	if !evaluate[bool](t, b, first+`.focus(); document.activeElement === `+first) {
		t.Fatal("PCで閉じた状態のリンクに到達できない")
	}
	evaluate[bool](t, b, `document.querySelector('main a').focus(); true`)
	if evaluate[string](t, b, `getComputedStyle(document.querySelector('.public-menu-links')).display`) == "none" {
		t.Fatal("PCで本文にフォーカスするとリンクが消える")
	}
	b.do(t, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		tree, err := cdp.Call(ctx, target, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{})
		if err != nil {
			return err
		}
		home := false
		for _, n := range tree.Nodes {
			if n.Ignored || n.Name == nil || n.Role == nil {
				continue
			}
			var name, role string
			if err := json.Unmarshal(n.Name.Value, &name); err != nil {
				return err
			}
			if err := json.Unmarshal(n.Role.Value, &role); err != nil {
				return err
			}
			if name == "ホーム" && role == "link" {
				home = true
			}
			if name == "メニュー" || name == "閉じる" {
				return fmt.Errorf("PCのAXツリーに開閉操作が残る: %s", name)
			}
		}
		if !home {
			return fmt.Errorf("PCのAXツリーにホームリンクが無い")
		}
		return nil
	}))
	viewport(360)
	evaluate[bool](t, b, summary+`.focus(); true`)
	b.press(t, "Tab")
	if evaluate[bool](t, b, `!!document.activeElement.closest('.public-menu-links')`) {
		t.Fatal("閉じたメニューにTabが入る")
	}

	// 長い英単語や多数のリンク、文字200%でもメニューを切らずに折り返す。
	evaluate[bool](t, b, `(() => {
 const links=document.querySelector('.public-menu-links');
 for(let i=0;i<20;i++) { const a=document.createElement('a'); a.href='/news'; a.textContent='VeryLongNavigationLabelWithoutSpaces'.repeat(4); links.prepend(a); }
 document.documentElement.style.fontSize='200%';
 return true;
 })()`)
	evaluate[bool](t, b, summary+`.focus(); true`)
	b.press(t, "Enter")
	b.waitFor(t, menu+`.open`)
	for _, width := range []int64{320, 390, 1100} {
		viewport(width)
		if !evaluate[bool](t, b, `document.documentElement.scrollWidth <= innerWidth`) {
			t.Fatalf("長いリンクと拡大で横にはみ出す: %d", width)
		}
	}
	b.noErrors(t)
}

// toggleNames は、公開メニューの開閉操作（summary）の読み上げの名前を返します。
func toggleNames(t *testing.T, b *browser) []string {
	t.Helper()
	var names []string
	b.do(t, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		tree, err := cdp.Call(ctx, target, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{})
		if err != nil {
			return err
		}
		for _, n := range tree.Nodes {
			if n.Ignored || n.Name == nil || n.Role == nil {
				continue
			}
			var name, role string
			if err := json.Unmarshal(n.Name.Value, &name); err != nil {
				return err
			}
			if err := json.Unmarshal(n.Role.Value, &role); err != nil {
				return err
			}
			if role == "DisclosureTriangle" {
				names = append(names, name)
			}
		}
		return nil
	}))
	return names
}
