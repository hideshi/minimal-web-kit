# カタログのJavaScript

- htmx は Core に1つ置き、貸出の記録の画面と共有する。版・ハッシュ・更新の手順は [internal/web/third_party/htmx/README.md](../../../internal/web/third_party/htmx/README.md)。
- `catalog.js`: 公開GETの読込状態・失敗時の再試行・読み上げ通知・ページ送り後のフォーカスを扱う自前コード。

npm/Node.jsや実行時のCDNは使わない。配信は Core の `/static/js/htmx.min.js` と、Catalog有効時の `/catalog/static/catalog.js`。公開一覧の全ページ応答だけで2本を読み込む。

meta設定でeval・応答script評価・スタイル挿入・外部要求・localStorageへの履歴HTML保存を無効にする。`attributesToSettle` もclassだけに限定し、style属性の転記を避ける。履歴復元は全ページ再取得。設定の自動検査とGoのHTTPテストに加え、更新時には実ブラウザでCSP違反・通信失敗・戻る進むを確認する。
