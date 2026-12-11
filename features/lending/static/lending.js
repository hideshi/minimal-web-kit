"use strict";
// 貸出の記録の画面（/admin/lending/new）だけを htmx で強化する。入力の値を保存しない。
// - 応答に記録の画面（#lending-form）が無いとき（ログインの画面など）は差し替えず、入力を残して知らせる。
// - 通信の失敗では差し替えず、入力を残して知らせる。
// - 差し替えた後は、誤りのある最初の欄か、足した行（autofocus）へフォーカスを移す。
(() => {
  const byId = id => document.getElementById(id);
  const form = () => byId("lending-form");
  function say(text) {
    const box = byId("lending-failure");
    box.textContent = text;
    box.hidden = text === "";
  }
  function relevant(event) { return event.detail.elt && event.detail.elt.closest && event.detail.elt.closest("#lending-form"); }

  // 差し替えの前にフォーカスのあった要素を、差し替えた後に探し直すための選択子
  let lastFocus = "";
  function selectorOf(el) {
    if (!el || !el.closest("#lending-form")) return "";
    if (el.id) return "#" + CSS.escape(el.id);
    if (el.name) return `[name="${CSS.escape(el.name)}"][value="${CSS.escape(el.value)}"]`;
    return "";
  }
  document.addEventListener("htmx:beforeRequest", event => {
    if (!relevant(event)) return;
    lastFocus = selectorOf(document.activeElement);
    say("");
    form().setAttribute("aria-busy", "true");
  });
  document.addEventListener("htmx:afterRequest", event => {
    if (!relevant(event)) return;
    const f = form();
    if (f) f.removeAttribute("aria-busy");
  });
  document.addEventListener("htmx:beforeSwap", event => {
    if (!relevant(event)) return;
    const text = event.detail.serverResponse || "";
    if (event.detail.shouldSwap && !text.includes('id="lending-form"')) {
      event.detail.shouldSwap = false;
      say("画面を更新できませんでした。ログインの期限が切れたかもしれません。入力は残っています。別のタブでログインしてから、もう一度押してください。");
      byId("lending-failure").focus();
    }
  });
  let swapped = false;
  document.addEventListener("htmx:afterSwap", event => {
    if (relevant(event) || (event.detail.target && event.detail.target.id === "lending-form")) swapped = true;
  });
  document.addEventListener("htmx:afterSettle", () => {
    if (!swapped || !form()) return;
    swapped = false;
    const invalid = form().querySelector("[aria-invalid=true]");
    const target = invalid || form().querySelector("[autofocus]") || form().querySelector("[role=status], .alert") ||
      (lastFocus && form().querySelector(lastFocus));
    if (target) {
      if (!target.matches("input, select, textarea, button, a[href]")) target.setAttribute("tabindex", "-1");
      target.focus();
    }
  });
  for (const name of ["htmx:sendError", "htmx:timeout", "htmx:responseError"]) {
    document.addEventListener(name, event => {
      if (!relevant(event)) return;
      say("送れませんでした。通信を確かめて、もう一度「貸し出す」を押してください。入力は残っています。");
      byId("lending-failure").focus();
    });
  }
})();
