package shop

import (
	"net/http"
	"slices"

	"minimal-web-kit/internal/web"
)

// thanksView は、完了の案内（SCR-4）で、始めたブラウザの注文について出す中身です。
type thanksView struct {
	ownOrder
	Method       string // 受け取り方と、お届け先の都道府県
	Together     bool   // 発送までの目安のある商品を、ほかの商品と一緒に買った（まとめて1回で発送する。SHOP-INV-65）
	Total        string
	Shipping     string
	ShipmentMail bool // 発送のお知らせを送る設定で、同意がある（送るかは、発送済みにした時の設定で決まる）
}

// handleThanks は、決済の画面から戻る完了の案内を出します（GET /shop/thanks?session_id=…）。
// 注文は、URL の識別子とこのブラウザの所有者の両方が合うときだけ出します。DB を読むだけで、Stripe は呼ばず、何も変えず、Cookie も作りません。
// 不変条件: SHOP-INV-24、SHOP-INV-27、SHOP-INV-58、SHOP-INV-59
func (f *Feature) handleThanks(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{"Title": "ご注文の完了の案内", "CanonicalPath": "/shop/thanks"}
	owner, sessionID := string(web.GetOwnerID(r.Context())), r.URL.Query().Get("session_id")
	if owner != "" && stripeObjectID.MatchString(sessionID) {
		o, found, err := f.store.OwnOrder(r.Context(), owner, sessionID, f.now()-ownerLinkSeconds)
		if err != nil {
			f.cartFail(w, err)
			return
		}
		if found {
			data["Order"] = thanksView{ownOrder: o, Method: orderMethodLabel(o.MethodName, o.NeedsAddress, o.Pref), Total: yen(o.TotalYen), Shipping: yen(o.ShippingYen), Together: len(o.Lines) > 1 && slices.ContainsFunc(o.Lines, orderLine.Later), ShipmentMail: o.Consent && o.NeedsAddress && f.cfg.ShipmentMail}
			data["Title"] = "ご注文ありがとうございます"
			switch o.Status {
			case "pending":
				data["Title"] = "お支払いを確認しています"
			case statusCancelled:
				data["Title"] = "ご注文はキャンセルになりました"
			}
		}
	}
	f.renderCartPage(w, r, http.StatusOK, "thanks.html", data)
}
