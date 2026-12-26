package test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var inlineEventHandlerPattern = regexp.MustCompile(`(?i)\bon[a-z]+\s*=`)

// approvedScriptTag は、利用者が承認したWebAuthn用JavaScriptの読み込み方です（AGENTS.mdの承認境界#4）。
const approvedScriptTag = `<script src="/admin/static/webauthn.js" defer></script>`

// allowedScriptTemplates は approvedScriptTag を含められる、管理者認証の画面のテンプレートです。
var allowedScriptTemplates = map[string]bool{
	"admin_setup.html":    true,
	"admin_login.html":    true,
	"admin_passkeys.html": true,
}

// TestJavaScript_OnlyApprovedFile は、リポジトリ内のJavaScriptが承認済みのファイルだけであることを検証します。
func TestJavaScript_OnlyApprovedFile(t *testing.T) {
	var found []string
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// 作業用のディレクトリだけを名前で読み飛ばす（.worktrees は別の作業ツリー）。
		// static/* の埋め込みは _ や . で始まるディレクトリも含むため、それらは読み飛ばさない
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".worktrees" || d.Name() == "bin" || d.Name() == "data") {
			return filepath.SkipDir
		}
		if !d.IsDir() && (strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs")) {
			found = append(found, filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	approved := []string{"../features/auth/static/webauthn.js", "../features/catalog/static/catalog.js", "../features/lending/static/lending.js",
		"../internal/web/static/js/analytics.js", "../internal/web/static/js/combobox.js", "../internal/web/static/js/copy.js", "../internal/web/static/js/htmx.min.js"}
	if !slices.Equal(found, approved) {
		t.Fatalf("only explicitly approved auth/catalog JavaScript is allowed, found %v", found)
	}
}

// TestTemplates_NoSecIDs は、キットのテンプレートの id が sec- で始まらないことを検証します。固定ページの本文の見出しの飛び先は
// sec-名前 の id になるので、公開のレイアウト・管理画面のプレビュー（編集のフォームと同じ文書）・共通の部品の id と重ならないためです。
// 不変条件: PAGES-INV-19
func TestTemplates_NoSecIDs(t *testing.T) {
	files, _ := filepath.Glob("../internal/web/views/*.html")
	featureFiles, _ := featureViews()
	id := regexp.MustCompile(`\bid="\s*sec-|\bid="\{\{[^}]*\}\}sec-`)
	checked := 0
	for _, file := range append(files, featureFiles...) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		if id.Match(b) {
			t.Errorf("%s uses an id starting with sec-, which is reserved for heading anchors in page bodies", file)
		}
	}
	if checked == 0 {
		t.Fatal("no templates checked")
	}
}

// TestTemplate_StaticAssetsUseAsset は、同梱のテンプレートが /static/ を直接書かず、版付きの URL（共通部品 static-head か
// {{asset "..."}}）で読み込むことを検証します。直接書くと、CSS を更新しても古い版がキャッシュに残るためです。
func TestTemplate_StaticAssetsUseAsset(t *testing.T) {
	files, _ := filepath.Glob("../internal/web/views/*.html")
	featureFiles, _ := featureViews()
	direct := regexp.MustCompile(`(?:href|src)="/static/`)
	for _, file := range append(files, featureFiles...) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if direct.Match(b) {
			t.Errorf("%s loads /static/ directly; use {{template \"static-head\"}} or {{asset \"...\"}}", file)
		}
	}
}

// htmxScreens は、htmx を読み込んでよい画面のテンプレートと、その画面のつなぎのJSです（AGENTS.md のコア原則3）。
// 足すのは承認境界4・5に当たる。
var htmxScreens = map[string][]string{
	"../features/catalog/views/list.html":      {`<script src="{{.CatalogScriptURL}}" defer></script>`},
	"../features/lending/views/slip_form.html": {`<script src="{{.LendingScriptURL}}" defer></script>`},
	// 物販のカート（TASK-22。Q-45 で承認）。つなぎのJSは持たない（htmx の属性だけで差し替える）
	"../features/shop/views/cart.html": {},
}

const htmxScriptTag = `<script src="{{asset "js/htmx.min.js"}}" defer></script>`

// TestHTMX_SafeConfiguration は、htmx を読み込む全部の画面が、<meta name="htmx-config"> で
// eval・応答の script の評価・スタイルの挿入・ほかのオリジンへの要求を止め、履歴の HTML を保存しないことを確かめます。
func TestHTMX_SafeConfiguration(t *testing.T) {
	files, _ := featureViews()
	core, _ := filepath.Glob("../internal/web/views/*.html")
	found := 0
	for _, file := range append(core, files...) {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "js/htmx.min.js") {
			continue
		}
		found++
		if _, ok := htmxScreens[filepath.ToSlash(file)]; !ok {
			t.Errorf("%s loads htmx but is not an approved screen", file)
		}
		match := regexp.MustCompile(`name="htmx-config" content='([^']+)'`).FindSubmatch(content)
		if match == nil {
			t.Errorf("%s: no htmx-config meta", file)
			continue
		}
		var config map[string]any
		if err := json.Unmarshal(match[1], &config); err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		for _, key := range []string{"allowEval", "allowScriptTags", "includeIndicatorStyles"} {
			if config[key] != false {
				t.Errorf("%s: %s must be false", file, key)
			}
		}
		if config["selfRequestsOnly"] != true {
			t.Errorf("%s: selfRequestsOnly must be true", file)
		}
		if config["historyEnabled"] != false && config["historyCacheSize"] != float64(0) {
			t.Errorf("%s: history HTML must not be stored (historyEnabled false or historyCacheSize 0)", file)
		}
		if settle, _ := config["attributesToSettle"].([]any); len(settle) != 1 || settle[0] != "class" {
			t.Errorf("%s: attributesToSettle must be [class] (no style copying)", file)
		}
	}
	if found != len(htmxScreens) {
		t.Errorf("htmx screens: found %d, approved %d", found, len(htmxScreens))
	}
}

// TestTemplate_NoInlineStylesOrScripts は全HTMLテンプレートにインラインstyle属性、タグ、イベントハンドラがないことを検証します。
func TestTemplate_NoInlineStylesOrScripts(t *testing.T) {
	coreFiles, err := filepath.Glob("../internal/web/views/*.html")
	if err != nil {
		t.Fatalf("failed to find core templates: %v", err)
	}

	featureFiles, _ := featureViews()
	files := append(coreFiles, featureFiles...)

	if len(files) == 0 {
		t.Fatal("no template files found")
	}

	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("failed to read %s: %v", file, err)
		}
		str := string(content)

		if strings.Contains(str, "style=") {
			t.Errorf("Inline style attribute found in %s. Styles must be defined in style.css.", file)
		}
		if strings.Contains(str, "<style") {
			t.Errorf("<style> tag found in %s. Styles must be defined in style.css.", file)
		}
		// 承認済みの例外: 管理者認証の画面だけ、自サイトの webauthn.js を外部ファイルとして1つ読み込める。
		if allowedScriptTemplates[filepath.Base(file)] && strings.Contains(file, filepath.Join("features", "auth", "views")) {
			if strings.Count(str, "<script") != 1 || strings.Count(str, approvedScriptTag) != 1 {
				t.Errorf("%s may contain only %s", file, approvedScriptTag)
			}
		} else if filepath.ToSlash(file) == "../features/catalog/views/admin_form.html" {
			// 承認済みの例外: 項目の作成・編集画面だけ、Coreの部品 combobox.js を1つ読み込める（版付きの URL）。
			tag := `<script src="{{asset "js/combobox.js"}}" defer></script>`
			if strings.Count(str, "<script") != 1 || strings.Count(str, tag) != 1 {
				t.Errorf("%s may contain only %s", file, tag)
			}
		} else if filepath.ToSlash(file) == "../features/shop/views/admin_order.html" {
			// 承認済みの例外: 注文の詳細だけ、Coreの部品 copy.js を1つ読み込める
			tag := `<script src="{{asset "js/copy.js"}}" defer></script>`
			if strings.Count(str, "<script") != 1 || strings.Count(str, tag) != 1 {
				t.Errorf("%s may contain only %s", file, tag)
			}
		} else if tags, ok := htmxScreens[filepath.ToSlash(file)]; ok {
			// 承認済みの例外: htmx（Core の1本）と、その画面のつなぎのJSだけを読み込める
			for _, tag := range append([]string{htmxScriptTag}, tags...) {
				if strings.Count(str, tag) != 1 {
					t.Errorf("missing approved script in %s: %s", file, tag)
				}
				str = strings.ReplaceAll(str, tag, "")
			}
			if strings.Contains(str, "<script") {
				t.Errorf("unapproved script in %s", file)
			}
		} else if filepath.Base(file) == "components.html" {
			// 承認済みの例外: アクセス解析の部品だけ、自サイトの analytics.js を1つ読み込める
			tag := `<script src="{{asset "js/analytics.js"}}" data-ga4-id="{{.GA4ID}}" defer></script>`
			if strings.Count(str, "<script") != 1 || strings.Count(str, tag) != 1 {
				t.Errorf("%s may contain only %s", file, tag)
			}
		} else if strings.Contains(str, "<script") {
			t.Errorf("<script> tag found in %s. Inline scripts are prohibited for security and simplicity.", file)
		}
		if inlineEventHandlerPattern.MatchString(str) {
			t.Errorf("Inline event handler (on* attribute) found in %s. Inline event handlers violate CSP script-src 'self'. Use server-side links or pages instead.", file)
		}
		if strings.Contains(strings.ToLower(str), "javascript:") {
			t.Errorf("javascript: pseudo-protocol found in %s. Prohibited by CSP.", file)
		}
	}
}

// TestCSS_SingleFileAndNoImportant は、CSSが style.css 1本と、サイトが任意で置くテーマ theme.css だけであり、
// !important が使われていないことを検証します。機能の配るファイル（features/*/static/）にCSSを置くことも認めません。
func TestCSS_SingleFileAndNoImportant(t *testing.T) {
	var files []string
	for _, pattern := range []string{"../internal/web/static/*/*.css", "../internal/web/static/*.css", "../features/*/static/*.css", "../features/*/static/*/*.css"} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	allowed := map[string]bool{"../internal/web/static/css/style.css": true, "../internal/web/static/css/theme.css": true}
	if !slices.Contains(files, "../internal/web/static/css/style.css") {
		t.Error("internal/web/static/css/style.css must exist")
	}
	for _, f := range files {
		if !allowed[f] {
			t.Errorf("CSS must be style.css or the optional theme.css (AGENTS.md の承認境界4): %s", f)
			continue
		}
		content, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), "!important") {
			t.Errorf("!important found in %s. Avoid !important to keep CSS maintainable.", f)
		}
	}
}

var (
	cssCommentPattern = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssRootPattern    = regexp.MustCompile(`(?s)^\s*:root\s*\{([^{}]*)\}`)
	// cssAdminRootPattern は、管理画面の枠（admin-shell の <html class="admin-area">）だけの色の上書きです。
	cssAdminRootPattern = regexp.MustCompile(`(?s)^\s*:root\.admin-area\s*\{([^{}]*)\}`)
	cssVarDefPattern  = regexp.MustCompile(`(?m)^\s*(--[a-z0-9-]+)\s*:`)
	cssVarUsePattern  = regexp.MustCompile(`var\(\s*(--[a-z0-9-]+)\s*\)`)
	cssDeclPattern    = regexp.MustCompile(`([a-z-]+)\s*:\s*([^;{}]+)`)
	// 色の直書き。16進、色の関数、よく使う色の名前（transparent・currentColor は状態や継承の指定なので許す）
	cssColorLiteralPattern = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(|\b(white|black|red|green|blue|gray|grey|yellow|orange|silver|navy)\b`)
)

// TestCSS_ColorsOnlyInRoot は、style.css の色がすべて先頭の :root の変数を通っていることを検証します。
// 規則の中に色を直書きすると、theme.css で色を差し替えても、その箇所だけ元の色のまま残るためです（docs/plans/theme-plan.md 7.3）。
func TestCSS_ColorsOnlyInRoot(t *testing.T) {
	b, err := os.ReadFile("../internal/web/static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := cssCommentPattern.ReplaceAllString(string(b), "")
	m := cssRootPattern.FindStringSubmatchIndex(css)
	if m == nil {
		t.Fatal("style.css must start with a single :root { ... } block of variables")
	}
	defined := map[string]bool{}
	for _, d := range cssVarDefPattern.FindAllStringSubmatch(css[m[2]:m[3]], -1) {
		defined[d[1]] = true
	}
	rest := css[m[1]:]
	// 直後に、管理画面の色の上書き（:root.admin-area）を1つだけ置ける。:root にある --color-* だけを上書きする
	if a := cssAdminRootPattern.FindStringSubmatchIndex(rest); a != nil {
		block := rest[a[2]:a[3]]
		for _, d := range cssDeclPattern.FindAllStringSubmatch(block, -1) {
			if !strings.HasPrefix(d[1], "--color-") || !defined[d[1]] {
				t.Errorf("style.css :root.admin-area may override only --color-* variables of :root: %s", d[1])
			}
		}
		rest = rest[a[1]:]
	}
	if strings.Contains(rest, ":root") {
		t.Error("style.css must define variables only in the first :root block and the :root.admin-area block after it")
	}
	for _, d := range cssDeclPattern.FindAllStringSubmatch(rest, -1) {
		if strings.HasPrefix(d[1], "--") {
			// 変数を規則の中で定義し直すと、テーマで差し替えた値がその箇所だけ効かない
			t.Errorf("style.css: %s must be defined only in :root or :root.admin-area", d[1])
			continue
		}
		if strings.HasPrefix(d[1], "-") {
			continue
		}
		if lit := cssColorLiteralPattern.FindString(d[2]); lit != "" {
			t.Errorf("style.css: %s: %s uses a color literal %q; add a variable to :root instead", d[1], strings.TrimSpace(d[2]), lit)
		}
	}
	for _, u := range cssVarUsePattern.FindAllStringSubmatch(css, -1) {
		if !defined[u[1]] {
			t.Errorf("style.css uses var(%s), which is not defined in :root", u[1])
		}
	}
	if n := len(cssVarUsePattern.FindAllString(css, -1)); n != strings.Count(css, "var(") {
		t.Errorf("style.css: every var() must name one variable without a fallback (%d of %d)", n, strings.Count(css, "var("))
	}
}

// formControlExceptions は、入力欄を部品（field・choices・combobox）を使わずに直接書いてよいテンプレートと理由です。
var formControlExceptions = map[string]string{}

var thPattern = regexp.MustCompile(`<th[\s>]`)

// formControlTagExceptions は、ファイルの中で直接書いてよいタグだけを、理由つきで書きます（ファイル全体は例外にしない）。
var formControlTagExceptions = map[string][]string{
	// お問い合わせのスパム対策の見えない入力欄（ハニーポット）。部品の field は aria-hidden・tabindex を持たない（docs/plans/contact-plan.md 4.1）
	"../features/contact/views/contact.html": {
		`<label for="contact-trap">`,
		`<input type="text" id="contact-trap" name="{{.Trap}}" value="" tabindex="-1" autocomplete="off">`,
	},
}

var formControlPattern = regexp.MustCompile(`<(label|input|select|textarea)\b[^>]*>`)

// TestTemplate_FormControlsUseComponents は、機能のテンプレートが入力欄を直接書かず、共通の部品を使うことを検証します
// （docs/plans/admin-ui-standard-plan.md 6.1）。値を送るだけの hidden の入力は除きます。
func TestTemplate_FormControlsUseComponents(t *testing.T) {
	files, err := featureViews()
	if err != nil || len(files) == 0 {
		t.Fatal("no feature templates", err)
	}
	for _, f := range files {
		if _, ok := formControlExceptions[f]; ok {
			continue
		}
		allowed := formControlTagExceptions[f]
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range formControlPattern.FindAllString(string(raw), -1) {
			if strings.HasPrefix(m, "<input") && strings.Contains(m, `type="hidden"`) || slices.Contains(allowed, m) {
				continue
			}
			t.Errorf("%s: %s を直接書いている（field・choices 等の部品を使う。例外は formControlExceptions に理由つきで書く）", f, m)
		}
	}
}

// TestForm_OptionalMarkUsesField は、ラベルの文字に「（任意）」を直接書かず、form.Field の Optional を使うことを検証します。
// 直接書くと、部品が描く「（必須）」と見た目がそろいません。
func TestForm_OptionalMarkUsesField(t *testing.T) {
	files, err := filepath.Glob("../features/*/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no feature sources", err)
	}
	pattern := regexp.MustCompile(`Label:\s*"[^"]*（任意）`)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := pattern.Find(raw); m != nil {
			t.Errorf("%s: %s を直接書いている（Optional: true を使う）", f, m)
		}
	}
}

// TestTemplate_TablesHaveCaptionAndScope は、全テンプレートの表に caption と th の scope があることを検証します。
func TestTemplate_TablesHaveCaptionAndScope(t *testing.T) {
	core, _ := filepath.Glob("../internal/web/views/*.html")
	feature, _ := featureViews()
	for _, f := range append(core, feature...) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if n := strings.Count(src, "<table"); n != strings.Count(src, "<caption") {
			t.Errorf("%s: table %d 個に対して caption が %d 個", f, n, strings.Count(src, "<caption"))
		}
		if n := len(thPattern.FindAllString(src, -1)); n != strings.Count(src, "<th scope=") {
			t.Errorf("%s: scope の無い th がある", f)
		}
	}
}

// featureViews は、機能のテンプレートを返します（features/auth/oidcop のような入れ子の機能も含む）。
func featureViews() ([]string, error) {
	files, err := filepath.Glob("../features/*/views/*.html")
	if err != nil {
		return nil, err
	}
	nested, err := filepath.Glob("../features/*/*/views/*.html")
	return append(files, nested...), err
}

// allViews は、機能とCoreの全部のテンプレートを返します。
func allViews() ([]string, error) {
	files, err := featureViews()
	if err != nil {
		return nil, err
	}
	core, err := filepath.Glob("../internal/web/views/*.html")
	return append(files, core...), err
}

// TestTemplate_LayoutsUseShell は、同梱のレイアウトが自分で文書の骨組みを書かず、枠の部品を使うことを検証します。
// ヘッダー・フッター・スキップリンクを1か所で直せるようにします。
func TestTemplate_LayoutsUseShell(t *testing.T) {
	patterns := []string{"../internal/web/views/*layout.html"}
	for _, b := range collectBundles(t) { // 自作機能のレイアウトは、枠を使わなくてもよい
		patterns = append(patterns, "../features/"+b.dir+"/views/*layout.html")
	}
	var files []string
	for _, pattern := range patterns {
		matched, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matched...)
	}
	if len(files) < 4 {
		t.Fatalf("layouts not found: %v", files)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if problem := layoutProblem(string(raw)); problem != "" {
			t.Errorf("%s: %s", f, problem)
		}
	}
	for _, bad := range []string{`{{define "layout"}}<!DOCTYPE html>{{end}}`, `{{define "layout"}}<header></header>{{end}}`} {
		if layoutProblem(bad) == "" {
			t.Errorf("not detected: %s", bad)
		}
	}

	raw, err := os.ReadFile("../internal/web/views/components.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"public-shell", "admin-shell"} {
		_, body, ok := strings.Cut(string(raw), `{{define "`+shell+`"}}`)
		if !ok || !strings.Contains(body, `{{template "static-head"}}`) {
			t.Errorf("%s must load CSS and icons with {{template \"static-head\"}}", shell)
		}
	}
}

func layoutProblem(source string) string {
	if !strings.Contains(source, `{{template "public-shell" .}}`) && !strings.Contains(source, `{{template "admin-shell" .}}`) {
		return "レイアウトは public-shell か admin-shell を呼ぶ"
	}
	if strings.Contains(source, "<html") || strings.Contains(source, "<header") || strings.Contains(source, "<body") {
		return "骨組みは枠の部品に置く"
	}
	return ""
}

// TestTemplate_SingleButtonFormsUseComponent は、ボタン1つのPOSTフォームを直書きせず、部品を使うことを検証します。
// inline-form を書けるのは、部品（post-button・confirm-actions）の定義だけです。
func TestTemplate_SingleButtonFormsUseComponent(t *testing.T) {
	files, err := allViews()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no templates found")
	}
	for _, f := range files {
		if filepath.Base(f) == "components.html" {
			continue // 部品の定義は下で確かめる
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if directInlineForm(string(raw)) {
			t.Errorf("%s: ボタン1つのフォームは post-button を使う", f)
		}
	}
	raw, err := os.ReadFile("../internal/web/views/components.html")
	if err != nil {
		t.Fatal(err)
	}
	_, shells, ok := strings.Cut(string(raw), `{{define "public-shell"}}`)
	if !ok {
		t.Fatal("public-shell not found")
	}
	if directInlineForm(shells) || !strings.Contains(shells, `{{template "post-button" (postButton "/admin/logout"`) {
		t.Error("枠の中のフォームも post-button を使う")
	}
	if !directInlineForm(`<form method="post" action="/x" class="inline-form"></form>`) {
		t.Error("direct form was not detected")
	}
}

// TestTemplate_PublishSectionsUseComponent は、編集画面の「公開と削除」の節を直書きせず、部品を使うことを検証します。
func TestTemplate_PublishSectionsUseComponent(t *testing.T) {
	files, err := featureViews()
	if err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "公開と削除") {
			t.Errorf("%s: 「公開と削除」の節は publish-actions を使う", f)
		}
		used += strings.Count(string(raw), `{{template "publish-actions"`)
	}
	if used < 3 {
		t.Errorf("publish-actions is used %d times, want 3 or more", used)
	}
}

// TestTemplate_LinkParagraphsOnlyForOwnContent は、リンクを読む本文の部品 link-paragraphs を、運営者が書く本文
// （お知らせ・カタログ）の画面だけで使うことを検証します。匿名の訪問者が書いたお問い合わせの本文のリンクを、
// 管理者の画面で押せるようにしないためです（docs/richtext.md 7節）。
func TestTemplate_LinkParagraphsOnlyForOwnContent(t *testing.T) {
	allowed := map[string]bool{
		"../features/news/views/news_show.html": true,
		"../features/catalog/views/show.html":   true,
	}
	files, err := featureViews()
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `{{template "link-paragraphs"`) {
			used[f] = true
			if !allowed[f] {
				t.Errorf("%s: link-paragraphs は運営者が書く本文だけに使う", f)
			}
		}
	}
	for f := range allowed {
		if !used[f] {
			t.Errorf("%s: link-paragraphs が使われていない", f)
		}
	}
	raw, err := os.ReadFile("../features/contact/views/admin_message.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `{{template "paragraphs"`) {
		t.Error("お問い合わせの本文は paragraphs で描く")
	}
	// お問い合わせの画面は、リンクを描く部品（richtext・richtext-inline）も直接呼ばない
	contact, err := filepath.Glob("../features/contact/views/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range contact {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `{{template "richtext`) {
			t.Errorf("%s: お問い合わせの画面は richtext の部品を使わない", f)
		}
	}
}

func directInlineForm(source string) bool {
	return regexp.MustCompile(`<form\b[^>]*\binline-form\b`).MatchString(source)
}

// TestTemplate_BackLinkWording は、戻るリンクの文言を「〜へ戻る」か「〜ずに戻る」にそろえます。
func TestTemplate_BackLinkWording(t *testing.T) {
	files, err := allViews()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range backLinkTexts(string(raw)) {
			checked++
			if !backLinkOK(text) {
				t.Errorf("%s: 戻るリンクは「〜へ戻る」にする: %s", f, text)
			}
		}
	}
	if checked < 10 {
		t.Fatalf("back links not found: %d", checked)
	}
	if got := backLinkTexts(`<a href="/x">一覧に戻る</a>`); len(got) != 1 || backLinkOK(got[0]) {
		t.Errorf("not detected: %v", got)
	}
}

func backLinkTexts(source string) []string {
	var texts []string
	for _, m := range regexp.MustCompile(`<a\b[^>]*>([^<]*戻る)</a>`).FindAllStringSubmatch(source, -1) {
		texts = append(texts, m[1])
	}
	return texts
}

func backLinkOK(text string) bool {
	return strings.HasSuffix(text, "へ戻る") || strings.HasSuffix(text, "ずに戻る")
}

// TestTemplate_TableFormsAreInline は、表の中のフォームに inline-form を求めます。無いとフォームの下余白でボタンが上に寄ります。
func TestTemplate_TableFormsAreInline(t *testing.T) {
	files, err := filepath.Glob("../features/*/views/*.html")
	if err != nil {
		t.Fatal(err)
	}
	cell := regexp.MustCompile(`(?s)<td[^>]*>.*?</td>`)
	form := regexp.MustCompile(`<form\b[^>]*>`)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, td := range cell.FindAllString(string(raw), -1) {
			for _, tag := range form.FindAllString(td, -1) {
				// label-form は入力欄付きの部品で、自分の余白を持つ
				if !strings.Contains(tag, "inline-form") && !strings.Contains(tag, "label-form") {
					t.Errorf("%s: 表の中のフォームに inline-form が無い: %s", f, tag)
				}
			}
		}
	}
}
