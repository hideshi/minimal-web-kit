package web

import (
	"net/http"
	"strings"
)

// NavCurrent は、ナビのリンク href が今の画面に当たるかを、aria-current の値で返します。
// current は描画のデータの CanonicalPath で、404のように値の無い画面では nil や空になり、印を出しません。
//
//	<a href="/news"{{with navCurrent $.CanonicalPath "/news"}} aria-current="{{.}}"{{end}}>
//
// 完全に一致すれば "page"、その配下の画面（/news と /news/3）なら "true"、どちらでもなければ空です。
// "/" は完全に一致するときだけ当たります（配下を認めると、全画面でホームに印が付くため）。
// 対象は単一の "/" で始まるサイト内のパスだけで、外部のURL・相対のURL・"?" や "#" を含むリンクには付けません。
// 末尾の "/" は同じものとして扱いません（/about/ は別の経路で、固定ページでは404のため）。
func NavCurrent(current any, href string) string {
	path, _ := current.(string)
	if path == "" || !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") || strings.ContainsAny(href, "?#") {
		return ""
	}
	if path == href {
		return "page"
	}
	if href != "/" && strings.HasPrefix(path, href+"/") {
		return "true"
	}
	return ""
}

// PublicNavigation は公開メニューのリンクを受け取り、描画データに加えます。
// 起動時に設定し、NavLinks は動的な固定ページの更新も描画ごとに反映します。
type PublicNavigation struct {
	AnalyticsSlot
	HeaderCountSlot
	links   func() []NavLink
	contact *ContactLink
	header  []NavLink
}

// Analytics はアクセス解析の設定です。
type Analytics struct {
	GA4ID string
}

// AnalyticsSlot は、アクセス解析の設定を持ち、計測する画面に部品とCSPを加えます。
type AnalyticsSlot struct {
	analytics *Analytics
}

// SetAnalytics は起動時に設定を受け取ります。
func (s *AnalyticsSlot) SetAnalytics(a Analytics) { s.analytics = &a }

// AddAnalytics は、計測する画面の処理が描画の前に呼びます。部品のデータとCSPの緩和を同時に行います。
// 呼ばない画面（お問い合わせ、管理画面、404等）には、どちらも付きません。
func (s *AnalyticsSlot) AddAnalytics(w http.ResponseWriter, data map[string]any) {
	if s.analytics == nil {
		return
	}
	data["Analytics"] = s.analytics
	if csp := w.Header().Get("Content-Security-Policy"); csp == defaultCSP || csp == scriptCSP {
		w.Header().Set("Content-Security-Policy", analyticsCSP)
	}
}

func (n *PublicNavigation) SetNavLinks(links func() []NavLink) { n.links = links }
func (n *PublicNavigation) SetContactLink(link ContactLink)    { n.contact = &link }

// SetHeaderLinks は、メニューの外のヘッダーに置くリンク（例: 物販の「カート」）を受け取ります。起動時に1回だけ呼びます。
func (n *PublicNavigation) SetHeaderLinks(links []NavLink) { n.header = links }

// ContactTarget は、受け取ったお問い合わせの行き先です。無ければ nil です。
func (n *PublicNavigation) ContactTarget() *ContactLink { return n.contact }

// AddNavigation は、公開画面の本文を描く前に呼びます。
func (n *PublicNavigation) AddNavigation(data map[string]any) {
	if n.links != nil {
		data["NavLinks"] = n.links()
	}
	if n.contact != nil {
		data["Contact"] = n.contact
	}
	if len(n.header) > 0 {
		data["HeaderLinks"] = n.header
	}
}
