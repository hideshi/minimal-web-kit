// 試作 E3（experiment/lending-solid のブランチだけ。main には入れない）。
// サーバーが描いた貸出の記録のフォームを読み取り、Solid の画面に置き換える。JSが動かないときは、元のフォームのまま。
// 送信は fetch で行い、サーバーは JSON で答える（features/lending/solid.go）。
import { createMemo, createStore, flush, For, Show } from "solid-js";
import { render } from "@solidjs/web";

const MAX_LINES = 20;
const DUPLICATE = "同じ備品をほかの行でも選んでいます。";
const LOST =
  "送信の結果を受け取れませんでした。入力は残っています。通信が戻ったら、もう一度「貸し出す」を押してください（記録済みなら、そう案内します）。";

function readPage(form) {
  const options = (select) => [...select.options].map((o) => ({ value: o.value, label: o.textContent }));
  const selects = [...form.querySelectorAll('select[name="item"]')];
  const items = [];
  const seen = new Set();
  for (const s of selects) {
    for (const o of options(s)) {
      if (o.value !== "" && !seen.has(o.value)) {
        seen.add(o.value);
        items.push(o);
      }
    }
  }
  const borrower = form.querySelector("#lending-borrower");
  return {
    action: form.getAttribute("action"),
    csrf: form.querySelector('input[name="csrf_token"]').value,
    borrower: borrower ? { options: options(borrower), value: borrower.value } : null,
    due: form.querySelector("#lending-due").value,
    query: form.querySelector("#lending-q").value,
    items,
    lines: selects.map((s) => s.value),
  };
}

function described(id, hint, error) {
  const ids = [hint ? `${id}-hint` : "", error ? `${id}-error` : ""].filter((s) => s !== "");
  return ids.length ? ids.join(" ") : undefined;
}

function start(form) {
  const init = readPage(form);
  let nextKey = 0;
  const NONE = { value: "", label: "選ばない" };
  const [state, setState] = createStore({
    borrower: init.borrower ? init.borrower.value : "",
    due: init.due,
    query: init.query,
    lines: init.lines.map((item) => ({ key: nextKey++, item })),
    fields: {},
    rows: {},
    failure: "",
    topError: "",
    recorded: 0,
    sending: false,
  });
  let root;

  const duplicates = createMemo(() => {
    const first = new Map();
    const dup = new Set();
    for (const l of state.lines) {
      if (l.item === "") continue;
      if (first.has(l.item)) dup.add(l.key);
      else first.set(l.item, l.key);
    }
    return dup;
  });
  const chosen = createMemo(() => state.lines.filter((l) => l.item !== "").length);
  const candidates = createMemo(() => {
    const q = state.query.trim().toLowerCase();
    return q === "" ? init.items : init.items.filter((o) => o.label.toLowerCase().includes(q));
  });
  const rowError = (key) => (duplicates().has(key) ? DUPLICATE : state.rows[key] ? state.rows[key].error : "");
  const rowRecent = (key) => (state.rows[key] ? state.rows[key].recent : 0);
  const rowOptions = (item) => {
    const list = candidates();
    if (item === "" || list.some((o) => o.value === item)) return [NONE, ...list];
    const kept = init.items.find((o) => o.value === item) || { value: item, label: "選び直してください" };
    return [NONE, ...list, kept];
  };

  const focusLater = (find) => {
    flush();
    const el = find();
    if (el) el.focus();
  };
  const focusFirstInvalid = () => focusLater(() => root.querySelector('[aria-invalid="true"]'));

  const setItem = (key, value) =>
    setState((s) => {
      const line = s.lines.find((l) => l.key === key);
      line.item = value;
      delete s.rows[key];
    });

  const addLine = () => {
    if (state.lines.length >= MAX_LINES) return;
    const n = state.lines.length + 1;
    setState((s) => {
      s.lines.push({ key: nextKey++, item: "" });
    });
    focusLater(() => document.getElementById(`line-${n}-item`));
  };

  const fail = (message) => {
    setState((s) => {
      s.failure = message;
      s.sending = false;
    });
    focusLater(() => document.getElementById("lending-failure"));
  };

  const submit = async (e) => {
    e.preventDefault();
    if (state.sending) return; // 送信中の2回目は送らない
    setState((s) => {
      s.failure = "";
      s.topError = "";
      s.recorded = 0;
    });
    flush();
    if (duplicates().size > 0) {
      focusFirstInvalid();
      return;
    }
    const keys = state.lines.map((l) => l.key);
    const body = new URLSearchParams();
    body.set("csrf_token", init.csrf);
    if (init.borrower) body.set("borrower", state.borrower);
    body.set("due_date", state.due);
    for (const l of state.lines) body.append("item", l.item);
    body.set("q", state.query);
    setState((s) => {
      s.sending = true;
    });
    let res;
    let reply = null;
    try {
      res = await fetch(init.action, {
        method: "POST",
        body,
        headers: { "X-Lending-Client": "solid" },
        credentials: "same-origin",
        redirect: "error", // ログインの期限切れの転送も、失敗として入力を残す
      });
      if ((res.headers.get("Content-Type") || "").startsWith("application/json")) reply = await res.json();
    } catch {
      fail(LOST);
      return;
    }
    if (reply === null) {
      const text = res.status === 409 ? (await res.text().catch(() => "")).trim() : "";
      fail(text || `記録できませんでした（${res.status}）。入力は残っています。`);
      return;
    }
    if (reply.location) {
      location.assign(reply.location);
      return;
    }
    setState((s) => {
      s.sending = false;
      s.fields = reply.fields || {};
      s.rows = {};
      for (const [i, note] of Object.entries(reply.rows || {})) {
        const key = keys[Number(i)];
        if (key !== undefined) s.rows[key] = note;
      }
      s.topError = reply.error || "";
      s.recorded = reply.recorded || 0;
    });
    if (reply.recorded) focusLater(() => document.getElementById("lending-recorded"));
    else if (reply.error) focusLater(() => document.getElementById("lending-top-error"));
    else focusFirstInvalid();
  };

  const App = () => (
    <div ref={(el) => (root = el)}>
      <Show when={state.topError}>
        <p class="alert alert-warning" role="alert" tabindex="-1" id="lending-top-error">
          {state.topError}
        </p>
      </Show>
      <p class="alert alert-warning" role="alert" tabindex="-1" id="lending-failure" hidden={state.failure === ""}>
        {state.failure}
      </p>
      <Show when={state.recorded}>
        {(id) => (
          <p class="alert alert-info" role="status" tabindex="-1" id="lending-recorded">
            この貸出は記録済みです。新しくは記録していません。
            <a href={`/admin/lending/${id()}`}>記録した貸出 {id()} を開く</a>
          </p>
        )}
      </Show>
      <form method="post" action={init.action} class="card" id="lending-form" onSubmit={submit}>
        <button type="submit" class="btn btn-primary">
          貸し出す
        </button>
        <Show when={init.borrower}>
          <div class="form-group">
            <label for="lending-borrower">
              借りる人<span class="field-mark">（必須）</span>
            </label>
            <Show when={state.fields.borrower}>
              <p class="field-error" id="lending-borrower-error">
                {state.fields.borrower}
              </p>
            </Show>
            <select
              id="lending-borrower"
              name="borrower"
              required
              aria-describedby={described("lending-borrower", "", state.fields.borrower)}
              aria-invalid={state.fields.borrower ? "true" : undefined}
              onChange={(e) => {
                const v = e.currentTarget.value;
                setState((s) => {
                  s.borrower = v;
                  delete s.fields.borrower;
                });
              }}
            >
              <For each={init.borrower.options}>
                {(o) => (
                  <option value={o.value} selected={o.value === state.borrower}>
                    {o.label}
                  </option>
                )}
              </For>
            </select>
          </div>
        </Show>
        <div class="form-group">
          <label for="lending-due">
            返却の予定日<span class="field-mark">（必須）</span>
          </label>
          <p class="field-hint" id="lending-due-hint">
            今日以降の日付。
          </p>
          <Show when={state.fields.due}>
            <p class="field-error" id="lending-due-error">
              {state.fields.due}
            </p>
          </Show>
          <input
            type="date"
            id="lending-due"
            name="due_date"
            required
            value={state.due}
            aria-describedby={described("lending-due", true, state.fields.due)}
            aria-invalid={state.fields.due ? "true" : undefined}
            onInput={(e) => {
              const v = e.currentTarget.value;
              setState((s) => {
                s.due = v;
                delete s.fields.due;
              });
            }}
          />
        </div>
        <div class="form-group">
          <label for="lending-q">
            備品を絞り込む語<span class="field-mark">（任意）</span>
          </label>
          <p class="field-hint" id="lending-q-hint">
            名前か管理番号の一部。入力すると、各行の候補をすぐに絞ります。選んだ備品は残ります。
          </p>
          <input
            type="text"
            id="lending-q"
            name="q"
            maxlength="100"
            value={state.query}
            aria-describedby="lending-q-hint"
            onInput={(e) => {
              const v = e.currentTarget.value;
              setState((s) => {
                s.query = v;
              });
            }}
          />
        </div>
        <div class="table-container">
          <table>
            <caption class="admin-caption">貸し出す備品（1行に1台。選ばない行は無視します。20行まで）</caption>
            <thead>
              <tr>
                <th scope="col">行</th>
                <th scope="col">備品</th>
              </tr>
            </thead>
            <tbody>
              <For each={state.lines}>
                {(line, i) => (
                  <tr id={`line-${i() + 1}`}>
                    <th scope="row">{i() + 1}</th>
                    <td>
                      <div class="form-group">
                        <label for={`line-${i() + 1}-item`} class="visually-hidden">
                          {i() + 1}行目の備品
                        </label>
                        <Show when={rowError(line.key)}>
                          <p class="field-error" id={`line-${i() + 1}-item-error`}>
                            {rowError(line.key)}
                          </p>
                        </Show>
                        <select
                          id={`line-${i() + 1}-item`}
                          name="item"
                          aria-describedby={described(`line-${i() + 1}-item`, "", rowError(line.key))}
                          aria-invalid={rowError(line.key) ? "true" : undefined}
                          onChange={(e) => setItem(line.key, e.currentTarget.value)}
                        >
                          <For each={rowOptions(line.item)}>
                            {(o) => (
                              <option value={o.value} selected={o.value === line.item}>
                                {o.label}
                              </option>
                            )}
                          </For>
                        </select>
                      </div>
                      <Show when={rowRecent(line.key)}>
                        {(id) => (
                          <p class="field-hint">
                            <a href={`/admin/lending/${id()}`}>直前に記録した貸出 {id()} にあります</a>
                          </p>
                        )}
                      </Show>
                    </td>
                  </tr>
                )}
              </For>
            </tbody>
          </table>
        </div>
        <p class="field-hint" id="lending-count" role="status">
          選んだ備品: {chosen()}台（{MAX_LINES}台まで）
        </p>
        <div class="action-bar">
          <Show when={state.lines.length < MAX_LINES}>
            <button type="button" class="btn btn-secondary" id="lending-add" onClick={addLine}>
              行を足す
            </button>
          </Show>
        </div>
      </form>
    </div>
  );

  const mount = document.createElement("div");
  mount.id = "lending-app";
  form.replaceWith(mount);
  render(() => <App />, mount);
}

const form = document.getElementById("lending-form");
if (form) start(form);
