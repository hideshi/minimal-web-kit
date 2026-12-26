package test

// AI エージェント（MCP）から販売条件を書き、送料の設定を読む試験です（docs/plans/shop-mcp-write-plan.md）。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"minimal-web-kit/features"
)

// prepare は、書き込みの道具の確認までを行います。
func (e *shopCatalog) prepare(tool, args string) (features.MCPPlan, error) {
	e.t.Helper()
	return e.tool(tool).Prepare(context.Background(), features.AgentPrincipal{}, json.RawMessage(args))
}

// agent は、書き込みの道具を、確認を承諾したものとして実行し、確認の文を返します。
func (e *shopCatalog) agent(tool, args string) (summary, id string) {
	e.t.Helper()
	plan, err := e.prepare(tool, args)
	if err != nil {
		e.t.Fatalf("%s %s: %v", tool, args, err)
	}
	out, err := e.tool(tool).Apply(context.Background(), features.AgentPrincipal{}, plan.Canonical, plan.State)
	if err != nil {
		e.t.Fatalf("%s %s: %v", tool, args, err)
	}
	return plan.Summary, strings.TrimSpace(jsonField(e.t, out, "id"))
}

// sale は、項目の販売条件の行を1つの文字列にします。行が無ければ空です。
func (e *shopCatalog) sale(id string) string {
	e.t.Helper()
	var s string
	err := e.run.db.QueryRow(`SELECT COALESCE(price_yen, '-') || ' ' || COALESCE(on_hand, '-') || ' ' || when_out || ' ' || made_to_order || ' ' || lead_time || ' ' || COALESCE(max_quantity, '-') || ' ' || COALESCE(class_id, '-')
		FROM shop_item_terms WHERE item_id = ?`, id).Scan(&s)
	if err != nil {
		return ""
	}
	return s
}

// TestShopMCP_WritesSaleTerms は、作成と編集の道具で販売条件を書けて、省いた欄が変わらず、
// 価格と在庫数の変更前と変更後が確認の文の3行目に出ることを確かめます。
// 不変条件: SHOP-INV-4、MCP-INV-9
// ユースケース: UC-SHOP-9
func TestShopMCP_WritesSaleTerms(t *testing.T) {
	e := newShopCatalog(t, true)
	other := e.item("区分のための項目", url.Values{"price": {"1"}}, false)
	class := strconv.FormatInt(shopClass(t, e, other, "長尺"), 10)

	summary, id := e.agent("catalog_create", `{"title":"棒","body":"本文","price_yen":5000,"on_hand":5,"when_out":"make","lead_time":"3週間以内に発送","max_quantity":4,"shipping_class_id":`+class+`}`)
	if got, want := e.sale(id), "5000 5 make 0 3週間以内に発送 4 "+class; got != want {
		t.Errorf("after create: %q, want %q", got, want)
	}
	if line := strings.Split(summary, "\n")[2]; !strings.HasPrefix(line, "変更: 価格 なし（売らない） → ¥5,000、在庫数 数えない → 5、") {
		t.Errorf("line 3 of the create summary = %q", line)
	}
	mustContain(t, summary, "発送までの目安:\n> 3週間以内に発送", "送料区分: 「通常」 → 「長尺」", "公開はしません")

	if w := e.post("/admin/catalog/"+id+"/publish", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	summary, _ = e.agent("catalog_update", `{"id":`+id+`,"price_yen":4800,"on_hand":8}`)
	lines := strings.Split(summary, "\n")
	if !strings.Contains(lines[0], "【公開中の内容が直ちに変わります】") || lines[2] != "変更: 価格 ¥5,000 → ¥4,800、在庫数 5 → 8" {
		t.Errorf("update summary = %q", summary)
	}
	if got, want := e.sale(id), "4800 8 make 0 3週間以内に発送 4 "+class; got != want || e.title(id) != "棒" {
		t.Errorf("after update: %q %q, want %q", got, e.title(id), want)
	}
	mustContain(t, e.get("/catalog/"+id, false).Body.String(), "¥4,800（税込）", "本文")

	// null は空の欄と同じ。扱いも一緒に戻さないと、在庫数だけは空にできない
	if _, err := e.prepare("catalog_update", `{"id":`+id+`,"on_hand":null}`); err == nil {
		t.Error("an item that takes orders without stock lost its stock count")
	}
	e.agent("catalog_update", `{"id":`+id+`,"price_yen":null,"on_hand":null,"when_out":"stop","max_quantity":null}`)
	if got, want := e.sale(id), "- - "+" 0 3週間以内に発送 - "+class; got != want {
		t.Errorf("after clearing: %q, want %q", got, want)
	}
	if strings.Contains(e.get("/catalog/"+id, false).Body.String(), "カートに入れる") {
		t.Error("an item without a price is for sale")
	}

	// 販売条件の無い項目にも書ける
	_, bare := e.agent("catalog_create", `{"title":"盾","body":""}`)
	if got := e.sale(bare); got != "" {
		t.Errorf("terms were made without a request: %q", got)
	}
	e.agent("catalog_update", `{"id":`+bare+`,"made_to_order":true,"lead_time":"1か月以内"}`)
	if got := e.sale(bare); got != "- -  1 1か月以内 - -" {
		t.Errorf("terms of a bare item = %q", got)
	}
}

// TestShopMCP_ChecksLikeTheForm は、販売条件の誤りを画面と同じ検査で断り、どの欄かを返し、入力の値を返さず、何も変えないことを確かめます。
// 不変条件: SHOP-INV-1、SHOP-INV-4、SHOP-INV-5、SHOP-INV-6、SHOP-INV-73、SHOP-INV-74、SHOP-INV-85、MCP-INV-7
func TestShopMCP_ChecksLikeTheForm(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"2"}}, false)
	before := e.sale(id)
	for _, c := range []struct{ field, args string }{
		{"price_yen", `"price_yen":0`},
		{"price_yen", `"price_yen":10000000`},
		{"price_yen", `"price_yen":-1`},
		{"price_yen", `"price_yen":"5000"`},
		{"price_yen", `"price_yen":10.5`},
		{"on_hand", `"on_hand":-1`},
		{"on_hand", `"on_hand":10000`},
		{"max_quantity", `"max_quantity":0`},
		{"max_quantity", `"max_quantity":11`},
		{"made_to_order", `"made_to_order":null`},
		{"made_to_order", `"made_to_order":"1"`},
		{"on_hand", `"made_to_order":true,"lead_time":"1か月以内"`},
		{"lead_time", `"made_to_order":true,"on_hand":null`},
		{"lead_time", `"lead_time":"1行目\\n2行目"`},
		{"lead_time", `"when_out":"make"`},
		{"when_out", `"when_out":"later"`},
		{"when_out", `"when_out":""`},
		{"shipping_class_id", `"shipping_class_id":999`},
		{"shipping_class_id", `"shipping_class_id":0`},
		{"shipping_class_id", `"shipping_class_id":null`},
	} {
		_, err := e.prepare("catalog_update", `{"id":`+id+`,`+strings.ReplaceAll(c.args, `\\n`, `\n`)+`}`)
		var input features.MCPInputError
		if !errors.As(err, &input) || !strings.HasPrefix(input.Message, c.field) {
			t.Errorf("%s: %v, want an input error of %s", c.args, err, c.field)
		}
	}
	for _, args := range []string{`"shipping_class":"通常"`, `"sellable":3`, `"price":3000`} {
		if _, err := e.prepare("catalog_update", `{"id":`+id+`,`+args+`}`); err == nil {
			t.Errorf("accepted an unknown field %s", args)
		}
	}
	if got := e.sale(id); got != before {
		t.Errorf("terms changed: %q, want %q", got, before)
	}
}

// TestShopMCP_ConflictKeepsStock は、確認の後に販売条件か項目が変わったら保存しないこと、
// 販売条件を渡していない編集は、在庫数が動いても通って在庫数を戻さないことを確かめます。
// 不変条件: SHOP-INV-4、SHOP-INV-81、MCP-INV-4
func TestShopMCP_ConflictKeepsStock(t *testing.T) {
	e := newShopCatalog(t, true)
	id := e.item("棒", url.Values{"price": {"3000"}, "on_hand": {"5"}}, false)
	ctx, p := context.Background(), features.AgentPrincipal{}
	update := e.tool("catalog_update")
	for _, c := range []struct{ name, change string }{
		{"stock", "UPDATE shop_item_terms SET on_hand = 3 WHERE item_id = ?"},
		{"price", "UPDATE shop_item_terms SET price_yen = 3500 WHERE item_id = ?"},
		{"title", "UPDATE catalog_items SET title = '管理画面' WHERE id = ?"},
	} {
		plan, err := e.prepare("catalog_update", `{"id":`+id+`,"on_hand":9}`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.run.db.Exec(c.change, id); err != nil {
			t.Fatal(err)
		}
		before := e.sale(id)
		if _, err := update.Apply(ctx, p, plan.Canonical, plan.State); !errors.Is(err, features.ErrMCPConflict) {
			t.Errorf("%s: %v, want a conflict", c.name, err)
		}
		if got := e.sale(id); got != before {
			t.Errorf("%s: terms changed to %q", c.name, got)
		}
	}
	plan, err := e.prepare("catalog_update", `{"id":`+id+`,"title":"新しい棒"}`)
	if err != nil {
		t.Fatal(err)
	}
	e.setOnHand(id, 1)
	if _, err := update.Apply(ctx, p, plan.Canonical, plan.State); err != nil {
		t.Fatal(err)
	}
	if e.title(id) != "新しい棒" || e.onHand(id) != int64(1) {
		t.Errorf("title-only update: %q %v", e.title(id), e.onHand(id))
	}
}

// TestShopMCP_FieldsNeedTheShop は、送料区分の番号を分類の一覧で読めることと、物販の無いサイトの道具に販売条件の欄が無く、渡すと断ることを確かめます。
// 不変条件: SHOP-INV-4
func TestShopMCP_FieldsNeedTheShop(t *testing.T) {
	read := func(e *shopCatalog) map[string]any {
		out, err := e.tool("catalog_classifications").Read(context.Background(), features.AgentPrincipal{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return asJSON(t, out)
	}
	with, without := newShopCatalog(t, true), newShopCatalog(t, false)
	if got := read(with)["shipping_classes"]; !reflect.DeepEqual(got, []any{map[string]any{"id": float64(1), "name": "通常", "is_default": true}}) {
		t.Errorf("shipping_classes = %v", got)
	}
	if got, ok := read(without)["shipping_classes"]; ok {
		t.Errorf("shipping_classes without the shop = %v", got)
	}
	for _, tool := range []string{"catalog_create", "catalog_update"} {
		for _, c := range []struct {
			e    *shopCatalog
			want bool
		}{{with, true}, {without, false}} {
			schema := asJSON(t, c.e.tool(tool).InputSchema)["properties"].(map[string]any)
			for _, field := range []string{"price_yen", "on_hand", "when_out", "made_to_order", "lead_time", "max_quantity", "shipping_class_id"} {
				if _, ok := schema[field]; ok != c.want {
					t.Errorf("%s has %s = %v, want %v", tool, field, ok, c.want)
				}
			}
		}
	}
	if _, err := without.prepare("catalog_create", `{"title":"棒","body":"","price_yen":100}`); err == nil {
		t.Error("a site without the shop accepted a price")
	}
}

func asJSON(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestShopMCP_ShippingIsReadOnly は、物販の道具が送料の設定の読み取りだけで、受け取り方・区分・地域・額と、足りない枠・都道府県を返すことを確かめます。
// 不変条件: SHOP-INV-89、SHOP-INV-13、SHOP-INV-14
// ユースケース: UC-SHOP-10
func TestShopMCP_ShippingIsReadOnly(t *testing.T) {
	e := newShopCatalog(t, true)
	tools := e.run.shop.MCPTools()
	if len(tools) != 1 || tools[0].Name != "shop_shipping" || tools[0].Effect != features.MCPRead || tools[0].Prepare != nil || tools[0].Apply != nil {
		t.Fatalf("shop tools = %+v, want only the read of the shipping settings", tools)
	}
	read := func() map[string]any {
		t.Helper()
		out, err := tools[0].Read(context.Background(), features.AgentPrincipal{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return asJSON(t, out)
	}
	if got := read(); len(got["methods"].([]any)) != 0 || len(got["zones"].([]any)) != 0 || len(got["prefectures_without_zone"].([]any)) != 47 {
		t.Errorf("empty settings = %v", got)
	}

	admin := e.session("admin")
	if w := e.postAs(admin, "/admin/shop/zone-presets/eleven", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	if w := e.postAs(admin, "/admin/shop/zones/"+e.zoneID("北海道")+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	class := e.created(e.postAs(admin, "/admin/shop/classes", url.Values{"name": {"長尺"}, "per_box": {"2"}}), "shop_classes", "長尺", "/admin/shop/classes")
	post := e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"宅配便"}, "needs_address": {"1"}, "counting": {"per_class"}, "free_from_yen": {"10000"}}), "shop_methods", "宅配便", "/admin/shop/methods")
	e.created(e.postAs(admin, "/admin/shop/methods", url.Values{"name": {"手渡し"}, "description": {"1か月以内に渡します"}, "needs_address": {"0"}, "flat_yen": {"0"}}), "shop_methods", "手渡し", "/admin/shop/methods")
	zone := e.zoneID("関東")
	if w := e.postAs(admin, "/admin/shop/rates/"+post, url.Values{"rate-" + zone + "-" + e.defaultClass(): {"800"}, "rate-" + zone + "-" + class: {"0"}}); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}

	got := read()
	if missing := got["prefectures_without_zone"]; !reflect.DeepEqual(missing, []any{"北海道"}) {
		t.Errorf("prefectures_without_zone = %v", missing)
	}
	classes := got["shipping_classes"].([]any)
	if len(classes) != 2 || classes[1].(map[string]any)["name"] != "長尺" || classes[1].(map[string]any)["per_box"] != float64(2) {
		t.Errorf("shipping_classes = %v", classes)
	}
	methods := got["methods"].([]any)
	parcel, hand := methods[0].(map[string]any), methods[1].(map[string]any)
	if parcel["name"] != "宅配便" || parcel["counting"] != "per_class" || parcel["free_from_yen"] != float64(10000) || parcel["rates_admin_path"] != "/admin/shop/rates/"+post || parcel["flat_yen"] != nil {
		t.Errorf("parcel = %v", parcel)
	}
	yen := map[string]any{}
	for _, r := range parcel["rates"].([]any) {
		r := r.(map[string]any)
		yen[r["zone"].(string)+" "+r["shipping_class"].(string)] = r["yen"]
	}
	if want := map[string]any{"関東 通常": float64(800), "関東 長尺": float64(0)}; !reflect.DeepEqual(yen, want) {
		t.Errorf("rates = %v, want %v", yen, want)
	}
	if n := len(parcel["missing_rates"].([]any)); n != (10-1)*2 {
		t.Errorf("missing_rates = %d, want 18", n)
	}
	if hand["flat_yen"] != float64(0) || hand["needs_address"] != false || hand["description"] != "1か月以内に渡します" || hand["missing_rates"] != nil {
		t.Errorf("hand = %v", hand)
	}
	// 道具が示す管理画面が開ける
	for _, path := range []string{parcel["admin_path"].(string), parcel["rates_admin_path"].(string), "/admin/shop/methods", "/admin/shop/classes", "/admin/shop/zones"} {
		if w := e.getAs(admin, path); w.Code != http.StatusOK {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}
