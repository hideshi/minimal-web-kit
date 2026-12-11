# 同梱の htmx

- 本体: `internal/web/static/js/htmx.min.js`（Core の `/static/js/htmx.min.js`。テンプレートでは `{{asset "js/htmx.min.js"}}`）。
- 版: htmx 2.0.11、Zero-Clause BSD（このフォルダの LICENSE）。外部依存なし。Goの直接・間接依存には含まれない、ブラウザ側の依存。
- 取得元: https://raw.githubusercontent.com/bigskysoftware/htmx/v2.0.11/dist/htmx.min.js
- ライセンス取得元: https://raw.githubusercontent.com/bigskysoftware/htmx/v2.0.11/LICENSE
- SHA-256: `d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`
- 公式設定資料: https://htmx.org/docs/#config

このフォルダは埋め込まず、配信しない（`/static/` は埋め込んだファイルを全部配るため、ライセンスと説明は `static/` の外に置く）。

## 読み込む画面

承認済みの画面だけで読み込む（`AGENTS.md` のコア原則3、`test/template_test.go` の一覧）。

| 画面 | つなぎのJS | 使い方 |
|---|---|---|
| カタログの公開一覧 | `features/catalog/static/catalog.js` | GET の検索とページ送りの差し替え |
| 貸出の記録（`/admin/lending/new`） | `features/lending/static/lending.js` | 行の追加・絞り込み・送信の差し替え。通信の失敗で入力を残す |

どの画面も、`<meta name="htmx-config">` で eval・応答の script の評価・スタイルの挿入・外部への要求・履歴の HTML の保存を止める（`test/template_test.go` の `TestHTMX_SafeConfiguration` が確かめる）。その画面の応答だけ `script-src 'self'` にする。

## 更新するとき

npm/Node.jsや実行時のCDNは使わない。固定タグのソース・リリース内容・ライセンス・差分を確かめ、このハッシュと `internal/web/htmx_test.go` を一緒に更新する。実ブラウザで、読み込む全部の画面の CSP 違反・通信の失敗・戻る進むを確かめる（`make test-ui`）。外部ライブラリを自前の実装へ置き換えて依存を隠さない。Alpine.jsは含めない。
