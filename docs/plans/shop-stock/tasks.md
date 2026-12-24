# 在庫の管理の作業の一覧と追跡表

型: 作業の一覧、追跡表（hideshi/agent-skills `dev-task-breakdown`、`d6e697a` の版）。もとにしたもの: [requirements.md](requirements.md)、[test-cases.md](test-cases.md)、[acceptance.md](acceptance.md)、[design.md](design.md)。

- 進め方は [物販の作業の一覧](../shop/tasks.md) の決まりと同じ: 作業ごとに、結んだケースを先に書いて正しい理由で落ちることを確かめ、通し、整え、差分を点検する（`dev-diff-check`）。規則の行（`docs/domain/shop.md`）、保存の一覧（`docs/data-inventory.md`）、画面の一覧（`docs/ui/use-cases.md`）は、それを足す作業の中で一緒に直す。
- どの作業の終わりでも、サイトは動く形に保つ。ただし、**在庫を売り越さないのは TASK-25 の後、在庫数が発送で減るのは TASK-26 の後**なので、途中の版を公開しない。
- `go.mod`、CSS と JS のファイル、外への通信は変えない。外れたら止めて人に聞く。

## 作業

<!-- dev-artifact: 作業 v3 -->
| 識別子 | 名前 | 対応する受入条件 | 出どころの種類 | 出どころの参照 | 足す・通すテストケース | 先に終わっている必要がある作業 | 状態 | 廃止の印 |
|---|---|---|---|---|---|---|---|---|
| TASK-23 | 在庫数を持つ（列・移行・編集画面・AI エージェントの読み取り） | AC-91、AC-92、AC-93、AC-95 | なし | なし | TC-280、TC-281、TC-282、TC-283、TC-284、TC-285、TC-286、TC-287、TC-288、TC-289、TC-290、TC-325 | なし | 終わり | なし |
| TASK-24 | 公開の画面とカートの、売り切れと残り | AC-96、AC-97、AC-98、AC-99 | なし | なし | TC-291、TC-292、TC-293、TC-294、TC-295、TC-296、TC-297、TC-298、TC-326 | TASK-23 | 終わり | なし |
| TASK-28 | 在庫がなくなった後も注文を受ける商品 | AC-116、AC-117、AC-118、AC-119、AC-120、AC-122 | なし | なし | TC-329、TC-330、TC-331、TC-332、TC-333、TC-334、TC-335、TC-336、TC-337、TC-338、TC-339、TC-341、TC-342 | TASK-24 | 終わり | なし |
| TASK-25 | 決済の開始と、在庫の押さえ | AC-100、AC-101、AC-102、AC-103、AC-104、AC-105、AC-106、AC-107 | なし | なし | TC-299、TC-300、TC-301、TC-302、TC-303、TC-304、TC-305、TC-306、TC-307、TC-308、TC-319、TC-327 | TASK-28 | 終わり | なし |
| TASK-26 | 注文の編集で、在庫数を減らす・戻す・キャンセルで確かめる | AC-108、AC-109、AC-110、AC-112、AC-113、AC-114、AC-115 | なし | なし | TC-309、TC-310、TC-311、TC-312、TC-313、TC-314、TC-315、TC-316、TC-317、TC-318、TC-319、TC-344、TC-345、TC-347 | TASK-25 | 終わり | なし |
| TASK-27 | 在庫の一覧と、通しの確かめ | AC-91、AC-94、AC-96、AC-97、AC-99、AC-103、AC-104、AC-108、AC-109、AC-110、AC-111、AC-112、AC-113、AC-121 | なし | なし | TC-320、TC-321、TC-322、TC-323、TC-324、E2E-13、E2E-14、TC-328、TC-340、TC-343、TC-346、TC-348、TC-349、TC-350、TC-351、TC-352、TC-353 | TASK-26 | 終わり | なし |

## 成果物と終わりの条件

| 識別子 | 成果物と触る箇所 | 承認境界 | 終わりの条件 | 並べて進められるか | 規模の見積もり |
|---|---|---|---|---|---|
| TASK-23 | `features/shop/migration.sql` と起動の時の列の追加（`shop.go`）、`stock.go`（計算）・`stock_store.go`（数の読み取り）、`catalogext.go`・`store.go`（欄、検査、食い違い、MCP の値）、`features/feature.go`・`features/catalog`（隠した値、保存の時の欄のエラー）、`docs/domain/shop.md`・`catalog.md`、`docs/data-inventory.md` | 2（在庫数、発送の時に減らした数。Q-99 で承認） | 結んだケースが通る。列は2つともここで足す | いいえ（ほかの作業の土台） | 中 |
| TASK-24 | `catalogext.go`・`views/item_card.html`・`item_detail.html`・`cart_add.html`・`cart.html`、`cart.go`・`cart_store.go` | なし | 結んだケースが通る。物販の上限のケース（TC-12〜TC-15、TC-216〜TC-222）が通り続ける | いいえ（カートのコードを TASK-25 も使う） | 中 |
| TASK-28 | `migration.sql`・`stock_store.go`（列2つと移行）、`stock.go`（売り方の判断）、`catalogext.go`・`store.go`（欄と検査）、`cart*.go`・`checkout.go`・`order_store.go`・`order_read.go`・`orders.go`、画面の部品、`docs/domain/shop.md`、`docs/data-inventory.md` | 2（商品の扱い Q-102、注文の行の売り方と隠した値 Q-104 で承認） | 結んだケースが通る | いいえ（カートと決済のコードを TASK-25 も使う） | 中 |
| TASK-25 | `checkout.go`・`order_store.go`（保存の時の数え直し、期限）、`logging.go`、`docs/deploy.md`（35分と、決済中が残るとき） | なし（期限の値だけ。通信の相手と種類は同じ） | 結んだケースが通る。TC-319 は在庫の不足の行だけ | いいえ | 中 |
| TASK-26 | `order.go`（TR-24）、`order_edit.go`・`order_store.go`・`views/admin_order_edit.html`、`docs/domain/shop.md`（遷移の規則）、物販の TC-117・TC-118 と状態×操作の表 | なし（答えは保存しない） | 結んだケースが通る。直した TC-117・TC-118 が通る。TC-319 の残り | いいえ | 中 |
| TASK-27 | 在庫の一覧（新しい経路 `/admin/shop/stock` と画面）、ナビ、`test/admin_ui_test.go` の見本、`README.md`、`docs/ui/use-cases.md`、[本物のサービスでの確認](../shop/real-service-check.md) への在庫の項目 | なし | 結んだケースと E2E が通る | いいえ（最後に通しで確かめる） | 小〜中 |

分け方: 画面ごとでなく、数を持つ → 見せる → 押さえる → 減らす → 一覧、の順にした。`cart.go`・`checkout.go`・`order_store.go` を2つ以上の作業が触るが、1つずつ進めるので重ならない。画面ごとに分ける案は、売れる数の計算を何度も触るので採らない。

## 追跡表

| 要件 | 受入条件 | 確かめる業務規則 | テストケース | 作業 |
|---|---|---|---|---|
| REQ-14 | AC-91 | SHOP-INV-73 | TC-280、TC-281、E2E-13 | TASK-23、TASK-27 |
| REQ-14 | AC-92 | SHOP-INV-74 | TC-283、TC-325 | TASK-23 |
| REQ-14 | AC-93 | SHOP-INV-81 | TC-284、TC-285 | TASK-23 |
| REQ-14 | AC-94 | SHOP-INV-76 | TC-320、TC-321、E2E-13 | TASK-27 |
| REQ-14 | AC-95 | SHOP-INV-73 | TC-287 | TASK-23 |
| REQ-15 | AC-96 | SHOP-INV-79、SHOP-INV-80 | TC-291、TC-292、E2E-13 | TASK-24、TASK-27 |
| REQ-15 | AC-97 | SHOP-INV-79 | TC-293、E2E-13、TC-326 | TASK-24、TASK-27 |
| REQ-15 | AC-98 | SHOP-INV-80 | TC-294 | TASK-24 |
| REQ-15 | AC-99 | SHOP-INV-80 | TC-295、TC-296、TC-297、E2E-13 | TASK-24、TASK-27 |
| REQ-15 | AC-100 | SHOP-INV-75 | TC-299 | TASK-25 |
| REQ-15 | AC-101 | SHOP-INV-75 | TC-300 | TASK-25 |
| REQ-15 | AC-102 | SHOP-INV-75 | TC-301 | TASK-25 |
| REQ-15 | AC-103 | SHOP-INV-76 | TC-303、E2E-13 | TASK-25、TASK-27 |
| REQ-15 | AC-104 | SHOP-INV-76 | TC-305、E2E-13 | TASK-25、TASK-27 |
| REQ-15 | AC-105 | SHOP-INV-76、SHOP-INV-80 | TC-306 | TASK-25 |
| REQ-15 | AC-106 | SHOP-INV-76 | TC-307 | TASK-25 |
| REQ-15 | AC-107 | SHOP-INV-82 | TC-308、TC-327 | TASK-25 |
| REQ-16 | AC-108 | SHOP-INV-76 | TC-314、E2E-14 | TASK-26、TASK-27 |
| REQ-16 | AC-109 | SHOP-INV-77 | TC-309、TC-310、E2E-14 | TASK-26、TASK-27 |
| REQ-16 | AC-110 | SHOP-INV-77 | TC-312、E2E-14 | TASK-26、TASK-27 |
| REQ-14 | AC-111 | SHOP-INV-83 | TC-322、TC-328 | TASK-27 |
| REQ-16 | AC-112 | SHOP-INV-84 | TC-315、E2E-14 | TASK-26、TASK-27 |
| REQ-16 | AC-113 | SHOP-INV-84 | TC-316、E2E-14 | TASK-26、TASK-27 |
| REQ-16 | AC-114 | SHOP-INV-84 | TC-317 | TASK-26 |
| REQ-16 | AC-115 | なし | TC-318 | TASK-26 |
| REQ-17 | AC-116 | SHOP-INV-85 | TC-329、TC-330 | TASK-28 |
| REQ-17 | AC-117 | SHOP-INV-79、SHOP-INV-86 | TC-333 | TASK-28 |
| REQ-17 | AC-118 | SHOP-INV-86 | TC-334、TC-341 | TASK-28 |
| REQ-17 | AC-119 | SHOP-INV-87 | TC-335、TC-336 | TASK-28 |
| REQ-17 | AC-120 | SHOP-INV-86 | TC-337、TC-342 | TASK-28 |
| REQ-17 | AC-121 | SHOP-INV-83 | TC-340、TC-343 | TASK-27 |
| REQ-17 | AC-122 | SHOP-INV-85 | TC-339 | TASK-28 |

受入条件の無いケース:

| テストケース | 出どころ | 作業 |
|---|---|---|
| TC-282 | 設計の判断: DD-16 | TASK-23 |
| TC-286 | 設計の判断: DD-19 | TASK-23 |
| TC-288 | 設計の判断: DD-16 | TASK-23 |
| TC-289 | 設計の判断: DD-15 | TASK-23 |
| TC-290 | 業務規則: SHOP-INV-76 | TASK-23 |
| TC-298 | 設計の判断: DD-19 | TASK-24 |
| TC-302 | 設計の判断: DD-17 | TASK-25 |
| TC-304 | 設計の判断: DD-18 | TASK-25 |
| TC-311 | 設計の判断: DD-16 | TASK-26 |
| TC-313 | 設計の判断: DD-16 | TASK-26 |
| TC-319 | 設計の判断: DD-21 | TASK-25、TASK-26 |
| TC-323 | 設計の判断: DD-14 | TASK-27 |
| TC-324 | 設計の判断: DD-16 | TASK-27 |
| TC-331 | 設計の判断: DD-22 | TASK-28 |
| TC-332 | 設計の判断: DD-22 | TASK-28 |
| TC-338 | 設計の判断: DD-22 | TASK-28 |
| TC-344 | 設計の判断: DD-16 | TASK-26 |
| TC-345 | 設計の判断: DD-19 | TASK-26 |
| TC-346 | 設計の判断: DD-16 | TASK-27 |
| TC-347 | 業務規則: SHOP-INV-77 | TASK-26 |
| TC-348 | 問題台帳: UX-26 | TASK-27 |
| TC-349 | 問題台帳: UX-25 | TASK-27 |
| TC-350 | 問題台帳: UX-23 | TASK-27 |
| TC-351 | 問題台帳: UX-21 | TASK-27 |
| TC-352 | 問題台帳: UX-24 | TASK-27 |
| TC-353 | 問題台帳: UX-26 | TASK-27 |

## 変更の事実

| 作業 | コミット | 触ったファイル | 検証の記録 |
|---|---|---|---|
| TASK-23 | `fdadbf7` | `features/feature.go`（隠した値、今の値つきの欄の誤り）、`features/catalog/admin.go`・`views/admin_form.html`、`features/shop/migration.sql`・`shop.go`・`store.go`・`catalogext.go`・`stock.go`・`stock_store.go`、`test/shop_stock_test.go`・`features/shop/stock_test.go`・`test/shop_test.go`・`test/browser/shots_test.go`、`docs/domain/shop.md`・`catalog.md`、`docs/data-inventory.md` | [verification.md](verification.md) の TASK-23 |
| TASK-24 | `3a1fc5e` | `features/shop/stock.go`・`stock_store.go`・`cart.go`・`cart_store.go`・`checkout.go`・`catalogext.go`、`views/item_card.html`・`item_detail.html`・`cart_add.html`・`cart.html`、`test/shop_stock_cart_test.go`・`features/shop/stock_test.go`・`test/browser/shots_test.go`、`docs/domain/shop.md` | [verification.md](verification.md) の TASK-24 |
| TASK-28 | `6b5ea79` | `features/shop/migration.sql`・`stock.go`・`stock_store.go`・`store.go`・`catalogext.go`・`cart.go`・`cart_store.go`・`cart_total.go`・`checkout.go`・`order_store.go`・`order_read.go`・`orders.go`・`config.go`・`logging.go`、`views/item_card.html`・`item_detail.html`・`cart.html`・`thanks.html`・`admin_orders.html`、`test/shop_after_order_test.go`・`shop_stock_test.go`・`shop_log_test.go`・`test/browser/shots_test.go`、`docs/domain/shop.md`、`docs/data-inventory.md`、`README.md` | [verification.md](verification.md) の TASK-28 |
| TASK-25 | `c198f4a` | `features/shop/checkout.go`・`order_store.go`・`cart_store.go`・`stock.go`・`logging.go`、`test/shop_stock_checkout_test.go`・`shop_checkout_test.go`・`shop_after_order_test.go`、`docs/domain/shop.md`、`docs/deploy.md`、`docs/plans/shop/screens.md`・`design.md` | [verification.md](verification.md) の TASK-25 |
| TASK-26 | `6ef3b90` | `features/shop/stock_store.go`・`order.go`・`order_edit.go`・`order_store.go`・`order_read.go`・`checkout.go`・`views/admin_order_edit.html`、`test/shop_stock_order_test.go`・`shop_stock_checkout_test.go`・`shop_order_edit_test.go`・`shop_log_test.go`・`test/browser/shots_test.go`、`docs/domain/shop.md`、`docs/deploy.md`、`docs/plans/shop/design.md`・`test-cases.md` | [verification.md](verification.md) の TASK-26 |
| TASK-27 | `1b72b45` | `features/shop/stock_list.go`・`stock.go`・`stock_store.go`・`order_edit.go`・`admin.go`・`shop.go`・`views/admin_stock.html`・`store_test.go`、画面の言葉を「在庫数」に変えたファイル、`test/shop_stock_list_test.go`・`shop_stock_order_test.go`・`admin_ui_test.go`、`test/browser/stock_test.go`・`checkout_test.go`・`shots_test.go`・`shop_narrow_test.go`・`layout_consistency_test.go`、`README.md`、`docs/ui/use-cases.md`、`docs/domain/shop.md`、`docs/plans/shop/real-service-check.md`・`screens.md` | [verification.md](verification.md) の TASK-27 |
| TASK-26 | `adbe732`、`5b27267` | レビュー（R30-1〜R30-6）の直し: `features/shop/order_edit.go`、`test/shop_stock_order_test.go`、`docs/deploy.md` | [verification.md](verification.md) の「レビュー（35回目）」 |
| TASK-27 | `428aee9` | 画面の点検の直し（Q-110）: `features/catalog/admin.go`・`views/admin_form.html`、`features/shop/catalogext.go`・`orders.go`・`thanks.go`・`views/admin_stock.html`・`admin_orders.html`・`thanks.html`、`internal/web/static/css/style.css`、`test/shop_ux_test.go`・`shop_stock_list_test.go`・`shop_after_order_test.go`・`shop_thanks_test.go`・`shop_orders_test.go`・`test/browser/shop_narrow_test.go` | [verification.md](verification.md) の「画面の点検の直し（Q-110）」 |
| TASK-27 | この行を足したコミット | 画像の誤りの欄へ移す直し（Q-112）: `internal/web/form/text.go`、`internal/web/views/components.html`、`features/catalog/admin.go`、`docs/components.md`、`features/media/media_test.go`、`test/browser/media_test.go` | [verification.md](verification.md) の「画像の誤りの欄へ移す直し（Q-112）」 |
