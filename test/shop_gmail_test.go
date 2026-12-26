package test

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"io"
	"mime"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"minimal-web-kit/features/shop"
)

// Gmail の送信サーバー（SMTP）への送信の試験。偽のサーバーで受け、本物へは送らない。

const (
	gmailFrom     = "shop.sample@gmail.test"
	gmailPassword = "canarypasswd0123"
	gmailLogin    = "\x00" + gmailFrom + "\x00" + gmailPassword
)

// fakeGmail は、最初から TLS で受ける偽の SMTP サーバーです。
type fakeGmail struct {
	ln net.Listener

	mu       sync.Mutex
	logins   []string
	commands []string          // AUTH の中身を除く、受けた命令
	mails    []string          // 受け取った見出しと本文の全体
	replies  map[string]string // 命令（GREETING・AUTH・MAIL・RCPT・DATA・BODY・QUIT）ごとの応答。無ければ成功。「-」なら応答せずに切る
	stall    string            // この命令で、応答せずに待つ
}

func newFakeGmail(t *testing.T) *fakeGmail {
	t.Helper()
	// 試験の全体で信頼している、httptest の証明書を使う
	srv := httptest.NewTLSServer(nil)
	cert := srv.TLS.Certificates[0]
	srv.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeGmail{ln: ln, replies: map[string]string{}}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	return f
}

// answer は、命令への応答を返します。続けられなければ false です。
func (f *fakeGmail) answer(conn net.Conn, command, ok string) bool {
	f.mu.Lock()
	reply, set := f.replies[command]
	stall := f.stall == command
	f.mu.Unlock()
	if stall {
		_, _ = io.Copy(io.Discard, conn)
		return false
	}
	if !set {
		reply = ok
	}
	if reply == "-" {
		return false
	}
	_, err := io.WriteString(conn, reply+"\r\n")
	return err == nil && (command != "BODY" || !set)
}

func (f *fakeGmail) serve(conn net.Conn) {
	defer conn.Close()
	if !f.answer(conn, "GREETING", "220 fake ESMTP") {
		return
	}
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, rest, _ := strings.Cut(line, " ")
		f.mu.Lock()
		if verb == "AUTH" {
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
			f.logins = append(f.logins, string(raw))
			line = verb
		}
		f.commands = append(f.commands, line)
		f.mu.Unlock()
		ok := "250 2.1.0 OK"
		switch verb {
		case "EHLO":
			ok = "250-fake\r\n250-8BITMIME\r\n250-SMTPUTF8\r\n250 AUTH LOGIN PLAIN"
		case "AUTH":
			ok = "235 2.7.0 Accepted"
		case "DATA":
			ok = "354 Go ahead"
		case "QUIT":
			ok = "221 2.0.0 closing"
		}
		if !f.answer(conn, verb, ok) || verb == "QUIT" {
			return
		}
		f.mu.Lock()
		_, refused := f.replies[verb]
		f.mu.Unlock()
		if verb != "DATA" || refused {
			continue
		}
		var body strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line == ".\r\n" {
				break
			}
			body.WriteString(line)
		}
		f.mu.Lock()
		f.mails = append(f.mails, body.String())
		f.mu.Unlock()
		if !f.answer(conn, "BODY", "250 2.0.0 OK") {
			return
		}
	}
}

func (f *fakeGmail) reply(command, reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = map[string]string{command: reply}
}

func (f *fakeGmail) logged() (logins, commands, mails []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.logins...), append([]string{}, f.commands...), append([]string{}, f.mails...)
}

// newGmailShop は、偽の Gmail につないだ物販です。
func newGmailShop(t *testing.T, password string) (*mailShop, *fakeGmail) {
	t.Helper()
	g := newFakeGmail(t)
	e := newMailShop(t, map[string]string{"MAIL_PROVIDER": "gmail", "SHOP_MAIL_FROM": gmailFrom, "MAIL_CLOUDFLARE_ACCOUNT_ID": "",
		"SHOP_MAIL_API_BASE": "smtps://" + g.ln.Addr().String(), "MAIL_API_KEY_FILE": writeShopKey(t, t.TempDir(), "app-password", password, 0o600)},
		func(h *shop.TestHooks) { h.MailTimeout = 5 * time.Second })
	return e, g
}

// readMail は、受けた1通を読み、件名と本文を元の文字に戻します。
func readMail(t *testing.T, raw string) (header mail.Header, subject, text string) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if subject, err = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, m.Body))
	if err != nil {
		t.Fatal(err)
	}
	return m.Header, subject, string(body)
}

// TestShopGmail_Sends は、差出人のアカウントとアプリパスワードで認証し、1通を読める形で渡すことを確かめます（TC-280）。
// アプリパスワードは、画面に出るとおりの空白つきでも使えます。
// 不変条件: SHOP-INV-45、SHOP-INV-46
func TestShopGmail_Sends(t *testing.T) {
	for _, password := range []string{gmailPassword, "cana rypa sswd 0123\n", "cana\u00a0rypa\u00a0sswd\u00a00123"} {
		e, g := newGmailShop(t, password)
		id := e.waiting("T-GMAIL")
		e.runOnce()
		e.wantStatus(id, "acceptance", "sent", 1)
		logins, commands, mails := g.logged()
		if len(logins) != 1 || logins[0] != gmailLogin {
			t.Errorf("logins = %q", logins)
		}
		joined := strings.Join(commands, "\n")
		mustContain(t, joined, "MAIL FROM:<"+gmailFrom+">", "RCPT TO:<"+mailTo+">")
		if len(mails) != 1 || strings.Count(joined, "RCPT") != 1 || e.mail.count() != 0 {
			t.Fatalf("%d mails, commands:\n%s", len(mails), joined)
		}
		header, subject, text := readMail(t, mails[0])
		if subject != "【見本のサイト】ご注文を承りました（ご注文番号 T-GMAIL）" {
			t.Errorf("subject = %q", subject)
		}
		for name, want := range map[string]string{"From": "<" + gmailFrom + ">", "To": "<" + mailTo + ">", "Content-Type": "text/plain; charset=utf-8", "Mime-Version": "1.0"} {
			if got := header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		if at, err := header.Date(); err != nil || at.Unix() != e.now.Unix() {
			t.Errorf("Date = %v (%v)", at, err)
		}
		if id := header.Get("Message-Id"); !strings.HasSuffix(id, "@gmail.test>") {
			t.Errorf("Message-ID = %q", id)
		}
		mustContain(t, text, "ご注文番号: T-GMAIL\r\n", "販売業者: 見本の工房\r\n")
		for _, line := range strings.Split(mails[0], "\r\n") {
			// 件名の1行目だけ、見出しの名前と符号化した1語（75文字まで）で少し長い
			if len(line) > 84 || strings.Contains(line, "\n") {
				t.Errorf("a line is too long or has a bare line feed: %q", line)
			}
		}
		mustNotContain(t, e.run.logs.String(), gmailPassword, gmailFrom, mailTo)
	}
}

// TestShopGmail_Failures は、Gmail の応答の番号ごとの、送り直し・失敗・その回をやめるかを確かめます（TC-281）。
// どの場合も、相手の応答の文、宛先、アプリパスワードを記録に出しません。
// 不変条件: SHOP-INV-44、SHOP-INV-45、SHOP-INV-90
func TestShopGmail_Failures(t *testing.T) {
	const long = 6 * time.Hour
	for _, c := range []struct {
		name, command, reply string
		kind                 string
		wait                 time.Duration // 送り直すまでの時間。0 なら、1回で失敗
		stops                bool          // 残りの行を次の回に回す
		blocked              bool          // 鍵か設定の誤りとして知らせる
	}{
		{name: "wrong password", command: "AUTH", reply: "535 5.7.8 Username and Password not accepted", kind: "temporary", wait: time.Minute, stops: true, blocked: true},
		{name: "needs an app password", command: "AUTH", reply: "534 5.7.9 Application-specific password required", kind: "temporary", wait: time.Minute, stops: true, blocked: true},
		{name: "too many sign-ins", command: "AUTH", reply: "454 4.7.0 Too many sign-in attempts", kind: "temporary", wait: time.Minute, stops: true},
		{name: "not signed in", command: "MAIL", reply: "530 5.7.0 Authentication required", kind: "temporary", wait: time.Minute, stops: true, blocked: true},
		{name: "daily limit at MAIL", command: "MAIL", reply: "550 5.4.5 Daily user sending limit exceeded", kind: "rate_limited", wait: long, stops: true},
		{name: "daily limit after the body", command: "BODY", reply: "550-5.4.5 Daily user sending limit exceeded.\r\n550 5.4.5 See help", kind: "rate_limited", wait: long, stops: true},
		{name: "busy greeting", command: "GREETING", reply: "421 4.7.0 Try again later", kind: "temporary", wait: time.Minute, stops: true},
		{name: "unusual rate", command: "BODY", reply: "421 4.7.28 unusual rate of email", kind: "temporary", wait: time.Minute, stops: true},
		{name: "cut off", command: "BODY", reply: "-", kind: "temporary", wait: time.Minute, stops: true},
		{name: "full mailbox for now", command: "RCPT", reply: "452 4.2.2 out of storage", kind: "temporary", wait: time.Minute},
		{name: "temporary refusal", command: "BODY", reply: "451 4.3.0 rejected", kind: "temporary", wait: time.Minute},
		{name: "no such address", command: "RCPT", reply: "550 5.1.1 " + mailTo + " does not exist", kind: "undelivered"},
		{name: "bad address", command: "RCPT", reply: "553 5.1.3 not a valid address", kind: "undelivered"},
		{name: "refused message", command: "BODY", reply: "550 5.7.1 unsolicited", kind: "permanent"},
		{name: "refused DATA", command: "DATA", reply: "554 5.7.0 no", kind: "permanent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, g := newGmailShop(t, gmailPassword)
			g.reply(c.command, c.reply)
			id, second := e.waiting("T-A"), e.waiting("T-B")
			e.runOnce()
			r := e.row(id, "acceptance")
			if r.failure != c.kind || r.attempts != 1 {
				t.Errorf("row = %+v, want kind %s", r, c.kind)
			}
			if c.wait == 0 && r.status != "failed" || c.wait > 0 && (r.status != "waiting" || r.nextAt != e.now.Add(c.wait).Unix()) {
				t.Errorf("status = %s, next in %ds, want a wait of %s", r.status, r.nextAt-e.now.Unix(), c.wait)
			}
			attempts := 1
			if c.stops {
				attempts = 0
			}
			if got := e.row(second, "acceptance").attempts; got != attempts {
				t.Errorf("the other mail was tried %d times, want %d", got, attempts)
			}
			if got := len(e.logLines("shop mail blocked")); (got == 1) != c.blocked {
				t.Errorf("blocked was logged %d times, want %v", got, c.blocked)
			}
			lines := e.logLines("shop mail failed")
			if len(lines) == 0 {
				t.Fatal("no L-10 line")
			}
			if c.reply != "-" {
				mustContain(t, lines[0], "status="+c.reply[:3])
			}
			mustNotContain(t, e.run.logs.String(), gmailPassword, gmailFrom, mailTo, "sign-in", "exceeded", "exist")

			// 直れば送る
			if c.wait > 0 {
				g.reply("", "")
				e.now = e.now.Add(c.wait)
				e.runOnce()
				e.wantStatus(id, "acceptance", "sent", 2)
			}
		})
	}
}

// TestShopGmail_DailyLimitOutlastsADay は、1日の上限が24時間続いても「失敗」にならず、戻った後に送ることを確かめます（TC-282）。
// 不変条件: SHOP-INV-44
func TestShopGmail_DailyLimitOutlastsADay(t *testing.T) {
	e, g := newGmailShop(t, gmailPassword)
	g.reply("MAIL", "550 5.4.5 Daily user sending limit exceeded")
	id := e.waiting("T-LIMIT")
	start := e.now
	for e.now.Before(start.Add(24 * time.Hour)) {
		e.runOnce()
		e.now = e.now.Add(30 * time.Minute)
	}
	if r := e.row(id, "acceptance"); r.status != "waiting" {
		t.Fatalf("after a day: %+v", r)
	}
	g.reply("", "")
	e.now = e.now.Add(6 * time.Hour)
	e.runOnce()
	if r := e.row(id, "acceptance"); r.status != "sent" {
		t.Errorf("after the limit was lifted: %+v", r)
	}
}

// TestShopGmail_AcceptedOnce は、受け付けられた後の切断を失敗にせず、時間切れは一時的な失敗にすることを確かめます（TC-283）。
// 不変条件: SHOP-INV-44
func TestShopGmail_AcceptedOnce(t *testing.T) {
	e, g := newGmailShop(t, gmailPassword)
	g.reply("QUIT", "-")
	id := e.waiting("T-QUIT")
	e.runOnce()
	e.wantStatus(id, "acceptance", "sent", 1)
	if _, _, mails := g.logged(); len(mails) != 1 {
		t.Errorf("%d mails, want 1", len(mails))
	}

	g.mu.Lock()
	g.stall = "AUTH"
	g.mu.Unlock()
	id = e.waiting("T-STALL")
	e.runOnce()
	if r := e.row(id, "acceptance"); r.status != "waiting" || r.failure != "temporary" {
		t.Errorf("timeout: %+v", r)
	}
}

// TestShopGmail_RefusesAnUntrustedServer は、証明書を確かめられない相手には、アプリパスワードを渡さないことを確かめます（TC-284）。
// 不変条件: SHOP-INV-46
func TestShopGmail_RefusesAnUntrustedServer(t *testing.T) {
	g := newFakeGmail(t)
	_, port, _ := net.SplitHostPort(g.ln.Addr().String())
	e := newMailShop(t, map[string]string{"MAIL_PROVIDER": "gmail", "SHOP_MAIL_FROM": gmailFrom, // localhost は、証明書に無い名前
		"SHOP_MAIL_API_BASE": "smtps://localhost:" + port, "MAIL_API_KEY_FILE": writeShopKey(t, t.TempDir(), "app-password", gmailPassword, 0o600)}, nil)
	id := e.waiting("T-CERT")
	e.runOnce()
	if r := e.row(id, "acceptance"); r.status != "waiting" || r.failure != "temporary" {
		t.Errorf("row = %+v", r)
	}
	if logins, commands, _ := g.logged(); len(logins)+len(commands) != 0 {
		t.Errorf("sent %q to a server with the wrong certificate", commands)
	}
}

// TestShopGmail_ValuesCannotAddLines は、差し込む値の改行で見出しや宛先が増えず、昔の携帯電話のアドレスを規格の形で渡すことを確かめます（TC-285）。
// 不変条件: SHOP-INV-45
func TestShopGmail_ValuesCannotAddLines(t *testing.T) {
	const evil = "手袋\r\nBcc: evil@example.test\r\n.\r\nMAIL FROM:<x@example.test>"
	e, g := newGmailShop(t, gmailPassword)
	e.stripe.set(func(f *fakeStripe) { f.customer = map[string]any{"email": "a..b.@example.test"} })
	id := e.waiting("T-EVIL")
	e.exec(`UPDATE shop_order_lines SET name = ? WHERE order_id = ?`, evil, id)
	e.exec(`UPDATE shop_orders SET method_name = ? WHERE id = ?`, evil, id)
	e.runOnce()
	_, commands, mails := g.logged()
	joined := strings.Join(commands, "\n")
	mustContain(t, joined, `RCPT TO:<"a..b."@example.test>`)
	if len(mails) != 1 || strings.Count(joined, "RCPT") != 1 || strings.Count(joined, "MAIL") != 1 {
		t.Fatalf("%d mails, commands:\n%s", len(mails), joined)
	}
	header, subject, text := readMail(t, mails[0])
	if header.Get("Bcc") != "" || strings.ContainsAny(subject, "\r\n") || header.Get("To") != `<"a..b."@example.test>` {
		t.Errorf("header = %v", header)
	}
	mustContain(t, text, "・手袋")
	mustNotContain(t, text, "\nBcc:")
}

// TestShopGmail_SettingsRefuseToStart は、アプリパスワードでない値や、暗号の無い接続先では起動しないことを確かめます（TC-286）。
// 不変条件: SHOP-INV-46
func TestShopGmail_SettingsRefuseToStart(t *testing.T) {
	dir := t.TempDir()
	good := writeShopKey(t, dir, "good", gmailPassword, 0o600)
	start := func(over map[string]string) (string, error) {
		env := map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "MAIL_PROVIDER": "gmail", "SHOP_MAIL_FROM": gmailFrom, "MAIL_API_KEY_FILE": good, "SHOP_MAIL_API_BASE": "", "MAIL_CLOUDFLARE_ACCOUNT_ID": ""}
		for k, v := range over {
			env[k] = v
		}
		_, logs, err := startShop(t, shopStart{env: env})
		return logs, err
	}
	if _, err := start(nil); err != nil {
		t.Errorf("good settings: %v", err)
	}
	for _, c := range []struct{ setting, value string }{
		{"MAIL_API_KEY_FILE", ""},
		{"MAIL_API_KEY_FILE", writeShopKey(t, dir, "readable", gmailPassword, 0o644)},
		{"MAIL_API_KEY_FILE", writeShopKey(t, dir, "account-password", "canary-Passw0rd!", 0o600)},
		{"MAIL_API_KEY_FILE", writeShopKey(t, dir, "long", gmailPassword+"4", 0o600)},
		{"MAIL_API_KEY_FILE", writeShopKey(t, dir, "two-lines", "canarypa\nsswd0123", 0o600)},
		{"SHOP_MAIL_API_BASE", "https://mail.invalid"}, {"SHOP_MAIL_API_BASE", "smtp://mail.invalid:587"}, {"SHOP_MAIL_API_BASE", "smtps://mail.invalid"},
		{"SHOP_MAIL_API_BASE", "smtps://user:canary@mail.invalid:465"}, {"SHOP_MAIL_API_BASE", "smtps://mail.invalid:465/x"},
		{"SHOP_MAIL_FROM", ""},
	} {
		logs, err := start(map[string]string{c.setting: c.value})
		if err == nil || !strings.Contains(err.Error(), "config_invalid: "+c.setting+" ") {
			t.Errorf("%s=%q: err = %v", c.setting, c.value, err)
			continue
		}
		mustNotContain(t, err.Error()+logs, "canary", dir)
	}
	// Gmail の接続先の形は、ほかの送信サービスでは使えない
	_, _, err := startShop(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_MAIL_API_BASE": "smtps://mail.invalid:465"}})
	if err == nil || !strings.Contains(err.Error(), "config_invalid: SHOP_MAIL_API_BASE ") {
		t.Errorf("smtps with cloudflare: %v", err)
	}
}
