package pages

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/features/pages/linkpreview"
)

// previewFetcher は、リンク先を取りに行く部品の口です。本番は linkpreview.New() だけを入れます（試験は偽物を入れる）。
type previewFetcher interface {
	Page(ctx context.Context, url string) (linkpreview.Page, error)
	Image(ctx context.Context, url string) ([]byte, error)
}

// ワーカーの上限（docs/plans/link-preview-plan.md の5.1節・5.3節、PAGES-INV-26）。
const (
	previewWorkers  = 2                // 同時に取りに行く数
	previewPoll     = 60 * time.Second // 合図が無くても頼みを確かめる間隔
	previewBatch    = 50               // 1回に読む頼みの数
	previewApplyFor = 2 * time.Second  // 反映のDBの書き込みの期限
)

// wake は、取得を頼んだことをワーカーに知らせます。待たずに送り、既に合図があれば捨てます。
func (f *Feature) wake() {
	select {
	case f.wakeCh <- struct{}{}:
	default:
	}
}

// previewDone は、取り手が1件を終えたことの知らせです。
type previewDone struct {
	job         previewJob
	applyFailed bool // 取得は終わったが、反映のDBの書き込みだけが失敗した
}

// Run は、リンクのプレビューの取得のワーカーです（features.BackgroundFeature）。1つの割り振り役が、頼まれた行
// （requested=1）を頼んだ順に選び、2つの取り手に渡します。実行中の行は選び直さず、反映の書き込みだけが失敗した行は、
// その token のままなら、この動いている間は選び直しません。ctx が取り消されたら、新しい行を渡さずに、取り手の終わりを待って戻ります。
// 不変条件: PAGES-INV-22, PAGES-INV-26
func (f *Feature) Run(ctx context.Context) {
	jobs := make(chan previewJob)
	done := make(chan previewDone)
	for range previewWorkers {
		go func() {
			for j := range jobs {
				done <- previewDone{job: j, applyFailed: f.fetchOne(ctx, j)}
			}
		}()
	}
	running := map[string]string{} // 実行中の行 → 渡したときの token
	skip := map[string]string{}    // 反映に失敗した行 → その token
	ticker := time.NewTicker(previewPoll)
	defer ticker.Stop()
	finish := func() {
		close(jobs)
		for range running {
			<-done
		}
	}
	dispatch := func() {
		if len(running) >= previewWorkers || ctx.Err() != nil {
			return
		}
		// 選べない行（実行中・反映に失敗した行）が続いても、位置を進めて後ろまで読む（先頭で詰まらない）
		after := firstJob
		for {
			list, err := f.store.requestedAfter(ctx, after, previewBatch)
			if err != nil {
				if ctx.Err() == nil {
					f.logger.Error("pages link preview queue failed")
				}
				return
			}
			for _, j := range list {
				if len(running) >= previewWorkers {
					return
				}
				k := j.key()
				if _, busy := running[k]; busy || skip[k] == j.token {
					continue
				}
				select {
				case jobs <- j:
					running[k] = j.token
				case <-ctx.Done():
					return
				}
			}
			if len(list) < previewBatch {
				return
			}
			after = list[len(list)-1]
		}
	}
	dispatch() // 起動の直後にも確かめ、再起動の前に頼まれて残った行を取る
	for {
		select {
		case <-ctx.Done():
			finish()
			return
		case d := <-done:
			delete(running, d.job.key())
			if d.applyFailed {
				skip[d.job.key()] = d.job.token
			}
			dispatch() // 実行中に頼み直された行（token が替わった）も、ここで選び直される
		case <-f.wakeCh:
			dispatch()
		case <-ticker.C:
			dispatch()
		}
	}
}

// fetchOne は、1件を取りに行って反映します。停止で切れたら反映しません（頼みが残り、次の起動で取る）。
// 反映のDBの書き込みだけが失敗したら true を返します。ログには page_id と固定の分類だけを出します（PAGES-INV-8）。
func (f *Feature) fetchOne(ctx context.Context, j previewJob) bool {
	r := fetchResult{}
	p, err := f.fetcher.Page(ctx, j.url)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		r.kind = kindOf(err)
	} else {
		r.title, r.desc = p.Title, p.Description
		if p.Image != "" && f.media.Enabled() {
			if data, err := f.fetcher.Image(ctx, p.Image); err == nil && ctx.Err() == nil {
				file, err := f.media.ImportImage(ctx, data, p.Title)
				if err == nil {
					r.image = file
				} else if !errors.Is(err, features.ErrMediaDisabled) && ctx.Err() == nil {
					f.logger.Info("pages link preview image not imported", slog.Int64("page_id", j.pageID))
				}
			}
		}
	}
	if ctx.Err() != nil {
		return false
	}
	actx, cancel := context.WithTimeout(ctx, previewApplyFor)
	defer cancel()
	applied, err := f.store.applyPreview(actx, j, r)
	if err != nil {
		if ctx.Err() != nil {
			return false
		}
		f.logger.Error("pages link preview apply failed", slog.Int64("page_id", j.pageID))
		return true
	}
	result := r.kind
	if result == "" {
		result = "ok"
	}
	if !applied {
		result = "stale"
	}
	f.logger.Info("pages link preview fetched", slog.Int64("page_id", j.pageID), slog.String("result", result))
	return false
}

// kindOf は、取得の失敗を固定の分類にします。
func kindOf(err error) string {
	var e *linkpreview.Error
	if errors.As(err, &e) {
		return string(e.Kind)
	}
	return string(linkpreview.KindHTTP)
}
