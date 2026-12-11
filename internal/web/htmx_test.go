package web

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"log/slog"
	"net/http/httptest"
	"testing"

	"minimal-web-kit/internal/store"
)

// 同梱の htmx が、記録した版（third_party/htmx/README.md のハッシュ）のままであること。
// ライセンスと説明は static/ の外に置き、配信しないこと。
func TestHTMX_VendoredVersion(t *testing.T) {
	body, err := fs.ReadFile(embeddedFS, "static/js/htmx.min.js")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717" {
		t.Fatal("vendored htmx differs from recorded version (internal/web/third_party/htmx/README.md)")
	}
	if _, err := AssetURL("js/htmx.min.js"); err != nil {
		t.Fatal(err)
	}
	s := store.NewMemoryStore()
	h, err := NewHandler(s, NewSessionManager(s, false), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	routes := h.Routes(nil, nil)
	for path, want := range map[string]int{"/static/js/htmx.min.js": 200, "/static/js/LICENSE": 404, "/static/third_party/htmx/LICENSE": 404} {
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
}
