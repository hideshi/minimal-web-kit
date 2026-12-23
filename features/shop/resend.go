package shop

import (
	"log/slog"
	"net/http"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
)

// 出荷の知らせの送り直しの確認（SCR-10）と、送り直し。

// handleResendPage は、送り直しの確認の画面です。宛先は開くたびに Stripe から読み、この応答にだけ出します。読めなければ、文面も操作も出しません。
// 不変条件: SHOP-INV-29、SHOP-INV-57
func (f *Feature) handleResendPage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	mails, err := f.store.OrderMails(r.Context(), o.ID)
	if !f.result(w, r, err) {
		return
	}
	if !f.canResend(o, mails[mailShipment]) {
		f.refuseResend(w, r, o, mails[mailShipment])
		return
	}
	data := s.PageData("出荷の知らせの送り直しの確認", ordersRoot)
	data["Number"], data["Back"] = o.Number, orderPath(o.ID)
	to, err := f.stripe.readMailAddress(r.Context(), o.SessionID)
	if err != nil {
		f.logger.Warn("shop stripe read failed", append([]any{web.RequestIDAttr(w), slog.String("order", o.Number), slog.String("stage", stageResend)}, failureAttrs(err)...)...)
		data["Error"] = "お客さまのメールアドレスを Stripe から読めませんでした。時間をおいて、この画面を開き直してください。"
		f.renderAdmin(w, http.StatusOK, "admin_order_resend.html", data)
		return
	}
	data["To"] = to
	subject, text := shipmentMessage(o, f.mailSender())
	data["Subject"], data["Lines"] = subject, strings.Split(strings.TrimSpace(text), "\n")
	data["Confirm"] = &form.Confirm{Action: orderPath(o.ID) + "/resend", Back: orderPath(o.ID), CSRFToken: s.CSRFToken(), Submit: "送り直す", BackText: "送らずに戻る", Primary: true}
	f.renderAdmin(w, http.StatusOK, "admin_order_resend.html", data)
}

// handleResend は、出荷の知らせをもう1通、待ちにします（TR-16）。待ちの間と、条件に合わない注文では、何も変えません。
// 不変条件: SHOP-INV-57
func (f *Feature) handleResend(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	var queued bool
	var err error
	if f.sendsShipment(o) {
		queued, err = f.store.ResendShipment(r.Context(), o.ID, f.now())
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
