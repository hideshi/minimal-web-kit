# 取得・保存データ台帳 (data-inventory.md)

この文書は、本アプリケーションの取得・保存データについて、利用目的・保存先・保持期間・削除方法を管理する正本（SoT）です。氏名などを既定で取得しない方針と、現在のひな形の保存項目を記録します。

## テーブル定義書との役割分担
- 本台帳は、何の情報を、何のために、どこへ、いつまで保存し、どう削除するかを管理します。
- テーブル定義書を別途作成する場合、型・制約・関連などDB構造の詳細はそちらで管理し、本台帳と相互参照します。利用目的・保持・削除の方針を別の正本へ重複させません。
- 現状は独立したテーブル定義書がないため、本台帳にDB照合用のテーブル・列一覧と型等の補助情報を併記しています。実DBの構造はマイグレーションSQLで実装します。
- `test/data_schema_test.go` は本台帳と実スキーマのテーブル名・列名を双方向に照合します。型・NULL制約・外部キーの一致や、本台帳に書かれた保持・削除方針すべてを保証する検査ではありません。

列や保存項目を追加する場合は、事前に利用者の承認を得て本台帳を更新してください。外部フォーム・Cookie・ログ等の扱いを変更する場合も、対象の情報・保存先・目的・保持・削除方法を本台帳で明確にし、画面の説明と揃えます。
本台帳はmakeコマンドで自動生成・更新されません。ただし、14節の業務記録の表は、定義（`features/records/defs`）から `make records-inventory` が生成します（印の間は手で直しません）。テストは読み取りだけを行います。

---

## 1. 取得・保存しない情報（明示的な非取得）

以下の情報は、本システムでは**一切取得・保存しません**（お問い合わせ機能を有効にした場合、送る人が任意で書くお名前・返信先と、運営者が対応のために書くメモを除く。§7を参照）。
- 氏名、ニックネーム（管理者認証のアカウントの「呼び名」は、アカウントを見分けるための運用上のラベルで、実名・メールアドレスを入れない運用とする。§4を参照）
- メールアドレス、電話番号、住所
- 生年月日、年齢、性別
- パスワード（実名不要なセッションのみで識別）
- 接続元IPアドレス、User-Agent（アクセスログにも記録しない）
- 指紋・顔などの生体情報（管理者認証のパスキーでは、生体認証は認証器の中で完結し、サーバーには届かない）

### 運営者への通知で外部へ送る情報（`NOTIFY_WEBHOOK_URL_FILE` を設定した場合のみ）
- 送り先: 運営者が設定した Slack か Discord の Webhook（1つ）。
- 送る情報: サイトの名前（`SITE_NAME`）、出来事の種類、件数、時間の幅、固定の案内文。お問い合わせの本文・お名前・返信先、アカウント、パスキーの名前、IPアドレスは送らない（`docs/domain/notify.md` の NOTIFY-INV-1）。
- 保存: DBには何も保存しない。件数はメモリだけに持ち、送ったら消す。送り先のサービスに残る記録は、そのサービスの規約で扱われる。
- DBの外のファイル: Webhook の URL を書いたファイル。URL を知る人は誰でもそのチャンネルに投稿できるため、所有者だけが読める権限でなければ起動しない。バックアップを含めて保護し、公開リポジトリに置かない。

### お知らせのLINEでの一斉配信で外部へ送る情報（`LINE_CHANNEL_ID` と `LINE_CHANNEL_SECRET_FILE` を設定した場合のみ）
- 送り先: LINE の Messaging API（`https://api.line.me` のトークンの発行と一斉送信の2つだけ）。管理画面で、サイト管理者以上が記事ごとに送る操作をしたときだけ送る。
- 送る情報: トークンの発行にチャネル ID とチャネルシークレット。一斉送信に、サイトの名前（`SITE_NAME`）・公開済みの記事の題名・記事の URL の文面と、再送の鍵。本文・アカウント・閲覧者の情報は送らない（`docs/domain/news.md` の NEWS-INV-19）。
- 受け取る情報: 15分有効のトークン（保存しない）。友だちの識別子やプロフィールは受け取らない（Webhook を受けない）。
- 保存: 5節の `news_line_broadcasts`。LINE の側に残る配信の記録と友だちの情報は、LINE の規約で扱われる。
- DBの外のファイル: チャネルシークレットを書いたファイル。知る人は誰でもトークンを発行して友だち全員に送れるため、所有者だけが読める権限でなければ起動しない。バックアップを含めて保護し、公開リポジトリに置かない。

### 固定ページのリンクのプレビューの取得で外部へ送る情報（`make add-pages` で有効化し、本文に `リンク: ` の行を書いた場合のみ）
- 送り先: 本文の `リンク: ` の行に書いたURLのサイトと、そのページが示すOGPの画像のサイト（転送先を含む）。管理者が保存・取り直しをしたときに記録した頼みに沿って、サーバーの裏の処理が送る。
- 送る情報: サーバーのIPアドレス、固定のUser-Agent（キットの名前だけ）、本文に書いたURL（クエリを含む）。Cookie・閲覧者の情報・アカウントは送らない（`docs/domain/pages.md` の PAGES-INV-22・23）。
- 受け取る情報: ページの `<head>` の題名・説明・画像のURLと、画像。8節の `page_link_previews` とメディアの画像に保存する。

---

## 2. 永続化データ一覧

### テーブル: `owners`
データの所有権を識別するための内部エンティティ。氏名等の個人情報は含まず、ランダムな識別子を使用します。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | TEXT | NO | 所有者の一意識別 | 削除時またはセッションGC時 | 128ビット以上のランダムID（UUID/Hex） |
| `created_at` | INTEGER | NO | 作成時刻の記録 | 同上 | UNIXエポック秒 |

### テーブル: `sessions`
利用者が同一ブラウザからアクセスしていることを識別するためのセッション情報。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `token_hash` | TEXT | NO | セッション照合 | 最終アクセスから30日 | 生トークンはCookieにのみ保持し、DBにはSHA-256ハッシュのみ保存 |
| `owner_id` | TEXT | NO | 所有者への紐付け | 同上 | `owners.id` への外部キー（ON DELETE CASCADE） |
| `created_at` | INTEGER | NO | セッション開始時刻の追跡 | 同上 | UNIXエポック秒 |
| `last_seen_at` | INTEGER | NO | 放置セッションのGC判定 | 同上 | UNIXエポック秒。アクセスごとに更新 |

---

## 3. データの破棄とライフサイクル

1. **ユーザー自身による即時削除**:
   - セッション破棄操作（`/account/delete-all`）により、当該 `owner_id` を `owners` テーブルから削除。外部キーの `ON DELETE CASCADE` により、稼働データベース上の紐づく全セッションおよび各機能のレコードが自動的に連動削除されます。
2. **放置セッションの自動GC（Garbage Collection）**:
   - サーバー起動時および1時間ごとの処理により、最終アクセスから30日以上経過したセッションを削除します。
   - 有効なセッションが1件も残っていない所有者を `owners` テーブルから削除し、カスケードにより紐づくデータを一括削除します。同じ所有者に有効なセッションが残っている場合は、所有者とデータを残します。
   - このため、`owners` へCASCADEで紐づけるのは、ブラウザ単位の一時データに限ります。お知らせの記事や業務データのように残すべきデータは `owners` に紐づけず、保持期間と削除方法を本台帳に別途定めます。
   - ブラウザの `session` のCookieの期限も、セッションを照合した応答のたびに30日に延ばします。ブラウザとサーバーのどちらも、最終アクセスから30日で切れます。
   - 物販が有効なサイトのお知らせ・カタログ・固定ページと、Siteの `/`・`/privacy` は、ヘッダーのカートの点数のために、このCookieとセッションを読むだけです。最終アクセスの日時もCookieの期限も変えません（見るだけでは延びません）。`/cart` と、Siteの無い構成の `/`・`/privacy` は、今までどおり開くたびに延ばします。
3. **ブラウザ側でのCookie消去**:
   - ブラウザ側でCookieを削除した場合は、端末からのセッション識別が切断されます。サーバー上の残存レコードは最終アクセスから30日経過後に自動GCされます。
4. **DBの複製**:
   - `backup` コマンドの複製と、表を作り直す移行の前の複製（`pre-migration-*.db`）は、DB全体を含みます。権限は所有者だけが読める0600です。
   - 自動では消えません。保持期間と保存先は運営者が決め、プライバシーポリシーに書いて、期限を過ぎたものを削除します（[deploy.md](deploy.md) の8節・9節）。稼働DBで削除したデータも、削除前の複製には残ります。

---

## 4. 管理者認証（パスキー）のデータ（`make add-auth`・`make add-news` で有効化した場合のみ）

管理者認証（`features/auth`）を有効化すると、起動時に `features/auth/migration.sql` で以下のテーブルを作成します（既存のデータは削除しません）。お知らせ機能を有効化すると、管理者認証も一緒に有効になります。登録を無効化してもテーブルとデータは残ります。

この節の要約は、管理者認証の `PrivacyNotices`（`features/auth/auth.go`）でログイン後の画面（`/admin/data-notice`）に載ります。公開のプライバシーポリシーには載せません。保存項目・保持期間を変えたら、両方を揃えてください。

アカウント・パスキー・管理者セッションは匿名の所有者（`owners`）に紐づけません。Coreのセッション破棄や30日放置のGCでは削除されません。氏名・メールアドレス・パスワード・生体情報は保存しません。

アカウント導入前の形式（`auth_settings` がある）のDBでは起動を止めます。`auth-recover -reset-schema` で管理者認証の表だけを作り直します（パスキーは登録し直し。他の機能のデータは残ります）。

### テーブル: `auth_accounts`
管理画面にログインできるアカウント。ロールはシステム管理者（`admin`）とサイト管理者（`site_admin`）。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | アカウントの識別 | システム管理者が削除するまで | 連番。ログにはこの番号だけを記録する |
| `name` | TEXT | NO | 管理画面でアカウントを見分ける呼び名 | 同上 | 50字以内・重複不可。運用上のラベルで、実名・メールアドレスを入れないよう画面で案内する。認証器のアカウント選択（displayName）にも表示される。ログに記録しない |
| `role` | TEXT | NO | 権限の判定 | 同上 | `admin`（アカウントの管理もできる）・`site_admin`（各機能の管理画面）・`user`（公開サイトの編集はできない）。`user` は共通認証で外部にログインする構成（`federated_accounts`）には無い |
| `webauthn_user_id` | BLOB | NO | 認証器に登録するアカウントの識別子 | 同上。鍵のリセット・`auth-recover` で再生成 | ランダム16バイト。個人名を含まない |
| `created_at` | INTEGER | NO | 作成日時の表示 | 同上 | UNIXエポック秒 |
| `disabled_at` | INTEGER | YES | 停止の記録 | 同上 | UNIXエポック秒。停止中はログインできない |
| `last_login_at` | INTEGER | YES | 最終ログイン日時の表示 | 同上 | UNIXエポック秒 |

### テーブル: `auth_credentials`
登録済みのパスキー。既定は同期・バックアップできない端末固定の認証器のみで、`AUTH_ALLOW_SYNCED_PASSKEYS=true` のときは同期型も含む（種類は保存しない）。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | BLOB | NO | 認証器の識別（credential ID） | 本人かシステム管理者が削除するまで。アカウントの削除・鍵のリセット・`auth-recover` で削除 | ログに記録しない |
| `account_id` | INTEGER | NO | パスキーの持ち主のアカウント | 同上 | `auth_accounts.id`。アカウントの削除で一緒に削除 |
| `public_key` | BLOB | NO | 署名の検証 | 同上 | 公開鍵（SPKI DER）。秘密鍵は認証器の外に出ない |
| `alg` | INTEGER | NO | 署名アルゴリズムの識別 | 同上 | ES256(-7)・EdDSA(-8)・RS256(-257) |
| `sign_count` | INTEGER | NO | 複製の疑いの検出 | 同上 | 署名カウンタ。同期型では0のままのことが多く、検出は働かない |
| `label` | TEXT | NO | 管理画面での表示 | 同上 | 端末名、50字以内。個人名を入れないよう案内する |
| `disabled_at` | INTEGER | YES | 複製の疑いによる無効化の記録 | 同上 | UNIXエポック秒 |
| `created_at` | INTEGER | NO | 登録日時の表示 | 同上 | UNIXエポック秒 |
| `last_used_at` | INTEGER | YES | 最終使用日時の表示 | 同上 | UNIXエポック秒 |

### テーブル: `auth_sessions`
アカウントのログイン状態。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `token_hash` | TEXT | NO | 管理者セッションの照合 | 無操作2時間または発行から12時間。ログアウト・復旧・パスキー削除・アカウントのロール変更・停止・削除時にも削除 | 生トークンはCookie `admin_session` にのみ保持し、DBにはSHA-256ハッシュのみ保存 |
| `account_id` | INTEGER | NO | ログイン中のアカウント | 同上 | `auth_accounts.id`。ロールは要求ごとにアカウントから読む |
| `created_at` | INTEGER | NO | 発行時刻の記録 | 同上 | UNIXエポック秒 |
| `last_seen_at` | INTEGER | NO | 無操作による失効の判定 | 同上 | UNIXエポック秒 |
| `expires_at` | INTEGER | NO | 絶対期限による失効の判定 | 同上 | UNIXエポック秒 |

### テーブル: `auth_setup_tokens`
パスキーの登録用の1回限りのトークン（初回登録・復旧・管理画面からの招待）。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `token_hash` | TEXT | NO | 登録トークンの照合 | `auth-setup`・`auth-recover` は発行から15分、管理画面の発行は24時間。使用済み・失効分はGCで削除 | 生トークンは登録URLのフラグメントにのみ含め、DBにはSHA-256ハッシュのみ保存 |
| `account_id` | INTEGER | NO | 登録先のアカウント | 同上 | `auth_accounts.id` |
| `expires_at` | INTEGER | NO | 失効の判定 | 同上 | UNIXエポック秒 |
| `used_at` | INTEGER | YES | 1回限りの使用の記録 | 同上 | UNIXエポック秒 |

### テーブル: `auth_federated_subjects`
共通認証で他のシステムに渡す仮名の識別子と、アカウント全体の失効世代。提供機能を外しても、通常の管理者認証の停止等で世代を進めます。連携先の間で共通の識別子なので、連携先どうしを突き合わせれば同じ人と分かります。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `sub` | TEXT | NO | 連携先に渡す識別子 | アカウントの削除から12時間2分後のGCまで | 256ビットの乱数。パスキーのリセットでは変えない。アプリのログに出さない |
| `account_id` | INTEGER | YES | 識別子の持ち主 | 同上 | `auth_accounts.id`。アカウントの削除でNULLになる |
| `account_epoch` | INTEGER | NO | 過去のログインの失効 | 同上 | 停止・削除・鍵のリセット・複製の疑い・復旧で増やす。戻さない |
| `deleted_at` | INTEGER | YES | 削除の墓標の期限の判定 | 同上 | UNIXエポック秒 |

### テーブル: `auth_oidc_clients`
連携先の登録。CLIだけで管理します。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `client_id` | TEXT | NO | 連携先の識別 | 運用者が削除するまで | 256ビットの乱数。再利用しない |
| `label` | TEXT | NO | ログインの確認画面での表示 | 同上 | 100バイト以内 |
| `redirect_uri` | TEXT | NO | 戻り先の完全一致の照合 | 同上 | HTTPSのみ。連携先につき1件。AIエージェントのクライアントは、ループバックのHTTPか、claude.ai の決まった1つ |
| `enabled` | INTEGER | NO | 連携先の停止 | 同上 | 0か1 |
| `client_epoch` | INTEGER | NO | 連携先の停止・再開、全体の失効 | 同上 | 増やすだけで戻さない |
| `agent_resource` | TEXT | YES | その連携先のMCPに、AIエージェントのトークンを出してよいか | 運用者が `oidc-client-agent <client_id> off` にするか、連携先を削除するまで | 連携先の戻り先と同じオリジン＋`/mcp`。NULLなら出さない（既定）。NULL以外は一意。既存のDBには起動の時に列を足す |

### テーブル: `auth_oidc_client_secrets`
連携先の秘密値のハッシュ。新旧2件までです。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `client_id` | TEXT | NO | 持ち主の連携先 | 連携先の削除まで | `auth_oidc_clients.client_id` |
| `secret_hash` | TEXT | NO | 資格情報の照合 | 更新で旧値は24時間後に失効し、GCで削除。漏洩時は直ちに削除 | SHA-256のみ。生の値は生成時に1度だけ表示する |
| `expires_at` | INTEGER | NO | 失効の判定 | 同上 | UNIXエポック秒。現用の値は期限なしを表す大きな値 |

### テーブル: `auth_oidc_grants`
アカウントごとの、連携先の利用許可。取り消しても世代のために行を残します。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `client_id` | TEXT | NO | 許可の対象 | 識別子または連携先の削除まで | `auth_oidc_clients.client_id` |
| `sub` | TEXT | NO | 許可された人 | 同上 | `auth_federated_subjects.sub` |
| `allowed` | INTEGER | NO | 利用の可否 | 同上 | 0か1 |
| `grant_epoch` | INTEGER | NO | 取り消し・コードの再利用時の失効 | 同上 | 増やすだけで戻さない |

### テーブル: `auth_oidc_requests`
進行中の認可要求とコード。1行にまとめ、コードの消費と認証時の世代を切り離しません。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `request_id` | TEXT | NO | 要求の識別 | 未完了は5分。消費済みは12時間2分 | 256ビットの乱数。単独では続行できない |
| `flow_hash` | TEXT | NO | ブラウザとの結びつけ | 同上 | Cookie `oidc_flow` のSHA-256 |
| `client_id` | TEXT | NO | 要求元の連携先 | 同上 | `auth_oidc_clients.client_id` |
| `redirect_uri` | TEXT | NO | 戻り先 | 同上 | 登録値と完全一致したもの |
| `state` | TEXT | NO | 連携先への返送 | 同上 | 連携先が発行した一時的な値。ログに出さない |
| `nonce` | TEXT | NO | IDトークンへの反映 | 同上 | 同上 |
| `challenge` | TEXT | NO | PKCEの検査 | 同上 | S256の値 |
| `sub` | TEXT | NO | 本人の固定 | 同上 | 本人の確認の前は空文字 |
| `account_epoch` | TEXT | NO | 本人の確認の時点の世代の固定 | 同上 | 10進の文字列。確認の前は空文字 |
| `client_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `grant_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `auth_time` | INTEGER | NO | 本人確認の時刻 | 同上 | UNIXエポック秒。管理者セッションの発行時刻 |
| `expires_at` | INTEGER | NO | GCの判定 | 同上 | UNIXエポック秒 |
| `code_hash` | TEXT | YES | コードの照合 | 同上 | SHA-256のみ。生の値は保存しない |
| `code_expires_at` | INTEGER | NO | コードの期限（60秒） | 同上 | UNIXエポック秒 |
| `consumed_at` | INTEGER | NO | 一回限りの消費と、再利用の検出 | 同上 | UNIXエポック秒。未消費は0 |

### テーブル: `auth_agent_clients`
AIエージェントの公開クライアントの印。行があれば、秘密値を持たず、ループバックの戻り先はポートだけ可変にします（claude.ai の戻り先は完全一致）。名前と戻り先は `auth_oidc_clients` に置きます。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `client_id` | TEXT | NO | 公開クライアントの識別 | `auth_oidc_clients` の行と同じ | 外部キーで一緒に消える |

### テーブル: `auth_agent_requests`
AIエージェントの進行中の認可要求とコード。OIDCのログインとは表を分けます。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `request_id` | TEXT | NO | 要求の識別 | 未完了は5分。消費済みは接続が終わるまで（最後の更新から30日、許可から最長90日） | 256ビットの乱数 |
| `flow_hash` | TEXT | NO | ブラウザとの結びつけ | 同上 | Cookie `agent_flow` のSHA-256 |
| `client_id` | TEXT | NO | 要求元のクライアント | 同上 | `auth_agent_clients.client_id` |
| `redirect_uri` | TEXT | NO | 戻り先 | 同上 | ポートを含む実際の値 |
| `state` | TEXT | NO | クライアントへの返送 | 完了まで（消費のときに空にする） | クライアントが発行した一時的な値。ログに出さない |
| `challenge` | TEXT | NO | PKCEの検査 | `request_id` と同じ | S256の値 |
| `resource` | TEXT | NO | 接続先の固定 | 同上 | RFC 8707の値 |
| `scope` | TEXT | NO | 権限の固定 | 同上 | 空白区切り |
| `sub` | TEXT | NO | 本人の固定 | 同上 | 本人の確認の前は空文字 |
| `account_epoch` | TEXT | NO | 本人の確認の時点の世代の固定 | 同上 | 10進の文字列。確認の前は空文字 |
| `client_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `grant_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `expires_at` | INTEGER | NO | GCの判定 | 同上 | UNIXエポック秒 |
| `code_hash` | TEXT | YES | コードの照合 | 同上 | SHA-256のみ。生の値は保存しない |
| `code_expires_at` | INTEGER | NO | コードの期限（60秒） | 同上 | UNIXエポック秒 |
| `consumed_at` | INTEGER | NO | 一回限りの消費と、再利用の検出 | 同上 | UNIXエポック秒。未消費は0 |
| `target_client_id` | TEXT | YES | 接続先が連携先のMCPのとき、その連携先の固定 | 同上。連携先の削除で消える | `auth_oidc_clients.client_id`（ON DELETE CASCADE）。このシステムのMCPならNULL |
| `target_client_epoch` | INTEGER | YES | 承認の時点の連携先の世代の固定（停止・再開で古い要求を戻さない） | 同上 | 承認の前はNULL |
| `target_grant_epoch` | INTEGER | YES | 承認の時点の、本人の連携先への利用許可の世代の固定 | 同上 | 承認の前はNULL。3つの列と `sub` の組み合わせの形は CHECK で決める |

### テーブル: `auth_agent_tokens`
AIエージェントのアクセストークン。不透明な乱数のハッシュだけを保存し、要求ごとに世代を確かめます。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `token_hash` | TEXT | NO | トークンの照合 | 発行から8時間（更新した後は1分） | SHA-256のみ。生の値は保存しない |
| `request_id` | TEXT | NO | コードの再利用の検出時の取り消し | 同上 | `auth_agent_requests.request_id` |
| `client_id` | TEXT | NO | 発行先のクライアント | 同上 | `auth_agent_clients.client_id` |
| `sub` | TEXT | NO | 本人の固定 | 同上 | `auth_federated_subjects.sub` |
| `resource` | TEXT | NO | 接続先の固定 | 同上 | 他のリソースでは使えない |
| `scope` | TEXT | NO | 権限の固定 | 同上 | 空白区切り |
| `account_epoch` | TEXT | NO | 失効の判定 | 同上 | 発行時の世代 |
| `client_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `grant_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `created_at` | INTEGER | NO | 発行の記録 | 同上 | UNIXエポック秒 |
| `expires_at` | INTEGER | NO | 期限の判定 | 同上 | UNIXエポック秒 |
| `target_client_id` | TEXT | YES | 接続先が連携先のMCPのとき、その連携先の固定 | 同上。連携先の削除で消える | `auth_oidc_clients.client_id`（ON DELETE CASCADE）。このシステムのMCPならNULL |
| `target_client_epoch` | INTEGER | YES | 発行の時点の連携先の世代の固定（照会のたびに比べる） | 同上 | 3つともNULLか、3つとも値を持つ（CHECK） |
| `target_grant_epoch` | INTEGER | YES | 発行の時点の、本人の連携先への利用許可の世代の固定 | 同上 | 同上 |

### テーブル: `auth_agent_refresh_tokens`
AIエージェントの更新トークン。不透明な乱数のハッシュだけを保存します。本人・権限・接続先・世代は `auth_agent_requests` の行の値を使い、その行と一緒に消えます。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `token_hash` | TEXT | NO | トークンの照合 | 接続が終わるまで（最後の更新から30日、許可から最長90日） | SHA-256のみ。生の値は保存しない |
| `request_id` | TEXT | NO | 接続の識別 | 同上 | `auth_agent_requests.request_id`（ON DELETE CASCADE） |
| `created_at` | INTEGER | NO | 発行の記録と、最も古い接続の判定 | 同上 | UNIXエポック秒 |
| `consumed_at` | INTEGER | NO | 一回限りの消費と、使い回しの検出 | 同上 | UNIXエポック秒。未使用は0 |
| `grace_until` | INTEGER | NO | 送り直しを受け付ける終わりの時刻 | 同上 | UNIXエポック秒。使ってから1分。猶予なしと未使用は0 |

### Cookie: `admin_session`
- 管理者セッションの生トークン。`Path=/admin`、HttpOnly、`SameSite=Strict`、`AUTH_ORIGIN` がhttpsならSecure。
- 公開ページ（`/`、`/news`、`/api/news` 等）には送られず、照合もしません。

### Cookie: `oidc_flow`
- 共通認証の提供機能を登録した場合だけ、認可要求とブラウザを結びつけるために使います。生のトークンはCookieにだけ置き、DBにはSHA-256ハッシュを保存します。`Path=/admin`、HttpOnly、Secure、`SameSite=Strict`。5分で失効し、完了・中止で削除します。

### Cookie: `agent_flow`
- AIエージェントの接続を有効にした場合だけ、認可要求とブラウザを結びつけるために使います。生のトークンはCookieにだけ置き、DBにはSHA-256ハッシュを保存します。`Path=/admin`、HttpOnly、`SameSite=Strict`、`AUTH_ORIGIN` がhttpsならSecure。5分で失効し、完了・中止で削除します。

### DBの外のファイル（共通認証の提供機能）
- 署名秘密鍵（`OIDC_SIGNING_KEY_FILE`）とSDKの暗号化鍵（`OIDC_CRYPTO_KEY_FILE`）。所有者だけが読める権限でなければ起動しません。バックアップを含めて保護し、公開リポジトリに置かないでください。

### 管理者認証のデータの削除
- アカウント: システム管理者が管理画面から削除できます（自分自身と、有効なシステム管理者が0人になる場合を除く）。そのアカウントのパスキー・管理者セッション・登録トークンも削除します。
- パスキー: 本人がパスキーの管理から、システム管理者がアカウントの詳細から削除できます（最後の有効な1件を除く）。`make auth-recover` で全件と全管理者セッションを削除します（`-only <ID>` ならそのアカウントの分だけ）。アカウントと、他の機能のデータ（お知らせの記事等）は残ります。
- 管理者セッション・登録トークン: 期限切れ分をサーバー起動時と1時間ごとのGCで削除します。
- AIエージェントの接続: 期限切れの要求とトークンをGCで削除します。
- 共通認証: 期限切れの要求・秘密値と、保持期間を過ぎた墓標をGCで削除します。`auth-recover -reset-schema` は連携の表も削除します（連携先を登録し直す）。バックアップから戻したときは、公開の前に `oidc-revoke-all -yes` で全連携先のログインを失効させてください。
- テーブルごと削除する場合は、サーバー停止後にDBのバックアップを取ったうえで、利用者自身が実施します。WAL・バックアップに残った過去のデータは、この削除の対象外です。

---

## 5. お知らせ機能のデータ（`make add-news` で有効化した場合のみ）

お知らせ機能を有効化すると、起動時に `features/news/migration.sql` で以下のテーブルを作成します（既存のデータは削除しません）。登録を無効化してもテーブルとデータは残ります。ログインには、4節の管理者認証を使います。設計の詳細は `docs/plans/cms-plan.md` を参照してください。

記事は匿名の所有者（`owners`）に紐づけません。Coreのセッション破棄や30日放置のGCでは削除されず、システム管理者が削除するまで保持します。

### テーブル: `news_posts`
公開するお知らせ。公開中の記事は `/news` と `/api/news` で誰でも閲覧できます。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 記事の識別 | システム管理者が削除するまで | 削除後もIDを再利用しない |
| `title` | TEXT | NO | 記事のタイトル | 同上 | 200字以内 |
| `body` | TEXT | NO | 記事の本文 | 同上 | プレーンテキスト（行の中のリンクの記法だけを読む）、5万字以内。個人情報を書かない運用とする |
| `status` | TEXT | NO | 公開・下書きの区別 | 同上 | `draft` / `published` |
| `published_at` | INTEGER | YES | 公開日時の表示・並び順・予約公開の判定 | 同上 | 管理画面で指定するか、初回公開時に設定。再公開では維持。未来の日時なら、その日時まで公開側に出さない |
| `created_at` | INTEGER | NO | 作成時刻の記録 | 同上 | UNIXエポック秒 |
| `updated_at` | INTEGER | NO | 更新時刻の表示・管理画面の並び順 | 同上 | UNIXエポック秒 |
| `cover_file` | TEXT | YES | 代表画像のファイル名 | 同上 | 画像機能が無い構成でも保存できるよう、外部キーは付けない。12節 |
| `category_id` | INTEGER | YES | 記事のカテゴリ（1記事に1つ） | 同上 | `news_categories(id)` への外部キー。カテゴリを消すとNULLに戻る |

### テーブル: `news_categories`
お知らせのカテゴリ。カタログの分類とは共有しません。公開中の記事を持つカテゴリの名前は、`/news` の絞り込みと記事の詳細に出ます。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | カテゴリの識別・絞り込みのURL（`/news?category=`） | 管理画面で削除するまで | 削除後もIDを再利用しない |
| `name` | TEXT | NO | カテゴリの名前の表示 | 同上 | 1〜50字、改行なし、重複なし。個人情報を書かない運用とする |
| `created_at` | INTEGER | NO | 作成時刻の記録 | 同上 | UNIXエポック秒 |

### テーブル: `news_line_broadcasts`
LINEでの一斉配信の送った記録（記事ごとに1行。`LINE_CHANNEL_ID` を設定したサイトだけで書く）。二重送信を防ぎ、1記事に1回だけ送るために使います。個人の情報は入りません。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `post_id` | INTEGER | NO | どの記事の記録か | 記事を削除するまで | `news_posts(id)` への外部キー。記事を消すと一緒に消える |
| `retry_key` | TEXT | NO | LINE の再送の鍵（`X-Line-Retry-Key`） | 同上 | サーバーが作る UUID |
| `message` | TEXT | NO | 送る文面（送り直しで同じ文面を送るため） | 同上 | サイトの名前・公開済みの題名・記事の URL だけ |
| `key_first_sent_at` | INTEGER | YES | 今の鍵で送り直せる期限（23時間）の起点 | 同上 | UNIXエポック秒 |
| `in_flight` | INTEGER | NO | 結果をまだ書いていない要求の数 | 同上 | 残っていれば、受け付けたかもしれないとして扱う |
| `uncertain` | INTEGER | NO | 受け付けたかもしれない要求があったか | 同上 | 0か1 |
| `created_at` | INTEGER | NO | 記録を作った時刻 | 同上 | UNIXエポック秒 |
| `sent_at` | INTEGER | YES | 送信済みの時刻の表示と、二度送らないため | 同上 | UNIXエポック秒 |

### お知らせ機能のデータの削除
- 記事: 管理画面から削除すると、稼働DBから物理削除します（`secure_delete` 有効）。LINEでの一斉配信の送った記録も一緒に消えます。LINE で送った文面は、LINE の側と友だちのトークに残ります。
- カテゴリ: 管理画面から削除すると物理削除し、使っていた記事はカテゴリなしになります（記事は消しません）。
- テーブルごと削除する場合は、サーバー停止後にDBのバックアップを取ったうえで、利用者自身が実施します。WAL・バックアップに残った過去のデータは、この削除の対象外です。

---

## 6. カタログ機能のデータ（`make add-catalog` で有効化した場合のみ）

`features/catalog/migration.sql` の4表。管理者認証と組み合わせ、システム管理者・サイト管理者が編集できます。サイト全体の共有内容で、作者IDは保存せず、CoreのセッションGC・アカウント削除・機能無効化では消しません。個人情報は入力しない運用とし、項目・カテゴリ・タグを明示削除するまで保持します。

### テーブル: `catalog_items`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 項目の識別 | 明示削除まで | AUTOINCREMENT、再利用しない |
| `title` | TEXT | NO | 公開タイトル | 同上 | 1〜200字、改行・制御文字不可 |
| `body` | TEXT | NO | 公開本文 | 同上 | 5万字以内、プレーンテキスト（行の中のリンクの記法だけを読む） |
| `status` | TEXT | NO | 下書き・公開の区別 | 同上 | draft / published |
| `category_id` | INTEGER | YES | 単一分類 | 同上 | カテゴリ削除時はNULL |
| `created_at` | INTEGER | NO | 作成日時 | 同上 | UNIX秒 |
| `updated_at` | INTEGER | NO | 更新表示・sitemapのlastmod | 同上 | UNIX秒。分類名・関連変更も反映 |
| `cover_file` | TEXT | YES | 代表画像のファイル名 | 同上 | 画像機能が無い構成でも保存できるよう、外部キーは付けない。12節 |
| `publish_at` | INTEGER | YES | 予約公開の開始日時 | 同上 | UNIX秒。NULLなら公開すればすぐ出る。非公開に戻すとNULLに戻す。公開ページには日付として出さない |

### テーブル: `catalog_categories`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 分類の識別 | 明示削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 単一分類の表示 | 同上 | 1〜50字、前後空白除去、同名不可。大小文字・全半角は区別 |

### テーブル: `catalog_tags`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | タグの識別 | 明示削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 複数分類の表示 | 同上 | 名前の条件はカテゴリと同じ |

### テーブル: `catalog_item_tags`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `item_id` | INTEGER | NO | 項目との関連 | 項目またはタグの削除まで | catalog_itemsへのCASCADE |
| `tag_id` | INTEGER | NO | タグとの関連 | 同上 | catalog_tagsへのCASCADE。item_idとの複合主キー |

公開側はCookieの照合・発行・削除をせず（物販が有効なときだけ、カートの点数のために読みます。3節の2）、検索語・閲覧履歴・IPをDBやログに保存しません。検索条件はURLとブラウザ履歴に残り得ます。htmxの履歴HTMLはlocalStorageに保存しません。検索はSQLiteのLIKE（ASCIIは大小文字を区別しない、全Unicodeの同一視はしない）を使用します。
公開項目に付く分類名も公開情報になります。下書き専用の分類は候補に出しません。
削除は稼働DBの物理削除まで。WALやバックアップに残ったデータは別途運用上の保持・削除方針を決めてください。画像・検索履歴・新規Cookieの保存はありません。

## 7. お問い合わせ機能のデータ（`make add-contact` で有効化した場合のみ）

`features/contact/migration.sql` の1表。公開のフォーム（`/contact`）から送られた内容を、システム管理者（`CONTACT_ROLES=admin,site_admin` ならサイト管理者も）が受信箱で読むために保存します。返信が必要な人だけが、お名前と返信先を任意で書きます。IPアドレス・User-Agent・Cookie・送信元のページは取得・保存しません。メールは送りません。

### テーブル: `contact_messages`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | お問い合わせの識別 | 下の「お問い合わせのデータの削除」の時期か、受信箱を開ける役割の人が削除するまで | AUTOINCREMENT |
| `name` | TEXT | NO | 返信のときの呼び方 | 同上 | 任意（空文字）。50字以内、改行・制御文字不可 |
| `reply_to` | TEXT | NO | 返信が必要な場合の連絡先 | 同上 | 任意（空文字）。200字以内。形式は検査しない（メール・電話等を本人が選ぶ） |
| `body` | TEXT | NO | お問い合わせへの対応 | 同上 | 必須。2,000字以内、URLは2つまで |
| `status` | TEXT | NO | 対応の状態 | 同上 | unread / active / done / spam |
| `note` | TEXT | NO | 対応の引き継ぎ（運営者のメモ） | 同上 | 任意（空文字）。2,000字以内。送った人の情報を含みうる。返信先以外の個人情報や配慮が必要な情報を書かないよう画面で案内する。書いた人と日時は記録しない |
| `kind` | TEXT | NO | お問い合わせの種別（選択式）による受信箱の絞り込みと対応 | 同上 | 選択肢の識別子（英小文字・数字・`-`）。無効（`CONTACT_KIND_OPTIONS` 未設定）か「選ばない」なら空文字。見出しと選択肢はサイトが `CONTACT_KIND_*` で決め、プライバシーポリシーには設定した見出しで載る。表示名は保存しない |
| `last_activity_at` | INTEGER | NO | 対応中の削除の時期の計算 | 同上 | UNIX秒。受付のときは `created_at` と同じ。対応中のもののメモの保存と、対応中への変更で進む |
| `created_at` | INTEGER | NO | 受付日時、保持期間と受付上限の計算 | 同上 | UNIX秒 |

### お問い合わせのデータの削除

- 未読・完了・スパムは、受付から `CONTACT_RETENTION_DAYS`（既定90日）を過ぎたら、起動時と1時間ごとの `Purge` で削除します。
- 対応中は、最後の更新から `CONTACT_RETENTION_DAYS` を過ぎたら削除します。受付から `CONTACT_ACTIVE_MAX_DAYS`（既定365日）を超えて残しません。
- システム管理者（`CONTACT_ROLES=admin,site_admin` ならサイト管理者も）は受信箱で1件ずつ、またはスパムの印を付けたものをまとめて削除できます。メモも一緒に消えます。
- 削除は稼働DBの物理削除まで。削除前のバックアップの複製には、その複製の保持期間のあいだ残ります。プライバシーポリシーには、保持期間とバックアップの保持期間を合わせて書いてください。
- スパム対策のフォームの値（署名の鍵・使用済みの記録）はメモリにだけあり、保存しません。判定の結果は固定の分類だけをログに出し、入力の中身は出しません。

## 8. 固定ページのデータ（`make add-pages` で有効化した場合のみ）

`features/pages/migration.sql` の2表。管理画面で作る公開の文章（会社概要・採用情報等）です。個人情報は入れない運用とし（画面で案内）、作者のアカウントは保存しません。CoreのセッションGC・アカウント削除・機能無効化では消えず、明示削除まで保持します。

### テーブル: `pages`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | ページの識別 | 明示削除まで | AUTOINCREMENT |
| `slug` | TEXT | NO | 公開するURL（`/{slug}`） | 同上 | 英小文字・数字・ハイフンで2〜40字。UNIQUE。予約語と登録済みの経路は不可 |
| `title` | TEXT | NO | ページの見出し | 同上 | 1〜200字、改行・制御文字不可 |
| `body` | TEXT | NO | 公開する本文 | 同上 | 5万字以内。書き方を絞ったMarkdown（docs/richtext.md）。HTMLは書けない |
| `status` | TEXT | NO | 下書き・公開の区別 | 同上 | draft / published |
| `nav_order` | INTEGER | YES | 公開ナビに出す順 | 同上 | 0〜999。NULLならナビに出さない |
| `created_at` | INTEGER | NO | 作成日時 | 同上 | UNIX秒 |
| `updated_at` | INTEGER | NO | 更新表示・sitemapのlastmod | 同上 | UNIX秒。プレビューでは変えない |
| `publish_at` | INTEGER | YES | 予約公開の開始日時 | 同上 | UNIX秒。NULLなら公開すればすぐ出る。非公開に戻すとNULLに戻す。公開ページには日付として出さない |

公開ページはCookieの照合・発行をせず（物販が有効なときだけ、カートの点数のために読みます。3節の2）、閲覧の記録を保存しません。削除は稼働DBの物理削除まで。バックアップの複製には、その保持期間のあいだ残ります。

### テーブル: `page_link_previews`
本文の `リンク: ` の行のリンク先から取った、プレビューの題名・説明・画像。ページごとに持ちます。リンク先の公開の情報ですが、題名・説明・画像に人の名前や顔が含まれることがあります。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `page_id` | INTEGER | NO | どのページの行か | ページの本文にそのURLの行がある間。本文から行を消す保存か、ページの削除（外部キーのCASCADE）で消える | `pages.id` への外部キー。主キーは `(page_id, url)` |
| `url` | TEXT | NO | 取りに行く先と、描くリンクの行き先 | 同上 | 本文に書いたままのURL。クエリを含む。ログには出さない |
| `status` | TEXT | NO | 取れたかの表示 | 同上 | pending / ok / failed |
| `requested` | INTEGER | NO | 管理者が取得を頼んだかの印 | 同上 | 0 / 1。1の行だけを裏の処理が取りに行く |
| `requested_at` | INTEGER | YES | 頼んだ順に取るため | 同上 | UNIX秒。頼んでいなければNULL |
| `reason` | TEXT | NO | 取れなかった理由の表示 | 同上 | 固定の分類（blocked / timeout / http / format / size）か空。相手の応答は保存しない |
| `title` | TEXT | NO | プレビューの題名 | 同上 | 100字まで。制御文字を除く。切ったときは末尾を「…」にする |
| `description` | TEXT | NO | プレビューの説明 | 同上 | 200字まで。切ったときは末尾を「…」にする |
| `image` | TEXT | NO | プレビューの画像 | 同上 | メディアの画像のファイル名か空。画像の本体はメディアの表 |
| `fetched_at` | INTEGER | YES | 取った日時の表示 | 同上 | UNIX秒 |
| `token` | TEXT | NO | 古い取得の結果で上書きしないための照合 | 同上 | 128ビットの乱数。作る・書き換える・頼み直すたびに替える |

取ったOGPの画像は、メディアの画像として保存します（メディアの節）。取り直しで別の画像になったとき、ページを消したとき、照合で結果を捨てたとき、停止で反映できなかったときは、前の画像が**どこからも使われない普通の画像**として残ります。自動では消さないので、要らなければメディアの画面で消してください。

---

## 9. 共通認証の利用側のデータ（`make add-federatedauth` で有効化した場合のみ）

`features/federatedauth` を有効化すると、`features/federatedauth/migration.sql` で以下のテーブルを作成します。ログインは別のシステムの認証基盤で行い、氏名・メールアドレス・パスキーは保存しません。識別子は認証基盤が発行する仮名で、他の連携先と共通です。

この節の要約は `PrivacyNotices`（`features/federatedauth/federatedauth.go`）でログイン後の画面（`/admin/data-notice`）に載ります。公開のプライバシーポリシーには載せません。

### テーブル: `federated_accounts`
認証基盤の識別子と、このシステムのIDとロールの対応。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | このシステムの利用者の識別 | 運用者が削除するまで | 連番。再利用しない。ログにはこの番号だけを記録する |
| `issuer` | TEXT | NO | 認証基盤の識別 | 同上 | HTTPSのオリジン |
| `sub` | TEXT | NO | 認証基盤の利用者の識別 | 同上 | 認証基盤が発行した仮名。ログに記録しない |
| `role` | TEXT | NO | このシステムの権限の判定 | 同上 | 初回は `site_admin`。`admin` はコマンドで指定する。認証基盤のロールはコピーしない |
| `disabled_at` | INTEGER | YES | このシステムでの停止 | 同上 | UNIXエポック秒 |
| `created_at` | INTEGER | NO | 作成日時の記録 | 同上 | UNIXエポック秒 |

### テーブル: `federated_sessions`
ログイン状態。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `token_hash` | TEXT | NO | セッションの照合 | 無操作2時間または本人確認から12時間。ログアウト・無効の確認・利用者の停止と削除でも削除 | 生トークンはCookie `federated_session` にのみ保持し、SHA-256ハッシュのみ保存 |
| `account_id` | INTEGER | NO | ログイン中の利用者 | 同上 | `federated_accounts.id` |
| `account_epoch` | TEXT | NO | 認証基盤への照会 | 同上 | ログイン時の値に固定し、更新しない |
| `client_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `grant_epoch` | TEXT | NO | 同上 | 同上 | 同上 |
| `auth_time` | INTEGER | NO | 本人確認の時刻 | 同上 | UNIXエポック秒 |
| `created_at` | INTEGER | NO | 発行時刻の記録 | 同上 | UNIXエポック秒 |
| `last_seen_at` | INTEGER | NO | 無操作による失効の判定 | 同上 | UNIXエポック秒 |
| `expires_at` | INTEGER | NO | 絶対期限による失効の判定 | 同上 | UNIXエポック秒 |

### Cookie: `federated_session`・`sso_attempt`
- `federated_session`: セッションの生トークン。`Path=/admin`、HttpOnly、Secure、`SameSite=Lax`（認証基盤から戻る別サイトの遷移で必要）。状態を変えるPOSTは同一オリジンの確認とCSRFトークンで守ります。
- `sso_attempt`: 進行中のログインとブラウザの結びつけ。`Path=/admin/sso`、HttpOnly、Secure、`SameSite=Lax`。5分で失効し、完了・失敗で削除します。

### メモリとDBの外のファイル
- 進行中のログイン（`state`・`nonce` のハッシュ、PKCEの検証値、戻り先、認可要求のURL）はサーバーのメモリだけに置き、5分で失効します。再起動で失います。複数のインスタンスでは共有しません（初版の対象外）。
- クライアント秘密値（`OIDC_CLIENT_SECRET_FILE`）。所有者だけが読める権限でなければ起動しません。

### 外部通信
利用側は、固定したHTTPSのURL（認証基盤の `/oidc/token`・`/oidc/keys`・`/oidc/check`、MCPを有効にした場合は `/oidc/agent-check`）にだけ通信します。保護された要求のたびに照会するため、認証基盤が止まると保護された機能は503になります。MCPの要求のたびの照会（`/oidc/agent-check`）では、利用側の資格情報（Basic認証）と、AIのクライアントが送ったトークン・MCPのURLを送ります。利用側は新しく何も保存しません。

---

## 10. MCPのデータ（`make add-mcp` で有効化した場合のみ）

AIエージェントの接続の認可とトークンは4節の `auth_agent_*` に保存します。書き込みの引数と内容は保存しません。確認の鍵と使用済みの番号はメモリだけに持ち、再起動で消えます。

### テーブル: `mcp_feature_settings`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `feature` | TEXT | NO | 機能の識別 | 明示削除まで | 同梱機能や自作機能の名前。単位に分ける機能は `機能の名前.単位の名前`（例: 業務記録の `records.daily_report`）。使わなくなった名前の行（前の版の `records`）は残るが、読まない |
| `enabled` | INTEGER | NO | MCPの有効・無効 | 同上 | 行が無ければ無効 |
| `generation` | INTEGER | NO | 確認の途中の設定変更の検出 | 同上 | 変更のたびに進む |
| `updated_at` | INTEGER | NO | 変更の記録 | 同上 | UNIXエポック秒 |

---

## 11. 社内文書のデータ（`make add-documents` で有効化した場合のみ）

`features/documents/migration.sql` の表です。認証の表とは外部キーでつなぎません。アカウントの削除では消えず、IDのまま残します。既読は従業員の行動の記録に当たるので、ログイン後の画面（`/admin/data-notice`）で本人に知らせます。公開のプライバシーポリシーには載せません。呼び名は、共有先と承認者を選ぶ画面で、ログインしている全員に見えます。本文に個人情報を書くかは組織の運用によります。MCPで文書の機能を有効にすると、接続を許可された人が読み取った本文、タイトル、呼び名が、その人の使うAIのサービスへ送られます。保存項目は増えません。

### テーブル: `document_folders`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | フォルダの識別 | 削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 棚の名前 | 同上 | 50字以内・重複不可。全員に見える |
| `created_by` | INTEGER | NO | 変更できる人の判定 | 同上 | アカウントID |
| `created_at` | INTEGER | NO | 作成時刻 | 同上 | UNIXエポック秒 |

### テーブル: `documents`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 文書の識別 | 所有者が削除するまで | AUTOINCREMENT |
| `owner_account_id` | INTEGER | NO | 編集できる人の判定 | 同上 | アカウントID |
| `folder_id` | INTEGER | YES | 整理 | 同上 | |
| `audience` | TEXT | NO | 読める範囲 | 同上 | `private`・`everyone`・`selected` |
| `current_version_id` | INTEGER | YES | 共有先に見せる版 | 同上 | 公開の前は NULL |
| `created_at` | INTEGER | NO | 作成時刻 | 同上 | UNIXエポック秒 |
| `updated_at` | INTEGER | NO | 並び順 | 同上 | UNIXエポック秒 |

### テーブル: `document_versions`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 版の識別 | 文書の削除まで | AUTOINCREMENT |
| `document_id` | INTEGER | NO | 文書への紐付け | 同上 | 外部キー（ON DELETE CASCADE） |
| `number` | INTEGER | NO | 版の番号 | 同上 | 差し戻しや取り下げがあると飛ぶ |
| `title` | TEXT | NO | タイトル | 同上 | 200字以内。ログに記録しない |
| `body` | TEXT | NO | 本文 | 同上 | 5万字以内。ログに記録しない |
| `state` | TEXT | NO | 版の状態 | 同上 | `draft`・`pending`・`rejected`・`withdrawn`・`published` |
| `created_at` | INTEGER | NO | 作成時刻 | 同上 | UNIXエポック秒 |
| `requested_at` | INTEGER | YES | 依頼の時刻 | 同上 | UNIXエポック秒 |
| `published_at` | INTEGER | YES | 公開の時刻 | 同上 | UNIXエポック秒 |

### テーブル: `document_shares`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `document_id` | INTEGER | NO | 文書への紐付け | 外すか文書の削除まで | 外部キー（ON DELETE CASCADE） |
| `account_id` | INTEGER | NO | 指定の共有先 | 同上 | アカウントID |

### テーブル: `document_approvers`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `version_id` | INTEGER | NO | 版への紐付け | 文書の削除まで | 外部キー（ON DELETE CASCADE） |
| `account_id` | INTEGER | NO | 承認者 | 同上 | アカウントID |
| `decision` | TEXT | YES | 判断 | 同上 | `approved`・`rejected`。未判断は NULL |
| `reason` | TEXT | NO | 差し戻しの理由 | 同上 | 200字以内。ログに記録しない |
| `decided_at` | INTEGER | YES | 判断の時刻 | 同上 | UNIXエポック秒 |

### テーブル: `document_reads`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `version_id` | INTEGER | NO | 版への紐付け | 文書の削除まで | 外部キー（ON DELETE CASCADE） |
| `account_id` | INTEGER | NO | 開いた人 | 同上 | アカウントID。所有者だけが見られる |
| `first_read_at` | INTEGER | NO | 最初に開いた時刻 | 同上 | UNIXエポック秒 |

### テーブル: `document_transfers`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 記録の識別 | 3年 | `Purge` で削除 |
| `from_account_id` | INTEGER | NO | 元の所有者 | 同上 | アカウントID |
| `to_account_id` | INTEGER | NO | 新しい所有者 | 同上 | アカウントID |
| `by_account_id` | INTEGER | NO | 操作した人 | 同上 | アカウントID |
| `count` | INTEGER | NO | 移した件数 | 同上 | タイトルは残さない |
| `transferred_at` | INTEGER | NO | 操作の時刻 | 同上 | UNIXエポック秒 |

## 12. 画像のデータ（`make add-media` で有効化した場合のみ）

`features/media/migration.sql` の3表。運営者が公開のために登録する画像です。閲覧者の情報は保存しません。登録した人のIDと元のファイル名は保存せず、撮影位置等のEXIFは再エンコードで落とします。画像には人の顔や名札が写り得るため、公開の前に運営者が確かめます。削除は稼働DBの物理削除までで、バックアップに残った複製は、その保持期間のあいだ残ります。

### テーブル: `media_items`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | TEXT | NO | 画像の識別。公開のURLに使う | 明示削除まで | 32文字の乱数 |
| `format` | TEXT | NO | 配信の形式 | 同上 | jpg / png |
| `width` | INTEGER | NO | 描画の幅 | 同上 | 画素 |
| `height` | INTEGER | NO | 描画の高さ | 同上 | 画素 |
| `bytes` | INTEGER | NO | 全体の容量の上限の確認 | 同上 | 保存した本体のバイト数 |
| `alt` | TEXT | NO | 画像の説明（代替テキスト） | 同上 | 1〜200字、改行不可 |
| `created_at` | INTEGER | NO | 一覧の並び順 | 同上 | UNIX秒 |

### テーブル: `media_blobs`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | TEXT | NO | 画像との対応 | 画像の削除まで | 外部キー（ON DELETE CASCADE） |
| `data` | BLOB | NO | 縮小・再エンコードした画像の本体 | 同上 | 元のファイルは保存しない |

### テーブル: `media_refs`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `media_id` | TEXT | NO | 使われている画像 | 記事が使っている間 | 外部キー（ON DELETE RESTRICT）。使用中は消せない |
| `owner` | TEXT | NO | 記事の機能の名前 | 同上 | pages / news / catalog |
| `ref_key` | TEXT | NO | 記事の識別 | 同上 | 記事のID |

---

---

## 13. アクセス解析のデータ（`make add-analytics` で有効化した場合のみ）

サーバーには何も保存しません。公開ページの案内で同意した閲覧者についてだけ、ブラウザからGoogleへ情報が送られます。同意しなければ、Googleのスクリプトを読み込みません。要約は `PrivacyNotices`（`features/analytics/analytics.go`）で公開のプライバシーポリシーの画面に載ります。

### ブラウザの保存項目: `mwk-analytics-consent`（localStorage）

| 値 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|
| `granted`・`denied` | 同じ案内を繰り返さない | 消すまで | サーバーへは送らない。ブラウザが消すこともある |

### Google Analyticsへ送られる情報

見たページのURL、参照元、利用環境、Cookie（`_ga` で始まるもの）の識別子です。Cookieは `cookie_domain: none` で設定し（ドメインを指定しない）、取り消すと、このサイトが発行した分を消します。Googleシグナルと広告のパーソナライズは無効にします。送り先での保持期間は、運営者のGoogle Analyticsの設定によります。

### 外部通信

同意した閲覧者のブラウザから `www.googletagmanager.com` と `*.google-analytics.com` 等へ通信します。サーバーからの通信はありません。

---

## 14. 業務記録のデータ（`make add-records` で有効化した場合のみ）

業務記録は、アプリの開発者が Go のコードで書いた定義（`features/records/defs`）から、種類ごとに表を作ります。何を、何のために、いつまで預かるかは定義に書き、下の印の間は `make records-inventory` が定義から生成します。種類や項目を足す・変える時は、定義と、生成したこの節の差分で承認を取ります（`AGENTS.md` の承認境界2）。仕様は `docs/domain/records.md` にあります。

アカウントIDは認証の表と外部キーでつなぎません。アカウントの停止・削除で記録は消えず、IDのまま残ります。記録の値はログに記録しません。ログインして使う機能なので、公開のプライバシーポリシーには載せず、ログイン後の画面（`/admin/data-notice`）で種類ごとの目的と保持を知らせます。文字の項目には何でも書けるので、個人に結びつく内容を書く運用になる種類は、その旨を目的に書きます。

<!-- records:begin（この範囲は make records-inventory が定義から生成します。手で直さないでください） -->

### テーブル: `records_tables`

種類ごとの状態。名前は定義から来て、個人情報は入らない。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `table_name` | TEXT | NO | 種類の表の名前 | 機能を使う間 | `records_<種類>` |
| `state` | TEXT | NO | 使っているか、表を消したか | 同上 | `active`・`dropped` |

### テーブル: `records_steps`

その環境に当てた手順の記録。名前と型だけで、個人情報は入らない。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `table_name` | TEXT | NO | 種類の表の名前 | 機能を使う間 | 主キーは `version` と組 |
| `version` | INTEGER | NO | 手順の番号 | 同上 | 1から1ずつ |
| `step` | TEXT | NO | 手順の中身 | 同上 | 例: `add:work_date:date` |

### テーブル: `records_daily_report`

日報（`daily_report`）。目的: その日の業務の内容と、翌日の予定を共有するため。保持: 記録を消すまで。削除したアカウントの記録はシステム管理者がまとめて消す。読む人: ログインした全員が読む（`OwnerWriteAllRead`）。削除: 本人かシステム管理者が消す。削除したアカウントの記録はシステム管理者がまとめて消せる。MCPに出せる（`/admin/mcp` でこの種類を有効にすると、接続を許可された人が読んだ記録の内容が、その人の使うAIのサービスへ送られる）。移行で消した列の値は、日々のバックアップと移行の前の複製に、それぞれの保持の期間だけ残る。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 記録の識別 | 記録を消すまで | AUTOINCREMENT |
| `owner_account` | INTEGER | NO | 作った人 | 同上 | アカウントID。認証の表と外部キーでつながない |
| `revision` | INTEGER | NO | 同時の編集の照合 | 同上 | 保存のたびに1増える |
| `created_at` | INTEGER | NO | 作成時刻 | 同上 | UNIXエポック秒 |
| `updated_at` | INTEGER | NO | 更新時刻 | 同上 | UNIXエポック秒 |
| `f_work_date` | TEXT | YES | 日付 | 同上 | 日付（YYYY-MM-DD）。ログに記録しない |
| `f_body` | TEXT | YES | 内容 | 同上 | 複数行の文字。ログに記録しない |
| `f_next_plan` | TEXT | YES | 翌日の予定 | 同上 | 複数行の文字。ログに記録しない |

### テーブル: `records_equipment`

備品（`equipment`）。目的: 備品の所在と状態を共有するため。使っている人の呼び名を書くので、個人に結びつく。保持: 記録を消すまで。廃棄した備品の記録は、不要になったら消す。読む人: ログインした全員が読み書きする（`AllReadWrite`）。削除: ログインした全員が消せる。共有の台帳なので、作った人のアカウントを消しても残る。MCPに出せる（`/admin/mcp` でこの種類を有効にすると、接続を許可された人が読んだ記録の内容が、その人の使うAIのサービスへ送られる）。移行で消した列の値は、日々のバックアップと移行の前の複製に、それぞれの保持の期間だけ残る。

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 記録の識別 | 記録を消すまで | AUTOINCREMENT |
| `owner_account` | INTEGER | NO | 作った人 | 同上 | アカウントID。認証の表と外部キーでつながない |
| `revision` | INTEGER | NO | 同時の編集の照合 | 同上 | 保存のたびに1増える |
| `created_at` | INTEGER | NO | 作成時刻 | 同上 | UNIXエポック秒 |
| `updated_at` | INTEGER | NO | 更新時刻 | 同上 | UNIXエポック秒 |
| `f_item_name` | TEXT | YES | 品名 | 同上 | 1行の文字。ログに記録しない |
| `f_asset_number` | TEXT | YES | 管理番号 | 同上 | 1行の文字。ログに記録しない |
| `f_status` | TEXT | YES | 状態 | 同上 | 選択肢。ログに記録しない |
| `f_user_name` | TEXT | YES | 使っている人の呼び名 | 同上 | 1行の文字。ログに記録しない |
| `f_memo` | TEXT | YES | メモ | 同上 | 複数行の文字。ログに記録しない |

<!-- records:end -->

---

## 15. 備品の貸出のデータ（`make add-lending` で有効化した場合のみ）

`features/lending/migration.sql` の表です。認証の表とは外部キーでつなぎません。アカウントの停止・削除で貸出の記録は消えず、IDのまま残り、保持の期間で消えます。貸出の記録は、誰がいつ何を借りたかという従業員の行動の記録に当たるので、ログイン後の画面（`/admin/data-notice`）で本人に知らせます。公開のプライバシーポリシーには載せません。借りる人の呼び名と借りた備品は、本人と担当者（サイト管理者・システム管理者）に見え、ほかの人には備品が貸出中かどうかだけが見えます。MCPには出しません。値はログに記録しません。仕様は `docs/domain/lending.md` にあります。

取得しないもの: 氏名・連絡先の欄、伝票のメモ（自由な文に個人情報が入るのを避ける）、二重送信を防ぐ送信の印、返却・訂正・取消をした人（担当者は自分が借りる人の伝票を扱えない、という職務の分離で代える）、明細を足した日時、備品の作成日時。

### テーブル: `lending_items`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 備品の識別 | 削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 備品の名前 | 同上 | 100字以内。全員に見える |
| `asset_number` | TEXT | NO | 現物との照合 | 同上 | 50字以内・重複不可。全員に見える。伝票から指されている間は変えられない |
| `memo` | TEXT | NO | 保管場所などの補足 | 同上 | 500字以内、空でよい。全員に見える。個人の情報を書かない旨を入力欄に出す |
| `retired` | INTEGER | NO | 新しい貸出に使わない印 | 同上 | 0か1 |
| `revision` | INTEGER | NO | 同時の編集の検知 | 同上 | 保存のたびに1増える |
| `updated_at` | INTEGER | NO | 更新時刻 | 同上 | UNIXエポック秒 |

### テーブル: `lending_slips`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 伝票の識別 | 返却済みは閉じてから1年、取消は閉じてから30日（貸出中の間は消さない） | AUTOINCREMENT |
| `borrower_account` | INTEGER | NO | 借りる人の判定と表示 | 同上 | アカウントID。呼び名は本人と担当者に見える |
| `recorded_by` | INTEGER | NO | 記録した担当者の表示と、二重送信の案内の判定 | 同上 | アカウントID。呼び名は担当者にだけ見える |
| `due_date` | TEXT | NO | 返却の予定日 | 同上 | `YYYY-MM-DD`。担当者が貸出中の間に変えられる |
| `state` | TEXT | NO | 伝票の状態 | 同上 | `open`・`closed`・`canceled`。伝票の操作だけが書く |
| `revision` | INTEGER | NO | 伝票全体の変更の検知 | 同上 | 伝票か明細が変わるたびに1増える |
| `created_at` | INTEGER | NO | 貸し出した日時と、訂正の期限（24時間）の起点 | 同上 | UNIXエポック秒 |
| `closed_at` | INTEGER | YES | 閉じた日時（保持の起点） | 同上 | `open` のときだけ NULL |

### テーブル: `lending_lines`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 明細の識別 | 伝票と同じ | AUTOINCREMENT。画面には出さない |
| `slip_id` | INTEGER | NO | 伝票との対応 | 同上 | 伝票を消すと消える |
| `item_id` | INTEGER | NO | 貸した備品 | 同上 | 指されている備品の削除は拒む |
| `released_at` | INTEGER | YES | 返却か取消の日時 | 同上 | NULL は貸出中 |
| `release_kind` | TEXT | YES | 返却か取消（記録の誤り）か | 同上 | `returned`・`canceled`。`released_at` と同時に埋まる |

### 備品の貸出のデータの削除

- 返却済みの伝票（返却した備品が1つでもある）は閉じてから1年で、取り消した伝票（全部が記録の誤り）は閉じてから30日で、起動時と定期の処理が明細ごと消します。返していない伝票は消しません。
- 機能の登録を外すと、表は残り、この掃除も止まります。残った表を消す手順は [deploy.md](deploy.md) にあります。
- 消した伝票も、DBの複製（日々のバックアップ）には、その保持の期間だけ残ります。

## 16. 物販のデータ（`make add-shop` で有効化した場合のみ）

`features/shop/migration.sql` の表です。物販は作っている途中で、表は先に全部作り、画面と処理を作業ごとに足します（[plans/shop/tasks.md](plans/shop/tasks.md)）。仕様は `docs/domain/shop.md` にあります。日時は UNIXエポック秒です。値はログに記録しません。

取得しないもの: 届け先の氏名・住所・電話番号、メールアドレス（どの表にも列を作らず、要るときに Stripe から読んでプロセスの中だけに置く。メールは、送る直前にメールアドレスだけを読み、送信サービスへ渡した後に残さない。注文の詳細の画面には、開くたびに読んで出す。見られるのは `SHOP_ORDER_ROLES` の役割だけ）、届け先の都道府県（選んだ受け取り方の都道府県 `pref_code` だけを持つ）、照合のためのハッシュ、カード番号などの支払いの情報（Stripe の決済の画面だけが扱う）。

匿名の所有者（`owners`）に CASCADE で紐づけるのは、ブラウザ単位の一時データであるカートの行だけです。注文は所有者が消えても残り（`owner_id` は SET NULL）、保持の日数の設定（`SHOP_ORDER_RETENTION_DAYS`）で消します。設定しなければ自動では消えません。設定すると、終わった状態（発送済み・受け渡し済み・キャンセル）で要確認の印の無い注文を、最後の更新から日数を過ぎた後、起動の1時間後から1時間ごとに（起動の時は、対象の件数を記録に出すだけ）、明細・送り状番号・送信の行ごと消します（1回に500件まで。残りは次の回）。消した注文も、消す前に作った `backup` の複製には残るので、複製の保持期間は別に決めます（3節の4）。

外部通信: Stripe（決済の画面の作成と終了、支払いの状態と届け先の読み取り）と、メールを送る設定のときだけ、選んだ送信サービス（Cloudflare Email Service・SendGrid・Gmail のどれか1つ）。送信サービスへ渡すのは、お客さんのメールアドレス、差出人のアドレス、件名（サイト名と注文番号）、本文（注文番号、支払いの日と額、商品名と数量、受け取り方、引渡時期、販売業者の表示）です。届け先の氏名・住所・電話番号は渡しません。渡した後の保持は、送信サービスの決まりに従います。Gmail では、送ったメールの写しが、差出人のアカウントの「送信済みメール」に、運営者が消すまで残ります。

Stripe Link: 既定では、決済の画面に出しません（`SHOP_STRIPE_LINK=off`）。有効にしたときも、Link に登録された情報（メールアドレス、カード、届け先）は Stripe（Link）が持ち、サイトは持ちません。説明と手順は [deploy.md](deploy.md) の「物販を使う場合」にあります。

公開のプライバシーポリシー（`/privacy`）には、カートの Cookie と中身、注文の記録と保持、Stripe と送信サービスへ渡す情報を、設定のとおりに載せます（`features/shop/privacy.go`）。この節を変えたら、合わせて直します。

### テーブル: `shop_classes`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 送料区分の識別 | 削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 区分の名前（例: 通常、長尺） | 同上 | 重複不可。運営者が付ける |
| `per_box` | INTEGER | YES | 1回の送料で送れる数 | 同上 | 1以上。NULL は数量によらず1箱 |
| `is_default` | INTEGER | NO | 既定の区分の印 | 同上 | 0か1。1の行は1つだけ |

### テーブル: `shop_item_terms`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `item_id` | INTEGER | NO | カタログの項目との対応 | 項目の削除まで | `catalog_items.id` への外部キー（CASCADE） |
| `price_yen` | INTEGER | YES | 税込の売値 | 同上 | 1〜9,999,999。NULL は売らない |
| `class_id` | INTEGER | YES | 送料区分 | 同上 | NULL は既定の区分。区分を消すと NULL |
| `made_to_order` | INTEGER | NO | 受注生産の印 | 同上 | 0か1 |
| `lead_time` | TEXT | NO | 発送までの目安 | 同上 | 200字以内。受注生産なら空にできない |
| `max_quantity` | INTEGER | YES | 1回の注文の上限 | 同上 | 1〜10。NULL は3（2026-12-20 に依頼者が採った。Q-44） |
| `on_hand` | INTEGER | YES | 在庫数（在庫の管理） | 同上 | 0〜9999。NULL は在庫を数えない。受注生産なら NULL だけ（2026-12-24 に依頼者が採った。Q-99） |
| `when_out` | TEXT | NO | 在庫がなくなったときの扱い（在庫の管理） | 同上 | 空（売り切れにする。既定）・`make`（作って送る）・`order`（取り寄せて送る）。空でなければ、在庫数と発送までの目安が要る（2026-12-24 に依頼者が採った。Q-102） |

### テーブル: `shop_cart_lines`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `owner_id` | TEXT | NO | カートの持ち主（匿名の所有者） | 所有者の削除まで | `owners.id` への外部キー（CASCADE）。注文が支払い済みになると、そのカートから注文した分を減らす |
| `item_id` | INTEGER | NO | 入れた商品 | 同上 | 参照の制約なし。項目が消えても行は残し「取り扱いを終えた商品」と出す |
| `quantity` | INTEGER | NO | 数量 | 同上 | 1〜10。項目ごとの上限（`shop_item_terms.max_quantity`）は処理で守る |
| `seen_price_yen` | INTEGER | NO | 最後にカートで見た価格（価格が変わったことを示す） | 同上 | 決済の額には使わない |
| `added_at` | INTEGER | NO | 入れた時刻（並び） | 同上 | |
| `updated_at` | INTEGER | NO | 更新時刻 | 同上 | |

### テーブル: `shop_methods`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 受け取り方の識別 | 削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 受け取り方の名前（例: 宅配便、手渡し） | 同上 | 重複不可 |
| `description` | TEXT | NO | お客さんに見せる説明（例: 手渡しの会場と日時） | 同上 | 住所が要らない受け取り方では必須。個人の情報を書かない |
| `needs_address` | INTEGER | NO | 住所が要るか | 同上 | 0か1 |
| `counting` | TEXT | YES | 送料の数え方 | 同上 | `per_class`・`max_class`・`per_item`。住所が要るときだけ |
| `free_from_yen` | INTEGER | YES | 送料が無料になる商品の合計 | 同上 | 0以上。NULL は無料にしない |
| `flat_yen` | INTEGER | YES | 住所が要らない受け取り方の定額 | 同上 | 0以上。住所が要らないときだけ |
| `sort` | INTEGER | NO | 並び順 | 同上 | |

### テーブル: `shop_zones`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 地域の識別 | 削除まで | AUTOINCREMENT |
| `name` | TEXT | NO | 地域の名前（例: 関東） | 同上 | 重複不可 |
| `sort` | INTEGER | NO | 並び順 | 同上 | |

### テーブル: `shop_zone_prefectures`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `pref_code` | INTEGER | NO | 都道府県 | 地域の削除まで | 1〜47（JIS の都道府県コード）。1つの県は1つの地域だけ |
| `zone_id` | INTEGER | NO | 割り当てた地域 | 同上 | `shop_zones.id` への外部キー（CASCADE） |

### テーブル: `shop_rates`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `method_id` | INTEGER | NO | 受け取り方 | 削除まで | 外部キー（CASCADE） |
| `zone_id` | INTEGER | NO | 地域 | 同上 | 外部キー（CASCADE） |
| `class_id` | INTEGER | NO | 送料区分 | 同上 | 外部キー（CASCADE） |
| `yen` | INTEGER | NO | 送料の額 | 同上 | 0〜9,999,999。行が無い組み合わせは送れない |

### テーブル: `shop_orders`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 注文の識別 | 終わった状態の注文は、最後の更新から保持の日数（設定。空なら自動では消さない）。決済待ちは決済の期限で消す | AUTOINCREMENT |
| `number` | TEXT | NO | お客さんと運営者が注文を指す番号 | 同上 | 重複不可。推測しにくい8文字と接頭辞 |
| `owner_id` | TEXT | YES | 完了の案内と決済の始め直しのための、注文を始めた匿名の所有者 | 決済待ちの間と、支払いから1日 | `owners.id` への外部キー（SET NULL）。所有者ごとに決済待ちは1つ |
| `status` | TEXT | NO | 注文の状態 | 注文と同じ | `pending`・`paid`・`making`・`shipped`・`handed_over`・`cancelled` |
| `needs_review` | INTEGER | NO | 発送の前に運営者が確かめる印 | 同上 | 0か1 |
| `method_name` | TEXT | NO | 受け取り方の名前の写し | 同上 | |
| `method_description` | TEXT | NO | 受け取り方の説明の写し | 同上 | |
| `needs_address` | INTEGER | NO | 住所が要る受け取り方だったか | 同上 | 0か1 |
| `zone_name` | TEXT | NO | 地域の名前の写し | 同上 | |
| `pref_code` | INTEGER | YES | 送料を決めた都道府県。完了の案内（決済を始めたブラウザ、支払いから1日の内）と注文の管理に出す | 同上 | 都道府県コード。届け先の都道府県とは別 |
| `items_total_yen` | INTEGER | NO | 商品の合計 | 同上 | |
| `shipping_yen` | INTEGER | NO | 送料 | 同上 | |
| `total_yen` | INTEGER | NO | 合計 | 同上 | 商品の合計と送料の和 |
| `stripe_session_id` | TEXT | NO | Stripe の決済の画面の識別子（届け先を Stripe から読む） | 同上 | 重複不可。運営者はこれで Stripe の届け先を引ける。`backup` の複製にも残る |
| `stripe_payment_intent_id` | TEXT | YES | Stripe の支払いの識別子 | 同上 | 同上 |
| `stripe_expires_at` | INTEGER | NO | 決済の画面の期限 | 同上 | |
| `carrier` | TEXT | NO | 運送会社の名前 | 同上 | 空は未入力 |
| `consent` | INTEGER | NO | 注文に関するメールを受け取ることへの同意 | 同上 | 0か1 |
| `consent_at` | INTEGER | YES | 同意した時刻 | 同上 | |
| `created_at` | INTEGER | NO | 注文を作った時刻 | 同上 | |
| `paid_at` | INTEGER | YES | 支払われた時刻 | 同上 | |
| `shipped_at` | INTEGER | YES | 発送済みにした時刻（送り状番号の照らし合わせの範囲） | 同上 | 発送済みから戻すと NULL |
| `updated_at` | INTEGER | NO | 最後に更新した時刻（保持の起点） | 同上 | |

### テーブル: `shop_order_lines`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `order_id` | INTEGER | NO | 注文との対応 | 注文と同じ | 外部キー（CASCADE） |
| `line_no` | INTEGER | NO | 行の番号 | 同上 | |
| `item_id` | INTEGER | YES | 注文の時の項目 | 同上 | 参照の制約なし。項目が消えても行は残す |
| `name` | TEXT | NO | 商品名の写し | 同上 | |
| `unit_price_yen` | INTEGER | NO | 単価の写し | 同上 | |
| `quantity` | INTEGER | NO | 数量 | 同上 | 1〜10。項目ごとの上限（`shop_item_terms.max_quantity`）は処理で守る |
| `made_to_order` | INTEGER | NO | 受注生産の印の写し | 同上 | 0か1 |
| `lead_time` | TEXT | NO | 発送までの目安の写し | 同上 | 在庫品は、設定の在庫品の目安（`SHOP_STOCK_LEAD_TIME`）の写し |
| `stock_taken` | INTEGER | NO | 発送か受け渡しの時に、在庫数から減らした数（取り消した時に戻すため） | 同上 | 0〜数量。既定は0（2026-12-24 に依頼者が採った。Q-99） |
| `after_order` | TEXT | NO | ご注文後に用意すると約束した行の、用意のしかた（後で商品の設定が変わっても、約束した内容を残すため） | 同上 | 空（在庫品か受注生産。既定）・`make`・`order`（2026-12-24 に依頼者が採った。Q-104） |

### テーブル: `shop_parcels`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `order_id` | INTEGER | NO | 注文との対応 | 注文と同じ | 外部キー（CASCADE） |
| `tracking_no` | TEXT | NO | 送り状番号 | 同上 | 1〜40字。同じ注文に同じ番号は1つ |

### テーブル: `shop_mails`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `id` | INTEGER | NO | 送信の識別 | 注文と同じ | AUTOINCREMENT |
| `order_id` | INTEGER | NO | 注文との対応 | 同上 | 外部キー（CASCADE）。宛先は持たず、送る時に Stripe から読む |
| `kind` | TEXT | NO | メールの種類 | 同上 | `acceptance`（承諾等の通知）・`shipment`（出荷の知らせ）。注文と種類ごとに1行 |
| `status` | TEXT | NO | 送信の状態 | 同上 | `waiting`・`sent`・`failed`・`manual`・`cancelled` |
| `attempts` | INTEGER | NO | 試した回数 | 同上 | |
| `next_at` | INTEGER | NO | 次に試す時刻 | 同上 | |
| `lease_until` | INTEGER | YES | 送信の権利の期限 | 同上 | |
| `last_failure` | TEXT | YES | 最後の失敗の種類 | 同上 | 決まった語だけ。宛先・本文・相手の応答は入れない |
| `created_at` | INTEGER | NO | 作った時刻 | 同上 | |
| `updated_at` | INTEGER | NO | 更新時刻 | 同上 | |

### テーブル: `shop_stripe_events`

| 列名 | 型 | NULL許可 | 保存目的 | 保持期間 | 備考 |
|---|---|---|---|---|---|
| `event_id` | TEXT | NO | 同じ Stripe の出来事を2回処理しない | 30日 | Stripe の出来事の識別子。本文は保存しない |
| `received_at` | INTEGER | NO | 受けた時刻（保持の起点） | 同上 | |
