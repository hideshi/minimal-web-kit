"use strict";
// 試作 E2: 貸出の記録の画面の素のJS。キットの決まり（docs/ui-guidelines.md の5節）どおり、通信・innerHTML・保存領域を使わない。
// - 「行を足す」を、サーバーへ送らずに <template> の複製で行う（足した行へフォーカス）。
// - 同じ備品を2行で選んだ誤りと、選んだ台数を、送信の前に示す。誤りがあれば「貸し出す」を止めて、誤りの欄へフォーカス。
// - 送信中の2回目の「貸し出す」を止める。
// 「絞り込む」と送信は、JSが無いときと同じフォームの送信のまま。
(() => {
  const form = document.getElementById("lending-form");
  const body = document.getElementById("lending-lines");
  const tmpl = document.getElementById("lending-line-template");
  const add = document.getElementById("lending-add");
  const count = document.getElementById("lending-count");
  if (!form || !body || !tmpl || !count) return;
  const max = Number(body.dataset.max) || 20;
  const DUPLICATE = "同じ備品をほかの行でも選んでいます。";
  const selects = () => Array.from(body.querySelectorAll("select[name=item]"));

  // 画面の中で付けた誤り（data-client）だけを付け外しする。サーバーが付けた誤りは残す。
  function mark(select, text) {
    const id = select.id + "-client-error";
    let p = document.getElementById(id);
    const described = new Set((select.getAttribute("aria-describedby") || "").split(" ").filter(Boolean));
    if (text) {
      if (!p) {
        p = document.createElement("p");
        p.className = "field-error";
        p.id = id;
        p.dataset.client = "1";
        select.before(p);
      }
      p.textContent = text;
      described.add(id);
      select.setAttribute("aria-invalid", "true");
    } else {
      if (p) p.remove();
      described.delete(id);
      if (!select.parentElement.querySelector(".field-error")) select.removeAttribute("aria-invalid");
    }
    if (described.size) select.setAttribute("aria-describedby", Array.from(described).join(" "));
    else select.removeAttribute("aria-describedby");
  }

  function check() {
    const seen = new Set();
    let first = null;
    for (const s of selects()) {
      const dup = s.value !== "" && seen.has(s.value);
      if (s.value !== "") seen.add(s.value);
      mark(s, dup ? DUPLICATE : "");
      if (dup && !first) first = s;
    }
    count.textContent = `選んだ備品: ${seen.size}台`;
    count.hidden = false;
    if (add) add.hidden = selects().length >= max;
    return first;
  }

  if (add) {
    add.addEventListener("click", event => {
      event.preventDefault();
      const n = selects().length + 1;
      if (n > max) return;
      const row = tmpl.content.firstElementChild.cloneNode(true);
      row.id = "line-" + n;
      row.querySelector("th").textContent = String(n);
      const select = row.querySelector("select");
      select.id = `line-${n}-item`;
      const label = row.querySelector("label");
      label.htmlFor = select.id;
      label.textContent = `${n}行目の備品`;
      body.append(row);
      check();
      select.focus();
    });
  }

  body.addEventListener("change", check);

  let sending = false;
  form.addEventListener("submit", event => {
    const submitter = event.submitter;
    if (submitter && submitter.name === "action") return; // 「絞り込む」はそのまま送る
    const invalid = check();
    if (invalid) {
      event.preventDefault();
      invalid.focus();
      return;
    }
    if (sending) {
      event.preventDefault();
      return;
    }
    sending = true;
  });
  // 「戻る」でこの画面に戻ったときは、送信中の印を戻す
  window.addEventListener("pageshow", () => { sending = false; });

  check();
})();
