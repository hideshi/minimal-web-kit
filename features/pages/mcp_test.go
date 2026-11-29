package pages

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"minimal-web-kit/features"
)

// TestMCP_LinkFetchCandidates は、MCPの作成・更新で、確認（Prepare）が通信も書き込みもせず、取得の候補（取れた行の無いURL）を
// 確認の文の1行目と確認した内容に入れ、Apply が候補の中だけを頼むことを確かめる。候補が変われば確認した内容も変わり
// （MCPの基盤が確認を失効させる）、利用者の引数から候補を差し込めない。pages_get はリンクの状態を返す。
// 不変条件: PAGES-INV-22
// ユースケース: UC-PAGES-10
func TestMCP_LinkFetchCandidates(t *testing.T) {
	fx := setup(t)
	fake := &fakeFetcher{}
	fx.f.fetcher = fake
	tools := map[string]features.MCPTool{}
	for _, tool := range fx.f.MCPTools() {
		tools[tool.Name] = tool
	}
	ctx := context.Background()
	p := features.AgentPrincipal{AccountID: 1, Role: features.RoleSiteAdmin}

	// 作成: 本文のリンクは全部が候補
	args, _ := json.Marshal(map[string]any{"slug": "links", "title": "リンク", "body": "リンク: https://b.example/x\nリンク: https://a.example"})
	plan, err := tools["pages_create"].Prepare(ctx, p, args)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(plan.Summary, "\n", 2)[0]
	if !strings.Contains(first, "リンク先の情報を2件、外部（a.example、b.example）から取得します") {
		t.Errorf("first line: %s", first)
	}
	var n int
	if err := fx.core.DB().QueryRow("SELECT COUNT(*) FROM page_link_previews").Scan(&n); err != nil || n != 0 {
		t.Errorf("Prepare must not write: %d %v", n, err)
	}
	res, err := tools["pages_create"].Apply(ctx, p, plan.Canonical, plan.State)
	if err != nil {
		t.Fatal(err)
	}
	id := res.(map[string]any)["id"].(int64)
	for u, r := range fx.rows(id) {
		if r.requested != 1 {
			t.Errorf("%s not requested", u)
		}
	}

	// 更新: 取れた行は候補にならない。候補の外の pending の行は頼まない
	fx.exec("UPDATE page_link_previews SET status = 'ok', requested = 0 WHERE url = 'https://a.example'")
	fx.exec("UPDATE page_link_previews SET requested = 0 WHERE url = 'https://b.example/x'")
	body := "リンク: https://a.example\nリンク: https://b.example/x\nリンク: https://c.example"
	args, _ = json.Marshal(map[string]any{"id": id, "slug": "links", "title": "リンク", "body": body, "nav_order": nil})
	plan, err = tools["pages_update"].Prepare(ctx, p, args)
	if err != nil {
		t.Fatal(err)
	}
	if first := strings.SplitN(plan.Summary, "\n", 2)[0]; !strings.Contains(first, "2件、外部（b.example、c.example）") {
		t.Errorf("update first line: %s", first)
	}
	// 確認の後に b が取れても、確認した内容は Prepare をやり直すと変わる（基盤が確認を失効させる）
	fx.exec("UPDATE page_link_previews SET status = 'ok' WHERE url = 'https://b.example/x'")
	again, _ := tools["pages_update"].Prepare(ctx, p, args)
	if string(again.Canonical) == string(plan.Canonical) {
		t.Error("a change of the candidates must change the confirmed content")
	}
	fx.exec("UPDATE page_link_previews SET status = 'pending' WHERE url = 'https://b.example/x'")
	// 候補の外（a）は、pending にしても頼まない
	fx.exec("UPDATE page_link_previews SET status = 'pending' WHERE url = 'https://a.example'")
	if _, err := tools["pages_update"].Apply(ctx, p, plan.Canonical, plan.State); err != nil {
		t.Fatal(err)
	}
	rows := fx.rows(id)
	if rows["https://a.example"].requested != 0 || rows["https://b.example/x"].requested != 1 || rows["https://c.example"].requested != 1 {
		t.Errorf("rows: %+v", rows)
	}
	// 利用者の引数から候補を差し込めない
	bad, _ := json.Marshal(map[string]any{"id": id, "slug": "links", "title": "リンク", "body": body, "nav_order": nil, "fetch": []string{"https://evil.example"}})
	if _, err := tools["pages_update"].Prepare(ctx, p, bad); err == nil {
		t.Error("fetch in the arguments must be rejected")
	}
	if len(fake.calls) != 0 {
		t.Errorf("MCP must not fetch in the request: %v", fake.calls)
	}
	// pages_get はリンクの状態を返す
	got, err := tools["pages_get"].Read(ctx, p, json.RawMessage(`{"id":`+strconv.FormatInt(id, 10)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(got)
	if !strings.Contains(string(out), `"url":"https://c.example","status":"pending","requested":true`) {
		t.Errorf("pages_get: %s", out)
	}
}

// topPageSummaryLimit は、MCPの確認の文の上限（features/mcp の maxSummaryRunes）と同じ値です。
const topPageSummaryLimit = 12000

// TestMCP_TopPageSizedBodyFitsConfirmation は、トップページ程度の本文（約6,000字）の固定ページを、MCPで作成・編集するときの
// 確認の文が、全文を引用したまま上限に収まり、操作・対象・変更する欄が最初の3行にあることを確かめる
// （docs/plans/mcp-plan.md の残る論点1。紹介サイトのトップを書き直した本文は5,384字だった）。
// 不変条件: MCP-INV-9
func TestMCP_TopPageSizedBodyFitsConfirmation(t *testing.T) {
	fx := setup(t)
	body := "ヒーロー: 導入の文\n\n" + strings.Repeat("## 見出し {#sec-a}\nカード: 題名 | 説明の文が続きます。説明の文が続きます。\n質問: 問いの文ですか？\n答え: 答えの文です。答えの文です。\n\n", 75)
	if n := utf8.RuneCountInString(body); n < 5500 || n > 6500 {
		t.Fatalf("sample body is %d runes", n)
	}
	tools := map[string]features.MCPTool{}
	for _, tool := range fx.f.MCPTools() {
		tools[tool.Name] = tool
	}
	p := features.AgentPrincipal{AccountID: 1, Role: features.RoleSiteAdmin}
	args, _ := json.Marshal(map[string]any{"slug": "home", "title": "トップ", "body": body})
	plan, err := tools["pages_create"].Prepare(context.Background(), p, args)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, summary string) {
		t.Helper()
		if n := utf8.RuneCountInString(summary); n > topPageSummaryLimit {
			t.Errorf("%s: the confirmation is %d runes, over the limit", name, n)
		}
		if !strings.Contains(summary, "> カード: 題名 | 説明の文が続きます。") {
			t.Errorf("%s: the body must be quoted in full", name)
		}
		if lines := strings.SplitN(summary, "\n", 4); len(lines) < 3 || !strings.Contains(lines[2], "本文") {
			t.Errorf("%s: the changed fields must be in the first 3 lines: %q", name, lines)
		}
	}
	check("create", plan.Summary)

	id := fx.create("home", "トップ", "短い本文", "", false)
	args, _ = json.Marshal(map[string]any{"id": id, "slug": "home", "title": "トップ", "body": body, "nav_order": nil})
	plan, err = tools["pages_update"].Prepare(context.Background(), p, args)
	if err != nil {
		t.Fatal(err)
	}
	check("update", plan.Summary)
}
