# 在庫の管理（features/shop への追加）の作業の記録

状態: 要件と画面の設計は人が採った（2026-12-24。Q-91〜Q-98）。設計も人が採った（Q-99、Q-104）。TASK-23〜TASK-28 の実装が終わり、別の担当（Fable のセッション）のレビュー（[review-brief-35.md](review-brief-35.md)）は「直さずに進めてよい」。低の指摘を直した。画面の点検も終え、見つかった7点を直した（Q-110）。完了前の監査は「条件付き」（[verification.md](verification.md)）。最後の直しの分のレビュー（[review-brief-36.md](review-brief-36.md)）は「直さずに進めてよい」。直し残し（Q-112）も直した。残りは、人による本物の Stripe での確認（A-16）だけ。

作り置きの商品（在庫品）を、在庫の数より多く売らないようにする。物販の機能（[shop/README.md](../shop/README.md)）への追加で、進め方もレビューのしかたも同じ。hideshi/agent-skills は、要件と画面で `f06cb5e`、設計で `d6e697a` の版を読んだ。

識別子は、物販の記録の続きの番号を使う（REQ-14、AC-91、SHOP-INV-73、TERM-27、Q-91 から）。物販の記録と番号が重ならないので、試験やコードから番号だけで指せる。

| 型 | 置き場所 |
|---|---|
| 規模の判定 | [sizing.md](sizing.md) |
| 確認事項の記録 | [questions.md](questions.md) |
| 業務規則の一覧とモデルへの追加 | [domain-model.md](domain-model.md)（実装の時に `docs/domain/shop.md` へ移す） |
| 完了条件の一覧 | [requirements.md](requirements.md) |
| 受入の試験 | [acceptance.md](acceptance.md) |
| 設計の判断 | [design.md](design.md) |
| テストケース | [test-cases.md](test-cases.md) |
| 作業の一覧と追跡表 | [tasks.md](tasks.md) |
| 検証の記録 | [verification.md](verification.md) |
| 画面の点検 | [ux-review.md](ux-review.md)、[ux-walk-reports.md](ux-walk-reports.md)、[a11y-check.md](a11y-check.md) |
| 画面の設計とワイヤー | [screens.md](screens.md)、[wireframe.md](wireframe.md) |

## 物販の確認との関係

物販の、本物のサービスでの確認（[real-service-check.md](../shop/real-service-check.md)）は、依頼者が後で行う（2026-12-24「stripe連携のテストは後でやるとして」）。在庫の管理は、決済の開始・支払いの反映・期限切れの処理を変える。その確認を在庫の実装の後に行うなら、手順書に在庫の項目を足して1回で済ませる。先に行ったなら、変えた所だけを確かめ直す。どちらの場合も、公開の前に要る。
