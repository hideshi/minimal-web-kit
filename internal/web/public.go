package web

import (
	"net/http"
	"slices"
	"strconv"
	"time"
)

// PublicCacheSeconds は、Cookieも利用者ごとの内容も持たない公開ページを、ブラウザや配信網がキャッシュしてよい秒数です。
// 更新（お知らせの公開等）が反映されるまでの最大の遅れにもなるため、短めにしています。
const PublicCacheSeconds = 60

// staticCacheSeconds は、/static/（CSS・画像）を版なし（?v= が無いか、今の版と違う）で取りに来たときのキャッシュ秒数です。
// 版が一致すれば1年にします（staticCache）。キットが指定する値で、前段の CDN（Cloudflare の Browser Cache TTL 等）が
// ブラウザ向けの期間を引き上げることがあります。
const staticCacheSeconds = 600

// PublicCache は、応答をキャッシュしてよい公開ページとして扱います。
// Coreの既定（Cache-Control: no-store）を上書きするため、セッションや利用者ごとの内容を含む応答では呼びません。
// 間違って呼んでも、セッションのCookieの付いた応答は、保存させないままにします（値が前段のキャッシュからほかの人に渡らないように）。
func PublicCache(w http.ResponseWriter, seconds int) {
	if slices.ContainsFunc(w.Header().Values("Set-Cookie"), isSessionCookie) {
		return
	}
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(seconds))
}

// SitemapEntry は sitemap.xml に載せるページです。
type SitemapEntry struct {
	Path    string    // サイト内のパス（例: "/news/1"）
	LastMod time.Time // 最終更新日時。ゼロ値なら載せない
}

// NoTransform は、前段（CDN・プロキシ）に応答の中身を書き換えさせない指定を足します（Cache-Control: no-transform）。
// 例えば Cloudflare の Email Address Obfuscation は、HTMLのメールアドレスを書き換えて復元用のJavaScriptを差し込むが、
// このキットのCSPではそのJavaScriptが動かず、読めなくなる。管理画面（ログインが要り、ボットに拾われない）に使います。
// キャッシュの指定（Coreの既定の no-store）は変えません。
func NoTransform(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, max-age=0, no-transform")
}

// WriteBusy は、書き込みの競合（store.Busy）の応答を書きます。時間を置けば通るので、503と Retry-After で再試行を促します。
func WriteBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	http.Error(w, "一時的に処理できませんでした。時間を置いて再試行してください。", http.StatusServiceUnavailable)
}
