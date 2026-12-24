package linkpreview

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestCheckAddr は、宛先の検査が、内部・予約の範囲と443以外のポートを拒み、公開のアドレスの443だけを通すことを確かめる
// （docs/plans/link-preview-plan.md 5.4節の一覧）。
// 不変条件: PAGES-INV-23
func TestCheckAddr(t *testing.T) {
	allowed := []string{
		"93.184.215.14:443", "1.1.1.1:443", "8.8.8.8:443", "100.63.255.255:443", "100.128.0.0:443", "198.17.255.255:443",
		"198.20.0.0:443", "223.255.255.255:443", "[2606:2800:21f:cb07:6820:80da:af6b:8b2c]:443", "[2a00:1450:4001::1]:443",
	}
	blocked := []string{
		"127.0.0.1:443", "127.255.255.254:443", "10.0.0.1:443", "10.255.255.255:443", "172.16.0.1:443", "172.31.255.255:443",
		"192.168.1.1:443", "169.254.169.254:443", "0.0.0.0:443", "0.1.2.3:443", "100.64.0.1:443", "100.127.255.255:443",
		"192.0.0.8:443", "192.0.2.1:443", "192.88.99.1:443", "198.18.0.1:443", "198.19.255.255:443", "198.51.100.1:443",
		"203.0.113.1:443", "224.0.0.1:443", "239.255.255.250:443", "240.0.0.1:443", "255.255.255.255:443",
		"[::1]:443", "[::]:443", "[fe80::1]:443", "[fc00::1]:443", "[fd12:3456::1]:443", "[fec0::1]:443", "[ff02::1]:443",
		"[::ffff:127.0.0.1]:443", "[::ffff:10.0.0.1]:443", "[::ffff:169.254.169.254]:443", "[64:ff9b::a00:1]:443",
		"[64:ff9b:1::1]:443", "[100::1]:443", "[2001::1]:443", "[2001:db8::1]:443", "[2002:a00:1::1]:443",
		"93.184.215.14:80", "93.184.215.14:8443", "[2606:2800:21f:cb07:6820:80da:af6b:8b2c]:80",
	}
	for _, s := range allowed {
		if err := checkAddr(s); err != nil {
			t.Errorf("%s: want allowed, got %v", s, err)
		}
	}
	for _, s := range blocked {
		if err := checkAddr(s); err == nil {
			t.Errorf("%s: want blocked", s)
		}
	}
	for _, s := range []string{"", "x", "1.2.3.4", "[fe80::1%eth0]:443", "1.2.3.4:443:1", "[::1:443"} {
		if err := checkAddr(s); err == nil {
			t.Errorf("%q: unreadable address must be blocked", s)
		}
	}
}

// TestCheckURL は、https・ポート443（か省略）・利用者の情報が無い・ホストがあるURLだけを通すことを確かめる。
// 不変条件: PAGES-INV-23
func TestCheckURL(t *testing.T) {
	for _, s := range []string{"https://example.com", "https://example.com:443/a?b=1", "https://例え.jp/"} {
		if err := checkURL(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{
		"http://example.com", "HTTPS://example.com", "https://example.com:8443/", "https://user@example.com/",
		"https://user:pw@example.com/", "https:///a", "https://exa%6dple.com/", "ftp://example.com", "//example.com", "/a", "",
	} {
		if err := checkURL(s); err == nil {
			t.Errorf("%s: want rejected", s)
		}
	}
}

// fake は、偽のHTTPSサーバーです。test.example 等の名前を、宛先の検査を外さずにこのサーバーへつなぎます。
type fake struct {
	srv   *httptest.Server
	mu    sync.Mutex
	conns int // 新しく張られた接続の数
}

func newFake(t *testing.T, h http.HandlerFunc, http2 bool) *fake {
	t.Helper()
	f := &fake{}
	f.srv = httptest.NewUnstartedServer(h)
	f.srv.EnableHTTP2 = http2
	f.srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			f.mu.Lock()
			f.conns++
			f.mu.Unlock()
		}
	}
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	return f
}

// fetcher は、試験用に、名前の引き先と接続先だけを偽のサーバーへ差し替えた Fetcher を作ります。
// 宛先の検査（check）は外さず、偽のサーバーのアドレスだけを通すものに替えます。ほかのアドレスへの転送は今の検査で拒まれます。
func (f *fake) fetcher(t *testing.T) *Fetcher {
	t.Helper()
	fe := New()
	addr := f.srv.Listener.Addr().String()
	fe.check = func(a string) error {
		if a == addr {
			return nil
		}
		return checkAddr(a)
	}
	pool := x509.NewCertPool()
	pool.AddCert(f.srv.Certificate())
	fe.transport.TLSClientConfig = &tls.Config{RootCAs: pool, ServerName: "example.com", MinVersion: tls.VersionTLS12}
	fe.transport.DialContext = func(ctx context.Context, network, a string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(a)
		if strings.HasSuffix(host, ".test") {
			a = addr
		}
		return fe.dialer.DialContext(ctx, network, a)
	}
	return fe
}

func htmlPage(h string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, h)
	}
}

func kindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return "?"
}

// TestPage_ReadsHead は、<head> の og:* を読み、無ければ <title>・description に戻り、相対の画像を最終のURLから解決し、
// <body> の後・コメント・<script> の中の meta を読まないことを確かめる。
func TestPage_ReadsHead(t *testing.T) {
	cases := []struct {
		name, body string
		want       Page
	}{
		{"og", `<html><head><title>T</title><meta property="og:title" content=" OG  題名 "><meta property="og:description" content="説明"><meta property="og:image" content="/img/a.png"></head><body></body></html>`,
			Page{Title: "OG 題名", Description: "説明", Image: "https://a.test/img/a.png"}},
		{"fallback", `<html><head><title>
 ふつうの題名 </title><meta name="description" content="普通の説明"></head></html>`, Page{Title: "ふつうの題名", Description: "普通の説明"}},
		{"body ignored", `<html><head><title>A</title></head><body><meta property="og:title" content="B"></body></html>`, Page{Title: "A"}},
		{"comment and script", `<head><!-- <meta property="og:title" content="X"> --><script>var s='<meta property="og:title" content="Y">'</script><title>Z</title></head>`, Page{Title: "Z"}},
		{"control chars", "<head><title>a\x01b\tc</title><meta property=\"og:image\" content=\"http://insecure.example/x.png\"></head>", Page{Title: "ab c"}},
		{"long", "<head><title>" + strings.Repeat("あ", 150) + "</title><meta name=description content=\"" + strings.Repeat("い", 250) + "\"></head>",
			Page{Title: strings.Repeat("あ", 99) + "…", Description: strings.Repeat("い", 199) + "…"}},
		{"exact length", "<head><title>" + strings.Repeat("あ", 100) + "</title><meta name=description content=\"" + strings.Repeat("い", 200) + " \"></head>",
			Page{Title: strings.Repeat("あ", 100), Description: strings.Repeat("い", 200)}},
		{"cut after space", "<head><title>" + strings.Repeat("あ", 98) + " う え</title></head>",
			Page{Title: strings.Repeat("あ", 98) + "…"}},
		{"og empty after cleaning", "<head><title>普通の題名</title><meta property=\"og:title\" content=\"&#x200B;\"><meta property=\"og:description\" content=\" \x01 \"><meta name=\"description\" content=\"普通の説明\"></head>",
			Page{Title: "普通の題名", Description: "普通の説明"}},
		{"first image",`<head><title>a</title><meta property="og:image" content="https://b.test/1.jpg"><meta property="og:image" content="https://b.test/2.jpg"></head>`,
			Page{Title: "a", Image: "https://b.test/1.jpg"}},
	}
	for _, c := range cases {
		fk := newFake(t, htmlPage(c.body), false)
		got, err := fk.fetcher(t).Page(context.Background(), "https://a.test/page")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestPage_Failures は、失敗の分類を確かめる。
// 不変条件: PAGES-INV-23
func TestPage_Failures(t *testing.T) {
	cases := []struct {
		name string
		h    http.HandlerFunc
		want Kind
	}{
		{"404", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) }, KindHTTP},
		{"json", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"title":"x"}`)
		}, KindFormat},
		{"sjis", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=Shift_JIS")
			fmt.Fprint(w, "<title>x</title>")
		}, KindFormat},
		{"meta charset", htmlPage(`<head><meta charset="euc-jp"><title>x</title></head>`), KindFormat},
		{"bad utf-8", htmlPage("<head><title>\xff\xfe</title></head>"), KindFormat},
		{"no title", htmlPage("<head></head><body>x</body>"), KindFormat},
		{"big header", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Big", strings.Repeat("a", 20<<10))
			htmlPage("<title>x</title>")(w, nil)
		}, KindHTTP},
		{"to http", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://a.test/", http.StatusFound) }, KindBlocked},
		{"to inside", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://169.254.169.254/latest/meta-data/", http.StatusFound)
		}, KindBlocked},
		{"to user", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://u@a.test/", http.StatusFound)
		}, KindBlocked},
		{"to port", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://a.test:8443/", http.StatusFound)
		}, KindBlocked},
		{"loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again", http.StatusFound) }, KindBlocked},
	}
	for _, c := range cases {
		fk := newFake(t, c.h, false)
		_, err := fk.fetcher(t).Page(context.Background(), "https://a.test/")
		if got := kindOf(err); got != c.want {
			t.Errorf("%s: got %s (%v), want %s", c.name, got, err, c.want)
		}
	}
}

// TestPage_Redirects は、転送を3回まで追い、4回目で止めることを確かめる。
func TestPage_Redirects(t *testing.T) {
	hops := func(n int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var i int
			fmt.Sscanf(r.URL.Path, "/%d", &i)
			if i < n {
				http.Redirect(w, r, fmt.Sprintf("https://b.test/%d", i+1), http.StatusFound)
				return
			}
			htmlPage("<title>end</title>")(w, r)
		}
	}
	if p, err := newFake(t, hops(3), false).fetcher(t).Page(context.Background(), "https://a.test/0"); err != nil || p.Title != "end" {
		t.Errorf("3 redirects: %+v %v", p, err)
	}
	if _, err := newFake(t, hops(4), false).fetcher(t).Page(context.Background(), "https://a.test/0"); kindOf(err) != KindBlocked {
		t.Errorf("4 redirects: %v", err)
	}
}

// TestPage_LargeBody は、512KiBを超える本文でも、それまでに読めた <head> の値を使い、読むのをやめることを確かめる。
func TestPage_LargeBody(t *testing.T) {
	fk := newFake(t, htmlPage("<head><title>big</title>"+strings.Repeat("<!-- x -->", 100000)+"</head>"), false)
	p, err := fk.fetcher(t).Page(context.Background(), "https://a.test/")
	if err != nil || p.Title != "big" {
		t.Errorf("got %+v %v", p, err)
	}
	fk = newFake(t, htmlPage("<head>"+strings.Repeat("<!-- x -->", 60000)+"<title>late</title></head>"), false)
	if _, err := fk.fetcher(t).Page(context.Background(), "https://a.test/"); kindOf(err) != KindFormat {
		t.Errorf("title after the limit must not be read: %v", err)
	}
}

// TestPage_Timeout は、遅い応答を期限で切り、timeout にすることを確かめる。
func TestPage_Timeout(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fk := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}, false)
	fe := fk.fetcher(t)
	fe.pageTimeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := fe.Page(context.Background(), "https://a.test/"); kindOf(err) != KindTimeout {
		t.Errorf("got %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

// TestFetch_Connection は、HTTP/2で話さず、接続を使い回さず、Cookieを送らず、プロキシの環境変数を使わないことを確かめる。
// 不変条件: PAGES-INV-23
func TestFetch_Connection(t *testing.T) {
	proxyHit := false
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxyHit = true }))
	t.Cleanup(proxy.Close)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("HTTP_PROXY", proxy.URL)
	var protos []int
	var cookies []string
	var mu sync.Mutex
	fk := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		protos = append(protos, r.ProtoMajor)
		cookies = append(cookies, r.Header.Get("Cookie"))
		mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "s", Value: "1"})
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/next", http.StatusFound)
			return
		}
		htmlPage("<title>x</title>")(w, r)
	}, true)
	fe := fk.fetcher(t)
	for range 2 {
		if _, err := fe.Page(context.Background(), "https://a.test/"); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range protos {
		if p != 1 {
			t.Errorf("spoke HTTP/%d", p)
		}
	}
	for _, c := range cookies {
		if c != "" {
			t.Errorf("sent a cookie %q", c)
		}
	}
	if fk.conns != len(protos) {
		t.Errorf("connections reused: %d connections for %d requests", fk.conns, len(protos))
	}
	if proxyHit {
		t.Error("used the proxy from the environment")
	}
}

// TestFetch_RealDialerBlocks は、差し替えの無い本番のままの Fetcher が、名前を引いた先（localhost）・IPリテラル・
// 偽のサーバー（127.0.0.1）へ接続しないことを確かめる。
// 不変条件: PAGES-INV-23
func TestFetch_RealDialerBlocks(t *testing.T) {
	hit := false
	fk := newFake(t, func(http.ResponseWriter, *http.Request) { hit = true }, false)
	fe := New()
	urls := []string{"https://localhost/", "https://127.0.0.1/", "https://169.254.169.254/"}
	if l, err := net.Listen("tcp6", "[::1]:0"); err == nil {
		_ = l.Close()
		urls = append(urls, "https://[::1]/")
	} else if _, err := fe.Page(context.Background(), "https://[::1]/"); err == nil {
		// IPv6 の無い環境（コンテナ等）では、宛先の検査より前に OS が接続を拒むので、拒んだ理由までは決めない。
		// 検査そのものは TestCheckAddr が [::1] でも確かめている
		t.Error("[::1]: got a page without IPv6")
	}
	for _, u := range urls {
		if _, err := fe.Page(context.Background(), u); kindOf(err) != KindBlocked {
			t.Errorf("%s: got %v", u, err)
		}
	}
	if _, err := fe.Page(context.Background(), fk.srv.URL+"/"); kindOf(err) != KindBlocked {
		t.Errorf("test server: got %v", err)
	}
	if hit {
		t.Error("reached the server")
	}
}

// TestImage は、画像の取得を確かめる。JPEG・PNGだけで、上限を超えたら size、ほかの形式は format。
func TestImage(t *testing.T) {
	img := func(ct string, n int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", ct)
			_, _ = w.Write([]byte(strings.Repeat("x", n)))
		}
	}
	fe := newFake(t, img("image/png", 100), false).fetcher(t)
	if b, err := fe.Image(context.Background(), "https://a.test/a.png"); err != nil || len(b) != 100 {
		t.Errorf("png: %d %v", len(b), err)
	}
	fe = newFake(t, img("image/jpeg", 2000), false).fetcher(t)
	fe.maxImage = 1000
	if _, err := fe.Image(context.Background(), "https://a.test/a.jpg"); kindOf(err) != KindSize {
		t.Errorf("too large: %v", err)
	}
	fe = newFake(t, img("image/webp", 10), false).fetcher(t)
	if _, err := fe.Image(context.Background(), "https://a.test/a.webp"); kindOf(err) != KindFormat {
		t.Errorf("webp: %v", err)
	}
	fe = newFake(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://10.0.0.1/x.png", http.StatusFound)
	}, false).fetcher(t)
	if _, err := fe.Image(context.Background(), "https://a.test/a.png"); kindOf(err) != KindBlocked {
		t.Errorf("image redirect to inside: %v", err)
	}
}

// TestError_HidesURL は、誤りの文にURL・相手の応答を含めないことを確かめる（ログに出さないため）。
// 不変条件: PAGES-INV-8
func TestError_HidesURL(t *testing.T) {
	fe := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/canary-secret", http.StatusFound)
	}, false).fetcher(t)
	_, err := fe.Page(context.Background(), "https://a.test/canary-path?q=canary-query")
	if err == nil || strings.Contains(err.Error(), "canary") || strings.Contains(err.Error(), "a.test") || strings.Contains(err.Error(), "169.254") {
		t.Errorf("error text: %v", err)
	}
}
