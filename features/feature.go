package features

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"minimal-web-kit/internal/federation"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/richtext"
)

// Feature は独立した業務機能モジュールを表すインターフェースです。
type Feature interface {
	Name() string
	Init(db *sql.DB) error
	RegisterRoutes(mux *http.ServeMux, sm *web.SessionManager)
}

// CustomRootFeature は、Baseのデフォルトトップ画面（GET /）を独自のトップ画面（LPやHPなど）に差し替える機能モジュールが実装します。
type CustomRootFeature interface {
	Feature
	HandleRoot(w http.ResponseWriter, r *http.Request)
}

// IsolatedRoutesFeature は、CoreのCSRF検査とセッション解決（匿名セッションCookieの照合）を通さない経路を持つ機能が実装します。
// Cookieを照合しない公開ページや、独自の認証・CSRF保護を持つ管理画面に使います。
// 独立経路の認証・CSRF・Origin検査は、機能自身が実装する責任を負います。
type IsolatedRoutesFeature interface {
	Feature
	RegisterIsolatedRoutes(mux *web.IsolatedMux)
}

// NotFoundFeature は、静的ホスティング用の 404 ページを持つ機能（例: Site）が実装します。
// export-static が 404.html として書き出します。
type NotFoundFeature interface {
	Feature
	HandleNotFound(w http.ResponseWriter, r *http.Request)
}

// PurgeFeature は、期限切れデータの削除をCoreの起動時と定期のGCから呼ばれる機能が実装します。
type PurgeFeature interface {
	Feature
	Purge(ctx context.Context) error
}

// Command は、サーバーの実行ファイルのサブコマンドです（例: minimal-web-kit auth-setup）。
// 本番サーバーにGoを入れずに、運用の操作を実行できるようにします。
// サブコマンドの実行時は Init を呼ばないため、必要なマイグレーションや設定の検証はRunの中で行います。
type Command struct {
	Name    string
	Summary string
	Run     func(ctx context.Context, db *sql.DB, args []string, in io.Reader, out io.Writer) error
}

// CommandFeature は、サーバーの実行ファイルにサブコマンドを追加する機能が実装します。
type CommandFeature interface {
	Feature
	Commands() []Command
}

// ReadOnlyCommand は、DBを読むだけのサブコマンドです（例: minimal-web-kit records-check）。
// Store の初期化（DBのファイルの作成、WAL の設定、Core の表の作成）の前に動くので、DBを1つも変えません。
// DBは自分で読むだけの接続で開きます。DBのファイルが無いこともあります。
type ReadOnlyCommand struct {
	Name    string
	Summary string
	Run     func(ctx context.Context, dbPath string, args []string, out io.Writer) error
}

// ReadOnlyCommandFeature は、DBを読むだけのサブコマンドを追加する機能が実装します。
type ReadOnlyCommandFeature interface {
	Feature
	ReadOnlyCommands() []ReadOnlyCommand
}

// NavLinkFeature は、共通のナビゲーションにリンクを足す機能が実装します（例: お知らせ機能の「お知らせ」）。
// 機能を無効にすればリンクも消えるため、他の機能が「この機能があるか」を判定する必要はありません。
type NavLinkFeature interface {
	Feature
	NavLinks() []web.NavLink
}

// HeaderLinkFeature は、公開の画面のヘッダーで、メニューの外にリンクを置く機能が実装します（例: 物販の「カート」）。
// リンクは起動時に決まり、閲覧者ごとに変えません。閲覧者ごとの数を添えるなら HeaderCountFeature も実装します。
type HeaderLinkFeature interface {
	Feature
	HeaderLinks() []web.NavLink
}

// HeaderLinkConsumer は、公開の画面を描く機能が実装します（web.PublicNavigation を埋め込めば実装になる。Site は自分で持つ）。
// 申告が無ければ呼ばれず、ヘッダーに枠を出しません。
type HeaderLinkConsumer interface {
	Feature
	SetHeaderLinks(links []web.NavLink)
}

// HeaderCountFeature は、ヘッダーのリンクに閲覧者ごとの数を添える機能が実装します（例: 物販の「カート 3点」）。
// 実装した機能が有効なサイトでは、公開の画面（HTML）を全部キャッシュさせなくなります。数だけを渡し、中身は渡しません。
type HeaderCountFeature interface {
	Feature
	HeaderCounts() []web.HeaderCount
}

// HeaderCountConsumer は、公開の画面を描く機能が実装します（web.PublicNavigation か web.HeaderCountSlot を埋め込む）。
// 数を出す画面は、描画の前に AddHeaderCounts(r, data) を呼びます。
type HeaderCountConsumer interface {
	Feature
	SetHeaderCounts(counts *web.HeaderCounts)
}

// PrivacyFeature は、保存する情報を説明する機能が実装します。
// 外部の人（閲覧者、問い合わせる人等）の情報は、Coreのプライバシーポリシーの画面に表として載ります（例: お問い合わせ）。
// ログインして使う社内の人の情報は Internal を付け、ログイン後の画面に出します（例: アカウント、社内文書）。
// 内容は docs/data-inventory.md と揃えます。
type PrivacyFeature interface {
	Feature
	PrivacyNotices() []web.PrivacyNotice
}

// AccountNoticeConsumer は、社内の人向けの保存する情報を、ログイン後の画面に出す機能（features/auth、features/federatedauth）が実装します。
type AccountNoticeConsumer interface {
	Feature
	SetAccountNotices(notices []web.PrivacyNotice)
}

// FallbackFeature は、どの経路にも当たらなかったGET・HEADを受ける機能が実装します（例: 固定ページの /{slug}）。
// 独立経路に1階層のワイルドカードを登録すると、Coreの経路（/privacy 等）を取ってしまうため、この口で受けます。
// 受け皿は1つまでで、2つ以上あると起動時にエラーになります。Cookieを照合しません。
type FallbackFeature interface {
	Feature
	HandleFallback(w http.ResponseWriter, r *http.Request)
}

// NotFoundConsumer は、404の画面（Siteがあればその画面）を受け取る機能が実装します。Siteが無ければ http.NotFound を受け取ります。
type NotFoundConsumer interface {
	Feature
	SetNotFound(handler http.HandlerFunc)
}

// RouteCheckConsumer は、パスが既存の経路に当たるかを確かめる関数を受け取る機能が実装します（例: 固定ページのスラッグの予約語）。
// 経路を作った後に渡されます。
type RouteCheckConsumer interface {
	Feature
	SetRouteTaken(taken func(path string) bool)
}

// ContactLinkFeature は、お問い合わせの行き先を申告する機能が実装します（Siteの外部フォームのURL、お問い合わせ機能の /contact）。
// ok が false なら申告しません。2つ以上の機能が申告した場合は、受付の口が二重になるため起動時にエラーになります。
type ContactLinkFeature interface {
	Feature
	ContactLink() (link web.ContactLink, ok bool)
}

// NewsList は、本文のお知らせの一覧に渡す公開の記事です（docs/domain/news.md 6節）。
// Found は、カテゴリの名前があったか（空のカテゴリなら常に真）。ListPath は一覧へのパスで、記事が0件なら空です。
type NewsList struct {
	Items    []richtext.NewsItem
	ListPath string
	Found    bool
}

// NewsListFeature は、公開の記事の新着を渡す機能（お知らせ）が実装します。category が空なら全部の記事です。
// 記事は公開の一覧と同じ条件と並びで選びます（NEWS-INV-16）。
type NewsListFeature interface {
	Feature
	LatestPublished(ctx context.Context, category string, n int) (NewsList, error)
}

// NewsListConsumer は、本文にお知らせの一覧を描く機能（固定ページ）が実装します。お知らせの機能が無ければ呼ばれません。
type NewsListConsumer interface {
	Feature
	SetNewsList(list func(ctx context.Context, category string, n int) (NewsList, error))
}

// HomePageFeature は、トップページ（GET /）を描ける機能（固定ページ）が実装します（docs/domain/pages.md の PAGES-INV-15）。
// HomeSlug が空なら、トップページの指定は無い。ServeHomePage は、描いたら真を返し、描かなかったら何も書かずに偽を返します。
type HomePageFeature interface {
	Feature
	HomeSlug() string
	ServeHomePage(w http.ResponseWriter, r *http.Request) bool
}

// ContactLinkConsumer は、お問い合わせへのボタン等を描く機能（例: Site）が実装します。申告が無ければ呼ばれません。
type ContactLinkConsumer interface {
	Feature
	SetContactLink(link web.ContactLink)
}

// NavLinkConsumer は、独自のナビゲーションを描画する機能（例: Site）が実装します。
// 起動時に、有効な全機能のリンクを受け取ります。
// links は描画のたびに呼び、その時点のリンクを返します（固定ページの公開・非公開を再起動なしで反映するため）。
type NavLinkConsumer interface {
	Feature
	SetNavLinks(links func() []web.NavLink)
}

// DynamicNavLinkFeature は、公開ナビのリンクが実行中に変わる機能（例: 固定ページ）が実装します。
// DynamicNavLinks は描画のたびに呼ばれるため、DBを読まず、メモリに持った値を返します。
// 書式の検査は起動時に行わないため、リンクの書式（/ で始まるサイト内のパス）は機能が保証します。
type DynamicNavLinkFeature interface {
	Feature
	DynamicNavLinks() []web.NavLink
}

// LayoutFeature は、サイト全体のレイアウト（ヘッダー・フッター）を提供する機能（例: Site）が実装します。
// 有効な場合、Coreの画面（/privacy 等）や LayoutConsumer の公開ページも、このレイアウトで描画します。
type LayoutFeature interface {
	Feature
	Layout() web.Layout
}

// LayoutConsumer は、公開ページをサイト全体のレイアウトで描画できる機能（例: お知らせ機能の /news）が実装します。
// 起動時に、LayoutFeature が提供するレイアウトを受け取ります（無ければ呼ばれず、自分のレイアウトを使う）。
type LayoutConsumer interface {
	Feature
	SetLayout(layout web.Layout) error
}

// SitemapFeature は、sitemap.xml に載せるページ（例: お知らせ機能の公開中の記事）を持つ機能が実装します。
type SitemapFeature interface {
	Feature
	SitemapEntries(ctx context.Context) ([]web.SitemapEntry, error)
}

// SitemapConsumer は、sitemap.xml を返す機能（例: Site）が実装します。起動時に、SitemapFeature の一覧を受け取ります。
type SitemapConsumer interface {
	Feature
	SetSitemapSources(sources []SitemapFeature)
}

// Role はアカウントのロールです。管理者認証が決めるのは「アカウントを管理できるか」だけで、
// 業務の権限（記事を公開できるか等）は各機能が決めます。
type Role string

const (
	// RoleAdmin（システム管理者）は、アカウントの追加・ロール変更・停止・削除と登録URLの発行ができます。
	RoleAdmin Role = "admin"
	// RoleSiteAdmin（サイト管理者）は、各機能の管理画面を使えます。アカウントの管理はできません。
	RoleSiteAdmin Role = "site_admin"
	// RoleUser（一般ユーザー）は、AccountPage・AccountForm の画面だけを使えます。公開サイトの編集はできません。
	RoleUser Role = "user"
)

// Known は、定義されたロールかを返します。
func (r Role) Known() bool { return r.CanManageSite() || r == RoleUser }

// CanManageSite は、各機能の管理画面を使えるロールかを返します。未知の値は false です。
func (r Role) CanManageSite() bool { return r == RoleAdmin || r == RoleSiteAdmin }

// AdminSession は、ログイン中のアカウントの要求に付く情報です（同梱機能の管理者認証 features/auth が作る）。
type AdminSession interface {
	// AccountID はアカウントのIDです。再利用されません。呼び名（表示名）は返しません。
	// 機能が自分の表に保存する場合は、承認境界2（保存データの追加）と台帳の更新が要ります。
	AccountID() int64
	// Role はアカウントのロールです。要求ごとにアカウントから読みます。
	Role() Role
	// IsAdmin はロールがシステム管理者かを返します。
	IsAdmin() bool
	// CSRFToken は、管理画面のフォームに埋め込むCSRFトークンです（name="csrf_token"）。
	CSRFToken() string
	// PageData は、管理画面のレイアウトに渡す値（タイトル、現在のナビ、CSRFトークン、警告等）を返します。
	// current は、ナビで現在地として示すリンク先（例: "/admin/news"）です。
	PageData(title, current string) map[string]any
}

// Admin は、管理者認証（features/auth）が、管理画面を持つ他の機能に提供する口です。
// 他の機能は、ログイン・セッション・CSRFを自分で実装せず、これを使います。
type Admin interface {
	// Page は、各機能の管理画面（GET）を守ります。未ログインならログイン画面へ移し、
	// CanManageSite でないロールには403を返します。
	Page(next func(w http.ResponseWriter, r *http.Request, s AdminSession)) http.HandlerFunc
	// Form は、各機能の管理画面のフォーム送信（POST）を守ります。同一オリジン・セッション・CSRFトークンを確認し、
	// CanManageSite でないロールには403を返します。
	Form(next func(w http.ResponseWriter, r *http.Request, s AdminSession)) http.HandlerFunc
	// Upload は、ファイルを送るフォーム（multipart）を守ります。同一オリジン・セッション・ロールの確認は Form と同じで、
	// 先頭の部品の csrf_token を確かめてから、続きの部品を読む Reader を渡します。経路は IsolatedMux の HandleUpload で登録します。
	// Content-Length が maxBody を超えるときは、本文を読まずに Reader を nil で渡します（機能が413の画面を描く）。
	Upload(maxBody int64, next func(w http.ResponseWriter, r *http.Request, s AdminSession, parts *multipart.Reader)) http.HandlerFunc
	// AdminPage は Page と同じく守り、さらにロールがシステム管理者でなければ403を返します。
	AdminPage(next func(w http.ResponseWriter, r *http.Request, s AdminSession)) http.HandlerFunc
	// AdminForm は Form と同じく守り、さらにロールがシステム管理者でなければ403を返します。
	AdminForm(next func(w http.ResponseWriter, r *http.Request, s AdminSession)) http.HandlerFunc
	// AccountPage は、ログインしていれば全てのロールが見られる画面（GET）を守ります。
	AccountPage(next func(w http.ResponseWriter, r *http.Request, s AdminSession)) http.HandlerFunc
	// AccountForm は、ログインしていれば全てのロールが送れるフォーム（POST）を守ります。
	// 同一オリジン・セッション・CSRFトークンの確認は Form と同じです。
	AccountForm(next func(w http.ResponseWriter, r *http.Request, s AdminSession)) http.HandlerFunc
	// Layout は、管理画面のレイアウト（ヘッダーのナビ、ログアウト、警告）です。
	Layout() web.Layout
}

// AdminProvider は、管理者認証を提供する機能（features/auth）が実装します。
type AdminProvider interface {
	Feature
	Admin() Admin
}

// AdminConsumer は、管理画面を持つ機能（例: お知らせ機能）が実装します。起動時に、管理者認証を受け取ります。
// 管理者認証が有効でない場合は、起動時にエラーになります。
type AdminConsumer interface {
	Feature
	SetAdmin(admin Admin) error
}

// StartupFeature は、BuildRoutes で機能どうしをつないだ後、待ち受けの前に1度だけ呼ばれる機能が実装します。
// 失敗すると起動を止めます。
type StartupFeature interface {
	Feature
	Startup(ctx context.Context) error
}

// BackgroundFeature は、サーバーが動いている間、裏で処理を続ける機能が実装します（例: 固定ページのリンクのプレビューの取得）。
// サーバーは全部の機能の Startup の後、待ち受けの前に Run を1度だけ呼び、停止の時に ctx を取り消します。
// Run は ctx が取り消されたら、新しい処理を始めずに戻ります。サーバーは停止の期限（10秒）の中でだけ待ちます。
// サブコマンドの実行では呼ばれません。
type BackgroundFeature interface {
	Feature
	Run(ctx context.Context)
}

// ErrMediaMissing は、参照しようとした画像が無いことを示します。
var ErrMediaMissing = errors.New("features: media not found")

// MediaImage は、画像1枚の描画に要る値です。
type MediaImage struct {
	File          string // <id>.<ext>
	Src           string // 公開の経路
	AdminSrc      string // 管理者の経路。下書きの画像も見える
	Alt           string
	Width, Height int
}

// MediaPage は、記事の編集の画面で選べる画像の1ページです。
type MediaPage struct {
	Images     []MediaImage
	Selected   *MediaImage // 今選んでいる画像。ページの範囲の外でも入る
	Number     int
	Prev, Next int // 無ければ0
}

// CoverChoices は、代表画像の選択（画面部品 "image-choices"・"image-pager"）の値を作ります。
// 今選んでいる画像は、ページの範囲の外でも先頭に出し、本文だけの保存で「なし」に変わらないようにします（MEDIA-INV-9）。
func CoverChoices(p MediaPage, selected, invalid string) form.ImageChoices {
	c := form.ImageChoices{ID: "cover", Name: "cover", Legend: "代表画像", PageName: "media_page", Prev: p.Prev, Next: p.Next, Error: invalid,
		Hint: "公開ページの見出しの下に出します。画像は「画像の管理」で追加します。記事を公開すると、画像も公開されます。"}
	if p.Selected != nil {
		c.Options = append(c.Options, form.ImageChoice{Value: p.Selected.File, Src: p.Selected.AdminSrc, Alt: p.Selected.Alt, Selected: true})
	}
	for _, img := range p.Images {
		if img.File != selected {
			c.Options = append(c.Options, form.ImageChoice{Value: img.File, Src: img.AdminSrc, Alt: img.Alt})
		}
	}
	return c
}

// Media は、画像機能が、画像を使う機能に渡す口です。参照の更新は、記事を保存するトランザクションの中で呼びます。
// 画像機能が無い構成では NoMedia が渡ります。
type Media interface {
	// Enabled は、画像機能が有効かを返します。false なら画像の選択を画面に出しません。
	Enabled() bool
	// ReplaceRefs は、記事が使う画像を files に置き換えます。無い画像があれば ErrMediaMissing を返します。
	ReplaceRefs(ctx context.Context, c *sql.Conn, owner, key string, files []string) error
	// DeleteRefs は、記事の参照を消します。
	DeleteRefs(ctx context.Context, c *sql.Conn, owner, key string) error
	// Images は、ファイル名に対応する画像を返します。無い画像は結果に入りません。
	Images(ctx context.Context, files []string) (map[string]MediaImage, error)
	// Page は、選べる画像の1ページを新しい順で返します。selected は今選んでいる画像のファイル名です。
	Page(ctx context.Context, number int, selected string) (MediaPage, error)
	// ImportImage は、HTTPの外（固定ページのリンクのプレビュー等）から画像を1枚足し、本文に書くファイル名を返します。
	// 管理画面の追加と同じ検査・加工・容量の確認と同時処理の枠を通ります。加工は途中で止まりません。
	ImportImage(ctx context.Context, data []byte, alt string) (string, error)
}

// ErrMediaDisabled は、画像機能が無い構成で画像を足そうとしたことを示します。
var ErrMediaDisabled = errors.New("features: media disabled")

// NoMedia は、画像機能が無い構成の Media です。参照は記録せず、検査もしません。
type NoMedia struct{}

// ImportImage は、画像機能が無いので ErrMediaDisabled を返します。
func (NoMedia) ImportImage(context.Context, []byte, string) (string, error) {
	return "", ErrMediaDisabled
}

func (NoMedia) Enabled() bool { return false }
func (NoMedia) ReplaceRefs(context.Context, *sql.Conn, string, string, []string) error {
	return nil
}
func (NoMedia) DeleteRefs(context.Context, *sql.Conn, string, string) error { return nil }
func (NoMedia) Images(context.Context, []string) (map[string]MediaImage, error) {
	return nil, nil
}
func (NoMedia) Page(context.Context, int, string) (MediaPage, error) { return MediaPage{}, nil }

// MediaProvider は、画像機能（features/media）が実装します。
type MediaProvider interface {
	Feature
	Media() Media
	// SetMediaOwners は、画像を使う機能を受け取ります。
	SetMediaOwners(owners []MediaOwner)
}

// MediaConsumer は、画像を使う機能が実装します。画像機能が無い構成では呼ばれません。
type MediaConsumer interface {
	Feature
	SetMedia(m Media)
}

// MediaOwner は、画像を使う機能が実装します。画像機能は機能の表を読まず、この口で公開の判定と参照の作り直しを行います。
type MediaOwner interface {
	Feature
	// MediaIsPublic は、参照先の記事が今その画像を使っていて、公開ページと同じ条件で公開中かを返します。
	// 参照の記録は読んだ直後に古くなり得るため、記事の状態と使っている画像を1回の読み取りで確かめます。
	MediaIsPublic(ctx context.Context, key, file string) (bool, error)
	// MediaReferences は、全ての記事と、それぞれが使う画像のファイル名を返します。
	MediaReferences(ctx context.Context) (map[string][]string, error)
}

// AnalyticsProvider は、アクセス解析の設定を返す機能（features/analytics）が実装します。
// 設定が不正ならエラーを返し、起動と静的書き出しを止めます。
type AnalyticsProvider interface {
	Feature
	Analytics() (web.Analytics, error)
}

// AnalyticsConsumer は、計測する公開ページを持つ機能が実装します（web.PublicNavigation を埋め込むと実装される）。
type AnalyticsConsumer interface {
	Feature
	SetAnalytics(a web.Analytics)
}

// StaticExportFeature は、経路もDBも持たず、静的書き出しを妨げない機能が実装します。
// StaticFiles は、一緒に書き出す /static/ のパスです。
type StaticExportFeature interface {
	Feature
	StaticFiles() []string
}

// DirectoryAccount は、共有先や承認者を選ぶためのアカウントの情報です。Disabled は停止中かです。
type DirectoryAccount struct {
	ID       int64
	Name     string
	Disabled bool
}

// AccountDirectory は、機能がアカウントの呼び名と状態を読む口です。認証の表を直接読まずに、これを使います。
// 一覧に無いIDは、削除済みのアカウントです。
type AccountDirectory interface {
	Accounts(ctx context.Context) ([]DirectoryAccount, error)
}

// AccountDirectoryProvider は、アカウントの一覧を提供する機能（features/auth）が実装します。
type AccountDirectoryProvider interface {
	Feature
	AccountDirectory() AccountDirectory
}

// AccountDirectoryConsumer は、アカウントの一覧を使う機能（例: 社内文書）が実装します。
// 提供する機能が無い場合（呼び名を持たない federatedauth 等）は、起動時にエラーになります。
type AccountDirectoryConsumer interface {
	Feature
	SetAccountDirectory(directory AccountDirectory)
}

// CatalogExtension は、カタログの項目に欄を足す機能（例: 物販）が、カタログに渡す拡張です。
// カタログは拡張の中身を知らず、欄の組を出す・送られた値を検査する・項目と同じトランザクションで保存する・
// 公開の画面に出す・MCP の読み取りの道具に足す・MCP の書き込みの道具で受け付ける、の6つを頼むだけです。
type CatalogExtension interface {
	// ExtensionName は拡張の名前です。同じ名前の拡張は1つだけ受け付けます。
	ExtensionName() string
	// ItemFieldset は、項目の作成・編集の画面に足す欄の組です。posted が nil なら保存済みの値（itemID が0なら新規の既定）を、
	// そうでなければ送られた値を入れます。invalid は、この拡張の欄の誤り（無ければ nil）です。
	ItemFieldset(ctx context.Context, itemID int64, posted url.Values, invalid *CatalogFieldError) (CatalogFieldset, error)
	// ParseItem は、送られた値を検査して、SaveItem に渡す値を返します。誤りは *CatalogFieldError です。
	// 選んだ値が拡張の持つ行（送料区分など）を指すかを読んで確かめるため、ctx を受け取ります。
	ParseItem(ctx context.Context, posted url.Values) (any, error)
	// SaveItem は、カタログの項目を書くのと同じトランザクション（c）の中で、拡張の値を書きます。
	// 保存の時に初めて分かる欄の誤り（開いた後に値が変わったなど）は *CatalogFieldError で返し、項目ごと保存を取りやめます。
	SaveItem(ctx context.Context, c *sql.Conn, itemID int64, value any) error
	// ItemViews は、公開の一覧のカードと詳細に足す部分です。表示する値の無い項目は返しません。
	ItemViews(ctx context.Context, itemIDs []int64) (map[int64]CatalogItemView, error)
	// ItemFacts は、MCP の読み取りの道具が項目に足す欄です。detail が偽なら一覧に出す欄だけです。
	ItemFacts(ctx context.Context, itemIDs []int64, detail bool) (map[int64]map[string]any, error)
	// MCPFields は、MCP の作成・編集の道具に足す欄です。名前は項目の欄やほかの拡張の欄と重ねません。
	MCPFields() []CatalogMCPField
	// MCPChoices は、MCPFields の欄に指定できる番号の一覧です（送料区分など）。分類を一覧する道具の結果に足します。
	MCPChoices(ctx context.Context) (map[string]any, error)
	// MCPItem は、MCP で渡された欄だけを今の値（itemID が0なら新規の既定）に重ね、画面と同じ検査（ParseItem）を通します。
	// 入力の誤りは MCPInputError です。
	MCPItem(ctx context.Context, itemID int64, given map[string]json.RawMessage) (CatalogMCPItem, error)
	// MCPState は、項目を保存するトランザクション（c）の中で、今の拡張の値の状態を返します。MCPItem の State と同じ作り方です。
	MCPState(ctx context.Context, c *sql.Conn, itemID int64) (string, error)
}

// CatalogMCPField は、MCP の作成・編集の道具に拡張が足す欄です。Schema は、その欄の JSON Schema です。
type CatalogMCPField struct {
	Name   string
	Schema json.RawMessage
}

// CatalogMCPItem は、MCP で渡された欄を検査した結果です。
type CatalogMCPItem struct {
	Value   any      // SaveItem に渡す値
	State   string   // 今の拡張の値の状態。確認の後に変わっていたら保存しない（MCP-INV-4）
	Changes []string // 変わる欄。確認の文の3行目に出すので、金額や数は変更前と変更後も入れる
	Details string   // 確認の文の本文に足す説明。利用者の入力は MCPQuote で引用する
}

// CatalogFieldError は、拡張の欄の入力の誤りです。Field は欄の name、Message はその欄に出す文です。
// Current が nil でなければ、送られた値の代わりに、保存されている今の値としてその欄に出します（開いた後に値が変わっていたとき）。
type CatalogFieldError struct {
	Field, Message string
	Current        *string
}

func (e *CatalogFieldError) Error() string { return "catalog extension: invalid " + e.Field }

// CatalogFieldset は、項目の作成・編集の画面に足す欄の組（fieldset と legend）です。
type CatalogFieldset struct {
	Legend string
	Fields []form.Field
	Hidden []CatalogHidden
}

// CatalogHidden は、欄の組と一緒に隠して送る値です（画面を開いた時の値など）。
type CatalogHidden struct{ Name, Value string }

// CatalogItemView は、公開の画面に足す部分です。拡張が自分のテンプレートで描いた HTML です。
type CatalogItemView struct {
	Card   template.HTML // 一覧のカードの末尾
	Detail template.HTML // 詳細の本文の前
}

// CatalogHost は、項目の拡張を受け付ける機能（features/catalog）が実装します。
type CatalogHost interface {
	Feature
	AddCatalogExtension(ext CatalogExtension) error
}

// CatalogExtensionFeature は、カタログの項目に欄を足す機能が実装します。
// カタログが無い構成では、起動時にエラーになります（拡張の受け手が無いまま黙って動かない）。
type CatalogExtensionFeature interface {
	Feature
	CatalogExtension() CatalogExtension
	// MissingCatalog は、カタログが無いときに起動を止めるエラーです。
	MissingCatalog() error
}

// AdminNavFeature は、管理画面のナビにリンク（例: お知らせ機能の「お知らせの管理」）を足す機能が実装します。
type AdminNavFeature interface {
	Feature
	AdminNavLinks() []web.NavLink
}

// AdminNavConsumer は、管理画面のナビを描く機能（features/auth）が実装します。
type AdminNavConsumer interface {
	Feature
	SetAdminNavLinks(links []web.NavLink)
}

// ErrBearerInvalid は、トークンが無効なことを表します。ほかのエラーは確認不能で、どちらでも実行してはいけません。
var ErrBearerInvalid = errors.New("features: invalid bearer token")

// AgentScope は、エージェントに許す権限の1つです。Label は同意の画面に出します。
type AgentScope struct{ Name, Label string }

// AgentAuthConfig は、エージェントの認証を有効にする機能（features/mcp）が渡す設定です。
type AgentAuthConfig struct {
	Path   string // 保護するリソースのパス（例: /mcp）
	Scopes []AgentScope
}

// AgentPrincipal は、検証済みのトークンの持ち主です。ロールは要求ごとにアカウントから読みます。
type AgentPrincipal struct {
	AccountID  int64
	Client     string
	Role       Role
	Scopes     []string
	Generation string // 認可の世代。確認の結びつけに使う。意味は解釈しない
}

// HasScope は、トークンがその権限を持つかを返します。
func (p AgentPrincipal) HasScope(name string) bool {
	return slices.Contains(p.Scopes, name)
}

// エージェントのクライアントの管理の失敗です。入力の誤りと、対象が無いことを分けます。
var (
	ErrAgentInvalid  = errors.New("features: invalid agent client input")
	ErrAgentNotFound = errors.New("features: agent client not found")
	// ErrAgentConflict は、画面を開いた後に状態が変わっていて、操作が当たらないことを表します。何も変えていません。
	ErrAgentConflict = errors.New("features: agent client state changed")
)

// AgentAccount は、クライアントの利用を許可できるアカウントです。Name は管理画面に出す呼び名です。
type AgentAccount struct {
	ID      int64
	Name    string
	Allowed bool
}

// AgentRedirectClaudeAI は、claude.ai（Web・デスクトップ・スマホ）のカスタムコネクタの戻り先です。
// 手元のループバックのほかに登録できる戻り先はこの1つだけで、登録も要求も完全一致で確かめます（AUTH-INV-24）。
// 出典: https://claude.com/docs/connectors/building/authentication.md の Callback URLs
const AgentRedirectClaudeAI = "https://claude.ai/api/mcp/auth_callback"

// AgentClient は、登録したエージェントのクライアントです。ID は秘密の値ではありません。
type AgentClient struct {
	ID, Label, Redirect string
	Enabled             bool
	Accounts            []AgentAccount
}

// AgentAuth は、エージェントの認証の口です。呼び出した機能が RegisterAgentRoutes で経路を足します。
type AgentAuth interface {
	RegisterAgentRoutes(mux *web.IsolatedMux)
	// VerifyBearer は、要求ごとにトークンを確かめます。無効なら ErrBearerInvalid を返します。
	VerifyBearer(ctx context.Context, token, resource string) (AgentPrincipal, error)
	AuthorizationServers() []string
	// Resource は、保護するリソースの正規のURLです（例: https://example.com/mcp）。
	Resource() string
	// Origin は、サイトのオリジンです。
	Origin() string
	// AgentClients は、登録したクライアントを返します。OIDCの連携先は含みません。
	AgentClients(ctx context.Context) ([]AgentClient, error)
	// AgentClient は、1件と、有効なアカウントごとの許可の状態を返します。
	AgentClient(ctx context.Context, id string) (AgentClient, error)
	// AddAgentClient は、クライアントを登録し、同じトランザクションで owner に利用を許可します。
	AddAgentClient(ctx context.Context, label, redirect string, owner int64) (AgentClient, error)
	// SetAgentClientEnabled は、停止・再開します。停止すると発行済みのトークンも無効になります。
	SetAgentClientEnabled(ctx context.Context, id string, enabled bool) error
	// SetAgentGrant は、アカウントへの許可を変えます。取り消すと発行済みのトークンも無効になります。
	SetAgentGrant(ctx context.Context, id string, account int64, allowed bool) error
	// ClientsManagedAt は、クライアントの登録・停止・利用許可を別のシステムで管理するとき、そのオリジンを返します
	// （共通認証の利用機能は認証基盤）。空なら、このシステムで管理します。空でなければ、クライアントの管理の口は
	// ErrAgentManagedElsewhere を返し、呼び出した機能は管理の経路を登録しません（MCP-INV-10）。
	ClientsManagedAt() string
}

// ErrAgentManagedElsewhere は、クライアントの管理を別のシステムで行う構成で、管理の口を呼んだことを表します。
var ErrAgentManagedElsewhere = errors.New("features: agent clients are managed elsewhere")

// AgentAuthProvider は、エージェントの認証を提供する機能（features/auth）が実装します。
type AgentAuthProvider interface {
	Feature
	AgentAuth(cfg AgentAuthConfig) (AgentAuth, error)
}

// AgentAuthConsumer は、エージェントの認証を使う機能（features/mcp）が実装します。起動時に、提供者から口を受け取ります。
type AgentAuthConsumer interface {
	Feature
	AgentAuthConfig() AgentAuthConfig
	SetAgentAuth(auth AgentAuth) error
}

// MCPEffect は、ツールが状態を変えるかです。ゼロ値は書き込みで、宣言を省いても確認なしになりません。
type MCPEffect int

const (
	MCPWrite MCPEffect = iota
	MCPRead
)

// ErrMCPConflict は、確認の後に対象が変わったことを表します。何も保存していません。
var ErrMCPConflict = errors.New("features: target changed after confirmation")

// MCPInputError は、エージェントに返してよい固定の説明です。入力の値を含めません。
type MCPInputError struct{ Message string }

func (e MCPInputError) Error() string { return e.Message }

// MCPPlan は、書き込みの検査の結果です。保存はしていません。
type MCPPlan struct {
	Summary   string          // 確認に見せる文。固定の説明と引用をサーバーが組み立てる
	Canonical json.RawMessage // 検査を通した入力。実行はこの値で行う
	State     string          // 対象の状態のハッシュ。Apply の照合に使う
}

// MCPTool は、機能がMCPで提供する操作です。読み取りは Read だけ、書き込みは Prepare と Apply だけを持ちます。
type MCPTool struct {
	Name, Title, Description string
	InputSchema              json.RawMessage
	Effect                   MCPEffect
	// AllRoles は、一般ユーザーにも開くツールに付けます。省くと、各機能の管理画面を使えるロールだけが使えます。
	AllRoles bool
	Read     func(ctx context.Context, p AgentPrincipal, args json.RawMessage) (any, error)
	Prepare  func(ctx context.Context, p AgentPrincipal, args json.RawMessage) (MCPPlan, error)
	// Apply は、state の照合と保存を不可分に行います。変わっていたら ErrMCPConflict を返します。
	Apply func(ctx context.Context, p AgentPrincipal, canonical json.RawMessage, state string) (any, error)
}

// MCPFeature は、MCPのツールを提供する機能が実装します。別の機能も、これを実装すれば足せます。
type MCPFeature interface {
	Feature
	MCPLabel() string
	MCPTools() []MCPTool
}

// MCPEnableNoticeFeature は、MCPを有効にする前にシステム管理者へ注意を見せる機能が実装します。
// 確認の画面を経ないと、画面の操作では有効になりません。
type MCPEnableNoticeFeature interface {
	MCPFeature
	MCPEnableNotice() string
}

// MCPUnit は、MCPの有効・無効を決める、機能より細かい単位です（例: 業務記録の種類）。
type MCPUnit struct {
	// Key は機能の中で一意な名前です（英小文字で始まり、英小文字・数字・_ で40文字まで）。設定には「機能の名前.Key」で残ります。
	Key   string
	Label string
	// Notice は、有効にする前にシステム管理者へ見せる注意です。空なら確認の画面を出しません。
	Notice string
	Tools  []MCPTool
}

// MCPUnitsFeature は、MCPの有効・無効を単位ごとに決める機能が実装します。
// 実装すると、機能全体の設定は使わず、単位ごとのツールと注意を使います。MCPTools の戻りは使いません。
// MCPEnableNotice を一緒に実装すると、起動を止めます。
type MCPUnitsFeature interface {
	MCPFeature
	MCPUnits() []MCPUnit
}

// MCPConsumer は、MCPのサーバーを持つ機能（features/mcp）が実装します。起動時に、ツールを提供する機能を受け取ります。
type MCPConsumer interface {
	Feature
	SetMCPFeatures(list []MCPFeature) error
}

// MCPDecode は、ツールの引数を厳密に読みます。未知の項目・重複したキー・末尾の別のJSONは拒否します。
func MCPDecode(args json.RawMessage, target any) error {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if err := federation.Decode(args, target); err != nil {
		return MCPInputError{"引数の形が正しくありません。"}
	}
	return nil
}

// MCPNoNull は、引数の中の null を断ります。Go の省ける欄は null を「省いた」と同じに読むので、消すつもりの null を黙って捨てないためです。
// 空にする意味で null を受ける欄は nullable に並べます（その中身は見ません）。at は、誤りに付ける欄の場所の前置きです。
func MCPNoNull(at string, raw json.RawMessage, nullable ...string) error {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return MCPInputError{"引数の形が正しくありません。"}
	}
	return noNull(at, v, nullable)
}

func noNull(at string, v any, nullable []string) error {
	switch v := v.(type) {
	case nil:
		return MCPInputError{cmp.Or(at, "引数") + ": null は渡せません。変えない欄は省いてください。"}
	case []any:
		for i, e := range v {
			if err := noNull(fmt.Sprintf("%s[%d]", at, i), e, nullable); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if slices.Contains(nullable, key) {
				continue
			}
			if err := noNull(strings.TrimPrefix(at+"."+key, "."), v[key], nullable); err != nil {
				return err
			}
		}
	}
	return nil
}

var mcpNameMarks = strings.NewReplacer("「", "『", "」", "』", "【", "［", "】", "］", "\u2028", " ", "\u2029", " ")

// MCPName は、利用者が付けた1行の名前を、確認の文の中に「」で囲んで書きます。
// サーバーの文だけが使う印（「」と【】）は形の似た別の括弧に、行区切りの文字は空白に替え、名前がサーバーの警告に見えないようにします。
func MCPName(name string) string {
	return "「" + mcpNameMarks.Replace(name) + "」"
}

// MCPQuote は、利用者の入力を引用として示します。行の先頭に印を付け、確認の文の枠と区別します。
func MCPQuote(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}

// MCPSummary は、確認の文を組み立てます。クライアントは長い文の途中を折りたたむことがあるので、
// 操作・対象・変更する欄の名前を最初の3行に置き、全文の引用はその後に続けます。
func MCPSummary(action, target string, changes []string, details string) string {
	summary := action + "\n" + target + "\n"
	if len(changes) == 0 {
		summary += "変更: なし"
	} else {
		summary += "変更: " + strings.Join(changes, "、")
	}
	if details != "" {
		summary += "\n\n" + strings.TrimRight(details, "\n")
	}
	return summary
}

// MCPの日時は、読み取りも書き込みもRFC 3339の時差付きにそろえ、AIが読んだ値をそのまま渡せるようにします（MCP-INV-14）。
// 機能の mcp.go では日時の書式を直接書かず、次の3つを通します（test/mcp_time_test.go が確かめます）。

// MCPTimeHint は、日時を受け取るツールの説明とエラーに添える書き方です。
const MCPTimeHint = "RFC 3339 の時差付き（例: 2026-12-01T09:00:00+09:00、2026-12-01T00:00:00Z）"

// MCPTime は、読み取りで返す日時の形です。機能ごとに保存の読み出し方が違ってもそろうよう、UTCのRFC 3339にします。
// 公開ページのJSONやサイトマップと同じ形です。
func MCPTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// MCPParseTime は、書き込みで受け取る日時を読みます。空ならゼロ値です（変えない）。
// 時差の無い値は、どの地域の時刻か決まらないので断ります。1970年より前も断ります（保存はUNIX秒）。
func MCPParseTime(name, raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil || t.Unix() < 0 {
		return time.Time{}, MCPInputError{Message: name + " は " + MCPTimeHint + "で書いてください。"}
	}
	return t, nil
}

// MCPLocalTime は、確認の文に出す日時です。人が読むので、管理画面と同じサーバーのタイムゾーンで、地域名を添えます。
func MCPLocalTime(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02 15:04 MST")
}

// MCPState は、状態を構成する値から、確認の照合に使うハッシュを作ります。区切りが混ざらないようJSONにします。
func MCPState(values ...any) string {
	raw, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Registry は有効化されている全機能のリストを保持します。
type Registry struct {
	features []Feature
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (r *Registry) Register(f Feature) {
	r.features = append(r.features, f)
}

func (r *Registry) All() []Feature {
	return r.features
}

// NavLinks は、有効な機能が宣言したナビゲーションのリンクを登録順に返します。
// リンク先はサイト内のパス（"/" で始まり "//" で始まらない）に限ります。
// NavLinkSource は、静的なリンク（NavLinks。起動時に検査する）に、実行中に変わるリンク（DynamicNavLinks）を
// 後ろに足して返す関数を作ります。
func (r *Registry) NavLinkSource() (func() []web.NavLink, error) {
	static, err := r.NavLinks()
	if err != nil {
		return nil, err
	}
	var dynamic []DynamicNavLinkFeature
	for _, f := range r.features {
		if d, ok := f.(DynamicNavLinkFeature); ok {
			dynamic = append(dynamic, d)
		}
	}
	if len(dynamic) == 0 {
		return func() []web.NavLink { return static }, nil
	}
	return func() []web.NavLink {
		links := append([]web.NavLink{}, static...)
		for _, d := range dynamic {
			links = append(links, d.DynamicNavLinks()...)
		}
		return links
	}, nil
}

func (r *Registry) NavLinks() ([]web.NavLink, error) {
	var links []web.NavLink
	for _, f := range r.features {
		nf, ok := f.(NavLinkFeature)
		if !ok {
			continue
		}
		for _, l := range nf.NavLinks() {
			if l.Label == "" || !strings.HasPrefix(l.Href, "/") || strings.HasPrefix(l.Href, "//") || strings.ContainsAny(l.Href, "\\ \t\r\n") {
				return nil, fmt.Errorf("feature %s: nav link must have a label and a same-site path", f.Name())
			}
			links = append(links, l)
		}
	}
	return links, nil
}
