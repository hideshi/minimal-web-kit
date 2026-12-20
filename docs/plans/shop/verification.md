# 物販の機能の検証の記録

型: 検証の記録（hideshi/agent-skills の `dev-test-first`・`dev-diff-check`、`99e361c` の版）。作業ごとに節を足す。流した版は、その作業のコミット（`d3dbbab` の上の作業ツリー。コミットの識別子は [tasks.md](tasks.md) の「変更の事実」）。

## TASK-1 物販の土台

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-172 | 鍵のファイルが無い・`0644`・空、署名の秘密のファイルが無い（4件）。エラーとログに値・パス・ファイル名が無い | 2026-12-20 04:28 | TASK-1 のコミット | `go test ./test/ -run TestShop_KeyFilesMustBePrivate -count=1` | 通った（実装の前は4件とも「started with an invalid key file」で落ちた） |
| TC-173 | `0600` の鍵のファイルで起動し、ログに値もパスも無く、物販の表が12ある | 2026-12-20 04:28 | TASK-1 のコミット | `go test ./test/ -run TestShop_StartsWithPrivateKeyFiles -count=1` | 通った（実装の前は「shop tables = 0, want 12」で落ちた） |
| TC-176 | カタログが無い、Stripe の接続先が `http://`、`SITE_URL` が無い・不正（4件）。どれも `config_invalid` と設定の名前を含む | 2026-12-20 04:28 | TASK-1 のコミット | `go test ./test/ -run TestShop_PrerequisitesRequired -count=1` | 通った（実装の前は4件とも「started without a prerequisite」で落ちた） |
| TC-204 | DD-6 の制約に当たる不正な行13件（価格 0・10000000、受注生産で目安が空、カートの数量 0・4、合計の不一致、同じ所有者の決済待ち2つ、同じ注文の同じ送り状番号、受け取り方の組み合わせ5件）。ケースごとにトランザクションで試して戻し、`constraint failed` で落ちることも見る | 2026-12-20 04:28 | TASK-1 のコミット | `go test ./test/ -run TestShop_DatabaseRejectsInvalidRows -count=1` | 通った（実装の前は表が無く準備で落ちた。正しい理由の落ち方は TC-189 の制約を外した版で示した） |
| TC-189 | TASK-1 の部分: TC-204 が守る制約8つを1つずつ外した版 | 2026-12-20 04:20 | TASK-1 のコミット | 作業ツリーの写しで `migration.sql` を書き換えて `go test ./test/ -run TestShop_DatabaseRejectsInvalidRows$` を流す（下の表） | 通った（TASK-1 の部分。外した制約ごとに、対応するケースだけが落ちた。残りは TASK-4・TASK-5・TASK-8・TASK-15） |
| 当てはまらない | `make add-shop` の有効化・冪等・物販が有効な間の `remove-catalog` の拒否・戻し・利用者のディレクトリの拒否 | 2026-12-20 04:28 | TASK-1 のコミット | `go test ./cmd/kit/ -run TestShopToggle -count=1`（実装の前は `addShop` が無くビルドで落ちた） | 通った |
| 当てはまらない | 作業ツリーの写しで `go run ./cmd/kit add-shop` を流し、登録のファイルに auth・catalog・shop が入り、`go build ./...` が通る | 2026-12-20 04:10 | TASK-1 のコミット | 手で流した | 通った |
| 当てはまらない | キットの突き合わせの検査（規則・台帳・README・トップ）を含む `test/` の全部 | 2026-12-20 04:25 | TASK-1 のコミット | `go test ./test/ -count=1` | 通った |
| 当てはまらない | リポジトリの全部 | 2026-12-20 04:00 | TASK-1 のコミット | `go test ./...` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。変更の前の `d3dbbab` でも同じく落ちる。この環境の IPv6 の扱いによるもので、物販の変更とは関係しない） |

### 制約と分岐を外した版（TC-189 の TASK-1 の部分と、`dev-test-first` の手順3a）

鍵のファイル・前提の設定の分岐は、起動を止める安全の分岐なので、仕様の入力を足したうえで、分岐を1つずつ外した版も流した。

| 外したもの | 落ちたケース |
|---|---|
| `shop_item_terms.price_yen` の CHECK | 価格 0、価格 10000000 |
| `shop_item_terms` の受注生産と目安の CHECK | 受注生産で目安が空 |
| `shop_cart_lines.quantity` の CHECK | カートの数量 0、4 |
| `shop_orders` の合計の CHECK | 合計の不一致 |
| `idx_shop_orders_pending_owner` の一意 | 同じ所有者の決済待ちが2つ |
| `shop_parcels` の (`order_id`, `tracking_no`) の一意 | 同じ注文に同じ送り状番号 |
| `shop_methods` の説明の CHECK | 住所が要らないのに説明が空 |
| `shop_methods` の組み合わせの CHECK | 組み合わせの4件 |
| 鍵のファイルが空なら止める分岐 | 鍵のファイルが空 |
| `federation.SecretFile`（所有者だけが読めるかの検査）を `os.ReadFile` に | 鍵のファイルを誰でも読める |
| 接続先が https かの検査 | Stripe の接続先が http |
| `SITE_URL` が空なら止める分岐 | `SITE_URL` が無い |
| カタログが無ければ止める分岐（`internal/app/routes.go`） | カタログが無い |
| `SITE_URL` が不正なら止める分岐（`!ok`） | 落ちない。意味の同じ変異: `web.SiteURLFromEnv` は不正な値で空を返すので、空の検査が同じ所で止める。これを見つけて、2つの分岐を1つにまとめた |

- 初めに流したとき、価格 10000000 とカートの数量 4 のケースが、前のケースの行と主キーで重なって落ち、制約の欠けを隠していた。ケースごとにトランザクションで試して戻し、落ちた理由が制約であることを見るように直してから流し直した（上の表は直した後の結果）。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: TASK-1 のコミットの差分（`d3dbbab` から）。日時: 2026-12-20。手段: 読んだ。
- 集めた期待: AC-44（TASK-1 の部分。S-6 の在庫品の発送の目安は TASK-7）、TC-172・TC-173・TC-176・TC-189・TC-204、DD-2（カタログとのつなぎ方、設定の一覧の S-1・S-2・S-14、試験のための入口）、DD-6（表と列、規則ごとの守り方、索引、移行）、DD-9（鍵とパスをログに出さない）、SHOP-INV-1・5・6・47・55・66、承認境界2（設計で採った表と列だけ）、キットの規約（UNIX 秒、固定の SQL、`slog.LogValuer`）。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | DD-2 のカタログとのつなぎ方（物販がカタログを参照する一方向） | 見た。カタログは `features.CatalogExtension` だけを知り、物販を import しない |
| 依存の向き | DD-2 | 見た。`features/shop` → `features`・`internal/web`・`internal/federation` だけ |
| 用語と名前 | domain-model.md の用語 | 見た。表と列の名前は DD-6 のとおり |
| 責務 | DD-2 | 見た。設定の検証は `config.go`、表は `migration.sql`、配りは `internal/app` |
| 共通化 | DD-2 の S-1（`federation.SecretFile` と同じ検査） | 見た。既存の `federation.SecretFile` と `web.SiteURLFromEnv` を使った |
| 残り物 | — | 見た。デバッグの出力、仮の値、鍵の値は無い（試験の偽の鍵だけ） |
| 受入条件 | AC-44 | 見た。否定の経路（起動しない）を4＋4件で試す |
| 業務規則 | SHOP-INV-1・5・6・47・55・66 | 見た。DB の制約で守る部分。55・66 の処理の部分は後の作業 |
| 状態遷移・イベント | — | 見なかった（この作業に遷移とイベントは無い） |
| 横断の関心事 | DD-9（鍵とパスをログに出さない） | 見た。`stripeKeys` の `LogValue`、誤りの文に設定の名前だけ |
| 絞り込みのそろい方 | — | 見なかった（一覧・詳細の経路は無い） |
| 設計の判断 | DD-6 | 見た。指摘 V-1・V-2・V-3 |
| 既存の動き | カタログの起動、`make remove-catalog` | 見た。物販が無ければカタログは今のまま。`remove-catalog` は物販が有効な間だけ拒む（DD-2 の依存。README に書いた） |
| テスト | 結んだケース | 見た |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 高 | `migration.sql` の時刻の列 | 期待: DD-6「UTC の RFC 3339 の文字列（キットのほかの表に合わせる）」。実際: UNIX エポック秒の整数。キットのほかの表と実装のスキルは UNIX 秒で、設計の理由と書いた形が食い違う | 依頼者に戻した（Q-41）。回答で UNIX 秒のままと決まり、DD-6 の文を直した |
| V-2 | 中 | `migration.sql` | 期待: DD-6 の制約。実際: DD-6 に無い CHECK（`needs_review`・`consent`・`pref_code`・金額の下限・行の番号・単価・`attempts` など）を足していた。試験に守られない制約になる | 直した（DD-6 に無い CHECK を外した。NOT NULL は写しの列に残した） |
| V-3 | 中 | `migration.sql` の索引 | 期待: DD-6 の索引の一覧。実際: 問い合わせの無い索引は作っていない | 残した。索引を使う問い合わせを足す作業で、実行計画と一緒に足す（design.md の DD-6 の索引に書いた） |
| V-4 | 中（テスト） | `test/shop_test.go` | TC-204 のケースが前のケースの行と重なって落ちうる | 直した（上の箇条） |
| V-5 | 低 | `config.go` の `SITE_URL` | 空と不正の2つの分岐が同じ所で止まる | 直した（1つにまとめた） |

### 未実施の検証

- 独立したレビュー（別のセッションのレビューは、作業をいくつか終えてからまとめて頼む）。
- Stripe の接続先を TLS の偽のサーバーに向けて送る試験（TASK-8）。
- 在庫品の発送の目安（S-6）が空なら起動しない、の試験（AC-44 の残り。TASK-7）。
