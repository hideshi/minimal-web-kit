# 物販の機能の作業の一覧と追跡表

型: 作業の一覧、追跡表（hideshi/agent-skills の `dev-task-breakdown`、`99e361c` の版）。工程 `tasks` の成果物。もとにしたもの: [requirements.md](requirements.md)（REQ-1〜REQ-13、AC-1〜AC-88）、[test-cases.md](test-cases.md)（TC-1〜TC-211）と [acceptance.md](acceptance.md)（E2E-1〜E2E-12）、[design.md](design.md)（DD-1〜DD-13）、[domain-model.md](domain-model.md)（SHOP-INV-1〜69）。

- 作業の識別子は `TASK-` の1つの系列。状態はどれも「未着手」。決定待ちの作業は無い（Q-38・Q-39 まで確定した）。
- 既定の終わりの条件: 作業ごとに、結んだケースを先に書いて正しい理由で落ちることを確かめ、最小の実装で通し、整える（`dev-test-first`）。終えたら差分を点検する（`dev-diff-check`）。テストを最後にまとめる作業は作らない。E2E は、流れが揃う最後の作業に結んだ。
- 1つのケースを2つの作業に結んだもの: TC-46・TC-47（受け取り方と区分の行を作業4、地域と送料の表の行を作業5で足す）、TC-43（表示の側を作業7、決済へ進む要求の側を作業8）。
- 実装で承認境界に当たる変更は、設計で人が採ったもの（保存のデータ、CSP の `form-action` の例外 G-10、外への通信）だけ。`go.mod` の変更、CSS/JS のファイルの追加はしない（DD-12 の足りない所は `style.css` の中に足す）。これを外れたら、その作業を止めて人に聞く。

## 作業

<!-- dev-artifact: 作業 v2 -->
| 識別子 | 名前 | 対応する受入条件 | 出どころ | 足す・通すテストケース | 先に終わっている必要がある作業 | 状態 | 廃止の印 |
|---|---|---|---|---|---|---|---|
| TASK-1 | 物販の土台（有効化・設定・表・保存の骨組み） | AC-44 | なし | TC-172、TC-173、TC-174、TC-176、TC-189、TC-204 | なし | 未着手 | なし |
| TASK-2 | カタログの拡張の口と、価格・受注生産の欄 | AC-1、AC-2、AC-3、AC-4、AC-46 | なし | TC-1、TC-2、TC-3、TC-4、TC-5、TC-6、TC-7、TC-8、TC-9、TC-10、TC-11、TC-190、TC-206 | TASK-1 | 未着手 | なし |
| TASK-3 | 送料と額の計算（業務の判断） | AC-15、AC-16、AC-60 | なし | TC-36、TC-37、TC-38、TC-39、TC-40、TC-41、TC-42、TC-44、TC-188、TC-201、TC-202 | TASK-1 | 未着手 | なし |
| TASK-4 | 受け取り方と送料区分の管理画面 | AC-17、AC-21、AC-23、AC-24、AC-64、AC-67、AC-86 | なし | TC-46、TC-47、TC-53、TC-54、TC-55、TC-56、TC-57、TC-58、TC-59、TC-60 | TASK-2 | 未着手 | なし |
| TASK-5 | 地域・見本・送料の表の管理画面 | AC-17、AC-18、AC-19、AC-20、AC-22、AC-24 | なし | TC-46、TC-47、TC-48、TC-49、TC-50、TC-51、TC-52 | TASK-4 | 未着手 | なし |
| TASK-6 | カートの操作（入れる・数量・外す・分離・出どころ） | AC-5、AC-6、AC-7、AC-8、AC-9、AC-11、AC-12、AC-13 | なし | TC-12、TC-13、TC-14、TC-15、TC-16、TC-17、TC-18、TC-19、TC-20、TC-23、TC-24、TC-25、TC-26、TC-27、TC-28、TC-29、TC-30、TC-45、TC-193、TC-194 | TASK-2 | 未着手 | なし |
| TASK-7 | カートの送料・注文の条件・同意の欄 | AC-14、AC-15、AC-16、AC-30、AC-47、AC-54、AC-60、AC-76 | なし | TC-31、TC-33、TC-34、TC-35、TC-43、TC-68、TC-70、TC-71、TC-75、TC-76、TC-77、TC-91 | TASK-3、TASK-5、TASK-6 | 未着手 | なし |
| TASK-8 | 決済の開始（Stripe の決済の画面の作成・始め直し・戻り） | AC-25、AC-26、AC-27、AC-29、AC-61、AC-62、AC-79 | なし | E2E-4、E2E-5、E2E-6、TC-32、TC-43、TC-61、TC-62、TC-63、TC-64、TC-65、TC-66、TC-67、TC-69、TC-73、TC-74、TC-78、TC-79、TC-80、TC-81、TC-82、TC-83、TC-84、TC-87、TC-88、TC-89、TC-90、TC-191、TC-192、TC-200、TC-205 | TASK-7 | 未着手 | なし |
| TASK-9 | Stripe の通知の受け口と支払い済みへの反映 | AC-31、AC-32、AC-33、AC-36、AC-43、AC-71、AC-85 | なし | TC-92、TC-93、TC-95、TC-96、TC-97、TC-98、TC-99、TC-105、TC-107、TC-108、TC-109、TC-110、TC-111 | TASK-8 | 未着手 | なし |
| TASK-10 | 完了の案内と期限切れの注文 | AC-28、AC-34、AC-35、AC-63 | なし | E2E-7、TC-94、TC-100、TC-101、TC-102、TC-103、TC-104、TC-112、TC-113、TC-195、TC-203 | TASK-9 | 未着手 | なし |
| TASK-11 | 注文の一覧と詳細（届け先の読み取り） | AC-37、AC-38、AC-40、AC-41、AC-65、AC-73 | なし | E2E-11、TC-85、TC-86、TC-106、TC-114、TC-115、TC-116、TC-119、TC-120、TC-121、TC-136 | TASK-9 | 未着手 | なし |
| TASK-12 | 注文の編集と状態の遷移 | AC-39、AC-55、AC-66、AC-74、AC-81 | なし | TC-72、TC-117、TC-118、TC-122、TC-123、TC-124、TC-126、TC-127、TC-134、TC-135、TC-137 | TASK-11 | 未着手 | なし |
| TASK-13 | 同じ送り状番号の照らし合わせ | AC-75、AC-77、AC-78、AC-87 | なし | E2E-12、TC-128、TC-129、TC-130、TC-131、TC-132、TC-133、TC-196、TC-197 | TASK-12 | 未着手 | なし |
| TASK-14 | メールの送信の基盤（送信サービス・送信の行・再試行・自分で知らせた） | AC-50、AC-51、AC-70 | なし | TC-153、TC-154、TC-155、TC-159、TC-160、TC-166、TC-167、TC-168、TC-169、TC-170、TC-171、TC-211 | TASK-9 | 未着手 | なし |
| TASK-15 | 承諾等の通知 | AC-48、AC-49、AC-69、AC-84、AC-88 | なし | E2E-1、E2E-9、TC-138、TC-139、TC-140、TC-141、TC-142、TC-157、TC-158、TC-164、TC-165、TC-199、TC-209、TC-210 | TASK-7、TASK-12、TASK-14 | 未着手 | なし |
| TASK-16 | 出荷の知らせ | AC-56、AC-57、AC-58、AC-59、AC-68、AC-72、AC-83 | なし | E2E-2、E2E-3、E2E-10、TC-125、TC-143、TC-144、TC-145、TC-146、TC-147、TC-148、TC-149、TC-150、TC-151、TC-152、TC-156、TC-161、TC-162、TC-163、TC-198、TC-207 | TASK-12、TASK-14 | 未着手 | なし |
| TASK-17 | 保持と削除（カートの結びつき・注文の保持の日数） | AC-10、AC-52、AC-53 | なし | E2E-8、TC-21、TC-22、TC-175、TC-177、TC-178、TC-179、TC-180 | TASK-6、TASK-12 | 未着手 | なし |
| TASK-18 | プライバシーポリシーと続けて使う文書 | AC-45、AC-80、AC-82 | なし | TC-183、TC-184、TC-185 | TASK-15、TASK-16、TASK-17 | 未着手 | なし |
| TASK-19 | 横断の点検（個人の情報・ログの出来事・画面の型・キーボード） | AC-42 | なし | TC-181、TC-182、TC-186、TC-187、TC-208 | TASK-10、TASK-13、TASK-15、TASK-16、TASK-17 | 未着手 | なし |

## 成果物と終わりの条件

| 識別子 | 成果物と触る箇所 | 終わりの条件 | 並べて進められるか | 規模の見積もり | 区分 |
|---|---|---|---|---|---|
| TASK-1 | `make add-shop`（`cmd/kit`、`Makefile`）、`features/shop` の登録（`internal/app`、`features/feature.go` の一覧）、`features/shop/migration.sql`（DD-6 の表と制約）、`store.go` の骨組み、設定 S-1〜S-14 の読み込みと起動の検査、カタログが無ければ起動しない | TC-172〜TC-174・TC-176 を先に書いて落ちることを確かめてから通す。TC-189・TC-204 は表を作る前に書いて落ちることを確かめ、`migration.sql` で通す。`go test ./...` とキットの `test/` が通る | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（新しい機能の登録、表が10を超える、設定14件。概念は設計で確定済み） | 設計の判断 DD-2（設定の一覧）、DD-6、DD-9（鍵） |
| TASK-2 | `features/catalog` に項目の拡張の口（欄を出す・検査・同じトランザクションで保存・表示の値）を足し、物販がそれを満たす（`shop_item_terms`）。カタログの作成・編集の画面（SCR-6）、公開の一覧・詳細（SCR-1・SCR-2）、MCP の道具（`features/catalog/mcp.go`）、`docs/domain/catalog.md` の CATALOG-INV-4 | 結んだケースを先に書いて落ちることを確かめてから通す。TC-190 はカタログの既存の試験と合わせ、変更の前後で通ることを確かめる | 作業3と並べられる（触るファイルが重ならない、間の取り決めは DD-2 で確定、依存が一方向、経路の定義を触らない作業3の側だけが条件を満たす） | 中（既存のカタログに口を足す。波及は画面3つと MCP） | 設計の判断 DD-2（カタログとのつなぎ方）、DD-11 |
| TASK-3 | `features/shop/calc.go`（R-1a〜R-1c、R-5 の照らし合わせの型）と、業務の判断のファイルの依存の向きの検査（`test/architecture_test.go` に足すか、物販の試験に置く） | F-2 の期待値の表を単体の試験にし、先に落ちることを確かめてから通す。TC-188 が通る | 作業2・作業4と並べられる（`calc.go` と試験だけを触り、経路の定義・保存・設定に触らない） | 小（純粋な関数と表の試験。外に依存しない） | 設計の判断 DD-2（純粋な計算） |
| TASK-4 | 受け取り方と送料区分の管理画面（SCR-11 の型に沿う画面群のうち受け取り方・区分）、カタログの編集画面の送料区分の選択、`test/admin_ui_test.go` の見本の表 | 結んだケースを先に書いて落ちることを確かめてから通す。TC-46・TC-47 は受け取り方と区分の行をこの作業で足して通す。`test/admin_ui_test.go` が通る | 作業3と並べられる（理由は作業3の行） | 中（管理画面が多い。型は既存の部品） | 設計の判断 DD-3、DD-5、DD-6、DD-12 |
| TASK-5 | 地域・見本（全国一律・11地域）・送料の表の管理画面、見本で置き換える確認の画面、設定の不足の案内、`test/admin_ui_test.go` の見本の表 | 結んだケースを先に書いて落ちることを確かめてから通す。TC-46・TC-47 の地域と送料の表の行を足し、全体が通る | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（画面と見本のデータ。47都道府県の初期値） | 設計の判断 DD-3、DD-5、DD-6、DD-12 |
| TASK-6 | `features/shop/cart.go`・`public.go` のカートの経路（独立経路、`guard.SameOrigin`、`web.EnsureSession`）、カートの画面（SCR-3）の行の操作、公開のヘッダーのカートのリンク | 結んだケースを先に書いて落ちることを確かめてから通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 大（受入条件8件。セッションの発行、所有者の分離、出どころの守りが重なる） | 設計の判断 DD-3、DD-4、DD-10 |
| TASK-7 | カートの画面の受け取り方・都道府県・送料と合計（JavaScript なしのフォーム）、ご注文の条件、同意の欄、在庫品とまとめて送る案内、カートの応答の CSP の例外（G-10）と `no-store` | 結んだケースを先に書いて落ちることを確かめてから通す。TC-43 の決済へ進む要求の側は作業8で通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 大（受入条件8件。計算・設定・表示の結び目） | 設計の判断 DD-2、DD-10、DD-12、DD-13 |
| TASK-8 | `features/shop/stripe.go`（作成・終わらせる・読む。標準の `net/http` だけ）、`checkout.go`（添えた値の照らし合わせ、注文と注文番号の保存、始め直し、補償）、戻りの経路、偽の Stripe（TLS の試験のサーバー） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-4〜E2E-6 は `test/browser/` に足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 大（外部との連携、補償、冪等。試験の偽のサーバーを作る） | 設計の判断 DD-4、DD-5、DD-8、DD-10 |
| TASK-9 | `features/shop/webhook.go`（大きさ → 署名と時刻 → 種類、出来事の記録、読み直し）、支払い済みへの反映、要確認の印、運営者への通知（`internal/notify` の表に出来事を足す） | 結んだケースを先に書いて落ちることを確かめてから通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（受け口1つ。順と冪等が要） | 設計の判断 DD-4、DD-6、DD-8、DD-9 |
| TASK-10 | 完了の案内の画面（SCR-5）、期限切れの通知と J-2 の照会、決済待ちの注文の削除 | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-7 を足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（定期の処理と画面1つ） | 設計の判断 DD-3、DD-4、DD-7 |
| TASK-11 | 注文の一覧と詳細の管理画面（SCR-7・SCR-8）、注文の管理を開く役割の包み（R-7）、届け先を開いたときに Stripe から読む表示と読めないときの案内、決済待ちの注文は 404（Q-38）、`test/admin_ui_test.go` の見本の表 | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-11 を足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（画面2つと役割の確かめ） | 設計の判断 DD-3、DD-5、DD-8 |
| TASK-12 | 注文の編集（SCR-9）、`order.go` の遷移の可否（R-2）、荷物（送り状番号）の保存、運送会社の選択、要確認を外す、前の状態の照らし合わせ | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-2 の編集の部分は作業16で通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（遷移の表をそのまま試験にする） | 設計の判断 DD-2、DD-5、DD-6 |
| TASK-13 | `features/shop/address.go`（R-4 のそろえ方）、同じ送り状番号の照らし合わせ（30日の窓、Stripe から2件読む、読めないときに保存しない） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-12 を足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（外部の読み取りと純粋な比べ方） | 設計の判断 DD-2、DD-5、DD-8 |
| TASK-14 | `features/shop/mail.go`（`cloudflare`・`sendgrid` を1つの口の後ろに）、`shop_mails` の行の拾い出し（実行の権利、回数の上限、Q-39 の放棄の行）、`RunMailOnce`、裏の繰り返し、自分で知らせた、件名と見出しの改行の除去 | 結んだケースを先に書いて落ちることを確かめてから通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 大（非同期の実行、外部の2つの API、同時の拾い出し） | 設計の判断 DD-7、DD-8、DD-9、DD-13 |
| TASK-15 | 承諾等の通知の作成（支払い済みと同じトランザクション）、文面 MSG-1、ひな形 MSG-5、キャンセルで取り消し、キャンセルから戻したら待ちに戻す（TR-23） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-1・E2E-9 を足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（基盤の上の規則。文面1つ） | 設計の判断 DD-6（同時の操作）、DD-7、DD-13 |
| TASK-16 | 出荷の知らせの作成（初めて発送済みにしたとき）、文面 MSG-2、送り直し（SCR-10）、発送済みから戻したら取り消し、送っている最中は戻す保存を受けない | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-2・E2E-3・E2E-10 を足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 大（受入条件7件。編集と送信の重なり） | 設計の判断 DD-6（同時の操作）、DD-7、DD-13 |
| TASK-17 | `Purge` に物販の削除を足す（カートの結びつき、J-4 の保持の日数、`PurgeFeature`）、`/account/delete-all` で物販のカートを消す | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-8 を足して通す | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 小（既存の削除の口に足す） | 設計の判断 DD-6、DD-7 |
| TASK-18 | `/privacy` の物販の告知（`web.PrivacyNotice`）、`docs/deploy.md` の物販の節（設定、Stripe Link の説明と手順、Webhook の版、注文の無い支払いの探し方、前段の流量の制限）、`docs/data-inventory.md`、`README.md` の同梱機能、`docs/domain/shop.md` と業務規則の移し替え | 結んだケースを先に書いて落ちることを確かめてから通す。キットの `test/readme_test.go`・`test/data_schema_test.go`・`test/domain_test.go`・`test/domain_refs_test.go` が通る | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（文書が多いが、キットの突合の試験がある） | 設計の判断 DD-1（続けて使う文書への反映の案）、DD-6、DD-9 |
| TASK-19 | 全部の流れを通すカナリアの試験（`test/canary_test.go` の型）、ログの出来事 L-1〜L-12 の一覧の試験、管理画面の型と狭い幅、キーボードだけの操作、DB の失敗の共通の画面 | 結んだケースを先に書いて落ちることを確かめてから通す（流れの部品は前の作業で揃っている） | 並べない（`store.go`・`migration.sql`・経路の登録を前後の作業と共有する） | 中（横断。直すものが出たら、その作業の側の差分にする） | 設計の判断 DD-6、DD-9、DD-12 |

触る箇所は、2026-12-20 にリポジトリを検索して確かめた（`features/catalog` の `admin.go`・`catalog.go`・`mcp.go`・`store.go`・`migration.sql`、`internal/web/session.go` の `EnsureSession`、`features/feature.go` の `PurgeFeature`、`internal/web/handler.go` の `PrivacyNotice`、`internal/app` の機能の登録、`test/admin_ui_test.go`、`cmd/kit`・`Makefile` の `add-*`）。物販のファイルはまだ無いので、置き場所は DD-2 の予定の名前で書いた。

### 分け方の案と選んだもの

- 選んだ案: 層ではなく、流れの段（土台 → カタログ → 計算 → 送料の設定 → カート → 決済 → 通知の受け口 → 注文の管理 → メール → 保持 → 文書 → 横断の点検）で分けた。どの作業も、終えたときに結んだ受入条件を外から確かめられる。
- 選ばなかった案: 責務ごと（業務の判断 → 保存 → 手順の調整 → 画面）に分ける。受入条件が最後の作業まで確かめられず、作業ごとに先に落ちる試験を書けないため。
- 受入条件が8件の作業（TASK-6・TASK-7）は、目安の上限ちょうど。カートの操作と表示は同じ画面と同じハンドラにまとまるので、これ以上は分けない。TASK-8 はケースが多い（偽の Stripe を作るため）が、受入条件は7件。

## 追跡表

| 要件 | 受入条件 | 確かめる業務規則 | テストケース | 作業 |
|---|---|---|---|---|
| REQ-1 | AC-1 | SHOP-INV-2 | TC-1、TC-2、TC-206 | TASK-2 |
| REQ-1 | AC-2 | SHOP-INV-3 | TC-5、TC-6 | TASK-2 |
| REQ-1 | AC-3 | SHOP-INV-1 | TC-3、TC-4 | TASK-2 |
| REQ-1 | AC-4 | SHOP-INV-4 | TC-7、TC-8 | TASK-2 |
| REQ-2 | AC-5 | SHOP-INV-6、SHOP-INV-10 | E2E-1、TC-12 | TASK-6 |
| REQ-2 | AC-6 | SHOP-INV-6 | TC-13、TC-14、TC-15、TC-193 | TASK-6 |
| REQ-2 | AC-7 | SHOP-INV-10、SHOP-INV-52 | TC-16、TC-45 | TASK-6 |
| REQ-2 | AC-8 | SHOP-INV-8 | TC-17、TC-18 | TASK-6 |
| REQ-2 | AC-9 | SHOP-INV-7 | TC-19、TC-20 | TASK-6 |
| REQ-2 | AC-10 | SHOP-INV-9 | TC-21、TC-22 | TASK-17 |
| REQ-2 | AC-11 | SHOP-INV-10、SHOP-INV-11 | TC-23、TC-24、TC-25、TC-26 | TASK-6 |
| REQ-2 | AC-12 | SHOP-INV-12 | TC-27、TC-28 | TASK-6 |
| REQ-2 | AC-13 | SHOP-INV-21 | TC-29、TC-30、TC-194 | TASK-6 |
| REQ-3 | AC-14 | SHOP-INV-16、SHOP-INV-51 | E2E-1、E2E-3、TC-31、TC-32、TC-33、TC-34、TC-35 | TASK-7 |
| REQ-3 | AC-15 | SHOP-INV-14、SHOP-INV-15 | TC-35、TC-36、TC-37、TC-38、TC-39、TC-44、TC-201 | TASK-3、TASK-7 |
| REQ-3 | AC-16 | SHOP-INV-11、SHOP-INV-14 | TC-41、TC-42、TC-43、TC-202 | TASK-3、TASK-7 |
| REQ-3 | AC-60 | SHOP-INV-15、SHOP-INV-14 | TC-40、TC-43 | TASK-3、TASK-7 |
| REQ-3 | AC-64 | SHOP-INV-58 | E2E-3、TC-59 | TASK-4 |
| REQ-3 | AC-76 | SHOP-INV-65 | TC-71 | TASK-7 |
| REQ-3 | AC-86 | SHOP-INV-58 | TC-58、TC-60 | TASK-4 |
| REQ-4 | AC-17 | SHOP-INV-19 | TC-46 | TASK-4、TASK-5 |
| REQ-4 | AC-18 | SHOP-INV-13 | TC-48 | TASK-5 |
| REQ-4 | AC-19 | SHOP-INV-18 | TC-51、TC-52 | TASK-5 |
| REQ-4 | AC-20 | SHOP-INV-13 | TC-49 | TASK-5 |
| REQ-4 | AC-21 | SHOP-INV-17 | TC-53、TC-54 | TASK-4 |
| REQ-4 | AC-22 | SHOP-INV-13 | TC-50 | TASK-5 |
| REQ-4 | AC-23 | SHOP-INV-17 | TC-55 | TASK-4 |
| REQ-4 | AC-24 | SHOP-INV-19 | TC-47 | TASK-4、TASK-5 |
| REQ-4 | AC-67 | SHOP-INV-61 | TC-56、TC-57 | TASK-4 |
| REQ-5 | AC-25 | SHOP-INV-20 | TC-61 | TASK-8 |
| REQ-5 | AC-26 | SHOP-INV-20 | TC-62、TC-63 | TASK-8 |
| REQ-5 | AC-27 | SHOP-INV-24 | E2E-4、TC-67 | TASK-8 |
| REQ-5 | AC-28 | SHOP-INV-27 | E2E-1、TC-103、TC-104、TC-112 | TASK-10 |
| REQ-5 | AC-29 | SHOP-INV-22 | E2E-5、TC-65、TC-66、TC-192 | TASK-8 |
| REQ-5 | AC-30 | SHOP-INV-23、SHOP-INV-54 | TC-68、TC-69、TC-70 | TASK-7 |
| REQ-5 | AC-61 | SHOP-INV-55 | E2E-6、TC-78、TC-79、TC-80、TC-81、TC-82、TC-191、TC-200 | TASK-8 |
| REQ-5 | AC-62 | SHOP-INV-56 | TC-63、TC-64 | TASK-8 |
| REQ-5 | AC-63 | SHOP-INV-59 | E2E-1、TC-104、TC-112、TC-113、TC-195 | TASK-10 |
| REQ-5 | AC-79 | SHOP-INV-67 | TC-83、TC-84 | TASK-8 |
| REQ-6 | AC-31 | SHOP-INV-24 | E2E-1、TC-92、TC-111 | TASK-9 |
| REQ-6 | AC-32 | SHOP-INV-24 | TC-93 | TASK-9 |
| REQ-6 | AC-33 | SHOP-INV-25 | TC-95、TC-96、TC-97 | TASK-9 |
| REQ-6 | AC-34 | SHOP-INV-24 | TC-94 | TASK-10 |
| REQ-6 | AC-35 | SHOP-INV-26 | E2E-7、TC-100、TC-101 | TASK-10 |
| REQ-6 | AC-36 | SHOP-INV-28 | E2E-11、TC-105、TC-106 | TASK-9 |
| REQ-6 | AC-71 | SHOP-INV-63 | TC-109 | TASK-9 |
| REQ-6 | AC-85 | SHOP-INV-63 | TC-110 | TASK-9 |
| REQ-7 | AC-37 | SHOP-INV-31、SHOP-INV-32 | TC-114 | TASK-11 |
| REQ-7 | AC-38 | SHOP-INV-29、SHOP-INV-30 | E2E-2、TC-85、TC-115 | TASK-11 |
| REQ-7 | AC-39 | SHOP-INV-31、SHOP-INV-32 | E2E-2、TC-117、TC-118、TC-123 | TASK-12 |
| REQ-7 | AC-40 | SHOP-INV-35 | TC-115、TC-116 | TASK-11 |
| REQ-7 | AC-41 | SHOP-INV-31 | TC-119、TC-120 | TASK-11 |
| REQ-7 | AC-42 | SHOP-INV-29 | TC-170、TC-181 | TASK-19 |
| REQ-7 | AC-65 | SHOP-INV-30 | TC-86、TC-136 | TASK-11 |
| REQ-7 | AC-66 | SHOP-INV-32 | TC-117 | TASK-12 |
| REQ-7 | AC-73 | SHOP-INV-28 | E2E-11、TC-106 | TASK-11 |
| REQ-7 | AC-74 | SHOP-INV-33、SHOP-INV-42、SHOP-INV-66 | E2E-2、TC-126、TC-127、TC-147 | TASK-12 |
| REQ-7 | AC-75 | SHOP-INV-66 | E2E-12、TC-128、TC-197 | TASK-13 |
| REQ-7 | AC-77 | SHOP-INV-66 | E2E-12、TC-129、TC-132、TC-196、TC-197 | TASK-13 |
| REQ-7 | AC-78 | SHOP-INV-66 | E2E-12、TC-130 | TASK-13 |
| REQ-7 | AC-81 | SHOP-INV-68 | E2E-2、TC-134、TC-135、TC-147 | TASK-12 |
| REQ-7 | AC-87 | SHOP-INV-66 | TC-131 | TASK-13 |
| REQ-8 | AC-43 | SHOP-INV-36 | E2E-1、TC-107、TC-108 | TASK-9 |
| REQ-9 | AC-44 | SHOP-INV-47、SHOP-INV-54 | TC-172、TC-173、TC-174 | TASK-1 |
| REQ-10 | AC-45 | SHOP-INV-50 | TC-183 | TASK-18 |
| REQ-10 | AC-80 | SHOP-INV-67 | TC-185 | TASK-18 |
| REQ-10 | AC-82 | SHOP-INV-50 | TC-184 | TASK-18 |
| REQ-11 | AC-46 | SHOP-INV-5 | TC-9、TC-10 | TASK-2 |
| REQ-11 | AC-47 | SHOP-INV-37、SHOP-INV-38 | E2E-1、TC-73、TC-74、TC-75 | TASK-7 |
| REQ-11 | AC-48 | SHOP-INV-37、SHOP-INV-39 | E2E-1、TC-138、TC-139、TC-140、TC-165 | TASK-15 |
| REQ-11 | AC-49 | SHOP-INV-40 | TC-142 | TASK-15 |
| REQ-11 | AC-50 | SHOP-INV-44 | E2E-9、TC-153、TC-154、TC-155、TC-211 | TASK-14 |
| REQ-11 | AC-51 | SHOP-INV-45、SHOP-INV-46 | TC-167、TC-168、TC-169、TC-170 | TASK-14 |
| REQ-11 | AC-69 | SHOP-INV-60 | E2E-9、TC-157 | TASK-15 |
| REQ-11 | AC-70 | SHOP-INV-62 | E2E-9、TC-159、TC-160 | TASK-14 |
| REQ-11 | AC-84 | SHOP-INV-69 | TC-164、TC-199 | TASK-15 |
| REQ-11 | AC-88 | SHOP-INV-69 | TC-209、TC-210 | TASK-15 |
| REQ-12 | AC-52 | SHOP-INV-48、SHOP-INV-49 | E2E-8、TC-177、TC-178 | TASK-17 |
| REQ-12 | AC-53 | SHOP-INV-48、SHOP-INV-49 | E2E-8、TC-175、TC-179 | TASK-17 |
| REQ-13 | AC-54 | SHOP-INV-43 | E2E-3、TC-76、TC-77 | TASK-7 |
| REQ-13 | AC-55 | SHOP-INV-33 | TC-122 | TASK-12 |
| REQ-13 | AC-56 | SHOP-INV-41、SHOP-INV-42 | E2E-2、TC-145、TC-147、TC-148 | TASK-16 |
| REQ-13 | AC-57 | SHOP-INV-40、SHOP-INV-41 | E2E-3、TC-125、TC-143、TC-146、TC-198 | TASK-16 |
| REQ-13 | AC-58 | SHOP-INV-40、SHOP-INV-41 | TC-144、TC-149、TC-150、TC-152、TC-207 | TASK-16 |
| REQ-13 | AC-59 | SHOP-INV-44 | TC-156 | TASK-16 |
| REQ-13 | AC-68 | SHOP-INV-57 | TC-151 | TASK-16 |
| REQ-13 | AC-72 | SHOP-INV-64 | E2E-10、TC-161 | TASK-16 |
| REQ-13 | AC-83 | SHOP-INV-64 | TC-162 | TASK-16 |

受入条件に結ばれていないケース（出どころで結んだもの）:

| テストケース | 出どころ | 作業 |
|---|---|---|
| TC-11 | なし | TASK-2 |
| TC-72 | SHOP-INV-65 | TASK-12 |
| TC-87 | SHOP-INV-53 | TASK-8 |
| TC-88 | SHOP-INV-53 | TASK-8 |
| TC-89 | なし | TASK-8 |
| TC-90 | なし | TASK-8 |
| TC-91 | なし | TASK-7 |
| TC-98 | SHOP-INV-25 | TASK-9 |
| TC-99 | なし | TASK-9 |
| TC-102 | なし | TASK-10 |
| TC-121 | なし | TASK-11 |
| TC-124 | SHOP-INV-34 | TASK-12 |
| TC-133 | SHOP-INV-66 | TASK-13 |
| TC-137 | なし | TASK-12 |
| TC-141 | SHOP-INV-39 | TASK-15 |
| TC-158 | SHOP-INV-60 | TASK-15 |
| TC-163 | SHOP-INV-64 | TASK-16 |
| TC-166 | SHOP-INV-40 | TASK-14 |
| TC-171 | なし | TASK-14 |
| TC-176 | なし | TASK-1 |
| TC-180 | なし | TASK-17 |
| TC-182 | なし | TASK-19 |
| TC-186 | なし | TASK-19 |
| TC-187 | なし | TASK-19 |
| TC-188 | なし | TASK-3 |
| TC-189 | なし | TASK-1 |
| TC-190 | なし | TASK-2 |
| TC-203 | なし | TASK-10 |
| TC-204 | SHOP-INV-1、SHOP-INV-5、SHOP-INV-6、SHOP-INV-55、SHOP-INV-66 | TASK-1 |
| TC-205 | SHOP-INV-53 | TASK-8 |
| TC-208 | なし | TASK-19 |

### 抜け漏れの検査の結果

作業に分けるときの検査を `check_artifacts.py --check-set 作業に分けるときの検査`（requirements.md、domain-model.md、sizing.md、design.md、acceptance.md、test-cases.md、tasks.md）で流し、項目 3（88件）・4（19件）・5（223件）・22（19件）がすべて通った（2026-12-20）。道に応じた検査（通常の道）も流し、6・19・20 だけが未判定（検証の記録がまだ無い。実装でケースを通した記録を足すと判定できる）で、ほかは通った。中身:

- すべての受入条件（AC-1〜AC-88。廃止は無い）が、どれかの作業に結ばれている。
- すべての作業に、受入条件がある（出どころだけの作業は無い）。
- 新しく足すケース（TC-1〜TC-211、E2E-1〜E2E-12）は、どれも作業に結ばれている。
- 作業の依存に輪は無い（どの作業も、番号の小さい作業にだけ依存する）。
- 欠けとして返すもの: 無い（要件の受入条件と、受入条件のケースは、テストケースを導くときの検査で通っている）。

実装の後は、作業ごとに変更の事実（コミットの範囲）の欄を足す。今は計画の時点なので、まだ無い。
