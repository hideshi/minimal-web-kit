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
| TC-7 | `catalog_update` に物販の4欄、`catalog_create` に `price_yen` を送ると、形に無い欄として拒まれ、値が残り、項目が作られない | 2026-12-20 09:30 | TASK-2 のコミット | `go test ./test/ -run TestShopCatalog_MCPCannotWriteSaleTerms -count=1` | 通った（実装の前は販売条件の行が作れず準備で落ちた） |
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
| V-1 | 中 | `Shipping` のいちばん高い区分の数え方 | 期待: CALC-2。実際: いちばん高い額の区分が2つ以上で1箱に入る数が違うときを、CALC-2 が決めていない。送料が高くなるほうで数えた | 依頼者に戻した（Q-43。未回答。回答までは案A で、試験で固めた） |
| V-2 | 低 | R-5 の照らし合わせの型 | 期待: 作業の一覧の TASK-3 の中身に「R-5 の照らし合わせの型」。実際: 作っていない。結んだケースが使わない | 残した。照らし合わせを試す TC-43 と一緒に TASK-7 で作る（tasks.md の「実装で直した作業の一覧」） |
| V-3 | 低 | `TestShop_JudgmentFilesArePure` の一覧 | 期待: TC-188 は「計算と判断のファイル」。実際: 今は `calc.go` だけ | 残した。`order.go`・`address.go` を作る TASK-12・TASK-13 に TC-188 を結んだ |

### 未実施の検証

- 独立したレビュー（同じ形の読み違えを含む）。
- Q-43 の回答。
