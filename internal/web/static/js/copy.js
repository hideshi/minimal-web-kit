"use strict";
// 写して使う値の横のボタンで、その値をクリップボードにコピーする。通信と保存はせず、クリップボードの読み取りもしない。
// ボタンは hidden で描かれ、このファイルが動き、クリップボードを使えるときだけ出す。動かないときは、値を押すと全体が選ばれる（.select-all）。
// 使い方は docs/components.md の「写して使う値」を参照。
(() => {
  if (!navigator.clipboard) return; // https か localhost でない
  for (const button of document.querySelectorAll("button[data-copy]")) {
    const value = document.getElementById(button.dataset.copy);
    const status = document.getElementById(button.dataset.copy + "-status");
    if (!value || !status) continue;
    button.addEventListener("click", async () => {
      status.textContent = "";
      try {
        await navigator.clipboard.writeText(value.textContent);
        status.textContent = "コピーしました";
      } catch {
        status.textContent = "コピーできませんでした。値を選んでコピーしてください。";
      }
    });
    button.hidden = false;
  }
})();
