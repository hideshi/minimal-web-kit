package test

// 物販のカートの操作（入れる・数量を変える・外す・所有者の分離・出どころ）の試験（TASK-6）。
// 送料・受け取り方・同意・決済は TASK-7・TASK-8 で足す。

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"minimal-web-kit/features/auth/authtest"
	"minimal-web-kit/internal/web"
)

// shopBrowser は、公開の画面を使う1つのブラウザです。カートの Cookie を覚えます。
type shopBrowser struct {
	e      *shopCatalog
	cookie *http.Cookie
}

func (e *shopCatalog) browser() *shopBrowser { return &shopBrowser{e: e} }

// send は要求を送り、カートの Cookie を受け取ったら覚えます。headers が nil なら同じオリジンの見出しを付けます。
func (b *shopBrowser) send(method, path string, values url.Values, headers map[string]string) *httptest.ResponseRecorder {
	var req *http.Request
	if values != nil {
		req = httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	if headers == nil {
		headers = map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:8080"}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	w := httptest.NewRecorder()
	b.e.run.routes.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		if c.Name == "session" && c.Value != "" {
			b.cookie = c
		}
	}
	return w
}

func (b *shopBrowser) get(path string) *httptest.ResponseRecorder {
	return b.send(http.MethodGet, path, nil, nil)
}

// add は、カタログの詳細の「カートに入れる」と同じ要求を送ります。
func (b *shopBrowser) add(item, quantity string) *httptest.ResponseRecorder {
	return b.send(http.MethodPost, "/cart/items", url.Values{"item_id": {item}, "quantity": {quantity}}, nil)
}

var csrfInput = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

// update は、カートの画面のフォームを送ります。CSRF の値はカートの画面から取ります。
func (b *shopBrowser) update(values url.Values) *httptest.ResponseRecorder {
	b.e.t.Helper()
	m := csrfInput.FindStringSubmatch(b.get("/cart").Body.String())
	if m == nil {
		b.e.t.Fatal("the cart page has no csrf token")
	}
	values.Set("csrf_token", m[1])
	return b.send(http.MethodPost, "/cart", values, nil)
}

// lines は、このブラウザのカートの行（項目 → 数量）です。
func (b *shopBrowser) lines() map[string]int {
	b.e.t.Helper()
	out := map[string]int{}
	if b.cookie == nil {
		return out
	}
	rows, err := b.e.run.db.Query(`SELECT l.item_id, l.quantity FROM shop_cart_lines l JOIN sessions s ON s.owner_id = l.owner_id WHERE s.token_hash = ?`, sessionHash(b.cookie.Value))
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var item string
		var q int
		if err := rows.Scan(&item, &q); err != nil {
			b.e.t.Fatal(err)
		}
		out[item] = q
	}
	return out
}

// sessionHash は、Cookie の値から sessions の token_hash を作ります（キットのセッションと同じ SHA-256）。
func sessionHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func strconvItoa(n int) string { return strconv.Itoa(n) }

// newShopCatalogWith は、起動の選択肢を指定して物販のサーバーを作ります。
func newShopCatalogWith(t *testing.T, s shopStart) *shopCatalog {
	t.Helper()
	run := bootShop(t, s, true)
	if run.err != nil {
		t.Fatal(run.err)
	}
	cookie, _ := authtest.NewAccountSession(t, run.db, "admin")
	csrf := authtest.CSRFToken(t, run.routes, "/admin/catalog/new", cookie)
	return &shopCatalog{t: t, run: run, cookie: cookie, csrf: csrf}
}

func (e *shopCatalog) allLines() int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM shop_cart_lines")
}

// setPrice は、管理画面から項目の価格を変えます（空なら価格を消す）。
func (e *shopCatalog) setPrice(id, price string) {
	e.t.Helper()
	if w := e.post("/admin/catalog/"+id, url.Values{"title": {e.title(id)}, "body": {"本文"}, "price": {price}}); w.Code != http.StatusSeeOther {
		e.t.Fatalf("set price: %d %s", w.Code, w.Body.String())
	}
}

// shopFakeContact は、お問い合わせの行き先を申告するだけの機能です（お問い合わせが有効なサイトの代わり）。
type shopFakeContact struct{}

func (shopFakeContact) Name() string                                       { return "fakecontact" }
func (shopFakeContact) Init(*sql.DB) error                                 { return nil }
func (shopFakeContact) RegisterRoutes(*http.ServeMux, *web.SessionManager) {}
func (shopFakeContact) ContactLink() (web.ContactLink, bool) {
	return web.ContactLink{Href: "/contact"}, true
}

const (
	limitIntro = "この商品は1回のご注文で3つまでです。"
)

// TestShopCart_AddPurchasableItem は、公開中で価格のある項目を詳細から入れると、カートに1行入り、カートの画面に出ることを確かめます（TC-5）。
// 不変条件: SHOP-INV-3
func TestShopCart_AddPurchasableItem(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	mustContain(t, e.get("/catalog/"+a, false).Body.String(), "¥3,000（税込）", "カートに入れる")
	b := e.browser()
	w := b.add(a, "1")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/cart") {
		t.Fatalf("add: %d %s", w.Code, w.Header().Get("Location"))
	}
	if got := b.lines(); len(got) != 1 || got[a] != 1 {
		t.Errorf("cart lines = %v, want A×1", got)
	}
	mustContain(t, b.get(w.Header().Get("Location")).Body.String(), "カートに入れました。", "項目 A")
}

// TestShopCart_UnavailableItemCannotBeAdded は、価格が空か非公開の項目を直接の要求で入れようとしても拒まれ、行ができないことを確かめます
// （TC-6 のカートの部分。表示の部分は TASK-2 の TestShopCatalog_NoPurchaseWhenNotForSale）。
// 不変条件: SHOP-INV-3
func TestShopCart_UnavailableItemCannotBeAdded(t *testing.T) {
	e := newShopCatalog(t, true)
	noPrice := e.item("価格が空の項目", url.Values{}, true)
	hidden := e.item("非公開の秘密の項目", url.Values{"price": {"3000"}}, false)
	b := e.browser()
	for _, id := range []string{noPrice, hidden, "999999"} {
		w := b.add(id, "1")
		if w.Code == http.StatusSeeOther {
			t.Errorf("item %s was accepted", id)
		}
		mustContain(t, w.Body.String(), "今はお求めいただけません。")
		if strings.Contains(w.Body.String(), "非公開の秘密の項目") {
			t.Error("the title of an unpublished item is shown")
		}
	}
	if n := e.allLines(); n != 0 {
		t.Errorf("cart lines = %d, want 0", n)
	}
}

// TestShopCart_LeadTimeOnCartLine は、受注生産の項目をカートに入れると、カートの行に発送までの目安が出ることを確かめます（TC-9 のカートの部分）。
// 不変条件: SHOP-INV-5
func TestShopCart_LeadTimeOnCartLine(t *testing.T) {
	e := newShopCatalog(t, true)
	item := e.item("項目 B", url.Values{"price": {"8000"}, "made_to_order": {"1"}, "lead_time": {"入金から3週間以内に発送"}}, true)
	b := e.browser()
	b.add(item, "1")
	mustContain(t, b.get("/cart").Body.String(), "受注生産: 入金から3週間以内に発送")
}

// TestShopCart_QuantityOneToThree は、数量 1・2・3 で入れられ、カートに数量・単価・小計が出ることを確かめます（TC-12）。
// 不変条件: SHOP-INV-6、SHOP-INV-10
func TestShopCart_QuantityOneToThree(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	for q, subtotal := range map[string]string{"1": "¥3,000", "2": "¥6,000", "3": "¥9,000"} {
		b := e.browser()
		if w := b.add(a, q); w.Code != http.StatusSeeOther {
			t.Fatalf("add %s: %d %s", q, w.Code, w.Body.String())
		}
		body := b.get("/cart").Body.String()
		mustContain(t, body, "¥3,000（税込）", subtotal, `<option value="`+q+`" selected>`)
		if got := b.lines()[a]; strconvItoa(got) != q {
			t.Errorf("quantity = %d, want %s", got, q)
		}
	}
}

// TestShopCart_LimitIsRejectedWithCount は、上限を超える数量を拒み、今の数とお問い合わせへのリンクを出すことを確かめます（TC-13）。
// 不変条件: SHOP-INV-6
func TestShopCart_LimitIsRejectedWithCount(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{contact: true})
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "3")
	w := b.add(a, "1")
	if w.Code == http.StatusSeeOther {
		t.Fatal("a 4th item was accepted")
	}
	mustContain(t, w.Body.String(), limitIntro, "カートに3つ入っているので、これ以上は入れられません。", `aria-invalid="true"`)
	w = b.update(url.Values{"qty-" + a: {"4"}, "price-" + a: {"3000"}})
	if w.Code == http.StatusSeeOther {
		t.Fatal("quantity 4 on the cart page was accepted")
	}
	mustContain(t, w.Body.String(), limitIntro, "カートに3つ入っています。", `aria-invalid="true"`)
	for _, q := range []string{"0", "4"} {
		w := b.add(a, q)
		if w.Code == http.StatusSeeOther {
			t.Errorf("quantity %s from the detail was accepted", q)
		}
		mustContain(t, w.Body.String(), limitIntro, "カートに3つ入っている")
	}
	if got := b.lines()[a]; got != 3 {
		t.Errorf("quantity = %d, want 3", got)
	}
}

// TestShopCart_LimitCountsWhatIsInCart は、足して3を超える入れ方も拒み、今の数とあと入れられる数を出すことを確かめます（TC-14）。
// 不変条件: SHOP-INV-6
func TestShopCart_LimitCountsWhatIsInCart(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "2")
	w := b.add(a, "2")
	if w.Code == http.StatusSeeOther {
		t.Fatal("2+2 was accepted")
	}
	mustContain(t, w.Body.String(), "カートに2つ入っているので、あと1つまで入れられます。")
	if got := b.lines()[a]; got != 2 {
		t.Errorf("quantity = %d, want 2", got)
	}
	// 足して3ちょうどは受ける
	if w := b.add(a, "1"); w.Code != http.StatusSeeOther {
		t.Errorf("2+1: %d", w.Code)
	}
	if got := b.lines()[a]; got != 3 {
		t.Errorf("quantity = %d, want 3", got)
	}
}

// TestShopCart_LimitDoesNotSuggestContact は、お問い合わせが有効なサイトでも、上限の案内と今の数だけを出すことを確かめます（TC-15。Q-103）。
func TestShopCart_LimitDoesNotSuggestContact(t *testing.T) {
	e := newShopCatalogWith(t, shopStart{contact: true})
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "3")
	for name, body := range map[string]string{
		"detail": b.add(a, "1").Body.String(),
		"cart":   b.update(url.Values{"qty-" + a: {"4"}}).Body.String(),
	} {
		mustContain(t, body, limitIntro, "カートに3つ入ってい")
		if strings.Contains(body, "ご希望のときは") {
			t.Errorf("%s suggests to contact", name)
		}
	}
}

// TestShopCart_CookieOnlyWhenAdding は、カタログの一覧・詳細とカートの表示では Cookie を出さず、「カートに入れる」で初めて
// 匿名セッションの Cookie を1つ出すことを確かめます（TC-17。TC-18 のカタログとカートの部分）。
// 不変条件: SHOP-INV-8
func TestShopCart_CookieOnlyWhenAdding(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	sessions := e.count("SELECT count(*) FROM sessions")
	b := e.browser()
	for _, path := range []string{"/catalog", "/catalog/" + a, "/cart"} {
		if w := b.get(path); len(w.Result().Cookies()) != 0 {
			t.Errorf("GET %s sets a cookie", path)
		}
	}
	if n := e.count("SELECT count(*) FROM sessions"); n != sessions {
		t.Errorf("sessions = %d, want %d", n, sessions)
	}
	w := b.add(a, "1")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "session" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookies = %+v, want one anonymous session cookie", cookies)
	}
	if n := e.count("SELECT count(*) FROM sessions"); n != sessions+1 {
		t.Errorf("sessions = %d, want %d", n, sessions+1)
	}
	if n := e.allLines(); n != 1 {
		t.Errorf("cart lines = %d, want 1", n)
	}
	// 2回目は同じセッションを使う。Cookie は同じ値で、期限だけを延ばす（Q-59）
	if again := b.add(a, "1").Result().Cookies(); len(again) != 1 || again[0].Raw != cookies[0].Raw || e.count("SELECT count(*) FROM sessions") != sessions+1 {
		t.Errorf("the second add: cookies %v, want the same one", again)
	}
}

// TestShopCart_OwnersAreSeparated は、別のブラウザのカートは見えず、同じ項目を送ってもほかのカートが変わらないことを確かめます（TC-19）。
// 不変条件: SHOP-INV-7
func TestShopCart_OwnersAreSeparated(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	other := e.item("項目 X", url.Values{"price": {"500"}}, true)
	b1, b2 := e.browser(), e.browser()
	b1.add(a, "2")
	b2.add(other, "1") // ブラウザ2にもカートとセッションがある
	page := b2.get("/cart").Body.String()
	if strings.Contains(page, "項目 A") {
		t.Error("browser 2 sees the item of browser 1")
	}
	for _, q := range []string{"0", "3"} {
		b2.update(url.Values{"qty-" + a: {q}, "price-" + a: {"3000"}, "qty-" + other: {"1"}, "price-" + other: {"500"}})
	}
	if got := b1.lines(); got[a] != 2 || len(got) != 1 {
		t.Errorf("browser 1 cart = %v, want A×2", got)
	}
	if got := b2.lines(); len(got) != 1 || got[other] != 1 {
		t.Errorf("browser 2 cart = %v, want X×1 only", got)
	}
}

// TestShopCart_OwnerReadsOwnCart は、同じブラウザで開き直すと自分のカートが出ることを確かめます（TC-20）。
// 不変条件: SHOP-INV-7
func TestShopCart_OwnerReadsOwnCart(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "2")
	mustContain(t, b.get("/cart").Body.String(), "項目 A", `<option value="2" selected>`, "¥6,000")
}

// TestShopCart_ChangeAndRemove は、カートの画面で数量を変え、0 で外すと、開き直したときに合った小計と商品の合計が出ることを確かめます
// （AC-7 のカートの部分。送料と合計の TC-16 は TASK-7）。
// 不変条件: SHOP-INV-10、SHOP-INV-52
func TestShopCart_ChangeAndRemove(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	bItem := e.item("項目 B", url.Values{"price": {"1000"}}, true)
	br := e.browser()
	br.add(a, "1")
	br.add(bItem, "2")
	mustContain(t, br.get("/cart").Body.String(), "商品の合計 ¥5,000（税込）・3点")
	w := br.update(url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}, "qty-" + bItem: {"0"}, "price-" + bItem: {"1000"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	if got := br.lines(); len(got) != 1 || got[a] != 3 {
		t.Errorf("cart = %v, want A×3", got)
	}
	body := br.get("/cart").Body.String()
	mustContain(t, body, "¥9,000", "商品の合計 ¥9,000（税込）・3点")
	if strings.Contains(body, "項目 B") {
		t.Error("the removed line is shown")
	}
	// 全部外すと空のカート
	br.update(url.Values{"qty-" + a: {"0"}, "price-" + a: {"3000"}})
	mustContain(t, br.get("/cart").Body.String(), "カートに商品はありません。", `href="/catalog"`)
}

// TestShopCart_UnavailableLineIsMarked は、入れた後に非公開・価格が空・削除になった行に、買えないことを出し、小計を「—」にして
// 商品の合計に入れないことを確かめます（TC-23 のカートの表示の部分。決済へ進めないことは TASK-8）。
// 不変条件: SHOP-INV-11
func TestShopCart_UnavailableLineIsMarked(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	hidden := e.item("項目 H", url.Values{"price": {"1000"}}, true)
	noPrice := e.item("項目 P", url.Values{"price": {"1000"}}, true)
	gone := e.item("項目 D", url.Values{"price": {"1000"}}, true)
	b := e.browser()
	for _, id := range []string{a, hidden, noPrice, gone} {
		b.add(id, "1")
	}
	if w := e.post("/admin/catalog/"+hidden+"/unpublish", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("unpublish: %d", w.Code)
	}
	e.setPrice(noPrice, "")
	if w := e.post("/admin/catalog/"+gone+"/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatalf("delete: %d", w.Code)
	}
	body := b.get("/cart").Body.String()
	if n := strings.Count(body, "今はお求めいただけません。「カートから外す」を押してください。"); n != 3 {
		t.Errorf("unavailable notes = %d, want 3", n)
	}
	mustContain(t, body, "取り扱いを終えた商品", "商品の合計 ¥3,000（税込）・1点", `<option value="0">0（カートから外す）</option>`)
	if strings.Contains(body, `href="/catalog/`+hidden+`"`) {
		t.Error("an unpublished line links to its detail")
	}
	// 買えない行も外せる
	b.update(url.Values{"qty-" + a: {"1"}, "price-" + a: {"3000"}, "qty-" + hidden: {"0"}, "qty-" + noPrice: {"0"}, "qty-" + gone: {"0"}})
	if got := b.lines(); len(got) != 1 {
		t.Errorf("cart = %v, want A only", got)
	}
}

// TestShopCart_PriceChangeIsShownUntilSeen は、価格が変わった行に前の価格を出し、新しい価格を見せた画面から送ると消えることを確かめます（TC-25）。
// 不変条件: SHOP-INV-10
func TestShopCart_PriceChangeIsShownUntilSeen(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "2")
	e.setPrice(a, "3500")
	mustContain(t, b.get("/cart").Body.String(), "¥7,000", "価格が変わりました（前: ¥3,000）", `name="price-`+a+`" value="3500"`)
	b.update(url.Values{"qty-" + a: {"2"}, "price-" + a: {"3500"}})
	if strings.Contains(b.get("/cart").Body.String(), "価格が変わりました") {
		t.Error("the old price is still shown after sending from the new price")
	}
}

// TestShopCart_PriceKeptWhenSentFromOldPage は、変わる前の価格を添えた送信では行の価格を揃えず、次の表示でも前の価格を出すことを確かめます
// （TC-26 のカートの部分。決済に今の価格を使うことは TASK-8）。
// 不変条件: SHOP-INV-10
func TestShopCart_PriceKeptWhenSentFromOldPage(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "2")
	e.setPrice(a, "3500")
	b.update(url.Values{"qty-" + a: {"2"}, "price-" + a: {"3000"}})
	if e.count("SELECT count(*) FROM shop_cart_lines WHERE item_id=? AND seen_price_yen=3000", a) != 1 {
		t.Error("the line price was changed by a page with the old price")
	}
	mustContain(t, b.get("/cart").Body.String(), "価格が変わりました（前: ¥3,000）", "¥7,000")
	// 3,500円を見せた画面を開いている間に 4,000円に変わった。送られた 3,500円にも揃えない（行の価格は 3,000円のまま）
	e.setPrice(a, "4000")
	b.send(http.MethodPost, "/cart", url.Values{"qty-" + a: {"2"}, "price-" + a: {"3500"}, "csrf_token": {csrfInput.FindStringSubmatch(b.get("/cart").Body.String())[1]}}, nil)
	if e.count("SELECT count(*) FROM shop_cart_lines WHERE item_id=? AND seen_price_yen=3000", a) != 1 {
		t.Error("the line price was changed to a price that is not the current one")
	}
	mustContain(t, b.get("/cart").Body.String(), "価格が変わりました（前: ¥3,000）", "¥8,000")
}

// TestShopCart_HeaderHasCartLinkOnly は、物販を登録したサーバーだけ公開のヘッダーにカートへのリンクが1つあることを確かめます（TC-27）。
// 不変条件: SHOP-INV-12
func TestShopCart_HeaderHasCartLinkOnly(t *testing.T) {
	with := newShopCatalog(t, true)
	if n := strings.Count(with.get("/catalog", false).Body.String(), `href="/cart"`); n != 1 {
		t.Errorf("cart links with the shop = %d, want 1", n)
	}
	without := newShopCatalog(t, false)
	if strings.Contains(without.get("/catalog", false).Body.String(), `href="/cart"`) {
		t.Error("a site without the shop links to the cart")
	}
}

// TestShopCart_HeaderShowsOwnCountOnly は、公開の画面のヘッダーに、本人のカートの点数だけが出て、ほかの人の点数と商品の名前が出ないことを確かめます
// （TC-28。2026-12-26 に「所有者で変わらない」から改めた。画面ごとの確かめは shop_header_count_test.go）。
// 不変条件: SHOP-INV-12
func TestShopCart_HeaderShowsOwnCountOnly(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b1, b2 := e.browser(), e.browser()
	b1.add(a, "3")
	b2.add(a, "1")
	header := func(b *shopBrowser) string {
		h, _, _ := strings.Cut(b.get("/catalog").Body.String(), "</header>")
		return h
	}
	mustContain(t, header(b1), cartCountHTML("3"))
	mustContain(t, header(b2), cartCountHTML("1"))
	if h := header(e.browser()); strings.Contains(h, anyCartCount) || strings.Contains(header(b1), "項目 A") {
		t.Error("the header shows a count to a visitor without a cart, or an item name")
	}
}

// TestShopCart_CrossOriginIsRejected は、出どころの違う要求ではカートが変わらず、403 と短い文を返し、記録を1行残すことを確かめます
// （TC-29 のカートの部分。決済へ進む要求は TASK-8）。
// 不変条件: SHOP-INV-21
func TestShopCart_CrossOriginIsRejected(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "1")
	csrf := csrfInput.FindStringSubmatch(b.get("/cart").Body.String())[1]
	before := strings.Count(e.run.logs.String(), "shop request rejected")
	cases := []map[string]string{
		{"Sec-Fetch-Site": "same-origin", "Origin": "https://evil.example"},
		{"Sec-Fetch-Site": "same-site", "Origin": "http://localhost:8080"},
		{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"},
		{},
	}
	for i, h := range cases {
		for _, p := range []struct {
			path   string
			values url.Values
		}{
			{"/cart/items", url.Values{"item_id": {a}, "quantity": {"1"}}},
			{"/cart", url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}, "csrf_token": {csrf}}},
		} {
			w := b.send(http.MethodPost, p.path, p.values, h)
			if w.Code != http.StatusForbidden {
				t.Errorf("case %d %s: %d, want 403", i, p.path, w.Code)
			}
			mustContain(t, w.Body.String(), "お使いのブラウザでは購入できません。新しいブラウザでお試しください。")
		}
	}
	if got := b.lines()[a]; got != 1 {
		t.Errorf("quantity = %d, want 1", got)
	}
	if n := strings.Count(e.run.logs.String(), "shop request rejected") - before; n != 2*len(cases) {
		t.Errorf("rejected logs = %d, want %d", n, 2*len(cases))
	}
}

// TestShopCart_SameOriginIsAccepted は、同じオリジンの要求は受けることを確かめます（TC-30 のカートの部分）。
// 不変条件: SHOP-INV-21
func TestShopCart_SameOriginIsAccepted(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	for _, origin := range []string{"http://localhost:8080", ""} {
		h := map[string]string{"Sec-Fetch-Site": "same-origin"}
		if origin != "" {
			h["Origin"] = origin
		}
		if w := b.send(http.MethodPost, "/cart/items", url.Values{"item_id": {a}, "quantity": {"1"}}, h); w.Code != http.StatusSeeOther {
			t.Errorf("origin %q: %d", origin, w.Code)
		}
	}
	if w := b.update(url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}}); w.Code != http.StatusSeeOther {
		t.Errorf("update: %d", w.Code)
	}
	if got := b.lines()[a]; got != 3 {
		t.Errorf("quantity = %d, want 3", got)
	}
}

// TestShopCart_QuantityFormIsChecked は、数量の形の誤りは、上限の規則と別に形の検査で拒むことを確かめます（TC-193）。
func TestShopCart_QuantityFormIsChecked(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "1")
	for _, q := range []string{"-1", "a", "", "１"} {
		w := b.add(a, q)
		if w.Code != http.StatusBadRequest {
			t.Errorf("quantity %q: %d, want 400", q, w.Code)
		}
		if strings.Contains(w.Body.String(), "カートに1つ入っている") {
			t.Errorf("quantity %q: the limit text is shown", q)
		}
	}
	for _, id := range []string{"0", "-1", "x", ""} {
		if w := b.add(id, "1"); w.Code != http.StatusBadRequest {
			t.Errorf("item %q: %d, want 400", id, w.Code)
		}
	}
	if got := b.lines(); len(got) != 1 || got[a] != 1 {
		t.Errorf("cart = %v, want A×1", got)
	}
}

// TestShopCart_CartFormNeedsCSRF は、セッションのある要求は、同じオリジンでも CSRF の値が無いか違えば拒むことを確かめます
// （TC-194 の `POST /cart` の部分。`POST /cart/checkout` は TASK-8）。
// 不変条件: SHOP-INV-21
func TestShopCart_CartFormNeedsCSRF(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "1")
	for _, token := range []string{"", "0123abcd"} {
		values := url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}}
		if token != "" {
			values.Set("csrf_token", token)
		}
		if w := b.send(http.MethodPost, "/cart", values, nil); w.Code != http.StatusForbidden {
			t.Errorf("token %q: %d, want 403", token, w.Code)
		}
	}
	if got := b.lines()[a]; got != 1 {
		t.Errorf("quantity = %d, want 1", got)
	}
	if w := b.update(url.Values{"qty-" + a: {"3"}, "price-" + a: {"3000"}}); w.Code != http.StatusSeeOther {
		t.Errorf("with the token: %d", w.Code)
	}
}

// TestShopCart_ResponsesAreNotStored は、カートの画面と、上限で戻した購入の欄の応答を Cache-Control: no-store で返すことを確かめます
// （DD-10 の G-8。公開キャッシュを付けない）。
func TestShopCart_ResponsesAreNotStored(t *testing.T) {
	e := newShopCatalog(t, true)
	a := e.item("項目 A", url.Values{"price": {"3000"}}, true)
	b := e.browser()
	b.add(a, "3")
	for name, w := range map[string]*httptest.ResponseRecorder{"cart": b.get("/cart"), "limit": b.add(a, "1")} {
		if got := w.Header().Get("Cache-Control"); !strings.HasPrefix(got, "no-store") {
			t.Errorf("%s Cache-Control = %q", name, got)
		}
	}
}
