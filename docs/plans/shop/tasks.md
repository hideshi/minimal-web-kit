# 物販の機能の作業の一覧と追跡表

型: 作業の一覧、追跡表（hideshi/agent-skills の `dev-task-breakdown`、`99e361c` の版）。工程 `tasks` の成果物。もとにしたもの: [requirements.md](requirements.md)（REQ-1〜REQ-13、AC-1〜AC-90）、[test-cases.md](test-cases.md)（TC-1〜TC-224）と [acceptance.md](acceptance.md)（E2E-1〜E2E-12）、[design.md](design.md)（DD-1〜DD-13）、[domain-model.md](domain-model.md)（SHOP-INV-1〜69）。

- 作業の識別子は `TASK-` の1つの系列。並びは進める順（TASK-20 はレビューの指摘 TK-8 で TASK-8 から分けたので、TASK-8 の次に置いた）。TASK-1〜TASK-5 は「終わり」（時刻の形の問い Q-41 は UNIX 秒で確定）。ほかは「未着手」。
- 既定の終わりの条件: 作業ごとに、結んだケースを先に書いて正しい理由で落ちることを確かめ、最小の実装で通し、整える（`dev-test-first`）。終えたら差分を点検する（`dev-diff-check`）。テストを最後にまとめる作業は作らない。
- 1つのケースを2つ以上の作業に結んだものは、前の作業がその作業の時点で揃う部分を書いて通し、後の作業が残りの部分を足して全体を通す。どの作業がどの部分かは「終わりの条件」に書いた。
- 受入条件が満たされたと判定するのは、その受入条件のケースを持つ最後の作業が終わったとき（追跡表の「作業」の欄に、受入条件を主に作る作業と、ケースを持つ作業をすべて並べた）。
- 突き合わせの相手の文書（`docs/domain/shop.md` の規則の行、`docs/data-inventory.md`、`docs/ui/use-cases.md`、`README.md`）は、その規則・表・画面を足すこの作業の中で一緒に足す（`test/domain_test.go`・`test/data_schema_test.go`・`test/usecase_test.go`・`test/readme_test.go` を落とさない）。
- 画面の設計で Q-40 で採り直した所（SCR-3・SCR-4・SCR-5・SCR-8・SCR-9・SCR-12・SCR-16）に結ばれたケースは、その作業でケースを書くときに、採り直した画面の文と期待結果を照らし直す。
- 承認境界に当たる変更は、作業ごとの行に書いた。どれも設計で人が採ったもの（保存のデータ、CSP の `form-action` の例外 G-10、外への通信）だけ。`go.mod` の変更、CSS/JS のファイルの追加はしない（DD-12 の足りない所は `style.css` の中に足す）。これを外れたら、その作業を止めて人に聞く。

## 作業

<!-- dev-artifact: 作業 v2 -->
| 識別子 | 名前 | 対応する受入条件 | 出どころ | 足す・通すテストケース | 先に終わっている必要がある作業 | 状態 | 廃止の印 |
|---|---|---|---|---|---|---|---|
| TASK-1 | 物販の土台（有効化・前提の設定・表・保存の骨組み） | AC-44 | なし | TC-172、TC-173、TC-176、TC-189、TC-204 | なし | 終わり | なし |
| TASK-2 | カタログの拡張の口と、価格・受注生産の欄 | AC-1、AC-2、AC-3、AC-4、AC-46 | なし | TC-1、TC-2、TC-3、TC-4、TC-5、TC-6、TC-7、TC-8、TC-9、TC-10、TC-11、TC-190、TC-206 | TASK-1 | 終わり | なし |
| TASK-3 | 送料と額の計算（業務の判断） | AC-15、AC-16、AC-60 | なし | TC-36、TC-37、TC-38、TC-39、TC-40、TC-41、TC-42、TC-44、TC-45、TC-188、TC-201、TC-202、TC-213、TC-214 | TASK-1 | 終わり | なし |
| TASK-4 | 受け取り方と送料区分の管理画面 | AC-17、AC-21、AC-23、AC-24、AC-64、AC-67、AC-86 | なし | TC-46、TC-47、TC-53、TC-54、TC-55、TC-56、TC-57、TC-58、TC-189、TC-215 | TASK-2 | 終わり | なし |
| TASK-5 | 地域・見本・送料の表の管理画面 | AC-17、AC-18、AC-19、AC-20、AC-22、AC-24、AC-67 | なし | TC-46、TC-47、TC-48、TC-49、TC-50、TC-51、TC-52、TC-56、TC-57、TC-189 | TASK-4 | 終わり | なし |
| TASK-6 | カートの操作（入れる・数量・外す・分離・出どころ） | AC-2、AC-5、AC-6、AC-7、AC-8、AC-9、AC-11、AC-12、AC-13、AC-46 | なし | TC-5、TC-6、TC-9、TC-12、TC-13、TC-14、TC-15、TC-17、TC-18、TC-19、TC-20、TC-23、TC-25、TC-26、TC-27、TC-28、TC-29、TC-30、TC-193、TC-194 | TASK-2 | 終わり | なし |
| TASK-7 | カートの送料・注文の条件・同意の欄 | AC-6、AC-7、AC-14、AC-15、AC-16、AC-30、AC-44、AC-47、AC-54、AC-60、AC-76 | なし | TC-16、TC-31、TC-33、TC-34、TC-43、TC-46、TC-53、TC-55、TC-68、TC-70、TC-71、TC-75、TC-91、TC-174、TC-190、TC-225、TC-226、TC-227、TC-228、TC-233、TC-234 | TASK-3、TASK-5、TASK-6、TASK-21 | 終わり | なし |
| TASK-8 | 決済の開始（偽の Stripe、決済の画面の作成、戻り） | AC-11、AC-14、AC-15、AC-25、AC-26、AC-27、AC-29、AC-30、AC-47、AC-54、AC-62、AC-79、AC-90 | なし | E2E-4、E2E-5、TC-23、TC-24、TC-26、TC-29、TC-30、TC-32、TC-35、TC-43、TC-61、TC-62、TC-63、TC-64、TC-65、TC-66、TC-67、TC-69、TC-73、TC-74、TC-76、TC-77、TC-83、TC-84、TC-87、TC-88、TC-89、TC-90、TC-182、TC-205、TC-189、TC-194、TC-222、TC-240、TC-241、TC-242、TC-243、TC-244 | TASK-7、TASK-21、TASK-22 | 進行中 | なし |
| TASK-20 | 決済の始め直しと補償 | AC-61 | なし | E2E-6、TC-78、TC-79、TC-80、TC-81、TC-82、TC-191、TC-192、TC-200 | TASK-8 | 進行中 | なし |
| TASK-21 | 1回の注文の上限を商品ごとに決める（Q-44） | AC-4、AC-6、AC-89、AC-90 | なし | TC-12、TC-13、TC-14、TC-15、TC-216、TC-217、TC-218、TC-219、TC-220、TC-221、TC-223、TC-224 | TASK-6 | 終わり | なし |
| TASK-22 | カートの送料と合計を、欄を変えたときに計算し直す（htmx。Q-45） | AC-6、AC-14 | なし | TC-229、TC-230、TC-231、TC-232、TC-235、TC-236、TC-237、TC-238、TC-239 | TASK-7 | 終わり | なし |
| TASK-9 | Stripe の通知の受け口と支払い済みへの反映 | AC-28、AC-31、AC-32、AC-33、AC-36、AC-43、AC-61、AC-71、AC-85 | なし | TC-92、TC-93、TC-95、TC-96、TC-97、TC-98、TC-99、TC-105、TC-107、TC-108、TC-109、TC-110、TC-111、TC-181、TC-182、TC-245、TC-246 | TASK-8 | 進行中 | なし |
| TASK-10 | 完了の案内、期限切れの注文、所有者との結びつきを外す | AC-28、AC-34、AC-35、AC-63、AC-64 | なし | E2E-7、TC-18、TC-59、TC-94、TC-100、TC-101、TC-102、TC-103、TC-104、TC-112、TC-113、TC-182、TC-195、TC-203、TC-247 | TASK-9 | 進行中 | なし |
| TASK-11 | 注文の一覧と詳細（届け先の読み取り） | AC-37、AC-38、AC-40、AC-41、AC-65、AC-73 | なし | E2E-11、TC-85、TC-86、TC-92、TC-106、TC-114、TC-115、TC-116、TC-119、TC-120、TC-121、TC-136、TC-181 | TASK-9 | 進行中 | なし |
| TASK-12 | 注文の編集と状態の遷移 | AC-39、AC-55、AC-66、AC-74、AC-81 | なし | TC-72、TC-91、TC-117、TC-118、TC-122、TC-123、TC-124、TC-126、TC-127、TC-134、TC-135、TC-137、TC-182、TC-188 | TASK-10、TASK-11 | 進行中 | なし |
| TASK-13 | 同じ送り状番号の照らし合わせ | AC-75、AC-77、AC-78、AC-87 | なし | E2E-12、TC-128、TC-129、TC-130、TC-131、TC-132、TC-133、TC-181、TC-182、TC-196、TC-197、TC-188 | TASK-12 | 進行中 | なし |
| TASK-14 | メールの送信の基盤と承諾等の通知の文面 | AC-50、AC-51、AC-70 | なし | TC-140、TC-153、TC-154、TC-155、TC-159、TC-160、TC-166、TC-167、TC-168、TC-169、TC-170、TC-171、TC-181、TC-182、TC-211、TC-248、TC-249、TC-250、TC-251 | TASK-11 | 進行中 | なし |
| TASK-15 | 承諾等の通知の規則（作る・取り消す・戻す・ひな形） | AC-5、AC-14、AC-47、AC-48、AC-49、AC-69、AC-84、AC-86、AC-88 | なし | E2E-1、E2E-9、TC-60、TC-95、TC-96、TC-101、TC-138、TC-139、TC-141、TC-142、TC-157、TC-158、TC-164、TC-166、TC-165、TC-199、TC-209、TC-210、TC-211、TC-212、TC-189、TC-252、TC-253、TC-254、TC-255、TC-256、TC-257、TC-258、TC-259 | TASK-7、TASK-10、TASK-12、TASK-14 | 進行中 | なし |
| TASK-16 | 出荷の知らせ | AC-14、AC-42、AC-51、AC-54、AC-56、AC-57、AC-58、AC-59、AC-64、AC-68、AC-72、AC-83 | なし | E2E-2、E2E-3、E2E-10、TC-119、TC-125、TC-143、TC-144、TC-145、TC-146、TC-147、TC-148、TC-149、TC-150、TC-151、TC-152、TC-156、TC-161、TC-162、TC-163、TC-170、TC-182、TC-198、TC-207、TC-260、TC-261、TC-262、TC-263 | TASK-10、TASK-12、TASK-14 | 進行中 | なし |
| TASK-17 | 保持と削除（カートの行・注文の保持の日数） | AC-10、AC-52、AC-53 | なし | E2E-8、TC-21、TC-22、TC-175、TC-177、TC-178、TC-179、TC-180、TC-182、TC-264、TC-265、TC-266、TC-267 | TASK-6、TASK-12 | 進行中 | なし |
| TASK-18 | プライバシーポリシーと残りの文書 | AC-45、AC-80、AC-82 | なし | TC-183、TC-184、TC-185、TC-268、TC-269 | TASK-15、TASK-16、TASK-17 | 進行中 | なし |
| TASK-19 | 横断の確かめ（全部の流れを通すカナリア・ログ・画面の型・キーボード） | AC-42 | なし | TC-181、TC-182、TC-186、TC-187、TC-208、TC-270、TC-271、TC-272、TC-273、TC-274、TC-275、TC-276、TC-277、TC-278、TC-279 | TASK-10、TASK-13、TASK-15、TASK-16、TASK-17、TASK-20 | 進行中 | なし |

## 成果物と終わりの条件

| 識別子 | 成果物と触る箇所 | 承認境界 | 終わりの条件 | 並べて進められるか | 規模の見積もり | 区分 |
|---|---|---|---|---|---|---|
| TASK-1 | `make add-shop`（`cmd/kit`、`Makefile`）、`features/shop` の登録（`internal/app`、`features/feature.go`）、`features/shop/migration.sql`（DD-6 の表と制約をすべて）、`store.go` の骨組み、土台に要る設定だけ（S-1 鍵、S-2 接続先、S-14 `SITE_URL` を必須に、カタログが無ければ起動しない）。`docs/domain/shop.md` の枠と、この作業が試験する規則の行、`docs/data-inventory.md` の物販の表の行、`README.md` の同梱機能の行 | 承認境界2（保存のデータ。設計で人が採った表と列だけ） | TC-172・TC-173・TC-176 を先に書いて落ちることを確かめてから通す。TC-189・TC-204 は表を作る前に書いて落ちることを確かめ、`migration.sql` で通す。`go test ./...` とキットの `test/` が通る。TC-189 は、この作業で TC-204 が守る制約（DD-6 の CHECK と一意の制約のうち TC-204 の入力に当たるもの）を外した版で TC-204 が落ちることを確かめる部分。残りは、その制約を守る試験を書く作業（TASK-4・TASK-5・TASK-8・TASK-15）が足す | 並べない（`migration.sql` と機能の登録を作り、ほかの全部の作業の前提になる） | 中（新しい機能の登録、表が10を超える。概念は設計で確定済み） | 設計の判断 DD-2（設定の一覧）、DD-6、DD-9 |
| TASK-2 | `features/catalog` に項目の拡張の口（欄を出す・検査・同じトランザクションで保存・表示の値）を足し、物販がそれを満たす（`shop_item_terms`）。カタログの作成・編集の画面（SCR-6）、公開の一覧・詳細（SCR-1・SCR-2）、MCP の道具（`features/catalog/mcp.go`）、`docs/domain/catalog.md` の CATALOG-INV-4、`docs/components.md` の部品 `price` | 承認境界2（`shop_item_terms`） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-190 は、この作業でカタログの既存の試験（結合とブラウザ）が変更の後も通ることを確かめ、CSP の試験にカートの応答だけの例外を足した版は TASK-7 が通す。TC-5・TC-6・TC-9 は、この作業で一覧・詳細・管理画面の表示の部分（価格と「カートに入れる」の出し分け、目安の表示）を書いて通し、カートに入れる・直接の `POST /cart/items` を拒む・カートの行に目安が出る部分は TASK-6 が足す | 並べない（TASK-3 とはファイルが重ならないが、TASK-2 は機能の登録とカタログの経路を触る。手順5は組の両方が条件を満たすことを求める） | 中（既存のカタログに口を足す。波及は画面3つと MCP） | 設計の判断 DD-2（カタログとのつなぎ方）、DD-11、DD-12 |
| TASK-3 | `features/shop/calc.go`（R-1a〜R-1c、R-5 の照らし合わせの型）と、業務の判断のファイルの依存の向きの検査 | なし | F-2 の期待値の表を単体の試験にし、先に落ちることを確かめてから通す。TC-188 が通る | 並べない（TASK-3 の側は条件を満たすが、組になる TASK-2・TASK-4 が経路の登録を触る。順番は TASK-1 の後ならどこでもよい） | 小（純粋な関数と表の試験。外に依存しない） | 設計の判断 DD-2（純粋な計算） |
| TASK-4 | 受け取り方と送料区分の管理画面（受け取り方・区分の一覧・作成・編集・削除）、カタログの編集画面の送料区分の選択、`test/admin_ui_test.go` の見本の表、`test/browser/` の `TestLayout_ListScreensMatch`・`TestAdminScreenshots` の物販の画面 | 承認境界2（設計で採った表だけ） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-46・TC-47 は受け取り方と区分の行をこの作業で足して通す。TC-53・TC-55 は、項目の区分を選ぶ・開き直す・区分を消すと既定になる部分をこの作業で通し、カートの送料の部分は TASK-7 が足す。TC-56・TC-57 の送料の表の欄と行の部分は TASK-5 が足す。`test/admin_ui_test.go` が通る。TC-189 の部分: TC-54・TC-58 が守る制約（既定の区分の部分の一意の索引、住所が要らない受け取り方の説明の CHECK）を外した版で、TC-54・TC-58 が落ちることを確かめる | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（管理画面が多い。型は既存の部品） | 設計の判断 DD-3、DD-5、DD-6、DD-12 |
| TASK-5 | 地域・見本（全国一律・11地域）・送料の表の管理画面、見本で置き換える確認の画面、設定の不足の案内、`test/admin_ui_test.go` と `test/browser/` の見本の表 | 承認境界2（設計で採った表だけ） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-46・TC-47 の地域と送料の表の行を足して通す（TC-46 のカートの送料の部分は作業7）。TC-56・TC-57 の送料の表の部分（住所が要る受け取り方に送料の表の欄が出る、要否を変える要求で送料の表の行が変わらない）を足して通す。TC-189 の部分: TC-49 が守る制約（`shop_zone_prefectures` の主キー）を外した版で、TC-49 が落ちることを確かめる | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（画面と見本のデータ。47都道府県の初期値） | 設計の判断 DD-3、DD-5、DD-6、DD-12 |
| TASK-6 | `features/shop/cart.go`・`public.go` のカートの経路（独立経路、`guard.SameOrigin`、`web.EnsureSession`）、カートの画面（SCR-3）の行の操作、Core の公開のヘッダーの枠（G-16。`internal/web`）とカートのリンク、`docs/components.md` の `public-header-extra`・`qty-select` | 承認境界2（Cookie とカートの行。設計で採ったもの） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-5・TC-6・TC-9 のカートの部分（入れる、直接の要求の `item_unavailable`、カートの行の目安）をこの作業で足して全体を通す。TC-18 はカタログとカートの部分（決済の後の画面は TASK-10）、TC-23・TC-26 はカートの表示の部分（決済へ進めないこと・決済に今の価格を使うことは TASK-8）、TC-29・TC-30・TC-194 は `POST /cart/items`・`POST /cart` の部分（`POST /cart/checkout` は TASK-8） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 大（受入条件8件。セッションの発行、所有者の分離、出どころの守り、Core の枠が重なる） | 設計の判断 DD-3、DD-4、DD-10、DD-12 |
| TASK-7 | カートの画面の受け取り方・都道府県・送料と合計（JavaScript なしのフォーム）、ご注文の条件（S-13 の特定商取引法の表記のパス）、在庫品の発送の目安（S-6）、同意の欄と送る範囲（S-9 の値を読むだけ）、在庫品とまとめて送る案内、カートの応答の CSP の例外（G-10）と `no-store`、`AGENTS.md` の承認済みの例外への `form-action` の追記、トークン `--table-qty-min` | 承認境界5（CSP の `form-action` の例外。設計で人が採った G-10） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-43 の決済へ進む要求の側、TC-91 の完了の案内と注文の画面の側は、後の作業で通す。TC-190 は CSP の試験にカートの応答だけの例外を足した版を通す（カタログの既存の試験の部分は TASK-2 で通した） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 大（受入条件8件。計算・設定・表示の結び目） | 設計の判断 DD-2、DD-10、DD-12、DD-13 |
| TASK-8 | `features/shop/stripe.go`（作成・読む。標準の `net/http` だけ）、`checkout.go`（添えた値の照らし合わせ、注文と注文番号（S-5）の保存）、Link の設定（S-3）、決済の画面のホスト（S-4）、戻りの経路、偽の Stripe（TLS の試験のサーバー）、ログの出来事の表の試験の枠（TC-182） | 承認境界3（Stripe への通信。設計で人が採ったもの） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-4・E2E-5 は `test/browser/` に足して通す。あわせて、人が Stripe のテスト環境で決済の画面の表示を確かめる（acceptance.md の AC-25 の決め）。TC-189 の部分: TC-88 が守る制約（`number` の一意）を外した版で、TC-88 が落ちることを確かめる。「決済へ進む」に添える表示した時の合計・数量・単価・受け取り方・都道府県（SHOP-INV-56・SHOP-INV-10）は、htmx で差し替える節の中に置く（外に置くと、欄を変えた後に古い値が残る。再レビューの RR-8、再々レビューの R3-2 の (c)）。照らし合わせでは、送られた同意の欄の版（`consent_key`）が今の版と違えば同意を受けずに戻し（R3-2 の (a)。T-29）、送られた行の集まりがカートの行の集まりと違えば戻す（R3-2 の (b)）。TC-240〜TC-242。あわせて、再々レビューの後のレビュー（review-brief-9）の低の指摘を、この作業の初めに扱う: R4-1（`design.md` の DD-2 の R-5、DD-4 の計算済みの値の箇条、DD-5 の `cart_changed` の行に、行の集まりと同意の欄の版を足し、版が違うときに出す文とエラーを決めて TC-240 に書く。文を足すなら依頼者に採ってもらう）、R4-2（上限を超えた・形の誤りの htmx の応答でも、送られた行の集まりがカートと違えば開き直させる）、R4-3（行の集まりを比べるために読んだカートの行を `showCart` に渡し、読み込みを1回にする） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 大（外部との連携。試験の偽のサーバーを作る） | 設計の判断 DD-4、DD-5、DD-8、DD-10 |
| TASK-20 | 決済の始め直し（前の決済の画面を終わらせる、支払われていたときの扱い、2つのタブ）と、保存の失敗の補償（`stripe_compensate`） | 承認境界3（同上） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-6 を足して通す。期限を過ぎた決済待ちの注文があっても「決済へ進む」で詰まらず、`checkout_previous_open` の文の「長いときは1時間ほど」が成り立つ（review-brief-10 の R5-3）。同じ所有者の2つ目の要求は、排他を取れなければ待たずに「少し時間をおいて」の文で返す（review-brief-11 の R6-1） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（同時の要求と補償。作業8の偽の Stripe を使う） | 設計の判断 DD-4、DD-8 |
| TASK-21 | `features/shop/migration.sql`（`shop_item_terms.max_quantity`、カートと注文の行の数量の CHECK を 1〜10）、`catalogext.go`（「販売」の欄に上限、検査、保存、表示の値、MCP の読み取り）、`cart.go`・`cart_store.go`（項目ごとの上限で入れる・変える、上限より多い行の案内）、カタログの詳細の数量の選択、`docs/domain/shop.md`・`docs/data-inventory.md`（新しい列） | 2（保存データの追加: 販売条件の列。2026-12-20 に依頼者が案を採った。Q-44） | 結んだケースが通る。TC-12〜TC-15 は上限を決めていない項目で通り続ける。TC-222（決済の開始で上限より多い行を拒む）は決済の受け口を作る TASK-8 で通す | いいえ（TASK-6 のカートのコードを直す。TASK-7 より前に入れる） | 小 | 通常 |
| TASK-22 | `features/shop/views/cart.html`（htmx の読み込み、差し替える節の `id`、読み上げの段落、欄の変化で送る属性）・`cart.go`（`HX-Request` の送信に画面を返す、最後の行を外したら開き直させる、行のあるカートの画面だけ自サイトのJSを許す）、Core の `web.AllowScripts`・`web.AllowFormAction` を重ねられるようにする、`test/template_test.go` の `htmxScreens`、`AGENTS.md` と `skills/minimal-web-kit-implementation` の承認済みの例外 | 4・5（カートの画面で htmx を読み込み、その応答だけ `script-src 'self'`。2026-12-21 に依頼者が採った。Q-45） | 結んだケースを先に書いて落ちることを確かめてから通す。JavaScript なしの動き（TC-31）が通り続ける | いいえ（TASK-7 のカートのコードを直す。TASK-8 より前に入れる） | 小 | 設計の判断 DD-1（T-27）、DD-10（G-17）、DD-12 |
| TASK-9 | `features/shop/webhook.go`（大きさ → 署名と時刻 → 種類、出来事の記録、読み直し）と Core の本文の上限つきの登録の口（G-5。`internal/web`）、支払い済みへの反映、要確認の印、運営者への通知（`internal/notify` の表に出来事を足す）、受けた出来事の記録を30日で消す処理（J-5）、全部の流れを通すカナリアの試験の枠（TC-181。届け先を初めて扱う作業） | 承認境界2（受けた出来事の記録）、3（Stripe への読み直し） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-92 の一覧の表示の側は作業11、TC-95・TC-96 の送信の行の側は作業15で通す。決済の始め直しで前の画面の終了が成功した直後に支払いの反映が入る並びの試験を1つ足す（review-brief-12 の R7-3） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（受け口1つ。順と冪等が要） | 設計の判断 DD-4、DD-6、DD-7、DD-8、DD-9 |
| TASK-10 | 完了の案内の画面（SCR-4）、期限切れの通知と J-2 の照会、決済待ちの注文の削除、注文と所有者の結びつきを支払いから1日で外す処理（J-3） | 承認境界3（J-2 の照会） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-7 を足して通す。定期の片づけの記録 `shop sweep` を、消したものも失敗も無い回に出すかを決める（review-brief-14 の R9-4。L-13 は毎回1行）。TC-101 の送信の行の側は作業15で通す | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（定期の処理2つと画面1つ） | 設計の判断 DD-3、DD-4、DD-7 |
| TASK-11 | 注文の一覧と詳細の管理画面（SCR-7・SCR-8）、注文の管理を開く役割の包み（R-7）と設定 S-7、届け先を開いたときに Stripe から読む表示と読めないときの案内、決済待ちの注文は注文の経路のどれでも 404（Q-38）、`test/admin_ui_test.go` と `test/browser/` の見本の表、カナリアの試験に詳細の流れを足す | 承認境界3（届け先の読み取り） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-11 を足して通す。TC-119 の送り直し・自分で知らせたの経路は作業16で通す | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（画面2つと役割の確かめ） | 設計の判断 DD-3、DD-5、DD-8 |
| TASK-12 | 注文の編集（SCR-9）、`order.go` の遷移の可否（R-2）、荷物（送り状番号）の保存、運送会社の選択、要確認を外す、前の状態の照らし合わせ。支払いから1日の内にキャンセル・発送済みにした注文の完了の案内の文を決める（今は、決済待ちのほかは全部「ご注文ありがとうございます」と発送の案内を出す。TASK-10 の V-2）。要確認の注意書きの終わりに、どうするかの文と「要確認を外す」を足す（review-brief-18 の R13-4） | なし | 結んだケースを先に書いて落ちることを確かめてから通す。TC-188 は `order.go` を依存の検査の一覧に足して通す（`calc.go` の部分は TASK-3 で通した） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（遷移の表をそのまま試験にする） | 設計の判断 DD-2、DD-5、DD-6 |
| TASK-13 | `features/shop/address.go`（R-4 のそろえ方）、同じ送り状番号の照らし合わせ（30日の窓、Stripe から2件読む、読めないときに保存しない）、カナリアの試験に照らし合わせの流れを足す | 承認境界3（届け先の読み取り） | 結んだケースを先に書いて落ちることを確かめてから通す。TC-188 は `address.go` を依存の検査の一覧に足して通す。E2E-12 を足して通す | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（外部の読み取りと純粋な比べ方） | 設計の判断 DD-2、DD-5、DD-8 |
| TASK-14 | `features/shop/mail.go`（`cloudflare`・`sendgrid` を1つの口の後ろに）と送信の設定（S-9〜S-12）、`shop_mails` の行の拾い出し（実行の権利、回数の上限、Q-39 の放棄の行と注文の状態の条件）、`RunMailOnce`、裏の繰り返し、自分で知らせた、承諾等の通知の文面（MSG-1）、件名と見出しの改行の除去、カナリアの試験に送信の流れを足す | 承認境界3（送信サービスへの通信） | 結んだケースを先に書いて落ちることを確かめてから通す（試験は、送信の行を試験の側で作って拾わせる）。TC-211 のひな形の側と、TC-166 の「保存が失敗したら行が無い」は作業15、TC-170 の出荷の知らせの側は作業16で通す | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 大（非同期の実行、外部の2つの API、同時の拾い出し） | 設計の判断 DD-7、DD-8、DD-9、DD-13 |
| TASK-15 | 承諾等の通知の行を支払い済みと同じトランザクションで作る、送る範囲と同意、ひな形（MSG-5）、キャンセルで取り消し、キャンセルから戻したら待ちに戻す（TR-23）。完了の案内のメールの文を、今の設定でなく注文の時に作った送信の行などで出し分けるかを決める（review-brief-16 の R11-3）。起動したときに待ちの行をすぐ1回試すか（R18-1）は、Q-73 の回答のとおりにする | なし | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-1・E2E-9 を足して通す。TC-189 の部分: TC-95・TC-142 が守る制約（`shop_stripe_events` の主キー、`shop_mails` の (`order_id`, `kind`) の一意）を外した版で、TC-95・TC-142 が落ちることを確かめる。これで TC-189 の全体が通る | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 中（基盤の上の規則） | 設計の判断 DD-6（同時の操作）、DD-7、DD-13 |
| TASK-16 | 出荷の知らせの作成（初めて発送済みにしたとき）、文面 MSG-2（`deliverMail` は種類を見ずに承諾等の通知の文面を作るので、`DueMails` の種類の条件を外すときに文面を切り替える。R17-7。失敗の注意書きを理由で分けるかも決める。Q-72）、送り直し（SCR-10）、発送済みから戻したら取り消し、送っている最中は戻す保存を受けない | なし | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-2・E2E-3・E2E-10 を足して通す | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 大（受入条件7件。編集と送信の重なり） | 設計の判断 DD-6（同時の操作）、DD-7、DD-13 |
| TASK-17 | `/account/delete-all` のセッションの破棄と30日の放置で物販のカートの行を消す（`PurgeFeature`）、保持の日数の設定（S-8）と J-4 の削除 | 承認境界2（保持の日数） | 結んだケースを先に書いて落ちることを確かめてから通す。E2E-8 を足して通す。匿名セッションの Cookie の期限を使うたびに延ばし、最後の利用から30日に合わせる（Q-59 の案A。Core の `internal/web/session.go`。ほかの機能への影響も確かめる） | 並べない（物販の経路の登録（`admin.go`・`public.go`）と `store.go` を前後の作業と共有する） | 小（既存の削除の口に足す） | 設計の判断 DD-6、DD-7 |
| TASK-18 | `/privacy` の物販の告知（`web.PrivacyNotice`）、`docs/deploy.md` の物販の節（設定、Stripe Link の説明と手順、Webhook の版、注文の無い支払いの探し方、同じ Stripe のアカウントをこのキットのほかのサイトと共有しないこと（review-brief-14 の R9-1）、届け先の都道府県を読めないと要確認の印が付くこと（R9-2）、前段の流量の制限、`shop sweep` の `failed` が続くときの見方（運営者への通知の対象ではない。review-brief-16 の R11-4）、鍵やアカウントを替えると、替える前に決済の画面を開いたブラウザは最長3日ほど決済へ進めないこと（review-brief-17 の R12-1）、`shop order expired` の `via=missing` が出たら鍵とアカウントを確かめること（R12-3））、`skills/minimal-web-kit-privacy` の物販の項目、形式モデルを続けて使う場所へ移す（models/README.md の「置き場所」） | なし | 結んだケースを先に書いて落ちることを確かめてから通す。キットの `test/` が通る | TASK-19 と並べられる（TASK-18 は文書と `skills/` だけ、TASK-19 は `test/` と物販の試験だけを触り、重ならない。間の取り決めは設計で確定。互いに依存しない。経路の定義を触らない） | 小（文書。突き合わせの相手は前の作業で足してある） | 設計の判断 DD-1（続けて使う文書への反映の案）、DD-9 |
| TASK-19 | 全部の流れを通すカナリアの試験と、ログの出来事の表の試験を、DD-9 の出来事の一覧のすべての行で通す。管理画面の型と狭い幅、キーボードだけの操作、DB の失敗の共通の画面。セッションの Cookie の付いた応答がどの経路でも `no-store` なことの確かめも入れる（review-brief-29 の R24-1） | なし | 結んだケースを先に書いて落ちることを確かめてから通す。漏れが見つかったら、その流れを足した作業の側の直しとして差分に分ける | TASK-18 と並べられる（理由は TASK-18 の行） | 中（横断の確かめ。部品は前の作業で揃っている） | 設計の判断 DD-6、DD-9、DD-12 |

触る箇所は、2026-12-20 にリポジトリを検索して確かめた（`features/catalog` の `admin.go`・`catalog.go`・`mcp.go`・`store.go`・`migration.sql`、`internal/web/session.go` の `EnsureSession`、`features/feature.go` の `PurgeFeature`、`internal/web/handler.go` の `PrivacyNotice`、`internal/app` の機能の登録、`test/admin_ui_test.go`、`test/domain_test.go`・`test/data_schema_test.go`・`test/usecase_test.go`・`test/readme_test.go`、`cmd/kit`・`Makefile` の `add-*`）。物販のファイルはまだ無いので、置き場所は DD-2 の予定の名前で書いた。変更の行数は見込んでいない。

### 分け方の案と選んだもの

- 選んだ案: 層ではなく、流れの段（土台 → カタログ → 計算 → 送料の設定 → カート → 決済 → 通知の受け口 → 注文の管理 → メール → 保持 → 文書 → 横断の確かめ）で分けた。設定、突き合わせの相手の文書、カナリアとログの試験は、それを使う作業で一緒に足す。
- 選ばなかった案: 責務ごと（業務の判断 → 保存 → 手順の調整 → 画面）に分ける。受入条件が最後の作業まで確かめられず、作業ごとに先に落ちる試験を書けないため。
- 受入条件が8件の作業（TASK-6・TASK-7）は、目安の上限ちょうど。カートの操作と表示は同じ画面と同じハンドラにまとまるので、これ以上は分けない。
- TASK-8 は、始め直しと補償を TASK-20 に分けた後も、ケースが30ある。決済へ進む要求の前の検査（数量、送料、同意、出どころ）のケースを、要求の受け口のある TASK-8 に集めたため。受入条件は6件で、どのケースも同じ受け口と偽の Stripe を使うので、レビューは受け口の単位で見られる。

## 追跡表

| 要件 | 受入条件 | 確かめる業務規則 | テストケース | 作業 |
|---|---|---|---|---|
| REQ-1 | AC-1 | SHOP-INV-2 | TC-1、TC-2、TC-206 | TASK-2 |
| REQ-1 | AC-2 | SHOP-INV-3 | TC-5、TC-6 | TASK-2、TASK-6 |
| REQ-1 | AC-3 | SHOP-INV-1 | TC-3、TC-4 | TASK-2 |
| REQ-1 | AC-4 | SHOP-INV-4 | TC-7、TC-8、TC-223 | TASK-2、TASK-21 |
| REQ-1 | AC-89 | SHOP-INV-6 | TC-219、TC-220 | TASK-21 |
| REQ-2 | AC-5 | SHOP-INV-6、SHOP-INV-10 | E2E-1、TC-12 | TASK-6、TASK-15 |
| REQ-2 | AC-6 | SHOP-INV-6、SHOP-INV-11、SHOP-INV-51 | TC-13、TC-14、TC-15、TC-193、TC-216、TC-217、TC-218、TC-231、TC-233、TC-237、TC-239 | TASK-6、TASK-7、TASK-21、TASK-22 |
| REQ-2 | AC-7 | SHOP-INV-10、SHOP-INV-52 | TC-16、TC-45 | TASK-3、TASK-6、TASK-7 |
| REQ-2 | AC-8 | SHOP-INV-8 | TC-17、TC-18 | TASK-6、TASK-10 |
| REQ-2 | AC-9 | SHOP-INV-7 | TC-19、TC-20 | TASK-6 |
| REQ-2 | AC-10 | SHOP-INV-9 | TC-21、TC-22、TC-264、TC-267 | TASK-17 |
| REQ-2 | AC-11 | SHOP-INV-10、SHOP-INV-11 | TC-23、TC-24、TC-25、TC-26 | TASK-6、TASK-8 |
| REQ-2 | AC-12 | SHOP-INV-12 | TC-27、TC-28 | TASK-6 |
| REQ-2 | AC-13 | SHOP-INV-21 | TC-29、TC-30、TC-194 | TASK-6、TASK-8 |
| REQ-2 | AC-90 | SHOP-INV-70 | TC-221、TC-222 | TASK-8、TASK-21 |
| REQ-3 | AC-14 | SHOP-INV-16、SHOP-INV-38、SHOP-INV-51 | E2E-1、E2E-3、TC-31、TC-32、TC-33、TC-34、TC-35、TC-229、TC-230、TC-232、TC-235、TC-236、TC-238 | TASK-7、TASK-8、TASK-15、TASK-16、TASK-22 |
| REQ-3 | AC-15 | SHOP-INV-14、SHOP-INV-15 | TC-35、TC-36、TC-37、TC-38、TC-39、TC-44、TC-201、TC-213、TC-214 | TASK-3、TASK-7、TASK-8 |
| REQ-3 | AC-16 | SHOP-INV-11、SHOP-INV-14 | TC-41、TC-42、TC-43、TC-202 | TASK-3、TASK-7、TASK-8 |
| REQ-3 | AC-60 | SHOP-INV-15、SHOP-INV-14 | TC-40、TC-43 | TASK-3、TASK-7、TASK-8 |
| REQ-3 | AC-64 | SHOP-INV-58 | E2E-3、TC-59 | TASK-4、TASK-10、TASK-16 |
| REQ-3 | AC-76 | SHOP-INV-65 | TC-71 | TASK-7 |
| REQ-3 | AC-86 | SHOP-INV-58 | TC-58、TC-60 | TASK-4、TASK-15 |
| REQ-4 | AC-17 | SHOP-INV-19 | TC-46 | TASK-4、TASK-5、TASK-7 |
| REQ-4 | AC-18 | SHOP-INV-13 | TC-48 | TASK-5 |
| REQ-4 | AC-19 | SHOP-INV-18 | TC-51、TC-52 | TASK-5 |
| REQ-4 | AC-20 | SHOP-INV-13 | TC-49 | TASK-5 |
| REQ-4 | AC-21 | SHOP-INV-17 | TC-53、TC-54 | TASK-4、TASK-7 |
| REQ-4 | AC-22 | SHOP-INV-13 | TC-50 | TASK-5 |
| REQ-4 | AC-23 | SHOP-INV-17 | TC-55、TC-215 | TASK-4、TASK-7 |
| REQ-4 | AC-24 | SHOP-INV-19 | TC-47 | TASK-4、TASK-5 |
| REQ-4 | AC-67 | SHOP-INV-61 | TC-56、TC-57 | TASK-4、TASK-5 |
| REQ-5 | AC-25 | SHOP-INV-20 | TC-61 | TASK-8 |
| REQ-5 | AC-26 | SHOP-INV-20 | TC-62、TC-63 | TASK-8 |
| REQ-5 | AC-27 | SHOP-INV-24 | E2E-4、TC-67 | TASK-8 |
| REQ-5 | AC-28 | SHOP-INV-27 | E2E-1、TC-103、TC-104、TC-112、TC-245、TC-246 | TASK-9、TASK-10、TASK-15 |
| REQ-5 | AC-29 | SHOP-INV-22 | E2E-5、TC-65、TC-66、TC-192 | TASK-8、TASK-20 |
| REQ-5 | AC-30 | SHOP-INV-23、SHOP-INV-54 | TC-68、TC-69、TC-70 | TASK-7、TASK-8 |
| REQ-5 | AC-61 | SHOP-INV-55 | E2E-6、TC-78、TC-79、TC-80、TC-81、TC-82、TC-191、TC-200、TC-246 | TASK-9、TASK-20 |
| REQ-5 | AC-62 | SHOP-INV-56 | TC-63、TC-64、TC-240、TC-241、TC-242 | TASK-8 |
| REQ-5 | AC-63 | SHOP-INV-59 | E2E-1、TC-104、TC-112、TC-113、TC-195 | TASK-10、TASK-15 |
| REQ-5 | AC-79 | SHOP-INV-67 | TC-83、TC-84 | TASK-8 |
| REQ-6 | AC-31 | SHOP-INV-24 | E2E-1、TC-92、TC-111 | TASK-9、TASK-11、TASK-15 |
| REQ-6 | AC-32 | SHOP-INV-24 | TC-93 | TASK-9 |
| REQ-6 | AC-33 | SHOP-INV-25 | TC-95、TC-96、TC-97 | TASK-9、TASK-15 |
| REQ-6 | AC-34 | SHOP-INV-24 | TC-94 | TASK-10 |
| REQ-6 | AC-35 | SHOP-INV-26 | E2E-7、TC-100、TC-101、TC-247 | TASK-10、TASK-15 |
| REQ-6 | AC-36 | SHOP-INV-28 | E2E-11、TC-105、TC-106 | TASK-9、TASK-11 |
| REQ-6 | AC-71 | SHOP-INV-63 | TC-109 | TASK-9 |
| REQ-6 | AC-85 | SHOP-INV-63 | TC-110 | TASK-9 |
| REQ-7 | AC-37 | SHOP-INV-31、SHOP-INV-32 | TC-114 | TASK-11 |
| REQ-7 | AC-38 | SHOP-INV-29、SHOP-INV-30 | E2E-2、TC-85、TC-115 | TASK-11、TASK-16 |
| REQ-7 | AC-39 | SHOP-INV-31、SHOP-INV-32 | E2E-2、TC-117、TC-118、TC-123 | TASK-12、TASK-16 |
| REQ-7 | AC-40 | SHOP-INV-35 | TC-115、TC-116 | TASK-11 |
| REQ-7 | AC-41 | SHOP-INV-31 | TC-119、TC-120 | TASK-11、TASK-16 |
| REQ-7 | AC-42 | SHOP-INV-29 | TC-170、TC-181 | TASK-9、TASK-11、TASK-13、TASK-14、TASK-16、TASK-19 |
| REQ-7 | AC-65 | SHOP-INV-30 | TC-86、TC-136 | TASK-11 |
| REQ-7 | AC-66 | SHOP-INV-32 | TC-117 | TASK-12 |
| REQ-7 | AC-73 | SHOP-INV-28 | E2E-11、TC-106 | TASK-11 |
| REQ-7 | AC-74 | SHOP-INV-33、SHOP-INV-42、SHOP-INV-66 | E2E-2、TC-126、TC-127、TC-147 | TASK-12、TASK-16 |
| REQ-7 | AC-75 | SHOP-INV-66 | E2E-12、TC-128、TC-197 | TASK-13 |
| REQ-7 | AC-77 | SHOP-INV-66 | E2E-12、TC-129、TC-132、TC-196、TC-197 | TASK-13 |
| REQ-7 | AC-78 | SHOP-INV-66 | E2E-12、TC-130 | TASK-13 |
| REQ-7 | AC-81 | SHOP-INV-68 | E2E-2、TC-134、TC-135、TC-147 | TASK-12、TASK-16 |
| REQ-7 | AC-87 | SHOP-INV-66 | TC-131 | TASK-13 |
| REQ-8 | AC-43 | SHOP-INV-36 | E2E-1、TC-107、TC-108 | TASK-9、TASK-15 |
| REQ-9 | AC-44 | SHOP-INV-47、SHOP-INV-54 | TC-172、TC-173、TC-174 | TASK-1、TASK-7 |
| REQ-10 | AC-45 | SHOP-INV-50 | TC-183 | TASK-18 |
| REQ-10 | AC-80 | SHOP-INV-67 | TC-185 | TASK-18 |
| REQ-10 | AC-82 | SHOP-INV-50 | TC-184、TC-268 | TASK-18 |
| REQ-11 | AC-46 | SHOP-INV-5 | TC-9、TC-10 | TASK-2、TASK-6 |
| REQ-11 | AC-47 | SHOP-INV-37、SHOP-INV-38 | E2E-1、TC-73、TC-74、TC-75 | TASK-7、TASK-8、TASK-15 |
| REQ-11 | AC-48 | SHOP-INV-37、SHOP-INV-39 | E2E-1、TC-138、TC-139、TC-140、TC-165、TC-251、TC-254 | TASK-14、TASK-15 |
| REQ-11 | AC-49 | SHOP-INV-40 | TC-142 | TASK-15 |
| REQ-11 | AC-50 | SHOP-INV-44 | E2E-9、TC-153、TC-154、TC-155、TC-211、TC-248、TC-249、TC-250 | TASK-14、TASK-15 |
| REQ-11 | AC-51 | SHOP-INV-45、SHOP-INV-46 | TC-167、TC-168、TC-169、TC-170 | TASK-14、TASK-16 |
| REQ-11 | AC-69 | SHOP-INV-60 | E2E-9、TC-157、TC-255、TC-256、TC-257、TC-258、TC-259 | TASK-15 |
| REQ-11 | AC-70 | SHOP-INV-62 | E2E-9、TC-159、TC-160 | TASK-14、TASK-15 |
| REQ-11 | AC-84 | SHOP-INV-69 | TC-164、TC-199、TC-212 | TASK-15 |
| REQ-11 | AC-88 | SHOP-INV-69 | TC-209、TC-210、TC-253 | TASK-15 |
| REQ-12 | AC-52 | SHOP-INV-48、SHOP-INV-49 | E2E-8、TC-177、TC-178、TC-265、TC-266 | TASK-17 |
| REQ-12 | AC-53 | SHOP-INV-48、SHOP-INV-49 | E2E-8、TC-175、TC-179 | TASK-17 |
| REQ-13 | AC-54 | SHOP-INV-43 | E2E-3、TC-76、TC-77 | TASK-7、TASK-8、TASK-16 |
| REQ-13 | AC-55 | SHOP-INV-33 | TC-122 | TASK-12 |
| REQ-13 | AC-56 | SHOP-INV-41、SHOP-INV-42 | E2E-2、TC-145、TC-147、TC-148、TC-262 | TASK-16 |
| REQ-13 | AC-57 | SHOP-INV-40、SHOP-INV-41 | E2E-3、TC-125、TC-143、TC-146、TC-198 | TASK-16 |
| REQ-13 | AC-58 | SHOP-INV-40、SHOP-INV-41 | TC-144、TC-149、TC-150、TC-152、TC-207、TC-263 | TASK-16 |
| REQ-13 | AC-59 | SHOP-INV-44 | TC-156、TC-260、TC-261 | TASK-16 |
| REQ-13 | AC-68 | SHOP-INV-57 | TC-151 | TASK-16 |
| REQ-13 | AC-72 | SHOP-INV-64 | E2E-10、TC-161 | TASK-16 |
| REQ-13 | AC-83 | SHOP-INV-64 | TC-162 | TASK-16 |

受入条件に結ばれていないケース（出どころで結んだもの）:

| テストケース | 出どころ | 作業 |
|---|---|---|
| TC-11 | 設計の判断: DD-11 | TASK-2 |
| TC-72 | 業務規則: SHOP-INV-65 | TASK-12 |
| TC-87 | 業務規則: SHOP-INV-53 | TASK-8 |
| TC-88 | 業務規則: SHOP-INV-53 | TASK-8 |
| TC-89 | 設計の判断: DD-8 | TASK-8 |
| TC-90 | 設計の判断: DD-8 | TASK-8 |
| TC-91 | 設計の判断: DD-10 | TASK-7、TASK-12 |
| TC-98 | 設計の判断: DD-4 | TASK-9 |
| TC-99 | 設計の判断: DD-4 | TASK-9 |
| TC-102 | 設計の判断: DD-7 | TASK-10 |
| TC-121 | 設計の判断: DD-3 | TASK-11 |
| TC-124 | 業務規則: SHOP-INV-34 | TASK-12 |
| TC-133 | 設計の判断: DD-2 | TASK-13 |
| TC-137 | 設計の判断: DD-3 | TASK-12 |
| TC-141 | 業務規則: SHOP-INV-39 | TASK-15 |
| TC-158 | 業務規則: SHOP-INV-60 | TASK-15 |
| TC-163 | 設計の判断: DD-7 | TASK-16 |
| TC-166 | 設計の判断: DD-7 | TASK-14、TASK-15 |
| TC-171 | 設計の判断: DD-13 | TASK-14 |
| TC-176 | 設計の判断: DD-2 | TASK-1 |
| TC-180 | 設計の判断: DD-6 | TASK-17 |
| TC-182 | 設計の判断: DD-9 | TASK-8、TASK-9、TASK-10、TASK-12、TASK-13、TASK-14、TASK-16、TASK-17、TASK-19 |
| TC-186 | 設計の判断: DD-12 | TASK-19 |
| TC-187 | 設計の判断: DD-12 | TASK-19 |
| TC-188 | 設計の判断: DD-2 | TASK-3、TASK-12、TASK-13 |
| TC-189 | 設計の判断: DD-6 | TASK-1、TASK-4、TASK-5、TASK-8、TASK-15 |
| TC-190 | 設計の判断: DD-10 | TASK-2、TASK-7 |
| TC-203 | 設計の判断: DD-4 | TASK-10 |
| TC-204 | 設計の判断: DD-6 | TASK-1 |
| TC-205 | 業務規則: SHOP-INV-53 | TASK-8 |
| TC-208 | 設計の判断: DD-5 | TASK-19 |
| TC-224 | 設計の判断: DD-6 | TASK-21 |
| TC-229 | 設計の判断: DD-10 | TASK-22 |
| TC-232 | 設計の判断: DD-12 | TASK-22 |
| TC-234 | 設計の判断: DD-10 | TASK-7 |
| TC-235 | 設計の判断: DD-10 | TASK-22 |
| TC-238 | 設計の判断: DD-10 | TASK-22 |
| TC-269 | 設計の判断: DD-5 | TASK-18 |
| TC-270 | 設計の判断: DD-1 | TASK-19 |
| TC-271 | 設計の判断: DD-12 | TASK-19 |
| TC-272 | 設計の判断: DD-12 | TASK-19 |
| TC-273 | 設計の判断: DD-12 | TASK-19 |
| TC-274 | 設計の判断: DD-12 | TASK-19 |
| TC-275 | 設計の判断: DD-12 | TASK-19 |
| TC-276 | 設計の判断: DD-12 | TASK-19 |
| TC-277 | 設計の判断: DD-12 | TASK-19 |
| TC-278 | 設計の判断: DD-12 | TASK-19 |
| TC-279 | 設計の判断: DD-12 | TASK-19 |

### 抜け漏れの検査の結果

作業に分けるときの検査を `check_artifacts.py --check-set 作業に分けるときの検査`（requirements.md、domain-model.md、sizing.md、design.md、acceptance.md、test-cases.md、tasks.md）で流し、項目 3（88件）・4（20件）・5（224件）・22（20件）がすべて通った（2026-12-20、レビューの指摘を直した後）。道に応じた検査も流し、6・19・20 は未判定（検証の記録がまだ無い。実装でケースを通した記録を足すと判定できる）、ほかは通った（13 は、画面の設計が Q-40 で採り直されて通った）。中身:

- すべての受入条件（AC-1〜AC-90。廃止は無い）が、どれかの作業に結ばれている。
- すべての作業に、受入条件がある（出どころだけの作業は無い）。
- 新しく足すケース（TC-1〜TC-224、E2E-1〜E2E-12）は、どれも作業に結ばれている。
- 作業の依存に輪は無い。
- 欠けとして返すもの: 無い。

## レビューの指摘の反映（2026-12-20）

Fable のレビュー（[review-brief-5.md](review-brief-5.md) の結果。判定は「直してから進める」、高は無し、中9件）の指摘 TK-1〜TK-16 を直した。

- 結びつきと依存（TK-1〜TK-3）: 期待結果が揃わない作業に結んだケースを、揃う作業へ移すか、作業ごとの部分に分けた（終わりの条件に書いた）。受入条件の判定の時点を冒頭に書き、追跡表の作業の欄にケースを持つ作業を並べた。TASK-12 に TASK-10、TASK-14 に TASK-11、TASK-15・TASK-16 に TASK-10 の依存を足した。
- 突き合わせの試験（TK-4）: 相手の文書を、規則・表・画面を足す作業の中で一緒に足すことにした（冒頭の箇条）。TASK-18 は残りの文書に絞った。
- 設定と定期の処理（TK-5）: 設定は使う作業で検査と試験を一緒に足す（TASK-1 は S-1・S-2・S-14 だけ）。J-3 を TASK-10、J-5 を TASK-9 に書いた。
- カナリアとログ（TK-6）: 枠を TASK-8（ログ）と TASK-9（カナリア）で作り、以降の作業が自分の流れを足す。TASK-19 は全部を通す確かめにした。
- 抜けていた成果物（TK-7）: `docs/ui/use-cases.md`、`test/browser/` の表、`docs/components.md`、`AGENTS.md` の例外、`skills/minimal-web-kit-privacy`、Core の G-5・G-16、Stripe のテスト環境での人の確かめ、形式モデルの移し先を、当たる作業に足した。
- 規模と並べ方（TK-8・TK-9）: TASK-8 から始め直しと補償を TASK-20 に分けた。並べてよいのは TASK-18 と TASK-19 の組だけにし、並べない理由を作業ごとに書いた。SCR-5 を SCR-4 に直した。承認境界の列を足した。
- 設計と規則（TK-10〜TK-12、TK-14）: design.md の DD-7（放棄の行にも注文の状態の条件、待ちに戻すときに `next_at` を今に）、DD-9 の L-10 の説明、DD-3（注文の経路のどれでも 404、役割の確かめが先）を直し、TC-212 を足し、TC-118 に経路を足した。
- 数（TK-13）: README、design.md、screens.md の受入条件の数を直した。
- 画面の設計（TK-15・TK-16）: 採った後に直した所を書き、承認の状態を「採り直し待ち」にして、人に聞いた（Q-40）。「決定待ちの所」に、実装で確かめる残りを書いた。

実装の後は、作業ごとに変更の事実（コミットの範囲）を下の節に足す。

## 実装で直した作業の一覧（2026-12-20）

- TC-5・TC-6・TC-9 は期待結果にカートの操作を含むが、カートを作る TASK-6 に結んでいなかった。TASK-2 に入る時に見つけ、TASK-6 にも結び、部分を終わりの条件に書いた（AC-2・AC-46 も TASK-6 に足した）。
- TC-190 の期待結果のうち、CSP の試験にカートの応答だけの例外を足した版は、CSP の例外を足す TASK-7 の仕事だった。TASK-2 の実装で気づき、TASK-7 にも結び、部分を終わりの条件に書いた。
- TASK-3 の「R-5 の照らし合わせの型」は、TASK-3 に結んだケースが使わない（照らし合わせの TC-43 は TASK-7）。使わない型を先に作らず、TASK-7 で TC-43 と一緒に作ることにした（TASK-3 の実装で決めた）。
- 業務の判断のファイルの依存の検査（TC-188、`TestShop_JudgmentFilesArePure`）は、今は `calc.go` だけを見る。`order.go`（R-2・R-3）と `address.go`（R-4）を作る作業で、検査の一覧に足す（TC-188 を TASK-12・TASK-13 にも結び、終わりの条件に書いた）。
- AC-44 の残り（在庫品の発送の目安 S-6 の起動の検査、TC-174）を持つ TASK-7 の「対応する受入条件」に AC-44 が無かった。TASK-1 を終えた時の検査（道に応じた検査の 19）で見つけ、足した。
- TC-53・TC-55（項目の送料区分）を TASK-7 だけに結んでいたが、区分を選ぶ欄と区分の削除は TASK-4 で作る。TASK-4 の実装で気づき、TASK-4 にも結び、部分を終わりの条件に書いた。あわせて、無い区分を送る要求のケースが無かったので TC-215 を足した。TC-56・TC-57 の期待結果の送料の表の部分は、送料の表を作る TASK-5 で確かめる（TC-56・TC-57 を TASK-5 にも結び、部分を TASK-5 の終わりの条件に書いた）。
- AC-64・AC-86 のケースのうち TC-59・E2E-3・TC-60 は TASK-10・TASK-15・TASK-16 が持つのに、それらの作業の「対応する受入条件」に AC-64・AC-86 が無かった。TASK-4 を終えた時の検査（道に応じた検査の 19）で見つけ、足した。
- TC-18・TC-23・TC-26・TC-29・TC-30 の期待結果はカートの部分を含むが、TASK-6 に結んでいなかった（追跡表は TASK-6 を挙げていた）。逆に TC-194 は TASK-6 だけに結び、`POST /cart/checkout` の部分を持つ TASK-8 に結んでいなかった。TASK-6 の実装で気づき、TASK-6 と TASK-8 に結び、部分を TASK-6 の終わりの条件に書いた。
- AC-5（E2E-1 は TASK-15）・AC-7（TC-16 は TASK-7）・AC-11（TC-24 は TASK-8）のケースを持つ作業の「対応する受入条件」に、それらの受入条件が無かった（追跡表は挙げていた）。TASK-6 を終えた時の検査（道に応じた検査の 19）で見つけ、足した。
- TC-189 を TASK-1 だけに結んでいたが、期待結果の TC-49・TC-54・TC-58・TC-88・TC-95・TC-142 は後の作業で書く。TASK-1 の実装で気づいたので、TC-189 を TASK-4・TASK-5・TASK-8・TASK-15 にも結び、作業ごとの部分を終わりの条件に書いた（冒頭の「1つのケースを2つ以上の作業に結んだもの」の決まりどおり）。

- TC-33 の期待結果「都道府県の欄が出ず」は、SCR-3（都道府県の選択をいつも出す）と食い違っていた。TASK-7 の実装で SCR-3 に合わせ、TC-33 を直した。カートの画面で確かめる文（選んだものが計算し直した後も残る、無料のラインの案内、受け取り方が1つのとき、設定の形の誤り）のケースが無かったので、TC-225〜TC-228 を足して TASK-7 に結んだ。

- AC-14・AC-15・AC-30・AC-47・AC-54 のケースのうち E2E-1・E2E-3・TC-32・TC-35・TC-69・TC-73・TC-74・TC-76・TC-77 は TASK-8・TASK-15・TASK-16 が持つのに、それらの作業の「対応する受入条件」にその受入条件が無かった。TASK-7 を終えた時の検査（道に応じた検査の 19）で見つけ、足した。

- TASK-7 の後の Fable のレビュー（[review-brief-6.md](review-brief-6.md)）の指摘 CR-1〜CR-16 を TASK-7 の直しとして入れ、確かめるケースのうち、ほかのケースに無いもの（TC-233・TC-234）を足して TASK-7 に結んだ。TC-233 は AC-6 のケースなので、TASK-7 の「対応する受入条件」に AC-6 を足した。TC-225 の期待結果は、同意を URL で運ばない形（Q-45 の案A）に直した。
- 依頼者の決定 Q-45（欄を変えたら送料と合計を計算し直す。htmx）で TASK-22 を足した（2026-12-21）。カートのコードを直すので TASK-8 より前に入れ、TASK-8 の依存に足した。

## 変更の事実

| 作業 | コミットの範囲 | 中身 | 検証 |
|---|---|---|---|
| TASK-1 | `3f0bf93` | `features/shop`（`shop.go`・`config.go`・`store.go`・`migration.sql`）、`features/feature.go` の `CatalogExtension`・`CatalogHost`・`CatalogExtensionFeature`、`internal/app/routes.go` の配り、`features/catalog` の `AddCatalogExtension`、`cmd/kit` の `add-shop`・`remove-shop`（物販が有効な間は `remove-catalog` を拒む）、`Makefile`、`test/shop_test.go`、`cmd/kit/main_test.go`、`docs/domain/shop.md`、`docs/data-inventory.md` の16節、`README.md`、トップのカード | [verification.md](verification.md) の TASK-1 |
| TASK-2 | `d7048b9` | `features/feature.go` の `CatalogExtension`（欄の組・検査・保存・表示・MCP の読み取りの欄）、`features/catalog`（作成・編集の画面の欄の組、同じトランザクションでの保存、一覧・詳細の表示、MCP の `catalog_list`・`catalog_get` の欄）、`features/shop/catalogext.go`・`views/`・`store.go`、`style.css` の `price`、`docs/components.md`、`docs/domain/shop.md`（SHOP-INV-2〜4）・`catalog.md`（CATALOG-INV-4）、`test/shop_catalog_test.go` | [verification.md](verification.md) の TASK-2 |
| TASK-3 | `bdab186` | `features/shop/calc.go`（CALC-1〜CALC-4。`LineSubtotal`・`ItemsTotal`・`Shipping`・`Total`）、`features/shop/calc_test.go`（F-2 の期待値の表と、手順3aで足した入力）、`test/shop_test.go` の依存の検査（TC-188）、`docs/domain/shop.md`（SHOP-INV-13〜16・52）、Q-43 | [verification.md](verification.md) の TASK-3 |
| TASK-4 | `2372c4c`・`75f617d` | `features/shop/admin.go`（経路の登録）・`shipping.go`（受け取り方と送料区分の画面と検査）・`store.go`（受け取り方と区分の読み書き、項目の区分の保存）・`views/admin_*.html`（SCR-11〜SCR-15・SCR-20）・`migration.sql`（既定の区分「通常」）・`catalogext.go`（送料区分の選択）、`features/feature.go` の `ParseItem` に `ctx`、`test/shop_shipping_test.go`、`test/admin_ui_test.go` と `test/browser/` の見本、`docs/domain/shop.md`（SHOP-INV-17・19・58・61）、TC-215 | [verification.md](verification.md) の TASK-4 |
| TASK-5 | `fcad333` | `features/shop/zones.go`（地域・見本・送料の表の画面と検査、不足の案内）・`prefectures.go`（47都道府県、地方、見本の全国一律と11地域）・`store.go`（地域・県の割り当て・見本・送料の表の読み書き）・`admin.go`（経路）・`shipping.go`（一覧の不足の案内・送料の表のリンク・地域の節、作成の後の完了の文）・`views/admin_zones.html`・`admin_zone.html`・`admin_zone_preset.html`・`admin_rates.html`、`features/shop/store_test.go`、`test/shop_zones_test.go`、`test/admin_ui_test.go` と `test/browser/` の見本、`docs/domain/shop.md`（SHOP-INV-13・18・61、用語） | [verification.md](verification.md) の TASK-5 |
| TASK-6 | `51d8f76` | `features/shop/cart.go`（カートの経路の処理、出どころと CSRF、上限と形の検査、画面の値）・`cart_store.go`（カートの読み書き。所有者で絞る）・`shop.go`（独立経路の登録、セッションの受け取り、レイアウト、ヘッダーのリンク）・`config.go`（`AUTH_ORIGIN`）・`views/cart.html`・`cart_add.html`・`cart_message.html`、Core の `internal/web`（`PublicNavigation`・`Handler` の `HeaderLinks`、`public-shell` の `public-header-extra`、`style.css` の `public-header-extra`・`qty-select`・`nowrap`・`--table-qty-min`）、`features/feature.go` の `HeaderLinkFeature`・`HeaderLinkConsumer`、`internal/app/routes.go` の配り、`features/site` の `SetHeaderLinks`、`test/shop_cart_test.go`、`test/browser/` の写し、`docs/components.md`、`docs/domain/shop.md`（SHOP-INV-3・6・7・8・10・11・12・21） | [verification.md](verification.md) の TASK-6 |
| TASK-21 | `f8f5f6f` | `features/shop/migration.sql`（`max_quantity`、数量の CHECK を1〜10）・`catalogext.go`（上限の欄・検査・既定の3・詳細の選択肢・MCP の `max_quantity`）・`store.go`（上限の読み書き）・`cart_store.go`・`cart.go`（項目ごとの上限で入れる・変える、上限より多い行の案内、文の数）・`views/item_detail.html`・`cart_add.html`・`cart.html`、`test/shop_limit_test.go`、`test/shop_test.go`（拒む例を11に）、`test/browser/shots_test.go`（上限を下げた行と上限2の詳細の写し）、`docs/domain/shop.md`・`docs/data-inventory.md`、上流の文書（Q-44、AC-89・AC-90、SHOP-INV-70、TERM-26、TC-216〜TC-224、TASK-21） | [verification.md](verification.md) の TASK-21 |
| TASK-7 | `a937d6f` | `features/shop/cart_total.go`（受け取り方・都道府県・送料と合計・ご注文の条件・同意の欄の値）・`cart.go`（選んだものを URL で運ぶ、行の発送の目安、カートの画面だけの CSP の例外）・`cart_store.go`（行の送料区分）・`config.go`（S-4・S-6・S-9・S-10・S-13 と送り元の設定）・`catalogext.go`・`views/cart.html`・`item_detail.html`、`internal/web/middleware.go` の `AllowFormAction`、`test/shop_cart_total_test.go`、`test/shop_test.go` ほかの試験の設定、`test/browser/shots_test.go`（受け取り方を選んだカートの写し）、`AGENTS.md`（form-action の例外）、README（設定の表）、`cmd/kit`、`docs/domain/shop.md`、上流の文書（TC-33 を直し、TC-225〜TC-228 を足した） | [verification.md](verification.md) の TASK-7 |
| TASK-7 の直し（レビュー） | `29d27aa`（コードと試験。文書は TASK-22 の文書と同じコミット） | レビューの指摘 CR-1〜CR-6・CR-9〜CR-12・CR-14・CR-16 の直し（`cart_total.go`・`cart.go`・`cart_store.go`・`config.go`・`views/cart.html`、Core の `form.Field` の `DescribedBy`）、`test/shop_cart_review_test.go` | [verification.md](verification.md) の「TASK-7 のレビューの指摘の反映」 |
| TASK-22 | `cc9f406`・`355531e` | `features/shop/views/cart.html`・`cart.go`、`internal/web/middleware.go`（`AllowScripts` と `AllowFormAction` を重ねる）・`components_test.go`、`test/shop_cart_htmx_test.go`、`test/browser/cart_htmx_test.go`、`test/template_test.go`（`htmxScreens`）、`test/shop_cart_total_test.go`（JS なしの試験を htmx の1本を許す形に）、`AGENTS.md`、`skills/minimal-web-kit-implementation/SKILL.md`、上流の文書（Q-45、T-26・T-27、G-17、SCR-3、TC-229〜TC-234） | [verification.md](verification.md) の TASK-22 |
| TASK-22 の直し（再レビュー） | `466e0f6`・`a264221` | 再レビューの RR-3・RR-6・RR-7 の直し（`cart.go`・`config.go`・`shop.go`・`views/cart.html`）、Q-46 の案A（`cart.go`・`cart_total.go`・`views/cart.html` の差し替えの印と同意の欄の版）、`test/shop_cart_htmx_test.go`・`test/shop_cart_review_test.go`・`test/browser/cart_htmx_test.go`（遅らせる・失敗させる形）、`docs/ui-guidelines.md`（3節と6.3）、上流の文書（Q-46、T-28、G-17、SCR-3、TC-230・TC-232・TC-234〜TC-238） | [verification.md](verification.md) の「再レビュー（review-brief-7）の結果と扱い」 |
| TASK-22 の直し（再々レビュー） | `1c8202a` | 再々レビューの R3-1〜R3-4 の直し（Q-48 の案A。この一巡の変更要求は3回目）。`cart.go`（`sameLineSet`。送られた行の集まりがカートと違う htmx の送信は `HX-Redirect`）、`test/shop_cart_htmx_test.go`（TC-239）、`test/browser/cart_htmx_test.go`（失敗の応答の数を待つ、出荷の知らせ on の手順）、上流の文書（SHOP-INV-56、T-29、G-17、SCR-3、TASK-8 の終わりの条件、TC-239〜TC-242） | [verification.md](verification.md) の「再々レビュー（review-brief-8）の結果と扱い」 |
| TASK-8 | `e2703f2`・`c3413bb` | `features/shop/checkout.go`（受け口、照らし合わせ、「失敗」の一覧、注文番号の作り直し、作成の要求の中身、応答の確かめ、補償、L-1・L-2）・`stripe.go`（作成と終了。標準の `net/http`、版の見出し、冪等キー、相手の失敗の種類）・`order_store.go`（決済待ちの注文の保存。保存の時にカートを照らす）・`ordernum.go`・`logging.go`・`config.go`（S-3 `SHOP_STRIPE_LINK`、S-5 `SHOP_ORDER_PREFIX`）・`cart_total.go`（計算した値と表示した時の値）・`cart.go`（`renderCart`、R4-2・R4-3）・`shop.go`（経路、排他、試験の差し替え `TestHooks`）・`views/cart.html`（表示した時の値の隠した欄、「失敗」の一覧）、Core の `choices` の最初の選択肢の `id`（`components.html`・`components_test.go`・`docs/components.md`）、`test/main_test.go`・`test/shop_checkout_test.go`・`test/shop_test.go`、`test/browser/main_test.go`・`checkout_test.go`・`browser_test.go`・`cart_htmx_test.go`、README（設定の表）、`docs/domain/shop.md`（SHOP-INV-10・11・20・21・22・24・38・53・55・56・67・70）、Q-50 の回答、TC-205 の期待値 | [verification.md](verification.md) の TASK-8 |
| TASK-8 の直し（review-brief-10） | `f8164fd` | R5-4・R5-5 の (b) の直し。`checkout.go`（所有者ごとの排他 `lockCheckout`、乱数の失敗の種類）・`shop.go`・`logging.go`（種類 `internal`）、`test/shop_checkout_test.go`（二度押し、別の人を待たせない、乱数の失敗）、`docs/domain/shop.md`（SHOP-INV-55 の所在）、上流の文書（PS-45・PS-46、DD-8、TASK-20 の終わりの条件、Q-51・Q-52） | [verification.md](verification.md) の「TASK-8 のレビュー（review-brief-10）の結果と扱い」 |
| TASK-8 の直し（Q-51・Q-52） | `9013e8a` | R5-1・R5-2 の直し。`checkout.go`（`stripeMinimumYen`・`checkoutBelowMinimum`、`submitText` の上限と置き換え）、`test/shop_checkout_test.go`（TC-243・TC-244）、`docs/domain/shop.md`（SHOP-INV-71・72）、上流の文書（SHOP-INV-71・72、DD-5 の `below_minimum`、DD-8、DD-13、SCR-3、TC-243・TC-244、Q-51・Q-52 の回答） | [verification.md](verification.md) の「TASK-8 のレビュー（review-brief-10）の結果と扱い」 |
| TASK-20 | `ca800ed` | `features/shop/checkout.go`（`restart`: 前の決済の画面を終わらせる、状態を読む、支払い済み・開いている・期限切れの分け方。`lockCheckout` の待ちの上限）・`stripe.go`（`readSession`、要求の送り方を `send` にまとめた）・`order_store.go`（`PendingOrder`・`DeletePendingOrder`。`HasPendingOrder` を消した）・`logging.go`（種類 `already_complete`）・`cart.go`・`views/cart.html`（「お支払いの確認中」の応答で「決済へ進む」を出さない）・`shop.go`（`TestHooks.LockWait`）、`test/shop_restart_test.go`（新規）・`test/shop_checkout_test.go`（偽の Stripe の状態・終了・読み取り。TASK-8 の保守的な2つの試験を TC-78・TC-81 に置き換えた）・`test/browser/checkout_test.go`（E2E-6）、`docs/domain/shop.md`（SHOP-INV-55）、`design.md`（DD-5・DD-8） | [verification.md](verification.md) の TASK-20 |
| TASK-20 の直し（review-brief-12） | `32db792` | R7-1・R7-2・R7-5 の直し。`checkout.go`（終了の応答の識別子と状態を確かめる、読んだ応答の識別子を確かめる、全体の期限 `checkoutDeadline`）・`shop.go`（`TestHooks.CheckoutDeadline`）、`test/shop_checkout_test.go`（偽の Stripe の応答の本文を差し替える口）・`test/shop_restart_test.go`（R7-1・R7-2 の試験）、`design.md`（DD-8 の手順1・2） | [verification.md](verification.md) の「TASK-20 のレビュー（review-brief-12）の結果と扱い」 |
| TASK-20 の直し（review-brief-13・Q-55） | `ceab2ee`・`ca52ef2` | R8-2・R8-3 の直しと E2E-6 の数え方。`checkout.go`（期限切れの記録の種類）、`test/shop_restart_test.go`、`test/browser/checkout_test.go`、`acceptance.md`（E2E-6） | [verification.md](verification.md) の「TASK-20 の直しの再レビュー（review-brief-13）の結果と扱い」と「E2E-6 の数え方（Q-55）」 |
| TASK-9 | `76923bd` | `features/shop/webhook.go`（受け口、署名、反映の手順）・`order.go`（要確認の判断、都道府県の読み取り）・`stripe.go`（`readPayment`）・`order_store.go`（`MarkPaid`・`PurgeStripeEvents`、`DeletePendingOrder` が注文の残りを返す）・`checkout.go`（R7-3）・`shop.go`（経路、`Purge`）・`logging.go`、Core の `internal/web` の `HandleLimited`、`internal/notify`（2つの種類）、`test/shop_webhook_test.go`・`features/shop/order_test.go`・`internal/web/maxbytes_test.go`・`test/deploy_routes_test.go`、`docs/domain/shop.md`（SHOP-INV-24・25・27〜29・36・63）・`notify.md`、`docs/deploy.md`、`README.md`、上流の文書（PS-47、DD-4、DD-9 の L-16、Q-56） | [verification.md](verification.md) の「TASK-9 Stripe の通知の受け口と支払い済みへの反映」 |
| TASK-9 の直し（review-brief-14・Q-57） | `446d9ae` | `order_store.go`（`takeOrderedFromCart`）、`checkout.go`（「お支払いの確認中」の文）、`test/shop_webhook_test.go`・`test/shop_restart_test.go`、`docs/domain/shop.md`（SHOP-INV-27）、`docs/data-inventory.md`、上流の文書（SHOP-INV-27、AC-28、EV-1、TC-103・TC-245・TC-246、DD-4・DD-6・DD-7・DD-8、SCR-3、Q-57・Q-58） | [verification.md](verification.md) の「支払いの反映でカートから減らす範囲の直し（Q-57。2026-12-21）」 |
| TASK-10 | `ea6980c` | `features/shop/thanks.go`・`views/thanks.html`（完了の案内）・`sweep.go`（J-2・J-3・J-5 の片づけ）・`webhook.go`（期限切れの通知、反映の共通化）・`order_store.go`（`ExpirePending`・`OverduePending`・`PostponePending`・`UnlinkOwners`・`OwnOrder`）・`migration.sql`（索引）・`logging.go`・`config.go`・`shop.go`・`cart.go`、`test/shop_thanks_test.go`（新規）・`test/shop_checkout_test.go`・`test/shop_webhook_test.go`・`test/browser/`、`docs/domain/shop.md`（SHOP-INV-24〜27・58・59・63）、`README.md`、上流の文書（DD-3・DD-6・DD-7・DD-9、SCR-4、Q-58〜Q-60）。テストケース表にまだ無い試験は検証の記録に挙げた | [verification.md](verification.md) の「TASK-10 完了の案内、期限切れの注文、所有者との結びつきを外す」 |
| TASK-10 の直し（review-brief-16） | `3f658f4` | R11-1 の直し。`sweep.go`（`sharedFailure`）、`test/shop_thanks_test.go`、`docs/domain/shop.md`、DD-7、Q-61・Q-62。テストケース表にまだ無い: `TestShopSweep_StopsWhenUnreachable` | [verification.md](verification.md) の「TASK-10 のレビュー（review-brief-16）の結果と扱い」 |
| TASK-10 の直し（Q-61・Q-62） | `5ea3be7` | `sweep.go`（`missingKeepSeconds`・`sessionMissing`）・`order_store.go`（`overdueOrder`）・`webhook.go`・`logging.go`（`via=missing`）・`views/thanks.html`、`test/shop_thanks_test.go`・`test/shop_checkout_test.go`、`docs/domain/shop.md`（SHOP-INV-26）、上流の文書（SHOP-INV-26、DD-7・DD-9、SCR-4、TC-247、Q-61・Q-62） | [verification.md](verification.md) の「Stripe に無い注文を消すことと、確認中の文の直し」 |
| TASK-11 | `9efe6c7` | `features/shop/orders.go`（一覧・詳細・役割の包み）・`order_read.go`（読み取り）・`recipient.go`（届け先を Stripe から読む）・`views/admin_orders.html`・`views/admin_order.html`（新規）、`order.go`（`reviewText`）・`checkout.go`（在庫品の目安の写し）・`admin.go`・`config.go`（`SHOP_ORDER_ROLES`）・`logging.go`・`shop.go`、`style.css`（`table-stack`）、`test/shop_orders_test.go`（新規）・`test/shop_webhook_test.go`・`test/admin_ui_test.go`・`test/browser/`、`docs/domain/shop.md`（SHOP-INV-28〜31・35）、`docs/components.md`・`README.md`・`docs/data-inventory.md`、上流の文書（SCR-7・SCR-8、DD-5・DD-9、TC-116、Q-64）。テストケース表にまだ無い試験は検証の記録に挙げた | [verification.md](verification.md) の「TASK-11 注文の一覧と詳細（届け先の読み取り）」 |
| TASK-11 の直し（Q-64） | `2ad79d7` | `order.go`（`reviewText`）、`test/shop_orders_test.go`、上流の文書（SCR-7・SCR-8、Q-64） | [verification.md](verification.md) の「要確認の文の直し」 |
| TASK-11 の直し（review-brief-18） | `61d863d` | R13-2・R13-3 の直し。`recipient.go`（`joinAddress`）・`views/admin_order.html`・`style.css`・`docs/components.md`、`test/shop_orders_test.go`。テストケース表にまだ無い: `TestShopOrders_AddressIsJoinedAsWritten` | [verification.md](verification.md) の「TASK-11 のレビュー（review-brief-18）の結果と扱い」 |
| TASK-12 | `b0caf7b` | `features/shop/order_edit.go`・`views/admin_order_edit.html`（新規。編集の画面、保存、要確認を外す）、`order.go`（遷移の可否、運送会社の一覧、送り状番号の読み方）・`order_store.go`（`SaveOrder`・`ClearReview`、完了の案内の状態）・`order_read.go`・`orders.go`（操作の役割の包み）・`admin.go`・`shop.go`・`thanks.go`、`views/admin_order.html`・`views/thanks.html`、`test/shop_order_edit_test.go`（新規）・`test/admin_ui_test.go`・`test/browser/`、`docs/domain/shop.md`（SHOP-INV-31〜34・65・66・68）・`README.md`・`docs/data-inventory.md`、上流の文書（SCR-4・SCR-8・SCR-9、Q-65）。テストケース表にまだ無い: `TestShopOrderEdit_AtTheSameTime`・`TestShopOrderEdit_FieldsWithoutShipping`・`TestShopOrderEdit_HandOver`・`TestShopOrderEdit_NothingChanged`・`TestShopOrderEdit_Roles`・`TestShopThanks_AfterTheOrderMoved` | [verification.md](verification.md) の「TASK-12 注文の編集と状態の遷移」 |
| TASK-12 の直し（review-brief-19） | `b4e24e6` | R14-2（横棒だけ）・R14-3・R14-4・R14-5 の直し。`order.go`（`parseTracking`）・`order_edit.go`、`internal/web/form/text.go`・`internal/web/views/components.html`（`choices` の `Autofocus`）、`test/shop_order_edit_test.go`・`test/browser/checkout_test.go`、`docs/components.md`・`docs/domain/shop.md`、上流の文書（DD-9 の L-7、DD-10 の G-4、Q-66）。テストケース表にまだ無い: `TestShopOrderEdit_FocusesTheFirstError` | [verification.md](verification.md) の「TASK-12 のレビュー（review-brief-19）の結果と扱い」 |
| TASK-12 の直し（Q-66・Q-67） | `c3774f4`、リンクの文は `6de3300` | 返金の注意を状態の説明へ移し、詳細に Stripe の支払いを開くリンクを足した。`order_edit.go`・`orders.go`（`paymentURL`）・`order_read.go`、`views/admin_order.html`・`views/admin_order_edit.html`、`test/shop_order_edit_test.go`、上流の文書（SCR-8・SCR-9、`shop-refund-plan.md`）。テストケース表にまだ無い: `TestShopOrderEdit_RefundNoteIsNextToTheChoice`・`TestShopOrders_StripeLink` | [verification.md](verification.md) の「返金の注意とリンク」 |
| TASK-13 | `6de3300` | `features/shop/address.go`（新規。`sameAddressee`）、`order.go`（`needsCompare`）・`order_store.go`（`SharedOrders`・`SaveOrder` の読み直し）・`order_edit.go`（`compareShared`）・`recipient.go`（`readAddressee`）・`logging.go`・`shop.go`（試験の止める点）、`test/shop_order_shared_test.go`・`features/shop/address_test.go`（新規）・`test/shop_checkout_test.go`・`test/shop_webhook_test.go`・`test/shop_test.go`・`test/browser/`、`docs/domain/shop.md`（SHOP-INV-66）・`README.md`、上流の文書（DD-2・DD-5・DD-6、Q-68）。テストケース表にまだ無い: `TestShopOrderShared_NotYetShipped`・`TestShopOrderShared_ParcelsChangedBeforeSaving` | [verification.md](verification.md) の「TASK-13 同じ送り状番号の照らし合わせ」 |
| TASK-13 の直し（review-brief-20） | `a882f42` | R15-1・R15-2・R15-5・R15-7 と、R15-8・R15-9 の一部の直し。`order.go`（`trackingKey`・`carrierKey`）・`order_store.go`・`order_edit.go`・`shop.go`（`CompareDeadline`）・`views/admin_order.html`、`test/shop_order_shared_test.go`・`test/shop_order_edit_test.go`・`test/browser/browser_test.go`（待ち合わせ）、`docs/domain/shop.md`、上流の文書（DD-6・DD-9 の L-8、SCR-8、TC-197、`shop-refund-plan.md`）。テストケース表にまだ無い: `TestShopOrderShared_Deadline` | [verification.md](verification.md) の「TASK-13 のレビュー（review-brief-20）の結果と扱い」 |
| TASK-13 の直し（Q-69） | `3c2c365` | R15-4・R15-6 の直しと、R15-3 の受け入れの記載。`address.go`（`plainText`）・`recipient.go`（`neverReadable`）・`order_edit.go`、`address_test.go`・`test/shop_order_shared_test.go`、上流の文書（AC-78、DD-2・DD-5・DD-6、SCR-9、TC-130・TC-133） | [verification.md](verification.md) の「Q-69 の反映」 |
| TASK-14 | `028e033` | `features/shop/mail.go`・`mail_message.go`・`mail_store.go`・`mail_run.go`（新規）、`config.go`（S-11・S-12）・`shop.go`・`admin.go`・`orders.go`・`order_edit.go`・`order_read.go`・`recipient.go`・`logging.go`・`checkout.go`（引渡時期の文を注文の行から作る）・`views/admin_order.html`、`cmd/kit/main.go`、`test/shop_mail_test.go`（新規）・`test/shop_webhook_test.go`・`test/shop_test.go`・`test/admin_ui_test.go`・`test/browser/`、`docs/domain/shop.md`・`docs/data-inventory.md`・`README.md`、上流の文書（DD-2・DD-8・DD-9、PS-30、Q-70・Q-71）。テストケース表にまだ無い: `TestShopMail_RetryAfterIsBounded`・`TestShopMail_StopsAtASharedFailure`・`TestShopMail_ClaimLastsFiveMinutes`・`TestShopMail_ListedButAlreadyClaimed`・`TestShopMail_LegacyAddress`・`TestShopMail_BackgroundLoop`・`TestShopMail_LoopReportsStoreFailure` | [verification.md](verification.md) の「TASK-14 メールの送信の基盤と承諾等の通知の文面」 |
| TASK-14 の追加（Q-70・Q-71） | `8102861` | Cloudflare が受け付けた応答の中で不達を示したら失敗にする。`features/shop/mail.go`（`undelivered`）、`test/shop_mail_test.go`、`docs/domain/shop.md`、上流の文書（CL-7、DD-8、TC-248、Q-70・Q-71） | [verification.md](verification.md) の「不達を失敗にする（Q-71）」 |
| TASK-14 の直し（review-brief-22、Q-72） | `8b4b1c7`、`90630e9` | R17-1〜R17-5 の直しと、R17-6・R17-7 の記載。`features/shop/` の `mail.go`（`shared`・`untilReset`）・`mail_run.go`（`acceptanceWarnings`）・`mail_store.go`（`mailState`）・`mail_message.go`・`logging.go`、`test/shop_mail_test.go`・`test/browser/shots_test.go`、`docs/domain/shop.md`、上流の文書（CL-7、DD-7〜DD-9・DD-13、SCR-8、TC-153・TC-154・TC-249〜TC-251、Q-72）。テストケース表にまだ無い: `TestShopMail_RateLimitReset` | [verification.md](verification.md) の「TASK-14 のレビュー（review-brief-22）の結果と扱い」「Q-72 の反映（2026-12-22）」 |
| TASK-15 | `1c3b8ab` | `features/shop/` の `order_store.go`（`MarkPaid`・`SaveOrder`・`OwnOrder`）・`mail_store.go`（`addAcceptance`・`requeueAcceptance`・`HurryMails`）・`mail_run.go`・`mail_message.go`（`acceptanceTemplate`）・`webhook.go`・`order_edit.go`・`orders.go`・`thanks.go`・`logging.go`・`views/admin_order.html`、`test/shop_acceptance_test.go`（新規）・`test/shop_mail_test.go`・`test/browser/`、`docs/domain/shop.md`、上流の文書（DD-7・DD-9、SCR-4・SCR-8、TC-252〜TC-254、Q-73〜Q-75） | [verification.md](verification.md) の「TASK-15 承諾等の通知の規則」 |
| TASK-15 の追加（Q-75） | `f77eac4` | 送れなかった注文の案内の3点。`features/shop/` の `orders.go`・`order_read.go`・`mail_message.go`（`deliveryLines`）・`views/admin_order.html`、`test/shop_acceptance_test.go`・`test/browser/checkout_test.go`、`docs/domain/shop.md`、上流の文書（DD-13、SCR-7・SCR-8、SHOP-INV-60、TC-255・TC-256） | [verification.md](verification.md) の「Q-75 の反映」 |
| TASK-15 の直し（review-brief-24、Q-76） | `1d2137a` | R19-1〜R19-4・R19-6 の直し（R19-5 は記載だけ）。`features/shop/` の `mail_store.go`（`HurryMails`・`StopMails`）・`mail_run.go`・`mail_message.go`（`templateRows`・`templateDelivered`）・`orders.go`・`order_read.go`・`logging.go`・`views/admin_order.html`、`test/shop_acceptance_test.go`・`test/browser/checkout_test.go`、`docs/domain/shop.md`・`README.md`、上流の文書（TR-15、SHOP-INV-44、DD-7・DD-9・DD-13、SCR-8、TC-252・TC-257・TC-258） | [verification.md](verification.md) の「Q-76 の反映」 |
| TASK-15 の追加（review-brief-25、Q-77） | `7d53caf` | R20-1 の直しと R20-2 の記載。`features/shop/` の `mail_message.go`（`acceptanceTemplate`）・`orders.go`・`views/admin_order.html`、`test/shop_acceptance_test.go`、`README.md`、上流の文書（DD-7、SCR-8、TC-259） | [verification.md](verification.md) の「完了前の監査（TASK-15。2026-12-23）」 |
| TASK-16 | `af58963` | `features/shop/` の `resend.go`・`mail_view.go`・`views/admin_order_resend.html`（新規）、`mail_store.go`（`addShipment`・`cancelShipment`・`ResendShipment`）・`mail_message.go`（`shipmentMessage`）・`mail_run.go`・`order_store.go`（`SaveOrder`）・`order_edit.go`・`order_read.go`・`orders.go`・`admin.go`・`shop.go`・`logging.go`・`views/admin_order.html`・`views/admin_order_edit.html`、`test/shop_shipment_test.go`（新規）・`test/shop_webhook_test.go`・`test/shop_acceptance_test.go`・`test/shop_mail_test.go`・`test/shop_order_edit_test.go`・`test/admin_ui_test.go`・`test/browser/`、`docs/domain/shop.md`・`README.md`、上流の文書（DD-5・DD-9・DD-13、SCR-8・SCR-9、TC-260〜TC-262、Q-78） | [verification.md](verification.md) の「TASK-16 出荷の知らせ」 |
| TASK-16 の直し（review-brief-26、Q-79） | `0bbbe39` | R21-1・R21-3〜R21-5 の直し（R21-2 は DD-7 に記載、R21-6 は受け入れ）。`features/shop/` の `resend.go`・`mail_store.go`（`ResendShipment`）・`mail_view.go`（`resendLead`）・`order_edit.go`・`orders.go`・`views/admin_order.html`・`views/admin_order_resend.html`、`test/shop_shipment_test.go`・`test/shop_webhook_test.go`・`test/browser/checkout_test.go`、`docs/domain/shop.md`、上流の文書（DD-5〜DD-7、SCR-8〜SCR-10、TC-263） | [verification.md](verification.md) の「Q-79 の反映」 |
| TASK-16 の試験の追加（監査） | `0196a88` | `test/shop_shipment_test.go`（TC-260 の、設定が「送らない」の部分） | [verification.md](verification.md) の「完了前の監査（TASK-16。2026-12-23）」 |
| TASK-17 | `730b2fe` | `features/shop/` の `config.go`（S-8）・`order_store.go`（`PurgeOrders`）・`sweep.go`・`shop.go`（設定の不備のログ）、`internal/web/` の `session.go`・`views/privacy.html`、`internal/web/session_test.go`（新規。`TestSessionCookie_ExtendedOnUse`・`_NotIssuedByLooking`・`_DeletedOnce`）、`test/shop_retention_test.go`（新規。`TestShopRetention_*`・`TestShopCart_GoneAfterThirtyDays`・`_UseExtendsTheCookie`）、`test/` の `shop_test.go`・`shop_cart_test.go`・`shop_thanks_test.go`・`shop_order_shared_test.go`、`docs/domain/shop.md`・`docs/data-inventory.md`・`README.md`、上流の文書（DD-6・DD-7・DD-9、TC-175・TC-178・TC-180・TC-264・TC-265） | [verification.md](verification.md) の「TASK-17 保持と削除」 |
| TASK-17 の直し（review-brief-28、Q-81） | `6c5309c` | R23-1・R23-2・R23-4 の直しと R23-3 の記載（R23-5 は受け入れ）。`features/shop/` の `sweep.go`（`purgeOrders`）・`order_store.go`（`CountDueOrders`）・`shop.go`、`internal/web/` の `public.go`・`session.go`・`session_test.go`（`TestSessionCookie_NeverInAPublicCache`）、`test/shop_retention_test.go`（`TestShopRetention_NothingIsRemovedAtStart`）、`README.md`・`docs/domain/shop.md`・`docs/data-inventory.md`、上流の文書（T-24、J-4、L-18、TC-177・TC-266・TC-267） | [verification.md](verification.md) の「Q-81 の反映」 |
| TASK-17 の記載の追加（review-brief-29） | `6635015` | `README.md`（R24-2。1時間たたずに止まると注文は消えない） | [verification.md](verification.md) の「TASK-17 の直しの再レビュー」 |
| TASK-18 | `6f6c4bc` | `features/shop/privacy.go`、`internal/web/` の `handler.go`（`PrivacyNotice.UsesSession`）・`views/privacy.html`、`docs/deploy.md`・`docs/data-inventory.md`・`docs/domain/shop.md`・`docs/components.md`・`README.md`、`skills/minimal-web-kit-privacy/SKILL.md`、形式モデルの移動（`docs/domain/models/shop/`）、`test/` の `shop_privacy_test.go`（`TestShopPrivacy_Notice`・`TestShopPrivacy_AbsentWithoutTheShop`・`TestShopPrivacy_SiteTextMatchesTheCart`・`TestShopDocs_StripeLink`）・`shop_test.go`・`layout_test.go`・`shop_webhook_test.go`（整形だけ） | [verification.md](verification.md) の「TASK-18 プライバシーポリシーと公開の手順」 |
| TASK-18 の直し（review-brief-30、Q-83） | `4625748`、`f6a8115`（R26-1。手順書の1文） | R25-1〜R25-6 の直し。`features/shop/` の `privacy.go`（`retentionText`）・`config.go`（`testKey`）・`shop.go`、`internal/web/views/privacy.html`（機能ごとの表の見出し）、`docs/deploy.md`、`README.md`、`test/` の `shop_privacy_test.go`（`TestShopPrivacy_RetentionInYears`・`TestShopPrivacy_TableHeadings`・`TestShop_WarnsAboutATestKey`・`TestShopDocs_Operations`）・`shop_cart_review_test.go`（`AUTH_ORIGIN` の警告だけを見るようにした）、上流の文書（DD-5 の `config_warning`、TC-269） | [verification.md](verification.md) の「Q-83 の反映」 |
| TASK-19 | `dbb4bb2` | `internal/web/static/css/style.css`（`.table-container` の1行）、`test/` の `shop_log_test.go`（新規。`TestShopLog_TableMatchesTheCode`・`_ProblemsAreFound`・`_EachSceneWritesItsEvents`）・`shop_failure_test.go`（新規。`TestShopFailure_DatabaseErrorsShowNoDetail`）・`session_cache_test.go`（新規。`TestSessionCookie_NoRouteLetsItBeCached`・`_NoCoreRouteLetsItBeCached`）・`shop_webhook_test.go`（`TestShopCanary_PersonalInformation` の流れを足した）・`shop_test.go`（全部の試験の記録を表と照らす）、`test/browser/shop_narrow_test.go`（新規。`TestShopNarrow_CartAndAdmin`）、上流の文書（DD-9 の L-19〜L-21、TC-270） | [verification.md](verification.md) の「TASK-19 横断の確かめ」 |
| TASK-19 の点検の直し（Q-85・Q-86） | `53f3ecc` | `features/shop/` の `admin.go`・`cart.go`・`cart_total.go`・`checkout.go`・`mail_view.go`・`order_edit.go`・`order_store.go`・`resend.go`・`thanks.go`、`views/` の `cart.html`・`thanks.html`・`admin_order.html`・`admin_orders.html`・`admin_order_resend.html`、`internal/web/static/css/style.css`（枠の中の箇条書きとボタンの余白、カートの行のボタン）、`test/shop_ux_test.go`（新規。`TestShopCart_RemoveButton`・`TestShopCheckout_FocusesTheFirstWrongField`・`TestShopThanks_ShowsWhatWasBought`・`TestShopOrder_AddressComesFirst`・`TestShopWords_AreTheOnesPeopleKnow`）、`test/browser/shop_narrow_test.go`（`TestShopCartRemove_ButtonAndEnter`）、文の変更に合わせた既存の試験、上流の文書（screens.md、SHOP-INV-59、DD-9 の L-19、TC-271〜TC-275） | [verification.md](verification.md) の「点検の所見の直し（TASK-19）」 |
| TASK-19 の直し（review-brief-32。Q-87・Q-88） | `c2a1ff8` | `features/shop/cart.go`、`views/cart.html`・`thanks.html`、`test/shop_ux_test.go`（`TestShopThanks_FreeShipping` を足した）、`test/browser/shop_narrow_test.go`、文の変更に合わせた既存の試験、`docs/components.md`・`docs/deploy.md` の1文ずつ | [verification.md](verification.md) の「Q-87・Q-88 の反映」 |
| TASK-19 の直し（歩き直し。Q-89） | `05f11af` | `features/shop/` の `cart.go`・`cart_total.go`・`order_edit.go`・`order_store.go`・`thanks.go`、`views/` の `cart.html`・`thanks.html`、`test/shop_ux_test.go`（`TestShopCart_RemoveTheLastItem`・`TestShopOrderEdit_HandoverSendsNoMail` を足した）、`test/browser/shop_narrow_test.go`、上流の文書（screens.md、SHOP-INV-59、`docs/data-inventory.md` の `pref_code`） | [verification.md](verification.md) の「Q-89 の反映」 |
| TASK-19 の直し（review-brief-34。Q-90） | `997a3fc` | `features/shop/cart_total.go` の1文、`test/shop_ux_test.go`、上流の文書（screens.md、TC-278） | [verification.md](verification.md) の「Q-90 の反映」 |
