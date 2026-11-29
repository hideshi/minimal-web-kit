package pages

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minimal-web-kit/features/pages/linkpreview"
)

// fakeFetcher は、偽の取得の部品です。gate が nil でなければ、ページの取得はそこが閉じるまで待ちます。
type fakeFetcher struct {
	mu    sync.Mutex
	calls map[string]int
	gate  chan struct{}
	inFly atomic.Int32
	max   atomic.Int32
	fail  map[string]linkpreview.Kind
}

func (f *fakeFetcher) Page(ctx context.Context, url string) (linkpreview.Page, error) {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[url]++
	gate, kind := f.gate, f.fail[url]
	f.mu.Unlock()
	n := f.inFly.Add(1)
	defer f.inFly.Add(-1)
	for {
		m := f.max.Load()
		if n <= m || f.max.CompareAndSwap(m, n) {
			break
		}
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return linkpreview.Page{}, &linkpreview.Error{Kind: linkpreview.KindTimeout}
		}
	}
	if kind != "" {
		return linkpreview.Page{}, &linkpreview.Error{Kind: kind}
	}
	return linkpreview.Page{Title: "題 " + url}, nil
}

func (f *fakeFetcher) Image(context.Context, string) ([]byte, error) { return nil, errors.New("no image") }

func (f *fakeFetcher) count(url string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[url]
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func links(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString("リンク: https://" + strconv.Itoa(i) + ".example\n")
	}
	return b.String()
}

// TestWorker_FetchesRequestedOnly は、ワーカーが頼まれた行だけを取り、同時に2件を超えず、同じ行を2度取らないことと、
// 移行の道具（Import）で作った行を取らないことを確かめる。
// 不変条件: PAGES-INV-22, PAGES-INV-26
// ユースケース: UC-PAGES-10
func TestWorker_FetchesRequestedOnly(t *testing.T) {
	fx := setup(t)
	fake := &fakeFetcher{gate: make(chan struct{})}
	fx.f.fetcher = fake
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	imported, err := fx.f.Import(ctx, Input{Slug: "imported", Title: "移行", Body: "リンク: https://imported.example"})
	if err != nil {
		t.Fatal(err)
	}
	id := fx.create("links", "リンク", links(5), "", false)
	done := make(chan struct{})
	go func() { fx.f.Run(ctx); close(done) }()
	waitFor(t, "two in flight", func() bool { return fake.inFly.Load() == 2 })
	// 合図が重なっても、実行中の行を選び直さない
	for range 5 {
		fx.f.wake()
	}
	time.Sleep(50 * time.Millisecond)
	close(fake.gate)
	waitFor(t, "all fetched", func() bool {
		for _, r := range fx.rows(id) {
			if r.status != "ok" {
				return false
			}
		}
		return true
	})
	if m := fake.max.Load(); m > 2 {
		t.Errorf("max in flight %d", m)
	}
	for i := range 5 {
		if c := fake.count("https://" + strconv.Itoa(i) + ".example"); c != 1 {
			t.Errorf("link %d fetched %d times", i, c)
		}
	}
	if c := fake.count("https://imported.example"); c != 0 || fx.rows(imported)["https://imported.example"].status != "pending" {
		t.Errorf("imported row was fetched: %d", c)
	}
	cancel()
	<-done
}

// TestWorker_FailureIsNotRetried は、取れなかった行を自動で取り直さないことを確かめる（60秒の確認・合図が来ても）。
// 不変条件: PAGES-INV-26
func TestWorker_FailureIsNotRetried(t *testing.T) {
	fx := setup(t)
	fake := &fakeFetcher{fail: map[string]linkpreview.Kind{"https://a.example": linkpreview.KindHTTP}}
	fx.f.fetcher = fake
	id := fx.create("links", "リンク", "リンク: https://a.example", "", false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fx.f.Run(ctx)
	waitFor(t, "failed", func() bool { return fx.rows(id)["https://a.example"].status == "failed" })
	for range 3 {
		fx.f.wake()
		time.Sleep(20 * time.Millisecond)
	}
	if c := fake.count("https://a.example"); c != 1 {
		t.Errorf("fetched %d times", c)
	}
	if r := fx.rows(id)["https://a.example"]; r.requested != 0 || r.reason != "http" {
		t.Errorf("row: %+v", r)
	}
}

// switchMedia は、参照の置き換えを、fail が真の間だけ失敗させる画像機能です（反映のDBの書き込みの失敗を作る）。
type switchMedia struct {
	refMedia
	fail atomic.Bool
}

func (m *switchMedia) ReplaceRefs(ctx context.Context, c *sql.Conn, owner, key string, files []string) error {
	if m.fail.Load() {
		return errors.New("refs down")
	}
	return m.refMedia.ReplaceRefs(ctx, c, owner, key, files)
}

// TestWorker_ApplyFailuresDoNotBlockQueue は、反映の書き込みに失敗した行が1回に読む数（50）より多く溜まっても、
// その後に頼まれた行を取り、反映に失敗した行を同じ動いている間に取り直さないことを確かめる。
// 不変条件: PAGES-INV-26
func TestWorker_ApplyFailuresDoNotBlockQueue(t *testing.T) {
	fx := setup(t)
	m := &switchMedia{}
	fx.f.SetMedia(m)
	fake := &fakeFetcher{}
	fx.f.fetcher = fake
	var ids []int64
	for p := range 3 {
		var b strings.Builder
		for i := range 20 {
			b.WriteString("リンク: https://p" + strconv.Itoa(p) + "-" + strconv.Itoa(i) + ".example\n")
		}
		ids = append(ids, fx.create("links-"+strconv.Itoa(p), "リンク", b.String(), "", false))
	}
	m.fail.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fx.f.Run(ctx)
	waitFor(t, "60 failed applies", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.calls) == 60
	})
	m.fail.Store(false)
	// 後から作ったページの行は、同じ時刻でも page_id が大きいので、頼んだ順で60行の後ろになる
	late :=fx.create("late", "後", "リンク: https://late.example", "", false)
	waitFor(t, "late link fetched", func() bool { return fx.rows(late)["https://late.example"].status == "ok" })
	for p := range 3 {
		for i := range 20 {
			if c := fake.count("https://p" + strconv.Itoa(p) + "-" + strconv.Itoa(i) + ".example"); c != 1 {
				t.Fatalf("a failed apply was fetched again: %d", c)
			}
		}
	}
	if r := fx.rows(ids[0])["https://p0-0.example"]; r.requested != 1 {
		t.Errorf("a failed apply must keep the request: %+v", r)
	}
}

// leakyFetcher は、取った題名と誤りの文にカナリアを入れる偽の部品です。
type leakyFetcher struct{ fail bool }

func (l leakyFetcher) Page(context.Context, string) (linkpreview.Page, error) {
	if l.fail {
		return linkpreview.Page{}, errors.New("dial https://canary-host.example/canary-path: refused")
	}
	return linkpreview.Page{Title: "canary-title", Description: "canary-desc", Image: "https://canary-img.example/x.png"}, nil
}
func (leakyFetcher) Image(context.Context, string) ([]byte, error) { return nil, errors.New("canary-image-error") }

// TestWorker_LogsHideContent は、取得のログに、URL・取った題名と説明・画像のURL・誤りの文を出さず、
// page_id と固定の分類だけを出すことを確かめる。
// 不変条件: PAGES-INV-8
func TestWorker_LogsHideContent(t *testing.T) {
	for _, fail := range []bool{false, true} {
		fx := setup(t)
		fx.f.fetcher = leakyFetcher{fail: fail}
		fx.f.SetMedia(&imgMedia{})
		id := fx.create("links", "リンク", "リンク: https://canary-url.example/canary-q?x=canary", "", false)
		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan struct{})
		go func() { fx.f.Run(ctx); close(stopped) }()
		waitFor(t, "done", func() bool { return fx.rows(id)["https://canary-url.example/canary-q?x=canary"].requested == 0 })
		time.Sleep(20 * time.Millisecond) // 反映の後のログを書き終えるまで
		cancel()
		<-stopped
		logs := fx.logs.String()
		if strings.Contains(logs, "canary") {
			t.Errorf("logs leaked: %s", logs)
		}
		if !strings.Contains(logs, "page_id="+strconv.FormatInt(id, 10)) {
			t.Errorf("logs lack page_id: %s", logs)
		}
	}
}

// TestWorker_StopKeepsRequestAndResumes は、停止で切れた取得を反映せず頼みを残し、次の起動の直後に取ることを確かめる。
// 不変条件: PAGES-INV-26
func TestWorker_StopKeepsRequestAndResumes(t *testing.T) {
	fx := setup(t)
	fake := &fakeFetcher{gate: make(chan struct{})}
	fx.f.fetcher = fake
	id := fx.create("links", "リンク", "リンク: https://a.example", "", false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { fx.f.Run(ctx); close(done) }()
	waitFor(t, "in flight", func() bool { return fake.inFly.Load() == 1 })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if r := fx.rows(id)["https://a.example"]; r.requested != 1 || r.status != "pending" || r.reason != "" {
		t.Fatalf("stopped fetch must keep the request: %+v", r)
	}
	// 次の起動（合図なし）で取る
	fake.mu.Lock()
	fake.gate = nil
	fake.mu.Unlock()
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	go fx.f.Run(ctx2)
	waitFor(t, "resumed", func() bool { return fx.rows(id)["https://a.example"].status == "ok" })
}

// TestWorker_RequestAgainWhileRunning は、実行中に頼み直された行を、今の取得が終わった後にもう一度取り、
// 古い結果を反映しないことを確かめる。
// 不変条件: PAGES-INV-25, PAGES-INV-26
func TestWorker_RequestAgainWhileRunning(t *testing.T) {
	fx := setup(t)
	fake := &fakeFetcher{gate: make(chan struct{})}
	fx.f.fetcher = fake
	id := fx.create("links", "リンク", "リンク: https://a.example", "", false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fx.f.Run(ctx)
	waitFor(t, "in flight", func() bool { return fake.inFly.Load() == 1 })
	if _, err := fx.f.store.RequestAll(ctx, id); err != nil {
		t.Fatal(err)
	}
	fx.f.wake()
	close(fake.gate)
	waitFor(t, "fetched twice", func() bool { return fake.count("https://a.example") == 2 && fx.rows(id)["https://a.example"].requested == 0 })
	if r := fx.rows(id)["https://a.example"]; r.status != "ok" {
		t.Errorf("row: %+v", r)
	}
}
