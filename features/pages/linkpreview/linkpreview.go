// Package linkpreview は、固定ページのリンクのプレビューのために、リンク先の <head> の題名・説明・画像と、画像を取りに行きます。
// 外へ出ていく通信を、宛先の検査つきの1つの経路だけに通します（docs/plans/link-preview-plan.md の5.4節、PAGES-INV-23）。
// 本番のコードには、宛先の検査・接続の経路を外から差し替える口を置きません（linkpreview_ast_test.go が確かめます）。
package linkpreview

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Kind は、取得の失敗の固定の分類です。DBの reason に保存し、ログに出します。
type Kind string

// 失敗の分類（docs/domain/pages.md の取得の状態）。
const (
	KindBlocked Kind = "blocked" // URL・宛先・転送の検査で拒んだ
	KindTimeout Kind = "timeout" // 期限を過ぎた
	KindHTTP    Kind = "http"    // 接続・TLS・200以外の応答
	KindFormat  Kind = "format"  // 形式・文字コードが違う、題名が無い
	KindSize    Kind = "size"    // 画像が上限を超えた
)

// Error は取得の失敗です。文にURL・相手の応答を含めません（PAGES-INV-8）。
type Error struct{ Kind Kind }

func (e *Error) Error() string { return "linkpreview: " + string(e.Kind) }

func fail(k Kind) error { return &Error{Kind: k} }

// Page は、リンク先の <head> から読んだ値です。
type Page struct {
	Title       string
	Description string
	Image       string // og:image の絶対URL（checkURL を通ったもの）。無ければ空
}

// 上限（docs/plans/link-preview-plan.md の5.3節・5.4節・5.5節）。
const (
	pageTimeout     = 5 * time.Second
	imageTimeout    = 5 * time.Second
	tlsTimeout      = 3 * time.Second
	maxHeaderBytes  = 16 << 10
	maxPageBytes    = 512 << 10
	maxImageBytes   = 8_000_000 // メディアの受け取る上限と同じ
	maxRedirects    = 3
	maxTitleRunes   = 100
	maxDescRunes    = 200
	userAgent       = "minimal-web-kit-linkpreview"
	httpsPort       = 443
	maxAttributeLen = 4096
)

// Fetcher は、検査つきの経路で取りに行きます。New だけで作ります。
type Fetcher struct {
	client       *http.Client
	transport    *http.Transport
	dialer       *net.Dialer
	check        func(addr string) error // 実際に接続するアドレスの検査。本番は checkAddr
	pageTimeout  time.Duration
	imageTimeout time.Duration
	maxImage     int64
}

// New は、本番の Fetcher を作ります。
func New() *Fetcher { return newClient() }

// newClient は、検査つきの経路を作る唯一の場所です。HTTPのクライアント・Transport・Dialer を作り、
// 接続の関数を入れるのはここだけです（PAGES-INV-23）。
func newClient() *Fetcher {
	f := &Fetcher{check: checkAddr, pageTimeout: pageTimeout, imageTimeout: imageTimeout, maxImage: maxImageBytes}
	f.dialer = &net.Dialer{
		Timeout: pageTimeout,
		// 名前を引いた後、実際に接続するアドレスごとに呼ばれる。名前の引き直しで内部へ向ける手口にも効く
		Control: func(_, address string, _ syscall.RawConn) error { return f.check(address) },
	}
	f.transport = &http.Transport{
		Proxy:                  nil, // 環境変数のプロキシを使わない
		DialContext:            f.dialer.DialContext,
		TLSHandshakeTimeout:    tlsTimeout,
		DisableKeepAlives:      true, // 接続を使い回さない
		DisableCompression:     true, // 数える量と受け取る量を一致させる
		MaxResponseHeaderBytes: maxHeaderBytes,
		ForceAttemptHTTP2:      false,
		TLSNextProto:           map[string]func(string, *tls.Conn) http.RoundTripper{}, // HTTP/2 を使わない
	}
	f.client = &http.Client{
		Transport: f.transport,
		Jar:       nil, // Cookie を送らない・受け取らない
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fail(KindBlocked)
			}
			if checkURL(req.URL.String()) != nil {
				return fail(KindBlocked)
			}
			return nil
		},
	}
	return f
}

// errBlocked は、宛先の検査で拒んだことを示します。
var errBlocked = errors.New("linkpreview: address blocked")

// v4Blocked・v6Blocked は、標準の判定に加えて拒む範囲です（docs/plans/link-preview-plan.md の5.4節）。
// キットが決めた固定の方針で、予約された範囲の全部を網羅する保証ではありません。
var (
	v4Blocked = prefixes("0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "255.255.255.255/32")
	v6Blocked = prefixes("64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16", "fc00::/7",
		"fec0::/10", "::/128", "::1/128")
)

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// checkAddr は、実際に接続するアドレス（"ip:port"）を確かめます。読めない・ゾーンがある・443以外・
// 内部と予約の範囲は拒み、それ以外の公開のアドレスだけを通します。
func checkAddr(address string) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || ap.Port() != httpsPort {
		return errBlocked
	}
	a := ap.Addr()
	if a.Zone() != "" {
		return errBlocked
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return errBlocked
	}
	list := v6Blocked
	if a.Is4() {
		list = v4Blocked
	}
	for _, p := range list {
		if p.Contains(a) {
			return errBlocked
		}
	}
	return nil
}

// checkURL は、https・ポート443（か省略）・利用者の情報が無い・ホストがあり % を含まないURLだけを通します。
func checkURL(raw string) error {
	if !strings.HasPrefix(raw, "https://") {
		return errBlocked
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.Contains(u.Host, "%") {
		return errBlocked
	}
	if p := u.Port(); p != "" && p != "443" {
		return errBlocked
	}
	return nil
}

// get は、検査つきの経路で1つのURLを取り、200の応答を返します。呼んだ側が本文を必ず閉じます。
func (f *Fetcher) get(ctx context.Context, raw string) (*http.Response, error) {
	if checkURL(raw) != nil {
		return nil, fail(KindBlocked)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, fail(KindBlocked)
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := f.client.Do(req) // #nosec G107 G704 -- URLは checkURL を通り、接続は宛先の検査つきの Dialer だけを通る
	if err != nil {
		return nil, classify(err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fail(KindHTTP)
	}
	return res, nil
}

// classify は、通信の誤りを固定の分類にします。誤りの文は捨てます（URLを含むため）。
func classify(err error) error {
	var e *Error
	switch {
	case errors.As(err, &e):
		return e
	case errors.Is(err, errBlocked):
		return fail(KindBlocked)
	case errors.Is(err, context.DeadlineExceeded):
		return fail(KindTimeout)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fail(KindTimeout)
	}
	return fail(KindHTTP)
}

// Page は、ページの <head> を読みます。題名が取れなければ format の失敗です。
func (f *Fetcher) Page(ctx context.Context, raw string) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, f.pageTimeout)
	defer cancel()
	res, err := f.get(ctx, raw)
	if err != nil {
		return Page{}, err
	}
	defer func() { _ = res.Body.Close() }()
	mt, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mt != "text/html" || !utf8Charset(params["charset"]) {
		return Page{}, fail(KindFormat)
	}
	p, err := readHead(io.LimitReader(res.Body, maxPageBytes))
	if err != nil {
		if ctx.Err() != nil {
			return Page{}, fail(KindTimeout)
		}
		return Page{}, err
	}
	if p.Image != "" {
		p.Image = resolve(res.Request.URL, p.Image)
	}
	return p, nil
}

func utf8Charset(cs string) bool {
	cs = strings.ToLower(strings.TrimSpace(cs))
	return cs == "" || cs == "utf-8" || cs == "utf8"
}

// resolve は、画像のURLを最終のURLから解決し、checkURL を通れば返します。
func resolve(base *url.URL, ref string) string {
	u, err := base.Parse(ref)
	if err != nil {
		return ""
	}
	s := u.String()
	if checkURL(s) != nil {
		return ""
	}
	return s
}

// readHead は、<head> の中の <title> と <meta> だけを読みます。</head> か <body> の開始で読むのをやめます。
func readHead(r io.Reader) (Page, error) {
	z := html.NewTokenizer(r)
	z.SetMaxBuf(maxPageBytes)
	var title, ogTitle, desc, ogDesc, ogImage string
	inTitle := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			goto done
		case html.TextToken:
			if inTitle {
				title += string(z.Text())
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch atom.Lookup(name) {
			case atom.Title:
				inTitle = false
			case atom.Head:
				goto done
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			switch atom.Lookup(name) {
			case atom.Body:
				goto done
			case atom.Title:
				inTitle = tt == html.StartTagToken
			case atom.Meta:
				if !hasAttr {
					continue
				}
				attrs := map[string]string{}
				for {
					k, v, more := z.TagAttr()
					if len(v) <= maxAttributeLen {
						attrs[string(k)] = string(v)
					}
					if !more {
						break
					}
				}
				if cs, ok := attrs["charset"]; ok && !utf8Charset(cs) {
					return Page{}, fail(KindFormat)
				}
				if strings.EqualFold(attrs["http-equiv"], "content-type") {
					if _, params, err := mime.ParseMediaType(attrs["content"]); err == nil && !utf8Charset(params["charset"]) {
						return Page{}, fail(KindFormat)
					}
				}
				content, ok := attrs["content"]
				if !ok {
					continue
				}
				switch prop := strings.ToLower(attrs["property"]); {
				case prop == "og:title" && ogTitle == "":
					ogTitle = content
				case prop == "og:description" && ogDesc == "":
					ogDesc = content
				case prop == "og:image" && ogImage == "":
					ogImage = content
				case strings.EqualFold(attrs["name"], "description") && desc == "":
					desc = content
				}
			}
		}
	}
done:
	if err := z.Err(); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, html.ErrBufferExceeded) {
		return Page{}, classify(err)
	}
	for _, s := range []string{title, ogTitle, desc, ogDesc, ogImage} {
		if !utf8.ValidString(s) {
			return Page{}, fail(KindFormat)
		}
	}
	// 候補をそれぞれ整えてから、空でない最初の値を選ぶ（整えると空になる og:* が、普通の値を妨げない）
	p := Page{Title: first(clean(ogTitle, maxTitleRunes), clean(title, maxTitleRunes)), Description: first(clean(ogDesc, maxDescRunes), clean(desc, maxDescRunes)), Image: strings.TrimSpace(ogImage)}
	if p.Title == "" {
		return Page{}, fail(KindFormat)
	}
	return p, nil
}

func first(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// clean は、制御文字を除き、連続する空白を1つにし、前後の空白を除いて、n 文字で切ります。
// 切ったときは、末尾の1文字を「…」に替え、切ったことが読み手に分かるようにします（全体は n 文字以内）。
func clean(s string, n int) string {
	var b strings.Builder
	space, count, cut := false, 0, false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
			continue
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			continue
		}
		if count == n || (space && count+1 == n) {
			cut = true
			break
		}
		if space {
			b.WriteByte(' ')
			count++
			space = false
		}
		b.WriteRune(r)
		count++
	}
	if !cut || n < 1 {
		return b.String()
	}
	rs := []rune(b.String())
	return strings.TrimRight(string(rs[:len(rs)-1]), " ") + "…"
}

// Image は、画像を読みます。JPEG・PNGだけで、上限を超えたら size の失敗です。
func (f *Fetcher) Image(ctx context.Context, raw string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, f.imageTimeout)
	defer cancel()
	res, err := f.get(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	mt, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || (mt != "image/jpeg" && mt != "image/png") {
		return nil, fail(KindFormat)
	}
	if res.ContentLength > f.maxImage {
		return nil, fail(KindSize)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, f.maxImage+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, fail(KindTimeout)
		}
		return nil, fail(KindHTTP)
	}
	if int64(len(data)) > f.maxImage {
		return nil, fail(KindSize)
	}
	return data, nil
}
