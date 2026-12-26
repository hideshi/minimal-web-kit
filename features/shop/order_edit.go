package shop

// 注文の管理画面のうち、編集（SCR-9）と、詳細の「要確認を外す」（SCR-8）。
// 出荷の知らせの送り直し（SCR-10）は resend.go。

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
)

// orderMessages は、注文の管理の完了の案内です（screens.md の画面の流れ）。
var orderMessages = notice.Messages{"saved": "保存しました。", "reviewed": "要確認を外しました。", "manual": "自分で知らせたことを記録しました。",
	"saved-mail": "保存しました。発送のお知らせの送信を受け付けました。", "saved-unsent": "保存しました。まだ送っていなかった発送のお知らせは取り消しました。",
	"resend": "発送のお知らせの送信を受け付けました。", "sending": "発送のお知らせは送信中です。"}

// mailSendingMessage は、出荷の知らせを送っている最中に、発送済みから戻す保存をしたときの、状態の欄の誤りです（DD-5 の mail_sending）。
const mailSendingMessage = "発送のお知らせを送っている最中のため、状態を変えられませんでした。数秒〜数分おいて、もう一度保存してください。"

// 注文の編集の欄の誤りの文（screens.md の SCR-9）。
const (
	carrierRequiredMessage = "運送会社を選んでください。"
	carrierNameMessage     = "運送会社の名前を入れてください。"
	carrierFormMessage     = "運送会社の名前は、1〜40文字で、改行を含めずに入れてください。"
	trackingMessage        = "送り状番号を入れてください。"
	trackingTwiceMessage   = "同じ送り状番号が2回入っています。"
	goodsRequiredMessage   = "商品が手元にあるかを選んでください。"
	trackingFormMessage    = "送り状番号は、1行に1つ、半角の英数字と「-」で40文字まで、50個まで入れてください。"
)

const (
	carrierOther      = "other" // 運送会社の選択の「その他」の値
	maxCarrierLetters = 40
)

// 「商品は手元にありますか」の答えです（SHOP-INV-84）。保存しません。空は、選んでいないことです。
const (
	goodsHere = "here" // ある（在庫数に戻す）
	goodsGone = "gone" // ない、または傷んでいて売れない（戻さない）
)

// orderChange は、注文の編集で保存する値です。Before は画面を開いたときの状態、Goods は「商品は手元にありますか」の答えです。
type orderChange struct {
	Before, Status, Carrier, Goods string
	Parcels                        []string
}

// orderForm は、注文の編集の画面の値です。
type orderForm struct {
	Status, Goods, Carrier, CarrierOther, Tracking string
	Errors                                         fieldErrors
}

func orderFormFrom(o orderDetail) orderForm {
	v := orderForm{Status: o.Status, Carrier: o.Carrier, Tracking: strings.Join(o.Parcels, "\n"), Errors: fieldErrors{}}
	if o.Carrier != "" && !slices.Contains(carriers, o.Carrier) {
		v.Carrier, v.CarrierOther = carrierOther, o.Carrier
	}
	return v
}

// staleStatus は、送られた状態を受けられなかったときの誤りです。今の状態を選んだ形に戻します。
func (v *orderForm) staleStatus(current string) {
	v.Status = current
	v.Errors = fieldErrors{"status": "ほかの方が先に状態を変えたか、今の状態からは選べない状態です。今の状態は「" + orderStatusLabel(current) + "」です。選び直して保存してください。"}
}

// parseOrder は、送られた値を、今の注文（o）に照らして検査します。手渡しの注文では、運送会社と送り状番号を読みません。
// 不変条件: SHOP-INV-32、SHOP-INV-33、SHOP-INV-34、SHOP-INV-66、SHOP-INV-68
func parseOrder(r *http.Request, o orderDetail) (orderForm, orderChange, bool) {
	v := orderForm{Status: r.PostForm.Get("status"), Carrier: r.PostForm.Get("carrier"), CarrierOther: r.PostForm.Get("carrier_other"), Tracking: r.PostForm.Get("tracking"), Errors: fieldErrors{}}
	if goods := r.PostForm.Get("goods"); goods == goodsHere || goods == goodsGone {
		v.Goods = goods
	}
	ch := orderChange{Before: r.PostForm.Get("before"), Status: v.Status, Goods: v.Goods}
	move := checkMove(o.Status, ch.Status, o.NeedsAddress)
	if ch.Before != o.Status || move == moveRefused {
		v.staleStatus(o.Status)
		return v, ch, false
	}
	if move == moveMismatch {
		right := statusHandedOver
		if o.NeedsAddress {
			right = statusShipped
		}
		v.Errors["status"] = "この受け取り方の注文は、「" + orderStatusLabel(ch.Status) + "」にできません。「" + orderStatusLabel(right) + "」を選んでください。"
	}
	if !o.NeedsAddress {
		return v, ch, len(v.Errors) == 0
	}
	switch {
	case v.Carrier == carrierOther:
		name, err := form.Line(v.CarrierOther, maxCarrierLetters, false)
		if err != nil {
			v.Errors["carrier_other"] = carrierFormMessage
		} else if name == "" {
			v.Errors["carrier_other"] = carrierNameMessage
		}
		ch.Carrier = name
	case v.Carrier == "" && ch.Status != statusShipped, slices.Contains(carriers, v.Carrier):
		ch.Carrier = v.Carrier
	default:
		v.Errors["carrier"] = carrierRequiredMessage
	}
	numbers, twice, ok := parseTracking(v.Tracking)
	switch {
	case !ok:
		v.Errors["tracking"] = trackingFormMessage
	case twice:
		v.Errors["tracking"] = trackingTwiceMessage
	case len(numbers) == 0 && ch.Status == statusShipped:
		v.Errors["tracking"] = trackingMessage
	}
	ch.Parcels = numbers
	return v, ch, len(v.Errors) == 0
}

// firstError は、画面の順で最初の、誤りのある欄の名前です（無ければ空）。狭い幅では欄が画面の下にあるので、開いたときにそこへ移します。
func (v orderForm) firstError() string {
	for _, name := range []string{"status", "goods", "carrier", "carrier_other", "tracking"} {
		if v.Errors[name] != "" {
			return name
		}
	}
	return ""
}

// Fields は、編集の画面の欄です。状態は、今の状態と、そこから移れる状態だけを出します（守りは parseOrder）。
func (v orderForm) Fields(o orderDetail) map[string]any {
	status := form.Choices{ID: "order-status", Name: "status", Legend: "状態", Required: true, Error: v.Errors["status"], Hint: "今の状態と、そこから移れる状態だけを出しています。",
		Options: []form.Option{{Value: o.Status, Label: orderStatusLabel(o.Status), Selected: v.Status == o.Status}}}
	for _, s := range orderStatuses {
		if s.Value != o.Status && checkMove(o.Status, s.Value, o.NeedsAddress) == moveAllowed {
			status.Options = append(status.Options, form.Option{Value: s.Value, Label: s.Label, Selected: v.Status == s.Value})
		}
	}
	if o.Status != statusCancelled && checkMove(o.Status, statusCancelled, o.NeedsAddress) == moveAllowed {
		status.Hint += "キャンセルにしても、返金はされません。返金は Stripe の管理画面で行ってください。"
	}
	first := v.firstError()
	status.Autofocus = first == "status"
	out := map[string]any{"Status": status}
	if o.stockTaken() {
		out["Goods"] = form.Choices{ID: "order-goods", Name: "goods", Legend: "商品は手元にありますか", Error: v.Errors["goods"], Autofocus: first == "goods",
			Hint: "キャンセルにするときだけ、選んでください。商品が2つ以上で、一部だけ手元にあるときは、「ある」を選んで保存した後に、在庫数を減らしてください。",
			Options: []form.Option{{Value: goodsHere, Label: "ある（在庫数に戻す）", Selected: v.Goods == goodsHere},
				{Value: goodsGone, Label: "ない、または傷んでいて売れない（在庫数に戻さない）", Selected: v.Goods == goodsGone}}}
	}
	if !o.NeedsAddress {
		return out
	}
	carrier := form.Choices{ID: "order-carrier", Name: "carrier", Legend: "運送会社", Error: v.Errors["carrier"], Autofocus: first == "carrier", Hint: "発送済みにするときは必須です。"}
	for _, name := range carriers {
		carrier.Options = append(carrier.Options, form.Option{Value: name, Label: name, Selected: v.Carrier == name})
	}
	carrier.Options = append(carrier.Options, form.Option{Value: carrierOther, Label: "その他", Selected: v.Carrier == carrierOther})
	out["Carrier"] = carrier
	out["CarrierOther"] = form.Field{ID: "order-carrier-other", Name: "carrier_other", Label: "その他の運送会社の名前", Value: v.CarrierOther, Error: v.Errors["carrier_other"], Autofocus: first == "carrier_other", MaxLength: maxCarrierLetters,
		Hint: "「その他」を選んだときだけ入れてください。ほかを選んだときは使いません。"}
	out["Tracking"] = form.Field{ID: "order-tracking", Name: "tracking", Label: "送り状番号", Value: v.Tracking, Error: v.Errors["tracking"], Autofocus: first == "tracking", Rows: 3,
		Hint: "発送済みにするときは必須です。1行に1つ。ハイフンは、あってもなくてもかまいません。荷物が複数のときは、行を分けて入れてください。別の注文とまとめて送るときは、同じ運送会社と送り状番号を入れてください。まとめられるのは、お届け先の氏名と住所が同じ注文だけです（送料の差額の返金は Stripe の管理画面で行います）。"}
	return out
}

// shipmentNotes は、保存すると出荷の知らせがどうなるかの注意です（SCR-9）。手渡しの注文では、メールを送らないことを書きます（Q-89）。ほかの、出荷の知らせを送らない注文では空です。
// 不変条件: SHOP-INV-41、SHOP-INV-64
func (f *Feature) shipmentNotes(o orderDetail, mail mailState) []string {
	switch {
	case !o.NeedsAddress && checkMove(o.Status, statusHandedOver, false) == moveAllowed && o.Status != statusHandedOver:
		return []string{"受け渡し済みにしても、お客さまにメールは送りません。"}
	case !f.sendsShipment(o) || o.Status == statusCancelled:
		return nil
	case o.Status == statusShipped:
		return []string{"送り状番号を直しても、発送のお知らせは自動では送り直しません。直した後、注文の詳細から送り直してください。",
			"発送済みから戻すと、まだ送っていない発送のお知らせは取り消します（送りません）。"}
	case mail.Status == "" || mail.Status == "cancelled":
		return []string{"発送済みにして保存すると、お客さまに発送のお知らせ（運送会社と送り状番号）をメールで送ります。"}
	}
	return []string{"この注文は前にも発送済みにしたので、もう一度発送済みにしても、発送のお知らせは自動では送りません。送るときは、保存した後、注文の詳細から送り直してください。"}
}

// stockTaken は、在庫数から減らした分のある注文かです（キャンセルにするとき、商品が手元にあるかを聞く）。
// 不変条件: SHOP-INV-84
func (o orderDetail) stockTaken() bool {
	return slices.ContainsFunc(o.Lines, func(l orderLine) bool { return l.StockTaken > 0 })
}

// stockNotes は、保存すると在庫数がどうなるかの注意です（SCR-9）。在庫を数える商品を含まない注文では空です。
// 不変条件: SHOP-INV-76、SHOP-INV-77、SHOP-INV-86
func stockNotes(o orderDetail) []string {
	switch {
	case !slices.ContainsFunc(o.Lines, func(l orderLine) bool { return l.Counted }):
		return nil
	case o.Status == statusCancelled:
		return []string{"支払い済みか製作中に戻すと、この注文の分がまた売約済みになります。"}
	case delivered(o.Status):
		done := "発送"
		if o.Status == statusHandedOver {
			done = "お渡し"
		}
		return []string{
			"支払い済みか製作中に戻すと、" + done + "のときに減らした分だけ、在庫数が自動で増えます。" + done + "の後に在庫数を自分で入れ直していたら、増えた後の数が実際の数と合っているか確かめてください。",
			"返品や荷物の紛失のときは、戻さずにキャンセルにしてください。",
		}
	}
	done := statusHandedOver
	if o.NeedsAddress {
		done = statusShipped
	}
	var out []string
	if slices.ContainsFunc(o.Lines, func(l orderLine) bool { return l.Counted && l.AfterOrder != whenOutStop }) {
		// 足さずに渡すと、ほかの注文のために残してある在庫から引かれる（Q-107）
		out = append(out, "ご注文後に用意した商品は、用意できた数を在庫数に足してから、注文を"+orderStatusLabel(done)+"にしてください。")
	}
	return append(out, orderStatusLabel(done)+"にすると、在庫数が減ります。キャンセルにすると、商品はまた売れるようになります。傷んでいて売れないときは、保存した後に在庫数を減らしてください。")
}

func (f *Feature) editPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, o orderDetail, v orderForm, status int) {
	mails, err := f.store.OrderMails(r.Context(), o.ID)
	if !f.result(w, r, err) {
		return
	}
	items := make([]string, 0, len(o.Lines))
	for _, l := range o.Lines {
		items = append(items, l.Name+" × "+strconv.Itoa(l.Quantity))
	}
	data := s.PageData("注文の編集", ordersRoot)
	data["Order"], data["Items"] = o, strings.Join(items, "、")
	data["StatusLabel"], data["Method"] = orderStatusLabel(o.Status), orderMethodLabel(o.MethodName, o.NeedsAddress, o.Pref)
	data["Fields"], data["Notes"] = v.Fields(o), append(f.shipmentNotes(o, mails[mailShipment]), stockNotes(o)...)
	f.renderAdmin(w, status, "admin_order_edit.html", data)
}

// orderFrom は、経路の識別子の注文を読みます。無いか決済待ちなら 404 を返し、ok が偽です。
func (f *Feature) orderFrom(w http.ResponseWriter, r *http.Request) (orderDetail, bool) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return orderDetail{}, false
	}
	o, err := f.store.Order(r.Context(), id)
	return o, f.result(w, r, err)
}

// handleEditOrder は、注文の編集の画面です（SCR-9）。
func (f *Feature) handleEditOrder(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	if o, ok := f.orderFrom(w, r); ok {
		f.editPage(w, r, s, o, orderFormFrom(o), http.StatusOK)
	}
}

// handleSaveOrder は、注文の状態・運送会社・送り状番号を保存します。出荷の知らせの行も、同じトランザクションで作るか取り消します。
// 在庫数も同じトランザクションで変えます。
// 不変条件: SHOP-INV-32、SHOP-INV-41、SHOP-INV-64、SHOP-INV-66、SHOP-INV-77、SHOP-INV-84
func (f *Feature) handleSaveOrder(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	v, ch, ok := parseOrder(r, o)
	if !ok {
		f.editPage(w, r, s, o, v, http.StatusBadRequest)
		return
	}
	shared, err := f.store.SharedOrders(r.Context(), o, ch, f.now())
	if !f.result(w, r, err) {
		return
	}
	// refuse は、送り状番号の欄の誤りを付けて画面へ戻し、理由と相手の注文番号を1行残します（L-8）。
	refuse := func(reason, message, with string) {
		f.logger.Warn("shop order update rejected", web.RequestIDAttr(w), slog.String("order", o.Number), slog.Int64("account", s.AccountID()), slog.String("reason", reason), slog.String("with", with))
		v.Errors["tracking"] = message
		f.editPage(w, r, s, o, v, http.StatusBadRequest)
	}
	if reason, message, with := f.compareShared(w, r, o, shared); reason != "" {
		refuse(reason, message, with)
		return
	}
	if f.beforeOrderSave != nil {
		f.beforeOrderSave()
	}
	saved, err := f.store.SaveOrder(r.Context(), o.ID, ch, shared, f.cfg.ShipmentMail, f.now())
	var moved errOrderShared
	if errors.As(err, &moved) {
		refuse(sharedChanged, "送り状番号 "+moved.With.Tracking+" は、ほかの方が注文 "+moved.With.Number+" に先に保存しました。保存していません。お届け先が同じかを確かめ直すため、もう一度保存してください。", moved.With.Number)
		return
	}
	if errors.Is(err, errOrderMoved) {
		// 読んだ後、保存の前に、ほかの人が状態を変えた
		if o, ok = f.orderFrom(w, r); ok {
			v.staleStatus(o.Status)
			f.editPage(w, r, s, o, v, http.StatusBadRequest)
		}
		return
	}
	if errors.Is(err, errGoodsUnknown) {
		// 開いた後に減らした分ができていることがあるので、欄を出すために読み直す
		if o, ok = f.orderFrom(w, r); ok {
			v.Errors["goods"] = goodsRequiredMessage
			f.editPage(w, r, s, o, v, http.StatusBadRequest)
		}
		return
	}
	if errors.Is(err, errMailSending) {
		v.Errors["status"] = mailSendingMessage
		f.editPage(w, r, s, o, v, http.StatusBadRequest)
		return
	}
	if !f.result(w, r, err) {
		return
	}
	done := "saved"
	if saved.Changed {
		f.logOrder(s, "edit", o.Number, ch.Before, ch.Status, len(ch.Parcels), saved.Stock)
	}
	if saved.Queued != "" {
		f.logMail(s, "shop mail queued", o.Number, saved.Queued)
	}
	if saved.Queued == mailShipment {
		done = "saved-mail"
	}
	if saved.Cancelled {
		f.logMail(s, "shop mail cancelled", o.Number, mailShipment)
		done = "saved-unsent"
	}
	notice.Redirect(w, r, orderPath(o.ID), done)
}

// compareDeadline は、照らし合わせで Stripe から読む全体の期限です（サーバーの応答の期限より短くする）。
const compareDeadline = 10 * time.Second

// compareShared は、注文 o の届け先が、同じ送り状番号のほかの注文（shared）の届け先と同じかを、Stripe から読んで比べます。
// 全部同じなら空、違うか読めなければ、理由の語と、欄に出す文と、相手の注文番号を返します。文には注文番号だけを出し、氏名と住所は出しません。
// 不変条件: SHOP-INV-29、SHOP-INV-66
func (f *Feature) compareShared(w http.ResponseWriter, r *http.Request, o orderDetail, shared []sharedOrder) (reason, message, numbers string) {
	if len(shared) == 0 {
		return "", "", ""
	}
	limit := f.compareDeadline
	if limit == 0 {
		limit = compareDeadline
	}
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	unreadable := func(number string, err error, with sharedOrder) (string, string, string) {
		f.logger.Warn("shop stripe read failed", append([]any{web.RequestIDAttr(w), slog.String("order", number), slog.String("stage", stageCompare)}, failureAttrs(err)...)...)
		if neverReadable(err) {
			return sharedUnreadable, "送り状番号 " + with.Tracking + " は注文 " + with.Number + " にも入っています。お届け先が同じかを確かめられないため、まとめられません。別々に梱包し、別の送り状番号を入れてください。", with.Number
		}
		return sharedUnreadable, "送り状番号 " + with.Tracking + " は注文 " + with.Number + " にも入っています。お届け先が同じかを Stripe から確かめられなかったため、保存していません。時間をおいて、もう一度保存してください。", with.Number
	}
	own, err := f.stripe.readAddressee(ctx, o.SessionID)
	if err != nil {
		return unreadable(o.Number, err, shared[0])
	}
	same := map[int64]bool{} // 比べた注文（番号が複数重なっても、1つの注文は1回だけ読む）
	var tracking string
	var others []string
	for _, with := range shared {
		ok, read := same[with.ID]
		if !read {
			to, err := f.stripe.readAddressee(ctx, with.SessionID)
			if err != nil {
				return unreadable(with.Number, err, with)
			}
			ok = sameAddressee(own, to)
			same[with.ID] = ok
		}
		if !ok && (tracking == "" || tracking == with.Tracking) {
			tracking = with.Tracking
			others = append(others, with.Number)
		}
	}
	if tracking == "" {
		return "", "", ""
	}
	return sharedMismatch, "送り状番号 " + tracking + " は注文 " + strings.Join(others, "、") + " にも入っています。お届け先の氏名か住所が違うため、まとめられません。書き方が違うだけでも、まとめられません。別々に梱包し、別の送り状番号を入れてください。", strings.Join(others, ",")
}

// handleClearReview は、注文の要確認の印を外します（TR-11）。印が無ければ何もしません。
func (f *Feature) handleClearReview(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	cleared, err := f.store.ClearReview(r.Context(), o.ID, f.now())
	if !f.result(w, r, err) {
		return
	}
	if cleared {
		f.logOrder(s, "review", o.Number, o.Status, o.Status, len(o.Parcels), 0)
	}
	notice.Redirect(w, r, orderPath(o.ID), "reviewed")
}

// logMail は、運営者の操作でメールの行が変わったことを1行残します（L-11）。
func (f *Feature) logMail(s features.AdminSession, event, number, kind string) {
	f.logger.Info(event, slog.String("order", number), slog.String("mail", kind), slog.Int64("account", s.AccountID()))
}

func orderPath(id int64) string { return ordersRoot + "/" + strconv.FormatInt(id, 10) }

// logOrder は、注文を変えた操作を1行残します（L-7）。action は何をしたかの語（edit、review）です。stock は在庫数の増減の合計です。運送会社と送り状番号は残しません。
func (f *Feature) logOrder(s features.AdminSession, action, number, from, to string, parcels, stock int) {
	f.logger.Info("shop order updated", slog.String("action", action), slog.String("order", number), slog.Int64("account", s.AccountID()), slog.String("from", from), slog.String("to", to), slog.Int("parcels", parcels), slog.Int("stock", stock))
}
