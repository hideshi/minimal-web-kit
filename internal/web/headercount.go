package web

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"minimal-web-kit/internal/store"
)

// HeaderCount は、ヘッダーのリンク（HeaderLinks）に添える、閲覧者ごとの数の出どころです（例: 物販の「カート」の点数）。
type HeaderCount struct {
	Href string // 数を添えるリンク（HeaderLinks の Href と同じ）
	Unit string // 数の後ろに付ける語（例: "点"）。読み上げでも何の数か分かるようにする
	// Read は、所有者の数を読みます。何も書き込みません。0以下なら数を出しません。
	Read func(ctx context.Context, owner store.OwnerID) (int, error)
}

// HeaderCountValue は、描画に渡す、リンク1つの数です。
type HeaderCountValue struct {
	N    int
	Unit string
}

// HeaderCounts は、有効な機能が申告した数の出どころをまとめたものです。起動時に1つ作り、公開の画面を描く機能に配ります。
type HeaderCounts struct {
	sm     *SessionManager
	logger *slog.Logger
	counts []HeaderCount
}

func NewHeaderCounts(sm *SessionManager, logger *slog.Logger, counts []HeaderCount) *HeaderCounts {
	return &HeaderCounts{sm: sm, logger: logger, counts: counts}
}

// values は、要求の閲覧者の数を読みます。セッションは読むだけで、発行・延長・消去をしません。
// 読めなければ、数を出さずに画面を描きます（数のために公開の画面を止めない）。
func (c *HeaderCounts) values(r *http.Request) map[string]HeaderCountValue {
	owner, err := c.sm.PeekOwner(r)
	if err != nil {
		c.logFailure(r)
		return nil
	}
	if owner == "" {
		return nil
	}
	out := map[string]HeaderCountValue{}
	for _, hc := range c.counts {
		n, err := hc.Read(r.Context(), owner)
		if err != nil {
			c.logFailure(r)
			continue
		}
		if n > 0 {
			out[hc.Href] = HeaderCountValue{N: n, Unit: hc.Unit}
		}
	}
	return out
}

// logFailure は、固定の文だけを記録します。閲覧者が途中で閉じたときは、障害ではないので記録しません。
func (c *HeaderCounts) logFailure(r *http.Request) {
	if r.Context().Err() == nil {
		c.logger.Error("header count failed")
	}
}

// HeaderCountSlot は、ヘッダーの数の出どころを持ち、画面のデータに加えます。
// PublicNavigation を埋め込んだ機能は、そのまま使えます。
type HeaderCountSlot struct {
	counts *HeaderCounts
}

// SetHeaderCounts は起動時に設定を受け取ります。
func (s *HeaderCountSlot) SetHeaderCounts(c *HeaderCounts) { s.counts = c }

// AddHeaderCounts は、公開の画面の処理が、描画の前に呼びます。呼ばない画面（お問い合わせ等）では、数を出さず、Cookieも読みません。
// 数を出す機能が無ければ何もしません。応答をキャッシュさせない指定は、経路の側（noCacheHTML）がまとめて付けます。
func (s *HeaderCountSlot) AddHeaderCounts(r *http.Request, data map[string]any) {
	if s.counts != nil {
		data["HeaderCounts"] = s.counts.values(r)
	}
}

// headerCount は、リンク href に添える数を返します。無ければ nil です（テンプレートの with で使う）。
func headerCount(counts any, href string) *HeaderCountValue {
	m, _ := counts.(map[string]HeaderCountValue)
	if v, ok := m[href]; ok {
		return &v
	}
	return nil
}

// noCacheHTML は、HTMLの応答に public のキャッシュを許さないようにします。ヘッダーに閲覧者ごとの数を出すサイトで使います。
// Cookie の無い人の応答も対象です。前段のキャッシュに残ると、数のある人にも数の無い画面が返り、
// 本人のブラウザに残ると、カートに入れた後に戻った画面に前の数が出るためです。
// 画面ごとの指定に頼らず、ここで1か所で守ります。HTMLでない応答（CSS・画像・sitemap・API）は変えません。
func noCacheHTML(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&noCacheHTMLWriter{ResponseWriter: w}, r)
	})
}

type noCacheHTMLWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *noCacheHTMLWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		h := w.Header()
		if strings.HasPrefix(h.Get("Content-Type"), "text/html") && strings.HasPrefix(h.Get("Cache-Control"), "public") {
			h.Set("Cache-Control", "no-store, max-age=0")
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *noCacheHTMLWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *noCacheHTMLWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
