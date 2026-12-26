package shop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"regexp"
	"strings"
	"time"
)

// Gmail の送信サーバー（SMTP）への送信。標準の net/smtp で、最初から TLS でつなぎ、アプリパスワードで認証します（PS-50〜PS-53）。
// 相手の応答の文は、番号だけを見て、記録にもエラーの文にも出しません。

const (
	// gmailServer は、Gmail の送信サーバーです。465 は、最初から TLS でつなぐ口です（PS-50）。
	gmailServer = "smtp.gmail.com:465"
	// gmailTimeout は、1通の送信（接続から受け付けの応答まで）の時間切れです。1通に何度もやり取りするので、
	// 送信の API より長くします。受け付けの応答を待ちきれないと、送り直しで2通になりうるためでもあります。
	gmailTimeout = 30 * time.Second
	// gmailLimitWait は、1日の送信数の上限に達したときにあける時間です。上限は1〜24時間で戻るので（PS-52）、
	// 残りの5回の送り直しが24時間より後まで続くようにします。
	gmailLimitWait = 6 * time.Hour
)

// appPassword は、アプリパスワードの形（16文字。PS-51）です。アカウントのふだんのパスワードを書いた間違いも、ここで見つけます。
var appPassword = regexp.MustCompile(`^[0-9A-Za-z]{16}$`)

// gmailMailer は、Gmail の送信サーバーの呼び手です。差出人のアドレスのアカウントで認証します。
type gmailMailer struct {
	addr     string
	password string
	timeout  time.Duration
	now      func() time.Time
}

func newGmailMailer(s mailSettings, timeout time.Duration, now func() time.Time) *gmailMailer {
	addr := s.apiBase
	if addr == "" {
		addr = gmailServer
	}
	return &gmailMailer{addr: addr, password: s.key, timeout: timeout, now: now}
}

// send は、1通を Gmail に渡します。受け付けられなければ mailError を返します。
func (g *gmailMailer) send(ctx context.Context, msg mailMessage) *mailError {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	host, _, err := net.SplitHostPort(g.addr)
	if err != nil {
		return &mailError{Kind: kindInternal}
	}
	dialer := tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	conn, err := dialer.DialContext(ctx, "tcp", g.addr)
	if err != nil {
		return &mailError{Kind: transportKind(err)}
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return &mailError{Kind: transportKind(err)}
		}
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return smtpFailure(err, false)
	}
	if err := client.Auth(smtp.PlainAuth("", msg.From, g.password, host)); err != nil {
		return smtpFailure(err, true)
	}
	if err := client.Mail(msg.From); err != nil {
		return smtpFailure(err, false)
	}
	if err := client.Rcpt(quotedAddress(msg.To)); err != nil {
		return smtpFailure(err, false)
	}
	w, err := client.Data()
	if err != nil {
		return smtpFailure(err, false)
	}
	if _, err := w.Write(mimeMessage(msg, g.now())); err != nil {
		return smtpFailure(err, false)
	}
	if err := w.Close(); err != nil {
		return smtpFailure(err, false)
	}
	// 受け付けられた後の失敗は、送れなかったことにしない（送り直すと2通になる）
	_ = client.Quit()
	return nil
}

// smtpFailure は、送信サーバーとのやり取りの失敗を mailError にします（PS-53）。auth は、認証の段の失敗かです。
//   - 認証の段の5xxと 530・534・535: アプリパスワードかアカウントの設定の誤り。直すまでどの行も送れない
//   - 5.4.5: 1日の送信数の上限。長くあけて送り直す
//   - 421 と認証の段の4xx: 接続やサインインが多すぎるか、相手の一時的な不調。この回をやめて送り直す
//   - ほかの4xx: 一時的。宛先だけの理由もあるので、残りの行は続ける
//   - 宛先が無い・使われていない・受信箱がいっぱい: 届かなかった
//   - ほかの5xx: 恒久的
//
// 不変条件: SHOP-INV-44、SHOP-INV-45
func smtpFailure(err error, auth bool) *mailError {
	var reply *textproto.Error
	if !errors.As(err, &reply) {
		return &mailError{Kind: transportKind(err)}
	}
	e := &mailError{Kind: kindRejected, Status: reply.Code}
	detail, _, _ := strings.Cut(reply.Msg, " ")
	switch {
	case detail == "5.4.5":
		e.Kind, e.Wait = kindRateLimited, gmailLimitWait
	case reply.Code == 530 || reply.Code == 534 || reply.Code == 535 || auth && reply.Code >= 500:
		e.Kind = kindAuth
	case reply.Code == 421 || auth && reply.Code >= 400:
		e.Kind = kindRateLimited
	case reply.Code >= 400 && reply.Code < 500:
		e.Kind = kindServer
	case detail == "5.1.1" || detail == "5.1.2" || detail == "5.1.3" || detail == "5.2.1" || detail == "5.2.2":
		e.Kind = mailUndelivered
	}
	return e
}

// mimeMessage は、見出しと本文の全体です。件名と本文は符号化するので、値の中の改行で見出しや行は増えません。
// 宛先と差出人は、mailAddress が空白・改行・区切りの文字を断っています。
func mimeMessage(m mailMessage, now time.Time) []byte {
	var b bytes.Buffer
	_, domain, _ := strings.Cut(m.From, "@")
	for _, h := range [][2]string{
		{"From", "<" + m.From + ">"},
		{"To", "<" + quotedAddress(m.To) + ">"},
		// 長い件名は、符号化した語ごとに折り返す
		{"Subject", strings.ReplaceAll(mime.BEncoding.Encode("utf-8", m.Subject), "?= =?", "?=\r\n =?")},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "base64"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	text := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(m.Text, "\n", "\r\n")))
	for len(text) > 76 {
		b.WriteString(text[:76] + "\r\n")
		text = text[76:]
	}
	b.WriteString(text + "\r\n")
	return b.Bytes()
}

// quotedAddress は、@ の前の点が端にあるか続く昔の携帯電話のアドレスを、メールの規格の書き方（引用符つき）にします。ほかはそのままです。
func quotedAddress(address string) string {
	local, domain, _ := strings.Cut(address, "@")
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return `"` + local + `"@` + domain
	}
	return address
}
