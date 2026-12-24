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
| V-28 | 低 | 画面を開いた後に、ほかの人が手元の数を空にしていたときの文は、採った案に無い。「画面を開いた後に、手元の数が空に変わりました。…」にした | Q-100 で採った |

- 2026-12-24: 表の区画の書式を、最新のスキルの契約 v3 に移した（出どころを種類と参照に、理由の欄を判定と理由に分けた。中身は変えていない）。物販の本体の文書（`docs/plans/shop/`）は v2 のままで、次に検査を流すときに移す。

## TASK-24 公開の画面とカートの、売り切れと残り

### 実行した検証

<!-- dev-artifact: 検証 v3 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-291 | 売れる数 0 と -1、一覧と詳細、並び | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_SoldOutIsShown -count=1` | 通った（実装の前は、「売り切れ」が無く、購入の部品が残って落ちた） |
| TC-292 | Cookie あり・なし、1 と 4 | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_SoldOutCannotBeAdded -count=1` | 通った（実装の前は、カートに入って落ちた） |
| TC-293 | 1・3・4・数えない | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_LeftIsShownUpToThree -count=1` | 通った（実装の前は、「残り」が無くて落ちた） |
| TC-294 | 売れる数 2 と 1、カートに 0・1・2 | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_AddUpToWhatIsLeft -count=1` | 通った（実装の前は、選択肢が 1〜3 で、3 が入って落ちた） |
| TC-295 | 足りない行の表示、決済、増やす、直す | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_ShortLineKeepsQuantityAndAsks -count=1` | 通った（実装の前は、案内が無く、決済へ進んで落ちた） |
| TC-296 | 売り切れた行の表示、決済、外す | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_SoldOutLineMustBeRemoved -count=1` | 通った（実装の前は、案内が無く、決済へ進んで落ちた） |
| TC-297 | htmx の要求で 2 と 1、差し替える部品の数 | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_ShortLineKeepsQuantityAndAsks -count=1` | 通った（実装の前は、TC-295 の所で落ちた） |
| TC-298 | 上限 2・在庫 1、上限 1・在庫 2 | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_SmallerLimitSpeaks -count=1` | 通った（実装の前は、上限の案内だけが出て落ちた） |
| TC-326 | 5317 点、一覧・詳細・入れる・カート・計算し直し。残り5・上限10 の境目 | 2026-12-24 | TASK-24 のコミット | `go test ./test -run 'TestShopStock_Large' -count=1` | 通った（5317 は変えない動きなので実装の前から通る。境目の試験は実装の後に足した） |
| TC-306 | 自分の決済待ちの分のカートの表示（決済の部分は TASK-25） | 2026-12-24 | TASK-24 のコミット | `go test ./test -run TestShopStock_OwnPendingIsNotSoldOut -count=1` | 通った（この作業の部分） |
| 当てはまらない | リポジトリの全部（物販の上限のケースを含む） | 2026-12-24 | TASK-24 のコミット | `go vet ./...` と `go test ./... -count=1`（分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前からある失敗。この変更と関係が無い） |
| 当てはまらない | ブラウザ（物販、カート、決済、並び、画面の写し、公開の画面、カタログ） | 2026-12-24 | TASK-24 のコミット | `cd test/browser && go test . -count=1`（組に分けて同時に流した） | 通った。一覧・詳細・カート・入れられなかった画面を 1100px と 360px で見た |

### 分岐を外した版

作業ツリーの写しで1つずつ誤りを入れ、19 個のどれも試験が落ちた: 本人の決済中の分を足さない、残りの境目（下と上）、在庫の案内を上限の文にする、入れる・直すときに在庫を見ない、売り切れを断らない、売り切れの行の数を変えられる、売り切れの行を合計に入れる、行と決済の一覧の文（足りない・売り切れ）、足りない行で決済を止めない、一覧で 0 を売り切れにしない、詳細の選択肢を絞らない、詳細の選択肢から4以上が読める、足りないときにお問い合わせへ案内する（入れる・カート）。

- はじめに流したとき、売り切れの行の数を変えられる誤りと、お問い合わせへ案内する誤りは落ちなかった。TC-296 の試験を2つ入りの行に直し、お問い合わせの試験（`TestShopStock_ShortageDoesNotSuggestContact`）を足して、落ちるようにした。

### 差分の点検（実装した側が読んで点検した記録）

| 観点 | 見た・見なかった |
|---|---|
| 置き場所と依存の向き | 見た。数の判断と文は `stock.go`（DB を参照しない）。1回の上限と売れる数の小さい方を1か所（`quantityLimit`）で決め、入れる・直す・表示・決済の前の検査が同じ値を使う |
| 受入条件 | 見た。AC-96〜99 の否定の経路を試した |
| 業務規則 | 見た。SHOP-INV-79・80。決済の開始の後に同時に売れた場合は TASK-25 |
| 承認境界 | 見た。保存する項目・依存・通信・CSS/JS は増えていない |
| 残り物 | 見た。無い |

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-29 | 低 | 残り1点の商品を2つ以上入れようとしたときの文は、採った文の形だと「1つ以下にしてください」になる。「残り1点です。入れられるのは1つだけです。」にした | Q-101 で採った（「売り切れにする」商品だけの文） |
| V-30 | 低 | カートの画面で残りより多い数に増やしたときの、数量の欄の文が仕様に無い。1回の上限の文と同じ形にした | Q-101 で採った |
| V-31 | 低 | 在庫が足りないときに、お問い合わせの案内を出すかが仕様に無い。出さないことにした | Q-103 で、1回の上限のときも含めて案内をなくした |
| V-32 | 低 | 1回の上限が5以上で残りが4点以上のとき、「残りより多ければ数を言って断る」と「4点以上の数は出さない」が食い違う。詳細からは読めないようにし、残りより多く入れようとした人にだけ示すことにした | Q-101 で採った |

- 2026-12-24: 1回の上限を超えたときのお問い合わせの案内をなくした（Q-103）。物販の TC-13・TC-15・TC-217・TC-218 と `TestShopCart_LimitDoesNotSuggestContact` を直した（実装の前は案内が出て落ちた）。物販のワイヤー（`docs/plans/shop/wireframe`）は、その時の案として残す。

## TASK-28 手元の数がなくなった後も注文を受ける商品

### 実行した検証

<!-- dev-artifact: 検証 v3 -->
| 対象 | 範囲 | 日時 | 流した版 | コマンドまたは手順 | 結果 |
|---|---|---|---|---|---|
| TC-329 | 3つの選択肢の保存と開き直し | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_AdminChooses -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-330 | 4つの誤り | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_AdminRejects -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-331 | 直していない手元の数 | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_StockEmptiedMeanwhile -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-332 | 足した列と、初めからある列の両方 | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_DatabaseAndMigration -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-333 | 2つの扱い × 0・1・9 | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_PublicPages -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-334 | 3つの書き分け、上限、自分とほかの人の決済待ち | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_CartLine -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-335 | 変わり方3つ | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_ChangeStopsCheckout -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-336 | 作っている間の売り切れ、同意の文の変化 | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_SoldDuringCreate -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-337 | 2つの扱い、支払いから表示とメールまで | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_OrderKeepsThePromise -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-338 | 支払い済みと決済待ち | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_LinesAreCounted -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-339 | 読み取り、題名だけの直し、付けた要求 | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_AgentReadsOnly -count=1` | 通った（実装の前は、欄か列が無くて落ちた） |
| TC-341 | 1 つから 4 つ | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_CartLine -count=1` | 通った（実装の前は、列が無くて落ちた） |
| TC-342 | 在庫でちょうど足りる注文の、支払いから表示とメールまで | 2026-12-24 | TASK-28 のコミット | `go test ./test -run TestShopAfterOrder_StockLineIsNotAPromise -count=1` | 通った（実装の後に足した） |
| 当てはまらない | リポジトリの全部 | 2026-12-24 | TASK-28 のコミット | `go vet ./...` と `go test ./... -count=1`（分けて同時に流した） | `TestFetch_RealDialerBlocks` だけ落ちた（前からある失敗。この変更と関係が無い） |
| 当てはまらない | ブラウザ（物販、カート、決済、並び、画面の写し、公開の画面、カタログ） | 2026-12-24 | TASK-28 のコミット | `cd test/browser && go test . -count=1`（組に分けて同時に流した） | 通った。一覧・在庫なしの詳細・残り1点の詳細・カートを 360px で、商品の編集を 1100px で見た |

### 分岐を外した版

作業ツリーの写しで1つずつ誤りを入れ、29 個のどれも試験が落ちた: 売り方の境目、本人の決済中の分、残りを上限にする、語の取り違え、残りの文、欄の検査（目安、受注生産、知らない値、空にされた数）、公開で売り切れにする、詳細の選択肢を残りまでにする、見せた売り方を照らさない・添えない、保存の時に照らさない、記録の種類、同意の印を残す、行の売り方と目安を保存しない、決済の画面・完了の案内・注文の詳細と一覧・カートの文、メールの対象と同意の欄、用意する行を数えない、AI エージェントへ返さない、足した列の制約。

- はじめに流したとき、手元の数が空かの検査は外しても落ちなかった。保存の時の検査と意味が重なっていたので消した（保存の時の検査を外すと落ちる）。同意の印を残す誤りも落ちなかったので、TC-336 を、同意の欄の文が変わる設定に直した。

### 差分の点検（実装した側が読んで点検した記録）

| 観点 | 見た・見なかった |
|---|---|
| 置き場所と依存の向き | 見た。売り方は `stock.go` の `afterOrder` だけで決め、カートの表示・決済の開始・保存が同じ関数を使う |
| 受入条件 | 見た。AC-121 は TASK-27 |
| 業務規則 | 見た。SHOP-INV-85〜87。「売り切れにする」商品の、保存の時の数え直しは TASK-25 |
| 承認境界 | 見た。足した保存の項目は承認された列2つだけ。隠した値は保存しない。依存・通信・CSS/JS は増えていない |
| 残り物 | 見た。無い |

| 番号 | 重大度 | 期待と実際 | 扱い |
|---|---|---|---|
| V-33 | 低 | 在庫だけが変わって止めたときの文が「数量・受け取り方・都道府県か価格が」変わったと言う | Q-105 で聞く |
| V-34 | 低 | 作って送る商品では売れる数が負になるのがふつうだが、編集画面に「売れる数-3点」と出る | Q-105 で聞く |
| V-35 | 低 | 一覧に無い値を送られたときの文が仕様に無い | Q-105 で聞く |
| V-36 | 低 | 決済の画面を作っている間にカートが変わったとき、同意の欄の文が変わっても、前の印が残る作りだった | 直した（`renderMoved`。TC-336） |
