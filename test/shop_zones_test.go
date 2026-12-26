package test

// 物販の送料の設定のうち、地域・地域の見本・送料の表の管理画面と、設定の不足の案内の試験（TASK-5）。
// カートの送料に効く部分は TASK-7 で足す（TC-46 の残り）。

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// zoneID は、地域の名前から識別子を引きます。
func (e *shopCatalog) zoneID(name string) string {
	e.t.Helper()
	var id string
	if err := e.run.db.QueryRow("SELECT id FROM shop_zones WHERE name=?", name).Scan(&id); err != nil {
		e.t.Fatalf("zone %s: %v", name, err)
	}
	return id
}

func (e *shopCatalog) defaultClass() string {
	e.t.Helper()
	var id string
	if err := e.run.db.QueryRow("SELECT id FROM shop_classes WHERE is_default=1").Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// TestShopZones_AdminsManageZonesAndRates は、システム管理者とサイト管理者が、地域を作り・変え・消し、送料の表の額を入れて変えられ、
// 開き直すと結果が出て、操作ごとに記録の出来事が1行残ることを確かめます（TC-46 の地域と送料の表の部分。カートの送料は TASK-7）。
// 不変条件: SHOP-INV-19
// ユースケース: UC-SHOP-4
func TestShopZones_AdminsManageZonesAndRates(t *testing.T) {
	for _, role := range []string{"admin", "site_admin"} {
		t.Run(role, func(t *testing.T) {
			e := newShopCatalog(t, true)
			who := e.session(role)
			m := e.created(e.postAs(who, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}}), "shop_methods", "宅配便", "/admin/shop/methods")
			before := len(e.settingsLogs())

			w := e.postAs(who, "/admin/shop/zones", url.Values{"name": {"関東"}, "pref": {"13", "14"}})
			if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/admin/shop/zones") {
				t.Fatalf("create zone: %d %s", w.Code, w.Body.String())
			}
			z := e.zoneID("関東")
			mustContain(t, e.getAs(who, "/admin/shop/zones").Body.String(), "関東", "東京都、神奈川県")
			if w := e.postAs(who, "/admin/shop/zones/"+z, url.Values{"name": {"首都圏"}, "pref": {"11", "13", "14"}}); w.Code != http.StatusSeeOther {
				t.Fatalf("update zone: %d %s", w.Code, w.Body.String())
			}
			mustContain(t, e.getAs(who, "/admin/shop/zones").Body.String(), "首都圏", "埼玉県、東京都、神奈川県")
			if n := e.count("SELECT count(*) FROM shop_zone_prefectures WHERE zone_id=?", z); n != 3 {
				t.Errorf("prefectures of the zone = %d, want 3", n)
			}

			c := e.defaultClass()
			field := "rate-" + z + "-" + c
			mustContain(t, e.getAs(who, "/admin/shop/rates/"+m).Body.String(), `name="`+field+`"`, "空欄の組み合わせへはお送りしません", "1箱あたりの送料")
			if w := e.postAs(who, "/admin/shop/rates/"+m, url.Values{field: {"800"}}); w.Code != http.StatusSeeOther {
				t.Fatalf("save rates: %d %s", w.Code, w.Body.String())
			}
			if w := e.postAs(who, "/admin/shop/rates/"+m, url.Values{field: {"900"}}); w.Code != http.StatusSeeOther {
				t.Fatalf("change rates: %d", w.Code)
			}
			mustContain(t, e.getAs(who, "/admin/shop/rates/"+m).Body.String(), `value="900"`)
			if e.count("SELECT count(*) FROM shop_rates WHERE method_id=? AND zone_id=? AND class_id=? AND yen=900", m, z, c) != 1 {
				t.Error("the rate is not 900")
			}
			// 誤った額は保存しない
			for _, bad := range []string{"-1", "８００", "10000000", "800円"} {
				if w := e.postAs(who, "/admin/shop/rates/"+m, url.Values{field: {bad}}); w.Code != http.StatusBadRequest {
					t.Errorf("rate %q: %d, want 400", bad, w.Code)
				} else {
					mustContain(t, w.Body.String(), `aria-invalid="true"`, `value="`+bad+`"`)
				}
			}
			if e.count("SELECT count(*) FROM shop_rates WHERE method_id=? AND yen=900", m) != 1 {
				t.Error("a wrong rate changed the table")
			}

			if w := e.postAs(who, "/admin/shop/zones/"+z+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
				t.Fatalf("delete zone: %d", w.Code)
			}
			if n := e.count("SELECT count(*) FROM shop_zones") + e.count("SELECT count(*) FROM shop_zone_prefectures") + e.count("SELECT count(*) FROM shop_rates"); n != 0 {
				t.Errorf("%d rows remain after deleting the zone", n)
			}

			logs := e.settingsLogs()[before:]
			want := []string{"target=zone action=create", "target=zone action=update", "target=rate action=update", "target=rate action=update", "target=zone action=delete"}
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

// TestShopZones_OthersCannotManage は、一般ユーザーと未ログインの人が、地域・見本・送料の表の画面を開けず、変えられないことを確かめます
// （TC-47 の地域と送料の表の部分）。
// 不変条件: SHOP-INV-19
func TestShopZones_OthersCannotManage(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	m := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	if w := e.postAs(admin, "/admin/shop/zone-presets/eleven", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("preset: %d", w.Code)
	}
	z := e.zoneID("関東")
	field := "rate-" + z + "-" + e.defaultClass()
	if w := e.postAs(admin, "/admin/shop/rates/"+m, url.Values{field: {"800"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("rates: %d", w.Code)
	}
	snapshot := func() string {
		var s string
		if err := e.run.db.QueryRow(`SELECT (SELECT group_concat(id||name, ';') FROM shop_zones) || '|' || (SELECT group_concat(pref_code||'-'||zone_id, ';') FROM shop_zone_prefectures)
			|| '|' || (SELECT group_concat(method_id||'-'||zone_id||'-'||class_id||'-'||yen, ';') FROM shop_rates)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	for _, who := range []struct {
		name string
		s    shopAdmin
	}{{"user", e.session("user")}, {"anonymous", shopAdmin{csrf: admin.csrf}}} {
		for _, path := range []string{"/admin/shop/zones", "/admin/shop/zones/new", "/admin/shop/zones/" + z, "/admin/shop/zones/" + z + "/delete", "/admin/shop/zone-presets/uniform", "/admin/shop/rates/" + m} {
			w := e.getAs(who.s, path)
			if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "関東") {
				t.Errorf("%s GET %s = %d, want the admin refusal", who.name, path, w.Code)
			}
		}
		for _, p := range []struct {
			path   string
			values url.Values
		}{
			{"/admin/shop/zones", url.Values{"name": {"離島"}}},
			{"/admin/shop/zones/" + z, url.Values{"name": {"変えた"}, "pref": {"13"}}},
			{"/admin/shop/zones/" + z + "/delete", url.Values{}},
			{"/admin/shop/zone-presets/uniform", url.Values{"confirm": {"1"}}},
			{"/admin/shop/rates/" + m, url.Values{field: {"1"}}},
		} {
			w := e.postAs(who.s, p.path, p.values)
			if loc := w.Header().Get("Location"); w.Code == http.StatusOK || (w.Code == http.StatusSeeOther && !strings.HasPrefix(loc, "/admin/login")) {
				t.Errorf("%s POST %s = %d %s, want refused", who.name, p.path, w.Code, loc)
			}
		}
	}
	if after := snapshot(); after != before {
		t.Errorf("zones or rates changed by others:\n before %s\n after  %s", before, after)
	}
}

// TestShopZones_PresetFillsAllPrefectures は、地域が無いときに見本を選ぶと、47都道府県がちょうど1つずつの地域に入ることを確かめます（TC-48）。
// 不変条件: SHOP-INV-13
func TestShopZones_PresetFillsAllPrefectures(t *testing.T) {
	for _, c := range []struct {
		preset string
		zones  int
		checks map[int]string // 都道府県のコード → 地域の名前
	}{
		{"uniform", 1, map[int]string{1: "全国", 13: "全国", 47: "全国"}},
		{"eleven", 11, map[int]string{1: "北海道", 2: "東北", 13: "関東", 19: "関東", 15: "信越", 20: "信越", 18: "北陸", 21: "中部", 24: "中部", 25: "関西", 35: "中国", 39: "四国", 46: "九州", 47: "沖縄"}},
	} {
		t.Run(c.preset, func(t *testing.T) {
			e := newShopCatalog(t, true)
			admin := e.session("admin")
			mustContain(t, e.getAs(admin, "/admin/shop/zones").Body.String(), "地域はまだありません。", "見本から作るか、地域を作成してください。", "47都道府県すべて")
			w := e.postAs(admin, "/admin/shop/zone-presets/"+c.preset, url.Values{})
			if w.Code != http.StatusSeeOther {
				t.Fatalf("preset: %d %s", w.Code, w.Body.String())
			}
			if n := e.count("SELECT count(*) FROM shop_zones"); n != c.zones {
				t.Errorf("zones = %d, want %d", n, c.zones)
			}
			if n := e.count("SELECT count(DISTINCT pref_code) FROM shop_zone_prefectures WHERE pref_code BETWEEN 1 AND 47"); n != 47 {
				t.Errorf("prefectures = %d, want 47", n)
			}
			for code, zone := range c.checks {
				if e.count("SELECT count(*) FROM shop_zone_prefectures p JOIN shop_zones z ON z.id=p.zone_id WHERE p.pref_code=? AND z.name=?", code, zone) != 1 {
					t.Errorf("prefecture %d is not in %s", code, zone)
				}
			}
			body := e.getAs(admin, w.Header().Get("Location")).Body.String()
			mustContain(t, body, "地域を作りました。続けて送料の表を入れてください。")
			if strings.Contains(body, "どの地域にも入っていない都道府県") {
				t.Error("the shortfall of prefectures is still shown")
			}
		})
	}
}

// TestShopZones_PrefectureTakenIsRejected は、ほかの地域にある都道府県を足して保存すると拒まれることを確かめます（TC-49）。
// 不変条件: SHOP-INV-13
func TestShopZones_PrefectureTakenIsRejected(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	if w := e.postAs(admin, "/admin/shop/zones", url.Values{"name": {"関東"}, "pref": {"13", "14"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("create: %d", w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/zones", url.Values{"name": {"九州"}, "pref": {"40"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("create: %d", w.Code)
	}
	kyushu := e.zoneID("九州")
	page := e.getAs(admin, "/admin/shop/zones/"+kyushu).Body.String()
	mustContain(t, page, "ほかの地域の県: 東京都（関東）、神奈川県（関東）", "九州・沖縄地方")
	if strings.Contains(page, `value="13"`) {
		t.Error("a prefecture of another zone is a checkbox")
	}
	before := e.count("SELECT count(*) FROM shop_zone_prefectures WHERE zone_id=?", kyushu)
	for _, p := range []struct{ path, name string }{{"/admin/shop/zones/" + kyushu, "九州"}, {"/admin/shop/zones", "沖縄"}} {
		w := e.postAs(admin, p.path, url.Values{"name": {p.name}, "pref": {"40", "13"}})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d, want 400", p.path, w.Code)
		}
		// 誤りの文は、東京都の入った地方（関東地方）の組に結びつける
		mustContain(t, w.Body.String(), "東京都は「関東」に入っています。先に「関東」から外してください。", `id="zone-area-1-error"`, `aria-describedby="zone-area-1-hint zone-area-1-error"`, `value="13" checked aria-invalid="true"`)
	}
	if e.count("SELECT count(*) FROM shop_zones WHERE name='沖縄'") != 0 || e.count("SELECT count(*) FROM shop_zone_prefectures WHERE zone_id=?", kyushu) != before ||
		e.count("SELECT count(*) FROM shop_zone_prefectures p JOIN shop_zones z ON z.id=p.zone_id WHERE p.pref_code=13 AND z.name='関東'") != 1 {
		t.Error("the prefectures changed")
	}
	w := e.postAs(admin, "/admin/shop/zones", url.Values{"name": {"空"}})
	if w.Code != http.StatusBadRequest {
		t.Errorf("no prefecture: %d, want 400", w.Code)
	}
	mustContain(t, w.Body.String(), "都道府県を1つ以上選んでください。")
	if _, err := e.run.db.Exec("INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (13, ?)", kyushu); err == nil || !strings.Contains(err.Error(), "constraint failed") {
		t.Errorf("a prefecture was put in two zones: %v", err)
	}
}

// TestShopZones_ShortfallIsShown は、送料の設定の一覧に、設定の不足を示すことを確かめます（TC-50）。
// 不変条件: SHOP-INV-13、SHOP-INV-14
func TestShopZones_ShortfallIsShown(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	page := e.getAs(admin, "/admin/shop/methods").Body.String()
	mustContain(t, page, "はじめに、次の順に設定します。", "1. 地域", "47都道府県すべて", "2. 送料区分", "3. 受け取り方: まだありません", "4. 送料の表")

	if w := e.postAs(admin, "/admin/shop/zone-presets/eleven", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("preset: %d", w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/zones/"+e.zoneID("北海道")+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("delete: %d", w.Code)
	}
	c := e.created(e.postAs(admin, "/admin/shop/classes", url.Values{"name": {"長尺"}}), "shop_classes", "長尺", "/admin/shop/classes")
	m := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	rates := url.Values{}
	rows, err := e.run.db.Query("SELECT id, name FROM shop_zones")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var z, name string
		if err := rows.Scan(&z, &name); err != nil {
			t.Fatal(err)
		}
		rates.Set("rate-"+z+"-"+e.defaultClass(), "800")
		if name != "沖縄" {
			rates.Set("rate-"+z+"-"+c, "2400")
		}
	}
	rows.Close()
	if w := e.postAs(admin, "/admin/shop/rates/"+m, rates); w.Code != http.StatusSeeOther {
		t.Fatalf("rates: %d %s", w.Code, w.Body.String())
	}
	page = e.getAs(admin, "/admin/shop/methods").Body.String()
	mustContain(t, page, "設定に足りないところがあります。", "北海道", "宅配便の 長尺 × 沖縄", `href="/admin/shop/rates/`+m+`"`, `href="/admin/shop/zones"`)
	if strings.Contains(page, "3. 受け取り方") || strings.Contains(page, "2. 送料区分") {
		t.Error("a line without shortfall is shown")
	}

	// 足りない所を埋めると、何も出ない
	if w := e.postAs(admin, "/admin/shop/zones", url.Values{"name": {"北海道"}, "pref": {"1"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("zone: %d", w.Code)
	}
	rates.Set("rate-"+e.zoneID("北海道")+"-"+e.defaultClass(), "1200")
	rates.Set("rate-"+e.zoneID("北海道")+"-"+c, "3800")
	rates.Set("rate-"+e.zoneID("沖縄")+"-"+c, "4000")
	if w := e.postAs(admin, "/admin/shop/rates/"+m, rates); w.Code != http.StatusSeeOther {
		t.Fatalf("rates: %d", w.Code)
	}
	page = e.getAs(admin, "/admin/shop/methods").Body.String()
	if strings.Contains(page, "足りないところ") || strings.Contains(page, "はじめに") {
		t.Error("the shortfall notice is shown without shortfall")
	}
	mustContain(t, page, "地域（11件）")
}

// TestShopZones_PresetReplaceNeedsConfirm は、地域があるときの見本の置き換えは、消える内容を示した確認を経て行うことを確かめます（TC-51）。
// 不変条件: SHOP-INV-18
func TestShopZones_PresetReplaceNeedsConfirm(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	m := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	if w := e.postAs(admin, "/admin/shop/zone-presets/uniform", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("preset: %d", w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/rates/"+m, url.Values{"rate-" + e.zoneID("全国") + "-" + e.defaultClass(): {"800"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("rates: %d", w.Code)
	}
	mustContain(t, e.getAs(admin, "/admin/shop/zones").Body.String(), "今の地域と送料の表を消して、見本に置き換えます。", `href="/admin/shop/zone-presets/eleven"`)
	page := e.getAs(admin, "/admin/shop/zone-presets/eleven").Body.String()
	mustContain(t, page, "地域の置き換えの確認", "消える地域（1件）: 全国", "宅配便（地域1件 × 送料区分1件、額の入った枠1件）", "置き換えずに戻る", `name="confirm"`, "11地域")
	before := len(e.settingsLogs())
	w := e.postAs(admin, "/admin/shop/zone-presets/eleven", url.Values{"confirm": {"1"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("replace: %d", w.Code)
	}
	if e.count("SELECT count(*) FROM shop_zones") != 11 || e.count("SELECT count(*) FROM shop_rates") != 0 || e.count("SELECT count(*) FROM shop_zones WHERE name='全国'") != 0 {
		t.Error("the zones were not replaced")
	}
	mustContain(t, e.getAs(admin, w.Header().Get("Location")).Body.String(), "置き換えました。送料の表を入れ直してください。")
	logs := e.settingsLogs()[before:]
	if len(logs) != 1 || !strings.Contains(logs[0], "target=preset") {
		t.Errorf("logs = %v, want one preset line", logs)
	}
}

// TestShopZones_PresetReplaceWithoutConfirmKeepsAll は、確認で戻るか、確認を経ない要求では置き換えないことを確かめます（TC-52）。
// 不変条件: SHOP-INV-18
func TestShopZones_PresetReplaceWithoutConfirmKeepsAll(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	if w := e.postAs(admin, "/admin/shop/zone-presets/eleven", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("preset: %d", w.Code)
	}
	snapshot := func() string {
		var s string
		if err := e.run.db.QueryRow(`SELECT (SELECT group_concat(id||name, ';') FROM shop_zones) || '|' || (SELECT group_concat(pref_code||'-'||zone_id, ';') FROM shop_zone_prefectures)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	mustContain(t, e.getAs(admin, "/admin/shop/zone-presets/uniform").Body.String(), `<a href="/admin/shop/zones" class="btn btn-secondary">置き換えずに戻る</a>`)
	for _, values := range []url.Values{{}, {"confirm": {"0"}}} {
		e.postAs(admin, "/admin/shop/zone-presets/uniform", values)
	}
	if after := snapshot(); after != before {
		t.Errorf("replaced without the confirmation:\n before %s\n after  %s", before, after)
	}
	if w := e.postAs(admin, "/admin/shop/zone-presets/unknown", url.Values{"confirm": {"1"}}); w.Code != http.StatusNotFound {
		t.Errorf("unknown preset: %d, want 404", w.Code)
	}
}

// TestShopZones_RatesOnlyForAddressMethods は、住所が要る受け取り方には送料の表があり、要らない受け取り方には無いこと（TC-56 の送料の表の部分）、
// 住所の要否を変える要求で送料の表の行が変わらないこと（TC-57 の送料の表の部分）を確かめます。
// 不変条件: SHOP-INV-61
func TestShopZones_RatesOnlyForAddressMethods(t *testing.T) {
	e := newShopCatalog(t, true)
	admin := e.session("admin")
	if w := e.postAs(admin, "/admin/shop/zone-presets/uniform", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("preset: %d", w.Code)
	}
	home := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_item"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	hand := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"手渡し"}, "needs_address": {"0"}, "flat_yen": {"0"}, "description": {"相談して1か月以内に渡します。"}}), "shop_methods", "手渡し", "/admin/shop/methods")
	list := e.getAs(admin, "/admin/shop/methods").Body.String()
	mustContain(t, list, `href="/admin/shop/rates/`+home+`"`)
	if strings.Contains(list, `href="/admin/shop/rates/`+hand+`"`) {
		t.Error("the hand-over method links to a rate table")
	}
	mustContain(t, e.getAs(admin, "/admin/shop/rates/"+home).Body.String(), "送料の表: 宅配便", "商品1つあたりの送料")
	if w := e.getAs(admin, "/admin/shop/rates/"+hand); w.Code != http.StatusNotFound {
		t.Errorf("rates of the hand-over method: %d, want 404", w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/rates/"+hand, url.Values{"rate-" + e.zoneID("全国") + "-" + e.defaultClass(): {"1"}}); w.Code != http.StatusNotFound {
		t.Errorf("save rates of the hand-over method: %d, want 404", w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/rates/"+home, url.Values{"rate-" + e.zoneID("全国") + "-" + e.defaultClass(): {"700"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("rates: %d", w.Code)
	}
	e.postAs(admin, "/admin/shop/methods/"+home, url.Values{"name": {"宅配便"}, "needs_address": {"0"}, "flat_yen": {"500"}, "description": {"相談します。"}, "counting": {"per_item"}})
	if e.count("SELECT count(*) FROM shop_rates WHERE method_id=? AND yen=700", home) != 1 || e.count("SELECT count(*) FROM shop_rates WHERE method_id=?", hand) != 0 {
		t.Error("the rate table changed")
	}
}
