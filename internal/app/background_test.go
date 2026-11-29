package app

import (
	"context"
	"database/sql"
	"net/http"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
)

// bgFeature は、ctx が取り消されるまで動き、取り消されたら wait だけ待って戻る裏の処理です。
type bgFeature struct {
	started chan struct{}
	wait    time.Duration
}

func (b *bgFeature) Name() string                                       { return "bg" }
func (b *bgFeature) Init(*sql.DB) error                                 { return nil }
func (b *bgFeature) RegisterRoutes(*http.ServeMux, *web.SessionManager) {}
func (b *bgFeature) Run(ctx context.Context) {
	close(b.started)
	<-ctx.Done()
	time.Sleep(b.wait)
}

// TestBackground_StopsWithinDeadline は、裏の処理が ctx の取り消しで止まり、停止の待ちが期限を超えないことを確かめる。
// 不変条件: PAGES-INV-26
func TestBackground_StopsWithinDeadline(t *testing.T) {
	reg := features.NewRegistry()
	quick := &bgFeature{started: make(chan struct{})}
	reg.Register(quick)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	StartBackground(ctx, reg, &wg)
	<-quick.started
	cancel()
	wctx, wcancel := context.WithTimeout(context.Background(), time.Second)
	defer wcancel()
	if !WaitUntil(wctx, &wg) {
		t.Error("a background task that stops must be waited for")
	}

	// 止まらない処理は、期限で待つのをやめる（期限なしで待たない）
	reg2 := features.NewRegistry()
	slow := &bgFeature{started: make(chan struct{}), wait: time.Hour}
	reg2.Register(slow)
	ctx2, cancel2 := context.WithCancel(context.Background())
	var wg2 sync.WaitGroup
	StartBackground(ctx2, reg2, &wg2)
	<-slow.started
	cancel2()
	wctx2, wcancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer wcancel2()
	start := time.Now()
	if WaitUntil(wctx2, &wg2) {
		t.Error("must give up at the deadline")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("waited %v", d)
	}
	// 登録の無い構成でも動く
	StartBackground(context.Background(), nil, &wg)
}
