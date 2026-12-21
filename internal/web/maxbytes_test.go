package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 本文の上限は、登録した経路だけが広がり、ほかの経路は既定のまま。
func TestMaxBytesByRoute(t *testing.T) {
	read := func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", read)
	mux.HandleFunc("POST /upload/{id}", read)
	mux.HandleFunc("POST /other", read)
	h := maxBytesByRoute(mux, map[string]int64{"POST /upload": 100}, 10)(mux)
	for _, c := range []struct {
		path string
		size int
		want int
	}{
		{"/upload", 100, http.StatusOK},
		{"/upload", 101, http.StatusRequestEntityTooLarge},
		{"/upload/1", 11, http.StatusRequestEntityTooLarge},
		{"/other", 10, http.StatusOK},
		{"/other", 11, http.StatusRequestEntityTooLarge},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", c.path, strings.NewReader(strings.Repeat("x", c.size))))
		if w.Code != c.want {
			t.Errorf("%s %d: %d", c.path, c.size, w.Code)
		}
	}
}

// 上限を決めて登録した独立経路だけが既定より広い本文を受け、ログの出力の外側で上限が掛かる。
func TestIsolatedMux_HandleLimited(t *testing.T) {
	h, err := NewHandler(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	read := func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}
	routes, err := h.RoutesWithIsolated(nil, nil, func(mux *IsolatedMux) {
		mux.HandleLimited("POST /small", 10, read)
		mux.HandleLimited("POST /large", 2*defaultMaxBody, read)
		mux.HandleFunc("POST /default", read)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		size int
		want int
	}{
		{"/small", 10, http.StatusOK},
		{"/small", 11, http.StatusRequestEntityTooLarge},
		{"/large", 2 * defaultMaxBody, http.StatusOK},
		{"/large", 2*defaultMaxBody + 1, http.StatusRequestEntityTooLarge},
		{"/default", defaultMaxBody, http.StatusOK},
		{"/default", defaultMaxBody + 1, http.StatusRequestEntityTooLarge},
	} {
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequest("POST", c.path, strings.NewReader(strings.Repeat("x", c.size))))
		if w.Code != c.want {
			t.Errorf("%s %d: %d", c.path, c.size, w.Code)
		}
	}
}

// ResponseController が、ログの包みの内側の ResponseWriter に届く。
func TestStatusResponseWriter_Unwrap(t *testing.T) {
	inner := httptest.NewRecorder()
	rw := &statusResponseWriter{ResponseWriter: inner}
	if rw.Unwrap() != http.ResponseWriter(inner) {
		t.Fatal("Unwrap must return the inner writer")
	}
}
