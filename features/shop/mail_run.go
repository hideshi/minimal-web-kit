package shop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/notice"
)

// 注文に関するメールを裏で送る処理（design.md の DD-7 の J-1）と、運営者の「自分で知らせた」。

// mailInterval は、待ちの行を拾う間隔です。
const mailInterval = time.Minute

// mailRetryWaits は、失敗した回の後にあける時間です。使い切ったら失敗にします（SHOP-INV-44）。
var mailRetryWaits = [mailMaxAttempts - 1]time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

// Run は、待ちのメールを1分ごとに送ります（features.BackgroundFeature）。起動の直後にも1回送り、ctx が取り消されたら戻ります。
// 起動の時は、設定を直して起動し直したことがあるので、送り直しを待っている行も次の時刻を待たずに試します（Q-73）。
// メールを送らない設定なら、待ちの行を失敗にするだけです（Q-76）。
func (f *Feature) Run(ctx context.Context) {
	if err := f.store.HurryMails(ctx, f.now()); err != nil && ctx.Err() == nil {
		f.logger.Error("shop mail run failed", failureAttrs(err)...)
	}
	ticker := time.NewTicker(mailInterval)
	defer ticker.Stop()
	for {
		if err := f.RunMailOnce(ctx); err != nil && ctx.Err() == nil {
			f.logger.Error("shop mail run failed", failureAttrs(err)...)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunMailOnce は、メールを送らない設定なら、待ちの行を失敗にします。送る設定なら、送ってはいけなくなった行を取り消し、回数を使い切った行を失敗にし、今送ってよい行を1通ずつ送ります。
// 返すのは DB の失敗だけです。送れなかったことは行に残し、次の回に送り直します。
// 送信サービスに冪等キーが無いので、少なくとも1回の保証です。受け付けの応答が届かないと、2通になることがあります（Q-35）。
func (f *Feature) RunMailOnce(ctx context.Context) error {
	cancelled, err := f.store.CancelMails(ctx, f.now())
	if err != nil {
		return err
	}
	for _, m := range cancelled {
		f.logger.Info("shop mail cancelled", slog.String("order", m.Number), slog.String("mail", m.Kind))
	}
	if f.mailer == nil { // 送信待ちのまま残すと、送れていないことに気づけない
		interrupted, off, err := f.store.StopMails(ctx, f.now())
		for _, m := range interrupted {
			f.logMailFailed(m, mailAbandoned, 0, true)
		}
		for _, m := range off {
			f.logMailFailed(m, mailOff, 0, true)
		}
		return err
	}
	abandoned, err := f.store.AbandonMails(ctx, f.now())
	if err != nil {
		return err
	}
	for _, m := range abandoned {
		f.logMailFailed(m, mailAbandoned, 0, true)
	}
	due, err := f.store.DueMails(ctx, f.now())
	if err != nil {
		return err
	}
	for _, id := range due {
		if ctx.Err() != nil {
			return nil
		}
		m, found, err := f.store.ClaimMail(ctx, id, f.now())
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		stop, err := f.sendMail(ctx, m)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
	return nil
}

// mailFailure は、1通を送れなかったことです。Kind は L-10 の種類の語、Shared は残りの行でも同じになる失敗かです。
type mailFailure struct {
	Kind   string
	Status int
	Wait   time.Duration
	Shared bool
}

// sendMail は、権利を取った1通を送り、結果を残します。stop は、残りの行でも同じになる失敗で、この回をやめることです。
// 不変条件: SHOP-INV-44
func (f *Feature) sendMail(ctx context.Context, m mailJob) (stop bool, err error) {
	o, err := f.store.Order(ctx, m.OrderID)
	if err != nil {
		return false, err
	}
	failure := f.deliverMail(ctx, o)
	// 止める合図が来ていても、送った結果は残す（残さないと、権利が切れた後に2通目を送る）
	saving := context.WithoutCancel(ctx)
	now := f.now()
	if failure == nil {
		if err := f.store.FinishMail(saving, m, "sent", "", now, now); err != nil {
			return false, err
		}
		f.logger.Info("shop mail sent", slog.String("order", m.Number), slog.String("mail", m.Kind), slog.Int("attempt", m.Attempt))
		return false, nil
	}
	status, next := "failed", now
	if (failure.Kind == mailTemporary || failure.Kind == mailRateLimited || failure.Kind == mailUnreadable) && m.Attempt < mailMaxAttempts {
		status, next = "waiting", now+int64(max(mailRetryWaits[m.Attempt-1], failure.Wait)/time.Second)
	}
	if err := f.store.FinishMail(saving, m, status, failure.Kind, next, now); err != nil {
		return false, err
	}
	f.logMailFailed(m, failure.Kind, failure.Status, status == "failed")
	return failure.Shared, nil
}

// deliverMail は、宛先を Stripe から読み、文面を作って送信サービスに渡します。宛先はこの中だけに置き、残しません。
// 不変条件: SHOP-INV-45
func (f *Feature) deliverMail(ctx context.Context, o orderDetail) *mailFailure {
	to, err := f.stripe.readMailAddress(ctx, o.SessionID)
	if err != nil {
		f.logger.Warn("shop stripe read failed", append([]any{slog.String("order", o.Number), slog.String("stage", stageMail)}, failureAttrs(err)...)...)
		failure := &mailFailure{Kind: mailUnreadable}
		var e *stripeError
		if errors.As(err, &e) {
			failure.Status, failure.Shared = e.Status, sharedFailure(e.Kind)
		}
		return failure
	}
	subject, text := acceptanceMessage(o, f.mailSender())
	// 渡し始めたら、止める合図では切らない（受け付けられたか分からなくなり、2通目になりうる）。時間切れは送信の側にある
	if e := f.mailer.send(context.WithoutCancel(ctx), mailMessage{To: to, From: f.cfg.MailFrom, Subject: subject, Text: text}); e != nil {
		kind := mailPermanent
		switch {
		case e.Wait > 0:
			kind = mailRateLimited
		case e.temporary():
			kind = mailTemporary
		case e.Kind == mailUndelivered:
			kind = mailUndelivered
		}
		return &mailFailure{Kind: kind, Status: e.Status, Wait: e.Wait, Shared: e.shared()}
	}
	return nil
}

// mailSender は、文面に差し込むサイトと販売業者の値です。
func (f *Feature) mailSender() mailSender {
	return mailSender{SiteName: web.SiteName(), TermsURL: f.cfg.SiteURL + f.cfg.LegalPagePath, StockLead: f.cfg.StockLeadTime,
		SellerName: f.cfg.SellerName, SellerAddress: f.cfg.SellerAddress, SellerPhone: f.cfg.SellerPhone}
}

// logMailFailed は、送れなかったことを記録します（L-10）。final は、もう送り直さないことです。
func (f *Feature) logMailFailed(m mailJob, kind string, status int, final bool) {
	attrs := []any{slog.String("order", m.Number), slog.String("mail", m.Kind), slog.Int("attempt", m.Attempt), slog.String("kind", kind)}
	if status != 0 {
		attrs = append(attrs, slog.Int("status", status))
	}
	f.logger.Warn("shop mail failed", append(attrs, slog.Bool("final", final))...)
}

// handleMarkManual は、送信に失敗したメールを、運営者が自分で知らせたと記録します（TR-19）。失敗でない送信は変えません。
// 不変条件: SHOP-INV-62
func (f *Feature) handleMarkManual(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	kind := r.PostForm.Get("mail")
	if kind != mailAcceptance && kind != mailShipment {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	marked, err := f.store.MarkMailManual(r.Context(), o.ID, kind, f.now())
	if !f.result(w, r, err) {
		return
	}
	if marked {
		f.logger.Info("shop mail marked manual", slog.String("order", o.Number), slog.String("mail", kind), slog.Int64("account", s.AccountID()))
	} else {
		mails, err := f.store.OrderMails(r.Context(), o.ID)
		if !f.result(w, r, err) {
			return
		}
		if mails[kind].Status != "manual" {
			// 記録していないので「記録しました」と言わず、今の状態を見せる
			http.Redirect(w, r, orderPath(o.ID), http.StatusSeeOther)
			return
		}
	}
	notice.Redirect(w, r, orderPath(o.ID), "manual")
}

// mailView は、注文の詳細に出す1つの送信です。Failed と Advice は、失敗したときの注意書きです。
type mailView struct{ Kind, Label, Status, Failed, Advice string }

// acceptanceWarnings は、承諾等の通知の失敗のうち、理由で分ける注意書き（太字の文と、続きの案内）です。ほかの理由は mailViews の文を使います。
var acceptanceWarnings = map[string][2]string{
	mailUndelivered: {"ご注文受付のお知らせ（承諾等の通知）が、お客さまに届きませんでした。",
		"メールアドレスが違うか、受信できない状態のおそれがあります。電話で正しいメールアドレスを確かめて送るか、書面で知らせてください。送ったら「自分で知らせたことを記録する」を押してください。"},
	mailAbandoned: {"ご注文受付のお知らせ（承諾等の通知）を送れたかどうかを、確かめられませんでした。",
		"届いていないかもしれないので、ご自分のメールで送ってください。送ったら「自分で知らせたことを記録する」を押してください。"},
}

// mailViews は、行のある送信だけを、承諾等の通知・出荷の知らせの順に並べます。
// 承諾等の通知の注意書きは、届かなかったときと、送れたか分からないときで分けます（Q-72）。
func mailViews(mails map[string]mailState) []mailView {
	labels := map[string]string{"waiting": "送信中", "sent": "送信済み", "failed": "失敗", "manual": "手で知らせた"}
	var out []mailView
	for _, v := range []struct {
		mailView
		cancelled string
	}{
		{mailView{Kind: mailAcceptance, Label: "承諾等の通知", Failed: "ご注文受付のお知らせ（承諾等の通知）を送れませんでした。",
			Advice: "お客さまへ、ご自分のメールで送ってください。送ったら「自分で知らせたことを記録する」を押してください。"}, "取り消し（注文をキャンセルしたため）"},
		{mailView{Kind: mailShipment, Label: "出荷の知らせ", Failed: "発送のお知らせ（出荷の知らせ）を送れませんでした。",
			Advice: "送り直すか、ご自分のメールで知らせてください。ご自分で知らせたら「自分で知らせたことを記録する」を押してください。"}, "取り消し（発送済みから戻したため）"},
	} {
		m, ok := mails[v.Kind]
		if !ok {
			continue
		}
		if v.Status = labels[m.Status]; m.Status == "cancelled" {
			v.Status = v.cancelled
		}
		if m.Status == "waiting" && m.Attempts > 0 && !m.Sending {
			v.Status = fmt.Sprintf("送り直しを待っています（%d回失敗）", m.Attempts)
		}
		if text, ok := acceptanceWarnings[m.Failure]; ok && v.Kind == mailAcceptance {
			v.Failed, v.Advice = text[0], text[1]
		}
		if m.Status != "failed" {
			v.Failed = ""
		}
		out = append(out, v.mailView)
	}
	return out
}
