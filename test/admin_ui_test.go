package test

// 管理画面のUI標準の自動検査（docs/plans/admin-ui-standard-plan.md 6.2）。
// 全機能を登録した構成で、管理画面の経路を全部集め、見本のデータで描画して、HTMLの構造を検査する。
// 画面を足したら、adminSamples（開くURL）と、必要なら adminPostSamples・adminFailures に見本を足す。

import (
	"context"
	"database/sql"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/catalog"
	"minimal-web-kit/features/contact"
	"minimal-web-kit/features/documents"
	"minimal-web-kit/features/lending"
	"minimal-web-kit/features/mcp"
	"minimal-web-kit/features/media"
	"minimal-web-kit/features/news"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/features/records"
	"minimal-web-kit/features/records/defs"
	"minimal-web-kit/features/shop"
	"minimal-web-kit/features/site"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
)

// ---- 構成と見本のデータ ----

type adminUI struct {
	t        *testing.T
	routes   http.Handler
	db       *sql.DB
	patterns []string
	cookies  map[string]*http.Cookie // "admin"・"site_admin"
	csrf     map[string]string
	ids      map[string]string // 見本のデータの識別子（URLに使う）
	// extraCookies は、管理画面の手続きの見本に要るCookieです。
	extraCookies []*http.Cookie
}

func newAdminUIRegistry(logger *slog.Logger) *features.Registry {
	reg := features.NewRegistry()
	reg.Register(site.NewFeature(logger))
	reg.Register(auth.NewFeature(logger))
	reg.Register(news.NewFeature(logger))
	reg.Register(catalog.NewFeature(logger))
	reg.Register(contact.NewFeature(logger))
	reg.Register(pages.NewFeature(logger))
	reg.Register(media.NewFeature(logger))
	reg.Register(documents.NewFeature(logger))
	reg.Register(lending.NewFeature(logger))
	reg.Register(records.NewFeature(logger, defs.Defs, defs.Retired))
	reg.Register(mcp.NewFeature(logger))
	reg.Register(shop.NewFeature(logger))
	return reg
}

// setupAdminUI は全機能を登録した構成を作る。full なら、各機能の見本のデータ（状態の違うものを含む）を作る。
func setupAdminUI(t *testing.T, full bool) *adminUI {
	t.Helper()
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
	// LINEでの一斉配信の画面を集めるため、設定を有効にする（送信の見本は置かない。LINE へは送らない）
	secret := filepath.Join(t.TempDir(), "line-secret")
	if err := os.WriteFile(secret, []byte("sample-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SITE_URL", "https://example.com")
	t.Setenv("SITE_NAME", "見本のサイト")
	t.Setenv("LINE_CHANNEL_ID", "1234567890")
	t.Setenv("LINE_CHANNEL_SECRET_FILE", secret)
	// 物販の管理画面を集めるため、決済の鍵の置き場を見本の値で埋める（Stripe へは送らない）
	t.Setenv("SHOP_STRIPE_SECRET_KEY_FILE", writeShopKey(t, filepath.Dir(secret), "shop-secret.key", shopTestSecretKey, 0o600))
	t.Setenv("SHOP_STRIPE_WEBHOOK_SECRET_FILE", writeShopKey(t, filepath.Dir(secret), "shop-webhook.key", shopTestWebhookSecret, 0o600))
	// 注文の詳細と出荷の知らせの送り直しが届け先を読みに行くので、偽の Stripe にする（外へ出さない）。見本1・2の届け先は読めない
	stripe := newFakeStripe(t)
	stripe.set(func(f *fakeStripe) {
		f.shipping, f.customer = shippingTo("東京都"), map[string]any{"name": "見本 花子", "email": mailTo}
		f.readFail = map[string]int{"cs_test_sample1": http.StatusBadGateway, "cs_test_sample2": http.StatusBadGateway}
	})
	setShopTestEnv(t, map[string]string{"SHOP_STRIPE_API_BASE": stripe.srv.URL, "SHOP_SHIPMENT_MAIL": "on"})
	core, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := newAdminUIRegistry(logger)
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	// 登録された独立経路を集める（BuildRoutes で管理者認証を配った後に、もう一度登録させて読む）
	mux := &web.IsolatedMux{}
	for _, f := range reg.All() {
		if iso, ok := f.(features.IsolatedRoutesFeature); ok {
			iso.RegisterIsolatedRoutes(mux)
		}
	}
	ui := &adminUI{t: t, db: core.DB(), routes: routes, patterns: mux.Patterns(), cookies: map[string]*http.Cookie{}, csrf: map[string]string{}, ids: map[string]string{}}
	db := core.DB()
	adminCookie, adminID := authtest.NewAccountSession(t, db, "admin")
	ui.cookies["admin"] = adminCookie
	ui.ids["self"] = strconv.FormatInt(adminID, 10)
	ui.csrf["admin"] = authtest.CSRFToken(t, routes, "/admin/news/new", adminCookie)
	if !full {
		return ui
	}
	memberCookie, _ := authtest.NewAccountSession(t, db, "site_admin")
	ui.cookies["site_admin"] = memberCookie
	ui.csrf["site_admin"] = authtest.CSRFToken(t, routes, "/admin/news/new", memberCookie)
	ui.ids["self_key"] = authtest.NewCredential(t, db, adminID, "管理者のPC")
	_, otherID := authtest.NewAccountSession(t, db, "site_admin")
	ui.ids["other"] = strconv.FormatInt(otherID, 10)
	ui.ids["other_key"] = authtest.NewCredential(t, db, otherID, "メンバーのキー")
	_, stoppedID := authtest.NewAccountSession(t, db, "site_admin")
	ui.ids["stopped"] = strconv.FormatInt(stoppedID, 10)
	if w := ui.post("admin", "/admin/accounts/"+ui.ids["stopped"]+"/disable", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("disable sample account: %d", w.Code)
	}

	ctx := context.Background()
	agent, err := auth.NewFederationStore(db).CreateAgentClient(ctx, "見本のエージェント", "http://localhost/callback")
	if err != nil {
		t.Fatal(err)
	}
	ui.ids["agent_client"] = agent.ID
	claude, err := auth.NewFederationStore(db).CreateAgentClient(ctx, "見本のclaude.ai", features.AgentRedirectClaudeAI)
	if err != nil {
		t.Fatal(err)
	}
	ui.ids["agent_claude"] = claude.ID
	ui.ids["agent_query"] = url.Values{"client_id": {agent.ID}, "redirect_uri": {"http://localhost:18767/callback"}, "response_type": {"code"}, "scope": {"mcp:read"},
		"state": {"sample-state"}, "code_challenge": {strings.Repeat("A", 43)}, "code_challenge_method": {"S256"}, "resource": {"http://localhost:8080/mcp"}}.Encode()
	if err := auth.NewFederationStore(db).NewAgentRequest(ctx, "sample-flow", auth.AgentRequest{ID: "sample-request", Client: agent.ID, Redirect: "http://localhost:18767/callback",
		State: "sample-state", Challenge: strings.Repeat("A", 43), Resource: "http://localhost:8080/mcp", Scope: "mcp:read mcp:write", Own: "http://localhost:8080/mcp"}); err != nil {
		t.Fatal(err)
	}
	ui.extraCookies = []*http.Cookie{{Name: "agent_flow", Value: "sample-flow"}}
	posts := news.NewPostStore(db)
	draft, _ := posts.Create(ctx, "下書きのお知らせ", "本文")
	published, _ := posts.Create(ctx, "公開中のお知らせ", "本文")
	scheduled, _ := posts.CreateWithDate(ctx, "予約のお知らせ", "本文", time.Now().Add(48*time.Hour))
	for _, id := range []int64{published, scheduled} {
		if err := posts.Publish(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	ui.ids["post_draft"], ui.ids["post_published"], ui.ids["post_scheduled"] = itoa(draft), itoa(published), itoa(scheduled)
	newsCategory, err := posts.SaveCategory(ctx, 0, "イベント")
	if err != nil {
		t.Fatal(err)
	}
	newsUnused, err := posts.SaveCategory(ctx, 0, "採用")
	if err != nil {
		t.Fatal(err)
	}
	if err := posts.UpdateWithCategory(ctx, published, "公開中のお知らせ", "本文", time.Time{}, newsCategory); err != nil {
		t.Fatal(err)
	}
	ui.ids["news_category"], ui.ids["news_category_unused"] = itoa(newsCategory), itoa(newsUnused)

	items := catalog.NewStore(db)
	category, err := items.SaveClassification(ctx, "categories", 0, "住宅")
	if err != nil {
		t.Fatal(err)
	}
	unusedCategory, _ := items.SaveClassification(ctx, "categories", 0, "店舗")
	tag, _ := items.SaveClassification(ctx, "tags", 0, "新築")
	unusedTag, _ := items.SaveClassification(ctx, "tags", 0, "木造")
	itemDraft, err := items.Save(ctx, 0, catalog.Input{Title: "下書きの項目", CategoryID: category, TagIDs: []int64{tag}})
	if err != nil {
		t.Fatal(err)
	}
	itemPublished, _ := items.Save(ctx, 0, catalog.Input{Title: "公開中の項目"})
	if err := items.SetPublished(ctx, itemPublished, true); err != nil {
		t.Fatal(err)
	}
	itemScheduled, _ := items.Save(ctx, 0, catalog.Input{Title: "予約の項目", PublishAt: time.Now().Add(48 * time.Hour)})
	if err := items.SetPublished(ctx, itemScheduled, true); err != nil {
		t.Fatal(err)
	}
	ui.ids["item_draft"], ui.ids["item_published"], ui.ids["item_scheduled"] = itoa(itemDraft), itoa(itemPublished), itoa(itemScheduled)
	ui.ids["category"], ui.ids["category_unused"] = itoa(category), itoa(unusedCategory)
	ui.ids["tag"], ui.ids["tag_unused"] = itoa(tag), itoa(unusedTag)

	pageStore := pages.NewStore(db)
	// 下書きのページは、リンクのプレビューの状態の一覧と「すべて取り直す」も描く
	draftPage, err := pageStore.Save(ctx, 0, pages.Input{Slug: "draft-page", Title: "下書きのページ", Body: "## 見出し\n本文\n\nリンク: https://example.com/blog"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	publishedPage, _ := pageStore.Save(ctx, 0, pages.Input{Slug: "about", Title: "会社概要", Body: "| 項目 | 内容 |\n|---|---|\n| 社名 | 例 |", NavOrder: "1"}, nil)
	if err := pageStore.SetPublished(ctx, publishedPage, true); err != nil {
		t.Fatal(err)
	}
	scheduledPage, err := pageStore.Save(ctx, 0, pages.Input{Slug: "launch", Title: "予約のページ", Body: "本文", PublishAt: time.Now().Add(48 * time.Hour).Format("2006-01-02T15:04")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pageStore.SetPublished(ctx, scheduledPage, true); err != nil {
		t.Fatal(err)
	}
	ui.ids["page_draft"], ui.ids["page_published"], ui.ids["page_scheduled"] = itoa(draftPage), itoa(publishedPage), itoa(scheduledPage)

	mediaUsed, mediaUnused := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for _, id := range []string{mediaUsed, mediaUnused} {
		if _, err := db.Exec("INSERT INTO media_items (id, format, width, height, bytes, alt, created_at) VALUES (?, 'jpg', 4, 3, 1, '見本の画像', ?)", id, time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO media_blobs (id, data) VALUES (?, x'00')", id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO media_refs (media_id, owner, ref_key) VALUES (?, 'pages', ?)", mediaUsed, itoa(publishedPage)); err != nil {
		t.Fatal(err)
	}
	ui.ids["media_used"], ui.ids["media_unused"] = mediaUsed, mediaUnused

	docs := documents.NewStore(db, time.Now)
	if err := docs.AddFolder(ctx, adminID, "社内規定"); err != nil {
		t.Fatal(err)
	}
	everyone := func(int64) bool { return true }
	draftDoc, _ := docs.Create(ctx, adminID, documents.Input{Title: "下書きの文書", Body: "本文"})
	publishedDoc, _ := docs.Create(ctx, adminID, documents.Input{Title: "公開中の回覧", Body: "## 見出し\n本文"})
	_, v, err := docs.Draft(ctx, adminID, publishedDoc)
	if err != nil {
		t.Fatal(err)
	}
	if err := docs.Publish(ctx, adminID, publishedDoc, v.ID); err != nil {
		t.Fatal(err)
	}
	if err := docs.SetSharing(ctx, adminID, publishedDoc, "selected", []int64{otherID}, everyone); err != nil {
		t.Fatal(err)
	}
	pendingDoc, _ := docs.Create(ctx, otherID, documents.Input{Title: "承認待ちの規定", Body: "本文"})
	_, pv, err := docs.Draft(ctx, otherID, pendingDoc)
	if err != nil {
		t.Fatal(err)
	}
	if err := docs.RequestApproval(ctx, otherID, pendingDoc, pv.ID, []int64{adminID}, everyone); err != nil {
		t.Fatal(err)
	}
	if _, err := docs.Create(ctx, stoppedID, documents.Input{Title: "移す文書", Body: "本文"}); err != nil {
		t.Fatal(err)
	}
	folders, _ := docs.Folders(ctx)
	ui.ids["doc_draft"], ui.ids["doc_published"], ui.ids["doc_pending"] = itoa(draftDoc), itoa(publishedDoc), itoa(pendingDoc)
	ui.ids["doc_pending_version"], ui.ids["doc_folder"] = itoa(pv.ID), itoa(folders[0].ID)

	// 貸出: 貸出中の伝票（返却も取消もできる）、伝票から指されている備品、指されていない備品
	lend := lending.NewStore(db, time.Now)
	staffActor := lending.Actor{ID: adminID, Staff: true, Admin: true}
	usedItem, err := lend.AddItem(ctx, staffActor, lending.ItemInput{Name: "見本のノートPC", AssetNumber: "PC-001", Memo: "2階の棚"})
	if err != nil {
		t.Fatal(err)
	}
	freeItem, _ := lend.AddItem(ctx, staffActor, lending.ItemInput{Name: "見本のプロジェクター", AssetNumber: "PJ-001"})
	slip, err := lend.Lend(ctx, staffActor, lending.LendInput{Borrower: otherID, DueDate: "2099-01-01", Items: []int64{usedItem}}, func(int64) (bool, error) { return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	ui.ids["lending_slip"], ui.ids["lending_item"], ui.ids["lending_item_free"] = itoa(slip), itoa(usedItem), itoa(freeItem)
	ui.ids["lending_borrower"] = itoa(otherID)

	// 物販の送料の設定: 住所の要る受け取り方と要らない受け取り方、既定でない送料区分（項目1件が使う）、既定の区分
	for key, q := range map[string][]any{
		"ship_method":      {`INSERT INTO shop_methods (name, needs_address, counting, free_from_yen, sort) VALUES ('宅配便', 1, 'per_class', 30000, 1)`},
		"ship_method_hand": {`INSERT INTO shop_methods (name, description, needs_address, flat_yen, sort) VALUES ('手渡し', 'ご注文の後、メールで日時と場所をご相談します。', 0, 0, 2)`},
		"ship_class":       {`INSERT INTO shop_classes (name, per_box) VALUES ('長物', 2)`},
	} {
		res, err := db.Exec(q[0].(string), q[1:]...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		ui.ids[key] = itoa(id)
	}
	if _, err := db.Exec(`INSERT INTO shop_item_terms (item_id, price_yen, class_id) VALUES (?, 5000, ?)`, ui.ids["item_published"], ui.ids["ship_class"]); err != nil {
		t.Fatal(err)
	}
	var defaultClass int64
	if err := db.QueryRow(`SELECT id FROM shop_classes WHERE is_default = 1`).Scan(&defaultClass); err != nil {
		t.Fatal(err)
	}
	ui.ids["ship_class_default"] = itoa(defaultClass)
	// 地域1件（関東の2県。ほかの県はどの地域にも入らず、一覧に不足が出る）と、送料の表の額1件
	res, err := db.Exec(`INSERT INTO shop_zones (name, sort) VALUES ('関東', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	zone, _ := res.LastInsertId()
	ui.ids["ship_zone"] = itoa(zone)
	if _, err := db.Exec(`INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (13, ?), (14, ?)`, zone, zone); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO shop_rates (method_id, zone_id, class_id, yen) VALUES (?, ?, ?, 800)`, ui.ids["ship_method"], zone, defaultClass); err != nil {
		t.Fatal(err)
	}

	// 注文: 支払い済みで要確認の宅配便（受注生産と在庫品）、受け渡し済みの手渡し（届け先は読めない状態で出る）、発送済みの宅配便
	paid := time.Now().Unix()
	for key, q := range map[string]string{
		"order":      `INSERT INTO shop_orders (number, status, needs_review, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, consent_at, created_at, paid_at, updated_at) VALUES ('ORD-SAMPLE01', 'paid', 1, '宅配便', 1, 13, 15000, 800, 15800, 'cs_test_sample1', 0, 1, ?, ?, ?, ?)`,
		"order_hand": `INSERT INTO shop_orders (number, status, needs_review, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, consent_at, created_at, paid_at, updated_at) VALUES ('ORD-SAMPLE02', 'handed_over', 0, '手渡し', 0, NULL, 15000, 800, 15800, 'cs_test_sample2', 0, 0, ?, ?, ?, ?)`,
		"order_ship": `INSERT INTO shop_orders (number, status, needs_review, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, consent_at, created_at, paid_at, updated_at) VALUES ('ORD-SAMPLE03', 'shipped', 0, '宅配便', 1, 13, 15000, 800, 15800, 'cs_test_sample3', 0, 1, ?, ?, ?, ?)`,
	} {
		res, err := db.Exec(q, paid, paid, paid, paid)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		ui.ids[key] = itoa(id)
		if _, err := db.Exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES (?, 1, 1, '見本の棒', 9000, 1, 1, '3週間以内に発送'), (?, 2, 2, '見本の手袋', 3000, 2, 0, '5日以内に発送')`, id, id); err != nil {
			t.Fatal(err)
		}
	}
	stripe.setState("cs_test_sample3", "complete")
	if _, err := db.Exec(`UPDATE shop_orders SET carrier = 'ヤマト運輸', shipped_at = paid_at WHERE id = ?1; INSERT INTO shop_parcels (order_id, tracking_no) VALUES (?1, '1111-2222-3333'), (?1, '1111-2222-3344')`, ui.ids["order_ship"]); err != nil {
		t.Fatal(err)
	}
	// 承諾等の通知も出荷の知らせも送れなかった発送済みの注文（注意書きと「自分で知らせた」のボタンが2つ並ぶ）と、承諾等の通知だけ送れなかった注文
	if _, err := db.Exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'acceptance', 'failed', 0, 0, 0), (?, 'acceptance', 'failed', 0, 0, 0), (?, 'shipment', 'failed', 0, 0, 0)`, ui.ids["order"], ui.ids["order_ship"], ui.ids["order_ship"]); err != nil {
		t.Fatal(err)
	}

	// 業務記録: 自分の日報、全員の備品、削除済みのアカウント（使われたことの無いID）の日報
	now := time.Now().Unix()
	for key, q := range map[string][]any{
		"rec_daily":    {`INSERT INTO records_daily_report (owner_account, revision, created_at, updated_at, f_work_date, f_body, f_next_plan) VALUES (?, 1, ?, ?, '2026-11-06', '今日の作業\n2行目', NULL)`, adminID, now, now},
		"rec_equip":    {`INSERT INTO records_equipment (owner_account, revision, created_at, updated_at, f_item_name, f_asset_number, f_status, f_user_name, f_memo) VALUES (?, 1, ?, ?, 'ノートPC', 'A-001', '貸出中', '山田', NULL)`, otherID, now, now},
		"rec_orphaned": {`INSERT INTO records_daily_report (owner_account, revision, created_at, updated_at, f_work_date, f_body) VALUES (987654, 1, ?, ?, '2026-01-05', '辞めた人の日報')`, now, now},
	} {
		res, err := db.Exec(q[0].(string), q[1:]...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		ui.ids[key] = itoa(id)
	}
	ui.ids["deleted_owner"] = "987654"

	inbox := contact.NewStore(db)
	limits := contact.Limits{Hourly: 100, Daily: 100, Unread: 100}
	for key, in := range map[string]contact.Input{
		"msg_unread": {Name: "未読の人", ReplyTo: "reply@example.com", Body: "未読の本文"},
		"msg_active": {Name: "対応中の人", Body: "対応中の本文"},
		"msg_done":   {Name: "完了の人", Body: "完了の本文"},
		"msg_spam":   {Body: "スパムの本文"},
		"msg_anon":   {Body: "無記名の本文"},
	} {
		id, err := inbox.Save(ctx, in, limits)
		if err != nil {
			t.Fatal(err)
		}
		ui.ids[key] = itoa(id)
	}
	for key, status := range map[string]string{"msg_active": "active", "msg_done": "done", "msg_spam": "spam"} {
		id, _ := strconv.ParseInt(ui.ids[key], 10, 64)
		if err := inbox.SetStatus(ctx, id, status); err != nil {
			t.Fatal(err)
		}
	}
	return ui
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func (ui *adminUI) get(who, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if c := ui.cookies[who]; c != nil {
		req.AddCookie(c)
	}
	for _, c := range ui.extraCookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	ui.routes.ServeHTTP(w, req)
	return w
}

func (ui *adminUI) post(who, path string, values url.Values) *httptest.ResponseRecorder {
	if values == nil {
		values = url.Values{}
	}
	values.Set("csrf_token", ui.csrf[who])
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "null")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(ui.cookies[who])
	w := httptest.NewRecorder()
	ui.routes.ServeHTTP(w, req)
	return w
}

// expand は見本のURLの {名前} を、見本のデータの識別子に置き換える。
func (ui *adminUI) expand(path string) string {
	return regexp.MustCompile(`\{([a-z_]+)\}`).ReplaceAllStringFunc(path, func(m string) string {
		v, ok := ui.ids[m[1:len(m)-1]]
		if !ok {
			ui.t.Fatalf("no sample id for %s in %s", m, path)
		}
		return v
	})
}

// ---- 見本の表 ----

// adminSample は、GETの経路の型ごとの開くURL。URLの {名前} は見本のデータに置き換える。
// Who は "admin"・"site_admin"・""（セッションなし）。Kind は画面の型（docs/components.md の「画面の型」）。
type adminSample struct {
	Pattern, URL, Who, Template, Kind string
}

// 画面の型。kindOther は型の外（認証の画面等）で、全画面の共通の検査だけを当てる。
const (
	kindList    = "一覧"
	kindListAdd = "一覧＋追加"
	kindForm    = "作成・編集"
	kindDetail  = "詳細"
	kindConfirm = "削除の確認"
	kindAct     = "取り消せない操作の確認"
	kindOther   = "型の外"
)

var adminSamples = []adminSample{
	{"GET /admin", "/admin", "admin", "", kindOther}, // 転送だけ
	{"GET /admin/login", "/admin/login", "", "admin_login.html", kindOther},
	{"GET /admin/setup", "/admin/setup", "", "admin_setup.html", kindOther},
	{"GET /admin/passkeys", "/admin/passkeys", "admin", "admin_passkeys.html", kindOther},
	{"GET /admin/data-notice", "/admin/data-notice", "admin", "admin_data_notice.html", kindOther},
	{"GET /admin/passkeys/{id}/delete", "/admin/passkeys/{self_key}/delete", "admin", "admin_passkey_delete.html", kindConfirm},
	{"GET /admin/accounts", "/admin/accounts", "admin", "admin_accounts.html", kindList},
	{"GET /admin/accounts/new", "/admin/accounts/new", "admin", "admin_account_form.html", kindForm},
	{"GET /admin/accounts/{id}", "/admin/accounts/{self}", "admin", "admin_account.html", kindDetail},
	{"GET /admin/accounts/{id}", "/admin/accounts/{other}", "admin", "admin_account.html", kindDetail},
	{"GET /admin/accounts/{id}", "/admin/accounts/{stopped}", "admin", "admin_account.html", kindDetail},
	{"GET /admin/accounts/{id}/delete", "/admin/accounts/{other}/delete", "admin", "admin_account_delete.html", kindConfirm},
	{"GET /admin/accounts/{id}/passkeys/{cid}/delete", "/admin/accounts/{other}/passkeys/{other_key}/delete", "admin", "admin_account_passkey_delete.html", kindConfirm},
	{"GET /admin/news", "/admin/news", "admin", "admin_posts.html", kindList},
	{"GET /admin/news/new", "/admin/news/new", "admin", "admin_post_form.html", kindForm},
	{"GET /admin/news/{id}", "/admin/news/{post_draft}", "admin", "admin_post_form.html", kindForm},
	{"GET /admin/news/{id}", "/admin/news/{post_published}", "site_admin", "admin_post_form.html", kindForm},
	{"GET /admin/news/{id}", "/admin/news/{post_scheduled}", "admin", "admin_post_form.html", kindForm},
	{"GET /admin/news/{id}/delete", "/admin/news/{post_draft}/delete", "admin", "admin_post_delete.html", kindConfirm},
	{"GET /admin/news/{id}/line", "/admin/news/{post_published}/line", "site_admin", "admin_post_line.html", kindAct},
	{"GET /admin/news-categories", "/admin/news-categories", "site_admin", "admin_categories.html", kindListAdd},
	{"GET /admin/news-categories/{id}", "/admin/news-categories/{news_category}", "admin", "admin_category.html", kindForm},
	{"GET /admin/news-categories/{id}/delete", "/admin/news-categories/{news_category}/delete", "admin", "admin_category.html", kindConfirm},
	{"GET /admin/news-categories/{id}/delete", "/admin/news-categories/{news_category_unused}/delete", "admin", "admin_category.html", kindConfirm},
	{"GET /admin/catalog", "/admin/catalog", "admin", "admin_list.html", kindList},
	{"GET /admin/catalog/new", "/admin/catalog/new", "site_admin", "admin_form.html", kindForm},
	{"GET /admin/catalog/{id}", "/admin/catalog/{item_draft}", "admin", "admin_form.html", kindForm},
	{"GET /admin/catalog/{id}", "/admin/catalog/{item_scheduled}", "admin", "admin_form.html", kindForm},
	{"GET /admin/catalog/{id}", "/admin/catalog/{item_published}", "admin", "admin_form.html", kindForm},
	{"GET /admin/catalog/{id}/delete", "/admin/catalog/{item_draft}/delete", "admin", "admin_delete.html", kindConfirm},
	{"GET /admin/catalog/classifications/categories", "/admin/catalog/classifications/categories", "admin", "admin_classifications.html", kindListAdd},
	{"GET /admin/catalog/classifications/categories/{id}", "/admin/catalog/classifications/categories/{category}", "admin", "admin_classification.html", kindForm},
	{"GET /admin/catalog/classifications/categories/{id}/delete", "/admin/catalog/classifications/categories/{category}/delete", "admin", "admin_classification.html", kindConfirm},
	{"GET /admin/catalog/classifications/categories/{id}/delete", "/admin/catalog/classifications/categories/{category_unused}/delete", "admin", "admin_classification.html", kindConfirm},
	{"GET /admin/catalog/classifications/tags", "/admin/catalog/classifications/tags", "site_admin", "admin_classifications.html", kindListAdd},
	{"GET /admin/catalog/classifications/tags/{id}", "/admin/catalog/classifications/tags/{tag}", "admin", "admin_classification.html", kindForm},
	{"GET /admin/catalog/classifications/tags/{id}/delete", "/admin/catalog/classifications/tags/{tag_unused}/delete", "admin", "admin_classification.html", kindConfirm},
	{"GET /admin/shop/orders", "/admin/shop/orders", "admin", "admin_orders.html", kindList},
	{"GET /admin/shop/orders/{id}", "/admin/shop/orders/{order}", "admin", "admin_order.html", kindDetail},
	{"GET /admin/shop/orders/{id}", "/admin/shop/orders/{order_hand}", "admin", "admin_order.html", kindDetail},
	{"GET /admin/shop/orders/{id}", "/admin/shop/orders/{order_ship}", "admin", "admin_order.html", kindDetail},
	{"GET /admin/shop/orders/{id}/edit", "/admin/shop/orders/{order}/edit", "admin", "admin_order_edit.html", kindForm},
	{"GET /admin/shop/orders/{id}/edit", "/admin/shop/orders/{order_ship}/edit", "admin", "admin_order_edit.html", kindForm},
	{"GET /admin/shop/orders/{id}/resend", "/admin/shop/orders/{order_ship}/resend", "admin", "admin_order_resend.html", kindAct},
	{"GET /admin/shop/orders/{id}/edit", "/admin/shop/orders/{order_hand}/edit", "admin", "admin_order_edit.html", kindForm},
	{"GET /admin/shop/stock", "/admin/shop/stock", "site_admin", "admin_stock.html", kindList},
	{"GET /admin/shop/methods", "/admin/shop/methods", "admin", "admin_shipping.html", kindList},
	{"GET /admin/shop/methods/new", "/admin/shop/methods/new", "site_admin", "admin_method.html", kindForm},
	{"GET /admin/shop/methods/{id}", "/admin/shop/methods/{ship_method}", "admin", "admin_method.html", kindForm},
	{"GET /admin/shop/methods/{id}", "/admin/shop/methods/{ship_method_hand}", "site_admin", "admin_method.html", kindForm},
	{"GET /admin/shop/methods/{id}/delete", "/admin/shop/methods/{ship_method}/delete", "admin", "admin_method.html", kindConfirm},
	{"GET /admin/shop/classes", "/admin/shop/classes", "admin", "admin_classes.html", kindListAdd},
	{"GET /admin/shop/classes/{id}", "/admin/shop/classes/{ship_class}", "admin", "admin_class.html", kindForm},
	{"GET /admin/shop/classes/{id}", "/admin/shop/classes/{ship_class_default}", "site_admin", "admin_class.html", kindForm},
	{"GET /admin/shop/classes/{id}/delete", "/admin/shop/classes/{ship_class}/delete", "admin", "admin_class.html", kindConfirm},
	{"GET /admin/shop/zones", "/admin/shop/zones", "admin", "admin_zones.html", kindList},
	{"GET /admin/shop/zones/new", "/admin/shop/zones/new", "site_admin", "admin_zone.html", kindForm},
	{"GET /admin/shop/zones/{id}", "/admin/shop/zones/{ship_zone}", "admin", "admin_zone.html", kindForm},
	{"GET /admin/shop/zones/{id}/delete", "/admin/shop/zones/{ship_zone}/delete", "admin", "admin_zone.html", kindConfirm},
	{"GET /admin/shop/zone-presets/{preset}", "/admin/shop/zone-presets/eleven", "admin", "admin_zone_preset.html", kindAct},
	{"GET /admin/shop/rates/{id}", "/admin/shop/rates/{ship_method}", "site_admin", "admin_rates.html", kindForm},
	{"GET /admin/contact", "/admin/contact", "admin", "admin_messages.html", kindList},
	{"GET /admin/contact/all", "/admin/contact/all", "admin", "admin_messages.html", kindList},
	{"GET /admin/contact/{id}", "/admin/contact/{msg_unread}", "admin", "admin_message.html", kindDetail},
	{"GET /admin/contact/{id}", "/admin/contact/{msg_active}", "admin", "admin_message.html", kindDetail},
	{"GET /admin/contact/{id}", "/admin/contact/{msg_done}", "admin", "admin_message.html", kindDetail},
	{"GET /admin/contact/{id}", "/admin/contact/{msg_spam}", "admin", "admin_message.html", kindDetail},
	{"GET /admin/contact/{id}", "/admin/contact/{msg_anon}", "admin", "admin_message.html", kindDetail},
	{"GET /admin/contact/{id}/delete", "/admin/contact/{msg_done}/delete", "admin", "admin_message_delete.html", kindConfirm},
	{"GET /admin/contact/spam/delete", "/admin/contact/spam/delete", "admin", "admin_spam_delete.html", kindConfirm},
	{"GET /admin/pages", "/admin/pages", "site_admin", "admin_pages.html", kindList},
	{"GET /admin/pages/new", "/admin/pages/new", "admin", "admin_page_form.html", kindForm},
	{"GET /admin/pages/{id}", "/admin/pages/{page_draft}", "admin", "admin_page_form.html", kindForm},
	{"GET /admin/pages/{id}", "/admin/pages/{page_scheduled}", "admin", "admin_page_form.html", kindForm},
	{"GET /admin/pages/{id}", "/admin/pages/{page_published}", "site_admin", "admin_page_form.html", kindForm},
	{"GET /admin/pages/{id}/delete", "/admin/pages/{page_draft}/delete", "admin", "admin_page_delete.html", kindConfirm},
	{"GET /admin/media", "/admin/media", "site_admin", "admin_media.html", kindListAdd},
	{"GET /admin/media/{id}", "/admin/media/{media_used}", "admin", "admin_media_item.html", kindDetail},
	{"GET /admin/media/{id}", "/admin/media/{media_unused}", "site_admin", "admin_media_item.html", kindDetail},
	{"GET /admin/media/{id}/image", "/admin/media/{media_used}/image", "admin", "画像の本体", kindOther}, // HTMLでないので画面の検査は当たらない
	{"GET /admin/media/{id}/delete", "/admin/media/{media_unused}/delete", "admin", "admin_media_delete.html", kindConfirm},
	{"GET /admin/media/{id}/delete", "/admin/media/{media_used}/delete", "admin", "admin_media_delete.html", kindOther}, // 使用中は削除できないことを示す
	{"GET /admin/documents", "/admin/documents", "admin", "documents.html", kindList},
	{"GET /admin/documents/mine", "/admin/documents/mine", "admin", "documents_mine.html", kindList},
	{"GET /admin/documents/approvals", "/admin/documents/approvals", "admin", "documents_approvals.html", kindList},
	{"GET /admin/documents/new", "/admin/documents/new", "admin", "document_form.html", kindForm},
	{"GET /admin/documents/{id}", "/admin/documents/{doc_published}", "admin", "document.html", kindOther},
	{"GET /admin/documents/{id}/edit", "/admin/documents/{doc_draft}/edit", "admin", "document_form.html", kindForm},
	{"GET /admin/documents/{id}/share", "/admin/documents/{doc_published}/share", "admin", "document_share.html", kindForm},
	{"GET /admin/documents/{id}/approval", "/admin/documents/{doc_draft}/approval", "admin", "document_approval.html", kindForm},
	{"GET /admin/documents/{id}/reads", "/admin/documents/{doc_published}/reads", "admin", "document_reads.html", kindOther},
	{"GET /admin/documents/{id}/versions", "/admin/documents/{doc_published}/versions", "admin", "document_versions.html", kindOther},
	{"GET /admin/documents/{id}/versions/{version}", "/admin/documents/{doc_pending}/versions/{doc_pending_version}", "admin", "document.html", kindOther},
	{"GET /admin/documents/{id}/delete", "/admin/documents/{doc_published}/delete", "admin", "document_delete.html", kindConfirm},
	{"GET /admin/document-folders", "/admin/document-folders", "admin", "document_folders.html", kindListAdd},
	{"GET /admin/document-folders/{id}", "/admin/document-folders/{doc_folder}", "admin", "document_folder.html", kindForm},
	{"GET /admin/document-folders/{id}/delete", "/admin/document-folders/{doc_folder}/delete", "admin", "document_folder_delete.html", kindConfirm},
	{"GET /admin/documents/transfer", "/admin/documents/transfer", "admin", "document_transfer.html", kindListAdd},
	{"GET /admin/lending", "/admin/lending", "admin", "slips.html", kindList},
	{"GET /admin/lending/new", "/admin/lending/new", "admin", "slip_form.html", kindForm},
	{"GET /admin/lending/new", "/admin/lending/new", "site_admin", "slip_form.html", kindForm},
	{"GET /admin/lending/{id}", "/admin/lending/{lending_slip}", "admin", "slip.html", kindDetail},
	{"GET /admin/lending/{id}/cancel", "/admin/lending/{lending_slip}/cancel", "admin", "slip_cancel.html", kindAct},
	{"GET /admin/lending/{id}/edit", "/admin/lending/{lending_slip}/edit", "admin", "slip_edit.html", kindForm},
	{"GET /admin/lending/{id}/cancel-lines", "/admin/lending/{lending_slip}/cancel-lines?revision=1&item={lending_item}", "admin", "slip_cancel_lines.html", kindAct},
	{"GET /admin/lending-items", "/admin/lending-items", "admin", "items.html", kindListAdd},
	{"GET /admin/lending-items/{id}", "/admin/lending-items/{lending_item}", "admin", "item.html", kindDetail},
	{"GET /admin/lending-items/{id}", "/admin/lending-items/{lending_item_free}", "site_admin", "item.html", kindDetail},
	{"GET /admin/lending-items/{id}/edit", "/admin/lending-items/{lending_item}/edit", "admin", "item_form.html", kindForm},
	{"GET /admin/lending-items/{id}/delete", "/admin/lending-items/{lending_item_free}/delete", "admin", "item_delete.html", kindConfirm},
	{"GET /admin/records", "/admin/records", "admin", "records_kinds.html", kindList},
	{"GET /admin/records/{kind}", "/admin/records/daily_report", "admin", "records_list.html", kindList},
	{"GET /admin/records/{kind}", "/admin/records/equipment", "admin", "records_list.html", kindList},
	{"GET /admin/records/{kind}/new", "/admin/records/daily_report/new", "admin", "record_form.html", kindForm},
	{"GET /admin/records/{kind}/new", "/admin/records/equipment/new", "admin", "record_form.html", kindForm},
	{"GET /admin/records/{kind}/{id}", "/admin/records/daily_report/{rec_daily}", "admin", "record.html", kindDetail},
	{"GET /admin/records/{kind}/{id}", "/admin/records/equipment/{rec_equip}", "admin", "record.html", kindDetail},
	{"GET /admin/records/{kind}/{id}/edit", "/admin/records/daily_report/{rec_daily}/edit", "admin", "record_form.html", kindForm},
	{"GET /admin/records/{kind}/{id}/edit", "/admin/records/equipment/{rec_equip}/edit", "admin", "record_form.html", kindForm},
	{"GET /admin/records/{kind}/{id}/delete", "/admin/records/daily_report/{rec_daily}/delete", "admin", "record_delete.html", kindConfirm},
	{"GET /admin/records/deleted-owners", "/admin/records/deleted-owners", "admin", "records_deleted_owners.html", kindList},
	{"GET /admin/records/deleted-owners/{kind}/{owner}/delete", "/admin/records/deleted-owners/daily_report/{deleted_owner}/delete", "admin", "records_deleted_owner_delete.html", kindConfirm},
	{"GET /admin/mcp", "/admin/mcp", "admin", "admin_mcp.html", kindListAdd},
	{"GET /admin/mcp/features/{feature}/enable", "/admin/mcp/features/documents/enable", "admin", "admin_mcp_enable.html", kindOther},
	{"GET /admin/mcp/clients/{id}", "/admin/mcp/clients/{agent_client}", "admin", "admin_mcp_client.html", kindDetail},
	{"GET /admin/mcp/clients/{id}", "/admin/mcp/clients/{agent_claude}", "admin", "admin_mcp_client.html", kindDetail},
	{"GET /admin/mcp", "/admin/mcp", "site_admin", "admin_mcp.html", kindList},
	// 認可の要求は同じブラウザの古い手続きを消すので、続きの画面を先に開く
	{"GET /admin/agent/continue", "/admin/agent/continue", "admin", "admin_agent_flow.html", kindOther},
	{"GET /admin/agent/authorize", "/admin/agent/authorize?{agent_query}", "", "admin_agent_flow.html", kindOther},
}

// adminPostSamples は、成功したときに画面を返す送信（GETの経路が無い画面）。
var adminPostSamples = []struct {
	URL      string
	Values   url.Values
	Template string
}{
	{"/admin/accounts", url.Values{"name": {"見本の追加"}, "role": {"site_admin"}}, "admin_account_created.html"},
	{"/admin/accounts/{other}/setup-url", url.Values{}, "admin_account_created.html"},
	{"/admin/pages/preview", url.Values{"slug": {"new-page"}, "title": {"題"}, "body": {"## 見出し\n\n| a | b |\n|---|---|\n| [x](/about) | **y** |"}}, "admin_page_form.html"},
}

// adminFailure は、わざと失敗する送信の見本。Field はエラーを出す入力欄の id（空なら画面全体のエラー）、
// Kept は送った値のうち、応答の入力欄に残っているべきもの。
type adminFailure struct {
	URL    string
	Values url.Values
	Status int
	H1     string
	Field  string
	Kept   string
}

var adminFailures = []adminFailure{
	{"/admin/documents", url.Values{"title": {""}, "body": {"残す本文"}, "folder": {"0"}}, 400, "文書の作成", "document-title", "残す本文"},
	{"/admin/document-folders", url.Values{"name": {""}}, 400, "フォルダの管理", "folder-name", ""},
	{"/admin/lending/new", url.Values{"borrower": {"{lending_borrower}"}, "due_date": {"2099-01-01"}, "item": {"", "999999", ""}}, 400, "貸出の記録", "line-2-item", "2099-01-01"},
	{"/admin/lending/new", url.Values{"borrower": {"{lending_borrower}"}, "due_date": {"2000-01-01"}, "item": {"{lending_item_free}"}}, 400, "貸出の記録", "lending-due", "2000-01-01"},
	{"/admin/lending/new", url.Values{"due_date": {"2099-01-01"}, "item": {"{lending_item_free}"}}, 400, "貸出の記録", "lending-borrower", "2099-01-01"},
	{"/admin/lending/{lending_slip}/due", url.Values{"revision": {"1"}, "due_date": {"2000-01-01"}}, 400, "貸出の訂正", "lending-due", "2000-01-01"},
	{"/admin/lending/{lending_slip}/lines", url.Values{"revision": {"1"}, "item": {"999999"}}, 400, "貸出の訂正", "lending-add-item", ""},
	{"/admin/lending-items", url.Values{"name": {"残す名前"}, "asset_number": {"PC-001"}}, 400, "備品の一覧", "item-asset-number", "残す名前"},
	{"/admin/lending-items/{lending_item}/edit", url.Values{"name": {"残す名前"}, "asset_number": {"PC-999"}, "revision": {"1"}}, 400, "備品の編集", "item-asset-number", "残す名前"},
	{"/admin/catalog/classifications/categories", url.Values{"name": {"住宅"}}, 400, "カテゴリの管理", "classification-name", "住宅"},
	{"/admin/catalog/classifications/tags", url.Values{"name": {" "}}, 400, "タグの管理", "classification-name", ""},
	{"/admin/catalog/classifications/tags/{tag_unused}", url.Values{"name": {"新築"}}, 400, "タグの編集", "classification-name", "新築"},
	{"/admin/catalog", url.Values{"title": {""}, "body": {"残す本文"}}, 400, "カタログ項目の作成", "item-title", "残す本文"},
	{"/admin/catalog", url.Values{"title": {"残す題名"}, "class_id": {"999999"}}, 400, "カタログ項目の作成", "item-class", "残す題名"},
	{"/admin/shop/methods", url.Values{"name": {"残す名前"}, "needs_address": {"0"}, "flat_yen": {"0"}}, 400, "受け取り方の作成", "method-description", "残す名前"},
	{"/admin/shop/methods/{ship_method}", url.Values{"name": {""}, "counting": {"per_item"}, "free_from_yen": {"12345"}}, 400, "受け取り方の編集", "method-name", "12345"},
	{"/admin/shop/classes", url.Values{"name": {"残す名前"}, "per_box": {"0"}}, 400, "送料区分の管理", "class-per-box", "残す名前"},
	{"/admin/shop/classes/{ship_class}", url.Values{"name": {""}, "per_box": {"5"}}, 400, "送料区分の編集", "class-name", "5"},
	{"/admin/shop/zones", url.Values{"name": {""}, "pref": {"1"}}, 400, "地域の作成", "zone-name", ""},
	{"/admin/shop/rates/{ship_method}", url.Values{"rate-{ship_zone}-{ship_class}": {"800円"}}, 400, "送料の表: 宅配便", "", "800円"},
	{"/admin/shop/orders/{order}/edit", url.Values{"before": {"paid"}, "status": {"shipped"}, "carrier": {"ヤマト運輸"}, "tracking": {"残す 番号"}}, 400, "注文の編集", "order-tracking", "残す 番号"},
	{"/admin/shop/orders/{order}/edit", url.Values{"before": {"paid"}, "status": {"making"}, "carrier": {"other"}, "tracking": {"1234-5678"}}, 400, "注文の編集", "order-carrier-other", "1234-5678"},
	{"/admin/catalog/{item_draft}", url.Values{"title": {"残す題名"}, "new_tags": {strings.Repeat("長", 51)}}, 400, "カタログ項目の編集", "item-new-tags", "残す題名"},
	{"/admin/news", url.Values{"title": {""}, "body": {"残す本文"}}, 400, "お知らせの作成", "post-title", "残す本文"},
	{"/admin/news", url.Values{"title": {"残す題名"}, "category": {"999999"}}, 400, "お知らせの作成", "post-category", "残す題名"},
	{"/admin/news-categories", url.Values{"name": {"イベント"}}, 400, "お知らせのカテゴリの管理", "category-name", "イベント"},
	{"/admin/news-categories/{news_category_unused}", url.Values{"name": {" "}}, 400, "お知らせのカテゴリの編集", "category-name", ""},
	{"/admin/news/{post_draft}", url.Values{"title": {"残す題名"}, "published_at": {"2025/05/06"}}, 400, "お知らせの編集", "post-published-at", "残す題名"},
	{"/admin/accounts", url.Values{"name": {""}, "role": {"site_admin"}}, 400, "アカウントの追加", "account-name", ""},
	{"/admin/accounts/{self}/disable", url.Values{}, 409, "アカウント: ", "", ""},
	{"/admin/accounts/{other}/passkeys/{other_key}/delete", url.Values{}, 409, "アカウント: ", "", ""},
	{"/admin/pages", url.Values{"slug": {"news"}, "title": {"題"}, "body": {"残す本文"}}, 400, "固定ページの作成", "page-slug", "残す本文"},
	{"/admin/pages/{page_draft}", url.Values{"slug": {"about"}, "title": {"題"}, "body": {"残す本文"}}, 400, "固定ページの編集", "page-slug", "残す本文"},
	{"/admin/pages/preview", url.Values{"slug": {"new-page"}, "title": {""}, "body": {"残す本文"}}, 400, "固定ページの作成", "page-title", "残す本文"},
	{"/admin/pages", url.Values{"slug": {"wide"}, "title": {"題"}, "body": {"| a |\n|---|\n| x | y |"}}, 400, "固定ページの作成", "page-body", ""},
	{"/admin/contact/{msg_active}/note", url.Values{"note": {strings.Repeat("長", 2001)}}, 400, "お問い合わせ: 対応中の人", "contact-note", strings.Repeat("長", 2001)},
}

// ---- HTMLの解析 ----

type node struct {
	name     string
	attr     map[string]string
	children []*node
	parent   *node
	text     strings.Builder
}

func (n *node) has(class string) bool { return slices.Contains(strings.Fields(n.attr["class"]), class) }

// walk は自分と子孫を、文書の順にたどる。
func (n *node) walk(fn func(*node)) {
	fn(n)
	for _, c := range n.children {
		c.walk(fn)
	}
}

func (n *node) find(name string) []*node {
	var found []*node
	n.walk(func(m *node) {
		if m.name == name {
			found = append(found, m)
		}
	})
	return found
}

func (n *node) inside(name string) *node {
	for p := n.parent; p != nil; p = p.parent {
		if p.name == name {
			return p
		}
	}
	return nil
}

// textContent は子孫の文字をつなげる。
func (n *node) textContent() string {
	var b strings.Builder
	n.walk(func(m *node) { b.WriteString(m.text.String()) })
	return strings.Join(strings.Fields(b.String()), " ")
}

// parseHTML は標準の encoding/xml を、HTML向けの緩い設定で使って木を作る（依存を足さないため）。
func parseHTML(t *testing.T, body string) *node {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(body))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	root := &node{name: "#root", attr: map[string]string{}}
	cur := root
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("parse html: %v", err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			n := &node{name: strings.ToLower(v.Name.Local), attr: map[string]string{}, parent: cur}
			for _, a := range v.Attr {
				n.attr[strings.ToLower(a.Name.Local)] = a.Value
			}
			cur.children = append(cur.children, n)
			cur = n
		case xml.EndElement:
			for p := cur; p != nil; p = p.parent {
				if p.name == strings.ToLower(v.Name.Local) {
					cur = p.parent
					break
				}
			}
			if cur == nil {
				cur = root
			}
		case xml.CharData:
			cur.text.Write(v)
		}
	}
	return root
}

// ---- 検査 ----

var hiddenInputTypes = []string{"hidden", "submit", "button"}

// checkAdminPage は全画面に共通の検査をして、問題を返す。
func checkAdminPage(doc *node, kind string) []string {
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	h1s := doc.find("h1")
	if len(h1s) != 1 {
		add("h1 が %d 個（1個にする）", len(h1s))
	} else if titles := doc.find("title"); len(titles) == 1 {
		body, _, _ := strings.Cut(titles[0].textContent(), " - ")
		if h1 := h1s[0].textContent(); !strings.HasPrefix(h1, body) {
			add("<title>「%s」と h1「%s」が合わない（h1 は title の本体で始める）", body, h1)
		}
	}
	ids := map[string]bool{}
	doc.walk(func(n *node) {
		if id := n.attr["id"]; id != "" {
			if ids[id] {
				add("id「%s」が重複", id)
			}
			ids[id] = true
		}
	})
	labels := map[string]bool{}
	for _, l := range doc.find("label") {
		labels[l.attr["for"]] = true
	}
	doc.walk(func(n *node) {
		for _, a := range []string{"aria-describedby", "aria-controls", "aria-labelledby"} {
			for _, ref := range strings.Fields(n.attr[a]) {
				if !ids[ref] {
					add("%s の参照先「%s」が無い", a, ref)
				}
			}
		}
		if f := n.attr["for"]; n.name == "label" && f != "" && !ids[f] {
			add("label for の参照先「%s」が無い", f)
		}
	})
	groups := map[string]int{}
	for _, name := range []string{"input", "select", "textarea"} {
		for _, n := range doc.find(name) {
			if slices.Contains(hiddenInputTypes, n.attr["type"]) {
				continue
			}
			if !labels[n.attr["id"]] && n.inside("label") == nil && n.attr["aria-label"] == "" {
				add("%s（name=%s）にラベルが無い", name, n.attr["name"])
			}
			if t := n.attr["type"]; t == "radio" || t == "checkbox" {
				groups[n.attr["name"]]++
			}
		}
	}
	for _, n := range doc.find("input") {
		if t := n.attr["type"]; (t == "radio" || t == "checkbox") && groups[n.attr["name"]] > 1 {
			if fs := n.inside("fieldset"); fs == nil || len(fs.find("legend")) == 0 {
				add("同じ名前（%s）の選択肢が fieldset・legend の中に無い", n.attr["name"])
			}
		}
	}
	for _, f := range doc.find("form") {
		if strings.EqualFold(f.attr["method"], "post") {
			found := false
			for _, in := range f.find("input") {
				found = found || in.attr["name"] == "csrf_token"
			}
			if !found {
				add("POST のフォーム（%s）に csrf_token が無い", f.attr["action"])
			}
		}
	}
	for _, m := range doc.find("main") {
		for _, name := range []string{"ul", "ol"} {
			for _, l := range m.find(name) {
				if l.attr["class"] == "" && l.attr["role"] == "" {
					add("main の中の素の %s（クラスを付けるか、表・段落にする）", name)
				}
			}
		}
	}
	for _, tbl := range doc.find("table") {
		if len(tbl.find("caption")) == 0 {
			add("table に caption が無い")
		}
		for _, th := range tbl.find("th") {
			if th.attr["scope"] == "" {
				add("th に scope が無い")
			}
		}
		for _, td := range tbl.find("td") {
			td.walk(func(n *node) {
				if n.has("btn-danger") {
					add("表の中に btn-danger（表の削除は確認画面へのリンクにする）")
				}
				if n.name == "form" && !n.has("inline-form") && !n.has("label-form") {
					add("表の中のフォーム（%s）に inline-form が無い", n.attr["action"])
				}
			})
		}
	}
	main := doc.find("main")
	switch kind {
	case kindConfirm:
		ok := false
		for _, bar := range doc.find("div") {
			if !bar.has("action-bar") {
				continue
			}
			var danger, back int
			bar.walk(func(n *node) {
				if n.name == "button" && n.has("btn-danger") {
					danger++
				}
				if n.name == "a" && n.has("btn-secondary") && n.textContent() == "削除せずに戻る" {
					back++
				}
			})
			ok = ok || (danger == 1 && back == 1)
		}
		if !ok {
			add("削除の確認に、btn-danger の送信ボタンと「削除せずに戻る」（btn-secondary）を並べた action-bar が無い")
		}
	case kindAct:
		if h1 := doc.find("h1"); len(h1) != 1 || !strings.HasSuffix(h1[0].textContent(), "の確認") {
			add("取り消せない操作の確認の h1 が「〜の確認」でない")
		}
		ok := false
		for _, bar := range doc.find("div") {
			if !bar.has("action-bar") {
				continue
			}
			var primary, danger, back int
			bar.walk(func(n *node) {
				if n.name == "button" && n.has("btn-primary") {
					primary++
				}
				if n.name == "button" && n.has("btn-danger") {
					danger++
				}
				if n.name == "a" && n.has("btn-secondary") && strings.HasSuffix(n.textContent(), "ずに戻る") && n.textContent() != "削除せずに戻る" {
					back++
				}
			})
			ok = ok || (primary == 1 && danger == 0 && back == 1)
		}
		if !ok {
			add("取り消せない操作の確認に、btn-primary の送信ボタンと「〜ずに戻る」（btn-secondary）を並べた action-bar が無い")
		}
	case kindList, kindListAdd:
		hasEmpty := false
		if len(main) == 1 {
			for _, c := range main[0].children {
				hasEmpty = hasEmpty || (c.name == "p" && strings.HasSuffix(c.textContent(), "はまだありません。"))
			}
		}
		if len(doc.find("table")) == 0 && !hasEmpty {
			add("一覧に、表も、空のときの1文（「〜はまだありません。」）も無い")
		}
	}
	return problems
}

// accountRoutes は、一般ユーザーが通ってよい管理画面の経路です。足すときは、その画面が公開サイトの編集やアカウントの
// 管理に当たらないことを確かめてから足す。
var accountRoutes = []string{
	"GET /admin", "GET /admin/login", "GET /admin/setup", "POST /admin/logout", "GET /admin/data-notice",
	"GET /admin/passkeys", "POST /admin/passkeys/{id}/label", "GET /admin/passkeys/{id}/delete", "POST /admin/passkeys/{id}/delete",
	"POST /admin/webauthn/register/begin", "POST /admin/webauthn/register/finish", "POST /admin/webauthn/login/begin", "POST /admin/webauthn/login/finish",
	"GET /admin/agent/authorize", "GET /admin/agent/continue", "POST /admin/agent/approve", // 接続の同意。文書のツールだけに使える
	"GET /admin/documents", "GET /admin/documents/mine", "GET /admin/documents/approvals", "GET /admin/documents/new", "POST /admin/documents",
	"GET /admin/document-folders", "POST /admin/document-folders", "GET /admin/document-folders/{id}", "POST /admin/document-folders/{id}",
	"GET /admin/document-folders/{id}/delete", "POST /admin/document-folders/{id}/delete",
	"GET /admin/documents/{id}", "GET /admin/documents/{id}/edit", "POST /admin/documents/{id}/edit", "POST /admin/documents/{id}/publish",
	"POST /admin/documents/{id}/revise", "POST /admin/documents/{id}/withdraw", "GET /admin/documents/{id}/share", "POST /admin/documents/{id}/share",
	"GET /admin/documents/{id}/approval", "POST /admin/documents/{id}/approval", "GET /admin/documents/{id}/reads", "GET /admin/documents/{id}/versions",
	"GET /admin/documents/{id}/versions/{version}", "POST /admin/documents/{id}/versions/{version}/approve", "POST /admin/documents/{id}/versions/{version}/reject",
	"GET /admin/documents/{id}/delete", "POST /admin/documents/{id}/delete",
	// 貸出: 読むだけ。伝票の記録・返却・取消・訂正と、備品の追加・編集・削除は、ここに入れない（一般ユーザーには403）
	"GET /admin/lending", "GET /admin/lending/{id}", "GET /admin/lending-items", "GET /admin/lending-items/{id}",
	"GET /admin/records", "GET /admin/records/{kind}", "GET /admin/records/{kind}/new", "POST /admin/records/{kind}",
	"GET /admin/records/{kind}/{id}", "GET /admin/records/{kind}/{id}/edit", "POST /admin/records/{kind}/{id}/edit",
	"GET /admin/records/{kind}/{id}/delete", "POST /admin/records/{kind}/{id}/delete",
}

// TestRoleUser_ReachesOnlyAccountRoutes は、登録された全ての管理画面の経路を一般ユーザーで開き、
// accountRoutes に無い経路が403になることを確かめる。経路を足すと、自動で対象になる。
// 不変条件: AUTH-INV-26
func TestRoleUser_ReachesOnlyAccountRoutes(t *testing.T) {
	ui := setupAdminUI(t, false)
	cookie, _ := authtest.NewAccountSession(t, ui.db, "user")
	ui.cookies["user"] = cookie
	ui.csrf["user"] = authtest.CSRFToken(t, ui.routes, "/admin/passkeys", cookie)
	wildcard := regexp.MustCompile(`\{[^}]+\}`)
	seen := 0
	for _, p := range ui.patterns {
		method, path, ok := strings.Cut(p, " ")
		if !ok || !strings.HasPrefix(path, "/admin") || strings.HasPrefix(path, "/admin/static/") || slices.Contains(accountRoutes, p) {
			continue
		}
		seen++
		target := wildcard.ReplaceAllString(path, "1")
		var w *httptest.ResponseRecorder
		if method == http.MethodGet {
			w = ui.get("user", target)
		} else {
			w = ui.post("user", target, nil)
		}
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: 一般ユーザーに %d（403のはず）", p, w.Code)
		}
	}
	if seen < 30 {
		t.Fatalf("見た経路が少なすぎる: %d", seen)
	}
	for _, path := range []string{"/admin/news", "/admin/accounts"} {
		if strings.Contains(ui.get("user", "/admin/passkeys").Body.String(), `href="`+path+`"`) {
			t.Errorf("一般ユーザーのナビに %s が出ている", path)
		}
	}
	if w := ui.get("user", "/admin"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/documents" {
		t.Fatalf("/admin: %d %s", w.Code, w.Header().Get("Location"))
	}
}

// 表の中のフォームの検査が、クラスの無いフォームを見つけることを確かめる。
func TestAdminUI_CheckerFindsTableFormWithoutClass(t *testing.T) {
	table := func(class string) string {
		return `<html><head><title>x</title></head><body><main><h1>x</h1><table><caption>x</caption><tr><th scope="col">x</th></tr><tr><td><form method="post" action="/x"` + class + `><input type="hidden" name="csrf_token" value="x"></form></td></tr></table></main></body></html>`
	}
	has := func(problems []string) bool {
		return strings.Contains(strings.Join(problems, "\n"), "inline-form")
	}
	if !has(checkAdminPage(parseHTML(t, table("")), kindOther)) {
		t.Error("form without a class was not reported")
	}
	for _, class := range []string{` class="inline-form"`, ` class="label-form"`} {
		if has(checkAdminPage(parseHTML(t, table(class)), kindOther)) {
			t.Errorf("%s was reported", class)
		}
	}
}

// TestAdminUI_ListScreensUseHeader は、一覧の画面の先頭が共通の部品でできていること、
// 実測のテスト（test/browser/layout_consistency_test.go）の対象に全部の一覧が入っていることを確かめる。
func TestAdminUI_ListScreensUseHeader(t *testing.T) {
	measured, err := os.ReadFile("browser/layout_consistency_test.go")
	if err != nil {
		t.Fatal(err)
	}
	templates := map[string]bool{}
	for _, s := range adminSamples {
		if s.Kind != kindList && s.Kind != kindListAdd {
			continue
		}
		templates[s.Template] = true
		if !strings.Contains(string(measured), `"`+s.Pattern[len("GET "):]+`"`) {
			t.Errorf("%s: 実測のテストの listScreens に足す", s.Pattern)
		}
	}
	files := must(filepath.Glob("../features/*/views/*.html"))
	seen := 0
	for _, file := range files {
		if !templates[filepath.Base(file)] {
			continue
		}
		seen++
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `{{template "list-header"`) || strings.Contains(string(b), "<h1") {
			t.Errorf("%s: 一覧の先頭は部品 list-header で書く", file)
		}
	}
	if seen < 10 {
		t.Fatalf("見た一覧が少なすぎる: %d", seen)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// TestAdminUI_AllPagesFollowStandard は、全管理画面を見本のデータで開き、UI標準の構造を満たすかを確かめる。
// 不変条件ではなく、docs/components.md の「画面の型」の検査。
func TestAdminUI_AllPagesFollowStandard(t *testing.T) {
	full := setupAdminUI(t, true)
	empty := setupAdminUI(t, false)

	// 登録された GET /admin の経路に、全部見本があること
	covered := map[string]bool{}
	for _, s := range adminSamples {
		covered[s.Pattern] = true
	}
	for _, p := range full.patterns {
		if !strings.HasPrefix(p, "GET /admin") || strings.HasPrefix(p, "GET /admin/static/") {
			continue
		}
		if !covered[p] {
			t.Errorf("経路 %s の見本が adminSamples に無い（開くURLと画面の型を書く）", p)
		}
	}

	check := func(label string, w *httptest.ResponseRecorder, kind string) {
		t.Helper()
		if w.Code >= 300 && w.Code < 400 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			return
		}
		// 管理画面は前段（Cloudflareのメールの難読化等）に書き換えさせない
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-transform") || !strings.Contains(cc, "no-store") {
			t.Errorf("%s: Cache-Control %q（no-store と no-transform が要る）", label, cc)
		}
		if !strings.Contains(w.Body.String(), `name="robots" content="noindex`) {
			t.Errorf("%s: 管理画面は noindex のままにする", label)
		}
		// 管理画面の枠を通り、公開ページと別の色（style.css の :root.admin-area）になる
		if !strings.Contains(w.Body.String(), `<html lang="ja" class="admin-area">`) {
			t.Errorf("%s: 管理画面は admin-shell の <html class=\"admin-area\"> で描く", label)
		}
		for _, p := range checkAdminPage(parseHTML(t, w.Body.String()), kind) {
			t.Errorf("%s: %s", label, p)
		}
	}
	for _, s := range adminSamples {
		w := full.get(s.Who, full.expand(s.URL))
		if s.Template == "" {
			if w.Code != http.StatusSeeOther {
				t.Errorf("%s: 転送のはずが %d", s.URL, w.Code)
			}
			continue
		}
		if w.Code != http.StatusOK {
			t.Errorf("%s（%s）: %d", s.URL, s.Who, w.Code)
			continue
		}
		check(s.URL+"（データあり）", w, s.Kind)
		if !strings.Contains(s.URL, "{") {
			who := s.Who
			if who == "site_admin" {
				who = "admin"
			}
			if w := empty.get(who, s.URL); w.Code == http.StatusOK {
				check(s.URL+"（空）", w, s.Kind)
			}
		}
		// 管理者だけの画面をメンバーで開くと拒否される（権限の検査は各機能のテストが受け持つ）
		if s.Who == "admin" {
			if w := full.get("site_admin", full.expand(s.URL)); w.Code == http.StatusOK {
				check(s.URL+"（メンバー）", w, s.Kind)
			}
		}
	}
	for _, s := range adminPostSamples {
		w := full.post("admin", full.expand(s.URL), s.Values)
		if w.Code != http.StatusOK {
			t.Errorf("POST %s: %d", s.URL, w.Code)
			continue
		}
		check("POST "+s.URL, w, kindOther)
	}
	for _, f := range adminFailures {
		values := url.Values{}
		for k, v := range f.Values {
			k = full.expand(k) // 欄の名前にも識別子が入る（例: 送料の表の枠）
			values[k] = slices.Clone(v)
			for i := range values[k] {
				values[k][i] = full.expand(values[k][i]) // 見本のデータの識別子（例: 選ぶ備品）
			}
		}
		w := full.post("admin", full.expand(f.URL), values)
		label := "失敗 POST " + f.URL
		if w.Code != f.Status {
			t.Errorf("%s: 状態コード %d（期待 %d）", label, w.Code, f.Status)
			continue
		}
		doc := parseHTML(t, w.Body.String())
		check(label, w, kindOther)
		if h1s := doc.find("h1"); len(h1s) != 1 || !strings.HasPrefix(h1s[0].textContent(), f.H1) {
			t.Errorf("%s: 見出しが送る前の画面と違う", label)
		}
		if f.Field == "" {
			alerts := 0
			doc.walk(func(n *node) {
				if n.attr["role"] == "alert" && n.textContent() != "" {
					alerts++
				}
			})
			if alerts == 0 {
				t.Errorf("%s: 画面全体のエラー（role=alert）が無い", label)
			}
		} else {
			var field *node
			doc.walk(func(n *node) {
				if n.attr["id"] == f.Field {
					field = n
				}
			})
			if field == nil || field.attr["aria-invalid"] != "true" || !strings.Contains(field.attr["aria-describedby"], f.Field+"-error") {
				t.Errorf("%s: 入力欄 %s にエラー（aria-invalid と -error の文）が無い", label, f.Field)
			}
			doc.walk(func(n *node) {
				if n.attr["role"] == "alert" && n.textContent() != "" {
					t.Errorf("%s: 欄のエラーなのに、画面全体のエラーも出ている", label)
				}
			})
		}
		if f.Kept != "" {
			kept := false
			doc.walk(func(n *node) {
				kept = kept || (n.name == "input" && n.attr["value"] == f.Kept) || (n.name == "textarea" && strings.TrimSpace(n.text.String()) == f.Kept)
			})
			if !kept {
				t.Errorf("%s: 送った値「%s」が入力欄に残っていない", label, f.Kept)
			}
		}
	}
}

// TestAdminUI_TemplatesAndRoutesHaveSamples は、見本の表が漏れていないことを、ソースと突き合わせて確かめる。
// 管理画面のテンプレートを足したのに見本を書かなかった場合、管理画面の経路を IsolatedMux 以外に登録した場合に落ちる。
func TestAdminUI_TemplatesAndRoutesHaveSamples(t *testing.T) {
	sampled := map[string]bool{}
	for _, s := range adminSamples {
		sampled[s.Template] = true
	}
	for _, s := range adminPostSamples {
		sampled[s.Template] = true
	}
	files, err := filepath.Glob("../features/*/views/admin_*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		if strings.HasSuffix(name, "_layout.html") {
			continue
		}
		if !sampled[name] {
			t.Errorf("テンプレート %s を描く見本が adminSamples・adminPostSamples に無い", f)
		}
	}

	registered := map[string]bool{}
	for _, p := range setupAdminUI(t, false).patterns {
		registered[p] = true
	}
	literal := regexp.MustCompile(`"(GET /admin[A-Za-z0-9_/{}.-]*)"`)
	err = filepath.WalkDir("../features", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		// 管理者認証の提供者を置き換える機能の経路は、この見本の構成に入らない（federated_auth_test.go で確かめる）
		if strings.Contains(filepath.ToSlash(path), "features/auth/oidcop/") || strings.Contains(filepath.ToSlash(path), "features/federatedauth/") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range literal.FindAllStringSubmatch(string(src), -1) {
			if !registered[m[1]] {
				t.Errorf("%s の経路 %s が IsolatedMux に登録されていない（管理画面は独立経路に登録する）", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// 公開ページは書き換えを止めない（Cloudflareのメールの難読化に任せる）。管理画面だけが no-transform。
// ナビの印は、一覧そのものなら page、配下の画面なら true になること。カタログの公開ページも同じ。
func TestAdminUI_NavCurrent(t *testing.T) {
	ui := setupAdminUI(t, true)
	for _, c := range []struct{ who, path, want string }{
		{"admin", "/admin/catalog", `<a href="/admin/catalog" aria-current="page">`},
		{"admin", "/admin/catalog/{item_draft}", `<a href="/admin/catalog" aria-current="true">`},
		{"admin", "/admin/catalog/classifications/categories", `<a href="/admin/catalog" aria-current="true">`},
		{"admin", "/admin/shop/orders", `<a href="/admin/shop/orders" aria-current="page">`},
		{"admin", "/admin/shop/orders/{order}", `<a href="/admin/shop/orders" aria-current="true">`},
		{"admin", "/admin/shop/orders/{order}/edit", `<a href="/admin/shop/orders" aria-current="true">`},
		{"admin", "/admin/shop/stock", `<a href="/admin/shop/stock" aria-current="page">`},
		{"admin", "/admin/shop/methods", `<a href="/admin/shop/methods" aria-current="page">`},
		{"admin", "/admin/shop/classes/{ship_class}", `<a href="/admin/shop/methods" aria-current="true">`},
		{"admin", "/admin/shop/zones/{ship_zone}", `<a href="/admin/shop/methods" aria-current="true">`},
		{"site_admin", "/admin/shop/rates/{ship_method}", `<a href="/admin/shop/methods" aria-current="true">`},
		{"", "/catalog", `<a href="/catalog" aria-current="page">`},
		{"", "/catalog?q=x", `<a href="/catalog" aria-current="page">`},
		{"", "/catalog/{item_published}", `<a href="/catalog" aria-current="true">`},
	} {
		body := ui.get(c.who, ui.expand(c.path)).Body.String()
		if !strings.Contains(body, c.want) {
			t.Errorf("%s: missing %s", c.path, c.want)
		}
		if got := strings.Count(body, "aria-current"); got != 1 {
			t.Errorf("%s: aria-current が %d 個", c.path, got)
		}
	}
}

func TestAdminUI_NoTransformOnlyOnAdmin(t *testing.T) {
	ui := setupAdminUI(t, false)
	for _, path := range []string{"/", "/privacy", "/news", "/catalog", "/contact"} {
		if cc := ui.get("", path).Header().Get("Cache-Control"); strings.Contains(cc, "no-transform") {
			t.Errorf("%s must not set no-transform: %q", path, cc)
		}
	}
	if w := ui.post("admin", "/admin/catalog/classifications/tags", url.Values{"name": {""}}); !strings.Contains(w.Header().Get("Cache-Control"), "no-transform") {
		t.Errorf("admin form responses must set no-transform")
	}
}
