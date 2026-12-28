package site

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// 動画を置いたサイトだけに動画の節を出し、自動で再生せず、再生するまで読み込まないこと。
// ユースケース: UC-SITE-1
func TestSiteFeature_PromoVideoIsOptional(t *testing.T) {
	if raw, err := os.ReadFile("views/index.html"); err != nil || !strings.Contains(string(raw), "<!-- kit-landing:") {
		t.Skip("the top page is not the kit's landing page")
	}
	f := NewFeature(slog.New(slog.NewTextHandler(io.Discard, nil)))
	get := func() string {
		rec := httptest.NewRecorder()
		f.HandleRoot(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		return rec.Body.String()
	}

	f.promoVideo, f.promoPoster = "", ""
	if body := get(); strings.Contains(body, "<video") || strings.Contains(body, `id="promo"`) {
		t.Fatal("the video section must be hidden without a video")
	}

	f.promoVideo, f.promoPoster = "/static/video/promo.mp4?v=1", "/static/video/promo.jpg?v=2"
	_, tag, ok := strings.Cut(get(), "<video ")
	tag, _, _ = strings.Cut(tag, ">")
	if !ok || strings.Contains(tag, "autoplay") {
		t.Fatalf("the video must be shown and must not autoplay: %s", tag)
	}
	for _, want := range []string{"controls", `preload="none"`, "playsinline", `src="/static/video/promo.mp4?v=1"`, `poster="/static/video/promo.jpg?v=2"`, "aria-label="} {
		if !strings.Contains(tag, want) {
			t.Errorf("video tag misses %s: %s", want, tag)
		}
	}
}
