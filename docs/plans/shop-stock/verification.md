# 在庫の管理の検証の記録

型: 検証の記録（hideshi/agent-skills の `dev-test-first`・`dev-diff-check`、`b405759` の版）。作業ごとに節を足す。

## TASK-23 手元の数を持つ

### 実行した検証

<!-- dev-artifact: 検証 v3 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-280 | 0・5・9999・空、前後の空白、作成の時の値 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_AdminSavesBoundsAndEmpty -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-281 | -1・10000・全角・小数・英字・符号つき | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_AdminRejectsInvalid -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-282 | 2つの列の、違反と正しい値 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_DatabaseRange -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-283 | 受注生産と両方 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_MadeToOrderHasNoStock -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-284 | 題名だけの保存、欄の無い送信 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_UntouchedFieldKeepsCurrent -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-285 | 8 への変更、出し直した画面からの保存、受注生産、空になっていた | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_ChangedMeanwhileIsRejected -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-286 | 価格の誤りを挟む | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_ChangeIsNoticedAfterAnotherError -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-287 | 読み取り、書き込みの拒否 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_MCPReadsButCannotWrite -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-288 | 列の無い DB から2回起動、足した列の制約 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_MigrationKeepsRows -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-289 | 物販の無いサイト | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_CatalogWithoutShop -count=1` | 通った（変えない動きなので、実装の前から通る） |
| TC-290 | 計算の表 | 2026-12-24 | TASK-23 のコミット | `go test ./features/shop -run TestStock_Sellable -count=1` | 通った（実装の前は、関数が無くビルドで落ちた） |
| TC-325 | 受注生産をやめて手元の数を入れる、その逆 | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_MadeToOrderHasNoStock -count=1` | 通った |
| TC-320 | 編集画面の説明の数（一覧は TASK-27） | 2026-12-24 | TASK-23 のコミット | `go test ./test -run TestShopStock_EditPageShowsNumbers -count=1` | 通った（この作業の部分） |
| 当てはまらない | リポジトリの全部 | 2026-12-24 | TASK-23 のコミット | `go vet ./...` と `go test ./... -count=1`（分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前から。この環境の IPv6 の扱い） |
| 当てはまらない | ブラウザ（物販、カート、決済、並び、画面の写し、公開の画面、カタログ） | 2026-12-24 | TASK-23 のコミット | `cd test/browser && go test . -count=1`（組に分けて同時に流した） | 通った |

### 分岐を外した版

作業ツリーの写しで1つずつ誤りを入れ、どれも試験が落ちた: 数字の検査、受注生産の検査、表と足す列の CHECK（別々に）、減らした数の CHECK、直さない保存で送った数を書く、食い違いを見ない、受注生産と新しい数、開いた時の数を持ち越さない、今の数を欄や隠した値に入れない、保存の時の欄の誤りを見ない、決済中を引かない、本人の分を足さない、受注生産の行を数える、製作中を数えない、発送済みも数える、MCP の一覧にも返す、列を足さない。

- はじめに流したとき、桁数の検査と「欄が送られたか」の印は、外しても落ちなかった。ほかの検査と意味が重なっていたので、どちらも消した。

### 差分の点検（実装した側が読んで点検した記録）

| 観点 | 見た・見なかった |
|---|---|
| 置き場所と依存の向き | 見た。計算は `stock.go`（DB を参照しない。`TestShop_JudgmentFilesArePure` に足した）、読み取りは `stock_store.go`。カタログは物販を知らないまま |
| 受入条件 | 見た。AC-91・92・93・95 の否定の経路を試した |
| 業務規則 | 見た。SHOP-INV-73・74 は検査と DB の二重、81 は保存のトランザクションの中、76 は計算だけ（空くことの確かめは TASK-25・26） |
| 承認境界 | 見た。足した列は Q-99 の2つだけ。新しい依存・通信・CSS/JS は無い |
| 残り物 | 見た。`stock_taken` は TASK-26、`quantityLimit`・`sellableToOwner` は TASK-24 で使う |

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-28 | 低 | 画面を開いた後に、ほかの人が手元の数を空にしていたときの文は、採った案に無い。「画面を開いた後に、手元の数が空に変わりました。…」にした | Q-100 で聞く |

- 2026-12-24: 表の区画の書式を、最新のスキルの契約 v3 に移した（出どころを種類と参照に、理由の欄を判定と理由に分けた。中身は変えていない）。物販の本体の文書（`docs/plans/shop/`）は v2 のままで、次に検査を流すときに移す。
