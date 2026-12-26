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

## TASK-2 カタログの拡張の口と、価格・受注生産の欄

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-1 | 価格 5000 の項目の一覧のカードと詳細に「¥5,000（税込）」が1つずつ出る | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_PriceIsShownTaxIncluded -count=1` | 通った（実装の前は価格が出ず落ちた） |
| TC-2 | 税抜の値を添えて送っても、持つのは税込の総額1つだけ。表に税の列が無い | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_OnlyTaxIncludedTotalIsKept -count=1` | 通った（実装の前は価格が保存されず落ちた） |
| TC-3 | 価格 1・9999999 が保存されて出る。空は空で保存され、価格も「カートに入れる」も出ず、`catalog_get` に `price_yen` が無い | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_PriceBoundsAndEmpty -count=1` | 通った（実装の前は価格が出ず落ちた。`catalog_get` の確かめは手順3aで足した） |
| TC-4 | -1、0、10000000、「５０００」、「5,000」、「12.5」、「abc」、「5000円」の8件。400、欄の文、`aria-invalid`、汎用の文が無い、価格も題名も前のまま | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_InvalidPriceIsRejected -count=1` | 通った（実装の前は8件とも 303 で保存され落ちた） |
| TC-5 | 表示の部分: 公開中で価格のある項目の詳細に、価格・「カートに入れる」・`POST /cart/items` のフォーム | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_PurchaseSectionShownForSale -count=1` | 通った（実装の前は購入の節が無く落ちた。カートに入れる部分は TASK-6） |
| TC-6 | 表示の部分: 価格が空の項目に購入の節が出ない。非公開の項目は詳細が 404 で一覧に出ない | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_NoPurchaseWhenNotForSale -count=1` | 通った（実装の前も通った。無いことを見るケースなので、手順3aで `ItemViews` の価格の分岐を外した版で落ちることを確かめた。直接の `POST /cart/items` を拒む部分は TASK-6） |
| TC-7 | `catalog_update` に物販の4欄、`catalog_create` に `price_yen` を送ると、形に無い欄として拒まれ、値が残り、項目が作られない | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_MCPCannotWriteSaleTerms -count=1`（この試験は 2026-12-26 に、書けるようにした決定で `test/shop_mcp_test.go` の `TestShopMCP_*` に置き換えた） | 通った（実装の前は販売条件の行が作れず準備で落ちた） |
| TC-8 | 題名だけの `catalog_update` で4欄が残る。`catalog_get` が4欄を返し、注文の情報を返さない。`catalog_list` は価格だけ。MCP で作った項目は価格が空で購入の節が出ない | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_MCPReadsSaleTermsAndKeepsThem -count=1` | 通った（実装の前は欄が無く落ちた。一覧が価格だけであることの確かめは手順3aで足した） |
| TC-9 | 表示の部分: 受注生産の印と目安が管理画面に残り、詳細に「受注生産: 目安」が出る | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_MadeToOrderShowsLeadTime -count=1` | 通った（実装の前は欄が無く落ちた。カートの行の部分は TASK-6） |
| TC-10 | 受注生産で目安が空（空白だけを含む）なら 400 と欄の文で、保存されない | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_MadeToOrderNeedsLeadTime -count=1` | 通った（実装の前は 303 で落ちた） |
| TC-11 | 物販を登録しないと、作成・編集の画面、詳細、`catalog_get` に物販の欄が出ない | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_CatalogWithoutShopHasNoSaleFields -count=1` | 通った（実装の前も通った。無いことを見るケース。物販を有効にした側の TC-1・TC-8 が同じ欄で落ちることで、確かめる文字列が正しいことを見た） |
| TC-190 | TASK-2 の部分: カタログの既存の結合の試験とブラウザの試験（`TestCatalogAdminForm_TagCombobox` を含む）が変更の後も通る | 2026-12-20 09:35 | TASK-2 のコミット | `go test ./features/catalog/ ./test/ -count=1`、`make test-ui` | 通った（TASK-2 の部分。`make test-ui` で落ちた2件 `TestFederatedLogin_PasskeyRoundTripAndStop`・`TestPasskeySignal_CallsOnlyWhereTheServerAllows` は変更の前の `c2963bd` でも同じく `ERR_CONNECTION_RESET` で落ち、カタログに触れない。CSP の例外の部分は TASK-7） |
| TC-206 | 項目の題名と価格を変えて保存し、販売条件の書き込みを一時のトリガーで失敗させると、500 で題名も価格も前のまま（作成と編集） | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_ItemAndTermsSaveTogether -count=1` | 通った（実装の前は販売条件を書かず、題名だけ保存されて落ちた） |
| 当てはまらない | キットの突き合わせの検査（規則・台帳・README・トップ・管理画面の型）を含む `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 09:36 | TASK-2 のコミット | `go test ./test/ ./features/... ./cmd/... ./internal/... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。TASK-1 の記録と同じ、変更の前から落ちるもの） |

- 先に書いた12のテストのうち10は、実装の前に上の理由で落ちた（落ちた数と、落ちた理由が「欄が無い」「保存された」で、狙った振る舞いの無さであることを見た）。TC-6・TC-11 は無いことを見るケースなので実装の前も通り、手順3aと、有効にした側のケースで補った。

### 分岐を外した版（`dev-test-first` の手順3a）

金額と、売るか売らないか、MCP から変えられないかの分岐なので、1つずつ外して `go test ./test/ -run 'TestShopCatalog|TestShop_'` を流した。初めに流したとき、外し方がビルドを壊した版（使わない変数）を「落ちなかった」と数えていたので、ビルドの失敗を別に数えるように直して流し直した（下の表は直した後の結果）。

| 外したもの | 落ちたケース |
|---|---|
| 価格の下限 `n < 1` を `n < 0` に | TC-4 |
| 価格の上限を 1 広げる | TC-4 |
| 半角の数字だけかの検査 | TC-4（「-1」などが範囲の文になる） |
| 受注生産なら目安が要る、の検査 | TC-10（DB の制約が最後の線で止め、500 になる） |
| `ItemViews` の価格が空なら出さない分岐 | TC-1、TC-3、TC-6 |
| `ItemFacts` の `price_yen` | TC-8 |
| `ItemFacts` の価格が空なら省く分岐 | 初めは落ちなかった。TC-3 に「価格が空の項目の `catalog_get` に `price_yen` が無い」を足し、落ちるようにした |
| `ItemFacts` の一覧なら価格だけ、の分岐 | 初めは落ちなかった。TC-8 に「`catalog_list` が区分・印・目安を返さない」（DD-11）を足し、落ちるようにした |
| カタログの保存で `SaveItem` の誤りを無視する | TC-206 |
| 一覧のカードの「（税込）」 | TC-1 |
| 詳細の「（税込）」 | TC-1、TC-2、TC-3、TC-5 |
| MCP の引数の形に無い欄を拒む（`DisallowUnknownFields`） | TC-7 |
| 受注生産の印を読まない | TC-7、TC-8、TC-9、TC-10 |

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: TASK-2 のコミットの差分（`c2963bd` から。手順3aの直しの後）。日時: 2026-12-20。手段: 読んだ。設計の判断があるので、作りの観点は DD-2 から照らした。
- 集めた期待: AC-1・AC-2・AC-3・AC-4・AC-46（AC-2・AC-46 は表示の部分）、TC-1〜TC-11・TC-190・TC-206、DD-2（カタログとのつなぎ方、R-8 の形の検査、波及と触らない既存）、DD-11（足す欄と返す範囲、書き込みの道具は欄を持たない）、DD-12（部品 `price`）、screens.md の SCR-1・SCR-2・SCR-6（欄、説明、誤りの文）、SHOP-INV-1〜5、CATALOG-INV-4・CATALOG-INV-7、承認境界2・4（新しい CSS/JS のファイルを足さない）。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | DD-2 のカタログとのつなぎ方、R-8・R-9 | 見た。カタログは `features.CatalogExtension` だけを呼び、物販を import しない。欄の検査は `catalogext.go`、読み書きは `store.go` |
| 依存の向き | DD-2 | 見た。`features/catalog` → `features` だけ。`features/shop` → `features`・`internal/web` |
| 用語と名前 | docs/domain/shop.md の用語 | 見た。`shop_item_terms`・`price_yen`・`made_to_order`・`lead_time` のまま。拡張の部品を用語に足した（`catalogExtension`） |
| 責務 | DD-2 | 見た。表示（`ItemViews`）、MCP の欄（`ItemFacts`）、検査（`ParseItem`）、保存（`SaveItem`）を分けた |
| 共通化 | 既存の部品 `field`・`web.ParseWithComponents` | 見た。欄の組は部品 `field` で描き、新しい部品を作らなかった |
| 残り物 | — | 見た。デバッグの出力、仮の値は無い |
| 受入条件 | AC-1〜AC-4、AC-46 | 見た。否定の受入条件（MCP から変えられない、価格の誤り）の拒む経路を TC-4・TC-7・TC-10 で試す |
| 業務規則 | SHOP-INV-1〜5 | 見た。1・5 は画面の検査と DB の制約、2・3 は `ItemViews`、4 は道具の形と `ItemFacts`。指摘 V-3 |
| 状態遷移・イベント | — | 見なかった（この作業に遷移とイベントは無い） |
| 横断の関心事 | 入力の検証（R-8）、CATALOG-INV-7、DD-10 の公開の操作の出どころ | 見た。管理画面の保存は既存の守りの中。詳細のフォームはセッションを発行せず CSRF の値を持たない（DD-10 のとおり、受け口の `POST /cart/items` が独立経路で出どころを確かめる。TASK-6）。指摘 V-6 |
| 絞り込みのそろい方 | 一覧・詳細・MCP | 見た。どれもカタログが渡した項目だけに欄を足す。公開の画面は公開中の項目だけ |
| 設計の判断 | DD-2、DD-11、DD-12、SCR-6 | 見た。指摘 V-1・V-2・V-4・V-5 |
| 既存の動き | カタログの作成・編集・一覧・詳細・MCP | 見た。物販が無ければ拡張は空で、画面と道具は今のまま（TC-11、TC-190） |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | `catalogext.go` の `leadTooLongMessage` | 期待: SCR-6 の誤りの文。実際: SCR-6 は目安の長さの誤りの文を決めていない。DB の制約（200 文字）に当たる前に欄で止めるため、「発送までの目安は200文字以内で、改行を含めずに入れてください。」を置いた | 人に確かめてもらい、この文で採られた（2026-12-20） |
| V-2 | 低 | 受注生産の印の説明 | 期待: SCR-6 は送る範囲（S-9）で説明を変える。実際: 「支払いの後に作る商品です。」に固定 | 残した。S-9 の設定を足す作業（TASK-7 で値を読む）で説明を変える |
| V-3 | 中 | SHOP-INV-3 | 期待: 価格が空か非公開の項目はカートに入れられない。実際: 表示の出し分けだけ。直接の `POST /cart/items` を拒む部分は無い | 残した。カートの経路を作る TASK-6 の終わりの条件に書いた（TC-6 の残り） |
| V-4 | 低 | 詳細の購入の節の `POST /cart/items` | 期待: 押すとカートに入る（TC-5）。実際: 経路は TASK-6 で作るので、今は 404 になる | 残した。物販は作っている途中で、利用者に出していない |
| V-5 | 低 | 送料区分の選択 | 期待: SCR-6 の送料区分の選択。実際: 区分の表を管理する TASK-4 で足す | 残した（TASK-4 の終わりの条件の TC-189・TC-46 と一緒に） |
| V-6 | 中 | 詳細ページから2回目の「カートに入れる」 | 期待: DD-10「セッションがあれば加えてフォームの CSRF の値」。実際: カタログの詳細はセッションを読まず（CATALOG-INV-7）、フォームに CSRF の値を入れられない。カートのセッションを持つ閲覧者の2回目の追加を、受け口がどう受けるかが設計に書かれていない | 依頼者に戻した（Q-42）。回答で `POST /cart/items` は出どころの確かめだけで受けると決まり、DD-10 の G-1 を直した |

### 方針外の課題

- DD-10 の公開の操作の出どころ: セッションのある要求に CSRF の値を求めると、セッションを読まないカタログの詳細からの「カートに入れる」が通らない。お問い合わせの機能の独立経路の受け方と照らし、TASK-6 の前に設計の文を確かめる（V-6）。Q-42 で決まり、G-1 を直した。

### 未実施の検証

- 独立したレビュー（別のセッションのレビューは、作業をいくつか終えてからまとめて頼む）。
- 価格の欄と購入の節の、キーボードと読み上げソフトでの確かめ（ブラウザの試験は既存のカタログの試験だけ。物販の画面のアクセシビリティの点検は、カートの画面がそろってからまとめて行う）。

## TASK-3 送料と額の計算（業務の判断）

### テストする境界

- 公開の関数 `LineSubtotal`・`ItemsTotal`・`Shipping`・`Total`（`features/shop/calc.go`）で、F-1 の見本を入力にし、F-2 の期待値の表の商品の合計・送料・合計・送れない商品を確かめる。表の1行を1つの部分テストにした。
- 依存の向きは、`calc.go` の構文木の import と `time.Now` の呼び出しで確かめる（`test/shop_test.go`）。検査そのものが参照を見つけることも、参照を書いた見本で確かめる。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-36 | F2-1、F2-5、F2-6、F2-14 | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_PerClassByZone -count=1 -v` | 通った（4件。実装の前は「shippable = false … want true」で4件とも落ちた） |
| TC-37 | F2-2、F2-3、F2-4 | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_BoxCount -count=1 -v` | 通った（3件。実装の前は3件とも同じ理由で落ちた） |
| TC-38 | F2-7、F2-8、F2-9 | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_MaxClassAndPerItem -count=1 -v` | 通った（3件。実装の前は3件とも同じ理由で落ちた） |
| TC-39 | F2-10、F2-11、F2-17 | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_FreeLine$ -count=1 -v` | 通った（3件。実装の前は3件とも同じ理由で落ちた） |
| TC-40 | F2-12（送れない商品 B） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_FreeLineDoesNotShipTheUnshippable -count=1 -v` | 通った（実装の前は「missing = [], want [2]」で落ちた） |
| TC-41 | F2-13（送れない商品 B） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_NoRateIsUnshippable -count=1 -v` | 通った（実装の前は「missing = [], want [2]」で落ちた） |
| TC-42 | F2-15（送れない商品 A） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_PrefectureWithoutZone -count=1 -v` | 通った（実装の前は「missing = [], want [1]」で落ちた） |
| TC-44 | F2-16、F2-17 | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_NoAddressMethodIsFlat -count=1 -v` | 通った（2件。実装の前は2件とも「shippable = false」で落ちた） |
| TC-45 | 行の価格 3000・今の価格 3500 の A×2 と、買えない D×1 | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestItemsTotal_UsesCurrentPriceAndSkipsUnbuyable -count=1 -v` | 通った（実装の前は「subtotal of A = 0, want 7000」で落ちた） |
| TC-188 | TASK-3 の部分: `calc.go` が `database/sql`・`net/http` などと `time.Now` を参照しない。検査が参照を見つける | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./test/ -run 'TestShop_JudgmentFilesArePure' -count=1 -v` と `go test ./test/ -run 'TestShop_PurityCheckCatchesReferences' -count=1 -v` | 通った（TASK-3 の部分。無いことを見るケースなので実装の前も通った。`calc.go` に `time.Now` を足した版で「calc.go refers to [time.Now]」で落ちることを確かめた。`order.go`・`address.go` の部分は TASK-12・TASK-13） |
| TC-201 | F2-18（0 円の枠） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_ZeroYenRateIsShippable -count=1 -v` | 通った（実装の前は「shippable = false」で落ちた） |
| TC-202 | F2-19（送れない商品 A） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_MaxClassStillNeedsEveryRate -count=1 -v` | 通った（実装の前は「missing = [], want [1]」で落ちた） |
| TC-213 | `TestShipping_MaxClassTieUsesHigherFee`（Q-43 の案A。並び2通り） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_MaxClassTieUsesHigherFee -count=1 -v` | 通った（実装の後に足したので、RED の代わりに、下の表の誤りで落ちることを確かめた） |
| TC-214 | `TestShipping_SpecInputsAwayFromBoundaries`（手順3aで足した入力3件） | 2026-12-20 10:20 | TASK-3 のコミット | `go test ./features/shop/ -run TestShipping_SpecInputsAwayFromBoundaries -count=1 -v` | 通った（RED の代わりに、下の表の誤りで落ちることを確かめた） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 10:25 | TASK-3 のコミット | `go test ./test/ ./features/... ./cmd/... ./internal/... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。TASK-1 の記録と同じ、変更の前から落ちるもの） |

- RED の件数: 先に書いた送料の10のテスト（F-2 の組19件）と TC-45 の1つ、合わせて11のテストが落ちた。初めは全部が商品の合計の 0 で止まり、送料の落ち方が見えなかったので、内側の CALC-1・CALC-4 を先に実装して流し直し、送料の10のテストが「送れる・送れない・送れない商品」の食い違いで落ちることを見た。GREEN では部分テスト20件（F2-17 は TC-39 と TC-44 の両方で流す）と TC-45 が通り、件数が書いた数と合った。

### 誤りを入れた版（`dev-test-first` の手順3a）

金額の計算なので対象にした。対象の分岐は、送れないかの判定（地域が無い、額が無い、0 円の枠）、無料のラインとの前後、箱の数、数え方3つ、商品の合計の4つの組。5つを超えるが、どれも1つの関数の中の小さな誤りで流す手間が小さいので、全部流した。仕様からTC-214は、長尺5つ（⌈5÷3⌉=2 箱）、1つずつの数え方で通常3つ、手渡しでラインを大きく超える合計の3件（`TestShipping_SpecInputsAwayFromBoundaries`）。どれも1つずつ入れて `go test ./features/shop/ -run 'Shipping|ItemsTotal'` を流し、写しから戻した。

| 入れた誤り | 落ちたテスト |
|---|---|
| 無料のラインを、送れないかの判定より先に見る | TC-40 |
| 0 円の枠を額なしと扱う | TC-201 |
| 箱の数を切り捨てる | TC-36、TC-37、TC-38、TC-214 |
| 1箱に入る数が空の区分を、数量の数だけ箱にする | TC-37 |
| 無料のラインを「より大きい」にする | TC-39、TC-44 |
| 無料のラインが無い受け取り方も無料にする | TC-38、TC-213、TC-214 |
| 同じ額の区分のうち、先に出た区分で数える | TC-213 |
| いちばん高い区分の数え方で、全体でなくその区分の数量を数える | TC-38、TC-213 |
| いちばん安い区分を使う | TC-38 |
| 1つずつの数え方で箱の数を使う | TC-38、TC-214 |
| 区分ごとに1回の数え方で、全体の数量を数える | TC-39（F2-11） |
| 地域の無い都道府県へ送れるとする | TC-42 |
| 住所が要らない受け取り方で無料のラインを見ない | TC-39、TC-44、TC-214 |
| 買えない行も商品の合計に入れる | TC-45 |
| 行の価格（カートに入れた時の価格）で小計を出す | TC-45 |
| 合計に送料を足さない | TC-36〜TC-39、TC-44、TC-214 |

- 数え方が3つのどれでもないときの分岐（送れないとして返す）は試験していない。DB の CHECK（`shop_methods.counting`）で3つ以外を保存できないので、この関数には届かない。
- テストと実装を同じ担当が書いたので、同じ形で仕様を読み違えることは、この手順では拾えない。独立したレビューに委ねる。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: TASK-3 のコミットの差分（`TASK-2` の記録のコミットの後から）。日時: 2026-12-20。手段: 読んだ。
- 集めた期待: AC-7（小計の部分）・AC-15・AC-16・AC-60、TC-36〜TC-42・TC-44・TC-45・TC-188・TC-201・TC-202、DD-2（R-1a〜R-1c、R-5、純粋な計算の表、依存の向き）、domain-model.md の CALC-1〜CALC-4、SHOP-INV-13〜16・52、test-cases.md の F-1・F-2。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | DD-2 の R-1（`features/shop/calc.go`） | 見た |
| 依存の向き | DD-2「業務の判断から外へは依存しない」 | 見た。`calc.go` は import が無い。TC-188 で機械に見させる |
| 用語と名前 | DD-2 の署名（予定）、domain-model.md の用語 | 見た。`Method`・`Zone`・`ClassedLine`・`RateTable` は設計の名前。送れない商品は `ItemID` の型を作らず `int64` にした（カタログの項目の識別子の型に合わせた） |
| 責務 | DD-2 | 見た。計算だけで、読み書き・表示は無い |
| 共通化 | DD-2「表示用と決済用で別の計算を書かない」 | 見た。カートと決済は TASK-7・TASK-8 でこの関数を呼ぶ |
| 残り物 | — | 見た。誤りを入れた版はすべて戻した（写しと比べた） |
| 受入条件 | AC-15・AC-16・AC-60 | 見た。送れない（否定）の経路を TC-40〜TC-42・TC-202 で試す |
| 業務規則 | SHOP-INV-13〜16・52、CALC-1〜CALC-4 | 見た。指摘 V-1 |
| 状態遷移・イベント | — | 見なかった（この作業に無い） |
| 横断の関心事 | — | 見なかった（入口が無い） |
| 絞り込みのそろい方 | — | 見なかった（一覧・詳細が無い） |
| 設計の判断 | DD-2 の作業の範囲（R-5 の型） | 見た。指摘 V-2 |
| 既存の動き | — | 見た。既存のファイルは `test/shop_test.go` に検査を足しただけ |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 中 | `Shipping` のいちばん高い区分の数え方 | 期待: CALC-2。実際: いちばん高い額の区分が2つ以上で1箱に入る数が違うときを、CALC-2 が決めていない。送料が高くなるほうで数えた | 依頼者に戻した（Q-43）。回答で案A が採られ、CALC-2 に足した |
| V-2 | 低 | R-5 の照らし合わせの型 | 期待: 作業の一覧の TASK-3 の中身に「R-5 の照らし合わせの型」。実際: 作っていない。結んだケースが使わない | 残した。照らし合わせを試す TC-43 と一緒に TASK-7 で作る（tasks.md の「実装で直した作業の一覧」） |
| V-3 | 低 | `TestShop_JudgmentFilesArePure` の一覧 | 期待: TC-188 は「計算と判断のファイル」。実際: 今は `calc.go` だけ | 残した。`order.go`・`address.go` を作る TASK-12・TASK-13 に TC-188 を結んだ |

### 未実施の検証

- 独立したレビュー（同じ形の読み違えを含む）。

## TASK-4 受け取り方と送料区分の管理画面

### テストする境界

- 管理画面の経路（`/admin/shop/methods…`・`/admin/shop/classes…`）に、役割ごとのセッションで GET と POST（正しい CSRF の形）を送り、応答と DB の行と記録の出来事を確かめる（`test/shop_shipping_test.go`）。カタログの項目の作成・編集の経路も同じ形で送る。
- 画面の形は、キットの `test/admin_ui_test.go`（画面の型）と `test/browser/` の実測で確かめる。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-46 | TASK-4 の部分: 2つの役割で受け取り方と送料区分を作る・変える・消す。開き直した結果と、記録の出来事6行 | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_AdminsManageMethodsAndClasses -count=1 -v` | 通った（2件。実装の前は作成の要求が経路の無い 403 で落ちた。地域・送料の表は TASK-5、カートの送料は TASK-7） |
| TC-47 | TASK-4 の部分: 一般ユーザーと未ログインで、受け取り方と区分の GET 7経路と POST 6経路 | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_OthersCannotManage -count=1 -v` | 通った（実装の前は準備の作成で落ちた。実装の後、試験の側が一般ユーザーの CSRF の値をカタログの画面から取ろうとして落ちたので、全員が開ける画面から取るように直した。未ログインの POST はログインの画面への移りを拒否として数える） |
| TC-53 | TASK-4 の部分: 区分を消すと、その項目は既定の区分になる | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_ItemClassIsChosen -count=1 -v` | 通った（カートの送料は TASK-7） |
| TC-54 | 既定の区分の画面に削除が無い、削除の画面は 404、削除の要求は拒む、既定は1つ（2つ目の既定の挿入は制約で失敗） | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_DefaultClassIsKept -count=1 -v` | 通った（実装の前は既定の区分の行が無く「no rows」で落ちた） |
| TC-55 | TASK-4 の部分: 項目の区分を選んで保存し、開き直すと選ばれている。編集で変えられる。MCP の読み取りに区分の名前 | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_ItemClassIsChosen -count=1 -v` | 通った（実装の前は区分の欄が無く落ちた。カートの送料は TASK-7） |
| TC-56 | TASK-4 の部分: 作成で住所の要否を選べ、両方が保存され、一覧に出る。無料のライン0は拒む | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_AddressChoiceOnCreate -count=1 -v` | 通った（実装の前は落ちた。送料の表の欄は TASK-5） |
| TC-57 | TASK-4 の部分: 編集の画面に要否の欄が無い。要否を変える要求を両向きに送っても変わらない | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_AddressChoiceIsFixed -count=1 -v` | 通った（実装の前は落ちた。送料の表の行は TASK-5） |
| TC-58 | 説明が空と空白だけの住所の要らない受け取り方。DB への直接の挿入 | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_NoAddressMethodNeedsDescription -count=1 -v` | 通った（実装の前は経路が無く落ちた） |
| TC-189 | TASK-4 の部分: 既定の区分の部分の一意の索引、住所の要らない受け取り方の説明の CHECK | 2026-12-20 10:50 | `2372c4c` に試験を足した作業ツリー | `migration.sql` から1つずつ外した版で `go test ./test/ -run 'TestShopShipping' -count=1` | 通った（索引を外した版で TC-54 が、CHECK を外した版で TC-58 が落ちた） |
| TC-215 | 無い区分の識別子を送る | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run TestShopShipping_ItemClassIsChosen -count=1 -v` | 通った（実装の前は 303 で保存され落ちた） |
| 当てはまらない | 管理画面の画面の型・経路の見本・ナビの印・一般ユーザーの拒否 | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ -run 'TestAdmin' -count=1` と `go test ./test/ -run 'TestRoleUser' -count=1` | 通った |
| 当てはまらない | 一覧の画面の実測と画面の写し（物販の9画面） | 2026-12-20 10:53 | `75f617d` の作業ツリー | `test/browser` で `go test . -run TestLayout_ListScreensMatch -count=1` と `go test . -run TestAdminScreenshots -count=1` | 通った。写しは手元で見た（宅配便と手渡しの一覧、作成の画面、項目の編集の画面の幅360px） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 10:53 | `75f617d` の作業ツリー | `go test ./test/ ./features/... ./cmd/... ./internal/... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。TASK-1 の記録と同じ、変更の前から落ちるもの） |

- RED の件数: 先に書いた7つのテストが7つとも落ちた（作成の要求は経路が無く 403、既定の区分は行が無い、新規の画面に住所の欄が無い、項目の画面に区分の欄が無い）。GREEN では7つ（TC-46 は役割ごとの部分テスト2件）が通った。手順3aで足した入力は、同じテストの中の検査として足した。

### 誤りを入れた版（`dev-test-first` の手順3a）

認可、規則のガード（既定の区分、住所の要否、説明の必須）、記録の出来事、区分の検査を対象にした。1つずつ入れて `go test ./test/ -run 'TestShopShipping|TestShopCatalog|TestAdminUI'` を流し、写しから戻した。初めの回で M6・M7・M10・M11 が残ったので、仕様から入力を足した（既定の区分の削除の画面が 404、無料のライン0の拒否、編集で区分を変えて戻す、住所の要らない受け取り方に住所が要る値を送る）。

| 入れた誤り | 落ちたテスト |
|---|---|
| M1 作成の POST を一般ユーザーにも許す | TC-47 |
| M2 区分の一覧の GET を一般ユーザーにも許す | TC-47 |
| M3 編集で住所の要否を送られた値から取る | TC-46、TC-57 |
| M4 住所の要らない受け取り方の説明を必須にしない | TC-58、画面の型（見本の入力の失敗） |
| M5 区分の削除で既定の区分を除かない | TC-54 |
| M6 既定の区分にも削除の画面を出す | TC-54 |
| M7 無料のラインに0を許す | TC-56 |
| M8 区分の削除の記録の出来事を残さない | TC-46 |
| M9 無い区分の識別子を受け付ける | TC-215、画面の型（見本の入力の失敗） |
| M10 項目の編集で区分を書かない | TC-55 |
| M11 受け取り方の更新で、住所の要否に関わらず数え方を書く | TC-57 |

- テストと実装を同じ担当が書いたので、同じ形で仕様を読み違えることは、この手順では拾えない。独立したレビューに委ねる。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: TASK-4 の実装のコミットと、点検で直した差分（数え方の例を選択肢ごとに、経路の登録を `admin.go` に）。日時: 2026-12-20。手段: 読んだ。
- 集めた期待: AC-17・AC-21・AC-23・AC-24・AC-64・AC-67・AC-86、TC-46・TC-47・TC-53〜TC-58・TC-189・TC-215、DD-3（認可の表の `送料の設定.読む・作る・変える・消す`）、DD-5（`description_required`・`method_address_immutable`・`default_class_undeletable`・`forbidden`）、DD-6（`shop_methods`・`shop_classes`・`shop_item_terms.class_id`）、DD-9（L-14 `shop settings changed`）、DD-12（SCR-11〜SCR-15・SCR-20 の画面の型）、SHOP-INV-4・17・19・58・61、screens.md の SCR-11〜SCR-15・SCR-20、tasks.md の TASK-4 の中身（経路の登録は `admin.go`）。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | DD-2 の R-6（手順の調整）、tasks.md（`admin.go`） | 見た。指摘 V-1 を直した |
| 依存の向き | DD-2 | 見た。`calc.go` は変えていない。カタログは物販を知らないまま（拡張の口の引数だけ変えた） |
| 用語と名前 | domain-model.md の用語（受け取り方、送料区分、既定の区分、無料のライン） | 見た。`docs/domain/shop.md` に用語を足した |
| 責務 | DD-2 | 見た。保存は `store.go`、検査と画面は `shipping.go` |
| 共通化 | 既存の部品（`field`・`choices`・`list-header`・`confirm-actions`） | 見た。新しい部品と CSS を足していない |
| 残り物 | — | 見た。誤りを入れた版はすべて戻した（`git status` で確かめた） |
| 受入条件 | AC-17・21・23・24・64・67・86 | 見た。否定の AC-24 は TC-47 で拒む経路を試す。AC-17・21・23 のカートの部分は TASK-7、AC-17 の地域と表は TASK-5 |
| 業務規則 | SHOP-INV-17・19・58・61・4 | 見た。SHOP-INV-17 は索引と `DeleteClass`、58 は CHECK と `parseMethod`、61 は `parseMethod` と `UpdateMethod` の CASE の二重。4 は MCP の書き込みが拡張の保存を呼ばないことを確かめた（TASK-2 の TC で試す） |
| 状態遷移・イベント | DD-9 の L-14 | 見た。作成・更新・削除の6通りに1行ずつ。名前と額は残さない |
| 横断の関心事 | DD-3 の認可、CSRF、入力の検証 | 見た。経路はすべて `admin.Page`・`admin.Form` を通る |
| 絞り込みのそろい方 | — | 見た。区分の「使っている項目」の数に、区分を選んでいない項目を既定の区分の数として入れた（項目の画面の既定の選択と同じ） |
| 設計の判断 | DD-5・DD-6・DD-12、screens.md | 見た。指摘 V-2〜V-7 |
| 既存の動き | カタログの拡張の口（TASK-2）、管理画面の検査 | 見た。`ParseItem` に `ctx` を足した（指摘 V-8）。既存のカタログの試験は通る |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | 経路の登録の置き場所 | 期待: tasks.md の TASK-4〜 は物販の経路の登録を `admin.go` に置く。実際: `shipping.go` に置いた | 直した（`admin.go` に経路の登録と画面の描き方を移した） |
| V-2 | 中 | SCR-12 の数え方 | 期待: screens.md「選択肢ごとに1行の例」。実際: 3つの例を1つの説明の段落に入れた | 直した（例を選択肢のラベルに括弧で添えた。ワイヤーのように改行した小さい字にするには部品 `choices` に選択肢ごとの説明が要り、部品を足さないため） |
| V-3 | 低 | 誤りの文と案内の文 | 期待: screens.md の SCR-12 の文。実際: 名前、説明の長さ、住所の入力、数え方、定額、無料のライン、1箱に入る数、名前の重なり（受け取り方と区分）、項目の送料区分の誤りの文は、画面の設計に無く、実装で決めた | 依頼者が採った（2026-12-20、文の一覧と数え方の例の出し方に「いいよ」） |
| V-4 | 低 | 既定の区分の名前 | 期待: 設計は既定の区分が1つあることだけを決める。実際: 表を作るときに「通常」の名前で1つ作る（F-1 の見本と同じ名前） | 残した。名前は運営者が SCR-14 で変えられる。`docs/domain/shop.md` の用語に書いた |
| V-5 | 低 | SCR-11 と SCR-12 の作成の後 | 期待: SCR-11 の不足の注意書き・地域の節・行の「送料の表」、作成の後の「続けて送料の表を入れてください。」と SCR-19 へのリンク。実際: 地域と送料の表の画面が無いので出していない | 残した。TASK-5 で地域と送料の表と一緒に足す（tasks.md の TASK-5 の中身「設定の不足の案内」） |
| V-6 | 低 | SCR-15 の文 | 期待: screens.md「消える区分と、その区分の項目が既定の区分の送料で計算されるようになること」。ワイヤーは項目の名前も並べる。実際: 項目の数だけを出す | 残した。screens.md の決めは満たす。名前の一覧は項目が多いと長くなる |
| V-7 | 低 | `default_class_undeletable` の応答 | 期待: DD-5「何もしない」、操作を出さない。実際: 直接の要求に 400 の短い文 | 残した。画面からは届かない要求 |
| V-8 | 低 | カタログの拡張の口 | 期待: TASK-2 で作った口。実際: `ParseItem` に `ctx` を足した（区分があるかを読むため） | 残した。口の利用者は物販だけ。保存の直前に区分が消されていたときは、保存の文で既定の区分にする |

### 方針外の課題

- `test/lint_suppress_test.go` と `test/template_test.go` は、変更の前から `gofmt -l` に出る。この作業では触っていない。

### 未実施の検証

- 独立したレビュー（同じ形の読み違えを含む）。

## TASK-5 地域・見本・送料の表の管理画面

### テストする境界

- 管理画面の経路（`/admin/shop/zones…`・`/admin/shop/zone-presets/{preset}`・`/admin/shop/rates/{id}`）に、役割ごとのセッションで GET と POST（正しい CSRF の形）を送り、応答と DB の行と記録の出来事を確かめる（`test/shop_zones_test.go`）。送料の表の保存の、住所の要る受け取り方だけという読み書きの層の守りは、`features/shop/store_test.go` で `SaveRates` を直に呼んで確かめる。
- 画面の形は、キットの `test/admin_ui_test.go`（画面の型）と `test/browser/` の実測で確かめる。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-46 | TASK-5 の部分: 2つの役割で地域を作る・変える・消し、送料の表の額を入れて変える。誤った額（-1、全角の数字、10000000、「800円」）は 400 で保存しない。地域を消すと割り当てと表の行も消える。記録の出来事5行 | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_AdminsManageZonesAndRates -count=1 -v` | 通った（2件。実装の前は地域の作成が経路の無い 403 で落ちた。カートの送料は TASK-7） |
| TC-47 | TASK-5 の部分: 一般ユーザーと未ログインで、地域・見本・送料の表の GET 6経路と POST 5経路 | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_OthersCannotManage -count=1 -v` | 通った（実装の前は準備の見本が経路の無い 403 で落ちた） |
| TC-48 | 地域0件で見本「全国一律」と「11地域」（別の DB） | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_PresetFillsAllPrefectures -count=1 -v` | 通った（実装の前は落ちた。試験の側が完了の文を移り先でなく一覧から読もうとして落ちたので、移り先の URL を開くように直した） |
| TC-49 | ほかの地域の県（東京都）を編集と作成で足す。県を選ばない。DB への直接の挿入 | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_PrefectureTakenIsRejected -count=1 -v` | 通った（実装の前は落ちた。誤りの文を関東地方の組に結ぶ形は、部品 `choices` に合わせて試験を直した。指摘 V-3） |
| TC-50 | 地域・受け取り方が無いとき、北海道が無い・長尺 × 沖縄の額が無いとき、不足が無いとき | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_ShortfallIsShown -count=1 -v` | 通った（実装の前は案内の文が無く落ちた） |
| TC-51 | 全国一律と表の額1件がある DB で「11地域」の確認の画面を開き、置き換える | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_PresetReplaceNeedsConfirm -count=1 -v` | 通った（実装の前は落ちた） |
| TC-52 | 確認の画面の「置き換えずに戻る」、`confirm` の無い要求と `confirm=0`、無い見本 | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_PresetReplaceWithoutConfirmKeepsAll -count=1 -v` | 通った（実装の前は落ちた） |
| TC-56 | TASK-5 の部分: 住所の要る受け取り方の行に送料の表のリンクと画面があり、要らない受け取り方には無い（GET・POST とも 404）。読み書きの層でも拒む | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_RatesOnlyForAddressMethods -count=1 -v` と `go test ./features/shop/ -run TestSaveRates_OnlyAddressMethods -count=1 -v` | 通った（`TestSaveRates_OnlyAddressMethods` は手順3aの M5 が残ったので足した） |
| TC-57 | TASK-5 の部分: 要否を変える要求の後、送料の表の行が変わらない | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -run TestShopZones_RatesOnlyForAddressMethods -count=1 -v` | 通った |
| TC-189 | TASK-5 の部分: `shop_zone_prefectures` の主キー | 2026-12-20 11:17 | `fcad333` の前の作業ツリー | `migration.sql` から主キーを外した版で `go test ./test/ -run 'TestShopZones' -count=1` | 通った（外した版で TC-49 が落ちた。下の M2） |
| 当てはまらない | 管理画面の画面の型・経路の見本（6画面と入力の失敗2件）・ナビの印・入力欄の部品・規則の突き合わせ | 2026-12-20 11:20 | `fcad333` | `go test ./test/ -count=1` | 通った |
| 当てはまらない | 一覧の画面の実測と画面の写し（物販の7画面を足した） | 2026-12-20 11:24 | `fcad333` | `test/browser` で `CHROME_PATH=/opt/pw-browsers/chromium go test . -run TestAdminScreenshots -count=1` と `go test . -run TestLayout_ListScreensMatch -count=1` | 通った。写しは手元で見た（送料の表の幅360px は横に動かず収まる、地域の編集の1100px、不足の案内） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 11:20 | `fcad333` | `go vet ./... && go test ./... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。TASK-1 の記録と同じ、変更の前から落ちるもの） |

- RED の件数: 先に書いた8つのテストが8つとも落ちた（経路が無く 403、不足の案内の文が無い）。GREEN では8つ（TC-46 は役割ごとの部分テスト2件）と、手順3aで足した `TestSaveRates_OnlyAddressMethods` が通った。
- 試験の直し: (1) 完了の文は移り先の URL に載るので、一覧を開き直すのでなく移り先を開く。(2) 都道府県と送料の表の入力欄を、キットの入力欄の検査（`TestTemplate_FormControlsUseComponents`）に合わせて部品 `choices`・`field` に替えたので、`aria-invalid` と `placeholder` を見る所を、誤りの文の結び付き（`aria-describedby`）と説明の文に替えた（指摘 V-3・V-4）。

### 誤りを入れた版（`dev-test-first` の手順3a）

県の重なりの検査と制約、置き換えの確認、送料の表の住所の要否（画面と読み書きの層）、額の検査、不足の案内、記録の出来事を対象にした。1つずつ入れて `go test ./test/ -run 'TestShopZones|TestShopShipping'` と `go test ./features/shop/` を流し、写しから戻した（作れない版は数えない仕組みで流した。M12 は初めの形が作れなかったので、作れる形に替えて流し直した）。初めの回で M5 が残ったので、読み書きの層の試験を足した。認可は経路の登録がキットの `admin.Page`・`admin.Form` を通ることを TC-47 と画面の型の検査で見ており、外した版は作っていない。

| 入れた誤り | 落ちたテスト |
|---|---|
| M1 保存の前に、ほかの地域の県を探さない | TC-49 |
| M2 `shop_zone_prefectures` の主キーを外す（TC-189） | TC-49 |
| M3 地域があるのに `confirm` を見ずに置き換える | TC-52 |
| M4 送料の表の画面で、住所の要らない受け取り方を拒まない | TC-56 |
| M5 `SaveRates` で、住所の要らない受け取り方を拒まない | `TestSaveRates_OnlyAddressMethods`（足した） |
| M6 額の範囲を -1〜19999998 に広げる | TC-46 |
| M7 額の無い組み合わせを不足に出さない | TC-50 |
| M8 どの地域にも入らない県を不足に出さない | TC-48、TC-50 |
| M9 見本の記録の出来事の対象を `zone` にする | TC-51 |
| M10 ほかの地域の県もチェックボックスにする | TC-49 |
| M11 受け取り方が無いことを不足に出さない | TC-50 |
| M12 地域の削除で消さずに記録だけ残す | TC-46、TC-50 |
| M13 県の重なりの誤りの文を出さない | TC-49 |
| M14 県を1つも選ばない保存を拒まない | TC-49 |
| M15 送料の表の誤った枠に印を付けない | TC-46 |

- テストと実装を同じ担当が書いたので、同じ形で仕様を読み違えることは、この手順では拾えない。独立したレビューに委ねる。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: `fcad333`。日時: 2026-12-20。手段: 読んだ。hideshi/agent-skills は点検の前に取り直した（`99e361c` のまま）。
- 集めた期待: AC-17・AC-18・AC-19・AC-20・AC-22・AC-24・AC-67、TC-46〜TC-52・TC-56・TC-57・TC-189、DD-3（`送料の設定` の操作）、DD-5（`prefecture_taken`・`forbidden`）、DD-6（`shop_zones`・`shop_zone_prefectures`・`shop_rates` と、PK で県の重なりを守ること）、DD-9（L-14 `shop settings changed`）、DD-12（SCR-11・SCR-16〜SCR-19・SCR-21 の画面の型）、SHOP-INV-13・14・18・19・61、screens.md の SCR-11・SCR-12 の作成の後・SCR-16〜SCR-19・SCR-21、tasks.md の TASK-5 の中身、TASK-4 の指摘 V-5（TASK-5 に回した所）。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | tasks.md（経路の登録は `admin.go`）、DD-2 | 見た。経路は `admin.go`、画面と検査は `zones.go`、都道府県と見本の値は `prefectures.go`、保存は `store.go` |
| 依存の向き | DD-2 | 見た。`calc.go` は変えていない |
| 用語と名前 | domain-model.md の用語（地域、送料の表、見本） | 見た。`docs/domain/shop.md` に用語を足した |
| 責務 | DD-2 | 見た。不足の判定は `shortfall`（読み込んだ値だけを見る関数） |
| 共通化 | 既存の部品（`field`・`choices`・`list-header`・`confirm-actions`・`error`） | 見た。初めは県と表の枠を直接書き、キットの検査で落ちたので部品に替えた。新しい部品と CSS は足していない |
| 残り物 | — | 見た。誤りを入れた版はすべて戻した（`git status` で確かめた） |
| 受入条件 | AC-17・18・19・20・22・24・67 | 見た。否定の AC-19・20・24 は TC-52・TC-49・TC-47 で拒む経路を試す。AC-17 のカートの部分は TASK-7 |
| 業務規則 | SHOP-INV-13・14・18・19・61 | 見た。13 は PK と `SaveZone` の二重（`Atomic` が書き込みの権利を先に取るので、同時の保存は後の側が `prefecture_taken` になる）、18 は `confirm=1` の無い要求を確認の画面へ移すだけ、61 は画面と `SaveRates` の二重 |
| 状態遷移・イベント | DD-9 の L-14 | 見た。地域の作成・更新・削除、見本（地域が無いと `create`、置き換えると `update`）、送料の表の保存（`update`）に1行ずつ。名前と額は残さない |
| 横断の関心事 | DD-3 の認可、CSRF、入力の検証 | 見た。経路はすべて `admin.Page`・`admin.Form` を通る。見本の名前は決まった2つ以外 404 |
| 絞り込みのそろい方 | — | 見た。不足の「どの地域にも入らない県」は一覧（SCR-11）と地域の一覧（SCR-16）で同じ関数 |
| 設計の判断 | DD-5・DD-6・DD-12、screens.md | 見た。指摘 V-1〜V-8 |
| 既存の動き | TASK-4 の画面、カタログの拡張の口 | 見た。受け取り方の作成の後の完了の文を変えた（指摘 V-5）。`test/admin_ui_test.go` の入力の失敗の見本で、欄の名前にも見本の識別子を入れられるようにした（送料の表の枠の名前が識別子を含むため） |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | 見本の経路 | 期待: 設計は経路の綴りを決めていない。実際: `/admin/shop/zones/preset/{preset}` は Go の経路の照合で `/admin/shop/zones/{id}/delete` と重なるので、`/admin/shop/zone-presets/{preset}` にした | 残した。GET は確認の画面（地域が無ければ一覧へ移す）、POST は当てる |
| V-2 | 低 | SCR-16 の並びと見出し | 期待: screens.md「表の下に「地域を作成する」」、見本の節の `h2`「見本で作り直す」。実際: 「地域を作成する」は表の前（SCR-11 と同じく主な操作を表の前。screens.md の「決定待ちの所」の並びの問い）。地域が無いときの見本の節の `h2` は「見本から作る」とし、見本ごとの中身（全国一律は1地域、11地域の分け方）を並べた | 残した。地域が無いときに「作り直す」は合わないため |
| V-3 | 中 | SCR-17 の県の誤り | 期待: screens.md「誤りのもとのチェックに `aria-invalid`」、県を選ばないときは「欄のエラー」。実際: 部品 `choices` は選択肢ごとの `aria-invalid` を持たないので、誤りの文をその県の地方の組（`fieldset`）の `aria-describedby` に結んだ。県を選ばないときは、都道府県の見出しの下に画面の誤り（`role="alert"`）で出す | 直した（2026-12-20 に依頼者が部品を直す案を採った。`form.Option` に `Invalid` を足し、部品 `choices` がその選択肢だけに `aria-invalid` を付ける。既定は偽で、ほかの画面の出力は変わらない。`internal/web/components_test.go` と TC-49 で確かめた。県を選ばないときの画面の誤りは今の形のまま） |
| V-4 | 低 | SCR-19 の空欄 | 期待: screens.md「空欄には `placeholder`「送れない」」。実際: 部品 `field` は `placeholder` を持たないので出していない。説明の文「空欄の組み合わせへはお送りしません（カートで「お送りできません」と出ます）。」で伝える | 依頼者が採った（2026-12-20。部品は直さず、説明の文で伝える。screens.md の SCR-19 から `placeholder` を外した） |
| V-5 | 低 | SCR-12 の作成の後 | 期待: screens.md「作成で住所が要るときは「続けて送料の表を入れてください。」と SCR-19 へのリンクを添える」。実際: 完了の文は「保存しました。続けて送料の表を入れてください。」で、リンクは添えない（完了の文は文字列だけの部品）。同じ画面の不足の案内に、その受け取り方の送料の表へのリンクが出る | 残した。TASK-4 の V-5 の残りはこれで閉じる |
| V-6 | 低 | 不足の案内の行 | 期待: screens.md の例「2. 地域に入っていない都道府県があります: 沖縄県 → 地域の管理」。実際: 番号は設定の順（1 地域、2 送料区分、3 受け取り方、4 送料の表）に合わせ、額の無い組み合わせは受け取り方ごとに3件まで並べて「ほかN件」と添える | 残した。例の番号は設定の順と食い違っていたので順に合わせた |
| V-7 | 低 | 誤りの文と案内の文 | 期待: screens.md の文。実際: 送料の表の画面の誤りの文（「送料は、半角の数字で0から9,999,999までで入れてください。空欄の組み合わせへはお送りしません。直す欄: …」）と枠の短い文（「0〜9999999の半角数字」）、地域の名前の重なりの文、置き換えの確認の消える送料の表の書き方、地域の削除の文、地域が無いときの送料の表の文、不足の案内の各行の文は、画面の設計に無く、実装で決めた | 依頼者が採った（2026-12-20、文の一覧に「その3つで進めて」） |
| V-8 | 低 | 送料の表の枠の長さ | 期待: 額は0〜9,999,999。実際: 枠に `maxlength="7"` を付けた。誤った値（8桁）を送る要求はサーバーが拒む | 残した |

### 方針外の課題

- `test/lint_suppress_test.go`・`test/template_test.go` と `features/pages` のいくつかの試験は、変更の前から `gofmt -l` に出る。この作業では触っていない。

### 未実施の検証

- 独立したレビュー（同じ形の読み違えを含む）。

## TASK-6 カートの操作（入れる・数量・外す・分離・出どころ）

### テストする境界

- 公開の経路（`POST /cart/items`・`GET /cart`・`POST /cart`）に、ブラウザ1つを表す試験の部品（Cookie を覚える）から要求を送り、応答と DB の行（`shop_cart_lines`・`sessions`）と記録の出来事を確かめる（`test/shop_cart_test.go`）。出どころは `Sec-Fetch-Site` と `Origin` の見出しの組で試す。
- 画面の形は、`test/browser/` の写しと表の横の動きの実測で確かめる（幅1100〜360px）。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-5 | TASK-6 の部分: 詳細から入れると行が1つでき、カートの画面に「カートに入れました。」と項目が出る | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_AddPurchasableItem -count=1 -v` | 通った（実装の前は経路が無く落ちた） |
| TC-6 | TASK-6 の部分: 価格が空・非公開・無い項目を直接の要求で入れても行ができず、非公開の題名を出さない | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_UnavailableItemCannotBeAdded -count=1 -v` | 通った（実装の前は落ちた） |
| TC-9 | TASK-6 の部分: 受注生産の行に「受注生産: …」 | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_LeadTimeOnCartLine -count=1 -v` | 通った（実装の前は落ちた。在庫品の目安 S-6 は TASK-7） |
| TC-12 | 数量1・2・3と単価・小計 | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_QuantityOneToThree -count=1 -v` | 通った（実装の前は落ちた） |
| TC-13 | 3つ入った後の4つ目（詳細とカートの画面）、詳細からの0と4 | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_LimitIsRejectedWithCount -count=1 -v` | 通った（実装の前は落ちた） |
| TC-14 | 2つ入った後の2つ（拒む）と1つ（受ける） | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_LimitCountsWhatIsInCart -count=1 -v` | 通った（実装の前は落ちた） |
| TC-15 | お問い合わせの無いサイトの上限の文 | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_LimitWithoutContact -count=1 -v` | 通った（実装の前は落ちた） |
| TC-17 | 一覧・詳細・カートの表示で Cookie もセッションの行も作らず、入れると1つ（HttpOnly・SameSite=Lax）、2回目は出し直さない | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_CookieOnlyWhenAdding -count=1 -v` | 通った（実装の前は落ちた） |
| TC-18 | TASK-6 の部分: カタログとカートの表示で Cookie を出さない（決済の後の画面は TASK-10） | 2026-12-20 12:22 | `51d8f76` | 上と同じ | 通った |
| TC-19 | 別のブラウザのカートが見えず、同じ項目の数量を送っても変わらない | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_OwnersAreSeparated -count=1 -v` | 通った（実装の前は落ちた） |
| TC-20 | 同じブラウザで開き直すと自分のカート | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_OwnerReadsOwnCart -count=1 -v` | 通った（実装の前は落ちた） |
| TC-23 | TASK-6 の部分: 非公開・価格が空・削除の行の注意、小計「—」、合計に入れない、外せる（決済へ進めないことは TASK-8） | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_UnavailableLineIsMarked -count=1 -v` | 通った（実装の前は落ちた） |
| TC-25 | 価格の変わった行の前の価格と、新しい価格を見せた画面から送った後 | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_PriceChangeIsShownUntilSeen -count=1 -v` | 通った（実装の前は落ちた） |
| TC-26 | TASK-6 の部分: 前の価格の画面からの送信では行の価格を揃えない。見せた後にもう一度変わったときも揃えない（決済に今の価格を使うことは TASK-8） | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_PriceKeptWhenSentFromOldPage -count=1 -v` | 通った（手順3aの M8 が残ったので、もう一度変わる場合を足した） |
| TC-27 | 物販のあるサーバーだけヘッダーにカートへのリンクが1つ | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_HeaderHasCartLinkOnly -count=1 -v` | 通った（実装の前は落ちた） |
| TC-28 | カートの中身の違う2つのブラウザと Cookie の無いブラウザで、カタログの一覧の応答が同じで、ヘッダーに個数が無い | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_PublicPagesDoNotVaryByOwner -count=1 -v` | 通った。実装の前から通った（カタログはセッションを読まないので、変わらないことは作りで守られる）。下の M12 の版（ヘッダーに数を出す）は TC-27 で落ちた |
| TC-29 | TASK-6 の部分: 4通りの見出し × 2経路で 403 と文、カートは変わらず、記録が8行（`POST /cart/checkout` は TASK-8） | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_CrossOriginIsRejected -count=1 -v` | 通った（実装の前は落ちた） |
| TC-30 | TASK-6 の部分: 同じオリジン（`Origin` ありと無し）は受ける | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_SameOriginIsAccepted -count=1 -v` | 通った（実装の前は落ちた） |
| TC-193 | 数量の形の誤り（-1、a、空、全角の１）と項目の番号の誤り（0、-1、x、空）は 400 で、上限の文を出さない | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_QuantityFormIsChecked -count=1 -v` | 通った（実装の前は落ちた） |
| TC-194 | TASK-6 の部分: `POST /cart` で CSRF の値が無いか違えば 403（`POST /cart/checkout` は TASK-8） | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_CartFormNeedsCSRF -count=1 -v` | 通った（実装の前は落ちた） |
| 当てはまらない | カートの応答の `Cache-Control: no-store`（DD-10 の G-8） | 2026-12-20 12:22 | `51d8f76` | `go test ./test/ -run TestShopCart_ResponsesAreNotStored -count=1 -v` | 通った（下の「試験の直し」） |
| 当てはまらない | 画面の写し（空のカート、価格の変わった行・受注生産の行・長い商品名・買えなくなった行のカート）と表の横の動き | 2026-12-20 12:20 | `51d8f76` の前の作業ツリー（CSS は同じ） | `test/browser` で `CHROME_PATH=/opt/pw-browsers/chromium go test . -run TestAdminScreenshots -count=1` | 通った。初めは幅390px・360px で表が横に動いた（下の V-5）。写しは手元で見た |
| 当てはまらない | `test/browser` の全部 | 2026-12-20 12:20 | `51d8f76` の前の作業ツリー | `CHROME_PATH=/opt/pw-browsers/chromium go test . -count=1` | 落ちた（`TestFederatedLogin_PasskeyRoundTripAndStop` と `TestPasskeySignal_CallsOnlyWhereTheServerAllows` が `ERR_CONNECTION_RESET`。変更を退けた版でも同じく落ちた。この環境の通信の制限による） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 12:22 | `51d8f76` | `go vet ./... && go test ./... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。TASK-1 の記録と同じ、変更の前から落ちるもの） |

- RED の件数: 先に書いた20のテストのうち19が落ちた（経路が無い、文が無い、Cookie が無い）。TC-28 だけ実装の前から通った（上の表）。初めの回では TC-29 の試験が CSRF の値を読めずに止まり、後のテストが流れなかったので、実装の後に全部を流し直した。
- 試験の直し: `TestShopCart_ResponsesAreNotStored` は初め「カートは `no-store` ちょうど、カタログの一覧は `no-store` でない」としていたが、Core の既定は `no-store, max-age=0` で、カタログの一覧も公開キャッシュを付けていない（変更の前から）。カートの画面と上限で戻した購入の欄が `no-store` で始まることを確かめる形に直した。

### 誤りを入れた版（`dev-test-first` の手順3a）

出どころ、CSRF、所有者の絞り込み（読む・変える・外す）、上限とその境、価格を揃える条件、買える項目の条件、Cookie を作る所、ヘッダーのリンク、合計、外す、前の価格、数量の形、拒んだ記録、お問い合わせのリンク、セッションの発行を対象にした。1つずつ入れて `go test ./test/ -run TestShopCart` を流し、写しから戻した（作れない版は数えない仕組み。`git status` で戻ったことを確かめた）。初めの回で M2 と M8 が残った。M2 は入れ方の誤り（式の優先順位で比べる所が残った）で、入れ直して落ちた。M8 は試験の不足で、TC-26 にもう一度価格が変わる場合を足した。

| 入れた誤り | 落ちたテスト |
|---|---|
| M1 出どころを確かめない | TC-29 |
| M2 カートの画面のフォームの CSRF の値を確かめない | TC-194 |
| M3 カートを読むときに所有者で絞らない | TC-19 |
| M4 数量を変えるときに所有者で絞らない | TC-19 |
| M5 行を外すときに所有者で絞らない | TC-19 |
| M6 上限を4にする | TC-13、TC-14、TC-15 |
| M7 足して3ちょうども拒む | TC-12、TC-13、TC-14 |
| M8 送られた単価に、今の価格と比べずに揃える | TC-26（足した場合） |
| M9 非公開の項目も入れられる | TC-6 |
| M10 価格が空の項目も入れられる | TC-6 |
| M11 カートの表示でセッションを作る | TC-17 |
| M12 ヘッダーにリンクの数を出す | TC-27 |
| M13 物販が無くてもヘッダーにカートのリンクを置く | TC-27 |
| M14 買えない行も商品の合計に入れる | TC-23 |
| M15 数量0で行を外さない | TC-23、AC-7 のカートの部分（`TestShopCart_ChangeAndRemove`） |
| M16 前の価格を出さない | TC-25、TC-26 |
| M17 数量の形を確かめない | TC-193 |
| M18 拒んだ記録を残さない | TC-29 |
| M19 お問い合わせが無いサイトでも相談のリンクを出す | TC-15 |
| M20 「カートに入れる」でセッションを作らない | TC-5、TC-9、TC-12 ほか |

- テストと実装を同じ担当が書いたので、同じ形で仕様を読み違えることは、この手順では拾えない。独立したレビューに委ねる。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: `51d8f76`。日時: 2026-12-20。手段: 読んだ。hideshi/agent-skills は点検の前に取り直した（`99e361c` のまま）。
- 集めた期待: AC-2・AC-5・AC-6・AC-7・AC-8・AC-9・AC-11・AC-12・AC-13・AC-46、TC-5・TC-6・TC-9・TC-12〜TC-15・TC-17〜TC-20・TC-23・TC-25〜TC-30・TC-193・TC-194、DD-3（カートの操作は所有者で絞り、所有者を入力から取らない）、DD-4（経路と応答の形: 形の誤り 400、出どころ 403、そのほかは 200 の画面、成功は 303）、DD-5（`quantity_limit`・`item_unavailable`・`cross_origin`）、DD-9（L-15 `shop request rejected` の `route`）、DD-10（G-1・G-2・G-4・G-8・G-16）、DD-12（`public-header-extra`・`qty-select`・`--table-qty-min`、SCR-3 の部品）、SHOP-INV-3・6・7・8・10・11・12・21・52、screens.md の SCR-1 の上限の状態・SCR-3、tasks.md の TASK-6 の中身。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | tasks.md（`cart.go`・`public.go`）、DD-2 | 見た。下の V-1 |
| 依存の向き | DD-2 | 見た。`calc.go` は変えず、合計は `ItemsTotal`・`LineSubtotal` を使う。Core（`internal/web`・`features/feature.go`）は物販を知らない（`HeaderLinkFeature` の口だけ） |
| 用語と名前 | domain-model.md の用語 | 見た。`docs/domain/shop.md` に「ヘッダーのリンク」を足した |
| 責務 | DD-2 | 見た。画面の値は `buildCart`（読んだ行だけを見る）、読み書きは `cart_store.go` |
| 共通化 | 既存の部品（`field`・`notice`・`error`・`table-container`・`action-bar`・`card`） | 見た。新しい CSS は `public-header-extra`・`qty-select`・`nowrap` と `--table-qty-min` |
| 残り物 | — | 見た。誤りを入れた版はすべて戻した |
| 受入条件 | 上の AC | 見た。否定の AC（入れられない、見えない、変えられない、Cookie を出さない、出どころの違いを拒む）は、それぞれ拒む経路を試す。AC-11 の決済へ進めない部分と AC-13 の `POST /cart/checkout` は TASK-8 |
| 業務規則 | SHOP-INV-3・6・7・8・10・11・12・21・52 | 見た。6 は `AddToCart` の中（`Atomic` で書き込みの権利を先に取る）と表の CHECK の二重。7 は読む・変える・外すのどれも所有者で絞る。10 の揃える条件は SQL の中で今の価格と比べる |
| 状態遷移・イベント | DD-9 の L-15 | 見た。出どころの違いと CSRF の誤りで1行ずつ。`route` だけを残す |
| 横断の関心事 | DD-10 の G-1・G-2・G-4・G-8 | 見た。どの POST も先頭で出どころを確かめ、フォームの大きさを 16 KiB に絞る。`POST /cart` はセッションがあれば CSRF も確かめる |
| 絞り込みのそろい方 | カタログの公開の条件（`status='published' AND (publish_at IS NULL OR publish_at<=?)`） | 見た。入れるとき（`purchasablePrice`）とカートの行（`CartLines`）で同じ条件 |
| 設計の判断 | DD-4・DD-5・DD-10・DD-12、screens.md | 見た。下の V-2〜V-9 |
| 既存の動き | Core の公開の画面、Site のレイアウト | 見た。ヘッダーのリンクを申告する機能が無ければ枠を出さない（物販の無いサーバーの公開の画面の出力は変わらない。TC-27 の後半と既存の試験で確かめた） |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | 置き場所 | 期待: tasks.md「`cart.go`・`public.go`」。実際: 経路の登録は `shop.go`（管理画面と同じ `RegisterIsolatedRoutes`）、処理は `cart.go`、読み書きは `cart_store.go` | 残した。`public.go` は経路が増える TASK-8 で分けるか決める |
| V-2 | 中 | SCR-1 の上限の状態 | 期待: screens.md「SCR-1 に戻り、数量の欄に…」。実際: カタログの詳細はカタログが描き、拡張の口は誤りの状態を受け取れないので、物販が描く短い画面（`h1` は項目の名前、価格、誤りつきの数量の欄、「カートに入れる」、「商品の詳細へ戻る」「カートを見る」）を 200 で返す。写真と本文は出さない | 依頼者が採った（2026-12-20。この形のまま） |
| V-3 | 低 | 上限の文のお問い合わせ | 期待: screens.md「続けて「4つ以上ご希望のときは、お問い合わせください。」（リンクを付ける）」。ワイヤーは誤りの文の中に入れている。実際: 部品 `field` の誤りの文はリンクを持てないので、欄の下に、文全体をリンクにした段落を置いた（欄の `aria-describedby` には結ばない） | 依頼者が採った（2026-12-20） |
| V-4 | 低 | `qty-select` | 期待: DD-12「数量の `select` に `qty-select`」。実際: 部品 `field` はクラスを持たないので、表のセルの中で欄を囲む `div` に付けた | 残した |
| V-5 | 中 | 数量の幅（点検の時は表の中） | 期待: DD-12「幅の下限を `--table-qty-min`」、レビューの V-13（閉じた `select` の幅は一番長い選択肢で決まり、下限だけでは表が収まらないことがある。未確認）。実際: 下限だけでは幅390px・360px で表が横に動いた（実測）。幅を `--table-qty-min` に決めて収めた。選んだ値は1〜3だけ（0を選んで送ると行が消える）で、開いた一覧は「0（カートから外す）」を全文で出す | 直した（DD-12 の未確認を閉じる。`docs/components.md` に理由を書いた） |
| V-6 | 低 | 文 | 期待: screens.md・DD-5 の文。実際: 次は実装で決めた。完了の文「カートを更新しました。」、形の誤り「数量は1から3で選んでください。」（詳細から）・「送られた内容を読めませんでした。カートを開き直してください。」（カートの画面から）、上限の誤りのうちカートの画面の今の数「この商品は1回のご注文で3つまでです。カートに3つ入っています。」、入れられない項目の画面（見出し「カートに入れられませんでした」、文「この商品は、今はお求めいただけません。」）、出どころの違いの画面の見出し「購入できません」、リンク「商品の詳細へ戻る」「カートを見る」。範囲の外の数量（4以上）をカートの画面に送る要求は、選択肢に無い値なので、形の誤りでなく上限の誤りにした（DD-5 の `quantity_limit` の条件どおり） | 依頼者が採った（2026-12-20） |
| V-7 | 低 | SCR-3 の残り | 期待: screens.md の SCR-3 の全体。実際: 要約の箱の送料の行と「受け取り方と決済へ」、受け取り方・都道府県・合計の表・ご注文の条件・同意の欄・「決済へ進む」、在庫品の行の目安（S-6）は TASK-7・TASK-8。`id="cart-total"` は今は商品の合計の段落に置いた（「数量と送料を計算し直す」の移り先）。代表画像の小さい絵（Q-19）は出していない | 残した。絵は TASK-7 で画面を仕上げる時に足す（tasks.md の TASK-7 の中身に無いので、TASK-7 に入る時に確かめる） |
| V-8 | 低 | CSRF の誤り | 期待: DD-5 に CSRF の誤りの鍵は無い。実際: 出どころの違いと同じ 403 と文と記録（`shop request rejected`、`route`）にした | 残した。どちらも「同じオリジンのブラウザでない」要求で、利用者の次の手が同じため |
| V-9 | 低 | セッションの無い `POST /cart` | 期待: G-1「セッションがあれば CSRF」。実際: 出どころを確かめた後、変えるカートが無いので何もせず `/cart` へ移す | 残した |
| V-10 | — | カートの商品の行 | 期待: screens.md の SCR-3（3列の表）。点検の後、依頼者が商品の行を表から商品ごとのカードに変える案を採った（2026-12-20。狭い画面で読みやすく、代表画像の置き場所を取りやすいため） | 直した（下の「カードへの変更」） |

### カードへの変更（2026-12-20、依頼者の決定）

- `cart.html` の商品の行を、見出し「カートの中身（価格は税込）」（`h2`）の下の一覧（`ul`）に、商品ごとのカード（`li`。商品名は `h3`、数量、「小計 ¥…」）として並べた。数量のラベルは「数量（商品名）」のまま読み上げだけにし、見える文字「数量」は読み上げから外した。`style.css` に `cart-lines`・`cart-line` などを足した（ファイルは増やさない）。数量の欄の誤りの文は、広い画面で列が広がりすぎないよう幅を抑えた。
- 合わせて直した: screens.md の SCR-3（構成、カートの中身、内容の極端、アクセシビリティ、ご注文の条件の「上の「カートの中身」のとおり」）、design.md の DD-12（SCR-3 の部品、`qty-select`、`cart-lines`・`cart-line`、`--table-qty-min` と未確認の閉じ）、`docs/components.md`、ワイヤー（`wireframe/build.py` と書き出し）。
- 確かめたこと: `go test ./test/ -count=1`（通った）、`test/browser` の `TestAdminScreenshots`・`TestLayout`・`TestPublic`・`TestNav`（通った）、写しを幅1100px・360px で見た（空のカート、4つの行、上限の誤りの状態、ワイヤーの SCR-3）。表の横の動きの検査はカートに当たらなくなった。

### 方針外の課題

- `test/browser` の `TestFederatedLogin_PasskeyRoundTripAndStop` と `TestPasskeySignal_CallsOnlyWhereTheServerAllows` は、この環境では変更の前から `ERR_CONNECTION_RESET` で落ちる。この作業では触っていない。
- TASK-5 の記録と同じく、`test/lint_suppress_test.go`・`test/template_test.go` と `features/pages` のいくつかの試験は、変更の前から `gofmt -l` に出る。

### 未実施の検証

- 独立したレビュー（同じ形の読み違えを含む）。
- カートの画面のキーボードだけの操作と読み上げの確かめ（TASK-7 で画面を仕上げた後に、まとめて行う）。

## TASK-21 1回の注文の上限を商品ごとに決める（Q-44）

TASK-6 を終えた後の依頼者の決定（Q-44。2026-12-20「カタログごとに上限数を設定できるようにしたい。」、具体の案に「いいよ、その案で進めて」）で足した作業。保存データの追加（`shop_item_terms.max_quantity`。承認境界2）は、この決定で採られた。

### テストする境界

- 管理画面の項目の作成・編集（`POST /admin/catalog`・`/admin/catalog/{id}`）、カタログの公開の詳細、カートの公開の経路に要求を送り、応答と DB の行（`shop_item_terms`・`shop_cart_lines`）を確かめる。MCP は `catalog_get`・`catalog_update` の道具を直接呼ぶ。DB の制約は表に直接書いて確かめる。
- 画面の形は `test/browser/` の写し（上限を下げた行のあるカート、上限 2 の詳細）と、横の動きの実測で確かめる。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-12 | 上限を決めていない項目で数量1・2・3 | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopCart_QuantityOneToThree -count=1 -v` | 通った（変更の後も通り続ける） |
| TC-13 | 上限を決めていない項目の4つ目（詳細とカートの画面）、詳細からの0と4 | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopCart_LimitIsRejectedWithCount -count=1 -v` | 通った |
| TC-14 | 2つ入った後の2つ（拒む）と1つ（受ける） | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopCart_LimitCountsWhatIsInCart -count=1 -v` | 通った |
| TC-15 | お問い合わせの無いサイトの上限の文 | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopCart_LimitWithoutContact -count=1 -v` | 通った |
| TC-216 | 上限5の詳細の選択肢1〜5、5つ入る、カートで2から5へ | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_ItemLimitFiveAccepted -count=1 -v` | 通った（実装の前は落ちた） |
| TC-217 | 上限5で4+2・カートの6・詳細の6を拒み、文が「5つまで」「6つ以上」。上限の違う2行が超えたときの文 | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_ItemLimitFiveRejectedAbove -count=1 -v` | 通った（実装の前は落ちた） |
| TC-218 | 上限1の詳細に数量の欄が無く（数量1を隠して送る）、1つ入り、2回目は拒む。カートの選択肢は0と1 | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_ItemLimitOneHasNoQuantityField -count=1 -v` | 通った（実装の前は落ちた） |
| TC-219 | 上限1・10・空を保存し、開き直すと同じ値。空は詳細で1〜3 | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_AdminSavesBoundsAndEmpty -count=1 -v` | 通った（実装の前は落ちた） |
| TC-220 | 0・11・-1・全角の５・a・2.5 は 400 と欄の文、前の値5と題名のまま | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_AdminRejectsInvalid -count=1 -v` | 通った（実装の前は落ちた） |
| TC-221 | 上限を3から2に下げても行は3、案内と選択肢0〜3、3のままとほかの行の変更は通る、4は拒む、2にすると案内が消える | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_LoweredLimitKeepsLineAndAsks -count=1 -v` | 通った（実装の前は落ちた） |
| TC-223 | `catalog_get` が上限5と、決めていない項目の3を返す。`catalog_update` の `max_quantity` を拒み、5のまま | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_MCPReadsButCannotWriteLimit -count=1 -v`（この試験は 2026-12-26 に、書けるようにした決定で `test/shop_mcp_test.go` の `TestShopMCP_*` に置き換えた） | 通った（実装の前は落ちた） |
| TC-224 | 上限の列と、カート・注文の行の数量で、0と11を拒み10を受ける | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShopLimit_DatabaseRange -count=1 -v` | 通った（実装の前は落ちた） |
| TC-189 | TASK-21 の部分: カートの数量の拒む例を4から11に直した | 2026-12-20 13:24 | `f8f5f6f` | `go test ./test/ -run TestShop_DatabaseRejectsInvalidRows -count=1 -v` | 通った |
| 当てはまらない | 画面の写し（上限を下げた行のあるカート、上限2の詳細）と横の動き | 2026-12-20 13:24 | `f8f5f6f` の前の作業ツリー（同じ内容） | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestAdminScreenshots -count=1` と `-run TestLayout`、写し `99i-shop-cart`・`99j-shop-detail-limit-2` を幅1100px・360px で見た | 通った。案内はカードの商品の情報の下に出て、横に流れない |
| 当てはまらない | `test/browser` の全部 | 2026-12-20 13:20 | `f8f5f6f` の前の作業ツリー | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 落ちた（`TestFederatedLogin_PasskeyRoundTripAndStop` と `TestPasskeySignal_CallsOnlyWhereTheServerAllows` だけ。TASK-6 の記録と同じ、変更の前からの失敗） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 13:24 | `f8f5f6f` | `go vet ./... && go test ./... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。変更の前からの失敗） |

- RED の件数: 先に書いた8つのテストが全部落ちた（上限の列が無い、選択肢が1〜3のまま、上限1でも欄がある、2つ目を受ける、管理画面が範囲の外を保存する、案内が無い、MCP が上限を返さない、CHECK が1〜3）。あわせて、`TestShop_DatabaseRejectsInvalidRows` のカートの数量の拒む例を 4 から 11 に直した（4 は上限の範囲の中になった）。
- キットの守りの試験（`TestDataSchema_MatchesDataLedger`・`TestDomain_LocationsExist`・`TestDomain_InvariantsAreTested`）が、新しい列と SHOP-INV-70 と関数の名前の変更を見つけた。`docs/data-inventory.md` と `docs/domain/shop.md` を直して通した。

### 誤りを入れた版（`dev-test-first` の手順3a）

| 入れた誤り | 落ちたテスト |
|---|---|
| M1 決めていない上限を4にする | TC-12〜TC-15、TC-219、TC-223 |
| M2 上限の欄で11を受ける | TC-220 |
| M3 上限の欄で0を受ける | TC-220 |
| M4 足して上限+1まで受ける | TC-216〜TC-218 ほか |
| M5 上限より多い行で、今の数のままの送信も拒む | TC-221 |
| M6 上限の中でも、今の数より多くする送信を拒む | TC-216 |
| M7 上限より多い行の選択肢を上限までにする | TC-221 |
| M8 上限より多い行の案内を出さない | TC-221 |
| M9 上限1でも数量の欄を出す | TC-218 |
| M10 MCP に上限を返さない | TC-223 |
| M11 編集で上限を書き換えない | TC-219、TC-221 |
| M12 お問い合わせの文の数を上限と同じにする | TC-217、TC-218 |
| M13 詳細からの入れ方の範囲を3に固定する | TC-216 |
| M14 入れるときの上限を3に固定する | TC-216〜TC-218 |
| M15 開き直したときに保存した上限を出さない | TC-219 |
| M16 上限の列の CHECK を11まで広げる | TC-224 |
| M17 上限の違う2行が超えたときも数を言う文にする | TC-217 |
| M18 カートの行の上限に、決めていないときの3を当てない | TC-221 ほか |
| M19 上限の欄を検査しない | TC-220 |

- 19件とも、どれかのテストが落ちた。テストと実装を同じ担当が書いたので、同じ形の読み違えは、この手順では拾えない。独立したレビューに委ねる。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: `f8f5f6f`。日時: 2026-12-20。手段: 読んだ。hideshi/agent-skills は点検の前に取り直した（`99e361c` のまま）。
- 集めた期待: AC-4・AC-6・AC-89・AC-90、TC-12〜TC-15・TC-216〜TC-221・TC-223・TC-224、SHOP-INV-4・6・70、DD-4・DD-5（`quantity_limit`・`max_quantity_invalid`）・DD-6・DD-11、screens.md の SCR-1・SCR-3・SCR-6、Q-44。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | tasks.md の TASK-21 | 見た。検査と既定の値は `catalogext.go`（`parseMaxQuantity`・`limitOf`）、読み書きは `store.go`・`cart_store.go`、文は `cart.go` |
| 業務規則 | SHOP-INV-6・70 | 見た。入れるときは `Atomic` の中で上限を読み、カートの更新は書く前に全部の行を確かめて、1つでも超えれば何も変えない。上限を下げた行は今の数のまま送れる |
| 既存の動き | TC-12〜TC-15、TC-193 | 見た。決めていない項目は3で、文も前と同じ。数量の形の誤りは上限の規則と別に 400 |
| 設計の判断 | DD-6 | 見た。物販はまだ出していないので、`migration.sql` の表の定義を直接直した |
| 横断の関心事 | 承認境界2 | 見た。足した保存データは `max_quantity` の1列だけ（個人の情報でない）。`docs/data-inventory.md` に足した |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | 文 | 期待: screens.md・DD-5 の文。実際: 次は実装で決めた。詳細からの形の誤り「数量は選択肢から選んでください。」（前の「数量は1から3で選んでください。」は上限が項目ごとになって合わなくなった）、カートの画面で上限の違う2行が両方とも超えたときのお問い合わせの文「上限より多くご希望のときは、お問い合わせください。」 | 依頼者が採った（2026-12-20「いいよ」） |
| V-2 | 低 | 上限1の上限の画面 | 期待: SCR-1「数量の欄を出さない」。実際: 上限1の商品で上限の画面（2回目を押した後）は、欄が無いので、誤りの文を部品 `error` で出し、数量1を隠して送る | 残した |
| V-3 | 低 | 上限の決め方の表示 | 期待: 無い。実際: カタログの詳細には上限を文で出さず、選択肢の最大で示す（上限に当たったときだけ文で出す） | 残した。前（3つまで）と同じ |

### 方針外の課題

- TASK-6 の記録と同じ（`test/browser` の2つのパスキーの試験、`TestFetch_RealDialerBlocks`、いくつかの古い試験の `gofmt -l`）。

### 未実施の検証

- 独立したレビュー。
- 決済の開始で上限より多い行を拒むこと（TC-222）は、決済の受け口を作る TASK-8 で確かめる。

## TASK-7 カートの送料・注文の条件・同意の欄

TASK-21 を終えた後に、依頼者の「いいよ、TASK-7に進めて」（2026-12-20）で始めた。承認境界5（カートの画面の応答だけの `form-action` の例外）は設計で人が採った G-10（Q-35）の範囲で、`AGENTS.md` の承認済みの例外に書き足した。

### テストする境界

- カートの公開の経路（`GET /cart`・`POST /cart`）に要求を送り、応答の本文と見出し（CSP・`Cache-Control`）を確かめる。送料の設定は F-1 を DB に直接入れ、送料の表の変更と区分の削除は管理画面の経路から送る。起動の検査は物販を有効にしたサーバーの起動で確かめる。
- Core の `web.AllowFormAction` は `internal/web` の単体で確かめる。画面の形は `test/browser/` の写し（受け取り方を選んだカート、手渡しを選んだカート）で確かめる。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-16 | A×3 と B を0にして M1・東京都で計算し直すと、商品の合計 9,000、送料 800（東京都）、合計 9,800、要約に「合計 ¥9,800（税込）・3点」 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_ChangeAndRecalculate -count=1 -v` | 通った（実装の前は落ちた） |
| TC-31 | スクリプトを動かさない HTTP の試験で、送料と合計が出る。応答に `<script` が無く、CSP は `script-src 'none'` のまま | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_WorksWithoutScript -count=1 -v` | 通った（実装の前は落ちた） |
| TC-33 | M4 で都道府県を選ばずに、送料 500、合計 3,500、M4 の説明が出る | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_NoAddressMethodUsesFlatFee -count=1 -v` | 通った（実装の前は落ちた） |
| TC-34 | M4 に沖縄県を添えても送料 500、「お送りできません」と「（沖縄県）」が出ない | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_NoAddressMethodIgnoresPrefecture -count=1 -v` | 通った（実装の前は落ちた） |
| TC-43 | TASK-7 の部分（カートの画面）: B×3・A×1、M1・沖縄県で、B の行だけに「この受け取り方では沖縄県へお送りできません。」、送料「お送りできません」、要約「送料: お送りできません（下の表）」、0円と送料無料の文が無い。決済へ進む要求の側は TASK-8 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_NotShippableIsShown -count=1 -v` | 通った（実装の前は落ちた） |
| TC-46 | TASK-7 の部分: 管理画面で送料の表の額を 800 から 900 に変えると、カートの送料が 900 になる | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_RateChangeIsUsed -count=1 -v` | 通った（実装の前は落ちた） |
| TC-53 | TASK-7 の部分: 「長尺」を消すと、B の送料が既定の区分（通常 800）で計算される | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_DeletedClassFallsBackToDefault -count=1 -v` | 通った（実装の前は落ちた） |
| TC-55 | TASK-7 の部分: A の区分を「長尺」にすると、A×1 の送料が 2,400 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_ItemClassIsUsed -count=1 -v` | 通った（実装の前は落ちた） |
| TC-68 | 「決済へ進む」より前に、ご注文の条件（商品・数量・価格、送料、お支払い、発送の時期、返品・キャンセルと表記のページへのリンク）が出て、申込みの期間は出ない | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_OrderTermsBeforeCheckout -count=1 -v` | 通った（実装の前は落ちた） |
| TC-70 | 在庫品の発送の目安の設定が、カートの行と在庫品の詳細に出る | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_StockLeadTimeIsShown -count=1 -v` | 通った（実装の前は落ちた） |
| TC-71 | 受注生産と在庫品を一緒に入れると、在庫品の行に「在庫品（受注生産の商品とまとめて発送）」、発送の時期にまとめて1回といちばん遅い目安に合わせる文 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_MixedCartShipsTogether -count=1 -v` | 通った（実装の前は落ちた） |
| TC-75 | 送る範囲3つ×カート2つで、同意の欄の出る・出ないと必須、説明（方法・送り元・形式） | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_ConsentByScope -count=1 -v` | 通った（実装の前は落ちた） |
| TC-91 | TASK-7 の部分: カートの画面の応答だけ `form-action 'self' https://checkout.stripe.com`、カートの上限の画面・カタログの一覧と詳細・管理画面は既定のまま。カートの画面に `no-store`。完了の案内と注文の画面の側は後の作業 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_ResponseAllowsCheckoutFormAction -count=1 -v` と `go test ./internal/web/ -run TestAllowFormAction -count=1 -v` | 通った（カートの試験は実装の前に落ちた。`TestAllowFormAction` は関数の後に書いたので、落ちる版は見ていない） |
| TC-174 | 在庫品の発送の目安が空・空白だけで起動しない（エラーが設定の名前を示す） | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_StartNeedsSettings -count=1 -v` | 通った（実装の前は落ちた） |
| TC-190 | TASK-7 の部分: CSP の試験にカートの応答だけの例外を足した版と、カタログの既存の試験 | 2026-12-20 14:43 | `a937d6f` | `go test ./... -count=1`（`test/` と `features/catalog`）と `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 通った（`test/browser` の落ちた2つは下の行のとおり、変更の前からの失敗） |
| TC-225 | 同意に印を付けて計算し直すと、M1・東京都・同意が選ばれたまま | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_ConsentIsKeptAcrossRecalculation -count=1 -v` | 通った（実装の前は落ちた） |
| TC-226 | 27,000 で「あと ¥3,000 で送料無料になります（宅配便）。」、30,000 で「送料無料の対象です。」と「¥0（送料無料）」 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_FreeShippingHint -count=1 -v` | 通った（実装の前は落ちた） |
| TC-227 | 受け取り方が「手渡し」1つだけなら選ばれていて、送料 500、合計 3,500 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_SingleMethodIsChosen -count=1 -v` | 通った（手順3aで足した） |
| TC-228 | 表記のページのパス・送る範囲・出荷の知らせ・決済の画面のホスト・発送の目安（201文字、改行）の形の誤りで起動しない | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_StartNeedsSettings -count=1 -v` | 通った（201文字と改行は手順3aで足した） |
| 当てはまらない | TC-76・TC-77 のうち、TASK-7 で作ったカートの画面の部分だけ（ケースの全体は TASK-8 で確かめる）: 送る範囲「送らない」・出荷の知らせ on で、M1 に任意の同意の欄、M4 に欄が無い。同意しないで進める部分は TASK-8 | 2026-12-20 14:43 | `a937d6f` | `go test ./test/ -run TestShopCartTotal_ConsentForShipmentOnly -count=1 -v` | 通った（手順3aで足した） |
| 当てはまらない | 画面の写し（受け取り方を選んだカート、手渡しを選んだカート）と横の動き | 2026-12-20 14:40 | `a937d6f` の前の作業ツリー（同じ内容） | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestAdminScreenshots -count=1`、写し `99k-shop-cart-delivery`・`99l-shop-cart-handover` を幅1100px・360px で見た | 通った。360px でも横に流れない |
| 当てはまらない | `test/browser` の全部 | 2026-12-20 14:38 | `a937d6f` の前の作業ツリー | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 落ちた（`TestFederatedLogin_PasskeyRoundTripAndStop` と `TestPasskeySignal_CallsOnlyWhereTheServerAllows` だけ。TASK-6 の記録と同じ、変更の前からの失敗） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-20 14:43 | `a937d6f` | `go vet ./... && go test ./... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。変更の前からの失敗） |

- RED の件数: 先に書いた16のテストが全部落ちた（送料と合計が無い、設定が無くても起動する、CSP が既定のまま、など）。
- キットの守りの試験（`TestDomain_InvariantsAreTested`・`TestREADME_ListsWhatExists`）が、`docs/domain/shop.md` に無い不変条件の番号と、README に無い設定を見つけた。SHOP-INV-23・37・38・43・51・54・65 を `docs/domain/shop.md` に足し（今の部分だけ）、README の環境変数の表に7つの設定を足して通した。`config.go` の SHOP-INV-41 の参照は、送る部分がまだ無いので外した。

### 誤りを入れた版（`dev-test-first` の手順3a）

| 入れた誤り | 落ちたテスト |
|---|---|
| M1 送れない行に文を付けない | TC-43 |
| M2 「受注生産だけ」で受注生産の無いカートにも同意の欄を出す | TC-75 |
| M3 出荷の知らせの同意の欄を、住所の要らない受け取り方にも出す | TC-76・TC-77 の部分（最初は生き残った。`ConsentForShipmentOnly` を足した） |
| M4 同意の欄をいつも必須にする | 同上（最初は生き残った） |
| M5 無料のラインちょうどを無料にしない | TC-226 |
| M6 受け取り方が1つでも初めから選ばない | TC-227（最初は生き残った。`SingleMethodIsChosen` を足した） |
| M7 物販のどの応答にも `form-action` の例外を足す | TC-91（最初は生き残った。上限の画面の CSP を確かめる行を足した） |
| M8 計算し直した後の URL に選んだものを載せない | TC-16 ほか |
| M9 受注生産と一緒の在庫品の行に、まとめて発送の文を出さない | TC-71 |
| M10 発送の目安の長さを検査しない | TC-228（最初は生き残った。201文字と改行の例を足した） |

- 10件とも、最後はどれかのテストが落ちた。テストと実装を同じ担当が書いたので、同じ形の読み違えは、この手順では拾えない。独立したレビューに委ねる。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: `a937d6f`。日時: 2026-12-20。手段: 読んだ。hideshi/agent-skills は点検の前に取り直した（`99e361c` のまま）。
- 集めた期待: AC-7・14・15・16・30・44・47・54・60・76、TASK-7 に結んだケース、SHOP-INV-14〜17・23・37・38・43・51・52・54・65、DD-10（G-10）・DD-12、screens.md の SCR-3、Q-35。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | tasks.md の TASK-7 | 見た。送料の計算は `calc.go` の `Shipping` のまま、画面の値は新しい `cart_total.go`、設定は `config.go`、CSP の例外は Core の `web.AllowFormAction` |
| 業務規則 | SHOP-INV-14・15・16 | 見た。送れない組み合わせは無料のラインより先、住所の要らない受け取り方は都道府県を使わない |
| 横断の関心事 | 承認境界2・5 | 見た。保存データは増やしていない（選んだものは URL で運ぶ）。CSP は既定のときだけ、`https://` のオリジンだけを足す |
| テスト | 結んだケース | 見た。満たすケースと破るケースがある |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 中 | 選んだものの持ち方 | 期待: SCR-3 は計算し直した後も選んだものが残る。保存先は決めていなかった。実際: 受け取り方・都道府県・同意をセッションや DB に保存せず、計算し直した後に移る URL のクエリ（`method`・`pref`・`consent`。数字と固定の語だけ）で運ぶ。開き直すと消える | 残した（保存データを増やさないため） |
| V-2 | 低 | TC-33 の期待結果 | 期待: TC-33「都道府県の欄が出ず」。SCR-3 は都道府県の選択をいつも出す。実際: SCR-3 に合わせ、欄は出たまま「住所の要る受け取り方のときだけ使います。」と添える | test-cases.md の TC-33 を直した |
| V-3 | 低 | 送り元の設定 | 期待: S-11・S-12 の全部の検査はメールの作業。実際: 同意の欄に送り元を書くため、メールを送る設定のとき `SHOP_MAIL_FROM` と `SHOP_SELLER_NAME` が空なら起動しない部分だけを先に入れた | 残した |
| V-4 | 低 | 文 | 期待: SCR-3 の文。実際: 次は実装で決めた。受け取り方の選択肢の文（名前、送料の決まり方、無料のライン、説明をつなげる）、都道府県の欄の添え書き「住所の要る受け取り方（宅配便など）のときだけ使います。」、住所の要る受け取り方で都道府県が無いときの送料の欄「お届け先の都道府県を選ぶと計算します」、計算できないときの合計の欄「—」、同意の欄の見出し「メールでのお知らせ」 | 依頼者が採った（2026-12-20「いいよ」） |
| V-5 | 低 | 「決済へ進む」 | 期待: TASK-8 で決済の受け口を作る。実際: ボタンは `formaction="/cart/checkout"` で置き、経路は TASK-8 まで無い（押すと 403。`/cart/` の下の POST は出どころの確かめが先に拒む。レビューの CR-7 で 404 か 405 から直した） | 残した。TASK-8 で作る |
| V-6 | 低 | トークン `--table-qty-min` | 期待: TASK-7 の成果物。実際: TASK-6 でカードにしたときに作ってあった。コメントの「1〜3」を「1〜10」に直しただけ | 残した |

### 方針外の課題

- TASK-6 の記録と同じ（`test/browser` の2つのパスキーの試験、`TestFetch_RealDialerBlocks`、いくつかの古い試験の `gofmt -l`）。

### 未実施の検証

- 独立したレビュー。
- 決済へ進む要求の側（TC-43 の残り、TC-76・TC-77 の残り）と、完了の案内・注文の画面の CSP と `no-store`（TC-91 の残り）は、TASK-8 以後で確かめる。

## TASK-7 のレビューの指摘の反映（review-brief-6、2026-12-21）

Fable のレビュー（[review-brief-6.md](review-brief-6.md) の結果。判定は「直してから進める」）の指摘 CR-1〜CR-16 の扱い。コードと試験は `29d27aa`。

| 指摘 | 中身 | 扱い | 確かめた試験 |
|---|---|---|---|
| CR-1 | 同意の印を URL のクエリから受けていた | 直した。同意は URL で運ばない（Q-45 の案A）。DD-1 に T-26 を足した | `TestShopCartReview_ConsentIsNotTakenFromURL`、TC-225 |
| CR-2 | 買える行が無いカートで送料と合計が出る | 直した。「—」と「今お求めいただける商品はありません。」 | `TestShopCartReview_NothingBuyableHasNoTotal` |
| CR-3 | 行の誤りの文が数量の欄に結ばれていない | 直した。Core の `form.Field` に `DescribedBy` を足し、`aria-describedby` で結ぶ | `TestShopCartReview_RowNotesAreTiedToQuantity` |
| CR-4 | 「上の表の商品ごとの目安」が指す所が無い | 直した。「上の「カートの中身」の商品ごとの目安のとおり。」 | `TestShopCartReview_ShipTermsPointToCartLines` |
| CR-5 | 買えない行の数量を増やせる | 直した。今の数か0だけを受ける | `TestShopCartReview_UnbuyableLineCannotGrow`（TC-233） |
| CR-6 | 受け取り方が1つでも、URL に古い番号があると選ばれない | 直した | `TestShopCartReview_SingleMethodIgnoresStaleChoice` |
| CR-7 | 「決済へ進む」は今 403（記録は 404 か 405） | TASK-7 の V-5 の文を直した | 当てはまらない（文書） |
| CR-8 | 手渡しの行にも「発送」の文が残る | 変えない（担当のおすすめ。行の目安は商品の発送の目安で、受け取り方の文は発送の時期の節で書き分けている） | 当てはまらない |
| CR-9 | 同意の説明の「プライバシーポリシー」がリンクでない、見出し、screens.md の「申込みの期間」 | 直した（リンク、`h2`「受け取り方と送料」、screens.md を AC-30 に合わせた） | `TestShopCartTotal_ConsentByScope` ほか |
| CR-10 | 受け取り方が1つも無いと何も出ない | 直した。「受け取り方が設定されていないため、今はご注文いただけません。」 | `TestShopCartReview_NoMethodsSaysSo` |
| CR-11 | 古い CSRF の値の文、`AUTH_ORIGIN` と `SITE_URL` の食い違い | 直した。見出し「カートを更新できませんでした」と「カートの画面が古くなっています。カートを開き直してから、もう一度お試しください。」。`AUTH_ORIGIN` を明示して違うオリジンなら起動しない（DD-10 の未確認に残りを書いた） | `TestShopCartReview_StaleTokenAsksToReopen`、`TestShopCartReview_OriginMustMatchSite`（TC-234） |
| CR-12 | カートの技術の障害の記録にエラーの種類が無い | 直した（`error_kind`） | `TestShopCartReview_FailureLogsKind` |
| CR-13 | `docs/components.md` の `qty-select`「1〜3」と `nowrap`「カートの表」が古い | 直した | 当てはまらない（文書） |
| CR-14 | 試験の抜け（両方のメールの同意、選ぶ前の文、送り元、セッションの無い POST、同時に入れる） | 足した | `TestShopCartReview_ConsentForBothMails`・`TextsBeforeChoosing`・`MailSenderIsRequired`・`StaleTokenAsksToReopen`・`UnknownSessionReopensCart`・`ConcurrentAddsKeepLimit` |
| CR-15 | 都道府県が URL の履歴に残る | 受け入れる（DD-10 の未確認に1行） | 当てはまらない |
| CR-16 | `form-action` の例外が空のカートと 400 の応答にも付く | 直した。決済へ進むフォームのある応答だけ | `TestShopCartReview_FormActionOnlyForCheckoutForm` |

実装で決めた文（依頼者が採った。2026-12-21「いいよ、fableに再レビューしてもらって」）: 「受け取り方が設定されていないため、今はご注文いただけません。」、「今お求めいただける商品はありません。」、見出し「カートを更新できませんでした」と「カートの画面が古くなっています。カートを開き直してから、もう一度お試しください。」、発送の時期の「上の「カートの中身」の商品ごとの目安のとおり。」。

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-225 | ボタンで計算し直すと M1・東京都は残り、同意の印は外れ、URL に `consent` が無い | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run 'ShopCartTotal_ConsentIsKeptAcrossRecalculation' -count=1 -v` | 通った |
| TC-233 | 買えない行に 3 を送っても 1 のまま、ほかの行の変更は保存される | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run 'ShopCartReview_UnbuyableLineCannotGrow' -count=1 -v` | 通った |
| TC-234 | `AUTH_ORIGIN` を `SITE_URL` と違うオリジンにすると起動しない | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run 'ShopCartReview_OriginMustMatchSite' -count=1 -v` | 通った |
| 当てはまらない | レビューの指摘の試験の全部（`TestShopCartReview_*` の16件）と TASK-7 の試験 | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run ShopCartReview -count=1 -v` と `go test ./test/ -run ShopCartTotal -count=1 -v` | 通った |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-21 00:58 | `29d27aa` | `go test ./... -count=1` | 落ちた（`features/pages/linkpreview` の `TestFetch_RealDialerBlocks` だけ。変更の前からの失敗） |

- 誤りを入れた版: 直した所ごとに13件（同意を URL から受ける、買える行が無くても合計を出す、`aria-describedby` を付けない、買えない行を増やせる、1つの受け取り方を選ばない、受け取り方が無い文を出さない、古い CSRF の文、`AUTH_ORIGIN` の検査を外す、`error_kind` を出さない、`form-action` の例外をいつも付ける、ほか）を入れ、どれもどれかの試験が落ちた。

## TASK-22 カートの送料と合計を、欄を変えたときに計算し直す（htmx。Q-45）

依頼者の「承認する、htmxで進めて」（2026-12-21）で始めた。承認境界4・5（カートの画面で htmx を読み込み、その応答だけ `script-src 'self'`）は Q-45 で採られ、`AGENTS.md` の承認済みの例外に書き足した。

### テストする境界

- HTTP の試験: `HX-Request: true` をつけた `POST /cart` と `GET /cart` の応答の本文と見出し（CSP・`Location`・`HX-Redirect`）。htmx の設定は既存の `TestHTMX_SafeConfiguration`（`htmxScreens` にカートを足した）。
- ブラウザの試験（`test/browser/cart_htmx_test.go`）: 本当の htmx で欄を変え、差し替わった中身、フォーカス、読み上げの段落、同意の印、コンソールの誤り、画面と DB の数量の一致。JavaScript を止めたブラウザでボタンの動き。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-229 | 空のカートと上限の画面は htmx を読み込まず `script-src 'none'`、行のあるカートは `script-src 'self'` と `form-action` の例外の両方 | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run TestShopCartHTMX_LoadsOnlyWithLines -count=1 -v` と `go test ./internal/web/ -run TestAllow -count=1 -v` | 通った |
| TC-230 | htmx の送信に 200 で計算し直した画面、同意の印、読み上げの段落、`Location` が無い。見出しの無い送信は 303 | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run TestShopCartHTMX_RecalculatesInPlace -count=1 -v` | 通った |
| TC-231 | htmx の送信で上限を超えると、数量を変えずに行の誤りつきの画面 | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run TestShopCartHTMX_LimitErrorInPlace -count=1 -v` | 通った |
| TC-232 | ブラウザで欄を変えると差し替わり、フォーカス・同意の印が残り、読み上げに要約、続けて変えても画面と DB が一致、最後の行で空のカート。JS なしはボタンで。開いたときは読み上げない | 2026-12-21 01:16 | `355531e` | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCartHTMX -count=1 -v`（作業中に `-count=5` で揺れの無いことも見た）と `go test ./test/ -run TestShopCartHTMX_OpeningDoesNotAnnounce -count=1 -v` | 通った |
| TC-31 | JS なしの HTTP の試験: スクリプトは htmx の1本だけ、フォームは `method="post" action="/cart"`、ボタンがある | 2026-12-21 01:16 | `355531e` | `go test ./test/ -run TestShopCartTotal_WorksWithoutScript -count=1 -v` | 通った（htmx の1本を許す形に直した） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部 | 2026-12-21 01:10 | `cc9f406` の作業ツリー | `go vet ./... && go test ./... -count=1` | 落ちた（`TestFetch_RealDialerBlocks` だけ。変更の前からの失敗） |
| 当てはまらない | `test/browser` の全部 | 2026-12-21 01:10 | `cc9f406` の作業ツリー | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 落ちた（パスキーの2つの試験だけ。変更の前からの失敗） |

- 作っている途中で、ブラウザの試験が2つの誤りを見つけた。(1) htmx を `form` に付けると、送る前にブラウザの入力の検査（同意の欄の `required`）で止まり、何も送らない。htmx の属性をフォームの中の `div` に移した。(2) `hx-sync` の `replace` は、続けて変えると前の送信を手元で捨て、コンソールに誤りを出す。捨てた要求はサーバーで処理されうるので、`queue last` にした。

### 誤りを入れた版（`dev-test-first` の手順3a）

| 入れた誤り | 落ちたテスト |
|---|---|
| 空のカートでも htmx を読み込む | TC-229 |
| 最後の行を外しても `HX-Redirect` を返さない | TC-232（ブラウザ） |
| カートの画面で `AllowScripts` を呼ばない | TC-229 |
| GET にも htmx の応答の形を返す | 最初は生き残った。`TestShopCartHTMX_OpeningDoesNotAnnounce` を足した |
| htmx の経路を使わない（いつも 303） | TC-230 |
| htmx の送信で同意を外す | TC-230 |
| 読み上げの段落を差し替えない | TC-232（ブラウザ） |
| 開いたときも読み上げの段落に要約を入れる | 最初は生き残った。同上 |
| `hx-sync` を `replace` にする | 最初は生き残った。続けて変える手順をブラウザの試験に足した |
| htmx を送る前にフォームを検査させる（`hx-validate`） | TC-232（ブラウザ） |
| `AllowFormAction` の後の `AllowScripts` を効かせない | `TestAllowFormAction` |
| `AllowScripts` の後の `AllowFormAction` を効かせない | 同上 |

- 12件とも、最後はどれかのテストが落ちた。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: `355531e`。日時: 2026-12-21。手段: 読んだ。hideshi/agent-skills は点検の前に取り直した（`99e361c` のまま）。
- 集めた期待: Q-45、AC-6・AC-14、SCR-3、DD-1 の T-26・T-27、DD-10 の G-17、DD-12、`docs/ui-guidelines.md` の htmx の決まり（CSP、CSRF、変化の通知、フォーカス、JS なしでの動作）。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | tasks.md の TASK-22 | 見た。送料の計算はサーバーの今の処理のまま。つなぎのJSを置かない |
| 横断の関心事 | 承認境界4・5、`docs/ui-guidelines.md` | 見た。CSP は行のあるカートの画面だけ。CSRF と出どころの確かめは同じ。JS なしでも動く |
| テスト | 結んだケース | 見た |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 中 | 送れなかったとき | 期待: `docs/ui-guidelines.md` は変化を伝えることを求める。実際: 通信が切れた・サーバーの誤りのときは何も差し替えず、文も出さない（つなぎのJSを置かないため）。画面の送料と合計は古いまま。ボタンは残り、「決済へ進む」は TASK-8 で合計を照らし直す（SHOP-INV-56）ので、古い額で決済には進まない | 残した。依頼者に伝える |
| V-2 | 中 | 続けて変えたとき | 期待: 変えた値が保存される。実際: 送信中に別の欄を変えると、前の応答の差し替えで、その欄が保存した値に戻ることがある（`queue last` の送信は、差し替えの後の値を読む）。画面と DB は食い違わない。`replace` にすると最後の値が残るが、捨てた要求がサーバーで後から処理されると、画面と DB が黙って食い違いうる | 残した（食い違わない側を採った）。依頼者に伝える |
| V-3 | 低 | `HX-Request` の見出し | 期待: T-27。実際: 見出しは偽れるが、変わるのは応答の形（移動か画面か）だけで、拒む要求は拒む | 残した |
| V-4 | 低 | フォームの検査 | 期待: htmx の送信も同意の前に送れる（ボタンの `formnovalidate` と同じ）。実際: htmx を `form` でなく中の `div` に付けた。ボタンの送信の検査は今までどおり | 残した |

### 方針外の課題

- TASK-6 の記録と同じ（`test/browser` の2つのパスキーの試験、`TestFetch_RealDialerBlocks`、いくつかの古い試験の `gofmt -l`）。

### 未実施の検証

- 独立したレビュー。
- 画面の写しは撮り直していない（見た目は変えていない。読み上げの段落は見えない）。

### 再レビュー（review-brief-7）の結果と扱い（2026-12-21）

Fable の再レビュー（[review-brief-7.md](review-brief-7.md)、読んだ版 `d236697`）の判定は「直してから進める」（中3件、高は無し）。前回の指摘は、CR-11 の一部（`AUTH_ORIGIN` を書かないとき）を除いてふさがっている、とされた。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| RR-1 | 中 | 送信中に同意の印を外すと、前の応答の差し替えで印が付き直り、次の送信がその印を送る | 直した（Q-46 の案A）。応答は同意の印を書き戻さず、欄の版が変わったときだけ印を外して差し替える。DD-1 に T-28 を足した（TC-236、TC-232） |
| RR-2 | 中 | 送信中に変えた別の行の数量が消える。送信が失敗すると画面と保存が食い違い、知らせが無い（V-1・V-2 の記録の「食い違わない」は失敗のときに成り立たない） | 直した（Q-46 の案A）。入力の欄を書き戻さず表示だけを差し替える。400 は誤りの文と保存した数量を出し、古い CSRF の値と行を外したときは開き直させる。通信の失敗とサーバーの障害は何も出せないが、古い合計のまま決済へ進むことは SHOP-INV-56 の照らし合わせ（TASK-8）で止める（Q-47。TC-232、TC-237、TC-238） |
| RR-3 | 中 | セッションが無くなった後の htmx の送信で、合計の節・条件・同意の欄が画面から消える | 直した。`HX-Redirect` で開き直させる（TC-235） |
| RR-4 | 低 | ブラウザの試験の「続けて2つの欄を変える」は、変更が消えても通り、待ち方が差し替えを待っていない | 直した。カートの POST を遅らせる・500 にする切り替えを試験のサーバーに足し、送信中の変更と失敗を確かめる試験にした（TC-232） |
| RR-5 | 低 | `docs/ui-guidelines.md` の6節にカートが無い。3節の「CSRF はヘッダーで送る」が実態と違う | 直した（6.3 を足し、3節の CSRF の文を直した） |
| RR-6 | 低 | `AUTH_ORIGIN` を書かないと、本番で全部の購入が 403 になる。`SITE_URL` に既定のポートを書くと、同じオリジンでも起動しない見込み | 直した。比べる前に両方をそろえる。書かずに違うときは起動を止めず（`SITE_URL` を公開の URL にしたまま手元で動かす使い方があるため）、起動の記録 `shop config_warning`（`setting=AUTH_ORIGIN`）で知らせる（TC-234） |
| RR-7 | 低 | htmx で上限を超えたとき、読み上げの段落に誤りが入らない | 直した。誤りの文を合計より先に入れる（TC-231） |
| RR-8 | 低 | TASK-8 で、決済へ進むときに添える表示した時の値を、差し替える節の外に置くと古い値が残る | TASK-8 の終わりの条件に書いた |

- 安全の点検: T-26・T-27・T-3・T-4・T-19・T-21・T-24 は効いている、退行は無し、一覧に無い脅威は RR-1 だけ、とされた。RR-1 を直すときに DD-1 に行を足す。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`。このコンテナが終われば消える）だけ。

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-231 | 上限を超えた htmx の送信で、読み上げの段落が「商品名: 誤りの文」の後に合計を読む | 2026-12-21 01:40 | RR の直しの作業ツリー | `go test ./test/ -run TestShopCartHTMX_LimitErrorInPlace -count=1 -v` | 通った（テンプレートの直しを外した版では落ちた） |
| TC-234 | `SITE_URL` に `:443` を付けても起動する。書かずに違えば記録で知らせ、値は出さない。手元のオリジンなら知らせない | 2026-12-21 01:40 | RR の直しの作業ツリー | `go test ./test/ -run TestShopCartReview_OriginMustMatchSite -count=1 -v` | 通った（比べ方を前の文字の一致に戻した版と、知らせを外した版では落ちた） |
| TC-235 | セッションが無い・Cookie が無い htmx の送信に、200 と `HX-Redirect: /cart`、本文なし | 2026-12-21 01:40 | RR の直しの作業ツリー | `go test ./test/ -run TestShopCartHTMX_LostSessionReopensCart -count=1 -v` | 通った（実装の前は落ちた） |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部、カートのブラウザの試験 | 2026-12-21 01:42 | RR の直しの作業ツリー | `go vet ./... && go test ./... -count=1`、`CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCartHTMX -count=2` | 全体は `TestFetch_RealDialerBlocks` だけ落ちた（変更の前からの失敗）。ブラウザの試験は通った |
| TC-230 | htmx の応答で、表示の部分だけに差し替えの印、数量と同意の欄には無い。普通の画面には印が無い | 2026-12-21 02:05 | `a264221` | `go test ./test/ -run TestShopCartHTMX_RecalculatesInPlace -count=1 -v` | 通った |
| TC-232 | 遅らせた送信中に変えた棒の数量と外した同意が戻らない（DB は手袋3・棒2、合計 ¥27,800）。500 のとき合計は変わらず入力の欄とボタンが残り、ボタンで計算できる | 2026-12-21 02:05 | `a264221` | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCartHTMX -count=4` | 通った |
| TC-236 | 同意の欄の版が変わったときだけ、印を外した欄に差し替える | 2026-12-21 02:05 | `a264221` | `go test ./test/ -run TestShopCartHTMX_ConsentIsReplacedOnlyWhenItChanges -count=1 -v` | 通った |
| TC-237 | 行を外すと `HX-Redirect: /cart?notice=updated&method=1&pref=13` | 2026-12-21 02:05 | `a264221` | `go test ./test/ -run TestShopCartHTMX_RemovingALineReopens -count=1 -v` | 通った |
| TC-238 | 形の誤りは 400 で誤りの節と数量の欄を差し替え、画面の設定が 400 を差し替える。古い CSRF の値は開き直させる | 2026-12-21 02:05 | `a264221` | `go test ./test/ -run TestShopCartHTMX_ErrorsAreShownOrReopen -count=1 -v` | 通った |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部、`test/browser` の全部 | 2026-12-21 02:04 | `a264221` の作業ツリー | `go vet ./... && go test ./... -count=1`、`CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 落ちた（`TestFetch_RealDialerBlocks` とパスキーの2つの試験だけ。変更の前からの失敗） |

- 誤りを入れた版（Q-46 の案A）: 数量の欄をいつも書き戻す、決して書き戻さない、同意の欄をいつも差し替える、変わった同意の欄に送った印を残す、行を外しても開き直させない、合計の繰り返し・表と条件を差し替えない、400 を差し替えない、古い CSRF の値で開き直させない、の9件。どれもどれかの試験が落ちた（400 と古い CSRF の値の2件は、最初は生き残った。`TestShopCartHTMX_ErrorsAreShownOrReopen` を足した）。
- 実装で決めた文「欄を変えても送料と合計が変わらないときは、「数量と送料を計算し直す」を押してください。」は、依頼者の提案（Q-47）で置かないことにした。`consent_key` は依頼者が採った（2026-12-21「いいよ、consent_keyも採る、fableに再レビューしてもらって」）。
- 同意の欄の版（`consent_key`）は、画面の hidden の値で、保存しない（`csrf_token`・`price-` と同じ扱い）。文と必須・任意の SHA-256 の先頭16文字で、個人の情報を含まない。


### 再々レビュー（review-brief-8）の結果と扱い

Fable の再々レビュー（[review-brief-8.md](review-brief-8.md)、読んだ版 `210cc54`）の判定は「直してから進める」（中2件、高は無し）。前回の指摘 RR-1〜RR-7 はふさがっている、RR-2 の (b) と RR-8 は TASK-8 の照らし合わせに掛かる、とされた。

この一巡（review-brief-6 から）の変更要求は3回目（高と中の件数の移り: review-brief-6 は高0・中4、review-brief-7 は高0・中3、review-brief-8 は高0・中2）。`dev-profile-review-cycle` の周回の上限（2）を超えたので、直す前に人に戻した（Q-48）。依頼者は案A（もう1周直し、直した所だけを再レビューに出す）を採った（2026-12-21「いいよ」）。変更要求の数は3回目で、次の変更要求でも直す前に人に戻す。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R3-1 | 中 | `test/browser/cart_htmx_test.go` のコメントが、`docs/domain/shop.md` にまだ無い SHOP-INV-56 を挙げ、`TestDomain_InvariantsAreTested` が落ちる（`210cc54` ではカートの試験だけを流していた） | 直した。コメントから規則の番号を外した。足したコードのコメントでも同じ誤りをし、全体の試験で見つけて直した。コミットの前に全体の試験を流した |
| R3-2 | 中（安全） | 失敗のときの食い違いを任せた決済へ進むときの照らし合わせ（TASK-8）が見るべきものが文書に足りない。(a) 送られた同意の欄の版（`consent_key`）が今の版と違えば同意を受けない。(b) 送られた行の集まりがカートの行の集まりと違えば戻す。(c) 表示した時の受け取り方と都道府県の hidden も差し替える節に置く。DD-1 に、古い文への同意が違う中身の注文に付く脅威の行を足す | 直した。SHOP-INV-56 に同意の欄の版と行の集まりを足し（Q-48）、TASK-8 の終わりの条件に (a)〜(c) を書き、DD-1 に T-29 を足した。TC-240〜TC-242（TASK-8）を足した。htmx の送信でも、送られた行の集まりがカートと違えば `HX-Redirect` で開き直させる（`sameLineSet`。TC-239。G-17・SCR-3 に書いた） |
| R3-3 | 低 | 失敗させるブラウザの試験が、送信の前に通りうる（失敗の応答を待っていない） | 直した。試験のサーバーが 500 を返した数を数え、2つの失敗の応答を待ってから確かめる |
| R3-4 | 低 | 受け取り方で同意の文が変わる構成（出荷の知らせ on）がブラウザの試験に無い | 直した。試験のサーバーの設定を差し替えられるようにし、出荷の知らせ on で手渡し→宅配便→都道府県と変える試験を足した（`TestCartHTMX_ConsentChangesWithTheMethod`） |
| R3-5 | 低 | 失敗の後は数量が新しく合計が古いまま（Q-47 で採った形）。TASK-8 が終わるまで、この版を単独で公開しない | 確認。TASK-8 の前に公開しない |

- 安全の点検: T-28・T-26・T-27・T-3・T-4・T-19・T-21・T-24 は効いている、退行は無し、一覧に無い脅威は R3-2 の (a)、とされた。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）だけ。

- 誤りを入れた版: `sameLineSet` が数だけを比べる版（TC-239 の、数が同じで中身が違う送信で落ちた）、同意の欄を差し替えるときに印を外さない版（`TestCartHTMX_ConsentChangesWithTheMethod` が落ちた）。どちらも戻した。
- 試験を先に書いた: TC-239 は実装の前に、2つの送信で `HX-Redirect` が無いことで落ちた。

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-239 | 行の集まりが違う htmx の送信（外した・足した・入れ替えた）は開き直させ、同じなら差し替える | 2026-12-21 02:30 | R3 の直しの作業ツリー | `go test ./test/ -run TestShopCartHTMX_OtherTabChangesReopen -count=1 -v` | 通った（実装の前と、数だけを比べる版では落ちた） |
| TC-236 | 出荷の知らせ on で、受け取り方を変えて同意の文が変わると印を外した欄に替わり、文の変わらない送信では印が残る（ブラウザ） | 2026-12-21 02:30 | R3 の直しの作業ツリー | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCartHTMX -count=3` | 通った（印を外さない版では落ちた） |
| TC-232 | 失敗させる送信で、2つの 500 の応答を待ってから、合計が変わらないこととボタンで計算し直せることを確かめる | 2026-12-21 02:30 | R3 の直しの作業ツリー | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCartHTMX -count=3` | 通った |
| 当てはまらない | `test/` と、`features`・`cmd`・`internal` の全部、`test/browser` の全部 | 2026-12-21 02:32 | R3 の直しの作業ツリー | `go vet ./... && go test ./... -count=1`、`CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 落ちた（`TestFetch_RealDialerBlocks` とパスキーの2つの試験だけ。変更の前からの失敗） |

### 再々レビューの直しのレビュー（review-brief-9）の結果と扱い

Fable のレビュー（[review-brief-9.md](review-brief-9.md)、読んだ版 `b88e1b5`）の判定は「直さずに進めてよい」（高と中は無し、低3件）。R3-1〜R3-4 はふさがった。R3-2 の守りそのもの（決済へ進むときの照らし合わせ）は TASK-8 で作るので、T-29 は「確かめられない」とされた（決済へ進む経路がまだ無いので、古い同意や古い行で注文できる道も無い）。この一巡の変更要求の数は3回のまま。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R4-1 | 低 | SHOP-INV-56 に足した行の集まりと同意の欄の版が、設計の DD-2 の R-5、DD-4 の計算済みの値、DD-5 の `cart_changed` に無い。版が違うときの文とエラーが決まっていない | 別の課題として切り出した（追跡先 TASK-8 の終わりの条件。担当は TASK-8 の実装の担当。成功条件は、3か所に書かれ、TC-240 に文とエラーがあること） |
| R4-2 | 低 | ほかのタブで行を外した後、古いタブで上限を超える数量を送ると、外した行が画面に残る（次の変更で開き直る） | 別の課題として切り出した（追跡先 TASK-8 の終わりの条件。成功条件は、誤りの応答でも行の集まりが違えば開き直させ、試験があること） |
| R4-3 | 低 | 行の集まりを比べるために、カートを2回読む | 別の課題として切り出した（追跡先 TASK-8 の終わりの条件。成功条件は、読み込みが1回で、TC-239 が通ること） |

- 安全の点検: T-26〜T-28、T-3・T-4 は効いている、T-29 は確かめられない（TASK-8）、一覧に無い脅威と退行は無し、とされた。TASK-8 が終わるまで、この版を単独で公開しない（R3-5 と同じ）。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）だけ。このコンテナが終われば消え、ほかの作業も使うので消さない。

### 完了前の監査（TASK-7・TASK-22。2026-12-21）

`dev-completion-audit`（`99e361c`）で、レビューの一巡（review-brief-6〜9）を終えた TASK-7 と TASK-22 を、人の最終確認に回してよいかを監査した。開始と終了の控え: どちらも `35bd485` と、作業ツリーの `tasks.md`・`verification.md` の変更（この記録）だけで、途中の変化は無し。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 画面の設計の採り直し: `screens.md` の承認の状態は「Q-40 で採った版 `57c54d2`」のままで、その後に SCR-3 ほかを直している（`c2205e1`・`76ac2ba`・`f8f5f6f`・`d236697`・`60bbff3`・`210cc54`・`1c8202a`。商品のカード、商品ごとの上限、選択肢の誤りの印、htmx の差し替え、案内の文を消す、行の集まりが違えば開き直す、同意の欄の版）。どれも依頼者の回答（Q-44〜Q-48 と、カードと上限の回答）に沿った直しだが、承認の状態に記録が無い。依頼者に直した所を採り直してもらい、承認の状態を書き直す。
2. 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）は、理由と消してよくなる条件（このコンテナが終わる）はあるが、担当・追跡先・成功条件の付いた方針外の課題の行が無い。行を足す。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| TASK-7 の終わりの条件（結んだケースが通る。TC-43 の決済の側と TC-91 の完了の案内の側は後の作業） | `test/` のカート・カタログ・ドメイン・ユースケース・管理画面・テンプレートの試験（`-run` に6つの名前を並べた）、`go test ./features/shop/ ./internal/web/`（`35bd485` で通った）。全体の試験は `1c8202a` の作業ツリーで、前からの3つだけ落ちた。その後はコードの変更が無い | 1・2 |
| TASK-22 の終わりの条件（結んだケースが通る。JavaScript なしの TC-31 が通り続ける） | 上と、`CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run Cart -v`（`35bd485` で5つとも通った。`TestCartHTMX_WorksWithoutScript` を含む） | 1 |
| 受入条件 AC-6・AC-7・AC-14・AC-15・AC-16・AC-30・AC-44・AC-47・AC-54・AC-60・AC-76（この2つの作業に結んだ部分） | 道に応じた検査（exit 3。項目6・19 は道具が新しさを照らせない、20 は対象0件。ほかは通る）。新しさは上の再実行で確かめた | 1 |
| 差分の安全の点検 | review-brief-7・8・9 の結果に、拾った変更の一覧と DD-1 の行ごとの照らし合わせがある。最後（9）は `b88e1b5` を読み、その後のコードの変更は無い。高・中の安全の指摘は閉じた。T-29 の守りは TASK-8 に割り当て、TASK-8 が終わるまで単独で公開しない | 2 |
| 人の決定待ち | `questions.md` に回答待ちは無い | 1 |

- 指摘: 上の2つ（どちらも作業を戻さない確かめと記録）。
- 残作業: 別の課題として切り出し済み: R4-1〜R4-3（追跡先 TASK-8）、`test/browser` の2つのパスキーの試験・`TestFetch_RealDialerBlocks`・古い試験の `gofmt -l`（TASK-6 の記録と同じ）。阻害要因: 上の手順2（条件の欠けた残ったもの）。
- 確定の候補にするパス: `features/shop/`、`test/shop_cart_*`、`test/browser/cart_htmx_test.go`、`internal/web/`（`AllowScripts`・`AllowFormAction`・`form.Field`）、`docs/plans/shop/`、`docs/ui-guidelines.md`、`docs/components.md`、`AGENTS.md`、`skills/minimal-web-kit-implementation/SKILL.md`。除くパス: 無し（委任の変更は無い）。
- 実施しなかったこと: 実際の読み上げソフトでの確かめ、画面の写しの撮り直し、受入の証拠（この2つの作業には無い）。

### 方針外の課題（完了前の監査の手順2）

| 識別子 | 見つけた所 | 方針との関係 | 影響 | 状態 | 担当 | 追跡先 | 回収の時期 | 成功条件 | 見直すきっかけ |
|---|---|---|---|---|---|---|---|---|---|
| OOP-CART-1 | review-brief-7・8・9 の結果の「残った一時のもの」 | レビューで残った一時のもの（Go のモジュールのキャッシュ `/root/go/pkg/mod`。中身はキットの依存の取り出しで、攻撃に使える形ではない） | 無し（このセッションの試験も同じキャッシュを使う） | 開いている | この開発のセッション | このコンテナ（クラウドのセッションの作業環境） | セッションの終わり | コンテナが片づけられ、キャッシュが残らない（新しいセッションで `/root/go/pkg/mod` が空から始まる） | このコンテナが終わったとき |
| OOP-TRK-1 | review-brief-20 の結果の「残った一時のもの」 | レビューで残った一時のもの（レビュー担当のコンテナのルート直下の `/detail.html`・`/edit-mismatch.html`・`/edit-mismatch2.html`。画面の写しで、見本の値だけ。攻撃に使える形ではない） | 無し | 開いている | レビュー担当のセッション | レビュー担当のコンテナ | そのセッションの終わり | コンテナが片づけられ、3つのファイルが残らない | いつ消してもよい |

### 完了前の監査のやり直し（TASK-7・TASK-22。2026-12-21）

条件付きの手順を終えた後にやり直した。手順1: 依頼者が画面の設計を採り直した（Q-49。承認の状態を書き直した）。手順2: 残ったキャッシュの行 OOP-CART-1 を足した（担当・追跡先・成功条件・見直すきっかけあり）。`35bd485` の後はコードと試験の変更が無い（`git diff --stat 35bd485..HEAD -- features internal test cmd` が空）ので、前回の再実行（段1）がそのまま今の版に当たる。開始と終了の控えは同じ（作業ツリーの `screens.md`・`questions.md`・`verification.md` の変更だけ）。

判定: **進めてよい**。阻害要因は無し。残作業は、別の課題として切り出し済み（R4-1〜R4-3 は TASK-8、前からの3つの失敗は TASK-6 の記録、OOP-CART-1）。人の最終確認で見てほしいこと: TASK-8 が終わるまで、この版だけで公開しないこと（T-29 の守りは TASK-8 で作る）。

## TASK-8 決済の開始

依頼者の「続けて」「いいよ」（2026-12-21。Q-50 の文を採った）で始めた。承認境界3（Stripe への通信）は設計で人が採ったもの（DD-8）。`go.mod` は変えていない（標準の `net/http` だけ）。保存の表と列は TASK-1 で作ったもので、足していない。

### テストする境界

- HTTP の試験（`test/shop_checkout_test.go`）: `POST /cart/checkout` の応答（状態コード、`Location`、画面の文）、偽の Stripe（`httptest` の TLS のサーバー）が受けた要求の中身と見出し、DB の注文と行、ログの出来事の行。偽の Stripe の証明書は `test/main_test.go` の `TestMain` が `SSL_CERT_FILE` で信頼させる（製品の経路に試験の分岐を入れない。DD-2 の「試験のための入口」）。時刻・乱数・Stripe の時間切れは `shop.TestHooks` で差し替える。
- 単体の試験（`features/shop/ordernum_test.go`）: 注文番号を作る関数。
- ブラウザの試験（`test/browser/checkout_test.go`）: 本物の Chrome で「決済へ進む」から、`https://checkout.stripe.com/…` に移る（Chrome の名前の引き方の差し替えで偽の Stripe に着く）、戻る。

### 実行した検証

<!-- dev-artifact: 検証 v2 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-61 | A×1・B×1、宅配便・東京都で、作成の要求の明細 3,000・9,000、送料 3,200、合計がカートの表示の 15,200 と同じ。303 で決済の画面の URL へ | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_StartsWithServerAmounts -count=1 -v` | 通った（実装の前は 501 で落ちた） |
| TC-64 | 添えた値が今の計算と同じなら作成の要求が1回 | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-24 | すべて買えて送れるカートで作成の要求が1回、決済待ちの注文が1件 | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-89 | 要求の欄が決めたものだけ（`phone_number_collection`、`expires_at` が今から60分、`metadata`・`client_reference_id` が注文番号、`success_url`・`cancel_url`、`custom_text`）、`Stripe-Version`、冪等キーが `order-{注文番号}`、届け先とメールアドレスが無い | 2026-12-21 13:04 | `c3413bb` | 同上（要求の欄の数が期待の表と同じことも見る） | 通った |
| TC-83 | Link が off（既定）で、支払い方法は `card` だけ、`wallet_options[link][display]=never`、`automatic_payment_methods` が無い | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-84 | Link が on で、Link を出さない指定が無く、支払い方法は `card` だけ | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_LinkSetting -count=1 -v` | 通った |
| TC-62 | 足した `price`・`shipping`・`subtotal`・`amount_total` を使わない | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_IgnoresPostedAmounts -count=1 -v` | 通った |
| TC-63 | 添えた合計・数量・数量と合計の両方・都道府県（合計は同じ）・受け取り方・合計の同じ受け取り方・単価を変えると `cart_changed`、作成の要求0回、注文0件、計算し直した画面。その画面から押し直すと進める | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_ShownValuesMustMatch -count=1 -v` | 通った |
| TC-241 | ほかで外した・足した後の古い画面の値（合計はその時の計算に合わせる）で `cart_changed` | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_LineSetMustMatch -count=1 -v` | 通った |
| TC-240 | 手渡しの画面の同意の欄の版と印のまま宅配便で送ると、`cart_changed` に続けて Q-50 の文、同意の欄は宅配便の文で印が無い | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_ConsentVersionMustMatch -count=1 -v` | 通った |
| TC-242 | htmx で M1・東京都、続けて M4 を送ると、差し替える節の中に表示した時の受け取り方 4・都道府県・合計 3,500・数量・単価の隠した欄 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_ShownValuesAreSwapped -count=1 -v` | 通った |
| TC-23 | B を非公開・価格を空・削除にすると、決済へ進めず行へのリンクつきの原因。B を外すと進める | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_UnavailableLineBlocks -count=1 -v` | 通った |
| TC-35 | 受け取り方を選ばないと `method_required`、宅配便で都道府県を選ばないと `prefecture_required`。合計を出さず作成の要求0回 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_NeedsMethodAndPrefecture -count=1 -v` | 通った |
| TC-69 | 受け取り方の無い直接の要求で `method_required`、作成の要求0回 | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-43 | B×3・A×1、宅配便・沖縄県で、B が届けられない原因、送料に「¥0」が無い、作成の要求0回 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_NotShippableBlocks -count=1 -v` | 通った |
| TC-222 | 上限を2に下げた後の A×3 で `quantity_limit`、「失敗」の一覧と行の文、作成の要求0回 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_OverLimitBlocks -count=1 -v` | 通った |
| TC-73 | 範囲「受注生産だけ」で受注生産の B、範囲「全注文」で在庫品の A、どちらも同意なしで `consent_required` | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_ConsentRequired -count=1 -v` | 通った |
| TC-74 | 同意すると進め、注文の同意が「あり」で時刻が今。同意の欄に宛先・形式。引渡時期は受注生産の目安 | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-76 | 出荷の知らせ on・在庫品だけ・宅配便で同意の欄が任意、同意なしで進め、同意「なし」 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_OptionalConsent -count=1 -v` | 通った |
| TC-77 | 出荷の知らせ on で手渡し、off で宅配便、どちらも同意の欄が無く進める。手渡しは届け先を集めず、引渡時期は受け取り方の説明、送料は定額 500 | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-65 | 偽の Stripe の 500・429・400・401・時間切れ（時間切れを 0.5 秒に差し替え、2 秒待たせる）・接続を拒む で、503、開けなかった文、注文0件、カートは前のまま、L-2 の段 `stripe_create` と種類（と状態コード、400 は短いコード）。相手の本文と鍵が画面とログに無い | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_StripeFailureKeepsCart -count=1 -v` | 通った |
| TC-65 | 境界: 時間切れより前の遅い応答（0.3 秒、時間切れ 2 秒）は待って受ける | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_SlowAnswerIsAccepted -count=1 -v` | 通った |
| TC-66 | 失敗（接続を拒む、を除く5件）の後に偽の Stripe を戻して押すと、決済待ちの注文が1件だけ | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_StripeFailureKeepsCart -count=1 -v` | 通った |
| TC-90 | 合計の違う応答、ホストの違う URL、`http://` の URL で、503・開けなかった文、終了の要求が1回（作った画面の識別子へ）、注文0件、画面に URL が無い | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_BadAnswerIsExpired -count=1 -v` | 通った |
| TC-205 | (1) 1回目がぶつかり2回目の番号で保存、作成の要求1回。(2) 3回ともぶつかると作成の要求0回、終了の要求0回、注文0件、L-2 の段 `store`・種類 `conflict` | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_NumberCollision -count=1 -v` | 通った（(2) の期待値を直した。下の「テストケースの期待値を直したもの」） |
| TC-87 | 接頭辞と32種の8文字、1,000個で32種を全部使い、連番でない。決めたバイトの並びから決めた番号 | 2026-12-21 13:04 | `c3413bb` | `go test ./features/shop/ -run TestOrderNumber -count=1 -v` | 通った（実装の後に書いた。誤りを入れた版で確かめた） |
| TC-88 | 同じ注文番号の注文を2つ入れると2つ目が失敗 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_NumberIsUnique -count=1 -v` | 通った（制約は TASK-1 からある。実装の前から通る） |
| TC-189 | TASK-8 の部分: `shop_orders.number` の一意の制約を外した版で TC-88 が落ちる | 2026-12-21 12:50 | `e2703f2` の作業ツリー | `migration.sql` の `UNIQUE` を外して `go test ./test/ -run 'ShopCheckout_NumberIsUnique' -count=1`、戻した | 通った（外した版で「saved two orders with the same number」で落ちた） |
| TC-29 | `POST /cart/checkout` を Origin だけ違う・same-site・cross-site・見出しなしで送ると 403 と短い文、出来事 `shop request rejected` が4行、作成の要求0回 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_RejectsForeignAndStale -count=1 -v` | 通った |
| TC-30 | 同じオリジンの要求は受け付けて決済が始まる | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-194 | `POST /cart/checkout` を CSRF の値なし・違う値で送ると 403、作成の要求0回。セッションの無い要求は空のカートへ | 2026-12-21 13:04 | `c3413bb` | 同上 | 通った |
| TC-67 | 決済の画面を作った後に `cancel_url` を開くと、カートは前のまま、注文は決済待ちのまま | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_CancelChangesNothing -count=1 -v` | 通った |
| TC-32 | スクリプトを動かさずに応答のフォームだけを辿って、入れる→数量→計算し直す→同意→決済へ進む→偽の Stripe の決済の画面へ | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_FollowsFormsOnly -count=1 -v` | 通った |
| TC-26 | 価格を 3,500 に上げた後、変わる前の画面（3,000）から送ると行の価格は 3,000 のままで前の価格を示し、決済の単価は 3,500 | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_UsesTodaysPrice -count=1 -v` | 通った |
| TC-182 | TASK-8 の部分: L-1 が決済を始めた時だけ1行（注文番号・行の数・合計）、L-2 が失敗の時だけ1行（段・種類・状態コード・コード）。決済の画面の識別子と URL、相手の本文、鍵がログに無い | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run 'TestShopCheckout_(StartsWithServerAmounts｜StripeFailureKeepsCart｜NumberCollision｜CartMovedDuringCreate)' -count=1 -v`（｜は縦棒） | 通った（残りの出来事は TASK-9 からの作業） |
| 当てはまらない | 決済の画面を作っている間にカートの行を外した・足した・数を変えたら、注文を保存せず、作った画面を終わらせ、計算し直した文、L-2 の段 `store`・種類 `conflict`（DD-8 の手順4、形式モデルの I-1） | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_CartMovedDuringCreate -count=1 -v` | 通った |
| 当てはまらない | 決済待ちの注文があると、新しい決済の画面を作らず `checkout_previous_open` の文（SHOP-INV-55 の保守的な部分。始め直しは TASK-20） | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCheckout_PreviousOpenStops -count=1 -v` | 通った |
| 当てはまらない | review-brief-9 の R4-2: 上限を超えた htmx の送信でも、行の集まりがカートと違えば `HX-Redirect` | 2026-12-21 13:04 | `c3413bb` | `go test ./test/ -run TestShopCartHTMX_ErrorReopensWhenLinesDiffer -count=1 -v` | 通った（実装の前は 200 の画面で落ちた） |
| E2E-4 | 本物の Chrome で、同意して「決済へ進む」→ `https://checkout.stripe.com/c/pay/cs_test_1` → 支払わずに戻る → カートの画面で中身が前のまま、支払い済み0件、決済待ち1件 | 2026-12-21 13:04 | `c3413bb` | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCheckout_BackFromStripeChangesNothing -count=1 -v` | 通った |
| E2E-5 | 本物の Chrome で、500 → 時間切れ → 戻して3回目、失敗のたびに開けなかった文と同意の印が残り、3回目で決済の画面へ、決済待ちは1件だけ | 2026-12-21 13:04 | `c3413bb` | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -run TestCheckout_RetryAfterStripeFails -count=1 -v` | 通った |
| 当てはまらない | リポジトリの全部（`go vet ./...` と `go test ./... -count=1`） | 2026-12-21 13:04 | `c3413bb` | `go vet ./... && go test ./... -count=1` | 落ちた（`TestFetch_RealDialerBlocks` だけ。変更の前からの失敗） |
| 当てはまらない | `test/browser` の全部 | 2026-12-21 13:05 | `c3413bb` | `CHROME_PATH=/opt/pw-browsers/chromium go test ./test/browser/ -count=1` | 落ちた（パスキーの2つの試験だけ。変更の前からの失敗） |

- 実装の前（`handleCheckout` が 501 を返す版）に流し、TC-88 のほかはどれも 501 か、隠した欄が無いことで落ちることを見た。TC-88 は TASK-1 の制約で前から通る。
- ブラウザの試験を作る中で、試験の側の誤りを1つ見つけた。試験の Cookie の置き方（`setCookie`）は `SameSite=Strict` だが、キットのセッションの Cookie は `Lax`。Strict のままだと、決済の画面から戻る移動（別のサイトからの移動）で Cookie が送られず、空のカートに見える。決済の試験では、キットと同じ `Lax` で置く（`siteCookie`）。キットの Cookie が `Lax` であることで、戻った時にカートが見える。

### テストケースの期待値を直したもの

- TC-205 の (2): 期待値は「作った決済の画面を終わらせる（終了の要求1回）」だったが、実装では注文番号を決済の画面を作る前に DB で確かめる（`freshOrderNumber`）。3回ともぶつかれば決済の画面を作らない（作成の要求0回）ので、終わらせる画面が無い。決済の画面を無駄に作らないこと、Stripe への要求を減らすこと、冪等キーが番号から作られるので番号を決めてから作るのが筋であること、が理由。保存の時にぶつかった場合（確かめた後に別の要求が同じ番号を入れた）は、作った画面を終わらせて `checkout_unavailable` にする（`SavePendingOrder` の `errNumberTaken`）。test-cases.md の期待値を直し、ここに理由を書いた。設計の DD-8 の手順3「新しい注文番号を作り、決済の作成の要求を送る」とは食い違わない。

### 誤りを入れた版（`dev-test-first` の手順3a）

試験は実装の前に書いたが、実装の後に最初から全部通ったので、守る分岐を1つずつ壊した版を流した（作業ツリーで書き換えて戻した）。

| 入れた誤り | 落ちたテスト |
|---|---|
| 応答の合計を比べない | TC-90 |
| 応答の URL が https かを見ない | TC-90 |
| 応答の URL のホストを見ない | TC-90 |
| 添えた合計を比べない | TC-63 |
| 添えた都道府県を比べない | TC-63（都道府県。合計は同じ） |
| 添えた受け取り方を比べない | 最初は生き残った（受け取り方を変えると合計も変わる）。合計の同じ受け取り方（M3）の場合を足した |
| 添えた単価を比べない | TC-63（単価） |
| 添えた数量を比べない | 最初は生き残った（数量を変えると合計も変わる）。合計も合わせて書き換えた場合を足した |
| 行の集まりを比べない | TC-241 |
| 同意の欄の版を比べない | TC-240 |
| 版が違っても同意を受ける | TC-240 |
| 同意が要るのに無くても進める | TC-73 |
| Link を出さない指定を付けない | TC-83 |
| Link の設定を見ない（いつも出さない） | TC-84 |
| 買えない行を原因にしない | TC-23 |
| 送れない行を原因にしない | TC-43 |
| 上限より多い行を原因にしない | TC-222 |
| 番号のぶつかりを見ない | TC-205 |
| 決済待ちの注文があっても作る | `TestShopCheckout_PreviousOpenStops` |
| 応答が合わないときに画面を終わらせない | TC-90 |
| CSRF の値を確かめない | TC-194 |
| 出どころを確かめない | TC-29 |
| 429 を種類 `rate_limited` に分けない | TC-65 |
| htmx の上限の誤りの応答で行の集まりを比べない（R4-2） | `TestShopCartHTMX_ErrorReopensWhenLinesDiffer` |
| 保存の時にカートの行の数を比べない | 最初は生き残った（行を外す場合は行ごとの比べで止まる）。作っている間に行を足す場合を足した |
| 保存の時にカートの行の数量を比べない | `TestShopCheckout_CartMovedDuringCreate`（数を変えた） |
| 注文の行の単価に、カートに入れた時の価格を使う | 生き残った。決済へ進めるのは、添えた単価が今の価格と同じときだけで、そのとき `UpdateCart` が行の価格を今の価格に揃えるので、成功の経路では2つは必ず同じ（同じ動きの誤り）。残した |
| 注文番号の5ビットの区切りを4ビットにする | 最初は生き残った。決めたバイトの並びから決めた番号になる場合を `TestOrderNumber_FixedBytes` に足した |
| 注文番号に5バイト目を使わない | 同上 |
| 注文番号の文字を32種でなく16種から選ぶ | `TestOrderNumber_PrefixAndAlphabet` |

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

- 点検した版: `c3413bb`。日時: 2026-12-21。手段: 読んだ。hideshi/agent-skills は点検の前に取り直した（`99e361c` のまま）。
- 集めた期待: tasks.md の TASK-8 の終わりの条件（R4-1〜R4-3 を含む）、DD-4（計算済みの値、失敗の返し方）、DD-5（`cart_changed`・`checkout_unavailable`・`checkout_previous_open`）、DD-8（決済の作成の要求、手順1〜5、相手の失敗の分け方）、DD-9（L-1・L-2）、DD-13（Stripe の決済の画面に出す文）、SCR-3 の「失敗」、SHOP-INV-56、Q-50。

| 観点 | 照らした期待 | 見た・見なかった |
|---|---|---|
| 置き場所 | DD-2 | 見た。通信は `stripe.go`、照らし合わせと手順は `checkout.go`、保存は `order_store.go`、送料の計算は `calc.go` のまま |
| 外へ送る値 | DD-8、承認境界3 | 見た。要求の欄は試験で数まで固定した。届け先・メールアドレス・送り状番号を送らない |
| 記録 | DD-9 | 見た。決済の画面の識別子・URL・相手の本文・鍵を出さない |
| テスト | 結んだケース | 見た |

| 指摘 | 重大度 | 箇所 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 中 | 決済待ちの注文があるとき | 期待: DD-8 の手順2（前の画面を終わらせてから作る）。実際: TASK-8 では作らずに `checkout_previous_open` の文を出すだけ。決済の画面から戻った人は、前の画面の期限（60分）と J-2（後の作業）まで、もう一度「決済へ進む」を押せない | 残した。TASK-20 で手順2を作る。それまでは公開しない（T-29 と同じく、依頼者に伝える） |
| V-2 | 中 | `custom_text.submit` の文 | 期待: DD-8 の未確認（文字数の上限と日本語の表示）。実際: 長さを切っていない。受注生産の目安が多いと Stripe が作成を拒みうる（拒まれれば `checkout_unavailable` で、請求は起きない） | 残した。人が Stripe のテスト環境で確かめる（下の「未実施の検証」） |
| V-3 | 低 | 失敗の画面の状態コード | 期待: DD-4（Stripe や DB の障害は 503、ほかは 200）。実際: `checkout_unavailable` は 503、業務の失敗と `checkout_previous_open` は 200、作っている間にカートが変わったときは 200 | 残した |
| V-4 | 低 | 所有者ごとの排他 | 期待: DD-8 の手順1。実際: 所有者の識別子の hash で 64 に分けた排他（所有者ごとに作ると数が増え続けるため）。違う所有者が同じ排他に当たると順番待ちになるだけ。プロセスの中だけなので、最後の線は保存の時の確かめ（形式モデルの I-1） | 残した |
| V-5 | 低 | Core の `choices` | 期待: SCR-3 の「失敗」のリンクの先は受け取り方の最初のラジオ。実際: Core の部品 `choices` の最初の選択肢に、組の `ID` を `id` として付けた（どの画面の組にも付く。ほかの `id` とぶつからないことを確かめた）。`docs/components.md` に書いた | 残した |

### 方針外の課題

- TASK-6 の記録と同じ（`test/browser` の2つのパスキーの試験、`TestFetch_RealDialerBlocks`、いくつかの古い試験の `gofmt -l`）。

### 未実施の検証

- 人が Stripe のテスト環境で、決済の画面の表示（明細・送料・受け取り方の名前・`custom_text` の文と日本語・電話番号の欄・Link が出ないこと）と、review-brief-10 の勧めの項目（最低額に届かない注文、住所を集めない受け取り方の送料の選択肢、送料0円の表示、長い `custom_text.submit`。review-brief-11 の R6-3 の、絵文字を含む目安での文の長さの数え方）を確かめる（tasks.md の TASK-8 の終わりの条件、acceptance.md の AC-25 の決め）。この環境からは Stripe へつなげない。
- 独立したレビュー（Fable のセッション）。
- 画面の写しは撮り直していない（失敗の一覧は新しい表示。レビューで要るなら撮る）。

### TASK-8 のレビュー（review-brief-10）の結果と扱い

Fable のレビュー（[review-brief-10.md](review-brief-10.md)、読んだ版 `a15c6e5`）の判定は「直してから進める」（高は無し、中2件、低3件）。R4-1〜R4-3 はふさがった、とされた。この一巡の変更要求は1回目。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R5-1 | 中 | 決済の画面に出す文（`custom_text.submit`）の長さを切らない。目安の長い受注生産の品を8つ入れると1,597文字になり、上限を超えると Stripe が作成を拒み、何度押しても開けない | 上限は1200文字と確かめた（PS-45）。超えたときの文を人に問い（Q-51）、採った文で直した（`9013e8a`。SHOP-INV-72、TC-244） |
| R5-2 | 中 | 合計が Stripe の最低額に届かない注文も、作成の要求を送る | 最低額は円で50円と確かめた（PS-46）。扱いを人に問い（Q-52。レビューの P-1）、案Aで直した（`9013e8a`。SHOP-INV-71、TC-243、エラー `below_minimum`。SCR-3 の「失敗」に文を足した） |
| R5-3 | 低 | 決済待ちの注文を期限を見ずに数えるので、一度戻った人はこの版ではずっと進めない | V-1 と同じ。TASK-20 の終わりの条件に、期限を過ぎた決済待ちで詰まらないことを書いた（[tasks.md](tasks.md)） |
| R5-4 | 低 | 排他を所有者の hash で分けた64個にしていたので、同じ枠に当たった別の人が Stripe への要求の間待つ | 直した（`f8164fd`）。所有者ごとの排他にし、使い終えたら消す。試験 `TestShopCheckout_OtherOwnersDoNotWait` |
| R5-5 | 低 | (a)「失敗」の一覧が部品 `error` でない独自の形。(b) 乱数の読み取りの失敗が記録で `kind=db`。(c) 作成の途中で接続が切れると補償できない | (a) 残した。部品 `error` は文字列だけを受けるので、一覧を入れるために同じクラスと `role="alert"`（`alert alert-warning`）で書いた。見た目と読み上げは部品と同じ。(b) 直した（`f8164fd`。種類 `internal` を足した）。(c) 設計どおり。DD-8 に1行足した |

- レビューの勧めで足した試験: 同じブラウザから同時に2回「決済へ進む」（`TestShopCheckout_DoubleClickMakesOne`）。
- 試験の差し替えの口（`TestHooks`）を製品のコードから呼ばないことを守る検査は、足していない（勧め。後で扱う）。
- 人が Stripe のテスト環境で確かめる項目（下の「未実施の検証」）に、レビューの勧めで次を足す: 最低額に届かない注文、住所を集めない受け取り方に送料の選択肢を付けた作成が通るか、送料0円の表示、`custom_text.submit` の長い文。
- 安全の点検: T-2・T-3・T-4・T-8・T-13・T-18・T-19・T-22・T-29 は効いている、T-9 は確かめられない（前段に移す。Q-35）、一覧に無い脅威と退行は無し、とされた。TASK-20 までこの版を単独で公開しない。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）だけ。OOP-CART-1 と同じ扱い。

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | review-brief-10 の R5-4: 別の人の「決済へ進む」は待たない | 2026-12-21 13:20 | `f8164fd` | `go test ./test/ -run 'TestShopCheckout_(DoubleClick｜OtherOwners｜RandomFailure)' -count=1 -race` | 通った |
| 当てはまらない | 全体 | 2026-12-21 13:20 | `f8164fd` | `go vet ./... && go test ./... -count=1` | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |

| 入れた誤り | 落ちた試験 |
|---|---|
| 排他をすべての所有者で1つにする | `TestShopCheckout_OtherOwnersDoNotWait` |
| 排他を取らない | `TestShopCheckout_DoubleClickMakesOne` |
| 乱数の失敗を `kind=db` にする | `TestShopCheckout_RandomFailureIsInternal` |
| 当てはまらない | TC-243・TC-244（Q-51・Q-52 の直し。実装の前に書き、49円の注文が決済の画面へ移る・文が1589文字のまま、で落ちることを確かめた） | 2026-12-21 18:55 | `9013e8a` | `go test ./test/ -run 'TestShopCheckout_(BelowMinimum｜LongDelivery)' -count=1` | 通った |
| 当てはまらない | 全体 | 2026-12-21 18:55 | `9013e8a` | `go vet ./... && go test ./... -count=1` | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |

| 入れた誤り（`9013e8a` の直し） | 落ちた試験 |
|---|---|
| 最低額の比べ方を「以下」にする（50円も止める） | `TestShopCheckout_BelowMinimumStops` |
| 文の上限を1000文字ゆるめる | `TestShopCheckout_LongDeliveryTextIsReplaced` |

- 住所の要らない受け取り方の文（受け取り方の説明）は置き換えない。説明の欄の上限は500文字（`shipping.go` の `maxDescriptionRunes`）なので、文は約560文字にサイトの URL と S-13 のパスを足した長さで、URL が極端に長くない限り1200文字に収まる（読んで導いた）。

### TASK-8 の直しの再レビュー（review-brief-11）の結果と扱い

Fable のレビュー（[review-brief-11.md](review-brief-11.md)、読んだ版 `d7bf573`）の判定は「直さずに進めてよい」（高・中は無し、低5件）。R5-1・R5-2・R5-4 と R5-5 の (b)(c) はふさがった、R5-3 は TASK-20 の終わりの条件に入った、R5-5 の (a) を残した根拠は成り立つ、とされた。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R6-1 | 低 | 同じ所有者の2つ目以降の要求は、前の要求が終わるまで上限なく待つ | 別の課題として切り出した（追跡先 TASK-20 の終わりの条件。成功条件は、排他を取れない要求が待たずに文を返し、試験があること） |
| R6-2 | 低 | 最低額50円は精算の口座が円のときの値。円以外で精算する口座では、50円〜その額の注文が Stripe に拒まれる | 別の課題として切り出した（追跡先 TASK-18 の `docs/deploy.md` の物販の節。成功条件は、精算の口座を円にすることが書かれていること） |
| R6-3 | 低 | 文の長さをコードポイントで数える。Stripe が UTF-16 の単位で数えるなら、絵文字を含む目安で超えうる。置き換えた後の長さは保証しない。1200・1201 文字の試験が無い | 残した。普通の値では届かない（目安は200文字、説明は500文字）。人が Stripe のテスト環境で確かめる項目に入れる |
| R6-4 | 低 | 「失敗」の並びが SCR-3 と実装で違う（最低額の位置） | 直した。SCR-3 の並びを実装に合わせた（同意の後、計算し直したの前） |
| R6-5 | 低 | (a) TC-243 と DD-5 の `below_minimum` を AC-29 に結んだが、AC-29 は最低額で止めることを含まない。(b) SCR-3 の「部品 `error` に」が実装と違う | (b) 直した（SCR-3 の文を実装の形に）。(a) 人に問い（Q-53）、AC-29 に最低額で止めることの文を足した |

- 安全の点検: T-13・T-18 は効いている、T-9 は確かめられない（前段に移す決定のまま。別の所有者を待たせる道は無くなった）、ほかの行は前回と同じ、一覧に無い脅威と退行は無し、とされた。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）だけ。OOP-CART-1 と同じ扱い。


### 完了前の監査（TASK-8。2026-12-21）

`dev-completion-audit`（`99e361c`。監査の前に取り直した）で、レビューの一巡（review-brief-10・11）を終えた TASK-8 を、人の最終確認に回してよいかを監査した。開始と終了の控え: どちらも `3081b03` と、作業ツリーに変更なし（`git status --short` が空）。監視した範囲: `features/shop/`、`internal/web/`、`test/`（`test/browser/` を含む）、`docs/domain/shop.md`、`docs/components.md`、`README.md`、`docs/plans/shop/`。道: 通常の道（作業の一覧と追跡表がある）。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 画面の設計の採り直し: `screens.md` の承認の状態は「Q-49 で採り直した版 `a4e72f6`」のままで、その後に SCR-3 の「失敗」を直している（`9013e8a`: 最低額の文。文そのものは Q-52 で人が採った。`aae18fc`: 「失敗」の並びと、部品 `error` と同じ形の注意書きにすること。review-brief-11 の R6-4・R6-5 の (b)）。人に採り直してもらい、承認の状態を書き直す。
2. 人が Stripe のテスト環境で決済の画面を確かめる（TASK-8 の終わりの条件。AC-25 の決め）。この環境からは Stripe につなげない。項目は上の「未実施の検証」の行。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| TASK-8 の終わりの条件のうち、結んだケース（TC-23〜TC-244 の TASK-8 の行の分）が通る | `go vet ./... && go test ./... -count=1`（`3081b03` の作業ツリーと同じ中身の `9013e8a` の後、コードの変更は無い。`TestFetch_RealDialerBlocks` だけが前からの失敗）。review-brief-11 の担当も `d7bf573` の写しで同じ結果 | 2 |
| E2E-4・E2E-5 を `test/browser/` に足して通す | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -count=1`（2026-12-21 19:28、`3081b03`）で `TestCheckout_BackFromStripeChangesNothing`・`TestCheckout_RetryAfterStripeFails` が通った。`-run 'TestCheckout｜TestCartHTMX' -count=3` も全部通った | 1 |
| TC-189 の TASK-8 の部分（`number` の一意を外すと TC-88 が落ちる） | 上の「誤りを入れた版」の表（`c3413bb`。その後 `migration.sql` は変わっていない） | 2 |
| R4-1〜R4-3 の成功条件 | review-brief-10 の結果でふさがったとされ、その後の差分（`f8164fd`・`9013e8a`）は該当の所を変えていない。review-brief-11 も読んだ | 2 |
| 人が Stripe のテスト環境で決済の画面を確かめる | 未実施（この環境からつなげない） | 5 |
| 受入条件（TASK-8 の行の AC。AC-29 は Q-53 で文を足した版） | 道に応じた検査（作業に分けるときの検査は exit 0、道に応じた検査は exit 3。項目6・19 は道具が新しさを照らせない、20 は対象0件）。AC-25 は上の人の確認を待つ | 2（AC-25 は 5） |
| 差分の安全の点検 | review-brief-10・11 の結果に、拾った変更の一覧と DD-1 の行ごとの照らし合わせがある。最後（11）は `d7bf573` を読み、その後のコードの変更は無い（`aae18fc`・`3081b03` は文書だけ）。高・中の安全の指摘は無い | 2 |
| 人の決定待ち | `questions.md` に回答待ちは無い（Q-51〜Q-53 は確定） | 1 |
| 残った一時のもの | review-brief-10・11 の結果: Go のモジュールのキャッシュだけ。OOP-CART-1 の行（担当・追跡先・成功条件・消してよくなる条件あり） | 2 |

- 再実行で通った試験: `TestLendingHTMX_Requirements`（貸出の機能。全体の実行で1回落ち、`-count=3` では3回とも通った。物販の差分は貸出に触れていない）。成功に畳まず、ここに書く。前からの失敗: パスキーの2つの試験、`TestFetch_RealDialerBlocks`（TASK-6 の記録と同じ）。
- 残作業: 別の課題として切り出し済み: R5-3・R6-1（TASK-20 の終わりの条件）、R6-2（TASK-18）、V-1（TASK-20）。残したもの: V-2〜V-5、R5-5 の (a)、R6-3（扱いは上の表）。`TestHooks` を製品のコードから呼ばない検査（review-brief-10 の勧め）は、担当・追跡先が無いので、下の方針外の課題に行を足す。
- TASK-20 が終わるまで、この版を単独で公開しない（V-1、T-29 の始め直しの部分）。

| 識別子 | 見つけた所 | 方針との関係 | 影響 | 状態 | 担当 | 追跡先 | 回収の時期 | 成功条件 | 見直すきっかけ |
|---|---|---|---|---|---|---|---|---|---|
| OOP-CKO-1 | review-brief-10 の結果の「試験（観点5・6）」 | 改善の候補 | 試験の差し替えの口 `TestHooks` が書き出されているので、製品のコードから呼ぶ変更が入っても試験が気づかない | 終わり（`ca800ed`。`TestShopRestart_TestHooksOnlyFromTests`） | TASK-20 の実装の担当 | TASK-20 | TASK-20 の実装の時 | `SetTestHooks` を呼ぶ所が `_test.go` だけであることを確かめる検査が `test/` にあり、通る | `TestHooks` の欄を足すとき |

### 完了前の監査のやり直し（TASK-8。2026-12-21）

手順1: 依頼者が SCR-3 を採り直した（Q-54。承認の状態を書き直した）。手順2（人が Stripe のテスト環境で確かめる）は残る。判定: **条件付き**のまま（手順2だけ）。依頼者は「TASK-20に進めて」と答えたので、TASK-8 の状態は「進行中」のまま、人の確認を待ちながら TASK-20 に進む。

## TASK-20 決済の始め直しと補償

依頼者の「いいよ、TASK-20に進めて」（2026-12-21）で始めた。承認境界3（Stripe への通信）は設計で人が採ったもの（DD-8 の手順2の終了と状態の読み取り）。`go.mod`・保存の表と列・CSS/JS は変えていない。

### テストする境界

- HTTP の試験（`test/shop_restart_test.go`）: `POST /cart/checkout` の応答、偽の Stripe（TASK-8 のもの。決済の画面の状態、終了の要求、状態を読む要求を足した）が受けた要求の数、DB の決済待ちの注文、ログの出来事の行。
- ブラウザの試験（`test/browser/checkout_test.go`）: E2E-6。偽の決済の画面に「支払う」と期限切れの表示を足した。支払いの通知の受け口は TASK-9 なので、支払いは偽の Stripe の状態だけを変える。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-78・TC-79・TC-80・TC-81 と R6-1 | 2026-12-21 19:50 | `ca800ed` | `go test ./test/ -run TestShopRestart -count=1` | 通った。実装の前は5つが正しい理由で落ちた（TC-78: 200 の画面、TC-79: 確認中の文が無く作成の要求も終了の要求も無い、TC-80: 状態を読む要求が0回、TC-81: 片方が 200、R6-1: 待って 303） |
| 当てはまらない | TC-82・TC-191・TC-192・TC-200 | 2026-12-21 19:50 | `ca800ed` | 同上 | 通った。実装の前から通った（TC-82・TC-200 は決済待ちが無いときの道、TC-191・TC-192 は TASK-8 の補償で既に満たしていた） |
| 当てはまらない | E2E-6 | 2026-12-21 19:50 | `ca800ed` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestCartHTMX' -count=2` | 通った。実装の前の版では、戻ってもう一度押した後に2つ目の決済の画面へ移らずに落ちた |
| 当てはまらない | OOP-CKO-1（`SetTestHooks` を呼ぶのは試験だけ） | 2026-12-21 19:50 | `ca800ed` | `go test ./test/ -run TestShopRestart_TestHooksOnlyFromTests -count=1` | 通った |
| 当てはまらない | 全体 | 2026-12-21 19:50 | `ca800ed` | `go vet ./... && go test ./... -count=1` | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |

- TASK-8 で足した2つの試験（決済待ちがあれば作らない、同時の2回で作成1回）は、TASK-20 の振る舞い（TC-78・TC-81）と食い違うので、TC-78・TC-81 の試験に置き換えた。
- E2E-6 の「偽の Stripe に終了の要求が1回」は、終わらせた数で数えた。支払い済みの画面にも終了の要求は送られ、拒まれる（DD-8 の手順2のとおり）。
- R6-1 の直し方は、待たずに返すのでなく、待つ時間に上限（3秒）を付けた。TC-81（2つのタブを1つずつ処理し、作成の要求が2回）と両立させるため。上限を超えたら `checkout_unavailable`（503）。

### 誤りを入れた版

| 入れた誤り | 落ちた試験 |
|---|---|
| 前の画面が支払い済みでも作る | `TestShopRestart_PaidPreviousStops` |
| 前の注文を消さない | `TestShopRestart_ExpiresThePrevious` |
| 状態が期限切れでも止める | `TestShopRestart_UnclearPrevious` |
| 待つ時間の上限を外す | `TestShopRestart_BusyOwnerDoesNotWait` |
| 前の画面を終わらせない | `TestShopRestart_ExpiresThePrevious`・`TestShopRestart_TwoTabs` |

- 等価として外した誤り: `DeletePendingOrder` の所有者の条件を外す（注文番号は一意なので、消す行は変わらない）。

### 未実施の検証

- 独立したレビュー。
- 人が Stripe のテスト環境で、支払い済みの決済の画面に終了の要求を送ったときの応答（PS-38 の拒否）と、終了の応答の形（`id` と `status`）を確かめる（TASK-8 の項目に足す）。

### TASK-20 のレビュー（review-brief-12）の結果と扱い

Fable のレビュー（[review-brief-12.md](review-brief-12.md)、読んだ版 `5ac6acb`）の判定は「直してから進める」（高は無し、中1件、低4件）。R5-3・R6-1 はふさがった、とされた。この一巡（TASK-20）の変更要求は1回目。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R7-1 | 中 | 前の画面を終わらせる要求が 200 なら、応答の中身を見ずに終わったとして前の注文を消し、新しく作る（DD-8 の手順2は `status` が `expired` のときだけ）。状態を読む側も識別子を確かめない | 直した（`32db792`）。終了の応答の識別子と `expired` を確かめ、違えば状態を読む道へ回す。読んだ応答の識別子も確かめる。試験 `TestShopRestart_ExpireAnswerMustSayExpired`（5件） |
| R7-2 | 低 | 待ち3秒＋終了5秒＋読む5秒＋作成5秒で、書き込みの時間切れ15秒を超える道がある | 直した（`32db792`）。排他を取った後の全体に10秒の期限を掛けた（DD-8 の手順1）。試験 `TestShopRestart_OneDeadlineForAll` |
| R7-3 | 低 | 前の注文を消す文は消えた行の数を見ない。支払いの反映（後の作業）と並んだときの試験が無い | 別の課題として切り出した（追跡先 TASK-9 の終わりの条件。成功条件は、終了が成功した直後に反映が入る並びの試験があり、通ること） |
| R7-4 | 低 | 「お支払いの確認中」は、支払いの通知の受け口（TASK-9）ができるまで解けない | 残した。TASK-9 までこの版を単独で公開しない（これまでと同じ注意） |
| R7-5 | 低 | 偽の Stripe に「成功だが中身が違う」応答を作る口が無い | 直した（`32db792`。終了と状態を読む応答の本文を差し替える口） |

- E2E-6 の「終了の要求が1回」の数え方（終わらせた数で数えた）は、原典の文と違うので、依頼者に問う（Q-55）。
- 安全の点検: T-13 は R7-1 の所だけ効いていない、とされた（直した）。T-4・T-18・T-19 は効いている、T-9 は確かめられない（前段に移す決定のまま）、一覧に無い脅威と退行は無し。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）だけ。OOP-CART-1 と同じ扱い。

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | R7-1・R7-2 | 2026-12-21 19:58 | `32db792` | `go test ./test/ -run 'TestShopRestart｜TestShopCheckout' -count=1` | 通った。R7-1 の試験は直す前に4件が 303（作り直した）で落ちた |
| 当てはまらない | 全体とブラウザ | 2026-12-21 19:58 | `32db792` | `go vet ./... && go test ./... -count=1`、`cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestCartHTMX' -count=1` | `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザは通った |

| 入れた誤り | 落ちた試験 |
|---|---|
| 全体の期限を1時間延ばす | `TestShopRestart_OneDeadlineForAll` |
| 終了の応答の識別子を見ない | `TestShopRestart_ExpireAnswerMustSayExpired` |
| 終了の応答の状態を見ない | 同上 |
| 読んだ応答の識別子を見ない | 同上 |

### TASK-20 の直しの再レビュー（review-brief-13）の結果と扱い

Fable のレビュー（[review-brief-13.md](review-brief-13.md)、読んだ版 `6e26127`）の判定は「直さずに進めてよい」（高・中は無し、低3件）。R7-1・R7-2・R7-5 はふさがった、R7-3 は TASK-9 の終わりの条件に入った、R7-4 は扱いのまま、とされた。Q-55 は「直してよい」との見立て（決めるのは依頼者）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R8-1 | 低 | 保存が期限で失敗した後の補償は期限の外で最長5秒かかり、応答までが15秒を超えうる（注文は残らず、画面は終わらせてある。害は応答が届かないことだけ） | 残した。補償を応答の後に回すのは、後で非同期の仕組み（DD-7）を作るときに見直す |
| R8-2 | 低 | DB の処理が期限で失敗すると、記録の種類が `db` になる | 直した（期限切れを見分けて `timeout`）。試験 `TestShopRestart_DeadlineInStoreIsTimeout`（直す前は `kind=db` で落ちた）。始めのカートの読み込みが期限で失敗したときの素の 500 は残した（DB の読み込みは速く、まず起きない） |
| R8-3 | 低 | 期限の試験の時間の幅が狭く、負荷の高い環境で別の道に入って落ちうる | 直した（期限 1.5 秒、遅れ 1 秒ずつ） |

- 人が Stripe のテスト環境で確かめる項目に、終了の要求の応答の形（`id` と `status` が今の読み方で読めること）を足す（レビューの勧め）。
- 安全の点検: T-13 は効いている、T-4・T-18・T-19 は効いている、T-9 は確かめられない（前段に移す決定のまま）、一覧に無い脅威と退行は無し、とされた。
- 残った一時のもの: レビュー担当の Go のモジュールのキャッシュ（`/root/go/pkg/mod`）だけ。OOP-CART-1 と同じ扱い。
- 全体の試験（`go vet ./... && go test ./... -count=1`、2026-12-21 20:05）は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。

### E2E-6 の数え方（Q-55）

依頼者が期待結果の直しを採った（「いいよ」、2026-12-21）。[acceptance.md](acceptance.md) の E2E-6 を直し、ブラウザの試験に終了の要求の数（2回）の確認を足した。

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | E2E-6 | 2026-12-21 20:07 | `ca52ef2` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run TestCheckout -count=3` | 通った |
| 当てはまらない | 全体 | 2026-12-21 20:08 | `ca52ef2` | `go vet ./... && go test ./... -count=1` | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |

### 完了前の監査（TASK-20。2026-12-21）

`dev-completion-audit`（`99e361c`。監査の前に取り直した）で、レビューの一巡（review-brief-12・13）を終えた TASK-20 を監査した。実装した側が監査した（独立した監査ではない）。開始と終了の控え: どちらも `ca52ef2` と、作業ツリーに変更なし（この記録を書く前）。監視した範囲: `features/shop/`、`internal/web/`、`test/`（`test/browser/` を含む）、`docs/domain/shop.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 最後のレビュー（`6e26127`）の後のコードの変更を、独立した担当が読む。対象は `ceab2ee`（失敗の記録の種類に `timeout` の場合分けを足した3行と、試験）と `ca52ef2`（E2E-6 の試験）。差分の安全の点検が最後の変更より古いため。
2. 人が Stripe のテスト環境で、支払い済みの画面への終了の要求の拒否と、終了の応答の形を確かめる（TASK-8 の確認と一緒に行う）。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| 結んだケース TC-78〜TC-82・TC-191・TC-192・TC-200 | `go test ./test/ -run 'TestShopRestart｜TestShopCheckout｜TestDomain' -count=1`（2026-12-21 20:07、`b2171b7`。その後コードは変わっていない）で全部通った | 1 |
| E2E-6 | 上の表 | 1 |
| 期限を過ぎた決済待ちで詰まらない（R5-3） | TC-80 の (1) の試験と、review-brief-12 の結果でふさがったとされたこと | 1 |
| 2つ目の要求が待ち続けない（R6-1） | `TestShopRestart_BusyOwnerDoesNotWait`。終わりの条件の文は「待たずに」だが、TC-81 と両立させるため、待つ時間に3秒の上限を付けた（依頼者に伝えた） | 1 |
| 受入条件 AC-61 の4つの文 | 2回押す・戻って押す: TC-78・E2E-6。支払い済み: TC-79・E2E-6。確かめられない: TC-80。2つのタブ: TC-81 | 1（偽の Stripe。本物との差は手順2） |
| 差分の安全の点検 | review-brief-12・13 の結果。高・中の指摘は残っていない。`ceab2ee`・`ca52ef2` は読まれていない | 3（手順1） |
| 人の決定待ち | `questions.md` に回答待ちは無い | 1 |
| 残った一時のもの | Go のモジュールのキャッシュだけ。OOP-CART-1 の行 | 2 |

- 残作業: 別の課題として切り出し済み: R7-3（TASK-9 の終わりの条件）。残したもの: R7-4（TASK-9 まで単独で公開しない）、R8-1、始めのカートの読み込みが期限で失敗したときの 500。OOP-CKO-1 は `TestShopRestart_TestHooksOnlyFromTests` で閉じた。
- 実施しなかったこと: 本物の Stripe での確認、規模の判定のやり直し。

## TASK-9 Stripe の通知の受け口と支払い済みへの反映

依頼者の「いいよ、TASK-9の実装に進めて」（2026-12-21）で始めた。使ったスキルは `dev-test-first`・`dev-diff-check`（`99e361c`。取り直した）。承認境界2（受けた出来事の記録 `shop_stripe_events`）と3（Stripe からの読み直し）は、設計で人が採ったもの（DD-4、DD-6、DD-8）。表は TASK-1 で作ってあり、`go.mod`・保存の表と列・CSS/JS・セキュリティヘッダーは変えていない。

### テストする境界

- HTTP の試験（`test/shop_webhook_test.go`）: 署名を付けた `POST /shop/stripe/webhook` の応答、偽の Stripe が受けた読み直しの要求、DB の注文・カート・出来事の記録、ログの行、偽の運営者への通知の送り先が受けた本文、`backup` の複製。
- 単体の試験: 都道府県の読み取りと要確認の判断（`features/shop/order_test.go`）、Core の本文の上限つきの登録（`internal/web/maxbytes_test.go`）。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-92・TC-93・TC-95〜TC-99・TC-105・TC-107〜TC-111・TC-181・TC-182 の TASK-9 の部分 | 2026-12-21 20:32 | `76923bd` | `go test ./test/ -run 'TestShopWebhook｜TestShopCanary' -count=1`（全体の実行の中） | 通った。実装の前は、経路が無く 403 が返って落ちた |
| 当てはまらない | R7-3 | 2026-12-21 20:32 | `76923bd` | `go test ./test/ -run TestShopRestart_PaidAfterExpire -count=1`（同上） | 通った。受け口だけを作って始め直しを直す前は、決済の画面を2つ作り、確認中の文が出ずに落ちた |
| 当てはまらない | J-5（出来事の記録の削除） | 2026-12-21 20:32 | `76923bd` | `go test ./test/ -run TestShopPurge -count=1`（同上） | 通った |
| 当てはまらない | 同時の要求の競合 | 2026-12-21 | `76923bd` の前（受け口と始め直しは同じ。後から、記録に出す出来事の識別子の形の制限を足した） | `go test -race ./test/ -run 'TestShopWebhook｜PaidAfterExpire' -count=2` | 通った |
| 当てはまらない | 全体 | 2026-12-21 20:32 | `76923bd` | `go vet ./...` と `go test ./... -count=1`（`test/` は2つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | ブラウザ | 2026-12-21 | `76923bd` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestCartHTMX' -count=1` | 通った |

- テストケース表にまだ無い: `TestShopWebhook_AcceptsFiveMinutesAhead`（TC-93 の先の側の境界）、`TestShopWebhook_StrangeMarkIsNotLogged`、`TestShopRestart_PaidAfterExpire`（R7-3）、`TestShopPurge_StripeEvents`（J-5）、`TestPrefectureCode`、`TestIsolatedMux_HandleLimited`。
- 後の作業で通す部分: TC-92・TC-106 の一覧と詳細の表示（TASK-11）、TC-95・TC-96 の承諾等の通知の行（TASK-15）、TC-181・TC-182 の残りの流れと出来事。
- TC-97 の「運営者への通知2件」は、1分の間に続いたので「2件」と書いた1通で確かめた（MSG-3 の決まり）。

### 誤りを入れた版（`dev-test-first` の手順3a）

`76923bd` の前の版の写しで、1つずつ入れて確かめた。

| 入れた誤り | 落ちた試験 |
|---|---|
| 署名を長さだけで比べる | `TestShopWebhook_RejectsBadSignature` |
| 先の時刻を拒まない | 同上 |
| 読み直した `payment_status` を見ない | `TestShopWebhook_TrustsOnlyTheRead` |
| 決済待ちでない注文も支払い済みにする | `TestShopWebhook_SameSessionOtherEvent`・`TestShopWebhook_ConcurrentDeliveries` |
| 届け先の都道府県を読めないときに要確認にしない | `TestShopWebhook_ReviewMark` |

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

| 番号 | 重大度 | 所在 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 中 | `webhook.go` の 500 の道 | 期待: DD-9 で失敗の段と種類が分かる。実際: DD-9 に 500 の出来事が無い | L-16 `shop webhook failed` を足した。人が採った（Q-56。2026-12-21） |
| V-2 | 低 | `prefectures` と Stripe の `state` | 期待: 都道府県を照らし合わせる。実際: 日本の書き方が仕様に無い（PS-47） | 3つの書き方を読み、読めなければ要確認にする。本物で確かめる（下の「未実施の検証」） |
| V-3 | 低 | 始め直しで、反映が間に入ったときの画面 | 文は「確認できると、このカートは空になります」だが、カートは既に空 | 残した。まれな並びで、支払いが済んだことは正しく伝わる |
| V-4 | 低 | `shop order paid` の `mail` | いつも false | 承諾等の通知を作る TASK-15 で値を入れる |

### 未実施の検証

- 独立したレビュー。TASK-20 の監査の手順1（`ceab2ee`・`ca52ef2`）もこのレビューに含める（依頼者が採った）。
- 人が Stripe のテスト環境で確かめる項目に足す: 支払い完了の通知が届いて支払い済みになること、日本の届け先の `state` の書き方（読めないと、住所の要る注文の全部に要確認の印が付く）。
- `checkout.session.expired` の通知と、受け口が止まっていた間の支払いの拾い直し（J-2）は TASK-10。それまでは、Stripe の再送（本番で3日まで）が終わるまで受け口が止まると、支払いが反映されない。

### TASK-9 のレビュー（review-brief-14）の結果と扱い

Fable のレビュー（[review-brief-14.md](review-brief-14.md)、読んだ版 `366965a`）の判定は「直さずに進めてよい」（高・中は無し、低5件、人に決めてもらう問い1件）。R7-3・R8-2・R8-3 はふさがった。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、受け口の試験の `-race` を流した。ブラウザの試験は、レビュー担当の環境では Chrome が起動せず未実施（担当の環境では通っている。上の表）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| P-1 | 問い | 決済の画面を開いた後にカートへ足した商品も、支払いの反映で消える | 人に聞く（Q-57） |
| R9-1 | 低 | 同じ Stripe のアカウントを、このキットのほかのサイトと共有すると、相手の支払いのたびに「注文の無い支払い」が届く | 文書に書く（TASK-18 の行に足した）。注文番号の形で分ける案は採らない: 接頭辞の既定がどのサイトも同じなので効かないことが多く、接頭辞を変えた直後の本当の「注文の無い支払い」を知らせなくなる |
| R9-2 | 低 | 本物の `state` の書き方が未確認で、読めなければ要確認の印が多く付く | 人がテスト環境で確かめる項目に入っている。運営者向けの説明を TASK-18 の行に足した |
| R9-3 | 低 | TC-181 の試験は、運営者への通知の本文を見ていない | 直さない。通知の本文は `TestShopWebhook_NotifiesNewOrders` が、届け先の氏名・都道府県・市区町村・メールアドレスが無いことを確かめている（TC-108） |
| R9-4 | 低 | `shop sweep` が、消した数が0でも1時間ごとに出る | 残した。DD-9 の L-13 のとおり。片づけの種類が増える TASK-10 で、出し方を決める（TASK-10 の行に足した） |
| R9-5 | 低 | 支払い方法を足すと、後から支払いが知らされるものが反映されない | DD-4 の未確認に書いた。今はカードだけ |

- 安全の点検: T-1・T-5・T-8・T-10・T-12・T-13・T-14・T-25 は効いている、T-9 は確かめられない（前段に移す決定のまま）、一覧に無い脅威と退行は無し、とされた。
- 残った一時のもの: Go のモジュールのキャッシュだけ。OOP-CART-1 と同じ扱い。
- TASK-20 の完了前の監査の手順1（`ceab2ee`・`ca52ef2` を独立した担当が読む）は、このレビューで済んだ。TASK-20 に残るのは手順2（人が Stripe のテスト環境で確かめる）だけ。
- TASK-9 の完了前の監査は、Q-57 の回答で実装が変わりうるので、回答の後に行う。

### 支払いの反映でカートから減らす範囲の直し（Q-57。2026-12-21）

依頼者の「いいよ、注文した分だけ減らす案で進めて」で直した。SHOP-INV-27・AC-28・EV-1・TC-103・DD-4・DD-6・DD-7・DD-8 の文を合わせ、TC-245・TC-246 を足した。保存の表と列は変えていない。

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-245・TC-246 | 2026-12-21 21:17 | `446d9ae` | `go test ./test/ -run 'TestShopWebhook_KeepsWhatWasNotOrdered｜TestShopCheckout_PaidDuringNextCheckout' -count=1`（全体の実行の中） | 通った。直す前は、カートが空になって両方落ちた |
| 当てはまらない | 全体 | 2026-12-21 21:17 | `446d9ae` | `go vet ./...` と `go test ./... -count=1`（`test/` は2つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | ブラウザ | 2026-12-21 21:17 | `446d9ae` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestCartHTMX' -count=1` | 通った |

| 入れた誤り | 落ちた試験 |
|---|---|
| 注文と同じ数の行を消さない | `TestShopWebhook_CompletedMarksPaid` ほか（行の数の制約で保存に失敗する） |
| 数を減らすとき、所有者で絞らない | `TestShopWebhook_CompletedMarksPaid`・`TestShopWebhook_KeepsWhatWasNotOrdered` |

- 「お支払いの確認中」の文が合わなくなるので変えた。人に採ってもらう（Q-58）。V-3（既に反映されていたときの文のずれ）も、この文で小さくなった。
- 形式モデル（`models/Checkout.tla`）の `CartCheck` は「カートが空でないこと」を確かめる形で、支払いでカートが空になる前提。実装は、行の集まりと数が見積もりと同じことを確かめる。注文した行は支払いで必ず減るか消えるので、見積もりに注文した商品が残っていれば止まる。モデルは直していない（TC-246 で確かめた）。

### TASK-9 の直しの再レビュー（review-brief-15）の結果と扱い

Fable のレビュー（[review-brief-15.md](review-brief-15.md)、読んだ版 `743c3fa`）の判定は「直さずに進めてよい」（高・中は無し、低4件、人に決めてもらう問いは無し）。P-1 は回答どおりで、減らす形にしても二重の注文の守りは弱まらないとされた。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、受け口・始め直し・TC-246 の `-race` を流した。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R10-1 | 低 | SCR-3 に前の言い回し「カートは空」が残っている | 直した |
| R10-2 | 低 | 「お支払いの確認中」の新しい文が、Q-58 の回答待ちのまま実装に入っている | 回答待ちの文で実装した。違う回答なら文だけを直す |
| R10-3 | 低 | 形式モデルと今の実装の違いが、モデルを根拠に挙げる文書に書かれていない | `models/README.md` と DD-8 に書いた。モデルの直しと再検査はしていない |
| R10-4 | 低 | TC-246 の試験の状態の作り方が、実際の経路と違うことが読み取れない | 試験のコメントに書いた |

- 安全の点検: T-4・T-12・T-13 は効いている、一覧に無い脅威と退行は無し、とされた。
- 残った一時のもの: Go のモジュールのキャッシュだけ。OOP-CART-1 と同じ扱い。
- 試験のコメントを直した後の確かめ（2026-12-21）: `go vet ./test` と `go test ./test/ -run 'TestShopCheckout_PaidDuring｜TestDomain' -count=1` が通った。

### 完了前の監査（TASK-9。2026-12-21）

`dev-completion-audit`（`99e361c`。監査の前に取り直した）で監査した。実装した側が監査した（独立した監査ではない）。控え: 開始は `db09fb5` で作業ツリーに変更なし。監査の間に変えたのは、上の R10-1・R10-3・R10-4 の文書とコメントだけ（実装は `446d9ae` から変わっていない）。監視した範囲: `features/shop/`、`internal/web/`、`internal/notify/`、`test/`、`docs/domain/`、`docs/data-inventory.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 人が Q-58 の文（SCR-3 の「お支払いの確認中」）を採る。
2. 人が Stripe のテスト環境で、支払い完了の通知が届いて支払い済みになることと、日本の届け先の `state` の書き方を確かめる（TASK-8・TASK-20 の確認と一緒に行う）。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| AC-31（一覧の表示は TASK-11） | TC-92・TC-111。全体の試験（21:17、`446d9ae`） | 2（偽の Stripe。本物との差は手順2） |
| AC-32 | TC-93、`TestShopWebhook_AcceptsFiveMinutesAhead` | 2 |
| AC-33（メールの行は TASK-15） | TC-95・TC-96・TC-97 | 2 |
| AC-36（一覧の表示は TASK-11） | TC-105、要確認の印の試験 | 2（`state` の本物の書き方は手順2） |
| AC-43・AC-71・AC-85 | TC-107〜TC-111 | 2 |
| AC-28（カートから減らす部分。完了の案内は TASK-10） | TC-245、TC-103 に当たる `TestShopWebhook_CompletedMarksPaid` | 2 |
| AC-61（始め直しとの重なり） | TC-246、`TestShopRestart_PaidAfterExpire` | 2 |
| TC-98・TC-99・TC-181・TC-182 の TASK-9 の部分、J-5 | 全体の試験（21:17、`446d9ae`） | 2 |
| 差分の安全の点検 | review-brief-14・15 の結果。最後の実装の変更 `446d9ae` より後。高・中は無し | 2 |
| 人の決定待ち | Q-58 | 手順1 |

- 残作業: 別の課題として切り出し済み: R9-1・R9-2（TASK-18）、R9-4（TASK-10）、一覧の表示（TASK-11）、承諾等の通知の行（TASK-15）。残したもの: 形式モデルの再検査（R10-3）、R9-5（支払い方法を足すとき）。
- 確定の候補にするパス: `366965a` までと `db09fb5` までの差分のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe での確認、形式モデルの再検査、支払いの反映の後のカートの画面をブラウザで見ること。

監査の手順1: 依頼者が Q-58 の文を採った（2026-12-21）。判定は**条件付き**のまま（残りは手順2の、Stripe のテスト環境での確認だけ）。TASK-9 の状態は「進行中」のまま、人の確認を待ちながら TASK-10 に進む。

## TASK-10 完了の案内、期限切れの注文、所有者との結びつきを外す

依頼者の「いいよ、Cookieの期限は延ばす案で、TASK-10に進めて」（2026-12-21）で始めた。使ったスキルは `dev-test-first`・`dev-async-execution-design`（増えた観点の照らし合わせ）・`dev-diff-check`（`fca21fb`。取り直した）。承認境界3（J-2 の Stripe への照会）は、設計で人が採ったもの（DD-7、DD-8）。`go.mod`・保存の表と列・CSS/JS・セキュリティヘッダーは変えていない。索引を1つ足した（`idx_shop_orders_linked`）。

### テストする境界

- HTTP の試験（`test/shop_thanks_test.go`）: `GET /shop/thanks` の応答、期限切れの通知の応答、`Purge` の後の DB の注文・カート・結びつき、偽の Stripe が受けた照会の数、ログの行。物販の時計を進めて境界を確かめる。
- ブラウザの試験: 偽の Stripe で支払って戻ったとき、`SameSite=Lax` の Cookie が送られて番号が出ること。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-18・TC-59・TC-94・TC-100・TC-101・TC-102・TC-104・TC-112・TC-113・TC-195・TC-203、TC-103（TASK-9 の試験）、TC-182 の L-6・L-13、E2E-7（一覧の表示を除く） | 2026-12-21 | `ea6980c` | `go test ./test ./features/shop -count=1` | 通った。実装の前は、完了の案内が 404、期限切れの通知が何もしない、片づけが照会しないことで落ちた |
| 当てはまらない | 同時の要求の競合 | 2026-12-21 | `ea6980c` | `go test -race ./test -run 'TestShopThanks｜TestShopSweep｜TestShopWebhook｜TestShopRestart｜TestDomain' -count=1` | 通った |
| 当てはまらない | 全体 | 2026-12-21 | `ea6980c` の前（後の変更は、試験の確かめの追加と文書だけ） | `go vet ./...` と `go test ./... -count=1`（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | ブラウザ | 2026-12-21 | 同上 | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestCartHTMX｜TestAdminScreenshots' -count=1`（2回に分けた） | 通った。完了の案内の写しのうち、宅配便（360px）・手渡し（1100px）・番号を出せない（1100px）の3枚を目で見て、崩れは無かった |

- テストケース表にまだ無い: `TestShopThanks_DeliveryFlow`（メールの設定と同意の組）、`TestShopThanks_DatabaseFailure`、`TestShopSweep_StopsOnSharedFailure`、`TestShopSweep_StoreFailure`、`TestShopSweep_TwentyAtATime` の「先頭の20件を照会できない」、`TestShopSweep_KeepsWhatItCannotRead` の「まだ開いている」「終わったが未払い」、`TestCheckout_ReturnShowsThanks`（ブラウザ）。
- 変えた試験: `TestShopPurge_StripeEvents` は、何も無い回に `shop sweep` を出さないことに合わせた（R9-4 の決め）。
- 後の作業で通す部分: E2E-7・TC-100 の一覧の表示（TASK-11）、TC-101 の承諾等の通知の行（TASK-15）。

### 誤りを入れた版（`dev-test-first` の手順3a）

`ea6980c` の前の版の写しで、1つずつ入れて確かめ、元に戻ったことを差分で確かめた。

| 入れた誤り | 落ちた試験 |
|---|---|
| 完了の案内で所有者を見ない | `TestShopThanks_OthersSeeNothing` |
| 支払いからちょうど1日でも番号を出す | `TestShopThanks_LinkLastsOneDay` |
| 期限切れの通知なら、読んだ状態を見ずに消す | `TestShopWebhook_ExpiredKeepsTheRest` |
| 決済待ちでない注文も消す | 同上 |
| 片づけで、支払われたことを見ない | `TestShopSweep_RecoversMissedPayment` |
| 片づけで、終わっていない注文も消す | `TestShopSweep_KeepsWhatItCannotRead` |
| 期限ちょうどで照会する | `TestShopSweep_ExpiredOrders` |
| 結びつきを外す時刻を1秒ずらす | `TestShopThanks_LinkLastsOneDay` |
| 照会できない注文を後ろに回さない | `TestShopSweep_TwentyAtATime` |
| 鍵の誤りでも照会を続ける | `TestShopSweep_StopsOnSharedFailure` |

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

| 番号 | 重大度 | 所在 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | SCR-4 の受け取り方 | AC-63・AC-64 はどの受け取り方でも名前と説明を出すとし、SCR-4 は手渡しだけに書いていた | 受入条件に合わせた。人が採った（Q-60。2026-12-22） |
| V-2 | 低 | 完了の案内の「決済待ち」のほか | 支払いから1日の内に発送済み・キャンセルにしても、お礼と発送の案内を出す | 状態を変える操作がまだ無い。TASK-12 の行に足した |
| V-3 | 低 | 完了の案内の「お送りします」 | メールの送信は TASK-14・TASK-15 まで無いので、今はその文のとおりにならない | 残した。カートの同意の文も同じで、公開はメールの作業の後 |
| V-4 | 低 | `updated_at` | 決済待ちの注文では、最後に照会した時刻としても使う | 保持の日数（J-4）は終わった状態の注文だけが対象で、支払い済みにした時に書き直すので影響しない。DD-7 に書いた |
| V-5 | 低 | `shop sweep` | DD-9 は毎回1行 | 何も無い回は出さない。失敗があれば最初の失敗の種類を足す（R9-4 の決め。DD-9 を直した） |

### 未実施の検証

- 独立したレビュー、差分の安全の点検、完了前の監査。テストと実装は同じ担当が書いたので、同じ形の読み違えは独立したレビューに委ねる。
- 人が Stripe のテスト環境で確かめる項目に足す: 支払った後に完了の案内へ戻って番号が出ること、`checkout.session.expired` を受け口の設定に足して期限切れの注文が消えること。
- 形式モデルの再検査（J-2 の反映は、通知の受け口と同じ `MarkPaid` を通る）。

### TASK-10 のレビュー（review-brief-16）の結果と扱い

Fable のレビュー（[review-brief-16.md](review-brief-16.md)、読んだ版 `2854b1b`）の判定は「直さずに進めてよい」（高・中は無し、低5件、人に決めてもらう問い1件）。R9-4 はふさがったとされた。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、完了の案内・片づけ・期限切れの通知の `-race` を流した。ブラウザの試験は、その環境で起動せず未実施。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| P-1 | 問い | Stripe に「無い」と言われ続ける決済待ちの注文が残り、そのブラウザは決済へ進めない | 人が案A を採った（Q-61）。`5ea3be7` で直した |
| R11-1 | 低 | Stripe に届かない間に起動すると、受け付け始めるのが最長30秒遅れる | `3f658f4` で直した。届かない・時間切れは最初の1件でやめる |
| R11-2 | 低 | 支払う前に開くと「手続きは終わっています」と出る | 人が文を採った（Q-62）。`5ea3be7` で直した |
| R11-3 | 低 | 発送のお知らせの文が、注文の時でなく今の設定に従う | TASK-15 の行に足した |
| R11-4 | 低 | `shop sweep` の失敗が続いても、運営者への通知は無い | 通知の表に無いことを確かめた。見方を文書に書く（TASK-18 の行に足した） |
| R11-5 | 低 | 照会は1時間に20件まで | DD-7 に、溜まったときの見方を書いた |

- 直しの確かめ（2026-12-22、`3f658f4`）: `TestShopSweep_StopsWhenUnreachable` は、直す前は3件とも照会して落ち、直した後に通った。`go vet ./...` と全体の試験（3つに分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた。ブラウザの試験は流し直していない（変えたのは片づけだけ）。
- 安全の点検: T-1・T-4・T-5・T-12・T-20 は効いている、一覧に無い脅威と退行は無し、とされた。
- 残った一時のもの: Go のモジュールのキャッシュだけ。OOP-CART-1 と同じ扱い。
- 完了前の監査は、Q-61・Q-62 の回答で実装が変わりうるので、回答の後に行う。

### Stripe に無い注文を消すことと、確認中の文の直し（Q-61・Q-62。2026-12-22）

依頼者の「いいよ」で直した。`go.mod`・保存の表と列・外への通信の種類・CSS/JS・セキュリティヘッダーは変えていない。

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-247、TC-112 の文 | 2026-12-22 | `5ea3be7` | `go test ./test -run 'TestShopSweep_Missing｜TestShopThanks_OwnerSees' -count=1`（全体の実行の中） | 通った。直す前は、3日たっても注文が残り、前の文が出て落ちた |
| 当てはまらない | 全体 | 2026-12-22 | `5ea3be7` | `go vet ./...` と全体の試験（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | ブラウザ | 2026-12-22 | `5ea3be7` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run TestCheckout -count=1` | 通った |

- 誤りを入れた版（写しで1つずつ）: 3日を待たない、境界を1秒ずらす、404 のコードを見ない。3つとも `TestShopSweep_MissingForThreeDays` が落ちた。
- 偽の Stripe の、決済の画面が無いときの応答に `resource_missing` を足した（終了の要求の応答と同じ形）。本物の読み取りの応答がこのコードを返すことは、人が Stripe のテスト環境で確かめる項目に足す。違えば、注文は消えずに残る（安全な側）。
- 未実施: この直しの独立したレビューと差分の安全の点検（消す条件を足したので当たる）。完了前の監査はその後に行う。

### TASK-10 の直しの再レビュー（review-brief-17）の結果と扱い

Fable のレビュー（[review-brief-17.md](review-brief-17.md)、読んだ版 `3dde75d`）の判定は「直さずに進めてよい」（高・中は無し、低3件、人に決めてもらう問いは無し）。前回の指摘は、直しか扱いでよいとされた。レビュー担当は写しで `go vet`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、完了の案内・片づけ・期限切れの通知・始め直しの `-race` を流した。ブラウザの試験は、その環境で起動せず未実施。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R12-1 | 低 | 鍵を替えた後、消えるまでの間（最長3日と1時間ほど）は「長いときは1時間ほど」の文が合わない | 運用の文書に書く（TASK-18 の行に足した） |
| R12-2 | 低 | 本物の Stripe の「無い」の応答の形を確かめる | 人が Stripe のテスト環境で確かめる項目に、前の節で足してある |
| R12-3 | 低 | `via=missing` は運営者への通知の対象でない | 見方を運用の文書に書く（TASK-18 の行に足した） |

- 差分の安全の点検: 外された守り、退行、一覧に無い脅威は無し、とされた。
- 残った一時のもの: Go のモジュールのキャッシュだけ。OOP-CART-1 と同じ扱い。

### 完了前の監査（TASK-10。2026-12-22）

`dev-completion-audit`（`43ce950`。監査の前に取り直した）で監査した。実装した側が監査した（独立した監査ではない）。控え: 開始は `312e9dd` で作業ツリーに変更なし。監査の間に変えたのは、上の節の扱いと Q-63 の文書だけ（実装と試験は `5ea3be7` から変わっていない）。監視した範囲: `features/shop/`、`internal/web/`、`test/`、`docs/domain/`、`docs/data-inventory.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 人が Q-63（定期の片づけの記録と止め方）に答える。
2. 人が Stripe のテスト環境で確かめる: 支払った後に完了の案内へ戻って番号が出ること、`checkout.session.expired` の通知で期限切れの注文が消えること、無い決済の画面を読むと 404 と `resource_missing` が返ること（TASK-8・TASK-9・TASK-20 の確認と一緒に行う）。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| AC-28（完了の案内の部分） | TC-103・TC-104・TC-112、`TestCheckout_ReturnShowsThanks`。監査の中で流した（`312e9dd`） | 1（偽の Stripe。本物との差は手順2） |
| AC-34 | TC-94 | 1 |
| AC-35（一覧の表示は TASK-11） | E2E-7 の保存の側、TC-100・TC-101・TC-247 | 1（同上） |
| AC-63 | TC-18・TC-112・TC-113・TC-195 | 1 |
| AC-64 | TC-59 | 1 |
| TC-102・TC-203、TC-182 の L-6・L-13 | `TestShopSweep_TwentyAtATime`・`_StopsInTime`、`TestShopWebhook_ExpiredKeepsTheRest` ほか | 1 |
| 差分の安全の点検 | review-brief-16・17 の結果。最後の実装の変更 `5ea3be7` より後。高・中は無し | 2 |
| 人の決定待ち | Q-63 | 手順1 |

- 監査の中で流したもの: `go vet ./...`、`go test ./test -run 'TestShopThanks｜TestShopSweep｜TestShopWebhook｜TestShopPurge｜TestShopRestart｜TestDomain' -count=1`、ブラウザの `TestCheckout`。どれも通った。全体の試験は `5ea3be7` の記録（段2）。
- 指摘: 規模の判定（[sizing.md](sizing.md)）は、使い勝手とアクセシビリティの点検の作業が当たるかを書いていない。物販の全体を終える前（TASK-19 まで）に、規模の判定を見直して決める。
- 残作業: 別の課題として切り出し済み: 一覧の表示（TASK-11）、発送済み・キャンセルの完了の案内の文（TASK-12）、承諾等の通知の行と R11-3（TASK-15）、Cookie の期限（TASK-17）、R11-4・R12-1・R12-3（TASK-18）。残したもの: 形式モデルの再検査（R10-3 と同じ）。
- 確定の候補にするパス: `ddf0ee3` からの差分のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe での確認、形式モデルの再検査。

監査の手順1: 依頼者が Q-63 の3点を採った（2026-12-22）。判定は**条件付き**のまま（残りは手順2の、Stripe のテスト環境での確認だけ）。TASK-10 の状態は「進行中」のまま、人の確認を待ちながら TASK-11 に進む。

## TASK-11 注文の一覧と詳細（届け先の読み取り）

依頼者の「いいよ、3点とも採る、TASK-11に進めて」（2026-12-22）で始めた。使ったスキルは `dev-test-first`・`dev-diff-check`（`43ce950`。取り直した）。承認境界3（届け先の読み取り）は、設計で人が採ったもの（DD-8）。`go.mod`・保存の表と列・CSS/JS のファイル・セキュリティヘッダーは変えていない。`style.css` に部品 `table-stack` を足した。

### テストする境界

- HTTP の試験（`test/shop_orders_test.go`）: `GET /admin/shop/orders` と `GET /admin/shop/orders/{id}` の応答、偽の Stripe が受けた要求、ログの行。役割ごとのセッションで開く。
- ブラウザの試験: 支払いの通知の後に一覧から詳細へ進む流れ（E2E-11）と、画面の写し（横にはみ出さないかの確かめを含む）。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-85・TC-86・TC-106・TC-114・TC-115・TC-116・TC-121・TC-136、TC-92・TC-119・TC-120 の一覧と詳細の部分、TC-181 の詳細の流れ | 2026-12-22 | `9efe6c7` | `go test ./test -run 'TestShopOrders｜TestShopCanary' -count=1` | 通った。実装の前は、経路が無く 404 で落ちた。在庫品の目安の写しは、一覧と詳細の実装の後も落ち、`newOrder` を直して通った |
| 当てはまらない | 全体 | 2026-12-22 | `9efe6c7` | `go vet ./...` と `go test ./... -count=1`（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | 同時の要求の競合 | 2026-12-22 | `9efe6c7` | `-race` で `^TestShop(Orders｜Webhook｜Canary)` | 通った |
| 当てはまらない | E2E-11 とほかのブラウザの試験 | 2026-12-22 | `9efe6c7` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots' -count=1` | 通った。一覧（360px・1100px）、要確認の詳細（360px・1100px）、届け先を読めない詳細（1100px）を目で見た |

- テストケース表にまだ無い: `TestShopOrders_ListPages`、`TestShopOrders_DetailWithoutAddress`、`TestShopOrders_RolesSetting`、`TestShopOrders_StackedTablesKeepLabels`。
- E2E-11 は、初めは偽の Stripe の応答に注文番号（`metadata`）が無く、通知が反映されずに落ちた。試験の側の誤りで、偽の Stripe を直した。
- 後の作業で通す部分: 編集・送り直しの経路の役割の確かめ（TASK-12・TASK-16）、要確認を外す（TASK-12）、メールの状態（TASK-14〜16）。

### 誤りを入れた版（`dev-test-first` の手順3a）

コミットの前の版の写しで、1つずつ入れて確かめ、元に戻ったことを差分で確かめた。

| 入れた誤り | 落ちた試験 |
|---|---|
| 設定に関わらずサイト管理者に開く | `TestShopOrders_Roles` |
| ナビをいつもサイト管理者に出す | `TestShopOrders_Roles` |
| 決済待ちの注文を詳細で開ける | `TestShopOrders_PaidOrderAppears` |
| 印のある決済待ちの注文を一覧に出す | `TestShopOrders_ListAndFilter` |
| 手で知らせた注文も印とみなす | `TestShopOrders_ListAndFilter` |
| 応答の決済の画面の識別子を確かめない | `TestShopOrders_RecipientUnreadable`（初めは落ちず、試験の応答に住所を足して捉えた） |
| 住所が無くても読めたことにする | `TestShopOrders_RecipientUnreadable` |
| 手渡しの注文でも届け先の側を読む | `TestShopOrders_DetailWithoutAddress`（初めは落ちず、試験の応答に使わないはずの届け先を足して捉えた） |
| 地域が違っても同じとみなす | `TestShopOrders_ReviewComparesZones` |
| 読めない失敗を記録しない | `TestShopOrders_RecipientUnreadable` |
| 在庫品の目安を写さない | `TestShopOrders_LinesKeepTheOrderedValues` |
| 記録に決済の画面の識別子を足す | `TestShopOrders_RecipientUnreadable` |

選ばなかった分岐: 絞り込みの知らない値の 400、ページ送り、個口の見出し。どれも試験の期待が1つの値で、誤っても外へ情報が出ない。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

点検した版は `9efe6c7`、2026-12-22、差分を読んだ。照らした期待: AC-31・AC-36・AC-37・AC-38・AC-40・AC-41・AC-65・AC-73、SHOP-INV-28〜31・35、DD-3（役割の包み）・DD-5（`recipient_unreadable`・`forbidden`）・DD-8・DD-9（L-12）、SCR-7・SCR-8。置き場所・依存の向き・用語・責務・共通化・残り物と、受入条件・業務規則・横断の関心事・絞り込みのそろい方・設計の判断・既存の動き・テストを見た。状態遷移とイベントは、この作業に状態を変える経路が無いので見ていない。

| 番号 | 重大度 | 所在 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 中 | `newOrder` | SHOP-INV-30 は在庫品の目安も写すとする。TASK-8 の実装は写していなかった | 直した。直す前に作られた注文は、目安が空で「在庫品」とだけ出る（公開前なので、実際の注文は無い見込み） |
| V-2 | 低 | TC-116、DD-5 | 記録の段を `stripe_read` と書き、DD-9 の L-12（正本）の `detail` と違った | L-12 に合わせて実装し、TC-116 と DD-5 を直した。L-12 に実装と同じ `code` を足した |
| V-3 | 低 | SCR-7・SCR-8 の文 | 画面の設計に無い状態の文が要った | 担当が決め、人が採った（Q-64。2026-12-22）。都道府県が今読むと同じときの文は、何のための文か分からないと言われて変えた |
| V-4 | 低 | SCR-7 の狭い幅 | 表が横に流れてよいとしていたが、スマホで縦長になり見づらい（依頼者の指摘） | 1件1枚のカードにした（Q-64）。ほかの管理画面の表は変えていない |
| V-5 | 低 | `admin.go` の記録の出来事の名前 | 物販の管理画面の失敗は `shop settings failed` だけだった | 注文の画面も通るので `shop admin failed` に変えた |

### 未実施の検証

- 独立したレビュー、差分の安全の点検、完了前の監査。テストと実装は同じ担当が書いた。
- 読み上げのソフトでの、カードになった表の確かめ（見出しと項目名の `role` と文字は試験で確かめた）。スマホの実機での表示。
- 人が Stripe のテスト環境で確かめる項目に足す: 詳細に届け先と連絡先が出ること、手渡しの注文で連絡先が出ること。

### 要確認の文の直し（Q-64。2026-12-22）

印の付いた注文の都道府県が今読むと同じときの文を、Q-64 の回答の文に変えた。この場面の試験が無かったので、`TestShopOrders_ReviewComparesZones` に「支払いの時は読めず、今は読めて同じ」の組を足した。直す前は古い文が出て落ち、直した後に通った。`go vet ./...` と全体の試験（3つに分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた。ブラウザの試験は流し直していない（変えたのはこの文だけで、写しにこの場面は無い）。

### TASK-11 のレビュー（review-brief-18）の結果と扱い

Fable のレビュー（[review-brief-18.md](review-brief-18.md)、読んだ版 `9437c56`）の判定は「直さずに進めてよい」（高・中は無し、低7件、人に決めてもらう問いは無し）。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、`TestShopOrders` の `-race` を流し、長い中身の画面を360px・1100px で見た。キットのブラウザの試験は、その環境で起動せず未実施。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R13-1 | 低 | 届け先の名前が空のとき「—」になる。連絡先の名前を出す案 | 変えない。連絡先は支払った人で、受け取る人と違うことがあり、宛名として出すと誤って送りうる。Stripe のテスト環境で、届け先の名前が返ることを確かめる項目に足す |
| R13-2 | 低 | 住所の都道府県と市区町村の間に空白が入る | `61d863d` で直した。詰めてつなぐ。ローマ字か数字で終わる部分の後だけ空白を入れる |
| R13-3 | 低 | カードの項目名の幅がぎりぎりで、7文字以上は値に重なる | `61d863d` で直した。幅を 6.5em から 7em にし、6文字までと `docs/components.md` に書き、試験で確かめる |
| R13-4 | 低 | 要確認の注意書きに、どうすればよいかが無い | TASK-12 の行に足した（「要確認を外す」と一緒に足す） |
| R13-5 | 低 | 一覧の問い合わせが、絞り込む前に全部の注文の印と商品を数える | 残した。小さな店の件数では問題にならない。注文が数千件になって一覧が遅いと分かったら、絞り込みの後に数える形にする |
| R13-6 | 低 | 記録の名前 `shop settings failed` が残っていないか | リポジトリ全体を語で探し、残っていないことを確かめた（この記録の V-5 の説明だけ） |
| R13-7 | 低 | 文の直しの後、ブラウザの試験を流し直していない | `61d863d` の版で流し直し、通った |

- 直しの確かめ（2026-12-22、`61d863d`）: `TestShopOrders_AddressIsJoinedAsWritten` は、直す前は日本語の住所の2組で落ち、直した後に通った。`go vet ./...` と全体の試験（3つに分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた。ブラウザの試験（`TestCheckout`・`TestLayout`・`TestCartHTMX`・`TestAdminScreenshots`）は通り、詳細の360px の写しを目で見た。
- 安全の点検: T-5・T-6・T-11・T-15・T-18 は効いている、一覧に無い脅威と退行は無し、とされた。
- 残った一時のもの: 依頼の専用の場所は消したとの報告。Go のモジュールのキャッシュは OOP-CART-1 と同じ扱い。

### 完了前の監査（TASK-11。2026-12-22）

`dev-completion-audit`（`a0e5ff4`。監査の前に取り直した）で監査した。実装した側が監査した（独立した監査ではない）。控え: 開始は `61d863d` で作業ツリーに変更なし。監査の間に変えたのは文書（この節と作業の一覧）だけ。監視した範囲: `features/shop/`、`internal/web/`、`test/`、`docs/domain/`、`docs/components.md`、`docs/data-inventory.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 差分の安全の点検を、最後の実装の変更 `61d863d`（住所のつなぎ方と CSS）まで届かせる。TASK-12 のレビューの範囲に `9437c56..61d863d` を入れる。
2. 人が Stripe のテスト環境で確かめる: 詳細に届け先の名前・住所・連絡先が出ること、手渡しの注文で連絡先が出ること、市区町村と番地の分かれ方（TASK-8・TASK-9・TASK-10・TASK-20 の確認と一緒に行う）。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| AC-31（一覧の部分） | TC-92、`TestShopOrders_PaidOrderAppears` | 1 |
| AC-36・AC-73 | E2E-11、TC-106、`TestShopOrders_ReviewComparesZones` | 1（偽の Stripe。本物との差は手順2） |
| AC-37 | TC-114 | 1 |
| AC-38 | TC-85・TC-115 | 1（同上） |
| AC-40 | TC-115・TC-116 | 1（同上） |
| AC-41（一覧と詳細の部分） | TC-119・TC-120・TC-121 | 1 |
| AC-42（詳細の流れの部分） | TC-181、`TestShopCanary` | 1 |
| AC-65 | TC-86・TC-136 | 1 |
| 差分の安全の点検 | review-brief-18 の結果。`9437c56` まで | 手順1 |
| 人の決定待ち | 無し（Q-64 は確定） | — |

- 残作業: 別の課題として切り出し済み: 編集と要確認を外す・R13-4（TASK-12）、メールの状態と送り直し（TASK-14〜16）。残したもの: R13-5（上の表のとおり）。
- 確定の候補にするパス: `5f860e3` からの差分のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe での確認、読み上げのソフトとスマホの実機での確かめ。

## TASK-12 注文の編集と状態の遷移

依頼者の「いいよ、TASK-12に進めて」（2026-12-22）で始めた。使ったスキルは `dev-test-first`・`dev-diff-check`（`a0e5ff4`。取り直した）。`go.mod`・保存の表と列・CSS/JS のファイル・外部への通信・セキュリティヘッダーは変えていない。

### テストする境界

- HTTP の試験（`test/shop_order_edit_test.go`）: `GET`・`POST /admin/shop/orders/{id}/edit` と `POST /admin/shop/orders/{id}/review` の応答、開き直した詳細と一覧、保存された注文と荷物の行、ログの行。完了の案内の応答。
- ブラウザの試験: E2E-11 の流れの続きで、要確認を外し、編集で発送済みにして詳細へ戻る。画面の写し（横にはみ出さないかの確かめを含む）。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-72・TC-117・TC-118・TC-122・TC-123・TC-124・TC-126・TC-127・TC-134・TC-135・TC-137、TC-91 の注文の部分、TC-182 の L-7、TC-119・TC-120 の編集の部分、TC-188 の `order.go` | 2026-12-22 | `b0caf7b` | `go test ./test -run 'TestShopOrderEdit｜TestShopThanks｜TestShop_JudgmentFilesArePure' -count=1` | 通った。編集の試験は、実装の前は経路が無く 404・403 で落ちた |
| 当てはまらない | 全体 | 2026-12-22 | `b0caf7b` | `go vet ./...` と `go test ./... -count=1`（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | 同時の要求の競合 | 2026-12-22 | `b0caf7b` | `-race` で `^TestShop(Order｜Webhook｜Canary｜Thanks)` | 通った |
| 当てはまらない | ブラウザの試験 | 2026-12-22 | `b0caf7b` | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots' -count=1` | 通った。編集（360px・1100px）と要確認の詳細（360px）を目で見た |

- 完了の案内の試験（`TestShopThanks_AfterTheOrderMoved`）は、実装の前は試験の準備の誤り（同意を付けずに決済へ進んだ）で落ちた。準備を直した後、写しで完了の案内の画面だけを前の形に戻して流し直し、古い案内（「発送します。」など）が出て落ちることを確かめた。
- `TestShopOrderEdit_NotStored` の `no-store` は管理画面の共通の守りで、実装の前から一覧と詳細に付いていた。初めの期待（値がちょうど `no-store`）は誤りで、頭の一致に直した。
- 送り状番号の説明に設計の文を入れたとき、欄のエラーの文と同じ語が説明にもあり、エラーの有無を見分けられなくなった。試験の期待に欄のエラーの `id` を付けて直した。
- テストケース表にまだ無い試験は、作業の一覧の変更の事実の行に挙げた。

### 誤りを入れた版（`dev-test-first` の手順3a）

コミットの前の版の写し（誤りごとに別の写し）に入れて `^TestShopOrder` を流した。写しは消した。12件とも落ちた。

| 入れた誤り | 落ちた試験 |
|---|---|
| 前の状態を、読んだ時も保存の時も照らさない | `TestShopOrderEdit_StaleStatus`・`TestShopOrderEdit_AtTheSameTime` |
| 保存のトランザクションの中だけ、前の状態を照らさない | `TestShopOrderEdit_AtTheSameTime` |
| 終わった状態の間を移れる | `TestShopOrderEdit_Transitions` |
| 受け取り方を照らさない | `TestShopOrderEdit_Transitions` |
| 発送済みで運送会社が空でもよい | `TestShopOrderEdit_ShippingFields` |
| 発送済みで送り状番号が空でもよい | `TestShopOrderEdit_ShippingFields` |
| 全角を半角に直さない | `TestShopOrderEdit_TrackingNumbers`・`TestShopOrderEdit_ShippingFields` |
| 発送済みのままの保存で発送の時刻を変える | `TestShopOrderEdit_ShippedOnce` |
| 決済待ちの注文を読める | `TestShopOrderEdit_PendingIsMissing` |
| 操作をいつもサイト管理者に開く | `TestShopOrderEdit_Roles` |
| 記録に運送会社の名前を足す | `TestShopOrderEdit_Log` |
| 手渡しの注文でも運送会社と番号を保存する | `TestShopOrderEdit_HandOver` |

選ばなかった分岐: 「その他」の名前の形、個数の上限、完了の案内の状態ごとの文。どれも試験の期待が1つの値で、誤っても外へ情報が出ない。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

点検した版は `b0caf7b`、2026-12-22、差分を読んだ。照らした期待: AC-39・AC-55・AC-66・AC-74・AC-81、SHOP-INV-31〜34・65・66（同じ注文の中）・68、DD-2（R-2）・DD-3・DD-5・DD-6・DD-9（L-7）・DD-10（G-4）、SCR-4・SCR-8・SCR-9。

| 番号 | 重大度 | 所在 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | SCR-4・SCR-8・SCR-9 の文、送り状番号の個数の上限 | 設計に無い文と上限が要った | 担当が決め、人が採った（Q-65。2026-12-22） |
| V-2 | 低 | SCR-9 の出荷の知らせの注意 | 設計には3つの注意があるが、メールはまだ送らない | 出していない。TASK-16 で足す（Q-65 の (4)） |
| V-3 | 低 | `SaveOrder` | DD-6 は、発送済みから戻したときの `shipped_at` を決めていない | 戻したら消し、もう一度発送済みにした時に入れる。照らし合わせ（TASK-13）が古い時刻を使わないため |
| V-4 | 低 | `parseTracking` | G-4 は全角の英数字を半角に直すとする。日本語の入力では「-」が「ー」「−」「‐」になりやすい | この3つも「-」に直す |
| V-5 | 低 | 送り状番号の説明 | 「まとめられるのは、お届け先の氏名と住所が同じ注文だけ」と出すが、照らし合わせはまだ無い | TASK-13 で守る。それまでは、違う届け先の注文に同じ番号を入れても保存される |

### 未実施の検証

- 独立したレビュー、差分の安全の点検、完了前の監査。テストと実装は同じ担当が書いた。TASK-11 の直し `61d863d` の安全の点検も、この作業のレビューの範囲（`9437c56` から）に入れる。
- 読み上げのソフトとスマホの実機での確かめ。

### TASK-12 のレビュー（review-brief-19）の結果と扱い

Fable のレビュー（[review-brief-19.md](review-brief-19.md)、読んだ版 `51b79ca`）の判定は「直さずに進めてよい」（高・中は無し、低8件、人に決めてもらう問いは無し）。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、編集と完了の案内の試験の `-race` を流し、編集の画面を360px で見た。キットのブラウザの試験は、その環境で起動せず未実施。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R14-1 | 低 | 2人が状態を変えずに別々の送り状番号を保存すると、後の保存が前を黙って上書きする | 残した。状態が変わるときは防いでいる。1人か少人数の店では起きにくく、直すには衝突の画面と文が要る。複数人で発送する使い方が出たら、開いた時の値も照らす |
| R14-2 | 低 | 途中に空白のある番号と、en ダッシュなどの横棒を拒む | 横棒は `b4e24e6` で直して受ける。空白は直さず拒むまま。1行に2つの番号を空白で並べたときに、1つの誤った番号につないで保存する恐れがあるため |
| R14-3 | 低 | 大文字と小文字を別の番号として扱う | `b4e24e6` で直した。大文字にそろえて保存する |
| R14-4 | 低 | スマホの幅では、保存に失敗しても誤りの欄が下にあり気づきにくい | `b4e24e6` で直した。誤りのある最初の欄にフォーカスを置く。部品 `choices` に `Autofocus` を足した |
| R14-5 | 低 | 記録で、要確認を外したことと番号を直したことを見分けられない | `b4e24e6` で直した。`action`（`edit`・`review`）を足し、L-7 も直した |
| R14-6 | 低 | 運送会社は、一度選ぶと画面からは外せない | 残した。別の会社へは選び直せ、発送済みにするまで買った人には出ない |
| R14-7 | 低 | 返金されないことの注意が、キャンセルの選択から離れている | Q-66 で聞く |
| R14-8 | 低 | カードの項目名の文字数の決まりの記述を見つけていない | `docs/components.md` の `table-stack` の行に「6文字まで」とあることを確かめた。R13-2 は解けているとされた |

- 直しの確かめ（2026-12-22、`b4e24e6`）: 横棒・大文字・フォーカス・記録の試験は、直す前にそれぞれ期待との違いで落ち、直した後に通った。`go vet ./...` と全体の試験（3つに分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた。ブラウザの試験（`TestCheckout`・`TestLayout`・`TestCartHTMX`・`TestAdminScreenshots`）は通り、幅360px で誤りの文が画面の中に見えることも確かめる形にした。この確かめは、直す前の版では流していない。
- 安全の点検: T-4・T-5・T-6・T-14・T-15・T-20 は効いている、一覧に無い脅威と退行は無し、とされた。`61d863d` まで届いたので、TASK-11 の監査の手順1は済んだ。
- 残った一時のもの: 依頼の専用の場所は消したとの報告。Go のモジュールのキャッシュは OOP-CART-1 と同じ扱い。
- 完了前の監査は、Q-66 の回答の後に行う。`b4e24e6` の安全の点検は、TASK-13 のレビューの範囲に入れる。

### 返金の注意とリンク（Q-66・Q-67。2026-12-22）

- 返金されないことの注意を、状態の選択の説明の中へ移した（キャンセルを選べるときだけ）。注文の詳細に「Stripe でこの支払いを開く」を足した。サイトから要求は送らない。
- 試験2件は、直す前に期待との違いで落ち、直した後に通った。全体の試験とブラウザの試験は、TASK-13 の版 `6de3300` で一緒に流した（下の節）。
- 1件の支払いを開く URL の形（`/payments/{識別子}`、テストは `/test/payments/{識別子}`）は、公式の文書では一覧の URL までしか確かめていない。人が Stripe のテスト環境で開けることを確かめる。

### 完了前の監査（TASK-12。2026-12-22）

`dev-completion-audit`（main `a07f77d`。監査の前に取り直した）で監査した。実装した側が監査した（独立した監査ではない）。控え: `6de3300` で作業ツリーに変更なし。監査の間に変えたのは文書と、画面の写しの見本のデータだけ。監視した範囲は TASK-11 の監査と同じ。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 差分の安全の点検を、`b4e24e6`・`c3774f4`・`6de3300` まで届かせる（TASK-13 のレビューの範囲を `51b79ca` からにする）。
2. 人が Stripe のテスト環境で、詳細の「Stripe でこの支払いを開く」からその支払いが開くことを確かめる（TASK-8〜TASK-11・TASK-20 の確認と一緒に行う）。

| 完了条件の項目 | 証拠 | 段 |
|---|---|---|
| AC-39・AC-55・AC-66・AC-74・AC-81 | TC-72・TC-91・TC-117・TC-118・TC-122〜TC-124・TC-126・TC-127・TC-134・TC-135・TC-137 の試験（`TestShopOrderEdit`・`TestShopThanks`）。`6de3300` で全体を流して通った | 1 |
| ログの決まり（TC-182 の L-7）、判断の純粋さ（TC-188 の `order.go`） | `TestShopOrderEdit_Log`・`TestShop_JudgmentFilesArePure` | 1 |
| 差分の安全の点検 | review-brief-19 の結果。`51b79ca` まで | 手順1 |
| 人の決定待ち | 無し（Q-65・Q-66・Q-67 は確定） | — |

- 残作業: 別の課題として切り出し済み: 出荷の知らせの注意（TASK-16）、サイトからの返金（`shop-refund-plan.md`）。残したもの: R14-1・R14-6（上の表のとおり）。
- 確定の候補にするパス: TASK-12 の変更の事実の行のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe での確認、読み上げのソフトとスマホの実機での確かめ。

## TASK-13 同じ送り状番号の照らし合わせ

依頼者の「いいよ、その進め方でTASK-13に進めて」（2026-12-22）で始めた。使ったスキルは `dev-test-first`・`dev-diff-check`（main `a07f77d`）。`go.mod`・保存の表と列・CSS/JS のファイル・セキュリティヘッダーは変えていない。外部への通信は、設計で採った Stripe の届け先の読み取り（承認境界3）だけ。

### テストする境界

- HTTP の試験（`test/shop_order_shared_test.go`）: `POST /admin/shop/orders/{id}/edit` の応答、保存された注文と荷物、ログの行、偽の Stripe への読み出しの回数。同時の保存は、照らし合わせの後・保存の前に試験の処理を挟む点（`BeforeOrderSave`）で順を決めて流す。
- 単体の試験（`features/shop/address_test.go`）: 届け先のそろえ方と比べ方、書式とログで値が伏せられること。
- カナリアの試験（`TestShopCanary_PersonalInformation`）に、照らし合わせの一致・不一致・読めない流れを足した。ブラウザの試験 E2E-12。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-128〜TC-133・TC-196・TC-197、TC-181 の照らし合わせの部分、TC-182 の L-8、TC-188 の `address.go` | 2026-12-22 | `6de3300` | `go test ./test ./features/shop -run 'TestShop｜SameAddressee' -count=1` | 通った。実装の前は、番号が保存されて落ちた |
| 当てはまらない | 全体 | 2026-12-22 | `6de3300` | `go vet ./...` と `go test ./... -count=1`（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | 同時の要求の競合 | 2026-12-22 | `6de3300` の前（リンクの文だけが違う） | `-race` で `^TestShop(Order｜Canary)` | 通った |
| 当てはまらない | E2E-12 とカート・決済のブラウザの試験 | 2026-12-22 | 同上 | `cd test/browser && CHROME_PATH=/opt/pw-browsers/chromium go test ./ -run 'TestCheckout｜TestCartHTMX' -count=1` | 通った |
| 当てはまらない | 画面の写しと配置 | 2026-12-22 | `6de3300` | 同じく `-run 'TestLayout｜TestAdminScreenshots'` | 通った。届け先が違うときの編集（360px・1100px）、編集（360px）、詳細（360px）を目で見た |

- TC-130 の「10秒を超えて応答しない」は、試験では1回の要求の期限を0.5秒に縮め、3秒待たせて流した。
- 画面の写しの試験は、一度落ちた。見本の発送済みの注文に発送の時刻が無く、比べる相手にならずに保存されたため。見本を直した（製品のコードは変えていない）。実際の保存では、発送済みにするたびに時刻が入る。
- `TestShopOrderShared_OldOrders` は、実装の前から通っていた（比べないことを確かめる試験のため）。下の「31日にする」で落ちることを確かめた。

### 誤りを入れた版（`dev-test-first` の手順3a）

コミットの前の版の写し（誤りごとに別の写し）に入れて流した。13件とも落ちた。

| 入れた誤り | 落ちた試験 |
|---|---|
| 照らし合わせの結果を使わない | `TestShopOrderShared_OtherAddressee`・`_Unreadable`・`_NotYetShipped`・`_AtTheSameTime`、カナリア |
| 保存の中で読み直さない | `_AtTheSameTime`・`_ParcelsChangedBeforeSaving` |
| 自分の注文の番号が保存の前に変わったのを見ない | `_ParcelsChangedBeforeSaving`・`_SameAddressee` |
| 30日を31日にする | `_OldOrders` |
| 30日を29日にする | `_OtherAddressee` |
| 運送会社を見ずに比べる | `_OtherAddressee` |
| 発送済みになるときに比べない | `_NotYetShipped` |
| 状態を戻すだけでも比べる | `_SameAddressee` |
| 読めない相手を同じとみなす | `_Unreadable`、カナリア |
| 氏名の無い届け先を読めたことにする | `TestSameAddressee`・`_Unreadable` |
| 最初の相手だけ比べる | `_OtherAddressee` |
| 氏名を比べない | `TestSameAddressee`・`_Unreadable` |
| 記録に送り状番号を足す | `_OtherAddressee`・`_Unreadable` |

選ばなかった分岐: 全体の期限（10秒）。1回の要求の期限（5秒）は「時間切れ」で確かめたが、相手が多くて全体の期限に届く場合は流していない。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

点検した版は `6de3300`、2026-12-22、差分を読んだ。照らした期待: AC-75・AC-77・AC-78・AC-87、SHOP-INV-29・SHOP-INV-66、DD-2（R-4）・DD-5・DD-6・DD-8・DD-9（L-8・L-12）、SCR-9。

| 番号 | 重大度 | 所在 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | `needsCompare`・`complete`・`plainText`・不一致の文 | 設計に無い細部が要った | 担当が決め、人が採った（Q-68。2026-12-22） |
| V-2 | 低 | DD-5 | 理由の記録の欄が DD-9 の L-8・L-12 と合っていなかった | DD-9 を正本として DD-5 を直した |
| V-3 | 低 | DD-6 | 「組が変われば保存しない」とあるが、相手が減っただけなら残りは比べ終えている | 増えたときだけ止める。DD-6 を直した |
| V-4 | 低 | `sharedOrders` | 発送済みにする前に番号だけを保存した注文どうしは比べない | 後で発送済みにする保存で比べる。`TestShopOrderShared_NotYetShipped` で確かめた |
| V-5 | 低 | `compareShared` | 相手の数に上限が無い。1件ずつ読むので、多いと全体の期限で「確かめられなかった」になる | 残した。同じ番号に多くの注文をまとめる使い方は考えにくい |

### 未実施の検証

- 独立したレビュー、差分の安全の点検、完了前の監査。テストと実装は同じ担当が書いた。レビューの範囲には `51b79ca` からの変更を入れる。
- 本物の Stripe での届け先の読み取り（人が Stripe のテスト環境で確かめる）。読み上げのソフトとスマホの実機での確かめ。

### TASK-13 のレビュー（review-brief-20）の結果と扱い

Fable のレビュー（[review-brief-20.md](review-brief-20.md)、読んだ版 `461850b`）の判定は「直してから進める」（中1件、低〜中1件、低7件、人に決めてもらう問い2件）。変更要求はこの周で1回目。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、照らし合わせの試験の `-race` を流し、画面を360px・1100px で見た。ブラウザの試験は、その環境で起動せず未実施。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R15-1 | 中 | 横棒の有無だけが違う同じ番号を、比べずに保存する | `a882f42` で直した。横棒を除いて比べる。同じ注文の中の重なりも同じ |
| R15-2 | 低 | 「その他」の運送会社の名前の書き方が違うと比べない | 空白の有無は `a882f42` で直した。略称などは比べないまま、DD-6 に残る危険として書いた |
| R15-3 | 低 | 発送から30日を過ぎた注文の番号を直すと、比べる相手にならない | 受け入れた（Q-69。2026-12-22）。DD-6 に残る危険として書いた |
| R15-4 | 低〜中 | 同じ届け先でも書き方の違いで断られると、出口が無い | 案A を採った（Q-69）。`3c2c365` で直した |
| R15-5 | 低 | 記録に相手の注文が残らない | `a882f42` で直した。L-8 に `with` を足した |
| R15-6 | 低 | 待っても直らないときも「時間をおいて」と出る | `3c2c365` で直した（Q-69） |
| R15-7 | 低 | 全体の期限の試験が無い。`b4e24e6`・`c3774f4` に誤りを入れた版が無い | `a882f42` で試験を足し、下の誤りを入れた版を流した |
| R15-8 | 低 | 画面の細かい点4つ | リンクに「（新しいタブで開きます）」を足した（キットのほかの画面と同じ文）。残りは残した: 読み上げの順（説明→エラー）は Core の部品で全部の画面に効くため別の作業、注文番号の折り返しと、返金の注意が説明に続くことは受け入れる |
| R15-9 | 低 | 文書の文の崩れ、返金の計画の補い | 直した。足した事実は Stripe の公式の文書で確かめた |

- 直しの確かめ（2026-12-22、`a882f42`）: 横棒・空白・期限・記録・リンクの試験は、直す前に期待との違いで落ち、直した後に通った。`go vet ./...` と全体の試験（分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた。`-race` の `^TestShop(Order｜Canary)` は通った。
- ブラウザの試験は、ほかの試験と同時に流したときに3件落ちた。ページの読み込みの途中で要素が無く、待ち合わせの式が例外になったため。例外の回は「まだ」とみなして待つように直し（5秒で落ちるのは前のまま）、流し直して通った。
- 誤りを入れた版（写しで `^TestShopOrder` を流した）は10件とも落ちた: 相手の番号の横棒を除かない、入れた番号の横棒を除かない、相手の運送会社の空白を除かない、入れた運送会社の空白を除かない、同じ注文の中の重なりを横棒つきで比べる、全体の期限を外す、誤りの欄を最初でなく最後にする、本番とテストのリンクを取り違える、識別子の形を見ずにリンクを作る、返金の注意をいつも出す。
- 安全の点検: 一覧に無い脅威と、外れた守りは無し。T-7 の書き方の違いのすり抜けは R15-1・R15-2 で直し、R15-3 は Q-69 を待つ。`a882f42` の安全の点検は再レビューに入れる。
- 残った一時のもの: レビュー担当のコンテナのルート直下に、確かめ用の画面の HTML が3つ（見本の値だけ。`/detail.html`・`/edit-mismatch.html`・`/edit-mismatch2.html`）。いつ消してもよい。この環境からは届かない。
- 再レビューは、Q-69 の回答を反映してから頼む。

### Q-69 の反映（2026-12-22）

- 番地の数字のすぐ後の長音を横棒とみなし、不一致の文に「書き方が違うだけでも、まとめられません。」を足し、待っても直らないとき（届け先に氏名か番地が無い、404）の文を分けた。それ以外の失敗（400、鍵の誤り、形の違う応答を含む）は、設定や相手の側が直れば通るので「時間をおいて」のままにした。AC-78 の文も合わせた。
- 試験は、直す前に期待との違いで落ち、直した後に通った（`3c2c365`）。`go vet ./...` と全体の試験（分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた。ブラウザの試験と `-race` の `^TestShop(Order｜Canary)` は通った。
- 誤りを入れた版は5件とも落ちた: 長音をどこでも横棒にする、長音を横棒にしない、待っても直らない失敗を分けない、404 を一時の失敗とみなす、形の違う応答も待っても直らないとみなす。
- 画面（360px）を目で見た。ほかの試験と同時に撮った写しは描画の途中で下の部分が欠けていたので、単独で撮り直して、保存のボタンとフッターまで出ることを確かめた。

### TASK-13 の直しの再レビュー（review-brief-21）の結果と扱い

Fable の再レビュー（[review-brief-21.md](review-brief-21.md)、読んだ版 `050ac57`）の判定は「直さずに進めてよい」（低4件、人に決めてもらう問いは無し）。R15-1〜R15-9 は、受け入れたもの（略称、30日を過ぎた注文の番号の直し、画面の残り3点）のほかは、ふさがったとされた。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、`-race` を流した。ブラウザの試験はその環境で未実施（作った側は流して通った）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R16-1 | 低 | 「その他」の運送会社の名前に、半角・全角のほかの空白が混ざると、別の会社として扱う | 残した。略称と同じ種類で、DD-6 の残る危険に含まれる |
| R16-2 | 低 | 鍵を取り違えたときも Stripe は 404 を返すので、別の番号を求める文が出る | 残した。そのときは注文の詳細の届け先もすべて読めず、決済も使えないので、設定の誤りと分かる。記録の L-12 にも状態コードが残る |
| R16-3 | 低 | 横棒だけを直す保存でも比べ直し、Stripe が止まっていると保存できない | 残した。安全の側の動きで、番号を変えない保存は通る |
| R16-4 | 低 | 業務モデルの SHOP-INV-66 に、同じとみなす書き方の決め方が無い | DD-6 への参照を足した（文書だけ） |

- 安全の点検: T-5・T-7・T-11・T-14 は効いている。一覧に無い脅威と、外れた守りは無し。`050ac57` まで届いたので、TASK-12 の監査の手順1は済んだ。TASK-12 の残りは手順2（Stripe のテスト環境での確認）だけ。
- 残った一時のもの: 前回と同じ（OOP-TRK-1・OOP-CART-1）。今回の専用の場所は消したとの報告。

### 完了前の監査（TASK-13。2026-12-22）

`dev-completion-audit`（main `37d20f7`。監査の前に取り直した。`a07f77d` から `skills/` の中は変わっていない）で監査した。実装した側が監査した（独立した監査ではない）。控え: 開始は `3d1af34` で作業ツリーに変更なし。監査の間に変えたのは文書だけ。監視した範囲: `features/shop/`、`internal/web/`、`test/`、`docs/domain/`、`docs/components.md`、`docs/data-inventory.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 人が Stripe のテスト環境で確かめる: 同じ届け先の2つの注文に同じ送り状番号を保存できること、違う届け先では止まること（TASK-8〜TASK-12・TASK-20 の確認と一緒に行う）。

| 完了条件の項目 | 証拠（監査の中で `3d1af34` で流した） | 段 |
|---|---|---|
| AC-75 | E2E-12、TC-128・TC-197 | 1（偽の Stripe。本物との差は手順1） |
| AC-77 | E2E-12、TC-129・TC-132・TC-196・TC-197 | 1（同上） |
| AC-78 | E2E-12、TC-130 | 1（同上） |
| AC-87 | TC-131 | 1 |
| AC-42（照らし合わせの流れの部分） | TC-181 | 1 |
| 差分の安全の点検 | review-brief-20・21 の結果。最後の実装の変更まで届いている | 2 |
| 人の決定待ち | 無し（Q-68・Q-69 は確定） | — |

- 残作業: 別の課題として切り出し済み: 出荷の知らせ（TASK-16）、全部の流れを通すカナリア（TASK-19）。残したもの: R16-1〜R16-3、R15-8 の残り、V-5（上の表のとおり）。
- 確定の候補にするパス: TASK-13 と、その直しの変更の事実の行のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe での確認、読み上げのソフトとスマホの実機での確かめ。

## TASK-14 メールの送信の基盤と承諾等の通知の文面

依頼者の「いいよ、TASK-14に進めて」（2026-12-22）で始めた。使ったスキルは `dev-test-first`・`dev-diff-check`（main `37d20f7`）。`go.mod`・保存の表と列・CSS/JS のファイル・セキュリティヘッダーは変えていない。外部への通信（承認境界3）は、設計で採った送信サービスへの送信と、送る直前の Stripe の読み取り。送信サービスの API の形は、公式の文書を読み直して確かめた（PS-30・PS-35）。本物の送信サービスへは送っていない。

支払いから送信の行を作る処理は TASK-15 なので、今はメールは1通も送られない。

### テストする境界

- 結合の試験（`test/shop_mail_test.go`）: 試験が作った送信の行に `RunMailOnce`・`Run` を流し、偽の送信サービスが受けた要求、偽の Stripe への読み出し、送信の行、注文の詳細と一覧、ログを見る。`POST /admin/shop/orders/{id}/manual` の応答。起動の設定の検査。
- カナリアの試験（`TestShopCanary_PersonalInformation`）に、送信の受け付け・一時的な失敗・恒久的な失敗・宛先を読めない流れを足した。

### 実行した検証

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-140・TC-153〜TC-155・TC-159・TC-160・TC-167〜TC-169・TC-171、TC-166・TC-170・TC-181・TC-182・TC-211 のこの作業の部分 | 2026-12-22 | `028e033` | `go test ./test -run '^TestShop' -count=1` | 通った |
| 当てはまらない | 全体 | 2026-12-22 | `028e033` | `go vet ./...` と `go test ./... -count=1`（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | 同時の処理の競合 | 2026-12-22 | `028e033` | `-race` で `^TestShop(Mail｜Canary)` | 通った |
| 当てはまらない | ブラウザの試験と画面の写し | 2026-12-22 | `028e033` | `test/browser` の `TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots` | 通った。送信に失敗した注文の詳細（360px・1100px）を目で見た |

- RED: 前の版に空の `RunMailOnce`・`Run` を足した写しで `^TestShopMail` を流し、「送られない」「起動してしまう」「操作が無い」で落ちた。実装は RED を流す前に書いていたので、前の版の写しで確かめた。

### 誤りを入れた版（`dev-test-first` の手順3a）

コミットの前の版の写しに20通り入れた。1つ（送る権利の条件を外す）が最初は落ちず、`TestShopMail_ListedButAlreadyClaimed` を足して落ちることを確かめた。ほかは全部落ちた。

- 送り直し: 409 を恒久的にする、ほかの 4xx も送り直す、上限を5回にする、間隔を守らない、`Retry-After` を見ない、鍵の誤りでも続ける、受け付けられた後も待ちのまま。
- 権利と状態: 権利の条件を外す、権利の切れ目を1秒早める、キャンセルの注文を失敗にする、使い切った行を失敗にしない、止める合図で送信を切る。
- 記録の操作: 失敗でない行も「手で知らせた」にする、サイト管理者にも開く。
- 宛先と文面: 宛先の形を見ない、改行を残す、転送に従う、ログに宛先を足す、販売業者の住所を書かない、手渡しの説明を使わない。

選ばなかった分岐: 1回に20通の上限（越えた分は次の回に送られるだけのため）、時間切れの既定の10秒（試験は縮めた値で流した）。

### 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）

点検した版は `028e033`、2026-12-22、差分を読んだ。照らした期待: AC-50・AC-51・AC-70、SHOP-INV-39・40・44〜46・58・62・64・69、DD-2・DD-3・DD-7〜DD-10・DD-13（MSG-1）、SCR-7・SCR-8。

| 番号 | 重大度 | 所在 | 期待と実際 | 扱い |
|---|---|---|---|---|
| V-1 | 低 | `loadMailSettings`、`mailViews`、`sendGridBody`、`RunMailOnce` | 設計に無い細部が要った | 担当が決めた。Q-70 で聞く |
| V-2 | 中 | `mailer.send` | DD-8 は状態コードだけを使うが、Cloudflare は 200 の本文で不達を示すことがある | 設計のとおりにした。Q-71 で聞く |
| V-3 | 低 | DD-9 | 送信の行を読み書きできない回の記録が無かった | L-17 を足した |
| V-4 | 低 | `Run` | メールを送らない設定に変えると、待ちの行が「送信中」のまま残る | 残した。送る設定に戻すと送る。`docs/domain/shop.md` に書いた |
| V-5 | 低 | 起動 | 送る範囲の既定は「受注生産だけ」なので、送信の設定が無い既存の構成は起動しなくなる | 設計のとおり（S-11）。物販は作っている途中で、公開したサイトは無い。README と `make add-shop` の案内に書いた |
| V-6 | 低 | `admin_order.html` | SCR-8 の「ひな形へのリンク」と「送らない（理由）」が無い | ひな形と行を作る TASK-15・TASK-16 で足す |
| V-7 | 低 | `Run` | 止める合図の時に送信が10秒近くかかると、サーバーの停止の期限（10秒）を超えうる | 残した。送り切る方を選んだ。途中で落ちたら権利が切れた後に送り直す |

### 未実施の検証

- 独立したレビュー、差分の安全の点検、完了前の監査。テストと実装は同じ担当が書いた。レビューの範囲は `050ac57` からの変更。
- 本物の Cloudflare・SendGrid での送信（人が確かめる）。承諾等の通知の文を人が読むこと。

### 不達を失敗にする（Q-71）

依頼者の「いいよ、4点とも採る、不達は失敗にしてfableにレビューしてもらって」（2026-12-22）で足した。V-1 は Q-70 で採られ、V-2 はこの変更で直した。

| 区分 | ケース | 日時 | 版 | コマンド | 結果 |
|---|---|---|---|---|---|
| 当てはまらない | TC-248 | 2026-12-22 | `8102861` | `go test ./test -run '^TestShopMail_(Undelivered｜Accepted)'` | 通った。直す前の版では、不達の2通りが「送信済み」になって落ちた（RED）。比べる組は、直す前から通る |
| 当てはまらない | 全体 | 2026-12-22 | `8102861` | `go vet ./...` と `go test ./... -count=1`（3つに分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から） |
| 当てはまらない | 同時の処理の競合 | 2026-12-22 | `8102861` の直前の作業ツリー（後の変更は試験の確かめ1つ） | `-race` で `^TestShop(Mail｜Canary)` | 通った |

- 誤りを入れた版: 6通り（不達を見ない、送信停止の一覧を見ない、読めない本文を失敗にする、SendGrid でも本文を見る、不達を残りの行でも同じとみなす、読む上限を外す）。5つ目は最初は落ちず、1回目に送った数の確かめを足して落ちた。
- 応答の形は、公式の文書の欄の名前と説明から作った（PS-30）。本物の Cloudflare の不達の応答では確かめていない。ブラウザの試験は流し直していない（画面のコードは変えていない）。

### TASK-14 のレビュー（review-brief-22）の結果と扱い

Fable のレビュー（[review-brief-22.md](review-brief-22.md)、読んだ版 `8102861`）の判定は「直してから進める」（中1件、低6件、人に決めてもらう問い1件）。変更要求はこの周で1回目。レビュー担当は写しで `go vet`・全体の試験・`-race` を流し（落ちたのは `TestFetch_RealDialerBlocks` だけ）、ブラウザの試験は流していない。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R17-1 | 中 | 鍵や設定の誤りが続くと、待ちの通知が1分に1件ずつ失敗になり、送り直せない | コードと Cloudflare の公式の文書（401・403・404 の説明）で確かめた。`90630e9` で直した（Q-72） |
| R17-2 | 低 | 不達・送れたか不明・そのほかの失敗が、記録でも画面でも見分けにくい | `90630e9` で直した（Q-72）。出荷の知らせで分けるかは TASK-16 で決める |
| R17-3 | 低 | 送り直しを待つ間も「送信中」と出る | `90630e9` で直した（Q-72） |
| R17-4 | 低 | 目安が2つ以上ある注文で、引渡時期がどの商品のことか分からない | `90630e9` で直した（Q-72）。決済の画面の文は、直前のカートの画面で商品ごとの目安を示しているので変えない |
| R17-5 | 低 | 429 の待ち時間に `X-RateLimit-Reset` を読んでいない | `8b4b1c7` で直した。`TestShopMail_RateLimitReset`（直す前は「後の時刻」と「遠すぎる時刻」の2通りが落ちた）。`Retry-After` は、どちらのサービスの文書にも記載を見つけていない。返されたときだけ従う |
| R17-6 | 低 | 止める合図の後の送信が、終了の待ち時間を超えうる | 受け入れた（Q-35 の「2通になりうる」の内）。DD-7 に書いた |
| R17-7 | 低 | TASK-16 で文面の切り替えを忘れうる。ひな形ができるまで、書くべき事項が画面から分からない | TASK-16 の行に注意を書いた。ひな形は TASK-15 で足す |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前のレビューの画面の HTML 3つ（見本の値だけ。レビュー担当の環境にあり、ここからは届かない）。今回の分は無し。

### Q-72 の反映（2026-12-22）

依頼者の「いいよ」で4点とも採り、`90630e9` で直した。

- RED: 直す前の版で、401・403・404 の送り直し、4回流した後の待ちと直した後の送信、不達の種類の語と文、送り直しの待ちの表示、送れたか分からないときの文、商品ごとの目安が、期待との違いで落ちた。`TestShopMail_AbandonedAttempt` は、失敗の文の期待を、採った文に変えた。
- GREEN（版 `90630e9`）: `go vet ./...` と全体の試験（3つに分けて同時に流した）は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。`-race` で `^TestShop(Mail｜Canary)` は通った。ブラウザの `TestAdminScreenshots｜TestCheckout｜TestLayout｜TestCartHTMX` は、`90630e9` の直前の作業ツリー（後の変更は試験の期待1つと文書）で通り、不達の注意書きと送り直しの待ちの画面（360px）を目で見た。
- 誤りを入れた版は8通りとも落ちた: 401・403 を恒久的に戻す、404 を恒久的に戻す、404 でも残りを続ける、不達を送り直す、送っている最中も待ちと出す、不明と不達の文を取り違える、在庫品の行を書かない、`X-RateLimit-Reset` を見ない。
- 残ること: Cloudflare の 403 には、宛先だけの理由（`recipient_plan_restricted`。無料の枠で確かめていない宛先）も含まれる。本文の番号は読まないので、この失敗も6回まで送り直し、その回の残りは次の回に回る。

### TASK-14 の直しの再レビュー（review-brief-23）の結果と扱い

Fable の再レビュー（[review-brief-23.md](review-brief-23.md)、読んだ版 `90630e9`）の判定は「直さずに進めてよい」（低3件、人に決めてもらう問いは無し）。R17-1〜R17-5 は、残すと書いたもののほかは、ふさがったとされた。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・`-race` を流した。ブラウザの試験はその環境で未実施（作った側は流して通った）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R18-1 | 低 | 鍵を直した後も、待ちの通知は次に試す時刻（最長6時間後）まで送られない | 採った間隔を変えるので Q-73 で聞く。直すなら TASK-15 で行う |
| R18-2 | 低 | 宛先だけの 403 でも、その回の残りをやめる | 受け入れた。DD-8 に残る危険として書いた |
| R18-3 | 低 | 名前と目安が同じ別の商品が2つあると、同じ行が2つ並ぶ | 残した。誤った約束にはならない |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。最後の実装の変更 `90630e9` まで届いている。
- 残った一時のもの: 前回と同じ（OOP-TRK-1・OOP-CART-1）。今回の専用の場所は消したとの報告。

### 完了前の監査（TASK-14。2026-12-23）

`dev-completion-audit`（main `1a1bf0b`。監査の前に取り直した。`37d20f7` から `skills/` の中は変わっていない）で監査した。実装した側が監査した（独立した監査ではない）。控え: 開始は `11ae48a` で作業ツリーに変更なし。試験を流した後も同じ。その後に変えたのは文書だけ。監視した範囲: `features/shop/`、`cmd/kit/`、`test/`、`docs/domain/`、`docs/data-inventory.md`、`README.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 人が、使う送信サービスの本物のアカウントで確かめる: 自分の宛先へ承諾等の通知が届くこと、文を読んで分かること、届かない宛先での示され方。送信の行を作る TASK-15 の後に、Stripe のテスト環境の確認と一緒に行う。

| 完了条件の項目 | 証拠（監査の中で `11ae48a` で流した） | 段 |
|---|---|---|
| AC-50 | TC-153〜TC-155・TC-211・TC-248〜TC-250 | 1（偽の送信サービス。本物との差は手順1。E2E-9 とひな形は TASK-15） |
| AC-51 | TC-167〜TC-171 | 1（同上。出荷の知らせの部分は TASK-16） |
| AC-70 | TC-159・TC-160 | 1 |
| AC-42（承諾等の通知の送信の部分） | TC-181 | 1 |
| 全体の試験とブラウザの試験 | `go vet ./...`、`go test ./... -count=1`（`TestFetch_RealDialerBlocks` だけ落ちた）、`TestAdminScreenshots｜TestCheckout｜TestLayout｜TestCartHTMX` | 1 |
| 差分の安全の点検 | review-brief-22・23 の結果。最後の実装の変更まで届いている | 2 |
| 人の決定待ち | Q-73（TASK-15 で扱う改善。この作業の完了条件には当たらない） | — |

- 残作業: 別の課題として切り出し済み: 送信の行を作る処理・ひな形・R18-1（TASK-15）、出荷の知らせ（TASK-16）、全部の流れを通すカナリア（TASK-19）。残したもの: V-4・V-7・R17-6・R18-2・R18-3。
- 確定の候補にするパス: TASK-14 と、その追加と直しの変更の事実の行のとおり。除くものは無い。
- 実施しなかったこと: 本物の送信サービスでの確認、読み上げのソフトとスマホの実機での確かめ。

## TASK-15 承諾等の通知の規則

テストを先に書いて実装した（`dev-test-first`、main `1a1bf0b`）。版 `1c3b8ab`。

- テストする境界: 決済の通知の受け口・定期の照会・注文の編集・`RunMailOnce`・`Run`（起動）から入れ、`shop_mails` の行、偽の送信サービスが受けた要求、詳細と完了の案内の画面、記録で確かめる。
- RED: 書いた11件のうち10件が、行が無い・ひな形が無い・起動で試さないなど、狙った理由で落ちた。残る1件（戻しても送り直さない）は無いことの確認なので、下の誤りを入れた版で落ちることを確かめた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。`-race` の `^TestShop(Mail｜Acceptance｜Canary)` は通った。ブラウザの `TestCheckout｜TestAdminScreenshots｜TestLayout｜TestCartHTMX` は通った（E2E-1・E2E-9 は `TestCheckout_BuyAndGetTheNotice`・`TestCheckout_NoticeFailsAndIsSentByHand`）。詳細の画面を 1100px と 360px で目で見た。
- E2E-1 との差: 送料の設定は見本「11地域」でなく試験の地域1つ。運営者への新着の通知は、`TestShopWebhook_NotifiesNewOrders` で確かめている。
- 大事な分岐（送る条件、待ちに戻す条件、起動で早める条件、ひな形を出す条件、制約）に誤りを20通り入れ、19通りが落ちた。落ちなかった「先に延びた時刻を持ち越す」は、試験を強めて落ちることを確かめた。TC-189 の残り（送信の一意、出来事の主キー）はこの中で確かめ、TC-189 の全体が済んだ。

### 差分の点検（TASK-15）

実装した側が読んで点検した記録。実行した検証ではない（`dev-diff-check`、main `1a1bf0b`、版 `1c3b8ab`、2026-12-23）。照らした期待: AC-5・AC-14・AC-47〜AC-49・AC-69・AC-84・AC-86・AC-88、SHOP-INV-37〜40・44・58・60・69、TR-22・TR-23、DD-3・DD-6・DD-7・DD-9・DD-13、AGENTS.md の1節。

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-1 | 中 | 通知に失敗した後にキャンセルした注文にも、注意書きと「お受けしました」のひな形が出る | 採った文と規則のとおり。直すかを Q-75 で聞く |
| V-2 | 中 | 不達のとき、注意書きは正しいアドレスを確かめるように言い、ひな形は届かなかったアドレスへ送るように言う | 同上 |
| V-3 | 低 | ひな形の時期が、自動のメール（Q-72）と違い、商品ごとに別々に送るように読める | 同上 |
| V-4 | 低 | 担当が決めた細部（件名の行、完了の案内の条件、記録の語、設定を見る時） | Q-74 で採否を聞く |

- 承認境界: 新しい依存・保存する項目・外部への通信の種類・CSS/JS・公開範囲の変更は無い（`last_failure` に語を1つ足した。Q-74）。
- 見なかったもの: 性能（注文1件ごとの書き込みが1行増えるだけのため）。
- 未実施の検証: 独立したレビュー、本物の Stripe と送信サービスでの確認、文面を人が読むこと、読み上げのソフトとスマホの実機。

### Q-75 の反映（2026-12-23）

依頼者の返事で Q-74 の4点を採り、Q-75 の3点を `f77eac4` で直した。V-1〜V-4 は片づいた。

- RED: 直す前の版で、キャンセルの注文の注意書き・ひな形・一覧の印、不達のときの説明、ひな形の時期が、期待との違いで落ちた。
- GREEN（`f77eac4` と同じ作業ツリー）: `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、ブラウザの `TestCheckout｜TestAdminScreenshots｜TestLayout｜TestCartHTMX`。`-race` は `1c3b8ab` で流し、流し直していない（同時の処理は変えていない）。不達のひな形の画面（360px）を目で見た。
- 誤りを入れた版は4通りとも落ちた: キャンセルでも一覧の印・注意書き・ひな形を出す、不達の説明を逆にする。
- 差分の点検（実装した側が読んだ記録）: 新しい指摘は無し。未実施: 独立したレビュー、本物のサービスでの確認、文面を人が読むこと。

### TASK-15 のレビュー（review-brief-24）の結果と扱い

Fable のレビュー（[review-brief-24.md](review-brief-24.md)、読んだ版 `f77eac4`）の判定は「直さずに進めてよい」（低〜中1件、低5件、人に決めてもらう問い1件）。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・`-race`（`f77eac4`）を流した。ブラウザの試験はその環境で未実施（作った側は流して通った）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R19-1 | 低〜中 | 起動し直すたびに待ちの通知の回数が1つ減り、6回で全部「失敗」になる | コードで確かめた。Q-73 の決めを変えるので Q-76 (1)の回答で `1d2137a` で直した |
| R19-2 | 低 | 送らない設定に変えて起動すると、待ちの通知が「送信中」のまま残る | コードで確かめた。Q-76 (2)の回答で `1d2137a` で直した |
| R19-3 | 低 | 360px の幅で、ひな形の最後の3行が欄の中のスクロールの下に隠れる | 目安が1つの写しでは収まるが、折り返しが増えると隠れる。Q-76 (3)の回答で `1d2137a` で直した |
| R19-4 | 低 | 発送済みの注文のひな形で、時期が過去の予定になる | Q-76 (4)の回答で `1d2137a` で直した |
| R19-5 | 低 | 決済の途中で範囲の設定を広げると、同意の文に無かった通知が届きうる | 受け入れた（Q-74 の (4) の内）。DD-7 に残る危険として書いた |
| R19-6 | 低 | ひな形の金額の行が同じ額を2回書く | Q-76 (5)の回答で `1d2137a` で直した |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。

### Q-76 の反映（2026-12-23）

依頼者の返事で5点を採り（(4) の文は言い直した2つ）、`1d2137a` で直した。

- RED: 直す前の版で、続けて起動し直したときの送信、送らない設定での待ちの行、発送済み・受け渡し済みの案内、金額の行が、期待との違いで落ちた。幅360pxと320pxで欄に収まるかは、欄の高さを決める数が小さい版で落ちた。
- GREEN: `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、ブラウザの `TestCheckout｜TestAdminScreenshots｜TestLayout｜TestCartHTMX`、`-race` の `^TestShop(Mail｜Acceptance｜Canary)`。`-race` では初め `TestShopMail_TriedAgainAtStart` が落ちた。試験の補助が、宛先を読んでいる途中で送信を止めていたため。回が終わってから止めるように直し、`-race` で15回続けて通り、`^TestShop` を流し直した（製品のコードは変えていない）。詳細の画面を 1100px と 360px で目で見た。
- 誤りを入れた版は7通りとも落ちた: 早めた分も数える、1分をあけない、待ち時間を示された行も早める、送らない設定で何もしない、止まった行を区別しない、発送済みの案内を出さない、発送日の代わりに支払いの日を書く。
- 差分の点検（実装した側が読んだ記録）: 残したこと: (V-5、低) 広い幅では、ひな形の欄の下が空く（狭い幅に合わせた高さのため）。(V-6、低。前からの動き) 送り始めた直後に止める合図が来ると、宛先の読み取りがやめになり、その行は権利の5分が切れてから送り直される。回数は1つ進む。(V-7、低) 早めてから試すまでの短い間、詳細の「n回失敗」が1つ少なく出る。
- 未実施: 独立した再レビュー、本物のサービスでの確認、文面を人が読むこと。

### TASK-15 の直しの再レビュー（review-brief-25）の結果と扱い

Fable の再レビュー（[review-brief-25.md](review-brief-25.md)、読んだ版 `1d2137a`）の判定は「直さずに進めてよい」（低3件、人に決めてもらう問い1件）。R19-1〜R19-4・R19-6 はふさがり、R19-5 は受け入れのまま残るとされた。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・`-race` を流し、ひな形の欄を幅320px・360px・1100pxで測った。ブラウザの試験はその環境で未実施（作った側は流して通った）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R20-1 | 低 | 送らない設定で販売業者の設定を消すと、ひな形の販売業者の行が空になる | Q-77 (1) の回答で `7d53caf` で直した。独立したレビューは TASK-16 と一緒に行う |
| R20-2 | 低 | 送らない設定で1回起動すると、設定を戻しても、失敗になった通知は自動では送られない | Q-77 (2) の回答で、動きは変えず、`7d53caf` で README に書いた |
| R20-3 | 低 | 広い画面では、ひな形の欄の下が空く | 残した（V-5 と同じ。害は無い） |

- 指摘にしない気づき: 発送の時刻の無い発送済みの注文では、日付の例が「1月1日」になる。画面からの保存では必ず入るので、残した。
- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。
- 完了前の監査は、Q-77 の回答を反映した後に行う。

### 完了前の監査（TASK-15。2026-12-23）

`dev-completion-audit`（main は `90f966d`。`1a1bf0b` から `skills/` の中は変わっていない）で監査した。実装した側が監査した（独立した監査ではない）。控え: 試験は、`7d53caf` と同じ中身の作業ツリーで流した。流した後に変えたのは文書だけ。監視した範囲: `features/shop/`、`test/`、`docs/domain/`、`README.md`、`docs/plans/shop/`。道: 通常の道。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 人が、Stripe のテスト環境と、使う送信サービスの本物のアカウントで確かめる: 支払いから承諾等の通知が1通届くこと、文を読んで分かること、送れないときに注意書きとひな形で自分で送れること（TASK-14 の手順と一緒に行う）。
2. `7d53caf`（Q-77 の直し）を、作っていない担当が見る（TASK-16 のレビューに含める）。

| 完了条件の項目 | 証拠（`7d53caf` と同じ中身で流した） | 段 |
|---|---|---|
| AC-5・AC-14（この作業の部分） | E2E-1（`TestCheckout_BuyAndGetTheNotice`）、TC-138・TC-139 | 1（偽の Stripe と送信サービス。本物との差は手順1） |
| AC-47・AC-48・AC-49 | TC-138・TC-139・TC-141・TC-142・TC-165・TC-251・TC-254 | 1（同上） |
| AC-69 | TC-157・TC-158・TC-255〜TC-259、E2E-9（`TestCheckout_NoticeFailsAndIsSentByHand`） | 1（同上） |
| AC-84・AC-88 | TC-164・TC-199・TC-209・TC-210・TC-212・TC-253 | 1 |
| AC-86 | TC-60 | 1 |
| 起動の時の送り直しと、送らない設定（Q-73・Q-76） | TC-252・TC-257 | 1 |
| 全体の試験とブラウザの試験 | `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、`TestCheckout｜TestAdminScreenshots｜TestLayout｜TestCartHTMX` | 1 |
| 差分の安全の点検 | review-brief-24・25 の結果。`1d2137a` まで届いている。`7d53caf` は固定の文の追加だけで、手順2で見る | 2 |
| 人の決定待ち | 無し（Q-73〜Q-77 は確定） | — |

- 残作業: 別の課題として切り出し済み: 出荷の知らせ（TASK-16）、全部の流れを通すカナリア（TASK-19）。残したもの: R19-5・R20-3・V-5〜V-7。
- 確定の候補にするパス: TASK-15 と、その追加と直しの変更の事実の行のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe と送信サービスでの確認、読み上げのソフトとスマホの実機での確かめ。`-race` は `1d2137a` と同じ中身で流した（`7d53caf` は同時の処理を変えていない）。

## TASK-16 出荷の知らせ

テストを先に書いて実装した（`dev-test-first`、main `90f966d`）。版 `af58963`。

- テストする境界: 注文の編集・送り直しの確認と操作・`RunMailOnce` から入れ、`shop_mails` の行、偽の送信サービスが受けた要求、詳細・編集・確認の画面、記録で確かめる。
- RED: `test/shop_shipment_test.go` の12件が、行ができない、文が出ない、送り直しの経路が無いなど、機能が無いことで落ちた（実装前の `bc1fe08` に試験だけを入れて、12件とも理由を見た）。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。`-race` の `^TestShop(Shipment｜Mail｜Acceptance｜Canary)` は通った。ブラウザの `TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots` は、次の1件を直した後に通った。E2E-2・E2E-3・E2E-10 は `TestCheckout_ShipAndNotify`・`TestCheckout_HandOverWithoutMail`・`TestCheckout_ShipmentTakenBack`。
- E2E-9 の `TestCheckout_NoticeFailsAndIsSentByHand` が、行が1つ増えて画面の高さが変わったことで落ちた。測ると、リンクで移った先の位置が丸めで -0.16px で、はみ出しは無かった。判定を「0以上」から「-1より大きい」に緩めた。
- 送り直しの確認を 1100px と 360px、失敗の詳細を 1100px、編集を 360px で目で見た。
- E2E の受入の文との差: 運送会社・番号は同じ。E2E-3 の送料は試験の設定の手渡しの額。
- 大事な分岐（作る条件、文面の切り替え、送り直しの条件、送っている最中、取り消し、印、役割、記録）に誤りを18通り入れ、18通りとも落ちた。
- 個人情報: `TestShopCanary_PersonalInformation` に、出荷の知らせの成功・失敗・送り直しの確認を足した（TC-170 の全体）。送り状番号も記録に出ないことを確かめた。

### 差分の点検（TASK-16）

実装した側が読んで点検した記録。実行した検証ではない（`dev-diff-check`、main `90f966d`、版 `af58963`、2026-12-23）。照らした期待: AC-14・AC-42・AC-51・AC-54・AC-56〜AC-59・AC-64・AC-68・AC-72・AC-83、SHOP-INV-29・31・40〜42・44・45・57・62・64、TR-5・TR-16・TR-20・TR-21、DD-5〜DD-7・DD-9・DD-13、SCR-8〜SCR-10、AGENTS.md の1節。

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-8 | 中 | 期待: MSG-2 の「送り直しのときだけ」の1文。実際: 送り直しかを知る欄が無いので、いつも正しい1文に替えた | Q-78 で採った（2026-12-23） |
| V-9 | 低 | 担当が決めた細部（失敗の理由ごとの文、印を出す範囲、送っていないことの表示、戻した注文の注意） | 同上 |
| V-10 | 低 | 待ちの間に設定を「送らない」に変えて起動しても、承諾等の通知を送る設定が残っていれば、待ちの出荷の知らせは送られる（設定は発送済みにする時に見る。承諾等の通知と同じ扱い） | 残した。README に、設定を見る時を書いた |
| V-11 | 低 | 送っている最中に送り状番号だけを直すと、前の番号の知らせが届きうる | 残した。送り直しで直せ、編集の画面に案内がある |
| V-12 | 低 | 担当が落ちて権利が切れた後に発送済みから戻すと、届いていたかもしれない知らせも「まだ送っていなかった」と出る | 残した（送信サービスに確かめる手段が無い） |

- 承認境界: 新しい依存・保存する項目・外部への通信の種類・CSS/JS・公開範囲の変更は無い（`shop_mails` に列は足していない）。
- 見なかったもの: 性能（1回の保存で書く行が1つ増えるだけのため）。
- 未実施の検証: 独立したレビュー、本物の Stripe と送信サービスでの確認、文面を人が読むこと、読み上げのソフトとスマホの実機。

### TASK-16 のレビュー（review-brief-26）の結果と扱い

Fable のレビュー（[review-brief-26.md](review-brief-26.md)、読んだ版 `962c9e9`）の判定は「直さずに進めてよい」（低6件、人に決めてもらう問いは無し）。`7d53caf`（Q-77）への指摘は無い。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・`-race`（出荷の知らせ・承諾等の通知・メール・カナリア・注文）を流し、送り直しの確認・詳細・編集を幅360pxで見た。ブラウザの試験はその環境で未実施（作った側は流して通った）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R21-1 | 低 | 送り直しの確認の画面を開いた後に運送会社や番号が直されると、見せた文と違う中身（直した後の値）で送られる | コードで確かめた。Q-79 (1)の回答で `0bbbe39` で直した |
| R21-2 | 低 | 設定を「送らない」に変えても、待ちの出荷の知らせは、承諾等の通知を送る設定が残っていれば送られる | V-10 と同じ。受け入れる（発送済みにした時の設定で決める。Q-78）。DD-7 に書く |
| R21-3 | 低 | 不達のとき、注意書きと「送り直す」の上の文が食い違って読める | コードで確かめた。Q-79 (2)の回答で `0bbbe39` で直した |
| R21-4 | 低 | 送っている最中に戻す保存をしたときのエラーが長く、幅360pxで10行ほどになる | コードで確かめた。Q-79 (3)の回答で `0bbbe39` で直した |
| R21-5 | 低 | 送り直しの確認の本文が1つの段落で、読み上げで区切りが伝わりにくい | `0bbbe39` で直した（キットの部品 `paragraphs`） |
| R21-6 | 低 | 送り直しの回数に上限が無い | 直さない（1回ごとに確認の画面と記録がある） |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。

### Q-79 の反映（2026-12-23）

依頼者の返事で3点を採り、R21-5 と合わせて `0bbbe39` で直した。

- RED: 直す前の版で、確認の画面に見せた値が無い、変わった後の「送り直す」が受け付けられる（303 で待ちになる）、状態ごとの文が無い、本文が段落に分かれていないこと、エラーに長い説明が残っていることで落ちた。
- GREEN: `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、ブラウザの `TestCheckout｜TestAdminScreenshots｜TestLayout｜TestCartHTMX`、`-race` の `^TestShop(Shipment｜Mail｜Acceptance｜Canary)`。本文の段落を部品に替えた後は、`-race` は `^TestShop(Shipment｜Canary)` だけ流した。
- 誤りを入れた版は7通りとも落ちた: 中身・番号・運送会社の変化を見ない、前の中身で出し直す、理由を出さない、不達でもほかの失敗の文、失敗でも番号を直したときの文。
- 画面: 確認の画面（360px・1100px）と、中身が変わって出し直した画面（320px）を見た。初めの版は、段落の間が無くなり見た目が変わったので、キットの部品に替えて直した。
- 差分の点検: 実装した側が読んで点検した記録。実行した検証ではない。見せた値はサーバーが作った運送会社と番号で、宛先は添えない。照らし合わせと待ちに戻す更新は同じトランザクション。新しい保存する項目・依存・CSS/JS・外部への通信は無い。
- 未実施: 独立したレビュー、本物の Stripe と送信サービスでの確認、読み上げのソフトとスマホの実機。

### TASK-16 の直しの再レビュー（review-brief-27）の結果と扱い

Fable の再レビュー（[review-brief-27.md](review-brief-27.md)、読んだ版 `0bbbe39`）の判定は「直さずに進めてよい」（新しい指摘は無し、人に決めてもらう問いも無し）。R21-1・R21-3〜R21-5 はふさがり、R21-2・R21-6 は受け入れのまま残るとされた。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・`-race` を流し、中身が変わった後の要求を足した試験で確かめた。ブラウザの試験はその環境で未実施（作った側は流して通った）。安全の点検で、一覧に無い脅威と、外れた守りは無し。残った一時のものは、前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。

### 完了前の監査（TASK-16。2026-12-23）

`dev-completion-audit`（main `409574b`）で監査した。実装した側が監査した（独立した監査ではない）。監視した範囲: `features/shop/`、`test/`、`docs/domain/`、`README.md`、`docs/plans/shop/`。道: 通常の道。

監査の途中で変化があった: TC-260 のうち「設定が『送らない』の注文では、送り直しを勧めない」を確かめる試験が無いことを見つけ、監査を止めて試験だけを足した（`0196a88`、`TestShopShipment_NoResendAdviceWhenOff`。製品のコードは `0bbbe39` から変わっていない。送り直しをいつも勧める誤りを入れた版で落ちた）。足した後に、`test/` の全部を流し直した。その後に変えたのは文書だけ。

判定: **条件付き**。次の手順の後に、監査をやり直す。

1. 人が、Stripe のテスト環境と、使う送信サービスの本物のアカウントで確かめる: 発送済みにすると出荷の知らせが1通届くこと、番号を直して送り直すと直した番号で届くこと、文を読んで分かること（TASK-14・TASK-15 の手順と一緒に行う）。

| 完了条件の項目 | 証拠（製品のコードは `0bbbe39`、試験は `0196a88`） | 段 |
|---|---|---|
| AC-56・AC-57 | E2E-2（`TestCheckout_ShipAndNotify`）、E2E-3（`TestCheckout_HandOverWithoutMail`）、TC-125・TC-143・TC-145〜TC-148・TC-198・TC-262 | 1（偽の Stripe と送信サービス。本物との差は手順1） |
| AC-58・AC-68 | E2E-2、TC-144・TC-149〜TC-152・TC-207・TC-263 | 1（同上） |
| AC-59 | TC-156・TC-260・TC-261。画面の文は、受入条件の「出荷の知らせの送信に失敗」でなく、Q-78 で採った文（理由ごとの注意書きと、状態「失敗」） | 1（同上） |
| AC-72・AC-83 | E2E-10（`TestCheckout_ShipmentTakenBack`）、TC-161〜TC-163 | 1（同上） |
| AC-14・AC-54・AC-64（この作業の部分） | E2E-3 | 1（同上） |
| AC-42・AC-51（この作業の部分） | TC-170（`TestShopCanary_PersonalInformation`。出荷の知らせの成功・失敗・送り直し）、TC-182 のうち L-11・L-12 の出荷の知らせの分 | 1（全部の流れは TASK-19） |
| 役割 | TC-119 の送り直しの部分 | 1 |
| 全体の試験とブラウザの試験 | `0bbbe39` で `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、`TestCheckout｜TestAdminScreenshots｜TestLayout｜TestCartHTMX`。`0196a88` で `test/` の全部 | 1・2 |
| 差分の安全の点検 | review-brief-26・27 の結果。製品のコードの最後の変更 `0bbbe39` まで届いている | 2 |
| 人の決定待ち | 無し（Q-78・Q-79 は確定） | — |

- 指摘: 無し（上の TC-260 は監査の中で見つけ、足した）。
- TASK-15 の監査の手順2（`7d53caf` を作っていない担当が見る）は、review-brief-26 で済んだ（指摘は無し）。TASK-15 に残るのは手順1だけ。
- 残作業: 別の課題として切り出し済み: 全部の流れを通すカナリアとログの表（TASK-19）、返金（`docs/plans/shop-refund-plan.md`）。残したもの: R21-2・R21-6・V-10〜V-12。
- 確定の候補にするパス: TASK-16 と、その直しの変更の事実の行のとおり。除くものは無い。
- 実施しなかったこと: 本物の Stripe と送信サービスでの確認、読み上げのソフトとスマホの実機での確かめ。

## TASK-17 保持と削除

テストを先に書いて実装した（`dev-test-first`、main `409574b`）。版 `730b2fe`。

- テストする境界: 片づけは `Purge` と Core の `PurgeExpiredSessions` から、設定は起動から、Cookie は `ResolveOwner` を通る要求から入れ、DB の行、管理画面の一覧と詳細、`Set-Cookie`、記録で確かめる。
- RED: 実装前に、終わった注文が残る、不正な日数で起動する、消えた注文の保存が通る、Cookie が延びないことで落ちた。`TestShopRetention_OffByDefault` と `TestShopCart_GoneAfterThirtyDays` は、今の動きを固める試験なので初めから通った（誤りを入れた版で落ちることを確かめた）。`TestShopRetention_RemovesInBatches` は実装の後に足し、誤りを入れた版で落ちることを確かめた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。`-race` の `internal/web`・`features/shop`・`^TestShop(Retention｜Cart｜Thanks｜Webhook｜Order)` は通った。ブラウザの `TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots` は、設定の不備のログ（V-13）を足す前の同じ変更で通した。
- TC-21 の (1) は、既にある `TestShopThanks_DeleteAllRemovesTheLink`（`/account/delete-all` でカートの行が0になる）で確かめている。E2E-8 は、`TestShopRetention_RemovesOldFinishedOrders`・`_OffByDefault`（片づけ、保存、一覧と詳細）と、次の実際の起動で確かめた。
- 実際のサーバー: 写しで `make add-shop` をしてビルドし、注文7件を DB に置いて起動した。設定なしの起動では7件とも残った。30 で起動すると、31日前の発送済み・受け渡し済み・キャンセルの3件だけが消え、29日前の発送済み、99日前の要確認の印のある発送済み・支払い済み・製作中は残り、`purged=3` の記録が1行出た。0 では起動せず、設定の名前がログに出た。
- 大事な分岐（境目、要確認、状態、古い順、設定なし、0、上限、件数、Cookie の延長・重なり・知らない Cookie、セッションと所有者の片づけ）に誤りを14通り入れ、14通りとも落ちた。
- 前の決まりを変えた試験: `TestShopCart_CookieOnlyWhenAdding` の「2回目は Cookie を出さない」と、完了の案内の「Cookie が無い」は、Q-59 で「同じ値の期限だけを延ばす」に変えた。新しく発行しないことは続けて確かめる。
- 索引: 削除の問い合わせは `idx_shop_orders_status`（状態と更新時刻）を使う（`EXPLAIN QUERY PLAN`）。
- ほかの機能への影響（Q-59）: `ResolveOwner` を通るのは、Core の画面（独自のトップが無いとき）とカート・完了の案内だけ。お知らせ・カタログ・固定ページ・お問い合わせ・管理画面・通知の受け口は通らないので、応答は変わらない。共有のキャッシュを許す応答には、この Cookie は付かない。

### 差分の点検（TASK-17）

実装した側が読んで点検した記録。実行した検証ではない（`dev-diff-check`、main `409574b`、版 `730b2fe`、2026-12-23）。照らした期待: AC-10・AC-52・AC-53、SHOP-INV-8・9・27・47・48・49、TR-9、DD-6（同時の操作、索引）、DD-7（J-4）、DD-9（L-13）、DD-10（G-2）、S-8、Q-59、AGENTS.md の1節・2節。

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-13 | 高 | 期待: AC-53 の「設定の不備を示すエラーを出す」。実際: 物販だけが理由をログに出さず、起動した人には `feature init failed` しか見えなかった（TASK-1 から。実際に起動して見つけた。試験はエラーの値だけを見ていた） | 直した。ほかの機能と同じ `shop config invalid` を出す。物販の設定の全部に効く。値とパスは出さない |
| V-14 | 中 | 期待: DD-6 の「後の保存は `transition_not_allowed`」。実際: 注文が無いので 404 | Q-80 の (4) で採った（2026-12-23） |
| V-15 | 低 | 担当が決めた細部（日数の上限、要確認の読み方、プライバシーポリシーの文） | Q-80 の (1)〜(3) で採った（2026-12-23） |
| V-16 | 低 | 保持の日数を30より短くすると、消えた注文は同じ送り状番号の照らし合わせ（30日の内）に入らない | 残した。README の設定の表に書いた |
| V-17 | 低 | 消した注文は、消す前の `backup` の複製に残る | 残した。`docs/data-inventory.md` の16節に書いた。運営者向けの手順は TASK-18 |
| V-18 | 低 | README の物販の説明に「今は1通も送られません」が残っていた（TASK-15・16 の後は誤り） | 直した |

- 作りの観点: 置き場所（判断の範囲は `PurgeOrders` の1文と設定、手順は `Purge`）、依存の向き（増えていない）、用語、責務、共通化（Cookie の発行と延長を1つの関数にした）、残り物を見た。
- 仕様の観点: 受入条件、業務規則、状態遷移、記録、横断の関心事（所有者の分離、個人情報を記録に出さない）、設計の判断、既存の動き、テストを見た。
- 承認境界: 保持の日数の設定と Cookie の期限の延長は、設計と Q-59 で採ったもの。新しい依存・保存する項目・外部への通信・CSS/JS・公開範囲の変更は無い。
- 見なかったもの: 大量の注文での速さ（1回500件までに抑えている）。
- 未実施の検証: 独立したレビュー、本物の Stripe と送信サービスでの確認、30日を実際に待つ確認。

### TASK-17 のレビュー（review-brief-28）の結果と扱い

Fable のレビュー（[review-brief-28.md](review-brief-28.md)、読んだ版 `ef9ce1c`）の判定は「直さずに進めてよい」（低〜中1件、低4件、人に決めてもらう問い1件）。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・関係する試験の `-race` を流し、Cookie とキャッシュの組を10の経路で実行して見た。ブラウザの試験は、レビュー担当の環境で起動せず未実施。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R23-1 | 低〜中 | 保持の日数を設定して起動した直後に、戻せない削除が始まり、打ち間違いに気づく間が無い | コードで確かめた（`Server.Run` が待ち受けの前に `Purge` を呼ぶ）。Q-81 の (1) の回答（P-1 の案A）で `6c5309c` で直した |
| R23-2 | 低 | セッションの Cookie の付いた応答をキャッシュさせない守りが、`PublicCache` の注釈だけ | コードで確かめた。今は起きない。Q-81 の (2) の回答で `6c5309c` で直した |
| R23-3 | 低 | 送れなかった通知の印のある注文も、日数を過ぎれば消える | 仕様（SHOP-INV-49）のとおり。Q-81 の (3) の回答で、README の説明に足した（`6c5309c`） |
| R23-4 | 低 | 起動の時に時計が進んでいると、古くない注文まで消える | R23-1 の直しで小さくなった（起動の時の回では消さない） |
| R23-5 | 低（仮説） | 日数がごく短いと、消えた注文の支払いの通知が後から別の出来事として届き、「注文の無い支払い」と知らされうる | 直さない（受け入れ）。通知の出来事は30日覚えて二重に処理しない。当たるのは、通知が届かず定期の照会で支払い済みになり、数日の内に発送して消えた注文の再送だけで、結果は余分な知らせ1通 |

- 安全の点検: 外れた守りは無し。一覧に無い脅威は、R23-2 の形だけ（今は起きていない）。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。

### Q-81 の反映（2026-12-23）

テストを先に書いて直した（`dev-test-first`、main `409574b`）。版 `6c5309c`。

- RED: 起動の時の回で消えて記録が無いこと、セッションの Cookie の付いた応答が `public` になること（延長・消去・後からの発行の3つ）で落ちた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。`-race` の `internal/web` と `^TestShop(Retention｜Cart｜Thanks)` は通った。ブラウザの `TestCheckout｜TestLayout｜TestCartHTMX` は通った。
- 誤りを入れた版: 起動の時も消す、いつまでも消さない、いつも Info、要確認を条件から外す、`PublicCache` が Cookie を見ない、後から付けた Cookie で指定を戻さない、の6通りとも落ちた。
- 実際のサーバー: 写しで `make add-shop` をしてビルドし、31日前の終わった注文2件と29日前の1件を置いて 30 で起動した。3件とも残り、`shop retention`（`days=30`、`due=2`、Warn）が1行出た。1時間後の回は待っていない（`Purge` の2回目は試験で確かめた）。
- 試験の補助: `newRetentionShop` は、起動の時の回を済ませてから返す（TC-177・TC-179・TC-265 は次の回を見る）。
- 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）: 消す条件は `dueOrders` の1つの定数で、数える問い合わせと消す問い合わせがそろう。片づけは1つずつしか走らない（起動の時は待ち受けの前、その後は1つの繰り返し）ので、印に排他は要らない。`Cache-Control` を自分で `public` にする所は `/static/` の版つきと固定ページの2か所で、どちらもセッションを通らない。
- 未実施の検証: 独立したレビュー、1時間を実際に待つ確認、前段の CDN を挟んだ確認。

### TASK-17 の直しの再レビュー（review-brief-29）の結果と扱い

Fable の再レビュー（[review-brief-29.md](review-brief-29.md)、読んだ版 `6c5309c`）の判定は「直さずに進めてよい」（低2件、人に決めてもらう問いは無し）。R23-1・R23-2 はふさがり、R23-4 は小さくなり、R23-3・R23-5 は決めたとおり残るとされた。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）・`-race` を流した。ブラウザの試験はその環境で未実施（作った側は流して通った）。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R24-1 | 低 | キャッシュの守りは、`PublicCache` を通る指定と `public` で始まる指定にだけ効く。今、セッションを通る画面にほかの書き方は無い | 全部の経路を Cookie つきで回る試験を TASK-19 に入れる（TASK-19 の行に足した） |
| R24-2 | 低 | 1時間たたずに止まる動かし方では、注文がいつまでも消えない | Q-81 で採った動き。README に1文足した（`6635015`） |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。

### 完了前の監査（TASK-17。2026-12-23）

`dev-completion-audit`（main `409574b`）で監査した。実装した側が監査した（独立した監査ではない）。監視した範囲: `features/shop/`、`internal/web/`、`test/`、`docs/domain/`、`docs/data-inventory.md`、`README.md`、`docs/plans/shop/`。道: 通常の道。開始の控えは `6635015`（作業場所に変更なし）。途中で変えたのは、この記録と作業の一覧だけ。

判定: **条件付き**。AC-10・AC-52・AC-53 は、本物の Stripe や送信サービスに頼らずに確かめられ、TASK-17 の中に足りない確認は無い。ただし、先の作業の TASK-12（注文の編集）が、人の本物の環境での確認を待って「進行中」なので、TASK-17 の状態も「進行中」のままにする（作業の一覧の検査は、先の作業が終わる前に「終わり」にすると落ちる）。次の手順の後に、監査をやり直す。

1. TASK-12 の確認（人が Stripe のテスト環境で行うもの）が済み、TASK-12 が「終わり」になる。

| 完了条件の項目 | 証拠（製品のコードの最後の変更は `6c5309c`） | 段 |
|---|---|---|
| AC-10 | TC-21（`TestShopThanks_DeleteAllRemovesTheLink`・`TestShopCart_GoneAfterThirtyDays`）、TC-22、TC-264、TC-267。画面と `/privacy` の文も「最後の利用から30日」にそろった | 1（30日は時刻を動かして確かめた） |
| AC-52 | E2E-8、TC-177・TC-178・TC-265・TC-266。実際のサーバーで、定期の処理が消すことを確かめた（下） | 1 |
| AC-53 | TC-175・TC-179、実際のサーバーの起動（設定なしで消えない。0 で起動せず、設定の名前がログに出る） | 1 |
| 編集との重なり（TC-180）、記録（TC-182 のうち L-13・L-18） | `TestShopRetention_EditAndRemovalTogether`・`_RemovesOldFinishedOrders`・`_NothingIsRemovedAtStart` | 1 |
| 全体の試験とブラウザの試験 | `6c5309c` で `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、`-race`、`TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots`。`6635015` で README とドメインの突き合わせの試験 | 1 |
| 差分の安全の点検 | review-brief-28・29 の結果。製品のコードの最後の変更 `6c5309c` まで届いている | 2 |
| 人の決定待ち | 無し（Q-59・Q-80・Q-81 は確定） | — |

- 実際のサーバーでの定期の処理: 写しで、片づけの間隔だけを1時間から4秒に縮めてビルドし、注文7件を置いて動かした。設定なしでは7件とも残った。30 では、起動の時に `shop retention`（`due=3`）が1行出て、次の回に発送済み・受け渡し済み・キャンセルの3件だけが消え（`purged=3`）、29日前の発送済み・要確認の発送済み・支払い済み・製作中は残った。
- 指摘: 無し。
- 残作業: 別の課題として切り出し済み: プライバシーポリシーの注文の記載と公開の手順（TASK-18）、全部の経路の Cookie とキャッシュの試験、全部の流れを通すカナリアとログの表（TASK-19）。残したもの: R23-3・R23-5・V-16・V-17。
- 確定の候補にするパス: TASK-17 と、その直しの変更の事実の行のとおり。除くものは無い。
- 実施しなかったこと: 1時間と30日を実際に待つ確認、前段の CDN を挟んだ確認。

## TASK-18 プライバシーポリシーと公開の手順

テストを先に書いて実装した（`dev-test-first`、main `409574b`）。版 `6f6c4bc`。

- コミットの分け方: 担当の誤りで、`3a0f198`（件名は feat）には形式モデルの移動だけが入り、コード・試験・文書は次の `6f6c4bc`（件名は docs）に入った。push の後に気づいたので、履歴は書き換えない。
- テストする境界: 起動した構成の `GET /privacy` の HTML と、文書の節の文字。
- RED: 物販の節が無い（設定4通り）、サイトの決まった文が食い違う、手順書に物販の節が無い、で落ちた。TC-184 は今の動きを固める試験なので初めから通った。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザの `TestCheckout｜TestLayout｜TestCartHTMX` は通った。
- 誤りを入れた版: 日数の設定を見ない、メールなしでも送信の行を出す、Link を書かない、送信サービスの名前が固定、出荷だけでも受付と書く、社内向けにする、セッションの印を付けない、破棄の案内を出さない、いつもセッションの文にする、の9通りとも落ちた。最後の1つは、初めの試験では落ちなかったので、Cookie を使わない機能の説明を足して落ちるようにした。
- 実際のサーバー: 写しで物販と公開のサイトを有効にしてビルドし、幅1200と375で `/privacy` を開いて画面を見た。横のはみ出しは無い。破棄の画面へ移れ、見るだけでは Cookie が付かない。
- Stripe の手順は、公式の資料（`docs.stripe.com` の `keys/restricted-api-keys`・`webhooks`・`payments/link/checkout-link`・`testing`・`currencies`。2026-12-23 取得）で確かめた。通知の宛先は、画面のおすすめが Thin で、このサイトの受け口は Snapshot（`data.object.id` がある形）だけを読むので、手順に書いた。実際の管理画面では確かめていない。
- 手順書の、表を消す SQL は、`migration.sql` から作った空の DB（外部キーあり）で流し、`shop_` の表が残らないことを確かめた。
- 形式モデル: `docs/domain/models/shop/` へ移し、実装の関数との対応の表に書き直した。モデルの中身は変えず、再検査もしていない。

### 差分の点検（TASK-18）

実装した側が読んで点検した記録。実行した検証ではない（`dev-diff-check`、main `409574b`、版 `6f6c4bc`、2026-12-23）。照らした期待: AC-45・AC-80・AC-82、SHOP-INV-50・67、DD-1（T-9 の移す）、DD-9、review-brief-14・16・17 から送った項目、AGENTS.md の1節・2節。

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-19 | 中 | 公開のサイトの `/privacy` が「公開ページの閲覧ではCookieを照合せず」と書き、カートの動きと合わない。カートを消す入口も、公開のサイトには無かった（TASK-6 から） | 直した。Q-82 の (2) で採った（2026-12-23） |
| V-20 | 中 | DD-9 の一覧で、`shop retention` の鍵 L-14 が、前からある `shop settings changed` と重なっていた（Q-81 の反映の時の担当の誤り） | 直した。`shop retention` を L-18 にした。review-brief-29 の文は送った時のまま |
| V-21 | 低 | 担当が決めた文と手順の細部 | Q-82 の (1)・(3)・(4) で採った（2026-12-23） |
| V-22 | 低 | メールを送る設定から送らない設定に変えると、前の注文の同意と送信の状態は残るのに、`/privacy` の行からは消える | Q-83 の (1) で、注文の記録の行に設定によらず出すようにした（`4625748`） |

- 作りの観点: 置き場所（文は物販、決まった文の切り替えは Core の `UsesSession` の印だけ。Core は物販を知らない）、用語、責務、共通化（表の見せ方は既にある部品）、残り物を見た。
- 承認境界: 新しい依存・保存する項目・外部への通信・CSS/JS・公開範囲の変更は無い。
- 未実施の検証: 独立したレビュー、Stripe の実際の管理画面とテスト環境での手順の確認、法的な確認（運営者が行う）。

### TASK-18 のレビュー（review-brief-30）の結果と扱い

Fable のレビュー（[review-brief-30.md](review-brief-30.md)、読んだ版 `6f6c4bc`）の判定は「直さずに進めてよい」（低6件と、確かめた結果1件。人に決めてもらう問いは無し）。レビュー担当は写しで `go vet` と全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）を流し、`/privacy` を幅360と1100で見た。手順書のログの名前、表の名前、設定の名前、形式モデルの対応の表の関数は、コードと機械で照らして合っていた。公式の文書は、レビュー担当は読み直していない。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R25-1 | 低 | Stripe へ渡すものの文に、決済の画面に出すお届けの時期などの案内が入っていない | コードで確かめた（`submitText`）。Q-83 の (1) の回答で `4625748` で直した |
| R25-2 | 低 | ご注文の記録の項目に、書いていない列がある。メールをやめると、残っている同意の記録の文も消える（V-22 と同じ） | Q-83 の (1) の回答で `4625748` で直した |
| R25-3 | 低 | 手順書に、メールの鍵のファイルの作り方が無い | Q-83 の (3) の回答で `4625748` で直した |
| R25-4 | 低 | テストの鍵のまま公開したことに気づく手がかりが無い | Q-83 の (3)・(4) の回答で `4625748` で直した |
| R25-5 | 低 | ログの表に `shop mail run failed`・`shop stripe read failed`・`shop config invalid` が無い | Q-83 の (3) の回答で `4625748` で直した |
| R25-6 | 低 | 日数だけでは分かりにくい、「確かめている途中」の意味が伝わらない、見出しの「保存項目」「保持期間」と中身の「保存しません」が合わない | Q-83 の (1)・(2) の回答で `4625748` で直した |
| R25-7 | — | `TestPrivacy_AdminAuthNotice` の変更は、確かめを弱めていない | 指摘ではない |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。

### Q-83 の反映（2026-12-23）

テストを先に書いて直した（`dev-test-first`、main `409574b`）。版 `4625748`。

- RED: 足りない文、年の添え方、表の見出し、テスト用の鍵の警告（0行）、手順書の行が無いことで落ちた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザの `TestCheckout｜TestLayout｜TestCartHTMX` は、最終の版で通った。
- 誤りを入れた版: 年を添えない、365日を日で書く、テストの鍵を知らせない、絞ったテストの鍵を見ない、本番の鍵でも知らせる、鍵の値を出す、見出しとカードの項目名がずれる、の7通りとも、それぞれを見る試験が落ちた。
- 画面: `/privacy` を幅1200と360で見た。横のはみ出しは無い。
- 既存の試験の変更: `AUTH_ORIGIN` の試験の「警告が無い」を、`setting=AUTH_ORIGIN` の警告が無いことに絞った（試験の鍵がテスト用なので、新しい警告が必ず出るため）。
- 途中で1度落ちた試験: `TestCartHTMX_RecalculatesWhenFieldsChange` が、誤りを入れた版の試験4つと同時に流したとき、最後の行を外した後の空のカートの画面を待って時間切れになった。単独で6回、計算の負荷をかけて34回流しても再現しなかった。原因は確かめられていない（仮説: 重い負荷で5秒の待ちを超えた）。この直しはカートの画面に触れていない。
- 差分の点検（実装した側が読んで点検した記録。実行した検証ではない）: 警告は設定の名前と決まった文だけで、鍵の値を含まない。年の丸めは0.5年の単位で、正確な日数を必ず並べて書く。表の見出しは機能ごとの表だけを変え、Core の表（保存する項目だけ）と、ログイン後の画面の表は「保存項目」「保持期間」のまま（Q-83 の (2) の範囲）。手順書に初めに書いた `/healthz` は、このキットに無いので消した。設計で足す文書は無い。新しい依存・保存する項目・外部への通信・CSS/JS・公開範囲の変更は無い。
- 未実施の検証: 独立したレビュー、Stripe の実際の管理画面と本番の鍵での確認。

### TASK-18 の直しの再レビュー（review-brief-31）の結果と扱い

Fable の再レビュー（[review-brief-31.md](review-brief-31.md)、読んだ版 `4625748`）の判定は「直さずに進めてよい」（低2件、人に決めてもらう問いは無し）。R25-1〜R25-6 は全部ふさがったとされた。レビュー担当は写しで `go vet`・全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた）、年の添え方15通り、鍵の頭の見分けを流した。ブラウザの試験は、レビュー担当の環境では起動しなかった。

| 指摘 | 重大度 | 中身 | 扱い |
|---|---|---|---|
| R26-1 | 低 | 本番の鍵に替えた後の確かめで、通知が届いていなくても、1〜2時間たつと定期の照会で「支払い済み」になり、気づけない | コードで確かめた（`sweepOverdue`）。`f6a8115` で手順書の文を直した。決済待ちの注文は「注文の管理」に出ない（`order_read.go`）ので、「決済待ちのままなら」という前の文も合っていなかった。「数分たっても一覧に出ないなら」に直した。この文は再レビューの後の直し |
| R26-2 | 低 | ログイン後の画面の表の見出しは、前の言い方のまま | 直さない（中身は保存するものだけで、食い違いではない。Q-83 の (2) の範囲の外） |

- 安全の点検: 一覧に無い脅威と、外れた守りは無し。
- 残った一時のもの: 前からの HTML 3つ（見本の値だけ。レビュー担当の環境にある）。今回の分は消したとの報告。

### 完了前の監査（TASK-18。2026-12-23）

`dev-completion-audit`（main `409574b`）で監査した。実装した側が監査した（独立した監査ではない）。監視した範囲: `features/shop/`、`internal/web/`、`test/`、`skills/minimal-web-kit-privacy/`、`docs/deploy.md`、`docs/data-inventory.md`、`docs/domain/`、`README.md`、`docs/plans/shop/`。道: 通常の道。開始の控えは `f6a8115`（作業場所に変更なし）。途中で変えたのは、この記録だけ。

判定: **条件付き**。AC-45・AC-80・AC-82 は確かめられ、TASK-18 の中に足りない確認は無い。ただし、先の作業の TASK-15・TASK-16・TASK-17 が「進行中」なので、TASK-18 も「進行中」のままにする。次の手順の後に、監査をやり直す。

1. TASK-15〜TASK-17 が「終わり」になる（人が Stripe のテスト環境と本物の送信サービスで確かめる）。そのとき、手順書の画面の名前と権限の書き方が実際と合うかも見る。

| 完了条件の項目 | 証拠（製品のコードの最後の変更は `4625748`） | 段 |
|---|---|---|
| AC-45 | TC-183（`TestShopPrivacy_Notice`・`_RetentionInYears`・`_TableHeadings`）。文を、保存する列と Stripe・送信サービスへ渡す欄に1文ずつ照らした（実装した側とレビュー担当）。画面を幅1200と360で見た | 1 |
| AC-80 | TC-185（`TestShopDocs_StripeLink`）。手順書・保存データの一覧・プライバシーのスキルの3か所を開いて、条件の項目があることを読んだ | 1（文書があること）。手順が実際の Stripe の画面で通ることは、確かめていない |
| AC-82 | TC-184、TC-268（物販なしで、記載が無く、決まった文も前のまま） | 1 |
| テスト用の鍵の警告（TC-269）、手順書の運用の行 | `TestShop_WarnsAboutATestKey`・`TestShopDocs_Operations` | 1 |
| 全体の試験とブラウザの試験 | `4625748` と同じ中身で `go vet ./...`、全体の試験（`TestFetch_RealDialerBlocks` だけ落ちた。前から）、`TestCheckout｜TestLayout｜TestCartHTMX`。`f6a8115` で文書の突き合わせの試験 | 1。`TestCartHTMX_RecalculatesWhenFieldsChange` は、途中で1度落ち、再実行で通った（原因は未確認。「Q-83 の反映」の節） |
| 差分の安全の点検 | review-brief-30・31 の結果。製品のコードの最後の変更 `4625748` まで届いている（`f6a8115` は手順書の1文だけ） | 2 |
| 人の決定待ち | 無し（Q-82・Q-83 は確定） | — |

- 指摘: 無し。
- 残作業: 別の課題として切り出し済み: 全部の経路の Cookie とキャッシュの試験、全部の流れを通すカナリアとログの表、狭い幅とキーボードの操作（TASK-19）。残したもの: V-22 は Q-83 の (1) で注文の記録の文を設定によらず出すようにして解けた。R26-2 は受け入れ。
- 確定の候補にするパス: TASK-18 と、その直しの変更の事実の行のとおりと、`f6a8115` の `docs/deploy.md`。除くものは無い。
- 実施しなかったこと: Stripe の実際の管理画面・本番の鍵・本物の送信サービスでの確認、`-race`（同時に動く処理を変えていない）、読み上げ、法的な確認（運営者が行う）。

## TASK-19 横断の確かめ

テストを先に書いた（`dev-test-first`、main `a18a573`。使う単位は `409574b` から変わっていない）。版 `dbb4bb2`。

- テストする境界: 起動した構成の公開の画面・管理画面・通知の受け口・裏の処理から入れ、記録の行、DB の複製、応答、ブラウザの画面で確かめる。
- 記録の表（TC-182）: 出来事ごとの欄と値の形を試験の表（`shopLogEvents`）にし、(1) コードが出す出来事の名前と表がそろうこと、(2) 購入から発送までの28の場面で、決めた出来事がちょうど出て、ほかは出ないこと、(3) 物販のどの試験でも、出た記録の全部の行が表に合い、決済の画面の識別子と鍵が無いこと、を確かめる。(3) は起動の補助に入れたので、これから足す試験にも効く。
- 個人の情報（TC-181）: 前からの試験に、決済の作成の失敗（値の混ざった応答）、完了の案内、期限切れの照会（読めない応答と、支払われていた応答）、保持の日数での削除を足した。
- DB の失敗（TC-208）: 10の場面で、共通の失敗の画面、内部の文が画面と記録に無いこと、カートと注文が前のままなこと、作成の要求が0回なことを確かめた。
- Cookie とキャッシュ（TC-270）: 全部の機能の236の経路の型と、Core だけ・公開のサイトだけの構成で確かめた。
- 狭い幅（TC-186）: 幅360と320で、長い名前を含む3行のカート（受け取り方の3つの状態）、完了の案内、商品の詳細と、物販の管理画面の11の画面を開いた。管理画面の型の見本の表は、物販の全部の画面が前の作業で入っている。
- RED: 狭い幅の試験が、受け取り方の一覧のはみ出し（360の幅でページが378）で落ちた。ほかは今の動きを固める試験なので、初めから通った（誤りを入れた版で落ちることを確かめた）。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザの `TestShopNarrow｜TestCheckout｜TestLayout｜TestCartHTMX｜TestAdminScreenshots｜TestPublicScreens｜TestMedia｜TestRecords｜TestPublicMenu` は通った。`-race` の `^TestShop(Log｜Failure｜Canary｜Mail｜Thanks｜Sweep｜Webhook)` と `^TestSessionCookie` は通った。
- 誤りを入れた版: 出来事の名前を変える、商品名の欄を足す、注文番号の欄に決済の識別子を出す、一覧に無い理由の語、DB のエラーの文を記録に出す・画面に出す、何も無い片づけでも記録する、破棄の画面の `no-store` を変える・消す、の9通りとも落ちた。完了の案内の経路で先に別の指定を入れる版は落ちなかった。画面を描く所が `no-store` を入れ直すので、応答が変わらないため（守りが2重）。
- 途中の誤り: 狭い幅の試験を初めに流したとき、偽の Stripe の向き先を書き忘れ、本物の Stripe のホストへ1回つなごうとした。環境のネットワークの決まりで断られ、鍵は見本の値だった。偽の Stripe に向けて直した。
- TC-187（キーボードだけの一巡）は、Q-84 の点検で行う。

### 差分の点検（TASK-19）

実装した側が読んで点検した記録。実行した検証ではない（`dev-diff-check`、main `a18a573`、版 `dbb4bb2`、2026-12-23）。照らした期待: AC-42、SHOP-INV-29、DD-1（T-24）、DD-5、DD-9、DD-12、AGENTS.md の1節・2節。

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-23 | 中 | 期待: 狭い幅では表だけが横に動く（`docs/components.md`）。実際: 横に動く表の中に読み上げ用の隠し文字があると、ページの幅まで広がった。Core の部品の不具合で、ほかの機能の同じ形の表にも起きうる | 直した（`.table-container` に `position: relative`）。CSS のファイルは増えていない |
| V-24 | 低 | `shop admin failed` に、失敗の種類の欄が無い（カートの側にはある） | Q-85 で聞く |
| V-25 | 低 | DD-9 の一覧に、前からコードにある5つの出来事が無かった | L-19〜L-21 に足した。コードは変えていない |

- 作りの観点: 製品のコードの変更は CSS の1行だけ。試験の表は製品の語の一覧と別に書いた（実装の値をそのまま期待にしない）。
- 承認境界: 新しい依存・保存する項目・外部への通信・CSS/JS のファイル・公開範囲の変更は無い。
- 見なかったもの: `shop render failed` が出る場面（テンプレートの誤りでだけ起きる）。
- 未実施の検証: 独立したレビュー、使い勝手とアクセシビリティの点検、本物の Stripe と送信サービスでの確認。

### 使い勝手とアクセシビリティの点検（TASK-19。Q-84。2026-12-23）

- 版 `e6480ab`。記録は [ux-review.md](ux-review.md)、[ux-walk-reports.md](ux-walk-reports.md)、[a11y-check.md](a11y-check.md)。
- TC-187: 通った（担当がキーボードだけで操作した。[a11y-check.md](a11y-check.md) の「キーボードだけの一巡」）。
- 所見: 使い勝手12件（落ちた段1、別の計画の案2）、アクセシビリティ2件（問題があると判定したものは0）。扱いは Q-86 で聞く。まだ何も直していない。
- 点検の道具と画面の写しは一時の置き場所にだけ置き、リポジトリに入れていない。
- 点検の途中で、偽の Stripe への差し替えがブラウザで効かず、本物の Stripe の決済の画面のホストへつなごうとした（3回以上）。環境の決まりで断られ、何も届いていない。起動のしかたを直した。

### 点検の所見の直し（TASK-19。Q-85・Q-86。2026-12-23）

版 `53f3ecc`。テストを先に書いた（`dev-test-first`、main `a18a573`）。

- RED: TC-271〜TC-275 と、TC-182 の記録の表（`error_kind` の欄）が、欲しい動きが無い理由で落ちた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザの `TestShop`・`TestCheckout`・`TestLayout`・`TestCartHTMX`・`TestAdminScreenshots` で始まる試験は、初めに `TestCartHTMX_WorksWithoutScript` と `_FailureLeavesTheButton` が落ちた。試験が「計算し直す」のボタンをフォームの中の最初の `btn-secondary` で探していて、新しい「カートから外す」を押したため。探し方を直して通った。
- 誤りを入れた版: 外すボタンを数量のフォームに入れる、受け取り方を運ばない、合計が変わったときも欄へ移す、最後の誤りの欄へ移す、キャンセルでも内容を出す、お届け先の見出しを変える、エラーの文を記録に出す、語を1つ戻す、の8通りとも落ちた。
- 画面: 幅1100と360のカート・完了の案内・注文の一覧と詳細の写しを見た（写しはリポジトリに入れていない）。黄色の枠の中の箇条書きとボタンは、進めなかったときのカートと、メールの送信に失敗した注文の詳細（幅1200）で見た。自動のアクセシビリティの点検は [a11y-check.md](a11y-check.md) の「直した結果」。
- 既存の試験の変更: 画面の語と文の期待値を、採った文に合わせた。確かめる内容は減らしていない。

差分の点検（`dev-diff-check`、main `a18a573`。照らした期待: Q-85・Q-86、SCR-3・SCR-4・SCR-7〜SCR-10、SHOP-INV-59、DD-9、DD-12、AGENTS.md の1節・2節）:

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-26 | 低 | 完了の案内の見出しと文、外すときに残らないもの、フォーカスを移さない条件は、採った案に無く、担当が決めた | Q-87 で聞く |
| V-27 | 低 | 買えない商品の文が、ボタンを置いた後も「数量を0にして外してください。」のまま | Q-87 で聞く（まだ直していない） |

- 同意の欄の文が変わったので、直す前の版で開いたカートから「決済へ進む」を押すと、一度だけ同意の取り直しになる（`consentKey`。前からの守り）。
- 承認境界: 新しい依存・保存する項目・外部への通信・CSS/JS のファイル・公開範囲の変更は無い。完了の案内に出すのは、保存済みの値だけ。
- 未実施の検証: 独立したレビュー、直した後の歩き直し、読み上げソフト、本物の Stripe と送信サービスでの確認。

### レビューの結果（review-brief-32。2026-12-23）

判定: 直さずに進めてよい（Fable のセッション。読んだ版 `871fbf7`）。指摘は低が6件。レビュー担当は、カート・決済・完了の案内・記録・失敗・Cookie の試験を `-race` で通し、「カートから外す」を幅360の実際のブラウザで動かした。ブラウザの試験（chromedp）は担当の環境で起動せず、流していない。

| 指摘 | 扱い |
|---|---|
| R27-1 外した後に、画面が下の合計まで飛ぶ | Q-88 で聞く |
| R27-2 送料0円でも「送料 ¥0 を含みます」と出る | Q-88 で聞く |
| R27-3 買えない商品の文が前の手順のまま | Q-87 の (4) で聞いている |
| R27-4 `.table-container` の位置の指定は、すべての表に効く | 担当もレビュー担当も「直さなくてよい」。`docs/components.md` に1句を足す案は、Q-87・Q-88 の直しと一緒に扱う |
| R27-5 同意の文から法の通知の名前が消えた | 示す事項はそろっている。法律の当てはめは運営者が確かめる（Q-12）。手順書に1句を足す案は、Q-87・Q-88 の直しと一緒に扱う |
| R27-6 直した後の歩き直しをしていない | 別の計画（`shop-first-view-plan.md`）の作業で、カートも歩き直す案 |

- 確かめ直したこと: 「買えない商品があるまま進むと、フォーカスの付く欄は0」という報告は、見せた後に買えなくなって合計も変わった場合だった。買えないと見せた後に進んだときは、その商品の数量の欄へ移る。この場合の試験が無かったので、TC-272 の試験に足した（製品のコードは変えていない）。
- 完了前の監査は、Q-87・Q-88 の回答の後に行う。

### Q-87・Q-88 の反映（TASK-19。2026-12-23）

版 `c2a1ff8`。テストを先に書いた（`dev-test-first`、main `7241dcc`。使う単位は `a18a573` から変わっていない）。

- 直したこと: 買えない商品の文（R27-3）、外した後の移り先（R27-1）、送料0円の文（R27-2）。`docs/components.md` と `docs/deploy.md` に1文ずつ（R27-4・R27-5）。歩き直しは別の計画に書いた（R27-6）。
- RED: 文、移り先、見出しの印、送料0円の文の試験が、前の値のまま出て落ちた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。途中で `TestShopThanks_FreeShipping` が落ちたのは、見本の手渡しの送料が500円だったため（試験の前提を直し、`^TestShop(Thanks｜Cart｜Words｜Log)` を流し直して通った）。ブラウザの `TestShop｜TestCheckout｜TestCartHTMX｜TestLayout｜TestAdminScreenshots｜TestPublicScreens｜TestMedia｜TestRecords｜TestPublicMenu` は通った。
- 誤りを入れた版: いつも合計へ移す、どの更新でも並びへ移す、見出しがフォーカスを受けない、送料0円の分けを逆にする、の4通りとも落ちた。
- 移り先の見分け: 送られた行が1つだけで、数量が0のとき。ほかに同じ形になるのは、商品が1つのカートを「計算し直す」で0にしたときだけで、空のカートになるので移り先は無い。
- 差分の点検（`dev-diff-check`）: 新しい所見は無い。新しい依存・保存する項目・外部への通信・CSS/JS のファイル・公開範囲の変更は無い。
- 未実施の検証: 独立した再レビュー、直した後の歩き直し、読み上げソフト、本物の Stripe と送信サービスでの確認、`-race`。

### 再レビューの結果（review-brief-33。2026-12-24）

判定: 直さずに進めてよい（Fable のセッション。読んだ版 `33d11dd`）。R27-1〜R27-5 は解けた。レビュー担当は、カート・決済・完了の案内・語の試験を `-race` で通し、移り先を幅360の実際のブラウザで確かめた。

- R28-1（低）: SHOP-INV-11 の文に、前の手順だけが残っていた。`docs/domain/shop.md` と、同じ文のある `design.md` を直した。
- 結果の「買えない商品だけが原因のときにフォーカスを移さない試験が足されている」は逆で、足した試験は、その商品の数量の欄へ**移す**ことを確かめている（TC-272）。判定には影響しない。

### 完了前の監査（TASK-19。2026-12-24）

`dev-completion-audit`（main `7241dcc`）で監査した。実装した側が監査した（独立した監査ではない）。監視した範囲: `features/shop/`、`internal/web/`、`test/`、`docs/domain/`、`docs/components.md`、`docs/deploy.md`、`docs/plans/shop/`。道: 通常の道。開始の控えは `ec413c2`（作業場所に変更無し）。監査の間に変えたのは、上の R28-1 の文と記録だけ。

判定: **条件付き**。TASK-19 のテストケースはすべて通り、製品のコードに戻る作業は無い。次の手順の後に、監査をやり直す。

1. 直した画面を、作っていない担当が歩き直す。落ちた段（UX-1）が、直した後の点検でまだ閉じていない（R27-6）。後の計画（`shop-first-view-plan.md`）に書いてあるが、それまで待つかは人が決める。
2. 先の作業（TASK-10〜TASK-17、TASK-20）が「終わり」になる（人が Stripe のテスト環境と本物の送信サービスで確かめる）。

| 完了条件の項目 | 証拠（製品のコードの最後の変更は `c2a1ff8`） | 段 |
|---|---|---|
| AC-42（SHOP-INV-29） | TC-181（`TestShopCanary_PersonalInformation`）。DB とその複製、記録、エラーの文に、届け先の値が無い | 1 |
| 記録の表（TC-182）、DB の失敗（TC-208）、Cookie とキャッシュ（TC-270） | `TestShopLog_*`・`TestShopFailure_*`・`TestSessionCookie_*`。`c2a1ff8` で通した | 1 |
| 狭い幅（TC-186） | `TestShopNarrow_CartAndAdmin`。`c2a1ff8` で通した | 1 |
| キーボードだけの操作（TC-187） | 画面を直した後に流し直した（[a11y-check.md](a11y-check.md)） | 1（担当の操作） |
| 点検の直し（TC-271〜TC-275） | `test/shop_ux_test.go` と `TestShopCartRemove_ButtonAndEnter`。誤りを入れた12通りが落ちた | 1 |
| 使い勝手の点検 | 記録は直す前の版（`e6480ab`）。UX-1〜UX-8 は試験と担当の目で確かめたが、歩き直していない | 古い（上の手順1） |
| アクセシビリティの点検 | 自動の点検とキーボードは `ec413c2`。読み上げソフトは未確認 | 1（読み上げは確認不能のまま） |
| 差分の安全の点検 | review-brief-32・33 の結果。製品のコードの最後の変更まで届いている | 2 |
| 人の決定待ち | 無し（Q-84〜Q-88 は確定） | — |

- 指摘: 無し。
- 残作業: 別の課題として切り出し済み: UX-9・UX-10（`shop-first-view-plan.md`）。残したもの: UX-11（体験の設計の基準が無い）、UX-12 と本物のサービスでの確認（上の手順2）、読み上げソフトでの確認（担当と時期が決まっていない）。
- 確定の候補にするパス: TASK-19 の変更の事実の3行のとおりと、上の R28-1 の2つの文書。除くものは無い。
- 終了の控え: 製品のコードと試験は開始の時と同じ。
- 実施しなかったこと: 歩き直し、読み上げソフト、実機、本物の Stripe と送信サービスでの確認。

### 監査の後の歩き直し（TASK-19。2026-12-24）

- 監査の手順1（直した画面の歩き直し）を行った。落ちていた段（UX-1）は閉じた。記録は [ux-review.md](ux-review.md) の「歩き直し（2026-12-24）」。偽の Stripe と偽の送信サービスを使い、外への送信は無い。立てたサーバーとブラウザは止めた。
- 新しい所見8件（どれも仕事は止まらない）は、Q-89 で聞く。直すと決まったら、直した画面だけを確かめ直し、監査をやり直す。
- 監査の判定は「条件付き」のまま。残りは、Q-89 の回答と、手順2（人による本物のサービスでの確認）。

### Q-89 の反映（TASK-19。2026-12-24）

版 `05f11af`。テストを先に書いた（`dev-test-first`、main `7241dcc`）。

- 直したこと: UX-13〜UX-16。UX-17・UX-18 は別の計画（`shop-first-view-plan.md`）に足した。UX-19・UX-20 は直さない（Q-89）。
- 完了の案内に添えるのは、買い手がカートで選び、送料を決めた都道府県（注文に保存済み）。決済の画面で書いた住所の都道府県ではない。食い違う注文は、前からある「要確認」で運営者が確かめる。
- RED: 外した案内（2つの場面）、都道府県の説明、完了の案内の都道府県、手渡しの注意の試験が、前の画面のまま出て落ちた。
- GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザの `TestShop｜TestCheckout｜TestCartHTMX｜TestLayout｜TestAdminScreenshots｜TestPublicScreens｜TestMedia｜TestRecords｜TestPublicMenu` は通った。その後、`TestShopCartRemove_ButtonAndEnter` に幅390の画面の中に見えることと、数量を変えると消えることを足して、2回流して通った（製品のコードは同じ）。
- 誤りを入れた版: 一番上に出す、空のカートで消える、前の文のまま、差し替えで消えない、完了の案内に県が無い、発送済みの後だけ県が無い、宅配便の編集にも出る、受け渡し済みの後も出る、の8通りとも落ちた。一番上に出す版は、ブラウザの試験でも落ちた。
- 差分の点検（`dev-diff-check`）: 新しい所見は無い。都道府県の添え方は、注文の管理と同じ `orderMethodLabel` を使った。新しい依存・保存する項目・外部への通信・CSS/JS のファイル・公開範囲の変更は無い。
- 未実施の検証: 独立した再レビュー、もう一度の歩き直し（文を足しただけなので、試験と写しで確かめた）、読み上げソフト、本物の Stripe と送信サービスでの確認、`-race`。

### レビューの結果（review-brief-34。2026-12-24）

判定: 直さずに進めてよい（Fable のセッション。読んだ版 `4b6f0a5`）。UX-13〜UX-16 は解けた。レビュー担当は、全体の試験と、カート・決済・完了の案内・注文の試験の `-race` を流した。ブラウザの試験はレビュー担当の環境では動かず、こちらで通した結果だけがある。

| 指摘（どれも低） | 扱い |
|---|---|
| R29-1 選んだ都道府県と届け先が違う注文でも、選んだ都道府県を出す | Q-90 の (2) で聞く |
| R29-2 都道府県の説明の2文目は、手渡しの人に当てはまらない | Q-90 の (1) で聞く |
| R29-3 既に無い商品を外しても、外した知らせが出る | Q-90 の (3) で聞く |
| R29-4 SHOP-INV-59 が、決済待ちにも受け取り方を出すと読める | 直した（`docs/domain/shop.md` と `domain-model.md`。画面は前からこのとおり） |

### 完了前の監査のやり直し（TASK-19。2026-12-24）

`dev-completion-audit`（main `7241dcc`）で監査した。実装した側が監査した（独立した監査ではない）。監視した範囲と道は、前の監査と同じ。開始の控えは `e11ecc9`（作業場所に変更無し）。監査の間に変えたのは、R29-4 の文と記録だけ。

判定: **条件付き**。TASK-19 のテストケースはすべて通り、前の監査の手順1（歩き直し）は閉じた。残る手順は次の2つ。

1. Q-90 の回答。(1) を採るときは、1文を直して、文の試験とブラウザの試験を流し直す。
2. 先の作業（TASK-10〜TASK-17、TASK-20）が「終わり」になる（人が Stripe のテスト環境と本物の送信サービスで確かめる）。その後に監査をやり直す。

| 完了条件の項目 | 証拠（製品のコードの最後の変更は `05f11af`） | 段 |
|---|---|---|
| AC-42、記録の表、DB の失敗、Cookie とキャッシュ、狭い幅（TC-181・182・186・208・270） | 前の監査と同じ試験。`05f11af` と同じ製品のコードで通した | 1 |
| キーボードだけの操作（TC-187） | `05f11af` で流し直した（[a11y-check.md](a11y-check.md)） | 1（担当の操作） |
| 点検の直し（TC-271〜TC-279） | `test/shop_ux_test.go` と `TestShopCartRemove_ButtonAndEnter`。誤りを入れた20通りが落ちた | 1 |
| 使い勝手の点検 | 直した画面を別の担当が歩き直し、落ちた段は無い（[ux-review.md](ux-review.md)）。Q-89 で足した4つの文は歩いていない（試験と写しで確かめた） | 1（AI の担当） |
| アクセシビリティの点検 | 自動の点検は `05f11af`。読み上げソフトは未確認 | 1（読み上げは確認不能のまま） |
| 差分の安全の点検 | review-brief-32〜34 の結果。製品のコードの最後の変更まで届いている | 2 |
| 人の決定待ち | Q-90 | — |

- 指摘: 無し。
- 残作業: 別の課題として切り出し済み: UX-9・UX-10・UX-17・UX-18（`shop-first-view-plan.md`）。残したもの: UX-11、UX-12 と本物のサービスでの確認（上の手順2）、読み上げソフトでの確認（担当と時期が決まっていない）。
- 終了の控え: 製品のコードと試験は開始の時と同じ。立てたサーバーとブラウザは止めた。
- 実施しなかったこと: 読み上げソフト、実機、本物の Stripe と送信サービスでの確認。

### Q-90 の反映と、監査の締め（TASK-19。2026-12-24）

版 `997a3fc`。

- 直したこと: カートの都道府県の説明の1文（R29-2）。R29-1・R29-3 は変えない（Q-90）。
- RED: 文の試験が、前の文のまま出て落ちた。GREEN: `go vet ./...` は通り、全体の試験は `TestFetch_RealDialerBlocks` だけ落ちた（前から）。ブラウザの `TestShop｜TestCheckout｜TestCartHTMX｜TestLayout｜TestAdminScreenshots｜TestPublicScreens｜TestMedia｜TestRecords｜TestPublicMenu` は通った。
- 独立したレビューには出していない（依頼者の決定。文だけの変更）。アクセシビリティの自動の点検は `05f11af` のもの（その後の変更は、この1文だけ）。
- 監査の判定: **条件付き** のまま。前の節の手順1は閉じ、人の決定待ちは無い。残るのは手順2（先の作業の、人による Stripe のテスト環境と本物の送信サービスでの確認）だけ。その後に監査をやり直す。

### 本物のサービスでの確認の手順書（2026-12-24）

監査で残る手順2（人による、Stripe のテスト環境と本物の送信サービスでの確認）を、作業ごとの記録から集めて、[real-service-check.md](real-service-check.md) に1つにまとめた（A-1〜A-15、B-1〜B-5）。

- 流して確かめたこと: 準備のコマンド（写しで `make add-shop`、鍵のファイル、設定、`start.sh`、登録の URL）を、見本の鍵で流して起動した。Stripe へは要求を送っていない。
- 公式の文書だけで確かめたこと: Stripe CLI の `listen`・`events resend`、テスト用のカード、権限を絞った鍵の作り方。実際の画面とコマンドでは確かめていない。
- 人の結果を受け取ったら、項目ごとに記録し、TASK-8〜TASK-20 の監査をやり直す。
