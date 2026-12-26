package test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/catalog"
	"minimal-web-kit/features/documents"
	"minimal-web-kit/features/mcp"
	"minimal-web-kit/features/news"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/features/records"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

const mcpVerifier = "verifier-verifier-verifier-verifier-verifier-0001"

type mcpEnv struct {
	t      *testing.T
	routes http.Handler
	token  string
	admin  *http.Cookie
	csrf   string
	core   *store.SQLiteStore
	client string
}

// newMCPEnv は、起動処理と同じ配線で、3機能とMCPサーバーを組み込み、トークンを発行します。
func newMCPEnv(t *testing.T) *mcpEnv {
	t.Helper()
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
	core, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := features.NewRegistry()
	reg.Register(auth.NewFeature(logger))
	reg.Register(news.NewFeature(logger))
	reg.Register(catalog.NewFeature(logger))
	reg.Register(pages.NewFeature(logger))
	reg.Register(documents.NewFeature(logger))
	reg.Register(records.NewFeature(logger, append(recordsTestDefs(), recordsNoMCPDef()), nil))
	reg.Register(mcp.NewFeature(logger))
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	return connectMCP(t, core, routes, "news", "catalog", "pages")
}

// connectMCP は、組み立て済みのサーバーに管理者とクライアントを足し、機能を有効にして、トークンを発行します。
func connectMCP(t *testing.T, core *store.SQLiteStore, routes http.Handler, enable ...string) *mcpEnv {
	t.Helper()
	ctx := context.Background()
	db := core.DB()
	cookie, account := authtest.NewAccountSession(t, db, "admin")
	fed := auth.NewFederationStore(db)
	client, err := fed.CreateAgentClient(ctx, "テスト", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fed.Grant(ctx, client.ID, account); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(mcpVerifier))
	resource := "http://localhost:8080/mcp"
	req := auth.AgentRequest{ID: "request-id", Client: client.ID, Redirect: "http://localhost:18767/callback", State: "state-state", Challenge: base64.RawURLEncoding.EncodeToString(sum[:]), Resource: resource, Scope: "mcp:read mcp:write", Own: resource}
	if err := fed.NewAgentRequest(ctx, "flow", req); err != nil {
		t.Fatal(err)
	}
	code, err := fed.ApproveAgent(ctx, req.ID, cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := fed.ExchangeAgentCode(ctx, client.ID, code, req.Redirect, mcpVerifier, resource)
	if err != nil {
		t.Fatal(err)
	}
	e := &mcpEnv{t: t, routes: routes, token: grant.Token, admin: cookie, core: core, client: client.ID}
	e.csrf = authtest.CSRFToken(t, routes, "/admin/mcp", cookie)
	for _, name := range enable {
		if w := e.adminPost("/admin/mcp/"+name+"/enable", ""); w.Code != http.StatusSeeOther {
			t.Fatalf("enable %s: %d %s", name, w.Code, w.Body.String())
		}
	}
	return e
}

func (e *mcpEnv) adminPost(path, form string) *httptest.ResponseRecorder {
	e.t.Helper()
	body := "csrf_token=" + e.csrf
	if form != "" {
		body += "&" + form
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", "http://localhost:8080")
	req.AddCookie(e.admin)
	w := httptest.NewRecorder()
	e.routes.ServeHTTP(w, req)
	return w
}

func (e *mcpEnv) call(method, name string, params map[string]any) map[string]any {
	e.t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	meta := map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	if m, ok := params["_meta"].(map[string]any); ok {
		for k, v := range m {
			meta[k] = v
		}
	}
	params["_meta"] = meta
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		e.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
	req.Host = "localhost:8080"
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if name != "" {
		req.Header.Set("Mcp-Name", name)
	}
	w := httptest.NewRecorder()
	e.routes.ServeHTTP(w, req)
	var out struct {
		Result map[string]any `json:"result"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		e.t.Fatalf("%s %s: %d %s", method, name, w.Code, w.Body.String())
	}
	return out.Result
}

var mcpCaps = map[string]any{"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}}

func (e *mcpEnv) ask(tool string, args map[string]any) (string, string) {
	e.t.Helper()
	r := e.call("tools/call", tool, map[string]any{"name": tool, "arguments": args, "_meta": mcpCaps})
	if r["resultType"] != "input_required" {
		e.t.Fatalf("%s: %+v", tool, r)
	}
	return r["requestState"].(string), confirmText(e.t, r)
}

// confirmText は、入力を求める応答から、利用者に見せる確認の文を返します。
func confirmText(t *testing.T, r map[string]any) string {
	t.Helper()
	return r["inputRequests"].(map[string]any)["confirm"].(map[string]any)["params"].(map[string]any)["message"].(string)
}

func (e *mcpEnv) accept(tool string, args map[string]any, state string) map[string]any {
	e.t.Helper()
	return e.call("tools/call", tool, map[string]any{"name": tool, "arguments": args, "_meta": mcpCaps, "requestState": state,
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept"}}})
}

func (e *mcpEnv) run(tool string, args map[string]any) map[string]any {
	e.t.Helper()
	state, _ := e.ask(tool, args)
	return e.accept(tool, args, state)
}

func resultText(t *testing.T, r map[string]any) string {
	t.Helper()
	return r["content"].([]any)[0].(map[string]any)["text"].(string)
}

func resultID(t *testing.T, r map[string]any) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	if r["isError"] != false || json.Unmarshal([]byte(resultText(t, r)), &v) != nil {
		t.Fatalf("%+v", r)
	}
	return v.ID
}

func (e *mcpEnv) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	e.routes.ServeHTTP(w, req)
	return w
}

// TestMCP_TimesAreRFC3339 は、書き込みの日時が時差付きだけを受け、読み取りがUTCで返し、確認の文がサーバーのタイムゾーンで出ることを
// お知らせ・カタログ・固定ページで確かめます。読んだ値をそのまま書き戻しても、日時は変わりません。
// ユースケース: UC-MCP-3, UC-MCP-4
// 不変条件: MCP-INV-14
func TestMCP_TimesAreRFC3339(t *testing.T) {
	e := newMCPEnv(t)
	at := time.Date(2030, 12, 1, 0, 0, 0, 0, time.UTC)
	jst := at.In(time.FixedZone("JST", 9*60*60)).Format(time.RFC3339) // 2030-12-01T09:00:00+09:00
	for _, c := range []struct {
		create, get, field string
		args               map[string]any
	}{
		{"news_create", "news_get", "published_at", map[string]any{"title": "予約", "body": "本文"}},
		{"catalog_create", "catalog_get", "publish_at", map[string]any{"title": "予約", "body": "本文"}},
		{"pages_create", "pages_get", "publish_at", map[string]any{"slug": "timed", "title": "予約", "body": "本文", "nav_order": nil}},
	} {
		for _, bad := range []string{"2030-12-01T09:00", "2030-12-01T09:00:00", "2030-12-01", "1969-12-31T23:59:59Z"} {
			args := maps.Clone(c.args)
			args[c.field] = bad
			r := e.call("tools/call", c.create, map[string]any{"name": c.create, "arguments": args, "_meta": mcpCaps})
			if r["isError"] != true || !strings.Contains(resultText(t, r), "RFC 3339") {
				t.Errorf("%s %s=%q: %+v", c.create, c.field, bad, r)
			}
		}
		args := maps.Clone(c.args)
		args[c.field] = jst
		_, message := e.ask(c.create, args)
		if !strings.Contains(message, features.MCPLocalTime(at)) {
			t.Errorf("%s: 確認の文にサーバーのタイムゾーンの日時が無い: %s", c.create, message)
		}
		id := resultID(t, e.run(c.create, args))
		r := e.call("tools/call", c.get, map[string]any{"name": c.get, "arguments": map[string]any{"id": id}})
		var got map[string]any
		if err := json.Unmarshal([]byte(resultText(t, r)), &got); err != nil {
			t.Fatal(err)
		}
		if got[c.field] != "2030-12-01T00:00:00Z" || !strings.HasSuffix(got["updated_at"].(string), "Z") {
			t.Errorf("%s: %s=%v updated_at=%v", c.get, c.field, got[c.field], got["updated_at"])
		}
	}
}

// TestMCP_PagesFollowTheAdminPath は、作成から公開までを通し、ナビの更新と検査が管理画面と同じことを確かめます。
// ユースケース: UC-MCP-3, UC-MCP-4
// 不変条件: MCP-INV-7, PAGES-INV-3, PAGES-INV-6
func TestMCP_PagesFollowTheAdminPath(t *testing.T) {
	e := newMCPEnv(t)
	create := map[string]any{"slug": "about-us", "title": "会社概要", "body": "本文", "nav_order": 1}
	state, message := e.ask("pages_create", create)
	if !strings.Contains(message, "公開はしません") || !strings.Contains(message, "> 会社概要") {
		t.Fatal(message)
	}
	id := resultID(t, e.accept("pages_create", create, state))
	if w := e.get("/about-us"); w.Code != 404 {
		t.Fatal("create published the page", w.Code)
	}
	publish := map[string]any{"id": id}
	state, message = e.ask("pages_publish", publish)
	if !strings.Contains(message, "だれでも見られる") {
		t.Fatal(message)
	}
	resultID(t, e.accept("pages_publish", publish, state))
	w := e.get("/about-us")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `href="/about-us"`) {
		t.Fatal("nav not refreshed", w.Code)
	}
	// 予約語は管理画面と同じく拒否する
	r := e.call("tools/call", "pages_create", map[string]any{"name": "pages_create", "_meta": mcpCaps, "arguments": map[string]any{"slug": "privacy", "title": "x", "body": ""}})
	if r["isError"] != true {
		t.Fatalf("%+v", r)
	}
	update := map[string]any{"id": id, "slug": "company", "title": "会社概要", "body": "本文2", "nav_order": nil}
	state, message = e.ask("pages_update", update)
	if !strings.Contains(message, "公開中の内容が直ちに変わります") || !strings.Contains(message, "URLが変わります") {
		t.Fatal(message)
	}
	// クライアントが途中を折りたたんでも、操作・対象・変更する欄は最初の3行で分かる
	lines := strings.Split(message, "\n")
	if !strings.Contains(lines[0], "編集します") || !strings.Contains(lines[1], "対象: #") || !strings.Contains(lines[1], "会社概要") || lines[2] != "変更: URL、ナビの順、本文" {
		t.Fatal(message)
	}
	resultID(t, e.accept("pages_update", update, state))
	if w := e.get("/company"); w.Code != 200 || strings.Contains(w.Body.String(), `href="/company"`) {
		t.Fatal(w.Code)
	}
	resultID(t, e.run("pages_unpublish", publish))
	if w := e.get("/company"); w.Code != 404 {
		t.Fatal(w.Code)
	}
}

// TestMCP_ConflictWithAdminEdit は、確認の後の管理画面の編集を、MCPの保存が上書きしないことを確かめます。
// 不変条件: MCP-INV-4
func TestMCP_ConflictWithAdminEdit(t *testing.T) {
	e := newMCPEnv(t)
	ctx := context.Background()
	pageID := resultID(t, e.run("pages_create", map[string]any{"slug": "about-us", "title": "元", "body": ""}))
	postID := resultID(t, e.run("news_create", map[string]any{"title": "元", "body": ""}))
	itemID := resultID(t, e.run("catalog_create", map[string]any{"title": "元", "body": ""}))
	for _, c := range []struct {
		tool string
		args map[string]any
		edit func() error
	}{
		{"pages_update", map[string]any{"id": pageID, "slug": "about-us", "title": "MCP", "body": "", "nav_order": nil}, func() error {
			_, err := pages.NewStore(e.core.DB()).Save(ctx, pageID, pages.Input{Slug: "about-us", Title: "管理画面", Body: ""}, nil)
			return err
		}},
		{"pages_publish", map[string]any{"id": pageID}, func() error {
			_, err := pages.NewStore(e.core.DB()).Save(ctx, pageID, pages.Input{Slug: "about-us", Title: "管理画面2", Body: ""}, nil)
			return err
		}},
		{"news_update", map[string]any{"id": postID, "title": "MCP", "body": ""}, func() error {
			return news.NewPostStore(e.core.DB()).Update(ctx, postID, "管理画面", "")
		}},
		{"news_publish", map[string]any{"id": postID}, func() error {
			return news.NewPostStore(e.core.DB()).Update(ctx, postID, "管理画面2", "")
		}},
		{"catalog_update", map[string]any{"id": itemID, "title": "MCP", "body": "", "category_id": 0, "tag_ids": []int64{}}, func() error {
			_, err := catalog.NewStore(e.core.DB()).Save(ctx, itemID, catalog.Input{Title: "管理画面"})
			return err
		}},
		{"catalog_publish", map[string]any{"id": itemID}, func() error {
			_, err := catalog.NewStore(e.core.DB()).Save(ctx, itemID, catalog.Input{Title: "管理画面2"})
			return err
		}},
	} {
		state, _ := e.ask(c.tool, c.args)
		if err := c.edit(); err != nil {
			t.Fatal(err)
		}
		if r := e.accept(c.tool, c.args, state); r["isError"] != true {
			t.Errorf("%s overwrote the change: %+v", c.tool, r)
		}
	}
	if p, err := pages.NewStore(e.core.DB()).Get(ctx, pageID); err != nil || p.Title != "管理画面2" || p.Published {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err := news.NewPostStore(e.core.DB()).Get(ctx, postID); err != nil || p.Title != "管理画面2" || p.Published {
		t.Fatalf("%+v %v", p, err)
	}
	if i, err := catalog.NewStore(e.core.DB()).Get(ctx, itemID, false); err != nil || i.Title != "管理画面2" || i.Published {
		t.Fatalf("%+v %v", i, err)
	}
}

// TestMCP_NewsAndCatalog は、読み取りが下書きを返し、タグの新規作成を受け付けないことを確かめます。
// ユースケース: UC-MCP-3
// 不変条件: MCP-INV-7
func TestMCP_NewsAndCatalog(t *testing.T) {
	e := newMCPEnv(t)
	postID := resultID(t, e.run("news_create", map[string]any{"title": "下書き", "body": "本文"}))
	r := e.call("tools/call", "news_get", map[string]any{"name": "news_get", "arguments": map[string]any{"id": postID}})
	if !strings.Contains(resultText(t, r), "下書き") {
		t.Fatalf("%+v", r)
	}
	if r := e.call("tools/call", "news_list", map[string]any{"name": "news_list"}); !strings.Contains(resultText(t, r), "下書き") {
		t.Fatalf("%+v", r)
	}
	resultID(t, e.run("news_publish", map[string]any{"id": postID}))
	if w := e.get("/news/" + strconv.FormatInt(postID, 10)); w.Code != 200 {
		t.Fatal(w.Code)
	}
	r = e.call("tools/call", "catalog_create", map[string]any{"name": "catalog_create", "_meta": mcpCaps, "arguments": map[string]any{"title": "x", "body": "", "new_tags": []string{"タグ"}}})
	if r["isError"] != true {
		t.Fatalf("new_tags accepted: %+v", r)
	}
	if r := e.call("tools/call", "catalog_classifications", map[string]any{"name": "catalog_classifications"}); r["isError"] != false {
		t.Fatalf("%+v", r)
	}
}

// TestMCP_NewsCategories は、サーバーを通して、お知らせのカテゴリを一覧し、付け、省いた編集で変えず、0で外せることを確かめます。
// カテゴリが付いた記事を公開すると、公開の絞り込みに出ます。無い番号は確認の前に断ります。
// ユースケース: UC-MCP-3, UC-MCP-4
// 不変条件: NEWS-INV-15, NEWS-INV-17
func TestMCP_NewsCategories(t *testing.T) {
	e := newMCPEnv(t)
	ctx := context.Background()
	posts := news.NewPostStore(e.core.DB())
	cat, err := posts.SaveCategory(ctx, 0, "イベント")
	if err != nil {
		t.Fatal(err)
	}
	r := e.call("tools/call", "news_categories", map[string]any{"name": "news_categories"})
	if r["isError"] != false || resultText(t, r) != `[{"id":`+strconv.FormatInt(cat, 10)+`,"name":"イベント"}]` {
		t.Fatalf("%+v", r)
	}
	_, message := e.ask("news_create", map[string]any{"title": "記事", "body": "本文", "category_id": cat})
	if !strings.Contains(strings.Split(message, "\n")[1], "カテゴリ: イベント") {
		t.Fatalf("create must show the category: %q", message)
	}
	postID := resultID(t, e.run("news_create", map[string]any{"title": "記事", "body": "本文", "category_id": cat}))
	resultID(t, e.run("news_update", map[string]any{"id": postID, "title": "直した", "body": "本文"}))
	r = e.call("tools/call", "news_get", map[string]any{"name": "news_get", "arguments": map[string]any{"id": postID}})
	if text := resultText(t, r); !strings.Contains(text, `"category_id":`+strconv.FormatInt(cat, 10)) || !strings.Contains(text, `"category":"イベント"`) {
		t.Fatalf("omitting category_id must keep the category: %s", text)
	}
	resultID(t, e.run("news_publish", map[string]any{"id": postID}))
	if w := e.get("/news?category=" + strconv.FormatInt(cat, 10)); w.Code != 200 || !strings.Contains(w.Body.String(), "直した") {
		t.Fatalf("the published post must be in the category: %d", w.Code)
	}
	_, message = e.ask("news_update", map[string]any{"id": postID, "title": "直した", "body": "本文", "category_id": 0})
	if !strings.Contains(message, "カテゴリ: イベント → なし") {
		t.Fatalf("update must show the change: %q", message)
	}
	resultID(t, e.run("news_update", map[string]any{"id": postID, "title": "直した", "body": "本文", "category_id": 0}))
	if p, err := posts.Get(ctx, postID); err != nil || p.CategoryID != 0 {
		t.Fatalf("0 must clear the category: %+v %v", p, err)
	}
	r = e.call("tools/call", "news_create", map[string]any{"name": "news_create", "_meta": mcpCaps, "arguments": map[string]any{"title": "x", "body": "", "category_id": 999999}})
	if r["isError"] != true || r["resultType"] == "input_required" {
		t.Fatalf("an unknown category must be rejected before the confirmation: %+v", r)
	}
	if cs, _ := posts.Categories(ctx); len(cs) != 1 {
		t.Fatalf("MCP must not create categories: %+v", cs)
	}
}

// TestMCP_AdminControlsFeatures は、管理者だけが機能を切り替えられ、一覧に反映されることを確かめます。
// ユースケース: UC-MCP-1, UC-MCP-2
// 不変条件: MCP-INV-5
func TestMCP_AdminControlsFeatures(t *testing.T) {
	e := newMCPEnv(t)
	names := func() string {
		b, _ := json.Marshal(e.call("tools/list", "", nil))
		return string(b)
	}
	if !strings.Contains(names(), "pages_update") {
		t.Fatal("enabled tool missing")
	}
	if w := e.adminPost("/admin/mcp/pages/disable", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if list := names(); strings.Contains(list, "pages_") || !strings.Contains(list, "news_") {
		t.Fatal(list)
	}
	member, _ := authtest.NewAccountSession(t, e.core.DB(), "site_admin")
	csrf := authtest.CSRFToken(t, e.routes, "/admin/mcp", member)
	req := httptest.NewRequest(http.MethodPost, "/admin/mcp/pages/enable", strings.NewReader("csrf_token="+csrf))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", "http://localhost:8080")
	req.AddCookie(member)
	w := httptest.NewRecorder()
	e.routes.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
	if w := e.adminPost("/admin/mcp/unknown/enable", ""); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}

// TestMCP_HTTPRoutes は、公開する経路の形を確かめます。
func TestMCP_HTTPRoutes(t *testing.T) {
	e := newMCPEnv(t)
	if w := e.get("/mcp"); w.Code != http.StatusMethodNotAllowed {
		t.Fatal(w.Code)
	}
	w := e.get("/.well-known/oauth-protected-resource")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"resource":"http://localhost:8080/mcp"`) || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := e.get("/.well-known/oauth-authorization-server"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	req.Host = "localhost:8080"
	rec := httptest.NewRecorder()
	e.routes.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Set-Cookie") != "" {
		t.Fatal(rec.Code)
	}
}

// TestMCP_ConditionalWritesRefuseStaleReads は、読み取りと保存の間に変わった内容を、更新の文そのものが拒否することを確かめます。
// 不変条件: MCP-INV-4
func TestMCP_ConditionalWritesRefuseStaleReads(t *testing.T) {
	e := newMCPEnv(t)
	ctx := context.Background()
	ps := pages.NewStore(e.core.DB())
	id, err := ps.Save(ctx, 0, pages.Input{Slug: "about-us", Title: "元"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := ps.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Save(ctx, id, pages.Input{Slug: "about-us", Title: "管理画面"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := ps.SaveIfUnchanged(ctx, stale, pages.Input{Slug: "about-us", Title: "MCP"}, nil); !errors.Is(err, features.ErrMCPConflict) {
		t.Fatal(err)
	}
	if err := ps.SetPublishedIfUnchanged(ctx, stale, true); !errors.Is(err, features.ErrMCPConflict) {
		t.Fatal(err)
	}
	if p, _ := ps.Get(ctx, id); p.Title != "管理画面" || p.Published {
		t.Fatalf("%+v", p)
	}

	posts := news.NewPostStore(e.core.DB())
	postID, err := posts.Create(ctx, "元", "")
	if err != nil {
		t.Fatal(err)
	}
	old, err := posts.Get(ctx, postID)
	if err != nil {
		t.Fatal(err)
	}
	if err := posts.Update(ctx, postID, "管理画面", ""); err != nil {
		t.Fatal(err)
	}
	if err := posts.UpdateIfUnchanged(ctx, old, "MCP", "", old.PublishedAt, nil); !errors.Is(err, features.ErrMCPConflict) {
		t.Fatal(err)
	}
	if err := posts.SetPublishedIfUnchanged(ctx, old, true); !errors.Is(err, features.ErrMCPConflict) {
		t.Fatal(err)
	}
	if p, _ := posts.Get(ctx, postID); p.Title != "管理画面" || p.Published {
		t.Fatalf("%+v", p)
	}
}

// formPost は、指定したアカウントの管理画面のフォームを送ります。
func (e *mcpEnv) formPost(cookie *http.Cookie, csrf, path, form string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("csrf_token="+csrf+"&"+form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", "http://localhost:8080")
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	e.routes.ServeHTTP(w, req)
	return w
}

func (e *mcpEnv) adminGet(path string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(e.admin)
	w := httptest.NewRecorder()
	e.routes.ServeHTTP(w, req)
	return w
}

// TestMCP_ClientsFromTheAdminScreen は、管理画面で接続を追加し、追加した管理者に許可され、停止と取り消しが効くことを確かめます。
// ユースケース: UC-MCP-5
// 不変条件: MCP-INV-10
func TestMCP_ClientsFromTheAdminScreen(t *testing.T) {
	e := newMCPEnv(t)
	ctx := context.Background()
	db := e.core.DB()
	w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label=%E7%94%BB%E9%9D%A2%E3%81%AE%E6%8E%A5%E7%B6%9A&redirect=http%3A%2F%2Flocalhost%2Fcallback")
	if w.Code != http.StatusSeeOther {
		t.Fatal(w.Code, w.Body.String())
	}
	path := strings.Split(w.Header().Get("Location"), "?")[0]
	id := strings.TrimPrefix(path, "/admin/mcp/clients/")
	detail := e.adminGet(path)
	body := detail.Body.String()
	if detail.Code != 200 || !strings.Contains(body, id) || !strings.Contains(body, "claude mcp add -s user --transport http --client-id "+id+" --callback-port 18767 site http://localhost:8080/mcp") {
		t.Fatal(detail.Code, body)
	}
	if !strings.Contains(e.adminGet("/admin/mcp").Body.String(), "画面の接続") {
		t.Fatal("client not listed")
	}
	var granted int
	if err := db.QueryRow("SELECT COUNT(*) FROM auth_oidc_grants WHERE client_id = ? AND allowed = 1", id).Scan(&granted); err != nil || granted != 1 {
		t.Fatal(granted, err)
	}

	// 追加した管理者は、許可の操作なしで認可を受けられる
	var account int64
	if err := db.QueryRow("SELECT f.account_id FROM auth_federated_subjects f JOIN auth_oidc_grants g ON g.sub = f.sub WHERE g.client_id = ?", id).Scan(&account); err != nil {
		t.Fatal(err)
	}
	fed := auth.NewFederationStore(db)
	sum := sha256.Sum256([]byte(mcpVerifier))
	resource := "http://localhost:8080/mcp"
	issue := func(request string) auth.AgentGrant {
		t.Helper()
		req := auth.AgentRequest{ID: request, Client: id, Redirect: "http://localhost:18767/callback", State: "state-state", Challenge: base64.RawURLEncoding.EncodeToString(sum[:]), Resource: resource, Scope: "mcp:read", Own: resource}
		if err := fed.NewAgentRequest(ctx, request+"-flow", req); err != nil {
			t.Fatal(err)
		}
		code, err := fed.ApproveAgent(ctx, req.ID, e.admin.Value)
		if err != nil {
			t.Fatal(err)
		}
		g, err := fed.ExchangeAgentCode(ctx, id, code, req.Redirect, mcpVerifier, resource)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	grant := issue("request-a")
	account2 := strconv.FormatInt(account, 10)

	// 取り消すとトークンが止まり、許可し直しても戻らない
	if w := e.formPost(e.admin, e.csrf, path+"/accounts/"+account2+"/revoke", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if _, err := fed.VerifyAgentToken(ctx, grant.Token, resource); !errors.Is(err, features.ErrBearerInvalid) {
		t.Fatal(err)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/accounts/"+account2+"/allow", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if _, err := fed.VerifyAgentToken(ctx, grant.Token, resource); !errors.Is(err, features.ErrBearerInvalid) {
		t.Fatal("token came back:", err)
	}

	// 停止するとトークンが止まる
	second := issue("request-b")
	if w := e.formPost(e.admin, e.csrf, path+"/disable", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if _, err := fed.VerifyAgentToken(ctx, second.Token, resource); !errors.Is(err, features.ErrBearerInvalid) {
		t.Fatal(err)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/enable", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
}

// TestMCP_ClientManagementIsAdminOnly は、メンバーが操作できず、OIDCの連携先と不正な戻り先を扱わないことを確かめます。
// 不変条件: MCP-INV-10, AUTH-INV-24
func TestMCP_ClientManagementIsAdminOnly(t *testing.T) {
	e := newMCPEnv(t)
	ctx := context.Background()
	fed := auth.NewFederationStore(e.core.DB())
	client, err := fed.CreateAgentClient(ctx, "既存", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	member, memberID := authtest.NewAccountSession(t, e.core.DB(), "site_admin")
	csrf := authtest.CSRFToken(t, e.routes, "/admin/mcp", member)
	for _, path := range []string{"/admin/mcp/clients", "/admin/mcp/clients/" + client.ID + "/disable", "/admin/mcp/clients/" + client.ID + "/accounts/" + strconv.FormatInt(memberID, 10) + "/allow"} {
		if w := e.formPost(member, csrf, path, "label=x&redirect=http%3A%2F%2Flocalhost%2Fcallback"); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/mcp/clients/"+client.ID, nil)
	req.AddCookie(member)
	rec := httptest.NewRecorder()
	e.routes.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/mcp", nil)
	req.AddCookie(member)
	rec = httptest.NewRecorder()
	e.routes.ServeHTTP(rec, req)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "接続の追加") || strings.Contains(rec.Body.String(), client.ID) {
		t.Fatal("clients shown to a member")
	}
	oidc, _, err := fed.CreateClient(ctx, "OIDC", "https://b.example/cb")
	if err != nil {
		t.Fatal(err)
	}
	if w := e.adminGet("/admin/mcp/clients/" + oidc.ID); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
	for _, path := range []string{"/disable", "/accounts/1/allow"} {
		if w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients/"+oidc.ID+path, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	for name, form := range map[string]string{
		"outside":   "label=x&redirect=https%3A%2F%2Fevil.example%2Fcb",
		"port":      "label=x&redirect=http%3A%2F%2Flocalhost%3A1%2Fcb",
		"no label":  "label=&redirect=http%3A%2F%2Flocalhost%2Fcallback",
		"long name": "label=" + strings.Repeat("a", 101) + "&redirect=http%3A%2F%2Flocalhost%2Fcallback",
	} {
		w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", form)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `aria-invalid="true"`) {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	var n int
	if err := e.core.DB().QueryRow("SELECT COUNT(*) FROM auth_agent_clients").Scan(&n); err != nil || n != 2 { // newMCPEnv の1件と既存の1件
		t.Fatal(n, err)
	}
}

// TestMCP_ClaudeAIClient は、claude.ai を選ぶと決まった戻り先で登録し、カスタムコネクタに入れる値を出すことを確かめます。
// ユースケース: UC-MCP-5
// 不変条件: MCP-INV-10
func TestMCP_ClaudeAIClient(t *testing.T) {
	e := newMCPEnv(t)
	// 送られた戻り先は使わない
	w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label=claude.ai&app=claude_ai&redirect=https%3A%2F%2Fevil.example%2Fcb")
	if w.Code != http.StatusSeeOther {
		t.Fatal(w.Code, w.Body.String())
	}
	path := strings.Split(w.Header().Get("Location"), "?")[0]
	id := strings.TrimPrefix(path, "/admin/mcp/clients/")
	var redirect string
	if err := e.core.DB().QueryRow("SELECT redirect_uri FROM auth_oidc_clients WHERE client_id = ?", id).Scan(&redirect); err != nil || redirect != "https://claude.ai/api/mcp/auth_callback" {
		t.Fatal(redirect, err)
	}
	body := e.adminGet(path).Body.String()
	for _, want := range []string{`value="http://localhost:8080/mcp"`, `value="` + id + `"`, "OAuth Client ID", "OAuth Client Secretは空のまま", "httpsではないため"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "claude mcp add") {
		t.Error("the Claude Code command is shown for claude.ai")
	}
	if w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label=x&app=other&redirect=http%3A%2F%2Flocalhost%2Fcallback"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "接続するアプリを選んでください") {
		t.Fatal(w.Code)
	}
	// 誤りの後も、選んだアプリを残す
	if w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label=&app=claude_ai&redirect=x"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `<option value="claude_ai" selected>`) {
		t.Fatal(w.Code)
	}
}

// TestMCP_StaleClientPagesChangeNothing は、古い画面からの操作が409で止まり、生きているトークンを消さないことを確かめます。
// 不変条件: MCP-INV-10
func TestMCP_StaleClientPagesChangeNothing(t *testing.T) {
	e := newMCPEnv(t)
	w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label=x&redirect=http%3A%2F%2Flocalhost%2Fcallback")
	path := strings.Split(w.Header().Get("Location"), "?")[0]
	id := strings.TrimPrefix(path, "/admin/mcp/clients/")
	var account, before int64
	db := e.core.DB()
	if err := db.QueryRow("SELECT f.account_id, c.client_epoch FROM auth_federated_subjects f JOIN auth_oidc_grants g ON g.sub = f.sub JOIN auth_oidc_clients c ON c.client_id = g.client_id WHERE g.client_id = ?", id).Scan(&account, &before); err != nil {
		t.Fatal(err)
	}
	acct := strconv.FormatInt(account, 10)
	for name, action := range map[string]string{"enable twice": "/enable", "allow twice": "/accounts/" + acct + "/allow"} {
		w := e.formPost(e.admin, e.csrf, path+action, "")
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "画面を開いた後に状態が変わりました") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	var after int64
	if err := db.QueryRow("SELECT client_epoch FROM auth_oidc_clients WHERE client_id = ?", id).Scan(&after); err != nil || after != before {
		t.Fatal("generation advanced", after, before, err)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/accounts/"+acct+"/revoke", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/accounts/"+acct+"/revoke", ""); w.Code != http.StatusConflict {
		t.Fatal(w.Code)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/disable", ""); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/accounts/"+acct+"/allow", ""); w.Code != http.StatusConflict {
		t.Fatal("grant on a stopped client:", w.Code)
	}
	if w := e.formPost(e.admin, e.csrf, path+"/accounts/999999/revoke", ""); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}

// TestMCP_LongJapaneseClientName は、100文字までの全角の名前を受け付けることを確かめます。
func TestMCP_LongJapaneseClientName(t *testing.T) {
	e := newMCPEnv(t)
	ok := url.QueryEscape(strings.Repeat("あ", 100))
	if w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label="+ok+"&redirect=http%3A%2F%2Flocalhost%2Fcallback"); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	long := url.QueryEscape(strings.Repeat("あ", 101))
	w := e.formPost(e.admin, e.csrf, "/admin/mcp/clients", "label="+long+"&redirect=http%3A%2F%2Flocalhost%2Fcallback")
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "名前を100文字以内") {
		t.Fatal(w.Code)
	}
}

// TestMCP_CatalogPartialUpdateAndClassifications は、サーバーを通して、カタログの編集が渡した欄だけを変え、
// カテゴリとタグを作成・改名でき、それで一覧を絞れることを確かめます。
// ユースケース: UC-MCP-3, UC-MCP-4
// 不変条件: MCP-INV-4, MCP-INV-7, CATALOG-INV-6, CATALOG-INV-11
func TestMCP_CatalogPartialUpdateAndClassifications(t *testing.T) {
	e := newMCPEnv(t)
	ctx := context.Background()
	items := catalog.NewStore(e.core.DB())
	category := resultID(t, e.run("catalog_classification_create", map[string]any{"kind": "categories", "name": "木刀"}))
	tag := resultID(t, e.run("catalog_classification_create", map[string]any{"kind": "tags", "name": "新作"}))
	id := resultID(t, e.run("catalog_create", map[string]any{"title": "棒", "body": "本文", "category_id": category, "tag_ids": []int64{tag}}))
	resultID(t, e.run("catalog_create", map[string]any{"title": "盾", "body": ""}))

	args := map[string]any{"id": id, "title": "新しい棒"}
	_, message := e.ask("catalog_update", args)
	if strings.Split(message, "\n")[2] != "変更: タイトル" {
		t.Errorf("summary = %q", message)
	}
	resultID(t, e.run("catalog_update", args))
	item, err := items.Get(ctx, id, false)
	if err != nil || item.Title != "新しい棒" || item.Body != "本文" || item.CategoryID != category || len(item.Tags) != 1 {
		t.Fatalf("a title-only update changed other fields: %q %q %d %d %v", item.Title, item.Body, item.CategoryID, len(item.Tags), err)
	}

	rename := map[string]any{"kind": "categories", "id": category, "name": "木剣"}
	_, message = e.ask("catalog_classification_update", rename)
	if !strings.Contains(message, "項目1件") || !strings.Contains(strings.Split(message, "\n")[1], "「木刀」 → 「木剣」") {
		t.Errorf("rename summary = %q", message)
	}
	state, _ := e.ask("catalog_classification_update", rename)
	if _, err := items.SaveClassification(ctx, "categories", category, "管理画面"); err != nil {
		t.Fatal(err)
	}
	if r := e.accept("catalog_classification_update", rename, state); r["isError"] != true {
		t.Errorf("renamed over a change: %+v", r)
	}
	resultID(t, e.run("catalog_classification_update", rename))

	read := func(tool string, args map[string]any) string {
		t.Helper()
		r := e.call("tools/call", tool, map[string]any{"name": tool, "arguments": args})
		if r["isError"] != false {
			t.Fatalf("%s %v: %+v", tool, args, r)
		}
		return resultText(t, r)
	}
	if got := read("catalog_classifications", nil); !strings.Contains(got, `"name":"木剣","items":1`) || !strings.Contains(got, `"name":"新作","items":1`) {
		t.Errorf("classifications = %s", got)
	}
	for _, c := range []struct {
		filter      map[string]any
		stick, shld bool
	}{
		{map[string]any{}, true, true},
		{map[string]any{"query": "棒"}, true, false},
		{map[string]any{"query": "本文"}, true, false},
		{map[string]any{"category_id": category}, true, false},
		{map[string]any{"tag_ids": []int64{tag}}, true, false},
		{map[string]any{"query": "盾", "category_id": category}, false, false},
	} {
		got := read("catalog_list", c.filter)
		if strings.Contains(got, "新しい棒") != c.stick || strings.Contains(got, "盾") != c.shld {
			t.Errorf("list %v = %s", c.filter, got)
		}
	}
}

// TestMCP_CatalogRefusesWrongInput は、カタログの道具が誤った入力を確認の前に断ることと、削除の道具が無いことを確かめます。
// 不変条件: MCP-INV-7, CATALOG-INV-6, CATALOG-INV-11
func TestMCP_CatalogRefusesWrongInput(t *testing.T) {
	e := newMCPEnv(t)
	category := resultID(t, e.run("catalog_classification_create", map[string]any{"kind": "categories", "name": "木剣"}))
	id := resultID(t, e.run("catalog_create", map[string]any{"title": "棒", "body": "本文"}))
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"catalog_classification_create", map[string]any{"kind": "categories", "name": "木剣"}},
		{"catalog_classification_create", map[string]any{"kind": "items", "name": "x"}},
		{"catalog_classification_create", map[string]any{"kind": "tags", "name": "a\nb"}},
		{"catalog_classification_create", map[string]any{"kind": "tags", "name": ""}},
		{"catalog_classification_update", map[string]any{"kind": "tags", "id": 999, "name": "x"}},
		{"catalog_classification_update", map[string]any{"kind": "categories", "id": category, "name": "木剣"}},
		{"catalog_list", map[string]any{"tag_ids": []int64{-1}}},
		{"catalog_update", map[string]any{"id": id, "cover": "x.png"}},
		{"catalog_update", map[string]any{"title": "x"}},
	} {
		if r := e.call("tools/call", c.tool, map[string]any{"name": c.tool, "arguments": c.args, "_meta": mcpCaps}); r["isError"] != true {
			t.Errorf("%s %v was accepted: %+v", c.tool, c.args, r)
		}
	}
	for _, v := range e.call("tools/list", "", nil)["tools"].([]any) {
		if name := v.(map[string]any)["name"].(string); strings.Contains(name, "delete") || name == "catalog_images" {
			t.Errorf("tools/list has %s", name)
		}
	}
}
