package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/page"
)

func renderComponent(t *testing.T, body string, data any) string {
	t.Helper()
	fsys := fstest.MapFS{"page.html": {Data: []byte(`{{define "page"}}` + body + `{{end}}`)}}
	tmpl, err := ParseWithComponents(fsys, "page.html")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, "page", data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestComponents_NoticeAndError(t *testing.T) {
	if got := renderComponent(t, `{{template "notice" .}}{{template "error" .}}`, ""); strings.TrimSpace(got) != "" {
		t.Fatalf("empty messages must render nothing: %q", got)
	}
	got := renderComponent(t, `{{template "notice" .}}|{{template "error" .}}`, "<b>保存</b>")
	if !strings.Contains(got, `role="status">&lt;b&gt;保存&lt;/b&gt;</p>`) || !strings.Contains(got, `role="alert">&lt;b&gt;保存&lt;/b&gt;</p>`) {
		t.Fatalf("messages must be escaped and announced: %s", got)
	}
}

func TestComponents_Pagination(t *testing.T) {
	p := page.Page{Number: 2, Prev: 1, Next: 3, Base: "/news", Label: "ページ送り", PrevText: "前へ", NextText: "次へ"}
	got := renderComponent(t, `{{template "pagination" .}}`, p)
	for _, want := range []string{`<nav class="pagination" aria-label="ページ送り">`, `href="/news?page=1" rel="prev">前へ</a>`, `href="/news?page=3" rel="next">次へ</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if got := renderComponent(t, `{{template "pagination" .}}`, page.Page{Number: 1}); strings.TrimSpace(got) != "" {
		t.Fatalf("a single page must render nothing: %q", got)
	}
}

func TestComponents_Field(t *testing.T) {
	// 説明もエラーも無い1行の欄
	got := renderComponent(t, `{{template "field" .}}`, form.Field{ID: "name", Name: "name", Label: "名前"})
	if !strings.Contains(got, `<label for="name">名前</label>`) || !strings.Contains(got, `<input type="text" id="name" name="name" value="">`) {
		t.Fatalf("plain field: %s", got)
	}

	// 説明・エラー・必須・文字数のある欄。説明とエラーを入力欄に関連付ける
	f := form.Field{ID: "title", Name: "title", Label: "タイトル", Hint: "1〜200文字", Error: "入力してください", Value: `"><script>`, MaxLength: 200, Required: true}
	got = renderComponent(t, `{{template "field" .}}`, f)
	for _, want := range []string{
		`（必須）`,
		`<p class="field-hint" id="title-hint">1〜200文字</p>`,
		`<p class="field-error" id="title-error">入力してください</p>`,
		`maxlength="200" required aria-describedby="title-hint title-error" aria-invalid="true">`,
		`value="&#34;&gt;&lt;script&gt;"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}

	// 複数行・型の指定
	got = renderComponent(t, `{{template "field" .}}`, form.Field{ID: "body", Name: "body", Label: "本文", Rows: 5, Value: "</textarea>"})
	if !strings.Contains(got, `<textarea id="body" name="body" rows="5">&lt;/textarea&gt;</textarea>`) {
		t.Fatalf("textarea: %s", got)
	}
	got = renderComponent(t, `{{template "field" .}}`, form.Field{ID: "at", Name: "at", Label: "日時", Type: "datetime-local"})
	if !strings.Contains(got, `type="datetime-local"`) {
		t.Fatalf("type: %s", got)
	}
}

func TestComponents_FieldSelectHiddenReadonly(t *testing.T) {
	f := form.Field{ID: "cat", Name: "category", Label: "カテゴリ", Hint: "任意", Options: []form.Option{{Value: "", Label: "未分類"}, {Value: "2", Label: "<b>住宅</b>", Selected: true}}}
	got := renderComponent(t, `{{template "field" .}}`, f)
	for _, want := range []string{`<label for="cat">カテゴリ</label>`, `<select id="cat" name="category" aria-describedby="cat-hint">`, `<option value="">未分類</option>`, `<option value="2" selected>&lt;b&gt;住宅&lt;/b&gt;</option>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	got = renderComponent(t, `{{template "field" .}}`, form.Field{ID: "label-1", Name: "label", Label: "端末名", LabelHidden: true})
	if !strings.Contains(got, `<label for="label-1" class="visually-hidden">端末名</label>`) {
		t.Fatalf("hidden label: %s", got)
	}
	got = renderComponent(t, `{{template "field" .}}`, form.Field{ID: "reset", Name: "reset", Label: "削除してから発行する", Type: "checkbox", Hint: "紛失時", Checked: true})
	if !strings.Contains(got, `<label class="choice"><input type="checkbox" id="reset" name="reset" value="1" checked aria-describedby="reset-hint"> 削除してから発行する</label>`) {
		t.Fatalf("checkbox: %s", got)
	}
	got = renderComponent(t, `{{template "field" .}}`, form.Field{ID: "url", Name: "url", Label: "登録URL", Value: "https://example.com/#t", Readonly: true})
	if !strings.Contains(got, `value="https://example.com/#t" readonly>`) {
		t.Fatalf("readonly: %s", got)
	}
}

// 「（必須）」と「（任意）」は同じ見た目で、両方を指定したら必須が優先すること。
func TestComponents_FieldMarks(t *testing.T) {
	got := renderComponent(t, `{{template "field" .}}`, form.Field{ID: "n", Name: "n", Label: "お名前", Optional: true})
	if !strings.Contains(got, `お名前<span class="field-mark">（任意）</span></label>`) {
		t.Fatalf("任意: %s", got)
	}
	got = renderComponent(t, `{{template "field" .}}`, form.Field{ID: "n", Name: "n", Label: "お名前", Optional: true, Required: true})
	if !strings.Contains(got, `お名前<span class="field-mark">（必須）</span></label>`) || strings.Contains(got, "（任意）") {
		t.Fatalf("必須が優先: %s", got)
	}
}

func TestComponents_Choices(t *testing.T) {
	c := form.Choices{ID: "role", Name: "role", Legend: "ロール", Hint: "必要な人に限る", Error: "選んでください", Required: true, Options: []form.Option{{Value: "site_admin", Label: "メンバー"}, {Value: "admin", Label: "<i>管理者</i>", Selected: true}}}
	got := renderComponent(t, `{{template "choices" .}}`, c)
	for _, want := range []string{
		`<fieldset class="form-group choices" aria-describedby="role-hint role-error">`,
		`<legend>ロール<span class="field-mark">（必須）</span></legend>`,
		`<p class="field-error" id="role-error">選んでください</p>`,
		// 最初の選択肢だけに組の ID を付ける（誤りの一覧のリンクの先）
		`<label class="choice"><input type="radio" id="role" name="role" value="site_admin" required> メンバー</label>`,
		`<label class="choice"><input type="radio" name="role" value="admin" checked required> &lt;i&gt;管理者&lt;/i&gt;</label>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	c.Multiple, c.Error, c.Inline = true, "", true
	if got := renderComponent(t, `{{template "choices" .}}`, c); !strings.Contains(got, `type="checkbox" id="role" name="role" value="site_admin">`) || !strings.Contains(got, `class="form-group choices choices-inline"`) {
		t.Fatalf("inline checkbox group: %s", got)
	}
	// 誤りのもとの選択肢にだけ印を付ける（ほかの選択肢には付けない）
	c.Error = "東京都は「関東」に入っています。"
	c.Options = []form.Option{{Value: "13", Label: "東京都", Selected: true, Invalid: true}, {Value: "14", Label: "神奈川県"}}
	got = renderComponent(t, `{{template "choices" .}}`, c)
	if !strings.Contains(got, `value="13" checked aria-invalid="true">`) || strings.Contains(got, `value="14" aria-invalid`) {
		t.Fatalf("invalid option: %s", got)
	}
	c.Options, c.Empty = nil, "選べるものはありません。"
	if got := renderComponent(t, `{{template "choices" .}}`, c); !strings.Contains(got, `<p>選べるものはありません。</p>`) {
		t.Fatalf("empty: %s", got)
	}
}

func TestComponents_ConfirmActions(t *testing.T) {
	got := renderComponent(t, `{{template "confirm-actions" .}}`, form.Confirm{Action: "/admin/x/1/delete", Back: "/admin/x/1", CSRFToken: `t"ok`})
	for _, want := range []string{
		`<form method="post" action="/admin/x/1/delete" class="inline-form">`,
		`<input type="hidden" name="csrf_token" value="t&#34;ok">`,
		`<button type="submit" class="btn btn-danger">削除する</button>`,
		`<a href="/admin/x/1" class="btn btn-secondary">削除せずに戻る</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if got := renderComponent(t, `{{template "confirm-actions" .}}`, form.Confirm{Submit: "停止する"}); !strings.Contains(got, ">停止する</button>") {
		t.Fatalf("submit label: %s", got)
	}
	// 削除でない取り消せない操作: 主操作のボタン、戻るの文言、エスケープした隠しの値
	got = renderComponent(t, `{{template "confirm-actions" .}}`, form.Confirm{Action: "/admin/x/1/line", Back: "/admin/x/1", Submit: "送る", BackText: "送らずに戻る", Primary: true,
		Hidden: []form.Hidden{{Name: "digest", Value: `a"b`}}})
	for _, want := range []string{
		`<input type="hidden" name="digest" value="a&#34;b">`,
		`<button type="submit" class="btn btn-primary">送る</button>`,
		`<a href="/admin/x/1" class="btn btn-secondary">送らずに戻る</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "btn-danger") {
		t.Errorf("primary confirm must not use btn-danger: %s", got)
	}
}

func TestComponents_PostButton(t *testing.T) {
	out := renderComponent(t, `{{template "post-button" .}}`, form.NewPostButton("/admin/x/1/publish", "tok", "公開する"))
	for _, want := range []string{`<form method="post" action="/admin/x/1/publish" class="inline-form">`, `name="csrf_token" value="tok"`, `class="btn btn-secondary">公開する</button>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "visually-hidden") || strings.Count(out, "<input") != 1 {
		t.Errorf("optional parts must not appear by default: %s", out)
	}

	out = renderComponent(t, `{{template "post-button" .}}`, form.NewPostButton("/x", "tok", "有効にする", form.PrimaryButton(), form.HiddenInput("confirmed", "1"), form.HiddenInput("version", int64(7)), form.RowName("見本")))
	for _, want := range []string{`class="btn btn-primary"`, `name="confirmed" value="1"`, `name="version" value="7"`, `<span class="visually-hidden">（見本）</span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}

	out = renderComponent(t, `{{template "post-button" .}}`, form.NewPostButton("/x", `"><script>`, `<b>`, form.RowName("<i>"), form.HiddenInput("k", `"><s>`)))
	for _, bad := range []string{"<script>", "<b>", "<i>", "<s>"} {
		if strings.Contains(out, bad) {
			t.Errorf("%s was not escaped: %s", bad, out)
		}
	}
}

func TestComponents_PublishActions(t *testing.T) {
	out := renderComponent(t, `{{template "publish-actions" .}}`, form.PublishActions{
		Toggle:     form.NewPostButton("/admin/x/1/publish", "tok", "公開する", form.PrimaryButton()),
		DeleteHref: "/admin/x/1/delete",
	})
	for _, want := range []string{
		"<h2>公開と削除</h2>",
		"編集中の内容は、先に保存してください。",
		`action="/admin/x/1/publish"`, `class="btn btn-primary">公開する</button>`, `name="csrf_token" value="tok"`,
		`<a href="/admin/x/1/delete" class="btn btn-danger">削除する</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Index(out, "<p>") > strings.Index(out, "action-bar") {
		t.Errorf("the note must come before the buttons: %s", out)
	}
}

func TestComponents_Combobox(t *testing.T) {
	field := form.Combobox{ID: "tags", Name: "tag", Label: "タグ<b>", Hint: "20個まで", Limit: 20, Options: []form.Option{
		{Value: "1", Label: "設計"}, {Value: "2 x", Label: "<script>", Selected: true},
	}}
	got := renderComponent(t, `{{template "combobox" .}}`, field)
	for _, want := range []string{
		`data-combobox data-limit="20"`,
		// JSなし用: 全候補のチェックボックスと選択状態
		`<fieldset class="form-group choices" data-combobox-fallback aria-describedby="tags-hint">`, `<legend>タグ&lt;b&gt;</legend>`,
		`<label class="choice"><input type="checkbox" name="tag" value="1"> 設計`, `<input type="checkbox" name="tag" value="2 x" checked> &lt;script&gt;`,
		// JSあり用: 最初は隠し、ARIAの関連付けを持つ
		`role="group" aria-labelledby="tags-title" data-combobox-ui hidden`,
		`<label for="tags-input">タグ&lt;b&gt;を追加</label>`,
		`id="tags-input" role="combobox" aria-autocomplete="list" aria-controls="tags-list" aria-expanded="false" aria-describedby="tags-input-hint"`,
		`id="tags-list" role="listbox"`, `aria-multiselectable="true" hidden`,
		// 候補のidは値ではなく連番
		`id="tags-option-0" role="option" aria-selected="false" data-label="設計"`, `id="tags-option-1" role="option" aria-selected="false" data-label="&lt;script&gt;"`,
		`role="status" aria-live="polite"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("combobox missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<script>") || strings.Contains(got, "<b>") {
		t.Fatalf("combobox must escape labels: %s", got)
	}
	empty := renderComponent(t, `{{template "combobox" .}}`, form.Combobox{ID: "x", Name: "tag", Label: "タグ"})
	if !strings.Contains(empty, "候補はまだありません。") || strings.Contains(empty, "aria-describedby=\"x-hint\"") {
		t.Fatalf("empty combobox: %s", empty)
	}
}

func TestAllowScripts(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { AllowScripts(w) }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if got := w.Header().Get("Content-Security-Policy"); got != strings.Replace(defaultCSP, "script-src 'none'", "script-src 'self'", 1) || got != scriptCSP {
		t.Fatalf("AllowScripts must change only script-src: %q", got)
	}
	// 機能が独自に設定したCSPは変えない。
	w = httptest.NewRecorder()
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	AllowScripts(w)
	if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
		t.Fatalf("custom CSP changed: %q", got)
	}
}

// TestAllowFormAction は、form-action だけに足したオリジンが入り、ほかの指令と、独自のCSP・不正な値では変わらないことを確かめます
// （物販のカートの画面の例外。docs/plans/shop/design.md の DD-10 の G-10、TC-190）。
func TestAllowFormAction(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { AllowFormAction(w, "https://checkout.stripe.com") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	want := strings.Replace(defaultCSP, "form-action 'self';", "form-action 'self' https://checkout.stripe.com;", 1)
	if got := w.Header().Get("Content-Security-Policy"); got != want || got == defaultCSP {
		t.Fatalf("AllowFormAction must change only form-action: %q", got)
	}
	for _, bad := range []string{"http://checkout.stripe.com", "https://a.example; script-src *", "https://a.example 'unsafe-inline'"} {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Security-Policy", defaultCSP)
		AllowFormAction(w, bad)
		if got := w.Header().Get("Content-Security-Policy"); got != defaultCSP {
			t.Errorf("%q changed the CSP: %q", bad, got)
		}
	}
	w = httptest.NewRecorder()
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	AllowFormAction(w, "https://checkout.stripe.com")
	if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
		t.Fatalf("custom CSP changed: %q", got)
	}
	// 自サイトのJSを許した応答（カートの画面は htmx を読み込む。TASK-22）でも、form-action だけを足す。順はどちらでもよい
	for _, order := range []string{"scripts first", "form-action first"} {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Security-Policy", defaultCSP)
		if order == "scripts first" {
			AllowScripts(w)
			AllowFormAction(w, "https://checkout.stripe.com")
		} else {
			AllowFormAction(w, "https://checkout.stripe.com")
			AllowScripts(w)
		}
		want := strings.Replace(scriptCSP, "form-action 'self';", "form-action 'self' https://checkout.stripe.com;", 1)
		if got := w.Header().Get("Content-Security-Policy"); got != want {
			t.Errorf("%s: %q, want %q", order, got, want)
		}
	}
}

// TestPartScripts_NoUnsafeAPIs は、部品のJSがHTMLの文字列化・eval・通信・保存・インラインstyle・クリップボードの読み取りを使わないことを検査します。
func TestPartScripts_NoUnsafeAPIs(t *testing.T) {
	for _, name := range []string{"combobox.js", "copy.js"} {
		body, err := fs.ReadFile(contentFS, "static/js/"+name)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{".innerHTML", ".outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "setTimeout(\"", "fetch(", "XMLHttpRequest", "WebSocket", "localStorage", "sessionStorage", "indexedDB", "document.cookie", ".style", ".submit(", "location", "clipboard.read"} {
			if strings.Contains(string(body), forbidden) {
				t.Fatalf("%s uses %s", name, forbidden)
			}
		}
	}
}

func TestComponents_Paragraphs(t *testing.T) {
	got := renderComponent(t, `{{template "paragraphs" .}}`, form.Paragraphs("一行目\n<b>二行目</b>\n\n二段落目"))
	if got != `<div class="text-body"><p>一行目<br>&lt;b&gt;二行目&lt;/b&gt;</p><p>二段落目</p></div>` {
		t.Fatalf("paragraphs: %s", got)
	}
}

func TestComponents_DateTime(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := renderComponent(t, `{{template "datetime" .}}`, at); got != `<time datetime="2026-01-02T03:04">2026年1月2日 03:04</time>` {
		t.Fatalf("datetime: %s", got)
	}
	if got := renderComponent(t, `{{template "date" .}}`, at); got != `<time datetime="2026-01-02">2026年1月2日</time>` {
		t.Fatalf("date: %s", got)
	}
}
