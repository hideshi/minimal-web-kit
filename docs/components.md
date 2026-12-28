# 部品カタログ (components.md)

テンプレートを使わずに機能をイチから作るときに、再利用する部品の一覧です。新しく書く前に、ここにある部品で作れないかを確かめてください。動きのあるUIの作り方は [ui-guidelines.md](ui-guidelines.md) を参照してください。

部品を変えると、使っている全部の画面に影響します。変更したら全テストを実行し、使っている画面を確認してください。

## 1. Goの部品

| パッケージ | 部品 | 用途 |
|---|---|---|
| `internal/web/form` | `form.Text(s, max, required)` | 複数行の文章の検査（UTF-8、改行・タブ以外の制御文字、文字数、必須）。改行をLFに揃える |
| | `form.Line(s, max, required)` | 1行の値（タイトル、名前等）の検査。前後の空白を除き、改行・タブを拒否する |
| | `form.Int(raw, def, min, max)` | クエリ等の整数の解析。未指定なら `def`、不正・範囲外なら `ok=false`（400にする） |
| | `form.ID(raw)` | データの番号（1以上）の解析。半角の数字だけで、先頭のゼロ（`01`）・符号（`+1`）・範囲外は `ok=false`。1つの番号に書き方を1通りにする |
| | `form.Paragraphs(body)` | プレーンテキストの本文を段落と行に分ける（画面部品 `paragraphs` に渡す） |
| | `form.FieldErrors` と `For(invalid, names...)` | 欄の名前から、その欄に出すエラーの文言を引く表 |
| | `form.Field` | 画面部品 `field` に渡す入力欄の値 |
| `internal/web/guard` | `guard.SameOrigin(r, origin)` | 独立経路（`IsolatedRoutesFeature`）で、別サイトからのPOSTを拒否する。`same-origin` を必須にする。Coreの `CSRFProtect` は `cross-site` だけを見出しで拒否し、残りはトークンで判定する（`TestCSRFProtect_Table`） |
| | `guard.NewCSRF()`・`Token`・`Valid` | セッションに結びつけたCSRFトークンの発行・検証 |
| `internal/web/page` | `page.Parse(r, size, maxPage)`・`Limit`・`Offset`・`page.Trim` | 一覧のページ送り。1件多く取得して次のページの有無を決める |
| `internal/web/notice` | `notice.Messages`・`From`・`Redirect`・`URL` | 操作の完了メッセージの受け渡し（`?notice=` に固定の語だけを載せる） |
| `internal/store` | `store.AffectedOne(res, err, ifNone)` | 更新・削除が1行に当たったかを確かめる。0行なら `ifNone`（例: `ErrNotFound`） |
| | `store.Busy(err)` | SQLiteの一時的な書き込みの競合（BUSY・LOCKED）かを判定する。503と `Retry-After` で返すかは画面ごとに決める |
| `internal/web` | `web.WriteBusy(w)` | 競合の応答を書く（503と `Retry-After`）。文言は読み書きの両方に使える形にしている。入力を残す画面は、機能が自分で描き直す |
| | `form.Combobox`・`form.Option` | 画面部品 `combobox` に渡す値（候補、上限、要素idの接頭辞） |
| `internal/web` | `web.ParseWithComponents(fsys, files...)` | 共通の画面部品と、機能のテンプレートを一緒に解析する |
| | `web.ParsePages(layout, fsys, names...)` | レイアウトと `views/` の各ファイルを解析し、ファイル名をキーにした表を返す |
| | `web.PathID(w, r, "id")` | 経路の `{id}` を `form.ID` の規則で読む。読めなければ404を返す |
| | `web.RequestIDAttr(w)` | ログに添えるリクエストID（サーバーが作った値） |
| | `web.WriteJSON(w, logger, event, status, v)` | JSONを返す。変換に失敗したら500と `{"error":"internal_error"}` |
| | `web.AllowScripts(w)` | その応答だけ、CSPの `script-src` を `'self'` にする（部品のJSを読み込む画面で、描画に成功した後に呼ぶ）。既定のCSPのときだけ変える |

使い方の例（一覧のページ送りと完了メッセージ）:

```go
var messages = notice.Messages{"saved": "保存しました。"}

func (f *Feature) handleList(w http.ResponseWriter, r *http.Request) {
	pg, ok := page.Parse(r, 20, 1000)
	if !ok {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	items, err := f.store.List(r.Context(), pg.Limit(), pg.Offset())
	// …エラー処理…
	items = page.Trim(&pg, items)
	pg.Base, pg.Label, pg.PrevText, pg.NextText = "/items", "一覧のページ送り", "前のページ", "次のページ"
	f.render(w, "list.html", map[string]any{"Items": items, "Page": pg, "Notice": messages.From(r)})
}

func (f *Feature) handleSave(w http.ResponseWriter, r *http.Request) {
	name, err := form.Line(r.PostForm.Get("name"), 50, true)
	// …エラーなら入力を残して400で画面を返す。保存したら:
	notice.Redirect(w, r, "/items", "saved")
}
```

## 2. 画面の部品（`internal/web/views/components.html`）

`web.ParseWithComponents` で解析したテンプレートから、`{{template "名前" 値}}` で使います。

| 部品 | 渡す値 | 出力と配慮 |
|---|---|---|
| `notice` | 文字列 | 完了メッセージ。`role="status"` で読み上げソフトに穏やかに伝える。空なら何も出さない |
| `error` | 文字列 | 画面全体のエラー。`role="alert"` ですぐに伝える。空なら何も出さない |
| `public-shell` の `public-header-extra` | 画面のデータの `HeaderLinks` | 機能がメニューの外に置くリンク（物販の「カート」）。サイト名の下に置き、メニューの開閉と独立して Tab で届く。今いるページに `aria-current`。リンクが無いサイトでは枠ごと出さない。閲覧者ごとの数は、下の「ヘッダーの数」 |
| `public-menu` | 画面のデータ | 公開ページの共通メニュー。ホーム、`NavLinks`、有効な `Contact`、プライバシーポリシーを1組だけ描く。管理画面は対象外 |
| `pagination` | `page.Page` | 前後のページへのリンクを `<nav aria-label>` で出す。検索の条件を残すときは `Params` に入れる。`rel="prev"`・`rel="next"` 付き。1ページだけなら何も出さない |
| `field` | `form.Field` | ラベル・説明・エラーを入力欄に関連付ける（`for`、`aria-describedby`、`aria-invalid`）。`Required` なら「（必須）」、`Optional` なら「（任意）」を同じ見た目で表示する（ラベルの文字に直接書かない）。`Rows` が1以上なら複数行、`Options` があれば選択（`select`）、`Type: "checkbox"` なら単独のチェックボックス（`Checked`）。`Type: "file"` と `Accept` でファイルの選択。`LabelHidden` は表の中の欄のようにラベルを読み上げ専用にし、`Readonly` は登録URLのような表示用の値に使う。`Autofocus` は画面を開いたときにその欄へフォーカスを移す（明細の表で「行を足す」で足した行、誤りのある最初の欄。1画面に1つだけ）。ほかの画面から `#欄のID` で直接移ると、欄の名前と説明も見える所で止まる（`.form-group :target` の余白） |
| `choices` | `form.Choices` | 同じ名前のラジオ（`Multiple` ならチェックボックス）の組。`fieldset`・`legend` で囲み、説明・エラーを組に関連付ける。エラーの原因が特定の選択肢にあるときは、その `form.Option` の `Invalid` で、その選択肢だけに `aria-invalid` を付ける。最初の選択肢の `input` に `ID` を付ける（誤りの一覧のページ内のリンクの先にする）。選択肢が1つなら `field` の `checkbox` を使う。`Autofocus` は最初の選択肢へフォーカスを移す（誤りのある最初の欄のとき。1画面に1つ） |
| `image-choices`・`image-pager` | `form.ImageChoices`（`features.CoverChoices` で作る） | 代表画像の選択。縮小表示つきのラジオの組で、先頭は「なし」。`Autofocus` は「なし」へフォーカスを移す（誤りのある最初の欄のとき。1画面に1つ）。今選んでいる画像は一覧の範囲の外でも出す。`image-pager` はページ送りのボタンで、Enter で押されないよう保存のボタンより後ろに置く |
| `media-image` | `features.MediaImage` | 記事の画像。`alt`・`width`・`height`・`loading="lazy"` を付ける。`Src` が空なら何も描かない |
| `paragraphs` | `form.Paragraphs` の結果 | プレーンテキストの本文。空行で段落（`p`）、段落の中の改行は `br`。`text-body` で囲み、長い英数字も折り返す |
| `datetime`・`date` | `time.Time` | 日時（「2026年1月2日 15:04」）と日付（「2026年1月2日」）を `<time datetime>` で出す。時刻帯は渡す側で決める（例: `time.Local`）。予定の短い表示（登録URLの期限「1月2日 15:04」）だけは画面で書く |
| `richtext` | `richtext.Doc`（`internal/web/richtext` の `Parse` で読んだもの。固定ページは `ParseWithImages` と `ResolveImages`） | 書き方を絞ったMarkdownの本文（見出し2段、段落、箇条書き、番号付き、表、リンク、強調）。規則の正本は [richtext.md](richtext.md)。利用者の入力はHTMLとして出さず、リンクは小文字の `https://` とサイト内のパスだけ。保存の前に `Parse` を通して、表の上限を欄のエラーにする |
| `confirm-actions` | `form.Confirm`（テンプレートでは `confirm` 関数） | 削除の確認画面の操作の並び。`btn-danger` の「削除する」（`Submit` で変更可）と、`btn-secondary` の「削除せずに戻る」。`{{template "confirm-actions" (confirm 送信先 戻り先 .CSRFToken)}}` |
| `post-button` | `form.PostButton`（テンプレートでは `postButton` 関数） | ボタン1つのPOSTフォーム。CSRFの隠し欄を含み、既定は `btn-secondary`。`primaryButton`、表の行の補足の `rowName`、隠し欄の `hiddenField` を足せる。入力欄のあるフォームには使わない。ボタン1つのフォームを直書きするとテストが落ちる |
| `publish-actions` | `form.PublishActions`（テンプレートでは `publishActions` 関数） | 編集画面の「公開と削除」の節。見出し、保存済みの内容に対して切り替える旨の説明、公開・非公開のボタン（`post-button`。公開は `primaryButton`）、削除の確認画面へのリンク。ボタンの文言は画面が決める（例: お知らせの予約公開）。節を直書きするとテストが落ちる |
| `combobox` | `form.Combobox` | 入力で候補を絞り込み、複数を選ぶ（WAI-ARIAのcombobox＋listbox）。JSなし用のチェックボックスの一覧も描き、`/static/js/combobox.js` が動いたときだけ入れ替える。送信は `Name` の繰り返しで、チェックボックスと同じ。1画面に複数置くときは `ID` を変える |
| `analytics` | `web.Analytics` | アクセス解析の同意の案内と `analytics.js`。`AddAnalytics` を呼んだ応答にだけ出る。`public-shell` がスキップリンクの直後で呼ぶので、枠を使うレイアウトでは呼ばなくてよい |
| `list-header` | `listHeader` の戻り値 | 一覧の画面の先頭（見出し、完了の案内、操作の並び）。`primaryAction`・`linkAction` で操作を渡す。条件で変わる操作や説明の段落を挟む画面は、操作なしで呼んで、後ろに `action-bar` を置く |
| `public-shell` | 画面のデータ | 公開ページの文書全体（`<head>`、スキップリンク、`analytics`、ヘッダー、`main`、フッター）。レイアウトは `{{define "layout"}}{{template "public-shell" .}}{{end}}` と書き、違う箇所だけブロック（`page-title`・`site-meta`・`page_head`・`site-brand`・`site-footer`）を定義する。Siteが無いときの機能のレイアウトは `web.PublicLayout()` |
| `admin-shell` | 画面のデータ | 管理画面の文書全体。ブロックは `script` と `admin-alerts`。ヘッダー・題名・フッターの名前は `{{siteName}}`（環境変数 `SITE_NAME`）で、テンプレートを書き換えずに変える。同梱のレイアウトが自分で `<html>` を書くとテストが落ちる |
| `static-head` | なし | CSSとアイコンの `<link>`（CSS 1本、アイコン3つ。サイトがテーマ `static/css/theme.css` を置いたときだけ、`style.css` の後にもう1本）。URLは中身の版付き（`?v=`）で、CSSを変えるとすぐ新しい版が読まれる。レイアウトの `<head>` で `{{template "static-head"}}` と書く。予約名で、利用側で同じ名前を定義すると解析でエラーになる |

**CSSとアイコンの読み込み**: 同梱のレイアウトは、枠の部品（`public-shell`・`admin-shell`）の中の `static-head` から読み込みます。共通部品は登録されるだけでレイアウトに自動では入らないため、枠を使わない自作のレイアウトでは `<head>` に `{{template "static-head"}}` を書きます。`/static/...` を直接書いたレイアウトも動きますが、版が付かず、CSSの更新が届くまでキャッシュの期間（10分。前段のCDNが引き上げることがある）だけ遅れます。テーマも読み込まれません。`/static/` の他のファイルは、`{{asset "js/combobox.js"}}` で版付きのURLにします。`asset` の引数は文字列だけで、`/static/` に無いファイルや文字列以外の引数は、実行しない分岐の中でも解析（`web.ParseWithComponents`・`web.ParsePage`）でエラーになります。版はファイルごとの中身のSHA-256の先頭12桁で、CSSを変えてもアイコンのURLは変わりません。

**ヘッダーのリンク**: `features.HeaderLinkFeature` を実装した機能（物販）のリンクを、起動時に Core の画面と `web.PublicNavigation` を埋め込んだ機能（と Site）に配り、`AddNavigation(data)` が `HeaderLinks` に入れます。

**ヘッダーの数**: `features.HeaderCountFeature` を実装した機能（物販）は、ヘッダーのリンクに閲覧者ごとの数を添えられます（「カート 3点」）。0のときは要素ごと出ません。

- 出す画面: 機能は `web.PublicNavigation`（か `web.HeaderCountSlot`）を埋め込み、描画の前に `AddHeaderCounts(r, data)` を呼びます。`AddNavigation(data)` だけでは出ません。自作の公開の画面にも、この1行を足します。お問い合わせの画面は、Cookieを読まない約束（CONTACT-INV-1）のため呼びません。
- 見た目: 要素は `<a href="/cart">カート<span class="public-header-count"> 3<span class="public-header-count-unit">点</span></span></a>` です。サイトのCSSは `public-header-count`（数と単位）と `public-header-count-unit`（単位）で整えます。単位を見せないときも、`display: none` ではなく `.visually-hidden` と同じ指定で隠し、読み上げに残します。
- 枠の部品を使わない自作のレイアウトでは、`{{range .HeaderLinks}}` の中で `{{with headerCount $.HeaderCounts .Href}}{{.N}}{{.Unit}}{{end}}` と書きます。カートの画面で数量を変えたときにも数を直すには、リンクの枠に `id="public-header-extra"{{if $.HeaderSwap}} hx-swap-oob="true"{{end}}` を付けます。
- キャッシュ: この機能が1つでも有効なサイトでは、HTMLの応答の `public` のキャッシュの指定を、経路の側（`noCacheHTML`）がまとめて `no-store` に替えます。CSS・画像・`sitemap.xml`・APIは変わりません。

**公開メニュー**: 公開レイアウトのヘッダーで `{{template "public-menu" .}}` を呼びます。ヘッダーの内枠は `site-header-inner public-header`、部品のクラスは `public-nav`・`public-menu`・`public-menu-links`・`public-menu-policy` です。機能側は `web.PublicNavigation` を埋め込み、描画前に `AddNavigation(data)` を呼ぶと、起動時に配られた機能のリンクとお問い合わせ先が入ります。外部のお問い合わせには新しいタブの説明と `noopener noreferrer` を付けます。Siteのレイアウトも同じリンクを使い、トップ内の目次（`page-contents`）やGitHubへの案内は本文に置きます。以前の「開く階層がないのでメニューを折りたたまない」方針は、リンクが増えた狭い画面での移動を整理するため変更しました。

スマホでは標準の `details` / `summary` で開閉し、メニューをヘッダーの下から本文に重ねて表示します。本文の位置は動かしません。三本線／×の自前SVGに「メニュー」「閉じる」を添え、SVGは読み上げから除きます。2つの表示は同じ場所に重ね、使わない方を `visibility: hidden` で隠すので、開閉でボタンの幅は変わりません。背景を操作不能にしない非モーダルのナビゲーションで、開閉にアニメーションは付けません。長い一覧はパネル内でスクロールできます。開いたままTabで本文やフッターへ進むと、フォーカスを隠さないようパネルを下げ（`:has`）、開閉操作へ戻ると再び出します。40rem以上では対応ブラウザだけリンクを常時表示し、非対応では開閉操作を残します。幅を変えても `open` の状態は保存せずDOMのまま保ち、スマホに戻ると直前の開閉状態になります。JSを使わないため、Esc・外側クリックでは閉じず、「閉じる」の操作で閉じます。先頭リンクへのフォーカス移動も追加しません。`role="menu"` や手書きの `aria-expanded` は不要です。管理画面のナビ・フォームは変更しません。

**ナビの今いるページ**: ヘッダーのナビのリンクには、`<a href="/news"{{with navCurrent $.CanonicalPath "/news"}} aria-current="{{.}}"{{end}}>お知らせ</a>` の形で印を付けます（`{{range}}` の中では `.Href` を渡す）。`navCurrent` は、描画のデータの `CanonicalPath` とリンクを比べ、完全に一致すれば `page`、配下の画面（`/news` と `/news/3`）なら `true`、どちらでもなければ空を返します。`CanonicalPath` の無い画面（404等）では空になり、印は出ません。対象は `/` で始まるサイト内のパスだけで、`/` は完全一致のときだけ当たります。ページ内リンク（`/#faq`）・クエリ付きのリンク・外部のURLには付きません。`navCurrent` は部品が使う関数名なので、利用側で別の意味に上書きしないでください。管理画面のレイアウトは、機能が渡す `Current` と要求のパスで同じ値を出します。

`combobox` を使う画面は、レイアウトの `script` ブロック等で `<script src="{{asset "js/combobox.js"}}" defer></script>` を読み込み、その応答で `web.AllowScripts` を呼びます。テンプレートの検査（`test/template_test.go`）の許可リストにその画面を足す必要があります（承認境界4・5）。上限（`Limit`）は画面上の制限で、送信された値の検査はサーバー側で別に行います。

```html
{{template "notice" .Notice}}
{{template "error" .Error}}
<form method="post" action="/items">
  <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
  {{template "field" .NameField}}
  <button type="submit" class="btn btn-primary">保存する</button>
</form>
{{template "pagination" .Page}}
```

## 3. CSSのクラス（`internal/web/static/css/style.css`）

| 用途 | クラス | 例・注意 |
|---|---|---|
| ボタン | `btn` ＋ `btn-primary`・`btn-secondary`・`btn-danger` | `<button>` にも `<a>` にも使える（高さは揃う）。削除等の取り消せない操作は `btn-danger` |
| お知らせ | `alert` ＋ `alert-info`・`alert-warning` | 直接書くより、部品の `notice`・`error` を使う |
| 押せるカード | `card card-link` | カード全体が1つのリンクになる。リンクは `card-title` の中の `<a>` を1つだけにし、カードの中に別のリンク・ボタンを置かない（`<a>` の `::after` が全体を覆うため）。マウスの反応・フォーカスの枠・右下の矢印はCSSで付く |
| 動画の枠 | `video-banner`・`video-link`・`video-thumb`・`btn-video` | 固定ページの本文の `動画: ` の行（`docs/richtext.md` の2.6節）。`video-link` は枠の全体が1つのリンクになる（`btn-video` の `::after` が覆う）ので、枠の中に別のリンク・ボタンを置かない |
| 補足の文字 | `text-meta` | 日付・分類など。お知らせの公開日、カタログのカテゴリ等 |
| カード | `card`、`card-title`、`card-content`、`card-badge` | 囲みの枠。角丸は `--radius-card`（ボタン・入力欄は `--radius`）。`<form class="card">` のようにフォームにも使える。直下の `btn` は、幅40rem未満では全幅、それ以上では文字の幅で左寄せになる |
| 折り返さない | `nowrap` | 金額と「（税込）」の組を途中で折り返さない（カートの行のカードの単価と小計） |
| カートの商品 | `cart-lines`、`cart-line`（`card` と併用）、`cart-line-info`、`cart-line-qty`、`cart-line-label`、`cart-line-subtotal` | 物販のカートの商品ごとのカード（`ul` の `li`）。商品名は `h3`。狭い画面は情報の下に数量と小計、幅40rem以上は横に並べる。小計は「小計 ¥…」と語を付ける |
| 数量の選択 | `qty-select` | 数量の `select` を囲む（部品 `field` はクラスを持たないため）。幅を `--table-qty-min` に決める（閉じた `select` の幅は一番長い選択肢で決まり、狭い画面ではみ出すため。選んだ値は1〜10で、開いた一覧は全文を出す） |
| 価格 | `price` | 物販の税込の価格（「¥5,000（税込）」）。太字で、途中で折り返さない。カタログの一覧のカードと詳細ページで使う |
| タグの並び | `tag-list` | 印の無い横並びの `<ul>`。`role="list"` を付ける |
| 並べる | `grid-2`、`grid-3` | 狭い画面では1列になる |
| 本文（固定ページ）のLPの部品 | `hero`（`hero-title`・`hero-lead`・`hero-cta`）、`action-bar` の `btn`、`grid-2`・`grid-3` の `card` | 本文の `ヒーロー: `・`ボタン: `・`カード: ` の行から部品 `richtext` が描く。正本は [richtext.md](richtext.md) の2.2節。本文のカードの題名と説明の余白は `.richtext .card-title`・`.richtext .card-content` で詰める |
| ボタンの並び | `action-bar`（中央寄せは `action-bar-center`） | 送信と取り消しのボタン等。フォームを並べるときは `inline-form`。幅40rem未満ではボタンが全幅になる |
| 表 | `table-container` で `<table>` を囲む | 狭い画面では表だけが横に動く。`<th scope="col">` と `<caption>` を付ける。下の「表の横スクロール」を参照 |
| 値が変わる2列の表 | `table-totals`（`table` に付ける） | 見出しと値の2列の表で、画面を開いたまま値の文が変わっても列の幅を動かさない（物販のカートの合計）。見出しの列は表の幅の40% |
| 入力 | `form-group`、`field-hint`、`field-error` | 直接書くより、部品の `field` を使う |
| ページ送り | `pagination` | 部品の `pagination` を使う |
| 区切り | `section`、`section-header`、`section-lead` | LP等の大きな区切り |
| 写して使う値 | `select-all` | 1回押すと全体が選ばれる文字（注文の詳細のメールアドレス等）。JavaScript を使わずにコピーしやすくする。コピーのアイコンのボタンを添えるときは、値に `id`、ボタンに `data-copy="その id"`・`aria-label`・`hidden`、知らせの `<span id="その id-status" class="copy-status" role="status">` を書き、`js/copy.js` を読み込む。読み込む画面を増やすのは承認境界4・5 |
| アイコンだけのボタン | `btn-icon` | 名前は `aria-label` で付ける |
| 読み上げ専用 | `visually-hidden` | 画面には出さず、読み上げソフトにだけ伝える文字（表の中の入力欄のラベル等） |
| 開閉 | `faq-list`、`faq-item`、`faq-answer` | `<details>` と組み合わせる |

**表の横スクロール**: `table-container` の枠の中に、枠の外へはみ出して見せる部品（絶対位置の一覧など）を置きません。枠で切られるためです。表はまず折り返して画面に収め、列の下限の合計が画面より広いときだけ `table-container` の中で横に動かします。CSSだけでは「何px超えたら」と判定できないため、しきい値は列の下限で決めます。

- 列の下限は `--table-col-min`（3.75em）、表の中の入力欄の列は `--table-input-min`（10rem）、数量の選択は `--table-qty-min`（4.5em）。どれも `style.css` の `:root` にあり、値を変えるのはここだけです。列ごとに幅を指定しません（例外は、値の文が変わっても列を動かさない `table-totals` だけ）。
- 日時は、日付と時刻の間でだけ折り返します。
- 長い文の列があり、5列以上か、長い文の列が2つ以上で、狭い画面では列が細くなって縦長になる表には、`<table class="table-stack" role="table">` を使います（注文の一覧と明細）。幅40rem未満で1行が1枚のカードになり、「項目名　値」が縦に並びます。それ以上の幅ではふつうの表です。`td` に `data-label`（見出しと同じ文字。値に重ならないように6文字まで）を書き、`table`・`thead`・`tbody`・`tr`・`th`・`td` に `role`（`table`・`rowgroup`・`row`・`columnheader`・`cell`）を書きます（表示を変えると表の意味を失うブラウザがあるため）。
- 幅40rem未満では、セルの左右の余白を詰めます。
- 目安は、幅600px以上で全部の表、幅360px以上で4列までの表が、横に動かずに収まることです。`make test-ui`（`test/browser/shots_test.go`）が同梱の管理画面の表で確かめます。
- 本文の表（`richtext`）は、長いURLやコマンドを割らないよう、列の下限を6emのままにし、この目安の対象にしません。

列の下限の合計が画面幅をわずかに超える幅では、数pxだけ横に動くことがあります。JavaScriptを使わない限り、この境目は無くせません。

インラインの `style` 属性と、新しいCSSファイルは使えません。必要な見た目は `style.css` にクラスを追加します（新しいファイルの追加は承認境界4）。

## 4. 管理画面の画面の型

管理画面（`/admin` 以下）は検索エンジンに載せないよう、レイアウトに `noindex` を持たせます。次のどれかの型で作ります。型ごとの構成と、6節の検査がそろえる点です。

| 型 | 構成（上から） | 見本 |
|---|---|---|
| 一覧 | `list-header`（`h1`「〜の管理」。全てのロールが使う画面は機能の名前（例: 「社内文書」）→ `notice` → 操作の並び（`action-bar`。主操作は `btn-primary` 1つ、他はリンク）→ 表（`table-container`、`caption`、`th scope`、最後の列が「操作」）か、空のときの `<p>`（「〜はまだありません。」）→ `pagination` | `features/news/views/admin_posts.html` |
| 一覧＋追加 | 一覧の後に、`h2`（「〜の追加」）→ `error` → フォーム（`card`）。追加の失敗はこの画面のまま、入力欄にエラーを出す | `features/catalog/views/admin_classifications.html` |
| 作成・編集 | `h1`（「〜の作成」「〜の編集」）→ `notice`・`error` →（プレビューを持つ場合は、フォームの上にプレビューの節）→ フォーム（`card`、入力欄は部品、送信は `btn-primary`。プレビューのボタンは保存の後に置き `formaction` で送る）→ 公開などの別操作（`action-bar`、フォームは `inline-form`）→ 削除（`btn-danger` のリンク、編集のときだけ）→ 一覧へ戻るリンク | `features/news/views/admin_post_form.html`、プレビューは `features/pages/views/admin_page_form.html` |
| 詳細（状態と操作） | `h1`（「〜: 名前」）→ `notice`・`error` → 状態の表 → 操作ごとの `h2` とフォーム → 削除（`btn-danger` のリンク）→ 一覧へ戻るリンク | `features/auth/views/admin_account.html` |
| 削除の確認 | `h1`（「〜の削除」）→ 対象と影響の説明（何が消え、何が残り、元に戻せないか）→ `confirm-actions` | `features/news/views/admin_post_delete.html` |
| 取り消せない操作の確認 | `h1`（「〜の確認」）→ `error` → 対象と影響の説明（何が起き、取り消せないこと）→ 対象（送る文面等）→ `confirm-actions`（`Primary` で送信を `btn-primary` に、`BackText` で「〜ずに戻る」に、確認した内容は `Hidden` で添える） | `features/news/views/admin_post_line.html` |

- `<title>` は `h1` と同じか、`h1` がそれで始まる（例: `h1`「アカウント: 名前（自分）」、`<title>`「アカウント: 名前」）。
- 表の中に削除のボタンを置かない。操作の列は、確認画面へのリンク「編集」「削除」にし、対象の名前を `visually-hidden` で添える（`削除<span class="visually-hidden">（名前）</span>`）。
- 入力の失敗は、送る前と同じ画面・同じ `h1` で、入力した値を残して返す。原因が入力欄にあれば、その欄の `Error`（`aria-invalid`）に、ないとき（一時的な失敗・状態の衝突）は `error`（`role="alert"`）に出す。状態コードは、入力の誤り400、状態の衝突（最後のシステム管理者を消す等）409、一時的な失敗503。
- ログイン・初回登録・登録URLの表示・パスキーの追加（JSで開くフォーム）、文書の閲覧（本文を読ませる画面。`features/documents/views/document.html`）は型の外で、6節の共通の検査だけを当てる。

## 5. 用語とメッセージ

戻るリンクの文言は「〜へ戻る」か、操作をやめる場合の「〜ずに戻る」にします（`TestTemplate_BackLinkWording`）。部品にはしません。

- 操作: 「〜を作成する」（新しく作る主操作）、「保存する」「変更を保存する」、「追加する」（一覧の画面で足す）、「削除する」、「削除せずに戻る」（削除でない取り消せない操作は「配信せずに戻る」のように操作に合わせる）、「〜の一覧へ戻る」、「公開する」「非公開（下書き）に戻す」。表の操作列は「編集」「削除」。
- 件数: 「○件」。0件のときは「〜はありません。」のように言い換える（「0件の項目で使用中」と書かない）。
- エラー: 何が問題か＋どうすればよいか（例:「同じ名前のタグがあります。別の名前にしてください。」）。その画面に関係しない条件を並べた汎用の文を使わない。
- 完了: `notice` に機能の `notice.Messages` の文（「変更を保存しました。」「削除しました。」等）を出す。

## 6. 検査（`go test ./...`）

- `test/admin_ui_test.go`: 登録された管理画面の経路を全部集め、見本のデータ（状態の違うものを含む）と空の状態で開いて、`h1` と `<title>`、`id` の重複と参照先、ラベル、選択肢の組、CSRFトークン、素の箇条書き、表の `caption`・`scope`、表の中の削除ボタン、削除の確認と取り消せない操作の確認の操作の並び、一覧の空の1文を確かめる。わざと失敗する送信では、状態コード・`h1`・エラーの場所・入力の保持を確かめる。
- `test/template_test.go`: 機能のテンプレートで入力欄を直接書かないこと（例外は理由つきの許可リスト）、全部の表の `caption`・`scope`。
- `test/browser/layout_consistency_test.go`（`make test-ui`）: 一覧の画面どうしで、見出しと操作の並びの位置と大きさを実測で比べる。一覧を足したら `listScreens` に足す（足さないとテストが落ちる）。
- **管理画面を足したら**、`adminSamples`（開くURLと画面の型）に見本を足す。成功で画面を返す送信は `adminPostSamples`、入力の失敗は `adminFailures` に足す。見本の無い経路・テンプレートがあるとテストが落ちる。経路は文字列のリテラルで登録する（ソースの経路との突き合わせに使う）。
- 見た目（余白・並び・狭い画面）は検査できないため、`make test-ui` が `test/browser/shots/` に撮る主な画面を見て確かめる。

## 7. 部品を増やすとき

- 2つ以上の機能で同じものを書いたら、部品にすることを検討します。使う予定の無い部品は作りません。
- 部品には単体テストを付けます。画面の部品は、エスケープとアクセシビリティの属性（ラベルの関連付け、`role`、`aria-*`）を検査します。
- この文書の一覧に追加します。
