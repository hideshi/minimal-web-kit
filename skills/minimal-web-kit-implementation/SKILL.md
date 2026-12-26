---
name: minimal-web-kit-implementation
description: minimal-web-kitで機能を実装・変更する際に、Go・SQLite・SSR・データ保護・HTML/CSSの規約を適用する。機能別の実装スキルと併用し、このキット固有の構造と安全策を維持する。
---

# 実装・変更スキル (minimal-web-kit-implementation)

このスキルは、ひな形の構造と標準ライブラリの既定解に従ってコードを追加・変更するための手順です。

他の専門スキルと併用し、minimal-web-kit固有の判断・規約を補完します。一般的な開発手順を置き換えるものではありません。

## 1. 標準機能での既定解一覧
AIが安易に外部ライブラリを追加しないよう、以下の標準解を優先して使用します。

| 目的・課題 | 推奨する標準解 | 避けるべき外部依存 |
|---|---|---|
| ルーティング | `http.NewServeMux` (Go 1.22+ パターン構文) | gin, echo, chi |
| 画面描画 | `html/template` (SSR, 自動HTMLエスケープ) | react, vue, 外部テンプレートエンジン |
| 識別子・トークン | `crypto/rand` (16バイト乱数のHex文字列) | google/uuid などの外部ライブラリ |
| ハッシュ化 | `crypto/sha256` | 外部ハッシュライブラリ |
| 構造化ログ | `log/slog` ＋ `slog.LogValuer` | zap, logrus |
| アセット配信 | `embed.FS` ＋ `http.FS` | 外部アセットサーバー、外部ビルドツール |
| 入力検証 | Go標準の手書き条件分岐と文字数チェック | go-playground/validator |
| マイグレーション | 埋め込みSQLファイル (001_init.sql等) | migrate, goose |

## 2. 機能（Feature）の作り方
新しく書く前に `docs/components.md` の部品（入力の検査、独立経路の守り、ページ送り、完了メッセージ、画面部品）で作れないかを確かめる。テンプレートは `web.ParseWithComponents` で解析し、部品を使う。
1. **配置**: `features/<名前>/` に機能を作り、`cmd/server/features.go` で登録する。`features/` にある同梱機能の名前（`site`・`news`・`auth`・`catalog`・`contact`・`pages` 等）は予約名で、自作機能には使わない。
   キット本体に同梱機能を足したら、`features/site/views/index.html` にカードを足す（`test/landing_test.go` が確かめる）。別のサイトでトップを書き換えたら、同じファイルの先頭の印 `kit-landing` を消す。
2. **スキーマ**: テーブルは `features/<名前>/migration.sql` に書き、`Init` から同じファイルを適用する。同時に `docs/data-inventory.md` を更新する（台帳テストは全 `features/*/migration.sql` を照合する）。`internal/store/migrations/` はCoreのスキーマだけに使う。
3. **経路**: 匿名セッションを使う画面は `RegisterRoutes` に載せる（CoreのCSRF検査とOwnerIDの解決を通る）。データはOwnerIDで分離する。Cookieを使わない公開ページや独自認証の管理画面は `IsolatedRoutesFeature` に載せ、認証・CSRF・Origin検査を機能自身で実装する。
4. **任意のインターフェース**: 口の一覧の正本は `features/feature.go` で、使う前にそこから選ぶ。例: トップ画面の差し替えは `CustomRootFeature`、期限切れデータの削除は `PurgeFeature`、ナビへのリンクは `NavLinkFeature`（再起動なしで変わるなら `DynamicNavLinkFeature`）、サイト全体のヘッダー・フッターは `LayoutFeature` と `LayoutConsumer`、どの経路にも当たらないGET・HEADを受けるのは `FallbackFeature`、運用コマンドは `CommandFeature`、AIエージェントに操作させるのは `MCPFeature`（読み取りは `Read`、書き込みは `Prepare`・`Apply`。`Apply` は状態の照合と保存を不可分に行う。日時は読み取りを `features.MCPTime`（UTC）、受け取りを `MCPParseTime`（時差必須）、確認の文を `MCPLocalTime` で扱い、書式を直接書かない）、保存情報の説明は `PrivacyFeature` で提供し、`Internal: true` の説明は `AccountNoticeConsumer` を通じてログイン後の画面へ、それ以外は公開のプライバシーポリシーへ載せる。「他の機能があるか」で分岐するコードは書かず、これらの口を使う。
   Registry から他の機能へ値を配る口（`AccountNoticeConsumer`・`NavLinkConsumer`・お問い合わせの行き先等）を足したら、受け手が0と2以上のときの動きを `BuildRoutes` で決め、黙って捨てない。必須の情報が失われるなら起動を止める。非公開の情報を公開側へ戻さない。受け手の無い Registry で `app.BuildRoutes` を呼ぶテストを置く（見本: `TestNotices_InternalNeedAPage`）。
5. **型**: 機密や本文を含む型には `slog.LogValuer` を実装する。
6. **仕様との同期**: 挙動を変える `feat`・`fix` では、同じコミットで `docs/domain/<機能>.md` を更新する（条件・文言・拒否の仕方が変わるなら表も直す）。実装が仕様と違うと分かったら、実装に文書を合わせて済ませず、不具合か要件の変更かを判断する（`docs/README.md`）。守り続ける挙動にはテストを書き、不変条件の番号を足す。リファクタリングで挙動が変わらないなら更新しない。
   同じコミットでREADMEも直す。変えた機能の節と、機能をまたぐ箇所（冒頭、特徴、JSの説明、依存、コマンドと環境変数の表、プロジェクト構成）を見る。足した機能や変えた言葉でREADMEを検索し、「含みません」「ありません」「できません」のような否定の文がまだ正しいかを確かめる。`test/readme_test.go` は載っているかだけを見て、内容は見ない。全体の読み直しは、大きな機能を足した後と公開の前に行う。
7. **不変条件**: `docs/domain/<機能>.md` の不変条件を確かめるテスト関数の説明コメントに、`// 不変条件: AUTH-INV-1, AUTH-INV-2` の形で番号を書く。原子性が要る条件はSQLの1つの文かトランザクションで守り、その関数のコメントにも番号を書く。
8. **画面とCSS**: テンプレートは機能の `views/` に置き、`html/template` で描画する。インライン `style`・`<style>`・`<script>` を書かず、意匠は `style.css` のクラスかセマンティックなHTMLで表す。フォーカス表示（`:focus-visible`）とコントラストを維持する。色は `:root` の変数を通す（直書きはテストが落ちる）。新しい色の変数を足したら、`test/theme_test.go` の色の組と、サイトのテーマへの影響（色は全部か無し）を確かめる。お客様の色と書体は `style.css` を変えず、テーマ `theme.css` で差し替える（`docs/ui-guidelines.md` の7節）。
9. **CSS・アイコン・JSの読み込み**: レイアウトは枠の部品（`public-shell`・`admin-shell`）を呼び、違う箇所だけブロックを定義する。枠を使わない自作のレイアウトの `<head>` には `{{template "static-head"}}` を書く。ボタン1つのPOSTフォームは `post-button` を使う。`/static/` の他のファイルは `{{asset "..."}}`（引数は文字列だけ）で読み込む。`/static/...` を直接書かない。決まりの正本は `docs/components.md` の2節。テストでHTMLの中の参照を期待値にするときは、URLを直接書かずに `web.AssetURL` を使う。
10. **キットから作ったサイトを書き換えるとき**: 同梱のファイルを直す前に、差し替えの口を使う。環境変数（`SITE_NAME`・`CATALOG_LABEL`・`CONTACT_FORM_URL` 等）、テーマ `theme.css`、枠の部品のブロック、4の口（`CustomRootFeature`・`LayoutFeature` 等）、自作の機能（`features/<名前>/`）の順に検討する。同梱のファイルを直すほど、キットの取り込みで衝突する。書き換えたら、キット用の検査を止める印を外す（トップは1の印 `kit-landing`、READMEは先頭の見出し `# minimal-web-kit`）。同梱の文言・導線・挙動を直接変えたら、それを確かめるテスト（例: `features/site/site_test.go` の文言）と `docs/domain/` を同じ差分で直す。検査を消すのは、そのサイトに当てはまらないものだけにする。
11. **入力を読む部品**（本文の記法など）: 先に仕様（行の種類を決める順番の表と、境界の例）を書き、例を全部テストにする。`[[[…` のような意地悪な入力でも、読む時間が入力の長さに比例することを測る。ファズでは、HTMLが崩れないことに加えて、構造の不変条件（表の列数、許可したURLだけ、入力の文字を落とさない）を確かめる。見本は `internal/web/richtext` と `docs/richtext.md`。

## 3. データ保護とセッションの拡張
- 取得する入力は形式・UTF-8・長さ・本文サイズをサーバー側で検証し、解析エラーを扱う。文章と1行の値は `internal/web/form`（`form.Text`・`form.Line`）で検査する。`template.HTML` 等による自動エスケープの回避は行わない。
- Featureの検索・更新・削除は、リクエストの識別子だけを信用せずOwnerIDで絞る。共有・システム管理者操作は別途権限を検証する。
- 管理機能には明示的な認証を付ける。同梱の管理者認証（`features/auth`。提供機能 `features/auth/oidcop`、利用機能 `features/federatedauth` に置き換えられる）を使い、`features.AdminConsumer` で受け取った `Admin` の `Page`・`Form` で全経路を守る。`auth` のパッケージや表に直接依存しない。無記名セッションを持つだけでシステム管理者にしない。状態変更をGETで実装せず、CSRF保護と認可を両方適用する。
- SQLの文は固定の文字列だけで作り、値は `?` で渡す。表の名前のように `?` で渡せないものは、固定の文字列を返す関数で選ぶ（`test/sql_static_test.go`）。
- テストの置き場所: 1か所でしか使わない短い処理は、関数に分けず、呼び出し側の動きをテストする。2か所以上で使うようになったら切り出して単体テストを書く。
- 検査や守りのテストには、落ちるべき例も置く（例: `TestSQL_CheckerFindsUnsafeStatements`）。応答のテストを `w.Code < 500` のような「失敗しなかった」だけで終わらせない（全部が未認証の303でも通る）。経路ごとに期待する状態コードを書き、保存する経路では読み返した値を、拒否する経路では保存されないことを確かめる（見本: `TestBoundary_StrangeValuesAreHandled`）。
- SQLiteの接続別PRAGMAを全接続に適用し、外部キーのCASCADE、期限切れ照会、GC、削除後の再アクセスを確認する。
- `owners` へのCASCADEは、セッション破棄と30日放置のGCで消えてよいブラウザ単位の一時データに限る。お知らせの記事・業務データ等の残すべきデータは `owners` に紐づけず、システム管理者アカウント等の別の持ち主と保持・削除方法を設計する。
- 公開ページでは `EnsureSession` を呼ばない。ハンドラ単体でなく、Routes経由でCookie発行と保存件数を確認する。サーバー起動時のDB初期化とページ表示時の保存は区別する。
- ログには生の入力・URLパス・クエリ・ヘッダー・panic値・DBエラーを安易に渡さず、固定の分類とサーバー生成IDを使う。`LogValuer` だけで文字列や外部ライブラリのエラーは保護できない。
- 削除の説明は稼働DB上のレコード削除の範囲に限定し、WAL・バックアップ・外部フォームの保持を別途説明する。
- 独立経路の状態変更（POST）では、`internal/web/guard` の `guard.SameOrigin` と `guard.CSRF` を使い、自前で書き直さない。`Sec-Fetch-Site: same-origin` を必須にする。`Origin` は、Coreの `Referrer-Policy: no-referrer` により同一オリジンでも `null` になるため、`null` か自サイトとの一致を認める。加えて、セッションに結びつけたCSRFトークンと `SameSite=Strict` のCookieを使う。
- 日時はUNIX秒で保存し、表示はサーバーのタイムゾーン（`TZ`）で行い、部品 `datetime`・`date`（`<time datetime>` 付き）で描く。
- フォームの送信の後に別のオリジンへ移すときは、303にしない。CSPの `form-action 'self'` が転送を止めるため、中継のページ（`Refresh` ヘッダーと通常のリンク）で移す。
- 同じ処理は共通の関数で書く。更新・削除の結果は `store.AffectedOne`（`RowsAffected` のエラーを捨てない）、URLの番号は `web.PathID`（本文の番号は `form.ID`。`01`・`+1` は受け付けない）、書き込みの競合（BUSY・LOCKED）の判定は `store.Busy` を使う。
- 404は「無い」ときだけ返す。DBの障害を「ページが見つかりません」に見せず、500（競合なら503）にする。

## 4. UIを拡張するとき
- 管理画面は `docs/components.md` の「画面の型」の見本と部品（`field`・`choices`・`confirm-actions` 等）で組み、入力欄を直接書かない。用語とエラー文は同じ文書の「用語とメッセージ」に揃える。画面を足したら `test/admin_ui_test.go` の `adminSamples`（入力の失敗は `adminFailures`）に見本を足す。
- 入力欄の部品は公開ページのフォーム（検索・絞り込み・お問い合わせ等）でも使う。直書きを許す一覧に足すのは、部品を広げても作れない場合だけにし、理由を残す。見た目は機能専用のクラス（例: `catalog-check`）を作らず、汎用のクラスで表す。
- 見出しをh要素で表し、lang、ランドマーク、スキップリンク、入力ラベル、表見出しと外部リンクの説明を維持する。
- 通常・hover・focusの文字色と背景色、入力境界とフォーカスの識別を確認する。カード数に応じた列数と狭い画面での1列表示を設計し、固定幅・固定高さで文字を切らない。
- JavaScriptを使わず、標準のリンク・button・details/summaryで操作を提供する。承認済みの例外は、`make add-analytics` のサイトの公開ページの `analytics.js`、管理者認証の画面の `webauthn.js`、Coreの `htmx.min.js` とつなぎのJS（カタログ公開一覧の `catalog.js`、貸出の記録の画面の `lending.js`。物販のカートの画面は htmx だけ）、カタログの項目の作成・編集画面のCoreの部品 `combobox.js`、物販の注文の詳細のCoreの部品 `copy.js` で、例外の拡大は承認境界4・5に当たる。開閉・モーダル・メニューは `<details>`・`<dialog>`・`popover` で作り、承認を得てhtmx等を使う場合は `docs/ui-guidelines.md` の決まり（CSP、CSRF、変化の通知、フォーカス、JSなしでの動作）に従う。外部フォームURLは実際の窓口に設定し、新規タブの通知と `noopener noreferrer` を維持する。
- `hidden` 属性が `.card`・`.btn` 等の `display` 指定に負けないよう、`style.css` 末尾の `[hidden]` 規則を保つ。`<button>` と `a.btn` を並べる画面では、高さが揃うかを確認する。
- 一覧の画面の先頭は部品 `list-header` で書く。UIを変えたら `make test-ui` を実行し、`test/browser/shots/` の画面を見る。報告には、見た画面と見ていない画面を書く。取り込みの衝突を解消した後も同じ。
- ナビ・見出し・ボタンの用語は既存の画面に揃える（例: 「ホーム」「プライバシーポリシー」）。

## 5. コマンドと生成するファイル
- サブコマンドの結果は標準出力に出し、ログは標準エラーにエラーだけを出す。登録URL等の表示にログを混ぜない。
- コードを生成・書き換えるツールは、元のファイルがgofmt済みなら結果もgofmt済みに保ち、整形されていない利用者のコードの見た目は変えない。
