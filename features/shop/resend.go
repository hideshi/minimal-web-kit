package shop

import (
	"errors"
	"log/slog"
	"net/http"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
)

// 出荷の知らせの送り直しの確認（SCR-10）と、送り直し。

const resendChangedMessage = "この画面を開いた後に、運送会社か送り状番号が変わりました。今の中身を確かめて、もう一度「送り直す」を押してください。"

// handleResendPage は、送り直しの確認の画面です。宛先は開くたびに Stripe から読み、この応答にだけ出します。読めなければ、文面も操作も出しません。
// 不変条件: SHOP-INV-29、SHOP-INV-57
func (f *Feature) handleResendPage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	if o, ok := f.orderFrom(w, r); ok {
		f.resendPage(w, r, s, o, "", http.StatusOK)
	}
}

// resendPage は、送り直しの確認の画面を、今の注文の中身で出します。failure は、押した「送り直す」を受けなかった理由です。フォームに、見せた
// 運送会社と送り状番号を添え、押すまでの間に変わっていないかを確かめられるようにします。
func (f *Feature) resendPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, o orderDetail, failure string, status int) {
	mails, err := f.store.OrderMails(r.Context(), o.ID)
	if !f.result(w, r, err) {
		return
	}
	if !f.canResend(o, mails[mailShipment]) {
		f.refuseResend(w, r, o, mails[mailShipment])
		return
	}
	data := s.PageData("発送のお知らせの送り直しの確認", ordersRoot)
	data["Number"], data["Back"], data["Error"] = o.Number, orderPath(o.ID), failure
	to, err := f.stripe.readMailAddress(r.Context(), o.SessionID)
	if err != nil {
		f.logger.Warn("shop stripe read failed", append([]any{web.RequestIDAttr(w), slog.String("order", o.Number), slog.String("stage", stageResend)}, failureAttrs(err)...)...)
		data["Error"] = "お客さまのメールアドレスを Stripe から読めませんでした。時間をおいて、この画面を開き直してください。"
		f.renderAdmin(w, status, "admin_order_resend.html", data)
		return
	}
	data["To"] = to
	subject, text := shipmentMessage(o, f.mailSender())
	data["Subject"], data["Paragraphs"] = subject, form.Paragraphs(text)
	shown := []form.Hidden{{Name: "carrier", Value: o.Carrier}}
	for _, n := range o.Parcels {
		shown = append(shown, form.Hidden{Name: "number", Value: n})
	}
	data["Confirm"] = &form.Confirm{Action: orderPath(o.ID) + "/resend", Back: orderPath(o.ID), CSRFToken: s.CSRFToken(), Submit: "送り直す", BackText: "送らずに戻る", Primary: true, Hidden: shown}
	f.renderAdmin(w, status, "admin_order_resend.html", data)
}

// handleResend は、出荷の知らせをもう1通、待ちにします（TR-16）。待ちの間と、条件に合わない注文では、何も変えません。
// 確認の画面に出した運送会社か送り状番号が今と違えば、送らずに今の中身で画面を出し直します（Q-79）。
// 不変条件: SHOP-INV-57
func (f *Feature) handleResend(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	var queued bool
	var err error
	if f.sendsShipment(o) {
		queued, err = f.store.ResendShipment(r.Context(), o.ID, r.PostForm.Get("carrier"), r.PostForm["number"], f.now())
	}
	if errors.Is(err, errShipmentChanged) {
		if o, ok := f.orderFrom(w, r); ok {
			f.resendPage(w, r, s, o, resendChangedMessage, http.StatusBadRequest)
		}
		return
	}
	if !f.result(w, r, err) {
		return
	}
	if queued {
		f.logMail(s, "shop mail resend requested", o.Number, mailShipment)
		notice.Redirect(w, r, orderPath(o.ID), "resend")
		return
	}
	mails, err := f.store.OrderMails(r.Context(), o.ID)
	if f.result(w, r, err) {
		f.refuseResend(w, r, o, mails[mailShipment])
	}
}

// refuseResend は、送り直せない注文を詳細へ戻します（DD-5 の resend_not_allowed）。待ちなら、送信中なことを知らせます。
func (f *Feature) refuseResend(w http.ResponseWriter, r *http.Request, o orderDetail, m mailState) {
	if m.Status == "waiting" {
		notice.Redirect(w, r, orderPath(o.ID), "sending")
		return
	}
	http.Redirect(w, r, orderPath(o.ID), http.StatusSeeOther)
}
