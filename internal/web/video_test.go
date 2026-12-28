package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"minimal-web-kit/internal/store"
)

// videoServer は、書き込みの期限が短いサーバーで、content を static/<name> として配ります。
func videoServer(t *testing.T, name string, content []byte, timeout time.Duration) string {
	t.Helper()
	withAsset(t, name, content)
	s := store.NewMemoryStore()
	h, err := NewHandler(s, NewSessionManager(s, false), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h.Routes(nil, nil))
	srv.Config.WriteTimeout = timeout
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL + "/static/" + name
}

// 動画は、サーバー全体の書き込みの期限を過ぎても途中で切れないこと。ほかのファイルの期限は延ばさないこと。
func TestVideo_OutlivesWriteTimeout(t *testing.T) {
	const timeout = 200 * time.Millisecond
	content := bytes.Repeat([]byte("0123456789abcdef"), 4<<20) // 64MiB。ソケットのバッファに収まらない大きさ
	for name, complete := range map[string]bool{"video/test.mp4": true, "img/test.png": false} {
		res, err := http.Get(videoServer(t, name, content, timeout))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * timeout) // 読み手が遅い回線の代わり
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if got := err == nil && n == int64(len(content)); got != complete {
			t.Errorf("%s: complete = %v (%d bytes, %v), want %v", name, got, n, err, complete)
		}
	}
}

// 動画は途中から取れ、中身が変わっていれば If-Range で全体を返すこと（シークと再接続のため）。
func TestVideo_Range(t *testing.T) {
	content := []byte("0123456789")
	url := videoServer(t, "video/test.mp4", content, time.Minute)
	for _, tc := range []struct {
		ifRange string
		status  int
		body    string
	}{
		{"", http.StatusPartialContent, "456789"},
		{`"` + ContentVersion(content) + `"`, http.StatusPartialContent, "456789"},
		{`"old"`, http.StatusOK, "0123456789"},
	} {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Range", "bytes=4-")
		if tc.ifRange != "" {
			req.Header.Set("If-Range", tc.ifRange)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tc.status || string(body) != tc.body || res.Header.Get("Content-Type") != "video/mp4" {
			t.Errorf("If-Range %q: %d %q %s", tc.ifRange, res.StatusCode, body, res.Header.Get("Content-Type"))
		}
	}
}
