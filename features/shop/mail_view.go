package shop

import "fmt"

// 注文の詳細（SCR-8）に出す、メールの送信の状態と、失敗したときの注意書き。

// mailView は、注文の詳細に出す1つの送信です。Failed と Advice は、失敗したときの注意書きです。
type mailView struct{ Kind, Label, Status, Failed, Advice string }

// mailWarning は、送れなかったときの注意書きの、太字の文と、続きの案内です。
type mailWarning struct{ Failed, Advice string }

const (
	acceptanceRecord = "送ったら「自分で知らせたことを記録する」を押してください。"
	shipmentRecord   = "ご自分で知らせたら「自分で知らせたことを記録する」を押してください。"
)

// acceptanceWarning は、承諾等の通知を送れなかったときの注意書きです。届かなかったときと、送れたか分からないときで分けます（Q-72）。
func acceptanceWarning(failure string) mailWarning {
	switch failure {
	case mailUndelivered:
		return mailWarning{"ご注文受付のお知らせが、お客さまに届きませんでした。",
			"メールアドレスが違うか、受信できない状態のおそれがあります。電話で正しいメールアドレスを確かめて送るか、書面で知らせてください。" + acceptanceRecord}
	case mailAbandoned:
		return mailWarning{"ご注文受付のお知らせを送れたかどうかを、確かめられませんでした。", "届いていないかもしれないので、ご自分のメールで送ってください。" + acceptanceRecord}
	}
	return mailWarning{"ご注文受付のお知らせを送れませんでした。", "お客さまへ、ご自分のメールで送ってください。" + acceptanceRecord}
}

// shipmentWarning は、出荷の知らせを送れなかったときの注意書きです。送り直せない注文では、送り直しを勧めません。
func shipmentWarning(failure string, resend bool) mailWarning {
	how := "ご自分のメールで知らせてください。"
	if resend {
		how = "送り直すか、" + how
	}
	switch failure {
	case mailUndelivered:
		return mailWarning{"発送のお知らせが、お客さまに届きませんでした。",
			"メールアドレスが違うか、受信できない状態のおそれがあり、送り直しても同じ宛先に送ります。電話などで、運送会社と送り状番号を知らせてください。" + shipmentRecord}
	case mailAbandoned:
		return mailWarning{"発送のお知らせを送れたかどうかを、確かめられませんでした。", "届いていないかもしれないので、" + how + shipmentRecord}
	}
	return mailWarning{"発送のお知らせを送れませんでした。", how + shipmentRecord}
}

// sendsShipment は、発送済みにしたら出荷の知らせを送る注文かです（設定が「送る」、同意あり、住所が要る）。
// 不変条件: SHOP-INV-41
func (f *Feature) sendsShipment(o orderDetail) bool {
	return f.cfg.ShipmentMail && o.Consent && o.NeedsAddress
}

// canResend は、出荷の知らせを送り直せるかです。待ちの間と、まだ作っていないとき、取り消したときは送り直せません。守りは ResendShipment です。
// 不変条件: SHOP-INV-57
func (f *Feature) canResend(o orderDetail, m mailState) bool {
	return f.sendsShipment(o) && o.Status == statusShipped && (m.Status == "sent" || m.Status == "failed" || m.Status == "manual")
}

// resendLead は、送り直しの操作の上の文です。届かなかった相手には送り直しても届かないので、いつ送り直すとよいかを状態で分けます（Q-79）。
func resendLead(m mailState) string {
	switch {
	case m.Status != "failed":
		return "送り状番号を直したときは、発送のお知らせをもう一度送れます。"
	case m.Failure == mailUndelivered:
		return "お客さまがメールを受け取れるようになったときは、発送のお知らせをもう一度送れます。"
	}
	return "発送のお知らせをもう一度送れます。"
}

// mailStatusLabel は、行のある送信の状態の表示です。cancelled は、取り消したときの表示です。
func mailStatusLabel(m mailState, cancelled string) string {
	switch m.Status {
	case "waiting":
		if m.Attempts > 0 && !m.Sending {
			return fmt.Sprintf("送り直しを待っています（%d回失敗）", m.Attempts)
		}
		return "送信中"
	case "sent":
		return "送信済み"
	case "failed":
		return "失敗"
	case "manual":
		return "手で知らせた"
	}
	if m.Failure == mailRestricted {
		return "送っていません（テスト用の設定で、送る宛先を限っているため）"
	}
	return cancelled
}

// noShipmentLabel は、出荷の知らせの行が無い注文の、送っていないことの表示です（AC-57）。
func (f *Feature) noShipmentLabel(o orderDetail) string {
	switch {
	case !o.NeedsAddress:
		return "送らない（理由: 手渡し）"
	case !f.cfg.ShipmentMail:
		return "送らない（理由: 設定）"
	case !o.Consent:
		return "送らない（理由: 同意なし）"
	case o.Status == statusShipped: // 設定が「送らない」の間に発送済みにした
		return "送っていません"
	case o.Status == statusCancelled:
		return "送らない（理由: キャンセル）"
	}
	return "発送済みにしたときに送ります"
}

// mailViews は、承諾等の通知（行のある注文だけ）と、出荷の知らせを並べます。注意書きは、知らせるべき注文にだけ付けます。承諾等の通知は
// キャンセルでない注文（Q-75）、出荷の知らせは発送済みの注文です。
func (f *Feature) mailViews(o orderDetail, mails map[string]mailState) []mailView {
	var out []mailView
	if m, ok := mails[mailAcceptance]; ok {
		v := mailView{Kind: mailAcceptance, Label: "ご注文受付のお知らせ", Status: mailStatusLabel(m, "取り消し（注文をキャンセルしたため）")}
		if m.Status == "failed" && o.Status != statusCancelled {
			w := acceptanceWarning(m.Failure)
			v.Failed, v.Advice = w.Failed, w.Advice
		}
		out = append(out, v)
	}
	v := mailView{Kind: mailShipment, Label: "発送のお知らせ", Status: f.noShipmentLabel(o)}
	if m, ok := mails[mailShipment]; ok {
		v.Status = mailStatusLabel(m, "取り消し（発送済みから戻したため）")
		if m.Status == "failed" && o.Status == statusShipped {
			w := shipmentWarning(m.Failure, f.canResend(o, m))
			v.Failed, v.Advice = w.Failed, w.Advice
		}
	}
	return append(out, v)
}
