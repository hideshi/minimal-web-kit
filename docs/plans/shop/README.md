# 物販の機能（features/shop）の作業の記録

状態: 着手（2026-12-19）。対象の時点は `2f760f1`。実装の後、今の仕様は `docs/domain/shop.md`・`catalog.md` などの正本に移す。

カート、注文管理、Stripe Checkout、汎用の送料の表を、キットの同梱機能として作る。決まったことと採らなかった案は [catalog-purchase-plan.md](../catalog-purchase-plan.md) にある。

物販の後に続ける計画: 商品の販売条件を MCP から書き、送料の設定を読み書きできるようにする（[shop-mcp-write-plan.md](../shop-mcp-write-plan.md)。実装済み。SHOP-INV-4 と AC-4・AC-95・AC-122 の「変えられない」を改めた）。注文の代金の全額をサイトから返金する（[shop-refund-plan.md](../shop-refund-plan.md)。Q-67）。スマートフォンのカタログの絞り込みと、運営者の最初の画面を直す（[shop-first-view-plan.md](../shop-first-view-plan.md)。Q-86）。

在庫の管理は、2026-12-24 に依頼者が作ると決め、別の記録（[shop-stock/README.md](../shop-stock/README.md)）で進めている。

## 進め方

- hideshi/agent-skills の `dev-profile-new-feature` の工程で進める。工程に入るたびに、その版の単位の SKILL.md を読む。この記録の成果物の型と書き方は、同じリポジトリの `dev-shared/references/artifact-types.md` に従う。
- キットのスキル（`minimal-web-kit-design`・`-implementation`・`-audit`・`-privacy`・`-deploy`）と、`AGENTS.md` の承認境界も守る。承認境界2・3・5の承認は、設計の承認（`design-ok`）でまとめて受ける。
- 成果物の表には、機械で読む区画の印（区画の契約 v2）を置き、`dev-shared/scripts/check_artifacts.py` で抜け漏れを検査する。
- レビュー（`review-round`）は、別のセッションで Fable 5.2 が行う。依頼文を書いたセッションでは、そのままレビューしない。

## 成果物の置き場所

| 型 | 寿命 | 置き場所 |
|---|---|---|
| 規模の判定 | 今回だけ | [sizing.md](sizing.md)（判定し直すたびに節を足す） |
| 完了条件の一覧、確認事項の記録、問題台帳、一次情報の記録、画面の設計、設計の判断、テストケース表、作業の一覧、追跡表、検証の記録 | 今回作って反映する・今回だけ | このフォルダ |
| ドメインモデル、業務規則の一覧 | 続けて使う | `docs/domain/shop.md`（新しく作る）、`docs/domain/catalog.md` |
| 個人情報の台帳 | 続けて使う | `docs/data-inventory.md` |
| 本番の手順、シークレットの目録 | 続けて使う | `docs/deploy.md` |
| 本物のサービスでの確認の手順（監査の残りの条件） | 今回だけ | [real-service-check.md](real-service-check.md) |

## 工程の進み

| 工程 | 状態 | 成果物 |
|---|---|---|
| `sizing` 受付と規模の判定 | 担当の案 | [sizing.md](sizing.md) |
| `req` 要件を書く | 済み（確認事項 Q-1〜Q-34 は回答済み（Q-21 は欠番）。画面のレビューの後に AC-60〜AC-69、再レビューの後に AC-70〜AC-73、発送のまとめ方の後に AC-74〜AC-76、Stripe Link と同じ送り状番号の確かめ方の後に AC-77〜AC-79、書き場所の回答の後に AC-80、運送会社の選択肢の後に AC-81、受入の試験の設計の後に AC-82 を足した。要件を終えるときの検査に通る） | [requirements.md](requirements.md)、[questions.md](questions.md) |
| `primary-source` 一次情報を調べる | 済み（38項目。PS-38 は画面のレビューの後に足した。確認事項 Q-12〜Q-14 は回答済み） | [primary-sources.md](primary-sources.md) |
| `domain-model` 業務のモデルを作る | 済み（業務規則69件、すべて確定。Q-16〜Q-31、Q-36。Q-25 で担当に任された SHOP-INV-10 の直しは screen-ok で示し、了承を得た（Q-32）） | [domain-model.md](domain-model.md)（実装の時に `docs/domain/shop.md` へ移す） |
| `screen` 画面を設計する | 担当の案（21画面。別のセッションのレビュー（[review-brief-1.md](review-brief-1.md)）の指摘をすべて反映。再レビュー（[review-brief-2.md](review-brief-2.md)）の指摘も反映。了承を得た（Q-32）） | [screens.md](screens.md) |
| `wireframe` ワイヤーを作る | 済み（21画面・86状態。キットの style.css と部品で描く。W-1〜W-4 は採用（Q-18）、W-5 は設計へ。レビューと再レビューの指摘を反映して書き出し直した） | [wireframe.md](wireframe.md)、[wireframe/index.html](wireframe/index.html) |
| `screen-ok` 画面の設計を了承する | 済み（2026-12-20。その後に直した所も Q-40 で採り直した。画面の設計・ワイヤー（21画面・86状態）と SHOP-INV-10 の直しを了承。Q-32） | [questions.md](questions.md) の Q-32 |
| `acceptance` 受入条件を確かめる | 担当の案（E2E のシナリオ12件、E2E にしない受入条件の置く層と理由、既存の E2E への影響。書き直しの案 A-1〜A-4 は Q-34 で人が採り、AC-82 を足した。形式モデルの検査は Q-33 で依頼を受けた） | [acceptance.md](acceptance.md) |
| `design` 設計する | 済み（2026-12-20 に人が承認した。Q-37。DD-1〜DD-13。T-9・T-11、DD-6 の表と列、DD-7 の送信の時間切れ、DD-10 の `form-action` の例外は Q-35 で人が採った。Fable のレビュー（[review-brief-3.md](review-brief-3.md)）の指摘を直した。人に決めてもらう問い Q-36 は人が答え、規則・完了条件・設計・画面の設計・形式モデルに反映した。規模の判定の観点「モデルの検査」は、設計の後の判定し直しで「要る」に直した（Q-33）） | [design.md](design.md) |
| `design-ok` 設計を承認する | 済み（2026-12-20。Q-37） | [questions.md](questions.md) の Q-37 |
| `sizing-after-design` 規模の判定し直し | 済み（2026-12-20。通常の道のまま。観点「モデルの検査」を要るに直した（Q-33）。承認し直しは要らない） | [sizing.md](sizing.md) の「規模の判定し直し」 |
| `test-cases` テストケースを導く | 担当の案（2026-12-20。TC-1〜TC-224（TC-213・TC-214 は TASK-3、TC-215 は TASK-4 の実装で足した。TC-216〜TC-224 は Q-44 で足した）。Fable のレビュー（[review-brief-4.md](review-brief-4.md)）の指摘 RV-1〜RV-29 を直し、問い Q-38 は「両方ともおすすめで」と答えがあり反映した（AC-88・TR-23 を足し、決済待ちの注文は 404）。Q-39 も案A で確定（TC-211）。業務規則69件すべてに満たす・破るのケース、受入条件88件すべてにケース。テストケースを導くときの検査に通る（acceptance.md の E2E-1〜E2E-12 と合わせて）。AC-46・AC-86 の否定を含むかを「はい」に、DD-9 の書かないものを L-5 に合わせて直した） | [test-cases.md](test-cases.md) |
| `tasks` 作業に分ける | 担当の案（2026-12-20。TASK-1〜TASK-21（TASK-21 は Q-44 で足した）。受入条件 AC-1〜AC-90、ケース TC-1〜TC-228・E2E-1〜E2E-12（TC-225〜TC-228 は TASK-7 の実装で足した） をすべて作業に結んだ。Fable のレビュー（[review-brief-5.md](review-brief-5.md)）の指摘 TK-1〜TK-16 を直した。画面の設計の採り直し Q-40 は採られた） | [tasks.md](tasks.md) |
| `formal-check` 形式モデルで検査する | 済み（3つの対象を TLA+ で検査。設定した範囲で成り立った。反例から設計に3つ足した（I-1・I-2・I-4）。レビューと Q-36 の後に `Checkout.tla` と `ShipMail.tla` を直して検査し直した） | [models/shop/README.md](../../domain/models/shop/README.md) |
| `implement` テストを先に書いて実装する | 進行中（2026-12-20。TASK-1〜TASK-7 と TASK-21 は終わり（TASK-7 で実装で決めた文（verification.md の TASK-7 の V-4）も依頼者が採った。Q-44 で1回の注文の上限を商品ごとに1〜10（空なら3）に決め、TASK-21 を足した。TASK-21 で実装で決めた2つの文も依頼者が採った。Q-41 は UNIX 秒で確定。Q-42 で DD-10 の G-1 を直した。Q-43 で同じ額の区分は送料が高くなるほうと決めた。TASK-4 で実装で決めた誤りの文は依頼者が採った。TASK-5 で実装で決めた文と、県の誤りの印（部品 `choices` を直した）・送料の表の空欄の文字（出さない）も依頼者が採った。TASK-6 の上限の画面の形、お問い合わせのリンクの置き方、実装で決めた文、商品の行のカードも依頼者が採った）。作業の一覧の TC-189・TC-5・TC-6・TC-9・TC-190・TC-188・TC-53・TC-55・TC-56・TC-57・TC-18・TC-23・TC-26・TC-29・TC-30・TC-194 の結びつきと、AC-5・AC-7・AC-11・AC-14・AC-15・AC-30・AC-47・AC-54 を持つ作業、TC-33 の期待結果を実装で直した） | [tasks.md](tasks.md) の「変更の事実」、[verification.md](verification.md) |
