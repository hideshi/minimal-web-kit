package shop

import (
	"cmp"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// 注文に関するメールの文面（design.md の DD-13）。

// mailSender は、文面に差し込むサイトと販売業者の値です（S-12〜S-14）。
type mailSender struct {
	SiteName, TermsURL                     string
	SellerName, SellerAddress, SellerPhone string
	StockLead                              string // 在庫品の発送の目安（S-6）
}

// oneLine は、差し込む値の改行と制御文字を空白にします。件名・見出し・本文の行を増やさせないためです（DD-10 の G-6）。
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s))
}

// yenText は、金額を「5,000円」の形にします。
func yenText(n int) string { return strings.TrimPrefix(yen(n), "¥") + "円" }

// deliveryLines は、引渡時期の行です。住所の要らない受け取り方では、受け取り方の説明を書きます。
// 不変条件: SHOP-INV-58
func deliveryLines(o orderDetail, stockLead string) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	if o.NeedsAddress {
		if times := leadTimes(o.Lines, stockLead); len(times) == 1 {
			line("お届けの時期: %s", oneLine(times[0]))
			line("（ご注文の商品は、まとめて1回でお送りします）")
		} else { // 目安が2つ以上なら、どの商品のことか分かるように、商品ごとに書く（Q-72）
			line("お届けの時期: 全部の商品がそろってから、まとめて1回でお送りします。発送は、次のうち、いちばん遅い目安に合わせます。")
			for _, l := range o.Lines {
				line("・%s: %s", oneLine(l.Name), oneLine(l.LeadTime))
			}
		}
	} else {
		line("お受け渡しの時期: %s", oneLine(o.MethodDescription))
	}
	return b.String()
}

// acceptanceMessage は、承諾等の通知（MSG-1）の件名と本文です。特定商取引法の通知の事項（承諾する旨、販売業者の名称・住所・電話番号、
// 受け取った額と合計、受け取った日、商品名と数量、引渡時期）を全部書きます。住所の要らない受け取り方では、受け取り方の説明を引渡時期として書きます。
// 不変条件: SHOP-INV-39、SHOP-INV-58
func acceptanceMessage(o orderDetail, s mailSender) (subject, text string) {
	number, site := oneLine(o.Number), oneLine(s.SiteName)
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("%sをご利用いただき、ありがとうございます。", site)
	line("次のご注文を承りました。代金のお支払いを受け付けましたので、お知らせします。")
	line("")
	line("ご注文番号: %s", number)
	line("お支払いを受け付けた日: %s", o.PaidAt.In(time.Local).Format("2006年1月2日"))
	line("お支払いを受け付けた額（合計）: %s（税込）", yenText(o.Total))
	line("  内訳 商品 %s、送料 %s", yenText(o.ItemsTotal), yenText(o.Shipping))
	line("")
	line("ご注文の商品:")
	for _, l := range o.Lines {
		line("・%s × %d  %s", oneLine(l.Name), l.Quantity, yenText(LineSubtotal(l.UnitPrice, l.Quantity)))
	}
	line("受け取り方: %s", oneLine(o.MethodName))
	b.WriteString(deliveryLines(o, s.StockLead))
	line("")
	line("販売業者: %s", oneLine(s.SellerName))
	line("住所: %s", oneLine(s.SellerAddress))
	line("電話番号: %s", oneLine(s.SellerPhone))
	line("")
	line("このメールは、ご注文のときに、注文に関するメールを電子メールで")
	line("受け取ることに同意いただいた方に、テキストの形式でお送りしています。")
	line("返品とキャンセルの条件は、次のページをご覧ください。")
	line("%s", s.TermsURL)
	return "【" + site + "】ご注文を承りました（ご注文番号 " + number + "）", b.String()
}

// shipmentMessage は、出荷の知らせ（MSG-2）の件名と本文です。初めての1通も送り直しも同じ文です。追跡のページのリンクは書きません。
// 不変条件: SHOP-INV-42
func shipmentMessage(o orderDetail, s mailSender) (subject, text string) {
	number, seller := oneLine(o.Number), oneLine(s.SellerName)
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("ご注文の商品を発送しました。")
	line("")
	line("ご注文番号: %s", number)
	line("ご注文の商品:")
	for _, l := range o.Lines {
		line("・%s × %d", oneLine(l.Name), l.Quantity)
	}
	line("運送会社: %s", oneLine(o.Carrier))
	if len(o.Parcels) == 1 {
		line("%s: %s", parcelsLabel(1), o.Parcels[0])
	} else {
		line("%s:", parcelsLabel(len(o.Parcels)))
		for _, n := range o.Parcels {
			line("・%s", n)
		}
	}
	line("（前にも発送のお知らせが届いている場合は、このメールの送り状番号をお使いください）")
	line("")
	line("荷物の届き具合は、運送会社の荷物のお問い合わせで、送り状番号を入れると調べられます。")
	line("荷物が届かないときは、%s（電話 %s）までお問い合わせください。", seller, oneLine(s.SellerPhone))
	line("")
	line("%s", seller)
	return "【" + oneLine(s.SiteName) + "】ご注文の商品を発送しました（ご注文番号 " + number + "）", b.String()
}

// acceptanceTemplate は、承諾等の通知を送れなかったときに、運営者が自分のメールで送るひな形（MSG-5）の件名と本文です。通知の事項は MSG-1 と同じく
// 全部埋め、お客さんの名前だけは運営者が入れます（名前は保存していない）。
// 不変条件: SHOP-INV-39、SHOP-INV-58、SHOP-INV-60
func acceptanceTemplate(o orderDetail, s mailSender) (subject, text string) {
	// メールを送らない設定では、販売業者の設定が無くても起動する。空のまま送らないように、直す所の印を入れる（Q-77）
	number, seller := oneLine(o.Number), cmp.Or(oneLine(s.SellerName), "（販売業者の名称）")
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("（お名前）様")
	line("")
	line("%sです。このたびはご注文いただき、ありがとうございます。", seller)
	line("次のとおり、ご注文をお受けしました。")
	line("")
	line("ご注文番号: %s", number)
	items := make([]string, 0, len(o.Lines))
	for _, l := range o.Lines {
		items = append(items, fmt.Sprintf("%s × %d", oneLine(l.Name), l.Quantity))
	}
	line("商品と数量: %s", strings.Join(items, "、"))
	line("お受けした金額（合計）: %s（税込）", yenText(o.Total))
	line("  内訳 商品 %s、送料 %s", yenText(o.ItemsTotal), yenText(o.Shipping))
	line("お受けした日: %s", o.PaidAt.In(time.Local).Format("2006年1月2日"))
	b.WriteString(deliveryLines(o, s.StockLead))
	line("")
	line("販売業者: %s", seller)
	line("住所: %s", cmp.Or(oneLine(s.SellerAddress), "（販売業者の住所）"))
	line("電話番号: %s", cmp.Or(oneLine(s.SellerPhone), "（販売業者の電話番号）"))
	return "【" + oneLine(s.SiteName) + "】ご注文をお受けしました（ご注文番号 " + number + "）", b.String()
}

const (
	templateColumns = 30 // ひな形の欄の1行に入る文字の数（半角で数える）。幅320pxの画面に合わせる
	templateSpare   = 2  // 句読点の追い出しと、書体による行の高さの違いの分
)

// templateRows は、狭い画面で折り返しても、文の最後まで見える欄の行の数です（Q-76）。
func templateRows(text string) int {
	rows := templateSpare
	for _, l := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		columns := 0
		for _, r := range l {
			if columns++; r > 0xff { // 全角
				columns++
			}
		}
		rows += max(1, (columns+templateColumns-1)/templateColumns)
	}
	return rows
}

// templateDelivered は、もう発送したか渡した注文で、時期の行を書き換えるように案内する文です。ほかの状態では空です（Q-76）。
func templateDelivered(o orderDetail) string {
	switch o.Status {
	case statusShipped:
		return "この注文は発送済みです。文中の「お届けの時期」を、「" + o.ShippedAt.In(time.Local).Format("1月2日") + "に発送しました」のように書き換えてから送ってください。"
	case statusHandedOver:
		return "この注文はお渡し済みです。文中の「お受け渡しの時期」を、「12月20日にお渡ししました」のように書き換えてから送ってください。"
	}
	return ""
}
