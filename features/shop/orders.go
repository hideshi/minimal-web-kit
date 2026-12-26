package shop

// 注文の管理画面のうち、一覧（SCR-7）と詳細（SCR-8）。
// 編集と要確認を外すのは order_edit.go、メールの送信と「自分で知らせた」は mail_run.go、送信の状態の表示は mail_view.go。

import (
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/page"
)

const (
	ordersRoot     = "/admin/shop/orders"
	ordersPerPage  = 20
	maxOrdersPages = 5000
)

// orderStatuses は、注文の管理に出す状態と表示の名前です。決済待ちは入れません。
var orderStatuses = []form.Option{
	{Value: "paid", Label: "支払い済み"}, {Value: "making", Label: "製作中"}, {Value: "shipped", Label: "発送済み"},
	{Value: "handed_over", Label: "受け渡し済み"}, {Value: "cancelled", Label: "キャンセル"},
}

func orderStatusLabel(status string) string {
	for _, o := range orderStatuses {
		if o.Value == status {
			return o.Label
		}
	}
	return ""
}

// orderNavLink は、管理画面のナビの「注文の管理」です。開けない役割には出しません。
// 不変条件: SHOP-INV-31
func (f *Feature) orderNavLink() web.NavLink {
	return web.NavLink{Label: "注文の管理", Href: ordersRoot, AdminOnly: !f.cfg.SiteAdminOrders}
}

// orderPage は、注文の管理の画面（GET）を、設定で開くことにした役割だけに守る包みです。注文の経路は全部これか orderAction に通します。
// 役割の確かめは注文を読む前なので、開けない人には注文の有無も分かりません。
// 不変条件: SHOP-INV-31
func (f *Feature) orderPage(next func(http.ResponseWriter, *http.Request, features.AdminSession)) http.HandlerFunc {
	if f.cfg.SiteAdminOrders {
		return f.admin.Page(next)
	}
	return f.admin.AdminPage(next)
}

// orderAction は、注文の管理の操作（POST）を、orderPage と同じ役割だけに守り、CSRF の値を確かめる包みです。
// 不変条件: SHOP-INV-31
func (f *Feature) orderAction(next func(http.ResponseWriter, *http.Request, features.AdminSession)) http.HandlerFunc {
	if f.cfg.SiteAdminOrders {
		return f.admin.Form(next)
	}
	return f.admin.AdminForm(next)
}

// parseOrderFilter は、URL の絞り込みの条件を読みます。f の無い URL（ナビから開いたとき）は既定の条件です。
// f は、欄を全部外して送ったことと、まだ何も選んでいないことを分ける印です。
func parseOrderFilter(r *http.Request) (filter orderFilter, params []page.Param, ok bool) {
	q := r.URL.Query()
	if q.Get("f") != "1" {
		return orderFilter{Statuses: []string{"paid", "making"}, Marked: true}, nil, true
	}
	params = []page.Param{{Name: "f", Value: "1"}}
	for _, o := range orderStatuses {
		if slices.Contains(q["status"], o.Value) {
			filter.Statuses = append(filter.Statuses, o.Value)
			params = append(params, page.Param{Name: "status", Value: o.Value})
		}
	}
	for _, v := range q["status"] {
		if orderStatusLabel(v) == "" {
			return orderFilter{}, nil, false
		}
	}
	if q.Get("mark") == "1" {
		filter.Marked = true
		params = append(params, page.Param{Name: "mark", Value: "1"})
	}
	return filter, params, true
}

// orderListRow は、一覧の1行の表示です。
type orderListRow struct {
	orderRow
	StatusLabel string
	PrefName    string // お届け先の都道府県（住所の要る受け取り方だけ）
	Total       string
	More        int // 先頭のほかの商品の数
}

// handleOrders は、注文の一覧です（SCR-7）。届け先は読みに行きません。
func (f *Feature) handleOrders(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	p, ok := page.Parse(r, ordersPerPage, maxOrdersPages)
	filter, params, valid := parseOrderFilter(r)
	if !ok || !valid {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	found, err := f.store.Orders(r.Context(), filter, p.Limit(), p.Offset())
	if !f.result(w, r, err) {
		return
	}
	found = page.Trim(&p, found)
	p.Base, p.Label, p.PrevText, p.NextText, p.Params = ordersRoot, "注文の一覧のページ送り", "新しい注文", "過去の注文", params
	has := len(found) > 0
	if !has {
		if has, err = f.store.HasOrders(r.Context()); !f.result(w, r, err) {
			return
		}
	}
	rows := make([]orderListRow, 0, len(found))
	for _, o := range found {
		o.PaidAt = o.PaidAt.In(time.Local)
		row := orderListRow{orderRow: o, StatusLabel: orderStatusLabel(o.Status), Total: yen(o.TotalYen), More: o.Lines - 1}
		if o.NeedsAddress {
			row.PrefName = prefectureName(o.Pref)
		}
		rows = append(rows, row)
	}
	states := form.Choices{ID: "order-status", Name: "status", Legend: "状態", Multiple: true, Inline: true, Options: slices.Clone(orderStatuses)}
	for i, o := range states.Options {
		states.Options[i].Selected = slices.Contains(filter.Statuses, o.Value)
	}
	data := s.PageData("注文の管理", ordersRoot)
	data["Notice"] = ""
	data["Rows"], data["HasOrders"], data["Page"] = rows, has, p
	data["States"] = states
	data["Mark"] = form.Choices{ID: "order-mark", Name: "mark", Legend: "印", Multiple: true,
		Options: []form.Option{{Value: "1", Label: "要確認か、メールの送信に失敗した注文は、状態を問わず出す", Selected: filter.Marked}}}
	f.renderAdmin(w, http.StatusOK, "admin_orders.html", data)
}

// orderMethodLabel は、受け取り方と、住所が要るなら選んだ都道府県です（例: 宅配便（宮城県））。
func orderMethodLabel(name string, needsAddress bool, pref int) string {
	if p := prefectureName(pref); needsAddress && p != "" {
		return name + "（" + p + "）"
	}
	return name
}

// orderLineView は、詳細の明細の1行です。
type orderLineView struct {
	Name, Lead, UnitPrice, Subtotal string
	Quantity                        int
}

// handleOrder は、注文の詳細です（SCR-8）。届け先は開くたびに Stripe から読み、この応答にだけ出します。
// 不変条件: SHOP-INV-29、SHOP-INV-35、SHOP-INV-60
func (f *Feature) handleOrder(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	o, ok := f.orderFrom(w, r)
	if !ok {
		return
	}
	var err error
	var zones []ShipZone
	if o.NeedsReview {
		if zones, err = f.store.Zones(r.Context()); !f.result(w, r, err) {
			return
		}
	}
	mails, err := f.store.OrderMails(r.Context(), o.ID)
	if !f.result(w, r, err) {
		return
	}
	to, readErr := f.stripe.readRecipient(r.Context(), o.SessionID, o.NeedsAddress)
	if readErr != nil {
		f.logger.Warn("shop stripe read failed", append([]any{web.RequestIDAttr(w), slog.String("order", o.Number), slog.String("stage", stageDetail)}, failureAttrs(readErr)...)...)
	}
	o.ConsentAt, o.CreatedAt, o.PaidAt, o.UpdatedAt = o.ConsentAt.In(time.Local), o.CreatedAt.In(time.Local), o.PaidAt.In(time.Local), o.UpdatedAt.In(time.Local)
	lines := make([]orderLineView, 0, len(o.Lines))
	for _, l := range o.Lines {
		lead := "在庫品"
		if l.MadeToOrder {
			lead = "受注生産"
		} else if l.AfterOrder != "" {
			lead = "ご注文後に" + afterOrderWord(l.AfterOrder)
		}
		if l.LeadTime != "" {
			lead += ": " + l.LeadTime
		}
		lines = append(lines, orderLineView{Name: l.Name, Lead: lead, UnitPrice: yen(l.UnitPrice), Quantity: l.Quantity, Subtotal: yen(LineSubtotal(l.UnitPrice, l.Quantity))})
	}
	data := s.PageData("注文: "+o.Number, ordersRoot)
	data["Notice"] = orderMessages.From(r)
	data["Order"], data["Lines"] = o, lines
	data["StatusLabel"], data["Method"] = orderStatusLabel(o.Status), orderMethodLabel(o.MethodName, o.NeedsAddress, o.Pref)
	data["ParcelsLabel"] = parcelsLabel(len(o.Parcels))
	data["ItemsTotal"], data["Shipping"], data["Total"] = yen(o.ItemsTotal), yen(o.Shipping), yen(o.Total)
	data["PaymentURL"] = paymentURL(o.SessionID, o.PaymentID)
	data["Unreadable"], data["To"] = readErr != nil, &to
	data["Scripts"] = readErr == nil && to.Email != ""
	data["Mails"] = f.mailViews(o, mails)
	shipment := mails[mailShipment]
	data["Resend"], data["ResendLead"] = f.canResend(o, shipment), resendLead(shipment)
	data["ShipmentSending"] = shipment.Status == "waiting" && (shipment.Attempts == 0 || shipment.Sending)
	if m := mails[mailAcceptance]; m.Status == "failed" && o.Status != statusCancelled {
		subject, text := acceptanceTemplate(o, f.mailSender())
		data["Template"] = map[string]any{"Subject": subject, "Undelivered": m.Failure == mailUndelivered, "Delivered": templateDelivered(o),
			"NoSeller": f.cfg.SellerName == "" || f.cfg.SellerAddress == "" || f.cfg.SellerPhone == "",
			"Text":     form.Field{ID: "acceptance-template", Name: "template", Label: "お知らせの文", Rows: templateRows(text), Value: text, Readonly: true}}
	}
	if o.NeedsReview {
		data["Review"] = reviewText(o.Pref, prefectureCode(to.State), zones)
	}
	f.renderAdmin(w, http.StatusOK, "admin_order.html", data)
}

// parcelsLabel は、送り状番号の見出しです。2つ以上なら個口の数を添えます。
func parcelsLabel(n int) string {
	if n >= 2 {
		return "送り状番号（" + strconv.Itoa(n) + "個口）"
	}
	return "送り状番号"
}

// paymentURL は、支払いを Stripe の管理画面で開く URL です（Q-67。サイトからは要求を送らない）。テストの支払いは、決済の画面の識別子の
// 頭で見分けます。支払いの識別子が無いか、形が違えば空です。
func paymentURL(sessionID, paymentID string) string {
	if !stripeObjectID.MatchString(paymentID) {
		return ""
	}
	if strings.HasPrefix(sessionID, "cs_live_") {
		return "https://dashboard.stripe.com/payments/" + paymentID
	}
	return "https://dashboard.stripe.com/test/payments/" + paymentID
}
