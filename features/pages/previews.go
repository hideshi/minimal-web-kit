package pages

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web/richtext"
)

// requestPolicy は、保存のときに、保存した本文のリンクの行のうち、どれの取得を頼むかです（PAGES-INV-22）。
// 呼び出し元が渡し、保存と同じトランザクションで頼みを記録します。
type requestPolicy struct {
	retry bool            // 未取得（pending）と取得できなかった（failed）行を頼む（管理画面の保存）
	only  map[string]bool // この中のURLの行だけを頼む（MCPの確認した候補）。nil なら使わない
}

// requestNone は頼みません（移行の道具の Import）。
func requestNone() requestPolicy { return requestPolicy{} }

// requestRetry は、未取得と取得できなかった行を頼みます（管理画面の保存）。
func requestRetry() requestPolicy { return requestPolicy{retry: true} }

// requestOnly は、urls の行だけを頼みます（MCPの作成・更新。確認した候補）。
func requestOnly(urls []string) requestPolicy {
	m := make(map[string]bool, len(urls))
	for _, u := range urls {
		m[u] = true
	}
	return requestPolicy{only: m}
}

func (p requestPolicy) wants(status, url string) bool {
	if p.only != nil {
		return p.only[url]
	}
	return p.retry && (status == previewPending || status == previewFailed)
}

// 取得の状態（docs/domain/pages.md の用語）。
const (
	previewPending = "pending"
	previewOK      = "ok"
	previewFailed  = "failed"
)

// newToken は、行の照合に使う128ビットの乱数です。作る・書き換える・頼み直すたびに替えます。
func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read は失敗しない（Go 1.24+）
	return hex.EncodeToString(b)
}

// syncPreviews は、保存のトランザクションの中で、行を本文のリンクの行にそろえ、頼み方に当たる行の取得を頼みます。
// 頼んだ行があれば true を返します（呼んだ側が、コミットの後にワーカーへ合図します）。
// 不変条件: PAGES-INV-22, PAGES-INV-25
func syncPreviews(ctx context.Context, c *sql.Conn, id int64, urls []string, policy requestPolicy, now time.Time) (bool, error) {
	rows, err := c.QueryContext(ctx, "SELECT url, status FROM page_link_previews WHERE page_id = ?", id)
	if err != nil {
		return false, err
	}
	have := map[string]string{}
	for rows.Next() {
		var u, st string
		if err := rows.Scan(&u, &st); err != nil {
			_ = rows.Close()
			return false, err
		}
		have[u] = st
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	for u := range have {
		if !slices.Contains(urls, u) {
			if _, err := c.ExecContext(ctx, "DELETE FROM page_link_previews WHERE page_id = ? AND url = ?", id, u); err != nil {
				return false, err
			}
		}
	}
	requested := false
	for _, u := range urls {
		st, ok := have[u]
		if !ok {
			st = previewPending
			if _, err := c.ExecContext(ctx, "INSERT INTO page_link_previews (page_id, url, token) VALUES (?, ?, ?)", id, u, newToken()); err != nil {
				return false, err
			}
		}
		if policy.wants(st, u) {
			if _, err := c.ExecContext(ctx, "UPDATE page_link_previews SET requested = 1, requested_at = ?, token = ? WHERE page_id = ? AND url = ?", now.Unix(), newToken(), id, u); err != nil {
				return false, err
			}
			requested = true
		}
	}
	return requested, nil
}

// pageImages は、ページの参照に入れる画像です。本文の画像と、そのページの行の画像を、重ねずに返します。
// 保存・取得の反映・起動時の作り直し・公開の判定が、同じこの規則を使います（PAGES-INV-25）。
func pageImages(body string, previewImages []string) []string {
	var out []string
	if doc, err := richtext.ParseForPages(body); err == nil {
		out = doc.Images() // 上限を超えた本文は公開できないため、本文の画像は無いものとして扱う
	}
	for _, f := range previewImages {
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// rowImages は、トランザクションの中で、ページの行の画像を返します。
func rowImages(ctx context.Context, c *sql.Conn, id int64) ([]string, error) {
	rows, err := c.QueryContext(ctx, "SELECT image FROM page_link_previews WHERE page_id = ? AND image != '' ORDER BY url", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// pageRefs は、トランザクションの中で、ページの参照を、本文の画像と行の画像で置き換えます（MEDIA-INV-5）。
// 不変条件: PAGES-INV-25
func (s *Store) pageRefs(ctx context.Context, c *sql.Conn, id int64, body string) error {
	imgs, err := rowImages(ctx, c, id)
	if err != nil {
		return err
	}
	return s.saveRefs(ctx, c, id, pageImages(body, imgs))
}

// Preview は、編集の画面とMCPに出す、リンク1件の取得の状態です。
type Preview struct {
	URL         string
	Status      string
	Requested   bool
	Reason      string
	Title       string
	Description string
	Image       string
	FetchedAt   time.Time
}

// Label は、編集の画面に出す状態の文です。
func (p Preview) Label() string {
	switch {
	case p.Requested:
		return "取得中"
	case p.Status == previewOK && p.Reason != "":
		return "取り直せませんでした（前回の結果を表示しています）"
	case p.Status == previewOK && p.Image == "":
		return "取得済み（画像なし）"
	case p.Status == previewOK:
		return "取得済み"
	case p.Status == previewFailed:
		return "取得できませんでした（文字のリンクで表示しています）"
	}
	return "未取得（保存すると取得します）"
}

// Previews は、ページの行を、URLの順で返します。
func (s *Store) Previews(ctx context.Context, id int64) ([]Preview, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT url, status, requested, reason, title, description, image, COALESCE(fetched_at, 0) FROM page_link_previews WHERE page_id = ? ORDER BY url", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Preview
	for rows.Next() {
		var p Preview
		var req int
		var at int64
		if err := rows.Scan(&p.URL, &p.Status, &req, &p.Reason, &p.Title, &p.Description, &p.Image, &at); err != nil {
			return nil, err
		}
		p.Requested = req == 1
		if at > 0 {
			p.FetchedAt = time.Unix(at, 0)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// fetchCandidates は、MCPの確認で、保存の後に取得を頼む候補を返します。urls のうち、そのページに取れた（ok）行が
// 無いものを、並べ替えて返します。読むだけです（PAGES-INV-22）。
func (s *Store) fetchCandidates(ctx context.Context, id int64, urls []string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT url FROM page_link_previews WHERE page_id = ? AND status = 'ok'", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ok := map[string]bool{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		ok[u] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []string
	for _, u := range urls {
		if !ok[u] {
			out = append(out, u)
		}
	}
	slices.Sort(out)
	return out, nil
}

// RequestAll は、ページの全部の行の取得を頼みます（管理画面の「取り直す」）。頼んだ行があれば true です。
// 不変条件: PAGES-INV-22
func (s *Store) RequestAll(ctx context.Context, id int64) (bool, error) {
	n := int64(0)
	err := store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		rows, err := c.QueryContext(ctx, "SELECT url FROM page_link_previews WHERE page_id = ?", id)
		if err != nil {
			return err
		}
		var urls []string
		for rows.Next() {
			var u string
			if err := rows.Scan(&u); err != nil {
				_ = rows.Close()
				return err
			}
			urls = append(urls, u)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, u := range urls {
			res, err := c.ExecContext(ctx, "UPDATE page_link_previews SET requested = 1, requested_at = ?, token = ? WHERE page_id = ? AND url = ?", s.now().Unix(), newToken(), id, u)
			if err != nil {
				return err
			}
			k, err := res.RowsAffected()
			if err != nil {
				return err
			}
			n += k
		}
		return nil
	})
	return n > 0, err
}

// linkParts は、本文のリンクのプレビューに、保存した結果（取れた題名・説明・画像）を入れ、書く人への警告を返します。
// 取れていない・取れなかったリンクは、読む処理が決めたホスト名とパスの文字のリンクのままです（PAGES-INV-24）。
// 読み取りに失敗しても、公開ページは文字のリンクで描きます（記録は page_id だけ）。preview なら画像は管理者の経路で描きます。
func (f *Feature) linkParts(ctx context.Context, doc *richtext.Doc, pageID int64, preview bool) []string {
	if len(doc.LinkURLs()) == 0 {
		return nil
	}
	var saved []Preview
	if pageID != 0 {
		var err error
		if saved, err = f.store.Previews(ctx, pageID); err != nil {
			if !preview {
				f.logger.Error("pages link previews read failed", slog.Int64("page_id", pageID))
			}
			return []string{"リンク先のプレビューを読めなかったため、リンクは文字で表示されます。"}
		}
	}
	byURL := map[string]Preview{}
	var files []string
	for _, p := range saved {
		byURL[p.URL] = p
		if p.Status == previewOK && p.Image != "" {
			files = append(files, p.Image)
		}
	}
	images := map[string]features.MediaImage{}
	if len(files) > 0 {
		var err error
		if images, err = f.media.Images(ctx, files); err != nil {
			if !preview {
				f.logger.Error("pages link preview images failed", slog.Int64("page_id", pageID))
			}
			images = nil // 画像なしで描く
		}
	}
	unsaved, failed, busy, bar := 0, 0, 0, 0
	for i := range doc.Blocks {
		for j := range doc.Blocks[i].Links {
			l := &doc.Blocks[i].Links[j]
			if strings.ContainsAny(l.URL, "|｜") {
				bar++
			}
			p, ok := byURL[l.URL]
			switch {
			case !ok:
				unsaved++
				continue
			case p.Requested:
				busy++
			case p.Status == previewFailed:
				failed++
			}
			if p.Status != previewOK {
				continue
			}
			l.Title, l.Text = p.Title, p.Description // 行に書いた説明（Desc）は、描く側が先に出す（PAGES-INV-27）
			if img, ok := images[p.Image]; ok && p.Image != "" {
				l.Src, l.Width, l.Height = img.Src, img.Width, img.Height
				if preview {
					l.Src = img.AdminSrc
				}
			}
		}
	}
	var out []string
	if unsaved > 0 {
		out = append(out, "リンク先のプレビューは、保存すると取得します（"+strconv.Itoa(unsaved)+"件）。")
	}
	if busy > 0 {
		out = append(out, "リンク先のプレビューを取得中です（"+strconv.Itoa(busy)+"件）。少し待ってから画面を開き直してください。")
	}
	if failed > 0 {
		out = append(out, "リンク先のプレビューを取得できなかったリンクがあります（"+strconv.Itoa(failed)+"件）。文字のリンクで表示されます。")
	}
	if bar > 0 {
		out = append(out, "URLに「|」か「｜」を含むリンクの行があります（"+strconv.Itoa(bar)+"件）。説明を書くなら、URLの後ろに空白を入れてから「| 説明」と書いてください。")
	}
	return out
}

// previewJob は、ワーカーが取りに行く1件です。token は選んだときの値で、反映の照合に使います。
type previewJob struct {
	pageID      int64
	url         string
	token       string
	requestedAt int64 // 頼んだ順に読み進めるための位置
}

func (j previewJob) key() string { return strconv.FormatInt(j.pageID, 10) + " " + j.url }

// firstJob は、頼みを先頭から読むときの位置です。
var firstJob = previewJob{requestedAt: -1}

// requested は、頼まれている行を、頼んだ順（requested_at・page_id・url の昇順）に limit 件まで返します。
func (s *Store) requested(ctx context.Context, limit int) ([]previewJob, error) {
	return s.requestedAfter(ctx, firstJob, limit)
}

// requestedAfter は、頼んだ順で after より後ろの、頼まれている行を limit 件まで返します。ワーカーは、選べない行
// （実行中・反映に失敗した行）が続いても、この位置を進めて後ろの行まで読みます（先頭の行で詰まらない）。
func (s *Store) requestedAfter(ctx context.Context, after previewJob, limit int) ([]previewJob, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT page_id, url, token, COALESCE(requested_at, 0) FROM page_link_previews
		 WHERE requested = 1 AND (COALESCE(requested_at, 0), page_id, url) > (?, ?, ?)
		 ORDER BY COALESCE(requested_at, 0), page_id, url LIMIT ?`, after.requestedAt, after.pageID, after.url, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []previewJob
	for rows.Next() {
		var j previewJob
		if err := rows.Scan(&j.pageID, &j.url, &j.token, &j.requestedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// fetchResult は、取得の結果です。kind が空ならページが取れた（画像は image が空なら無い）。
type fetchResult struct {
	kind  string
	title string
	desc  string
	image string
}

// errStale は、照合が合わず、結果を捨てたことを示します。
var errStale = errors.New("pages: stale preview")

// applyPreview は、取得の結果を反映します。行の token が控えと一致するときだけ反映し、token を替え、頼みを消し、
// 参照を作り直します（同じトランザクション）。一致しなければ反映せず false を返します。
// 不変条件: PAGES-INV-25
func (s *Store) applyPreview(ctx context.Context, j previewJob, r fetchResult) (bool, error) {
	now := s.now().Unix()
	err := store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		var status, body string
		err := c.QueryRowContext(ctx, "SELECT l.status, p.body FROM page_link_previews l JOIN pages p ON p.id = l.page_id WHERE l.page_id = ? AND l.url = ? AND l.token = ?", j.pageID, j.url, j.token).Scan(&status, &body)
		if errors.Is(err, sql.ErrNoRows) {
			return errStale
		}
		if err != nil {
			return err
		}
		switch {
		case r.kind == "":
			_, err = c.ExecContext(ctx, "UPDATE page_link_previews SET status = 'ok', reason = '', title = ?, description = ?, image = ?, fetched_at = ?, requested = 0, requested_at = NULL, token = ? WHERE page_id = ? AND url = ?", r.title, r.desc, r.image, now, newToken(), j.pageID, j.url)
		case status == previewOK:
			_, err = c.ExecContext(ctx, "UPDATE page_link_previews SET reason = ?, requested = 0, requested_at = NULL, token = ? WHERE page_id = ? AND url = ?", r.kind, newToken(), j.pageID, j.url)
		default:
			_, err = c.ExecContext(ctx, "UPDATE page_link_previews SET status = 'failed', reason = ?, title = '', description = '', image = '', requested = 0, requested_at = NULL, token = ? WHERE page_id = ? AND url = ?", r.kind, newToken(), j.pageID, j.url)
		}
		if err != nil {
			return err
		}
		return s.pageRefs(ctx, c, j.pageID, body)
	})
	if errors.Is(err, errStale) {
		return false, nil
	}
	return err == nil, err
}
