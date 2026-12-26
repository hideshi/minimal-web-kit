package test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 物販の記録の出来事の表の試験（TASK-19。docs/plans/shop/design.md の DD-9）。
// 表に無い出来事・欄・値が1行でも出たら、物販のどの試験も落ちる（bootShop が、試験の終わりに全部の行を照らす）。

const (
	logOrder   = `(?:T-[A-Za-z0-9_-]+|[A-Z0-9]+-[A-Z0-9]{8})` // 製品の番号の形（S-5 の接頭辞と8文字）と、試験の番号（T-A など）
	logCount   = `\d+`
	logBool    = `true|false`
	logStatus  = `[1-5]\d\d`
	logCode    = `[a-z_]{1,64}`
	logKind    = `network|timeout|rate_limited|auth|server|rejected|unexpected|conflict|out_of_stock|db|internal|already_complete`
	logMail    = `acceptance|shipment`
	logState   = `paid|making|shipped|handed_over|cancelled`
	logRequest = `[0-9a-f]+`
)

// shopLogEvents は、物販の出来事と、その欄の値の形です。「?」で終わる欄は、無いことがあります。
var shopLogEvents = map[string]map[string]string{
	"shop checkout started":      {"request_id": logRequest, "order": logOrder, "items": logCount, "total": logCount},
	"shop checkout failed":       {"request_id": logRequest, "stage": `stripe_expire|stripe_create|stripe_read|store|stripe_compensate`, "order?": logOrder, "kind": logKind, "status?": logStatus, "code?": logCode},
	"shop webhook rejected":      {"request_id": logRequest, "reason": `size|signature|timestamp|parse`},
	"shop webhook failed":        {"request_id": logRequest, "stage": `stripe_read|store`, "kind": logKind, "status?": logStatus, "code?": logCode},
	"shop order paid":            {"request_id?": logRequest, "order": logOrder, "review": logBool, "mail": logBool},
	"shop payment without order": {"request_id?": logRequest, "event?": `evt_[A-Za-z0-9_]{1,251}`, "session": `cs_[A-Za-z0-9_]+`, "order?": logOrder},
	"shop order expired":         {"request_id?": logRequest, "order": logOrder, "via": `webhook|sweep|missing`},
	"shop order updated":         {"action": `edit|review`, "order": logOrder, "account": logCount, "from": logState, "to": logState, "parcels": logCount, "stock": `-?\d+`},
	"shop order update rejected": {"request_id": logRequest, "order": logOrder, "account": logCount, "reason": `shared_mismatch|shared_unreadable|shared_changed`, "with": logOrder + `(?:,` + logOrder + `)*`},
	"shop mail sent":             {"order": logOrder, "mail": logMail, "attempt": logCount},
	"shop mail failed":           {"order": logOrder, "mail": logMail, "attempt": logCount, "kind": `temporary|rate_limited|permanent|undelivered|recipient_unreadable|abandoned|mail_off`, "status?": logStatus, "final": logBool},
	"shop mail blocked":          {"service": `mail|stripe`, "status": logStatus},
	"shop mail queued":           {"order": logOrder, "mail": logMail, "account": logCount},
	"shop mail resend requested": {"order": logOrder, "mail": `shipment`, "account": logCount},
	"shop mail withheld":         {"order": logOrder, "mail": logMail},
	"shop mail cancelled":        {"order": logOrder, "mail": logMail, "account?": logCount},
	"shop mail marked manual":    {"order": logOrder, "mail": logMail, "account": logCount},
	"shop mail run failed":       {"kind": logKind, "status?": logStatus, "code?": logCode},
	"shop stripe read failed":    {"request_id?": logRequest, "order": logOrder, "stage": `detail|compare|mail|resend`, "kind": logKind, "status?": logStatus, "code?": logCode},
	"shop sweep":                 {"expired": logCount, "paid": logCount, "purged": logCount, "unbound": logCount, "events": logCount, "failed": logCount, "kind?": logKind, "status?": logStatus, "code?": logCode},
	"shop retention":             {"days": logCount, "due": logCount},
	"shop settings changed":      {"account": logCount, "target": `method|class|zone|rate|preset`, "action": `create|update|delete|replace`},
	"shop request rejected":      {"request_id": logRequest, "route": `POST /cart(?:/items|/checkout)?`},
	"shop cart failed":           {"request_id": logRequest, "error_kind": `\*?[A-Za-z]+\.[A-Za-z]+`},
	"shop admin failed":          {"request_id": logRequest, "error_kind": `\*?[A-Za-z]+\.[A-Za-z]+`},
	"shop render failed":         {"request_id": logRequest},
	"shop config invalid":        {"reason": `.+`}, // 設定の名前と形だけなことは、起動の試験（TC-1・TC-2 ほか）が見る
	"shop config_warning":        {"setting": `AUTH_ORIGIN|SHOP_STRIPE_SECRET_KEY_FILE|SHOP_MAIL_ALLOWED_TO`, "reason": `.+`},
}

var logField = regexp.MustCompile(`([A-Za-z_]+)=("(?:[^"\\]|\\.)*"|\S*)`)

// logRow は、記録の1行の欄です。
func logRow(line string) map[string]string {
	row := map[string]string{}
	for _, m := range logField.FindAllStringSubmatch(line, -1) {
		v := m[2]
		if u, err := strconv.Unquote(v); err == nil {
			v = u
		}
		row[m[1]] = v
	}
	return row
}

// shopLogProblems は、記録のうち表に合わない行です。物販でない行も、決済の画面の識別子と鍵が無いことを見ます。
func shopLogProblems(logs string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		row := logRow(line)
		event := row["msg"]
		if strings.Contains(line, "cs_") && event != "shop payment without order" {
			out = append(out, "決済の画面の識別子: "+line)
		}
		for _, secret := range []string{shopTestSecretKey, shopTestWebhookSecret, shopTestMailKey, "pi_", "session_id"} {
			if strings.Contains(line, secret) {
				out = append(out, "書かない値: "+line)
			}
		}
		if !strings.HasPrefix(event, "shop ") {
			continue
		}
		fields, ok := shopLogEvents[event]
		if !ok {
			out = append(out, "表に無い出来事: "+line)
			continue
		}
		for _, k := range []string{"time", "level", "msg"} {
			delete(row, k)
		}
		for name, form := range fields {
			key, optional := strings.CutSuffix(name, "?")
			v, found := row[key]
			delete(row, key)
			if !found && !optional {
				out = append(out, "欄 "+key+" が無い: "+line)
			}
			if found && !regexp.MustCompile(`^(?:`+form+`)$`).MatchString(v) {
				out = append(out, "欄 "+key+" の値: "+line)
			}
		}
		for key := range row {
			out = append(out, "表に無い欄 "+key+": "+line)
		}
	}
	return out
}

// TestShopLog_TableMatchesTheCode は、コードが出す出来事の名前と表がそろい、名前を文字列で書いていることを確かめます（TC-182）。
func TestShopLog_TableMatchesTheCode(t *testing.T) {
	found := map[string]bool{}
	files, err := filepath.Glob("../features/shop/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	set := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			// 出来事の名前は、logger の呼び出しと、運営者のメールの操作の logMail に渡す
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			arg := -1
			if in, ok := sel.X.(*ast.SelectorExpr); ok && in.Sel.Name == "logger" {
				arg = 0
				if sel.Sel.Name == "Log" {
					arg = 2 // Log(ctx, level, msg, …)
				}
			} else if sel.Sel.Name == "logMail" {
				arg = 1
			}
			if arg < 0 || len(call.Args) <= arg {
				return true
			}
			lit, ok := call.Args[arg].(*ast.BasicLit)
			if !ok {
				if id, ok := call.Args[arg].(*ast.Ident); ok && id.Name == "event" {
					return true // logMail の中。渡す側の文字列を見ている
				}
				t.Errorf("%s: the event name is not a literal", set.Position(call.Pos()))
				return true
			}
			event, _ := strconv.Unquote(lit.Value)
			found[event] = true
			if _, ok := shopLogEvents[event]; !ok {
				t.Errorf("%s: %q is not in the table", set.Position(call.Pos()), event)
			}
			return true
		})
	}
	for event := range shopLogEvents {
		if !found[event] {
			t.Errorf("%q is in the table but not in the code", event)
		}
	}
}

// TestShopLog_ProblemsAreFound は、照らす仕組みが、表に合わない行を見つけることを確かめます。
func TestShopLog_ProblemsAreFound(t *testing.T) {
	const good = `time=x level=INFO msg="shop mail sent" order=T-A mail=shipment attempt=1`
	if p := shopLogProblems(good + "\n" + `time=x level=INFO msg="http request" request_id=ab method=GET status=200 duration=1ms`); len(p) != 0 {
		t.Errorf("good lines: %q", p)
	}
	for name, line := range map[string]string{
		"無い出来事":      `time=x level=INFO msg="shop mail opened" order=T-A`,
		"無い欄":        good + ` to=a@example.invalid`,
		"足りない欄":      `time=x level=INFO msg="shop mail sent" order=T-A mail=shipment`,
		"一覧に無い語":     strings.Replace(good, "mail=shipment", "mail=other", 1),
		"注文番号に識別子":   strings.Replace(good, "T-A", "cs_test_1", 1),
		"注文番号に宛先":    strings.Replace(good, "T-A", "a@example.invalid", 1),
		"アクセスログのクエリ": `time=x level=INFO msg="http request" path="/shop/thanks?session_id=x"`,
	} {
		if len(shopLogProblems(line)) == 0 {
			t.Errorf("%s: not found: %s", name, line)
		}
	}
}

// TestShopLog_EachSceneWritesItsEvents は、購入から発送までの場面ごとに、決めた出来事がちょうど出て、ほかは出ないことを確かめます（TC-182）。
// 出る欄と値は、終わりに表と照らします。
func TestShopLog_EachSceneWritesItsEvents(t *testing.T) {
	e := newShipmentShop(t, map[string]string{"SHOP_ORDER_RETENTION_DAYS": "30", "SHOP_MAIL_ALLOWED_TO": mailTo}, nil)
	admin := e.session("admin")
	seen := map[string]bool{}
	scene := func(name string, want []string, run func()) {
		t.Helper()
		before := e.run.logs.Len()
		run()
		got := []string{}
		for _, line := range strings.Split(e.run.logs.String()[before:], "\n") {
			if event := logRow(line)["msg"]; strings.HasPrefix(event, "shop ") {
				got = append(got, event)
				seen[event] = true
			}
		}
		slices.Sort(got)
		want = slices.Clone(want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	status := func(want int, code int) {
		t.Helper()
		if code != want {
			t.Fatalf("code = %d, want %d", code, want)
		}
	}
	none := []string{}
	b := e.browser()
	var form url.Values

	scene("起動の時の片づけ", []string{"shop retention"}, e.sweep)
	scene("何も無い片づけ", none, e.sweep)
	scene("カートに入れて見る", none, func() {
		b.add(e.it.A, "2")
		_, form = b.ready("1", "13")
		form.Set("consent", "1")
	})
	scene("別の出どころからの送信", []string{"shop request rejected"}, func() {
		status(http.StatusForbidden, b.send(http.MethodPost, "/cart/items", url.Values{"item": {e.it.A}}, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}).Code)
	})
	scene("決済を作れない", []string{"shop checkout failed"}, func() {
		e.stripe.set(func(f *fakeStripe) { f.failStatus = http.StatusServiceUnavailable })
		b.checkout(form)
		e.stripe.set(func(f *fakeStripe) { f.failStatus = 0 })
	})
	scene("決済へ進む", []string{"shop checkout started"}, func() { status(http.StatusSeeOther, b.checkout(form).Code) })
	creates, _ := e.stripe.counts()
	session := "cs_test_" + itoa(int64(creates))
	scene("署名の無い通知", []string{"shop webhook rejected"}, func() {
		status(http.StatusBadRequest, e.deliverRaw(e.eventBody("evt_1", eventCompleted, session), "").Code)
	})
	scene("Stripe から読み直せない", []string{"shop webhook failed"}, func() {
		e.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusBadGateway })
		e.completed("evt_1", session, http.StatusInternalServerError)
		e.stripe.set(func(f *fakeStripe) { f.readStatus = 0 })
	})
	scene("支払い済み", []string{"shop order paid"}, func() { e.completed("evt_1", session, http.StatusOK) })
	scene("同じ通知の再送", none, func() { e.completed("evt_1", session, http.StatusOK) })
	scene("完了の案内", none, func() { b.thanks(session) })
	scene("注文の無い支払い", []string{"shop payment without order"}, func() {
		e.stripe.set(func(f *fakeStripe) { f.numbers["cs_lost"] = "ORD-22222222" })
		e.completed("evt_2", "cs_lost", http.StatusOK)
	})
	id := e.orderID(session)
	scene("受付のお知らせ", []string{"shop mail sent"}, e.runOnce)
	scene("送るものが無い", none, e.runOnce)
	scene("一覧と詳細を見る", none, func() { e.page(admin, ordersPath); e.page(admin, orderDetailPath(id)) })
	scene("届け先を読めない", []string{"shop stripe read failed"}, func() {
		e.stripe.set(func(f *fakeStripe) { f.readStatus = http.StatusBadGateway })
		e.page(admin, orderDetailPath(id))
		e.stripe.set(func(f *fakeStripe) { f.readStatus = 0 })
	})
	scene("発送済みにする", []string{"shop order updated", "shop mail queued"}, func() { e.ship(admin, id, "paid", "1111-2222-3333") })
	scene("発送を取り消す", []string{"shop order updated", "shop mail cancelled"}, func() { e.savedEdit(admin, id, editForm("shipped", "paid", "", "", "")) })
	second := e.consented(orderSeed{number: "T-SECOND"})
	scene("発送のお知らせに失敗する", []string{"shop order updated", "shop mail queued", "shop mail failed"}, func() {
		e.ship(admin, second, "paid", "9999-0000-1111")
		e.mail.set(func(f *fakeMail) { f.always = http.StatusBadRequest })
		e.runOnce()
		e.mail.set(func(f *fakeMail) { f.always = 0 })
	})
	scene("送り直す", []string{"shop mail resend requested", "shop mail sent"}, func() {
		status(http.StatusSeeOther, e.resend(admin, second).Code)
		e.runOnce()
	})
	scene("鍵の誤りで送れない", []string{"shop mail failed", "shop mail blocked"}, func() {
		e.waiting("T-BLOCKED")
		e.mail.set(func(f *fakeMail) { f.always = http.StatusUnauthorized })
		e.runOnce()
		e.mail.set(func(f *fakeMail) { f.always = 0 })
	})
	scene("鍵を直して送れた", []string{"shop mail sent"}, func() { e.now = e.now.Add(time.Hour); e.runOnce() })
	scene("送ってよい宛先に無い", []string{"shop mail withheld"}, func() {
		e.waiting("T-WITHHELD")
		e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"email": "someone@example.test"} })
		e.runOnce()
		e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"name": "見本 花子", "email": mailTo} })
	})
	other := e.seedOrder(orderSeed{number: "T-OTHER"})
	scene("同じ番号で届け先が違う", []string{"shop order update rejected"}, func() {
		e.stripe.set(func(f *fakeStripe) {
			f.ships = map[string]map[string]any{"cs_test_T_SECOND": addresseeOf("見本 花子", "100-0001", "1-1"), "cs_test_T_OTHER": addresseeOf("別の 人", "100-0001", "1-1")}
		})
		status(http.StatusBadRequest, e.postAs(admin, editPath(other), editForm("paid", "shipped", "ヤマト運輸", "", "9999-0000-1111")).Code)
	})
	marked := e.seedOrder(orderSeed{number: "T-MARKED", mail: "failed"})
	scene("自分で知らせた", []string{"shop mail marked manual"}, func() {
		status(http.StatusSeeOther, e.postAs(admin, orderDetailPath(marked)+"/manual", url.Values{"mail": {"acceptance"}}).Code)
	})
	scene("送料の設定を変える", []string{"shop settings changed"}, func() {
		status(http.StatusSeeOther, e.postAs(admin, "/admin/shop/classes", url.Values{"name": {"記録の区分"}, "per_box": {"1"}}).Code)
	})
	scene("期限切れの通知", []string{"shop order expired"}, func() {
		e.overdue(1, "expired")
		e.expired("evt_3", "cs_old_1", http.StatusOK)
	})
	scene("期限切れの片づけ", []string{"shop order expired", "shop sweep"}, func() {
		e.overdue(1, "expired")
		e.now = e.now.Add(time.Second)
		e.sweep()
	})
	scene("メールの行を読み書きできない", []string{"shop mail run failed", "shop mail run failed"}, func() {
		e.waiting("T-DB")
		e.exec(`ALTER TABLE shop_mails RENAME TO shop_mails_gone`)
		// 記録は止めた後に読む（動いている間に読むと競合する）。起動の時の早める処理と、最初の回の2行
		e.startLoop(func() bool { time.Sleep(300 * time.Millisecond); return true })
		e.exec(`ALTER TABLE shop_mails_gone RENAME TO shop_mails`)
	})
	scene("注文を読めない", []string{"shop admin failed"}, func() {
		e.exec(`ALTER TABLE shop_order_lines RENAME TO shop_order_lines_gone`)
		status(http.StatusInternalServerError, e.getAs(admin, orderDetailPath(id)).Code)
		e.exec(`ALTER TABLE shop_order_lines_gone RENAME TO shop_order_lines`)
	})
	scene("カートを読めない", []string{"shop cart failed"}, func() {
		e.exec(`ALTER TABLE shop_cart_lines RENAME TO shop_cart_lines_gone`)
		status(http.StatusInternalServerError, b.get("/cart").Code)
		e.exec(`ALTER TABLE shop_cart_lines_gone RENAME TO shop_cart_lines`)
	})
	// 起動の時の出来事は起動の試験が見る。描画の失敗は、テンプレートの誤りでだけ起きるので起こせない
	for event := range shopLogEvents {
		if !seen[event] && !slices.Contains([]string{"shop config invalid", "shop config_warning", "shop render failed"}, event) {
			t.Errorf("no scene writes %q", event)
		}
	}
	if strings.Contains(e.run.logs.String(), "1111-2222-3333") || strings.Contains(e.run.logs.String(), mailTo) {
		t.Error("the log has a tracking number or an address")
	}
}
