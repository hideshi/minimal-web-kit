package test

// 物販の送料の設定のうち、受け取り方と送料区分の管理画面の試験（TASK-4）。
// 地域と送料の表の画面は TASK-5、カートの送料に効く部分は TASK-7 で足す（TC-46 の残り）。

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"minimal-web-kit/features/auth/authtest"
)

// shopAdmin は、役割ごとの管理者のセッションです。
type shopAdmin struct {
	cookie *http.Cookie
	csrf   string
	id     string
}

func (e *shopCatalog) session(role string) shopAdmin {
	e.t.Helper()
	cookie, id := authtest.NewAccountSession(e.t, e.run.db, role)
	// CSRF の値は、一般ユーザーも開ける画面から取る
	return shopAdmin{cookie: cookie, csrf: authtest.CSRFToken(e.t, e.run.routes, "/admin/passkeys", cookie), id: itoa(id)}
}

// getAs は、who のセッションで GET します。who.cookie が nil なら未ログインです。
func (e *shopCatalog) getAs(who shopAdmin, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if who.cookie != nil {
		req.AddCookie(who.cookie)
	}
	w := httptest.NewRecorder()
	e.run.routes.ServeHTTP(w, req)
	return w
}

// postAs は、who のセッションで、正しい形の CSRF の値を付けて POST します。
func (e *shopCatalog) postAs(who shopAdmin, path string, values url.Values) *httptest.ResponseRecorder {
	values.Set("csrf_token", who.csrf)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "null")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if who.cookie != nil {
		req.AddCookie(who.cookie)
	}
	w := httptest.NewRecorder()
	e.run.routes.ServeHTTP(w, req)
	return w
}

// created は、作成の応答の移り先が一覧であることを確かめ、作った行の識別子を名前で引きます。
func (e *shopCatalog) created(w *httptest.ResponseRecorder, table, name, list string) string {
	e.t.Helper()
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), list) {
		e.t.Fatalf("create %s: %d %s %s", name, w.Code, w.Header().Get("Location"), w.Body.String())
	}
	var id string
	query := map[string]string{
		"shop_methods": "SELECT id FROM shop_methods WHERE name=?",
		"shop_classes": "SELECT id FROM shop_classes WHERE name=?",
	}[table]
	if err := e.run.db.QueryRow(query, name).Scan(&id); err != nil {
		e.t.Fatalf("%s %s: %v", table, name, err)
	}
	return id
}

func (e *shopCatalog) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.run.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// settingsLogs は、ログの「shop settings changed」の行です。
func (e *shopCatalog) settingsLogs() []string {
	var out []string
	for _, line := range strings.Split(e.run.logs.String(), "\n") {
		if strings.Contains(line, `msg="shop settings changed"`) {
			out = append(out, line)
		}
	}
	return out
}

func mustContain(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
}

// TestShopShipping_AdminsManageMethodsAndClasses は、システム管理者とサイト管理者が、受け取り方と送料区分を作り・変え・消せ、
// 開き直すと結果が出て、操作ごとに記録の出来事が1行残ることを確かめます（TC-46 の受け取り方と区分の部分）。
// 不変条件: SHOP-INV-19
func TestShopShipping_AdminsManageMethodsAndClasses(t *testing.T) {
	for _, role := range []string{"admin", "site_admin"} {
		t.Run(role, func(t *testing.T) {
			e := newShopCatalog(t, true)
			who := e.session(role)
			before := len(e.settingsLogs())

			m := e.created(e.postAs(who, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}, "free_from_yen": {"30000"}}), "shop_methods", "宅配便", "/admin/shop/methods")
			mustContain(t, e.getAs(who, "/admin/shop/methods").Body.String(), "宅配便", "区分ごとに1回", "¥30,000以上")
			if w := e.postAs(who, "/admin/shop/methods/"+m, url.Values{"name": {"宅配便（通常）"}, "counting": {"max_class"}, "free_from_yen": {""}}); w.Code != http.StatusSeeOther {
				t.Fatalf("update method: %d %s", w.Code, w.Body.String())
			}
			mustContain(t, e.getAs(who, "/admin/shop/methods").Body.String(), "宅配便（通常）", "いちばん高い区分の1回")
			mustContain(t, e.getAs(who, "/admin/shop/methods/"+m).Body.String(), `value="宅配便（通常）"`)

			c := e.created(e.postAs(who, "/admin/shop/classes", url.Values{"name": {"長尺"}, "per_box": {"3"}}), "shop_classes", "長尺", "/admin/shop/classes")
			mustContain(t, e.getAs(who, "/admin/shop/classes").Body.String(), "長尺", "3")
			if w := e.postAs(who, "/admin/shop/classes/"+c, url.Values{"name": {"長物"}, "per_box": {"2"}}); w.Code != http.StatusSeeOther {
				t.Fatalf("update class: %d %s", w.Code, w.Body.String())
			}
			mustContain(t, e.getAs(who, "/admin/shop/classes/"+c).Body.String(), `value="長物"`, `value="2"`)

			if w := e.postAs(who, "/admin/shop/classes/"+c+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
				t.Fatalf("delete class: %d", w.Code)
			}
			if w := e.postAs(who, "/admin/shop/methods/"+m+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
				t.Fatalf("delete method: %d", w.Code)
			}
			if n := e.count("SELECT count(*) FROM shop_methods WHERE id=?", m) + e.count("SELECT count(*) FROM shop_classes WHERE id=?", c); n != 0 {
				t.Errorf("%d rows remain after delete", n)
			}
			if body := e.getAs(who, "/admin/shop/methods").Body.String(); strings.Contains(body, "宅配便（通常）") {
				t.Error("the deleted method is still listed")
			}

			logs := e.settingsLogs()[before:]
			want := []string{"target=method action=create", "target=method action=update", "target=class action=create", "target=class action=update", "target=class action=delete", "target=method action=delete"}
			if len(logs) != len(want) {
				t.Fatalf("settings logs = %d lines, want %d: %v", len(logs), len(want), logs)
			}
			for i, line := range logs {
				if !strings.Contains(line, want[i]) || !strings.Contains(line, "account="+who.id) {
					t.Errorf("log %d = %q, want %q and account=%s", i, line, want[i], who.id)
				}
			}
		})
	}
}

// TestShopShipping_OthersCannotManage は、一般ユーザーと未ログインの人が、送料の設定の画面を開けず、変えられないことを確かめます
// （TC-47 の受け取り方と区分の部分）。
// 不変条件: SHOP-INV-19
func TestShopShipping_OthersCannotManage(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	m := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	c := e.created(e.postAs(admin, "/admin/shop/classes", url.Values{"name": {"長尺"}, "per_box": {"3"}}), "shop_classes", "長尺", "/admin/shop/classes")
	snapshot := func() string {
		var s string
		if err := e.run.db.QueryRow(`SELECT (SELECT group_concat(id||name||needs_address||COALESCE(counting,'')||COALESCE(flat_yen,'')||COALESCE(free_from_yen,''), ';') FROM shop_methods)
			|| '|' || (SELECT group_concat(id||name||COALESCE(per_box,'')||is_default, ';') FROM shop_classes)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	for _, who := range []struct {
		name string
		s    shopAdmin
	}{{"user", e.session("user")}, {"anonymous", shopAdmin{csrf: admin.csrf}}} {
		for _, path := range []string{"/admin/shop/methods", "/admin/shop/methods/new", "/admin/shop/methods/" + m, "/admin/shop/methods/" + m + "/delete", "/admin/shop/classes", "/admin/shop/classes/" + c, "/admin/shop/classes/" + c + "/delete"} {
			w := e.getAs(who.s, path)
			if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "宅配便") || strings.Contains(w.Body.String(), "長尺") {
				t.Errorf("%s GET %s = %d, want the admin refusal", who.name, path, w.Code)
			}
		}
		for _, p := range []struct {
			path   string
			values url.Values
		}{
			{"/admin/shop/methods", url.Values{"name": {"手渡し"}, "needs_address": {"0"}, "flat_yen": {"0"}, "description": {"相談します。1か月以内に渡します。"}}},
			{"/admin/shop/methods/" + m, url.Values{"name": {"変えた"}, "counting": {"per_item"}}},
			{"/admin/shop/methods/" + m + "/delete", url.Values{}},
			{"/admin/shop/classes", url.Values{"name": {"大型"}}},
			{"/admin/shop/classes/" + c, url.Values{"name": {"変えた"}, "per_box": {"9"}}},
			{"/admin/shop/classes/" + c + "/delete", url.Values{}},
		} {
			// 未ログインはログインの画面へ移される（キットの管理画面の決まり）。それ以外の移り先と200は、受け付けたことになる
			w := e.postAs(who.s, p.path, p.values)
			if loc := w.Header().Get("Location"); w.Code == http.StatusOK || (w.Code == http.StatusSeeOther && !strings.HasPrefix(loc, "/admin/login")) {
				t.Errorf("%s POST %s = %d %s, want refused", who.name, p.path, w.Code, loc)
			}
		}
	}
	if after := snapshot(); after != before {
		t.Errorf("settings changed by others:\n before %s\n after  %s", before, after)
	}
}

// TestShopShipping_DefaultClassIsKept は、既定の区分は消せず、既定は1つだけであることを確かめます（TC-54）。
// 不変条件: SHOP-INV-17
func TestShopShipping_DefaultClassIsKept(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	var def string
	if err := e.run.db.QueryRow("SELECT id FROM shop_classes WHERE is_default=1").Scan(&def); err != nil {
		t.Fatalf("no default class: %v", err)
	}
	page := e.getAs(admin, "/admin/shop/classes/"+def).Body.String()
	if strings.Contains(page, "/admin/shop/classes/"+def+"/delete") {
		t.Error("the default class page links to delete")
	}
	mustContain(t, page, "既定の区分です")
	if w := e.getAs(admin, "/admin/shop/classes/"+def+"/delete"); w.Code != http.StatusNotFound {
		t.Errorf("the delete page of the default class = %d, want 404", w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/classes/"+def+"/delete", url.Values{}); w.Code == http.StatusSeeOther {
		t.Errorf("delete default = %d, want refused", w.Code)
	}
	if e.count("SELECT count(*) FROM shop_classes WHERE id=? AND is_default=1", def) != 1 {
		t.Fatal("the default class was deleted")
	}
	other := e.created(e.postAs(admin, "/admin/shop/classes", url.Values{"name": {"長尺"}, "is_default": {"1"}}), "shop_classes", "長尺", "/admin/shop/classes")
	e.postAs(admin, "/admin/shop/classes/"+other, url.Values{"name": {"長尺"}, "is_default": {"1"}})
	if n := e.count("SELECT count(*) FROM shop_classes WHERE is_default=1"); n != 1 {
		t.Errorf("default classes = %d, want 1", n)
	}
	if _, err := e.run.db.Exec("INSERT INTO shop_classes (name, is_default) VALUES ('二つ目の既定', 1)"); err == nil || !strings.Contains(err.Error(), "constraint failed") {
		t.Errorf("a second default row was inserted: %v", err)
	}
}

// TestShopShipping_AddressChoiceOnCreate は、住所の要否を作成の時に選べることを確かめます（TC-56 の作成と一覧の部分。送料の表の欄は TASK-5）。
// 不変条件: SHOP-INV-61
func TestShopShipping_AddressChoiceOnCreate(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	mustContain(t, e.getAs(admin, "/admin/shop/methods/new").Body.String(), `name="needs_address"`, "作った後は変えられません。")
	hand := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"手渡し"}, "needs_address": {"0"}, "flat_yen": {"500"}, "free_from_yen": {"30000"}, "description": {"ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。"}}), "shop_methods", "手渡し", "/admin/shop/methods")
	home := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_item"}, "description": {""}}), "shop_methods", "宅配便", "/admin/shop/methods")
	if e.count("SELECT count(*) FROM shop_methods WHERE id=? AND needs_address=0 AND flat_yen=500 AND counting IS NULL", hand) != 1 {
		t.Error("the hand-over method was not saved as no-address with the flat fee")
	}
	if e.count("SELECT count(*) FROM shop_methods WHERE id=? AND needs_address=1 AND counting='per_item' AND flat_yen IS NULL AND description=''", home) != 1 {
		t.Error("the delivery method was not saved as needs-address without a description")
	}
	mustContain(t, e.getAs(admin, "/admin/shop/methods").Body.String(), "要らない", "要る", "¥500")
	// 無料のラインは1円以上（0は「無料にしない」と区別がつかないため受け付けない）
	w := e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"便"}, "needs_address": {"1"}, "counting": {"per_item"}, "free_from_yen": {"0"}})
	if w.Code != http.StatusBadRequest {
		t.Errorf("free line 0: %d, want 400", w.Code)
	}
	mustContain(t, w.Body.String(), "送料無料になる商品の合計は、半角の数字で1から9,999,999までで入れてください。")
}

// TestShopShipping_AddressChoiceIsFixed は、住所の要否を後から変えられないことを確かめます（TC-57）。
// 不変条件: SHOP-INV-61
func TestShopShipping_AddressChoiceIsFixed(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	m := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	page := e.getAs(admin, "/admin/shop/methods/"+m).Body.String()
	if strings.Contains(page, `name="needs_address"`) {
		t.Error("the edit page has the address choice")
	}
	mustContain(t, page, "作った後は変えられません。")
	w := e.postAs(admin, "/admin/shop/methods/"+m, url.Values{"name": {"宅配便"}, "needs_address": {"0"}, "flat_yen": {"500"}, "description": {"相談して1か月以内に渡します。"}, "counting": {"per_class"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	if e.count("SELECT count(*) FROM shop_methods WHERE id=? AND needs_address=1 AND counting='per_class' AND flat_yen IS NULL", m) != 1 {
		t.Error("the address choice or the counting changed")
	}
	// 逆向き: 住所の要らない受け取り方に、住所が要る値を送っても、要らないまま（数え方を持たない）
	hand := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"手渡し"}, "needs_address": {"0"}, "flat_yen": {"0"}, "description": {"相談して1か月以内に渡します。"}}), "shop_methods", "手渡し", "/admin/shop/methods")
	w = e.postAs(admin, "/admin/shop/methods/"+hand, url.Values{"name": {"手渡し"}, "needs_address": {"1"}, "counting": {"per_item"}, "flat_yen": {"300"}, "description": {"相談して1か月以内に渡します。"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("update hand: %d %s", w.Code, w.Body.String())
	}
	if e.count("SELECT count(*) FROM shop_methods WHERE id=? AND needs_address=0 AND counting IS NULL AND flat_yen=300", hand) != 1 {
		t.Error("the hand-over method became needs-address or lost the flat fee")
	}
}

// TestShopShipping_NoAddressMethodNeedsDescription は、住所が要らない受け取り方は、説明が空なら保存しないことを確かめます（TC-58）。
// 不変条件: SHOP-INV-58
func TestShopShipping_NoAddressMethodNeedsDescription(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	for _, desc := range []string{"", " 　\n"} {
		w := e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"手渡し"}, "needs_address": {"0"}, "flat_yen": {"0"}, "description": {desc}})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("description %q: status %d, want 400", desc, w.Code)
		}
		mustContain(t, w.Body.String(), "お渡しの時期として出すので、説明を入れてください。決め方と、いつまでに渡すかを書いてください。", `aria-invalid="true"`, `value="手渡し"`)
	}
	if n := e.count("SELECT count(*) FROM shop_methods"); n != 0 {
		t.Errorf("methods = %d, want 0", n)
	}
	if _, err := e.run.db.Exec("INSERT INTO shop_methods (name, needs_address, flat_yen, description) VALUES ('直接', 0, 0, '')"); err == nil || !strings.Contains(err.Error(), "constraint failed") {
		t.Errorf("a no-address method without a description was inserted: %v", err)
	}
}

// TestShopShipping_ItemClassIsChosen は、カタログの項目の作成・編集の画面で送料区分を選んで保存すると、開き直したときに
// その区分が選ばれていて、MCP の読み取りに区分の名前が出ること（TC-55 の画面の部分）、無い区分は受け付けないこと（TC-215）、
// 区分を消すとその項目が既定の区分になること（TC-53 の区分の部分）を確かめます。カートの送料に効く部分は TASK-7。
// 不変条件: SHOP-INV-17
func TestShopShipping_ItemClassIsChosen(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	c := e.created(e.postAs(admin, "/admin/shop/classes", url.Values{"name": {"長尺"}, "per_box": {"3"}}), "shop_classes", "長尺", "/admin/shop/classes")
	form := e.get("/admin/catalog/new", true).Body.String()
	mustContain(t, form, `name="class_id"`, "通常（既定）")
	id := e.item("試験の棒", url.Values{"price": {"9000"}, "class_id": {c}}, true)
	mustContain(t, e.get("/admin/catalog/"+id, true).Body.String(), `<option value="`+c+`" selected>長尺</option>`)
	if got := e.mcpGet(id)["shipping_class"]; got != "長尺" {
		t.Errorf("shipping_class = %v, want 長尺", got)
	}
	// 編集で区分を変えられる（既定へ戻し、もう一度選ぶ）
	var def string
	if err := e.run.db.QueryRow("SELECT id FROM shop_classes WHERE is_default=1").Scan(&def); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{def, c} {
		if w := e.post("/admin/catalog/"+id, url.Values{"title": {"試験の棒"}, "body": {"本文"}, "price": {"9000"}, "class_id": {want}}); w.Code != http.StatusSeeOther {
			t.Fatalf("change class to %s: %d", want, w.Code)
		}
		if e.count("SELECT count(*) FROM shop_item_terms WHERE item_id=? AND class_id=?", id, want) != 1 {
			t.Errorf("the class was not changed to %s", want)
		}
	}
	if w := e.post("/admin/catalog/"+id, url.Values{"title": {"試験の棒"}, "body": {"本文"}, "price": {"9000"}, "class_id": {"999999"}}); w.Code != http.StatusBadRequest {
		t.Errorf("unknown class: %d, want 400", w.Code)
	}
	if e.count("SELECT count(*) FROM shop_item_terms WHERE item_id=? AND class_id=?", id, c) != 1 {
		t.Error("the class changed after an unknown class was sent")
	}
	// 区分を消すと、その区分の項目は既定の区分になる（SHOP-INV-17）
	if w := e.postAs(admin, "/admin/shop/classes/"+c+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("delete class: %d", w.Code)
	}
	if got := e.mcpGet(id)["shipping_class"]; got != "通常" {
		t.Errorf("shipping_class after delete = %v, want 通常", got)
	}
}
