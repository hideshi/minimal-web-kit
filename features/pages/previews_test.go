package pages

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"minimal-web-kit/features"
	"minimal-web-kit/features/media"
	"minimal-web-kit/features/pages/linkpreview"
)

// refMedia は、参照の置き換えを記録する画像機能です（参照の作り方を確かめる）。
type refMedia struct {
	features.NoMedia
	mu   sync.Mutex
	refs map[string][]string
}

func (m *refMedia) Enabled() bool { return true }
func (m *refMedia) ReplaceRefs(_ context.Context, _ *sql.Conn, _, key string, files []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.refs == nil {
		m.refs = map[string][]string{}
	}
	m.refs[key] = slices.Sorted(slices.Values(files))
	return nil
}

// previewRow は、試験で読む行です。
type previewRow struct {
	status, reason, title, image, token string
	requested                           int
}

func (fx *fixture) rows(id int64) map[string]previewRow {
	fx.t.Helper()
	rs, err := fx.core.DB().Query("SELECT url, status, reason, title, image, token, requested FROM page_link_previews WHERE page_id = ?", id)
	if err != nil {
		fx.t.Fatal(err)
	}
	defer rs.Close()
	out := map[string]previewRow{}
	for rs.Next() {
		var u string
		var r previewRow
		if err := rs.Scan(&u, &r.status, &r.reason, &r.title, &r.image, &r.token, &r.requested); err != nil {
			fx.t.Fatal(err)
		}
		out[u] = r
	}
	return out
}

// TestPreviews_SyncWithBody は、保存のトランザクションで、行が本文のリンクの行とそろい（足す・消す・残す）、
// 頼み方に当たる行だけが頼まれ、移行の道具（Import）は頼まないことを確かめる。
// 不変条件: PAGES-INV-22, PAGES-INV-25
func TestPreviews_SyncWithBody(t *testing.T) {
	fx := setup(t)
	ctx := context.Background()
	in := Input{Slug: "links", Title: "リンク", Body: "リンク: https://a.example\nリンク: https://b.example\nリンク: https://a.example"}
	id, err := fx.f.store.Save(ctx, 0, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := fx.rows(id)
	if len(rows) != 2 || rows["https://a.example"].status != "pending" || rows["https://a.example"].requested != 0 {
		t.Fatalf("after Import-like save: %+v", rows)
	}
	// 管理画面の保存は、未取得と取得できなかった行を頼む
	fx.exec("UPDATE page_link_previews SET status = 'ok', title = 'A' WHERE url = 'https://a.example'")
	fx.exec("UPDATE page_link_previews SET status = 'failed', reason = 'http' WHERE url = 'https://b.example'")
	in.Body = "リンク: https://a.example\nリンク: https://b.example\nリンク: https://c.example"
	if _, err := fx.f.store.savePolicy(ctx, id, in, nil, requestRetry()); err != nil {
		t.Fatal(err)
	}
	rows = fx.rows(id)
	if rows["https://a.example"].requested != 0 || rows["https://a.example"].title != "A" {
		t.Errorf("ok row must be kept and not requested: %+v", rows["https://a.example"])
	}
	if rows["https://b.example"].requested != 1 || rows["https://c.example"].requested != 1 || rows["https://c.example"].status != "pending" {
		t.Errorf("failed and new rows must be requested: %+v", rows)
	}
	// 本文から消えたURLの行は消える。頼み方が「候補だけ」なら、候補に無い行は頼まない
	before := rows["https://b.example"].token
	in.Body = "リンク: https://b.example\nリンク: https://d.example"
	p, _ := fx.f.store.Get(ctx, id)
	if err := fx.f.store.saveIfUnchangedPolicy(ctx, p, in, nil, requestOnly([]string{"https://d.example"})); err != nil {
		t.Fatal(err)
	}
	rows = fx.rows(id)
	if len(rows) != 2 || rows["https://d.example"].requested != 1 {
		t.Errorf("rows: %+v", rows)
	}
	if rows["https://b.example"].token != before {
		t.Errorf("a row outside the candidates must keep its token")
	}
	// ページを消すと行も消える
	if err := fx.f.store.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n := len(fx.rows(id)); n != 0 {
		t.Errorf("rows left after delete: %d", n)
	}
}

// TestPreviews_SaveAndRequestRollBackTogether は、保存と頼みが一緒に戻ることを確かめる（参照の置き換えを失敗させる）。
// 不変条件: PAGES-INV-22
func TestPreviews_SaveAndRequestRollBackTogether(t *testing.T) {
	fx := setup(t)
	ctx := context.Background()
	fx.f.SetMedia(failingRefs{})
	_, err := fx.f.store.savePolicy(ctx, 0, Input{Slug: "x-1", Title: "x", Body: "リンク: https://a.example"}, nil, requestRetry())
	if err == nil {
		t.Fatal("want error")
	}
	var n int
	if err := fx.core.DB().QueryRow("SELECT COUNT(*) FROM page_link_previews").Scan(&n); err != nil || n != 0 {
		t.Errorf("rows: %d %v", n, err)
	}
}

type failingRefs struct{ features.NoMedia }

func (failingRefs) Enabled() bool { return true }
func (failingRefs) ReplaceRefs(context.Context, *sql.Conn, string, string, []string) error {
	return sql.ErrConnDone
}

// TestPreviews_ApplyByToken は、取得の反映が token の一致したときだけ行われ、結果ごとの扱い（4.2節の表）に従い、
// 参照に行の画像が入ることを確かめる。消して足し直した行・頼み直した行に、古い結果を反映しない。
// 不変条件: PAGES-INV-25
func TestPreviews_ApplyByToken(t *testing.T) {
	fx := setup(t)
	ctx := context.Background()
	m := &refMedia{}
	fx.f.SetMedia(m)
	in := Input{Slug: "links", Title: "リンク", Body: "![a](/media/0123456789abcdef0123456789abcdef.jpg)\n\nリンク: https://a.example"}
	id, err := fx.f.store.savePolicy(ctx, 0, in, nil, requestRetry())
	if err != nil {
		t.Fatal(err)
	}
	key := strconv.FormatInt(id, 10)
	jobs, err := fx.f.store.requested(ctx, 10)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs: %+v %v", jobs, err)
	}
	j := jobs[0]
	// ページも画像も取れた
	ok, err := fx.f.store.applyPreview(ctx, j, fetchResult{title: "題", desc: "説明", image: "11111111111111111111111111111111.jpg"})
	if err != nil || !ok {
		t.Fatalf("apply: %v %v", ok, err)
	}
	r := fx.rows(id)["https://a.example"]
	if r.status != "ok" || r.title != "題" || r.requested != 0 || r.token == j.token {
		t.Errorf("row: %+v", r)
	}
	if want := []string{"0123456789abcdef0123456789abcdef.jpg", "11111111111111111111111111111111.jpg"}; !slices.Equal(m.refs[key], want) {
		t.Errorf("refs: %v", m.refs[key])
	}
	// 同じ token でもう一度は反映しない
	if ok, _ := fx.f.store.applyPreview(ctx, j, fetchResult{title: "古い"}); ok {
		t.Error("stale result applied")
	}
	// 取り直しでページが取れない → 前の結果を残し、理由だけ記録
	if _, err := fx.f.store.RequestAll(ctx, id); err != nil {
		t.Fatal(err)
	}
	jobs, _ = fx.f.store.requested(ctx, 10)
	if ok, _ := fx.f.store.applyPreview(ctx, jobs[0], fetchResult{kind: "timeout"}); !ok {
		t.Fatal("not applied")
	}
	r = fx.rows(id)["https://a.example"]
	if r.status != "ok" || r.title != "題" || r.image == "" || r.reason != "timeout" || r.requested != 0 {
		t.Errorf("previous result must be kept: %+v", r)
	}
	// 取り直しで、ページは取れたが画像が無い → 画像なしの ok。前の画像は参照から外れる
	_, _ = fx.f.store.RequestAll(ctx, id)
	jobs, _ = fx.f.store.requested(ctx, 10)
	_, _ = fx.f.store.applyPreview(ctx, jobs[0], fetchResult{title: "新"})
	r = fx.rows(id)["https://a.example"]
	if r.status != "ok" || r.title != "新" || r.image != "" || r.reason != "" {
		t.Errorf("image-less ok: %+v", r)
	}
	if want := []string{"0123456789abcdef0123456789abcdef.jpg"}; !slices.Equal(m.refs[key], want) {
		t.Errorf("refs after image-less: %v", m.refs[key])
	}
	// 消して足し直した行には、前の頼みの結果を反映しない
	_, _ = fx.f.store.RequestAll(ctx, id)
	jobs, _ = fx.f.store.requested(ctx, 10)
	old := jobs[0]
	p, _ := fx.f.store.Get(ctx, id)
	in.Body = "本文"
	_ = fx.f.store.saveIfUnchangedPolicy(ctx, p, in, nil, requestNone())
	p, _ = fx.f.store.Get(ctx, id)
	in.Body = "リンク: https://a.example"
	_ = fx.f.store.saveIfUnchangedPolicy(ctx, p, in, nil, requestRetry())
	if ok, _ := fx.f.store.applyPreview(ctx, old, fetchResult{title: "古い"}); ok {
		t.Error("result for a removed and re-added row was applied")
	}
	// 一度も取れていない行の失敗は failed
	jobs, _ = fx.f.store.requested(ctx, 10)
	_, _ = fx.f.store.applyPreview(ctx, jobs[0], fetchResult{kind: "http"})
	if r := fx.rows(id)["https://a.example"]; r.status != "failed" || r.reason != "http" || r.title != "" {
		t.Errorf("failed: %+v", r)
	}
}

// imgMedia は、画像の解決ができる画像機能です。
type imgMedia struct{ refMedia }

func (m *imgMedia) Images(_ context.Context, files []string) (map[string]features.MediaImage, error) {
	out := map[string]features.MediaImage{}
	for _, f := range files {
		out[f] = features.MediaImage{File: f, Src: "/media/" + f, AdminSrc: "/admin/media/" + f, Width: 1200, Height: 630, Alt: "x"}
	}
	return out, nil
}

// TestPreviews_Rendered は、公開ページとプレビューが、取れた結果（題名・説明・画像）を描き、取った文字をエスケープし、
// 取れていない・取れなかったリンクを文字のリンクで描き、プレビューで書く人に警告を出すことを確かめる。公開ページは外へ通信しない。
// 不変条件: PAGES-INV-22, PAGES-INV-24
// ユースケース: UC-PAGES-10
func TestPreviews_Rendered(t *testing.T) {
	fx := setup(t)
	fx.f.SetMedia(&imgMedia{})
	fake := &fakeFetcher{}
	fx.f.fetcher = fake
	body := "リンク: https://a.example/x\nリンク: https://b.example\nリンク: https://c.example/p"
	id := fx.create("links", "リンク", body, "", true)
	fx.exec("UPDATE page_link_previews SET status = 'ok', requested = 0, title = '題<script>', description = '説明', image = '33333333333333333333333333333333.jpg' WHERE page_id = ? AND url = 'https://a.example/x'", id)
	fx.exec("UPDATE page_link_previews SET status = 'failed', requested = 0, reason = 'http' WHERE page_id = ? AND url = 'https://b.example'", id)
	got := fx.get("/links", nil).Body.String()
	for _, want := range []string{
		`<a class="link-preview" href="https://a.example/x"><img class="link-preview-image" src="/media/33333333333333333333333333333333.jpg" alt="" width="1200" height="630" loading="lazy" decoding="async"><span class="link-preview-title">題&lt;script&gt;</span><span class="link-preview-text">説明</span>`,
		`<a class="link-preview" href="https://b.example"><span class="link-preview-title">b.example</span>`,
		`<a class="link-preview" href="https://c.example/p"><span class="link-preview-title">c.example/p</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(got, "リンク先のプレビュー") {
		t.Error("public page must not show warnings")
	}
	// プレビュー: 管理者の経路の画像と、取得中・取得できなかった・未保存のリンクの警告
	w := fx.post("/admin/pages/preview", url.Values{"id": {strconv.FormatInt(id, 10)}, "slug": {"links"}, "title": {"リンク"}, "body": {body + "\nリンク: https://d.example"}}, fx.admin)
	pv := w.Body.String()
	for _, want := range []string{
		`src="/admin/media/33333333333333333333333333333333.jpg"`,
		"保存すると取得します（1件）",
		"取得中です（1件）",
		"取得できなかったリンクがあります（1件）",
	} {
		if !strings.Contains(pv, want) {
			t.Errorf("preview missing %s (%d)", want, w.Code)
		}
	}
	if n := len(fake.calls); n != 0 {
		t.Errorf("rendering must not fetch: %v", fake.calls)
	}
}

// TestPreviews_WrittenDescription は、行に書いた説明が、取得済み・未取得・取得できなかった・取得中のどの行でも
// 取った説明より先に描かれ、ページの要約に入らず、説明だけを替えた保存では行（token・頼み）が変わらないこと、
// URLに | ・｜ を含む行で書く人に警告することを確かめる。
// 不変条件: PAGES-INV-27
func TestPreviews_WrittenDescription(t *testing.T) {
	fx := setup(t)
	fx.f.fetcher = &fakeFetcher{}
	body := "最初の段落。\n\nリンク: https://a.example | 書いた<説明>\nリンク: https://a.example | 二つ目\nリンク: https://b.example | 失敗の説明\nリンク: https://c.example | 取得中の説明\nリンク: https://d.example"
	id := fx.create("links", "リンク", body, "", true)
	fx.exec("UPDATE page_link_previews SET status = 'ok', requested = 0, title = '題', description = '取った説明' WHERE page_id = ? AND url = 'https://a.example'", id)
	fx.exec("UPDATE page_link_previews SET status = 'failed', requested = 0, reason = 'http' WHERE page_id = ? AND url = 'https://b.example'", id)
	fx.exec("UPDATE page_link_previews SET status = 'ok', requested = 0, description = '取ったD' WHERE page_id = ? AND url = 'https://d.example'", id)
	got := fx.get("/links", nil).Body.String()
	for _, want := range []string{
		`<span class="link-preview-title">題</span><span class="link-preview-text">書いた&lt;説明&gt;</span>`,
		`<span class="link-preview-title">題</span><span class="link-preview-text">二つ目</span>`,
		`<span class="link-preview-title">b.example</span><span class="link-preview-text">失敗の説明</span>`,
		`<span class="link-preview-title">c.example</span><span class="link-preview-text">取得中の説明</span>`,
		`<span class="link-preview-text">取ったD</span>`,
		`<meta name="description" content="最初の段落。">`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(got, "取った説明") {
		t.Error("written description must win over the fetched one")
	}
	// 未保存の行（プレビュー）でも説明を描く
	pv := fx.post("/admin/pages/preview", url.Values{"id": {strconv.FormatInt(id, 10)}, "slug": {"links"}, "title": {"リンク"}, "body": {"リンク: https://e.example | 未保存の説明"}}, fx.admin).Body.String()
	if !strings.Contains(pv, `<span class="link-preview-title">e.example</span><span class="link-preview-text">未保存の説明</span>`) {
		t.Error("preview of an unsaved line must show the written description")
	}

	// 説明だけを替えた保存は、行を替えない（保存が頼み直す未取得・失敗の行は、先に取得済みにしておく。PAGES-INV-22）
	fx.exec("UPDATE page_link_previews SET status = 'ok', requested = 0, reason = '' WHERE page_id = ?", id)
	before := fx.rows(id)
	edited := strings.ReplaceAll(body, "書いた<説明>", "替えた説明") + "\nリンク: https://d.example | 足した説明"
	if w := fx.post("/admin/pages/"+strconv.FormatInt(id, 10), url.Values{"slug": {"links"}, "title": {"リンク"}, "body": {edited}}, fx.admin); w.Code != http.StatusSeeOther {
		t.Fatalf("update: %d", w.Code)
	}
	if after := fx.rows(id); !maps.Equal(before, after) {
		t.Errorf("rows changed:\n%v\n%v", before, after)
	}

	// URLに | ・｜ を含む行は、編集の画面とMCPの確認の文に警告する
	for _, b := range []string{"リンク: https://a.example/x|説明", "リンク: https://a.example/x｜説明"} {
		ws := fx.f.bodyWarnings(context.Background(), b)
		if !slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(w, "URLに「|」か「｜」") }) {
			t.Errorf("%s: no warning: %v", b, ws)
		}
	}
	if ws := fx.f.bodyWarnings(context.Background(), "リンク: https://a.example/x | 説明"); slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(w, "URLに「|」か「｜」") }) {
		t.Errorf("separated description must not warn: %v", ws)
	}
}

// TestAdmin_Refetch は、「すべて取り直す」が、管理者のPOSTだけで、そのページの全部の行の取得を頼み（token を替え）、
// 編集の画面に状態の一覧を出すことを確かめる。ログインしていない要求は頼まない。
// 不変条件: PAGES-INV-22
// ユースケース: UC-PAGES-10
func TestAdmin_Refetch(t *testing.T) {
	fx := setup(t)
	id := fx.create("links", "リンク", "リンク: https://a.example\nリンク: https://b.example", "", false)
	fx.exec("UPDATE page_link_previews SET status = 'ok', requested = 0, title = 'A'")
	before := fx.rows(id)
	path := "/admin/pages/" + strconv.FormatInt(id, 10) + "/previews/refetch"
	if w := fx.post(path, nil, nil); strings.HasPrefix(w.Header().Get("Location"), "/admin/pages/") {
		t.Fatalf("anonymous refetch was accepted: %d %s", w.Code, w.Header().Get("Location"))
	}
	if r := fx.rows(id)["https://a.example"]; r.requested != 0 {
		t.Fatal("anonymous request was recorded")
	}
	if w := fx.get(path, fx.admin); w.Code != 404 && w.Code != 405 {
		t.Errorf("GET: %d", w.Code)
	}
	if w := fx.post(path, nil, fx.member); w.Code != 303 {
		t.Fatalf("refetch: %d %s", w.Code, w.Body.String())
	}
	for u, r := range fx.rows(id) {
		if r.requested != 1 || r.token == before[u].token || r.title != "A" {
			t.Errorf("%s: %+v", u, r)
		}
	}
	page := fx.get("/admin/pages/"+strconv.FormatInt(id, 10), fx.admin).Body.String()
	for _, want := range []string{"リンクごとの取得の状態", "<td>https://a.example</td><td>取得中</td>", "すべて取り直す"} {
		if !strings.Contains(page, want) {
			t.Errorf("edit page missing %s", want)
		}
	}
	if w := fx.post("/admin/pages/999999/previews/refetch", nil, fx.admin); w.Code != 404 {
		t.Errorf("missing page: %d", w.Code)
	}
}

// imageFetcher は、画像つきのページを返す偽の部品です。withImage が偽なら、og:image の無いページを返します。
type imageFetcher struct {
	png       []byte
	withImage atomic.Bool
}

func (f *imageFetcher) Page(context.Context, string) (linkpreview.Page, error) {
	p := linkpreview.Page{Title: "題"}
	if f.withImage.Load() {
		p.Image = "https://a.example/og.png"
	}
	return p, nil
}
func (f *imageFetcher) Image(context.Context, string) ([]byte, error) { return f.png, nil }

// TestPreviews_RealMedia は、本物の画像の機能と組み合わせて、取った画像が取り込まれ、公開中のページが使う間だけ
// 公開の経路で見え、使われている間は削除できず、取り直しで画像が無くなると参照から外れて公開の経路で404になり、
// 本文が同じ画像を使っていれば公開が続くことを確かめる。
// 不変条件: PAGES-INV-24, PAGES-INV-25
func TestPreviews_RealMedia(t *testing.T) {
	fx := setup(t, media.NewFeature(slog.New(slog.NewTextHandler(io.Discard, nil))))
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	fake := &imageFetcher{png: buf.Bytes()}
	fake.withImage.Store(true)
	fx.f.fetcher = fake
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fx.f.Run(ctx)

	id := fx.create("links", "リンク", "リンク: https://a.example", "", true)
	waitFor(t, "image imported", func() bool { return fx.rows(id)["https://a.example"].image != "" })
	file := fx.rows(id)["https://a.example"].image
	if w := fx.get("/media/"+file, nil); w.Code != http.StatusOK {
		t.Fatalf("published preview image: %d", w.Code)
	}
	mediaID := strings.SplitN(file, ".", 2)[0]
	if w := fx.post("/admin/media/"+mediaID+"/delete", nil, fx.admin); w.Code != http.StatusConflict {
		t.Errorf("deleting an image in use: %d", w.Code)
	}
	// 別の公開中のページの本文も同じ画像を使う
	other := fx.create("other", "別", "![画像](/media/"+file+")", "", true)

	// 取り直しで、ページは取れたが画像が無い → 前の画像はこのページの参照から外れる
	fake.withImage.Store(false)
	if w := fx.post("/admin/pages/"+strconv.FormatInt(id, 10)+"/previews/refetch", nil, fx.admin); w.Code != http.StatusSeeOther {
		t.Fatalf("refetch: %d", w.Code)
	}
	waitFor(t, "image-less result", func() bool {
		r := fx.rows(id)["https://a.example"]
		return r.requested == 0 && r.image == ""
	})
	if w := fx.get("/media/"+file, nil); w.Code != http.StatusOK {
		t.Errorf("an image still used by another published page must stay public: %d", w.Code)
	}
	if w := fx.post("/admin/pages/"+strconv.FormatInt(other, 10)+"/unpublish", nil, fx.admin); w.Code != http.StatusSeeOther {
		t.Fatalf("unpublish: %d", w.Code)
	}
	if w := fx.get("/media/"+file, nil); w.Code != http.StatusNotFound {
		t.Errorf("an image no published page uses must be 404: %d", w.Code)
	}
}

// TestVideo_ThumbnailIsAnImageInUse は、動画のサムネイルが、下書きの間は公開されず、使用中は消せず、公開で見えるようになり、
// 起動時の参照の作り直しにも入ることを確かめる。保存・公開・プレビューは外部への取得を頼まず、閲覧の応答に埋め込みは無く、CSPも変わらない。
// 不変条件: PAGES-INV-28, MEDIA-INV-5, MEDIA-INV-8
func TestVideo_ThumbnailIsAnImageInUse(t *testing.T) {
	fx := setup(t, media.NewFeature(slog.New(slog.NewTextHandler(io.Discard, nil))))
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	file, err := fx.f.media.ImportImage(context.Background(), buf.Bytes(), "場面")
	if err != nil {
		t.Fatal(err)
	}
	id := fx.create("video", "動画", "動画: 紹介 | 51秒\n![場面](/media/"+file+")\nボタン: [見る](https://example.com/v)", "", false)
	key := strconv.FormatInt(id, 10)
	if w := fx.get("/media/"+file, nil); w.Code != http.StatusNotFound {
		t.Errorf("a draft's thumbnail must not be public: %d", w.Code)
	}
	if w := fx.post("/admin/media/"+strings.SplitN(file, ".", 2)[0]+"/delete", nil, fx.admin); w.Code != http.StatusConflict {
		t.Errorf("deleting a thumbnail in use: %d", w.Code)
	}
	if refs, err := fx.f.store.imageRefs(context.Background()); err != nil || !slices.Contains(refs[key], file) {
		t.Errorf("startup refs: %v %v", refs, err)
	}
	if w := fx.post("/admin/pages/"+key+"/publish", nil, fx.admin); w.Code != http.StatusSeeOther {
		t.Fatalf("publish: %d", w.Code)
	}
	if w := fx.get("/media/"+file, nil); w.Code != http.StatusOK {
		t.Errorf("a published thumbnail: %d", w.Code)
	}
	if w := fx.post("/admin/pages/preview", url.Values{"slug": {"video-2"}, "title": {"動画"}, "body": {"動画: a | b\nボタン: [見る](https://example.com/v)"}}, fx.admin); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "btn-video") {
		t.Errorf("preview: %d", w.Code)
	}
	var fetches int
	if err := fx.core.DB().QueryRow("SELECT COUNT(*) FROM page_link_previews").Scan(&fetches); err != nil || fetches != 0 {
		t.Errorf("a video must not request any fetch: %d %v", fetches, err)
	}
	fx.create("plain", "本文だけ", "本文", "", true)
	w, plain := fx.get("/video", nil), fx.get("/plain", nil)
	if body := w.Body.String(); !strings.Contains(body, `src="/media/`+file+`" alt="" width="40" height="20"`) || strings.Contains(body, "<iframe") {
		t.Errorf("video page: %s", body)
	}
	if got, want := w.Header().Get("Content-Security-Policy"), plain.Header().Get("Content-Security-Policy"); got != want {
		t.Errorf("CSP changed: %q, want %q", got, want)
	}
}

// TestPreviews_PublicAndStartupRefs は、公開の判定と起動時の参照の作り直しが、本文の画像と行の画像を同じ規則で数えることを確かめる。
// 不変条件: PAGES-INV-25
func TestPreviews_PublicAndStartupRefs(t *testing.T) {
	fx := setup(t)
	ctx := context.Background()
	id := fx.create("links", "リンク", "リンク: https://a.example", "", true)
	fx.exec("UPDATE page_link_previews SET status = 'ok', image = '22222222222222222222222222222222.png' WHERE page_id = ?", id)
	if ok, err := fx.f.store.publishedUses(ctx, id, "22222222222222222222222222222222.png"); err != nil || !ok {
		t.Errorf("public: %v %v", ok, err)
	}
	refs, err := fx.f.store.imageRefs(ctx)
	if err != nil || !slices.Contains(refs[strconv.FormatInt(id, 10)], "22222222222222222222222222222222.png") {
		t.Errorf("startup refs: %v %v", refs, err)
	}
	// 非公開に戻すと見えない
	if w := fx.post("/admin/pages/"+strconv.FormatInt(id, 10)+"/unpublish", nil, fx.admin); w.Code != 303 {
		t.Fatalf("unpublish: %d", w.Code)
	}
	if ok, _ := fx.f.store.publishedUses(ctx, id, "22222222222222222222222222222222.png"); ok {
		t.Error("draft page image must not be public")
	}
}
