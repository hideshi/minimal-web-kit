package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"minimal-web-kit/features"
	"minimal-web-kit/features/auth"
	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/features/catalog"
	"minimal-web-kit/features/contact"
	"minimal-web-kit/features/news"
	"minimal-web-kit/features/pages"
	"minimal-web-kit/features/shop"
	"minimal-web-kit/internal/app"
	"minimal-web-kit/internal/store"
)

// TestAdminScreenshots は、主な管理画面（画面の型ごと・空の状態・入力の失敗）を2つの幅で撮り、
// test/browser/shots/ に書き出します。画像は自動で比べず、人かAIが見て、余白・並び・文の崩れを確かめます
// （docs/plans/admin-ui-standard-plan.md 7節）。構造の検査は test/admin_ui_test.go が受け持ちます。
func TestAdminScreenshots(t *testing.T) {
	t.Setenv("AUTH_ORIGIN", "")
	t.Setenv("AUTH_RP_ID", "")
	// LINEでの一斉配信の画面を撮るため、設定を有効にする（送信はしない。LINE へは通信しない）
	lineSecret := filepath.Join(t.TempDir(), "line-secret")
	if err := os.WriteFile(lineSecret, []byte("sample-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SITE_URL", "https://example.com")
	t.Setenv("SITE_NAME", "見本のサイト")
	t.Setenv("LINE_CHANNEL_ID", "1234567890")
	t.Setenv("LINE_CHANNEL_SECRET_FILE", lineSecret)
	// 物販の送料の管理画面を撮るため、決済の鍵の置き場を見本の値で埋める（届け先は偽の Stripe から読む。Stripe へは通信しない）
	for env, value := range map[string]string{"SHOP_STRIPE_SECRET_KEY_FILE": "sk_test_shots", "MAIL_API_KEY_FILE": "mailkey_sample", "SHOP_STRIPE_WEBHOOK_SECRET_FILE": "whsec_shots"} {
		file := filepath.Join(filepath.Dir(lineSecret), env)
		if err := os.WriteFile(file, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(env, file)
	}
	stripe := newCheckoutStripe(t) // 注文の詳細の届け先を返す偽の Stripe
	stripe.deliver = "福岡県"
	t.Setenv("SHOP_STRIPE_API_BASE", stripe.srv.URL)
	for env, value := range map[string]string{"SHOP_STOCK_LEAD_TIME": "ご入金の確認後、5日以内に発送します。", "SHOP_LEGAL_PAGE_PATH": "/legal",
		"SHOP_ACCEPTANCE_MAIL": "", "SHOP_SHIPMENT_MAIL": "on", "SHOP_STRIPE_CHECKOUT_HOSTS": "", "SHOP_MAIL_FROM": "shop@example.test", "SHOP_SELLER_NAME": "見本の工房",
		"SHOP_SELLER_ADDRESS": "東京都見本区見本1-2-3", "SHOP_SELLER_PHONE": "03-0000-0000", "MAIL_PROVIDER": "sendgrid", "SHOP_MAIL_API_BASE": "https://mail.invalid"} {
		t.Setenv(env, value)
	}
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
	reg.Register(contact.NewFeature(logger))
	reg.Register(pages.NewFeature(logger))
	reg.Register(shop.NewFeature(logger))
	for _, f := range reg.All() {
		if err := f.Init(core.DB()); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.BuildRoutes(core, reg, false, logger)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(routes)
	t.Cleanup(srv.Close)
	db := core.DB()
	cookie, self := authtest.NewAccountSession(t, db, "admin")
	authtest.NewCredential(t, db, self, "管理者のPC")
	_, other := authtest.NewAccountSession(t, db, "site_admin")
	authtest.NewCredential(t, db, other, "メンバーのキー")

	dir := "shots"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t)
	b.do(t, setCookie(srv.URL, cookie))
	// capture は、今開いている画面を2つの幅で撮る
	capture := func(name string) {
		t.Helper()
		for _, width := range []int64{1100, 360} {
			ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
			if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 800)); err != nil {
				cancel()
				t.Fatal(err)
			}
			buf, err := chromedp.Run(ctx, chromedp.FullScreenshot(85))
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.jpg", name, width)), buf, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		// 表の横スクロールのしきい値（docs/components.md の3節）: 幅600px以上は全部の表、
		// 360px以上は4列までの表を、折り返して収める。本文の表は長いURL等があるため対象にしない
		for _, width := range []int64{1100, 768, 600, 390, 360} {
			ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
			_, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 800))
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			maxColumns := 4
			if width >= 600 {
				maxColumns = 99
			}
			got := evaluate[string](t, b, fmt.Sprintf(`Array.from(document.querySelectorAll(".table-container"))
				.filter(c => !c.closest(".richtext") && (c.querySelector(".table-stack") || c.querySelector("table").rows[0].cells.length <= %d) && c.scrollWidth > c.clientWidth)
				.map(c => c.querySelector("caption").textContent + ": " + (c.scrollWidth - c.clientWidth) + "px").join(", ")`, maxColumns))
			if got != "" {
				t.Errorf("%s: 幅%dpxで表が横に動く（%s）", name, width, got)
			}
		}
	}
	shoot := func(name, path string) {
		t.Helper()
		b.do(t, chromedp.Navigate(srv.URL+path))
		capture(name)
	}

	// 空の状態
	shoot("01-catalog-list-empty", "/admin/catalog")
	shoot("02-categories-empty", "/admin/catalog/classifications/categories")
	shoot("90-shop-methods-empty", "/admin/shop/methods")
	shoot("99-shop-zones-empty", "/admin/shop/zones")

	// データあり
	ctx := context.Background()
	items := catalog.NewStore(db)
	category, _ := items.SaveClassification(ctx, "categories", 0, "住宅")
	tag, _ := items.SaveClassification(ctx, "tags", 0, "新築")
	item, _ := items.Save(ctx, 0, catalog.Input{Title: "見本の項目", CategoryID: category, TagIDs: []int64{tag}})
	posts := news.NewPostStore(db)
	newsCategory, _ := posts.SaveCategory(ctx, 0, "イベント")
	post, _ := posts.CreateWithCover(ctx, "見本のお知らせ", "本文 [詳しく](/about)", time.Time{}, "", newsCategory)
	_ = posts.Publish(ctx, post)
	shoot("03-catalog-list", "/admin/catalog")
	shoot("04-categories", "/admin/catalog/classifications/categories")
	shoot("05-catalog-form", fmt.Sprintf("/admin/catalog/%d", item))
	shoot("06-catalog-delete", fmt.Sprintf("/admin/catalog/%d/delete", item))
	shoot("07-news-list", "/admin/news")
	shoot("08-news-form", fmt.Sprintf("/admin/news/%d", post))
	shoot("08b-news-categories", "/admin/news-categories")
	shoot("08c-news-public-list", "/news")
	shoot("08d-news-public-show", fmt.Sprintf("/news/%d", post))
	// LINEでの一斉配信: 確認の画面と、送った後・結果が分からないときの編集の画面
	shoot("08e-news-line-confirm", fmt.Sprintf("/admin/news/%d/line", post))
	now := time.Now().Unix()
	for _, s := range []struct {
		name, title string
		sent        any
		uncertain   int
	}{{"08f-news-line-sent", "LINEで知らせたお知らせ", now, 0}, {"08g-news-line-pending", "LINEに届いたか分からないお知らせ", nil, 1}} {
		id, _ := posts.Create(ctx, s.title, "本文")
		_ = posts.Publish(ctx, id)
		if _, err := db.Exec("INSERT INTO news_line_broadcasts (post_id, retry_key, message, key_first_sent_at, in_flight, uncertain, created_at, sent_at) VALUES (?, 'k', 'm', ?, 0, ?, ?, ?)",
			id, now, s.uncertain, now, s.sent); err != nil {
			t.Fatal(err)
		}
		shoot(s.name, fmt.Sprintf("/admin/news/%d", id))
	}
	shoot("09-account-detail", fmt.Sprintf("/admin/accounts/%d", other))
	shoot("10-passkeys", "/admin/passkeys")
	inbox := contact.NewStore(db)
	msg, _ := inbox.Save(ctx, contact.Input{Name: "見本の人", ReplyTo: "reply@example.com", Body: "見本のお問い合わせです。\n\n2段落目です。"}, contact.Limits{Hourly: 10, Daily: 10, Unread: 10})
	_, _ = inbox.Save(ctx, contact.Input{Body: "無記名のお問い合わせ"}, contact.Limits{Hourly: 10, Daily: 10, Unread: 10})
	shoot("12-contact-form", "/contact")
	shoot("13-contact-inbox", "/admin/contact")
	shoot("14-contact-message", fmt.Sprintf("/admin/contact/%d", msg))
	pageStore := pages.NewStore(db)
	page, _ := pageStore.Save(ctx, 0, pages.Input{Slug: "about", Title: "会社概要", NavOrder: "1", Body: "## 概要\n小さなチームで、個人情報を集めないWebサイトを作っています。\n詳しくは[お知らせ](/news)をご覧ください。\n\n表: 会社の情報\n| 項目 | 内容 |\n|---|---|\n| 社名 | 例の会社 |\n| 所在地 | 東京都 |\n| 有効にするコマンド | make add-catalog |\n| 資料 | https://github.com/hideshi/minimal-web-kit/blob/main/docs/data-inventory.md |\n\n表: 機能と設定\n| 機能 | 有効にするコマンド | 設定 | 説明 |\n|---|---|---|---|\n| カタログ | make add-catalog | なし | 項目の一覧と詳細 |\n| お問い合わせ | make add-contact | CONTACT_RETENTION_DAYS | 受信箱。internationalization のような長い単語も入れる |\n\n### 大切にしていること\n- 取得するデータを減らす\n- **依存**を減らす\n1. 計画\n2. 実装"}, nil)
	_ = pageStore.SetPublished(ctx, page, true)
	shoot("15-page-public", "/about")
	// 切り口ごとのLP（ヒーロー・ボタン・カード）
	lp, _ := pageStore.Save(ctx, 0, pages.Input{Slug: "lp-switch", Title: "WordPress から、手間とリスクの少ないホームページへ", Body: "ヒーロー: 会社案内やお知らせが中心のホームページを、必要な機能だけで作り、運用する仕組みです。更新や管理の手間と、情報漏えいのリスクを減らします。\nボタン: [ご相談・お問い合わせ](/contact)\nボタン: [機能の一覧を見る](/about)\n\n## 乗り換えると変わること\nカード: 預かる情報が少ない | 氏名や連絡先を初期設定では集めません。漏れて困る情報が最初から少なくなります。\nカード: 更新する部品が少ない | アプリの更新は、実行ファイル1つを置き換えるだけです。\nカード: 足しても崩れにくい | 機能を足して決まりと食い違うと、公開前の自動の検査で止まります。\n\n## 記事は引き継げます\nカード: 移るもの | お知らせ・固定ページ・画像を下書きとして移します。\nカード: 移らないもの | テーマとプラグインの見た目と機能は作り直します。\n\nボタン: [ご相談・お問い合わせ](/contact)"}, nil)
	_ = pageStore.SetPublished(ctx, lp, true)
	shoot("15b-page-lp", "/lp-switch")
	// トップページ等の部品（紹介サイトのトップを、固定ページの部品だけで書き直したもの。docs/plans/home-page-plan.md 8節）
	home, _ := pageStore.Save(ctx, 0, pages.Input{Slug: "home-parts", Title: "集めない。増やさない。テストで守る。", Body: "ヒーロー: 個人情報と依存を最小にしたWebアプリを、AIと一緒に安全に作るためのGoのひな形です。\nボタン: [GitHubでキットを入手する](https://github.com/hideshi/minimal-web-kit)\nボタン: [特長を見る](#features)\n\n目次: このページの目次\n\n## 特長 {#features}\nカード: 集めない | 氏名や連絡先を初期設定では集めません。\nカード: 増やさない | 直接の依存は SQLite のドライバだけです。\nカード: テストで守る | 決まりは文書に書くだけでなく、テストで確かめます。\n\n## お客様の声 {#voices}\n引用: 管理画面が分かりやすく、更新を自分たちで続けられています。 | 小売業 Aさん\n\n## 仕組み {#how-it-works}\n手順: 要件を確かめる | 目的、保存するデータ、増える依存を確かめます。\n手順: 同梱機能とGoで作る | 必要な機能をコマンドで組み込みます。\n手順: 検査で守る | 決まりから外れると、公開前の検査で止まります。\n\n## よくある質問 {#faq}\n質問: JavaScriptは必要ですか？\n答え: いいえ、不要です。公開ページはJavaScriptが無効な環境でも閲覧できます。\n質問: どこに置けますか？\n答え: 小さなVPS1台で動きます。詳しくは[仕組み](#how-it-works)をご覧ください。\n\n## お知らせ {#news}\nお知らせ: 3\n\n帯: まず手元で動かしてみる | リポジトリをクローンし、make run で起動できます。\nボタン: [GitHubでキットを入手する](https://github.com/hideshi/minimal-web-kit)\n\n## お問い合わせ {#contact}\nお問い合わせ: お問い合わせフォームを開く"}, nil)
	_ = pageStore.SetPublished(ctx, home, true)
	shoot("15c-page-home-parts", "/home-parts")
	shoot("15d-page-home-parts-form", fmt.Sprintf("/admin/pages/%d", home))
	// 公開一覧の絞り込み（タグ20個。狭い画面での折り返しを見る）
	for i, name := range []string{"新築", "リフォーム", "木造", "鉄骨", "省エネ", "断熱", "耐震", "バリアフリー", "店舗", "オフィス", "住宅", "倉庫", "外構", "内装", "水回り", "屋根", "外壁", "太陽光", "蓄電池", "地域材"} {
		tagID, _ := items.SaveClassification(ctx, "tags", 0, name)
		if i < 3 {
			pub, _ := items.Save(ctx, 0, catalog.Input{Title: "公開の項目 " + name, CategoryID: category, TagIDs: []int64{tagID}})
			_ = items.SetPublished(ctx, pub, true)
		} else {
			pub, _ := items.Save(ctx, 0, catalog.Input{Title: "項目 " + name, TagIDs: []int64{tagID}})
			_ = items.SetPublished(ctx, pub, true)
		}
	}
	shoot("18-catalog-public", "/catalog?tag="+fmt.Sprint(tag))
	// 送料の設定: 住所の要る受け取り方と要らない受け取り方、既定でない送料区分
	for _, q := range []string{
		`INSERT INTO shop_methods (name, needs_address, counting, free_from_yen, sort) VALUES ('宅配便', 1, 'per_class', 30000, 1)`,
		`INSERT INTO shop_methods (name, description, needs_address, flat_yen, sort) VALUES ('手渡し（イベント会場）', 'ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。', 0, 0, 2)`,
		`INSERT INTO shop_classes (name, per_box) VALUES ('長物', 2)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	shoot("91-shop-methods", "/admin/shop/methods")
	shoot("92-shop-method-new", "/admin/shop/methods/new")
	shoot("93-shop-method-edit", "/admin/shop/methods/1")
	shoot("94-shop-method-delete", "/admin/shop/methods/1/delete")
	shoot("95-shop-classes", "/admin/shop/classes")
	shoot("96-shop-class-default", "/admin/shop/classes/1")
	shoot("97-shop-class-delete", "/admin/shop/classes/2/delete")
	// 在庫数のある項目の編集と、画面を開いた後に在庫数が変わっていたとき
	if _, err := db.Exec(`INSERT INTO shop_item_terms (item_id, price_yen, on_hand) VALUES (?, 12000, 5) ON CONFLICT(item_id) DO UPDATE SET price_yen = 12000, on_hand = 5`, item); err != nil {
		t.Fatal(err)
	}
	shoot("98-catalog-form-shop", fmt.Sprintf("/admin/catalog/%d", item))
	b.do(t, chromedp.Navigate(fmt.Sprintf("%s/admin/catalog/%d", srv.URL, item)), chromedp.SetValue(`#item-on-hand`, "8"))
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = 4 WHERE item_id = ?`, item); err != nil {
		t.Fatal(err)
	}
	b.do(t, chromedp.Submit(`#item-on-hand`), chromedp.WaitVisible(`#item-on-hand-error`))
	capture("98b-catalog-form-stock-changed")
	// 地域2件（関東の2県と沖縄。ほかの県は不足）と、送料の表の額（長物 × 沖縄は空欄）
	for _, q := range []string{
		`INSERT INTO shop_zones (name, sort) VALUES ('関東', 1), ('沖縄', 2)`,
		`INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (13, 1), (14, 1), (47, 2)`,
		`INSERT INTO shop_rates (method_id, zone_id, class_id, yen) VALUES (1, 1, 1, 800), (1, 1, 2, 2400), (1, 2, 1, 1500)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	shoot("99b-shop-methods-shortfall", "/admin/shop/methods")
	shoot("99c-shop-zones", "/admin/shop/zones")
	shoot("99d-shop-zone-edit", "/admin/shop/zones/1")
	shoot("99e-shop-zone-delete", "/admin/shop/zones/1/delete")
	shoot("99f-shop-zone-preset", "/admin/shop/zone-presets/eleven")
	shoot("99g-shop-rates", "/admin/shop/rates/1")
	// カート（SCR-3）: 空、価格の変わった行・受注生産の行・長い商品名・買えなくなった行
	cartToken := "0123456789abcdef0123456789abcdef"
	sum := sha256.Sum256([]byte(cartToken))
	for _, q := range []string{
		`INSERT INTO owners (id, created_at) VALUES ('shots-owner', 0)`,
		`INSERT INTO sessions (token_hash, owner_id, created_at, last_seen_at) VALUES ('` + hex.EncodeToString(sum[:]) + `', 'shots-owner', strftime('%s','now'), strftime('%s','now'))`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	b.do(t, setCookie(srv.URL, &http.Cookie{Name: "session", Value: cartToken}))
	var lastItem int64
	shoot("99h-shop-cart-empty", "/cart")
	for i, line := range []struct {
		title       string
		price, seen int
		qty         int
		lead        string
		publish     bool
		max         any // 1回の注文の上限。nil は決めていない
	}{
		{"ロングポンプ（青）", 12800, 12000, 1, "", true, nil},
		{"受注生産のショートソード（フォーム材・グリップの色を選べる長い名前の見本）", 8000, 8000, 2, "入金から3週間以内に発送", true, nil},
		{"販売を止めたチェーン", 3000, 3000, 1, "", false, nil},
		{"盾（上限を2に下げた見本）", 6000, 6000, 3, "", true, 2},
	} {
		id, _ := items.Save(ctx, 0, catalog.Input{Title: line.title})
		lastItem = id
		_ = items.SetPublished(ctx, id, line.publish)
		mto := 0
		if line.lead != "" {
			mto = 1
		}
		if _, err := db.Exec(`INSERT INTO shop_item_terms (item_id, price_yen, made_to_order, lead_time, max_quantity) VALUES (?, ?, ?, ?, ?)`, id, line.price, mto, line.lead, line.max); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('shots-owner', ?, ?, ?, ?, ?)`, id, line.qty, line.seen, i, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at) VALUES ('shots-owner', 999999, 1, 500, 9, 9)`); err != nil {
		t.Fatal(err)
	}
	shoot("99i-shop-cart", "/cart")
	// 受け取り方と都道府県を選んだ後（計算し直した後に移る URL と同じ形）
	shoot("99k-shop-cart-delivery", "/cart?method=1&pref=13")
	shoot("99l-shop-cart-handover", "/cart?method=2")
	// 在庫（TASK-24）: 売り切れ・残り3点の一覧と詳細、売り切れた行と足りない行のあるカート、入れられなかったとき
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = CASE (SELECT title FROM catalog_items WHERE id = item_id) WHEN 'ロングポンプ（青）' THEN 0 WHEN '盾（上限を2に下げた見本）' THEN 1 ELSE on_hand END`); err != nil {
		t.Fatal(err)
	}
	var soldOut int64
	if err := db.QueryRow(`SELECT id FROM catalog_items WHERE title = 'ロングポンプ（青）'`).Scan(&soldOut); err != nil {
		t.Fatal(err)
	}
	shoot("99l2-shop-cart-stock", "/cart?method=1&pref=13")
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = 3, max_quantity = NULL WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	shoot("99l3-shop-list-stock", "/catalog")
	shoot("99l4-shop-detail-left", fmt.Sprintf("/catalog/%d", lastItem))
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = 2 WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	b.do(t, chromedp.Click(`form[action="/cart/items"] button`), chromedp.WaitVisible(`#cart-qty-error`))
	capture("99l5-shop-add-short")
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = 0 WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	b.do(t, chromedp.Click(`form[action="/cart/items"] button`), chromedp.WaitVisible(`.alert-error, [role="alert"]`))
	capture("99l6-shop-add-sold-out")
	shoot("99l7-shop-detail-sold-out", fmt.Sprintf("/catalog/%d", soldOut))
	// 在庫がなくなった後も注文を受ける商品（TASK-28）
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = 0, made_to_order = 0, lead_time = '入金から3週間以内に発送', when_out = 'make' WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	shoot("99l8-shop-list-after-order", "/catalog")
	shoot("99l9-shop-detail-out", fmt.Sprintf("/catalog/%d", lastItem))
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = 1 WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	shoot("99m1-shop-detail-one-left", fmt.Sprintf("/catalog/%d", lastItem))
	if _, err := db.Exec(`UPDATE shop_cart_lines SET quantity = 2 WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	shoot("99m2-shop-cart-after-order", "/cart?method=1&pref=13")
	shoot("99m3-shop-item-when-out", fmt.Sprintf("/admin/catalog/%d", lastItem))
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = NULL, lead_time = '', when_out = '' WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	// 完了の案内（SCR-4）: 支払い済み（宅配便・受注生産）、支払い済み（手渡し）、確認中、番号を出せない
	for i, o := range []struct {
		status, method, desc string
		address              int
		paid                 any
	}{
		{"paid", "宅配便", "", 1, time.Now().Unix()},
		{"paid", "手渡し", "ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。", 0, time.Now().Unix()},
		{"pending", "宅配便", "", 1, nil},
	} {
		res, err := db.Exec(`INSERT INTO shop_orders (number, owner_id, status, method_name, method_description, needs_address, items_total_yen, shipping_yen, total_yen,
			stripe_session_id, stripe_expires_at, consent, created_at, paid_at, updated_at) VALUES (?, 'shots-owner', ?, ?, ?, ?, 8000, 0, 8000, ?, 0, 1, 0, ?, 0)`,
			fmt.Sprintf("ORD-2222222%d", i+2), o.status, o.method, o.desc, o.address, fmt.Sprintf("cs_shot_%d", i), o.paid)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time)
			VALUES (?, 1, ?, '受注生産のショートソード（フォーム材・グリップの色を選べる長い名前の見本）', 8000, 1, 1, '入金から3週間以内に発送')`, id, lastItem); err != nil {
			t.Fatal(err)
		}
	}
	shoot("99m-shop-thanks-delivery", "/shop/thanks?session_id=cs_shot_0")
	shoot("99n-shop-thanks-handover", "/shop/thanks?session_id=cs_shot_1")
	shoot("99o-shop-thanks-confirming", "/shop/thanks?session_id=cs_shot_2")
	shoot("99p-shop-thanks-unknown", "/shop/thanks?session_id=cs_none")
	// 注文の管理（SCR-7・SCR-8）
	shoot("99q-shop-orders-few", "/admin/shop/orders")
	orderIDs := map[string]int64{}
	shipped := time.Now().Add(-26 * time.Hour).Unix()
	for _, o := range []struct {
		key, status, method, carrier string
		address, review              int
		pref                         any
		mail                         string
	}{
		{"SHOT0001", "making", "宅配便", "", 1, 1, 13, ""},
		{"SHOT0002", "shipped", "宅配便", "ヤマト運輸", 1, 0, 40, "failed"},
		{"SHOT0003", "handed_over", "手渡し（イベント会場）", "", 0, 0, nil, ""},
	} {
		res, err := db.Exec(`INSERT INTO shop_orders (number, status, needs_review, method_name, needs_address, pref_code, items_total_yen, shipping_yen, total_yen,
			stripe_session_id, stripe_expires_at, carrier, consent, consent_at, created_at, paid_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 14000, 800, 14800, ?, 0, ?, 1, ?, ?, ?, ?)`,
			"ORD-"+o.key, o.status, o.review, o.method, o.address, o.pref, "cs_shot_"+o.key, o.carrier, shipped, shipped, shipped, shipped)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		orderIDs[o.key] = id
		for _, q := range []string{
			`INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) VALUES
				(?1, 1, 1, '受注生産のショートソード（フォーム材・グリップの色を選べる長い名前の見本）', 8000, 1, 1, '入金から3週間以内に発送'), (?1, 2, 2, '見本の手袋', 3000, 2, 0, 'ご入金の確認後、5日以内に発送します。')`,
			`UPDATE shop_orders SET shipped_at = paid_at WHERE id = ?1 AND status = 'shipped'`,
			`UPDATE shop_orders SET stripe_payment_intent_id = 'pi_shot' || ?1 WHERE id = ?1`,
			`INSERT INTO shop_mails (order_id, kind, status, last_failure, next_at, created_at, updated_at) SELECT ?1, 'acceptance', 'failed', 'undelivered', 0, 0, 0 WHERE '` + o.mail + `' = 'failed'`,
			`INSERT INTO shop_mails (order_id, kind, status, attempts, last_failure, next_at, created_at, updated_at) SELECT ?1, 'acceptance', 'waiting', 2, 'temporary', 0, 0, 0 WHERE '` + o.key + `' = 'SHOT0003'`,
			`INSERT INTO shop_parcels (order_id, tracking_no) SELECT ?1, value FROM json_each('["1111-2222-3333","1111-2222-3344"]') WHERE '` + o.carrier + `' <> ''`,
		} {
			if _, err := db.Exec(q, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	shoot("99r-shop-orders", "/admin/shop/orders")
	shoot("99s-shop-orders-none", "/admin/shop/orders?f=1&status=cancelled")
	if _, err := db.Exec(`INSERT INTO shop_zones (id, name, sort) VALUES (90, '九州', 3); INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (40, 90)`); err != nil {
		t.Fatal(err)
	}
	shoot("99t-shop-order-review", fmt.Sprintf("/admin/shop/orders/%d", orderIDs["SHOT0001"]))
	shoot("99u-shop-order-shipped", fmt.Sprintf("/admin/shop/orders/%d", orderIDs["SHOT0002"]))
	// 出荷の知らせ（SCR-8 の送信済み・失敗、SCR-9 の注意、SCR-10）
	shipID := orderIDs["SHOT0002"]
	if _, err := db.Exec(`INSERT INTO shop_mails (order_id, kind, status, last_failure, next_at, created_at, updated_at) VALUES (?, 'shipment', 'failed', 'undelivered', 0, 0, 0)`, shipID); err != nil {
		t.Fatal(err)
	}
	shoot("99za-shop-order-shipment-failed", fmt.Sprintf("/admin/shop/orders/%d", shipID))
	shoot("99zb-shop-order-edit-shipped", fmt.Sprintf("/admin/shop/orders/%d/edit", shipID))
	shoot("99zc-shop-order-resend", fmt.Sprintf("/admin/shop/orders/%d/resend", shipID))
	if _, err := db.Exec(`UPDATE shop_mails SET status = 'sent' WHERE order_id = ?; `, shipID); err != nil {
		t.Fatal(err)
	}
	shoot("99zd-shop-order-shipment-sent", fmt.Sprintf("/admin/shop/orders/%d", shipID))
	shoot("99v-shop-order-handover", fmt.Sprintf("/admin/shop/orders/%d", orderIDs["SHOT0003"]))
	shoot("99x-shop-order-edit", fmt.Sprintf("/admin/shop/orders/%d/edit", orderIDs["SHOT0001"]))
	shoot("99y-shop-order-edit-handover", fmt.Sprintf("/admin/shop/orders/%d/edit", orderIDs["SHOT0003"]))
	// 在庫数から減らした分のある、発送済みの注文（「商品は手元にありますか」）
	if _, err := db.Exec(`UPDATE shop_order_lines SET item_id = ?2, stock_taken = 1 WHERE order_id = ?1 AND made_to_order = 0;
		UPDATE shop_item_terms SET on_hand = 4 WHERE item_id = ?2`, shipID, lastItem); err != nil {
		t.Fatal(err)
	}
	shoot("99zh-shop-order-edit-goods", fmt.Sprintf("/admin/shop/orders/%d/edit", shipID))
	// 在庫の一覧（SCR-22）: 不足、売り切れ、ご注文後に用意する商品、数えていない商品
	if _, err := db.Exec(`UPDATE shop_order_lines SET item_id = ?1, made_to_order = 0, quantity = 5 WHERE order_id = ?2 AND line_no = 1`, lastItem, orderIDs["SHOT0001"]); err != nil {
		t.Fatal(err)
	}
	shoot("99zi-shop-stock", "/admin/shop/stock")
	if _, err := db.Exec(`UPDATE shop_item_terms SET on_hand = NULL WHERE item_id = ?`, lastItem); err != nil {
		t.Fatal(err)
	}
	// 送り状番号が、届け先の違うほかの注文と同じ（応答は400のため、ブラウザのログのエラーは確かめない）
	stripe.mu.Lock()
	stripe.line1 = map[string]string{"cs_shot_SHOT0001": "見本町9-9-9"}
	stripe.mu.Unlock()
	b.do(t, chromedp.Navigate(fmt.Sprintf("%s/admin/shop/orders/%d/edit", srv.URL, orderIDs["SHOT0001"])), chromedp.Click(`input[name="status"][value="shipped"]`),
		chromedp.Click(`input[name="carrier"][value="ヤマト運輸"]`), chromedp.SendKeys(`textarea[name="tracking"]`, "1111-2222-3333"), chromedp.Click("main form button[type=submit]"))
	b.waitFor(t, `document.getElementById("order-tracking-error") !== null`)
	for _, width := range []int64{1100, 360} {
		ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
		_, _ = chromedp.Run(ctx, chromedp.EmulateViewport(width, 800))
		buf, err := chromedp.Run(ctx, chromedp.FullScreenshot(85))
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("99z-shop-order-shared-%d.jpg", width)), buf, 0o600)
	}
	stripe.mu.Lock()
	stripe.broken = true
	stripe.mu.Unlock()
	shoot("99w-shop-order-unreadable", fmt.Sprintf("/admin/shop/orders/%d", orderIDs["SHOT0001"]))
	shoot("99j-shop-detail-limit-2", fmt.Sprintf("/catalog/%d", lastItem))
	shoot("16-pages-admin", "/admin/pages")
	shoot("17-page-form", fmt.Sprintf("/admin/pages/%d", page))

	// 入力の失敗（同じ名前のカテゴリを追加する）。応答は400のため、ブラウザのログのエラーは確かめない
	b.do(t, chromedp.Navigate(srv.URL+"/admin/catalog/classifications/categories"),
		chromedp.SendKeys(chromedp.ID("classification-name"), "住宅"),
		chromedp.Click(chromedp.CSS(`form.card button[type=submit]`)))
	b.waitFor(t, `document.querySelector('[aria-invalid="true"]') !== null`)
	for _, width := range []int64{1100, 360} {
		ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
		_, _ = chromedp.Run(ctx, chromedp.EmulateViewport(width, 800))
		buf, err := chromedp.Run(ctx, chromedp.FullScreenshot(85))
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("11-category-duplicate-%d.jpg", width)), buf, 0o600)
	}
	t.Logf("撮影した画面: %s", dir)
}
