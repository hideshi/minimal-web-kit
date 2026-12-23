package shop

import (
	"fmt"
	"strings"

	"minimal-web-kit/internal/web"
)

// PrivacyNotices は、カートとご注文で扱うお客さんの情報を、公開のプライバシーポリシーに載せます。
// 保持の日数、送るメール、送信サービス、Stripe Link は、設定のとおりに書きます。docs/data-inventory.md の16節と揃えます。
// 不変条件: SHOP-INV-50
func (f *Feature) PrivacyNotices() []web.PrivacyNotice {
	const keptInCopies = "消す前に取ったバックアップには、その保持期間のあいだ残ります"

	record := "注文番号、商品名・単価・数量、受け取り方、送料の計算に使った都道府県、送料と合計、注文の状態と日時、運送会社と送り状番号、決済サービスで注文を指す番号、カートと同じ無記名のランダムID"
	if f.cfg.sendsMail() {
		record += "、メールを受け取ることへの同意とその日時、メールの送信の状態"
	}
	keep := "ご注文の記録は、自動では消しません"
	if d := f.cfg.RetentionDays; d > 0 {
		keep = fmt.Sprintf("発送・お渡し・キャンセルが済んだご注文は、最後の更新から%d日を過ぎた後に自動で消します（確かめている途中のご注文は、済むまで残します）", d)
	}
	keep += "。お支払いの無かったご注文は、決済の画面の期限が過ぎた後に消します。無記名のランダムIDとの結びつきは、お支払いから1日で消します。" + keptInCopies

	stripeKeep := "このサイトのデータベースには保存しません。Stripe での保存は、Stripe のプライバシーポリシーによります"
	if f.cfg.StripeLink {
		stripeKeep += "。決済の画面で Link（カードやお届け先を Stripe に保存し、次から使えるサービス）を使うと、その情報は Stripe が保存します"
	}

	rows := []web.PrivacyRow{
		{
			Kind:      "カートのCookie",
			Items:     "ランダムなトークン。サーバーには、そのハッシュ、無記名のランダムID、作成日時、最終利用日時を保存します",
			Purpose:   "同じブラウザのカートを見分けるため",
			Retention: "最後のご利用から30日。「セッション情報の破棄」から先に消せます（ご注文の記録は残ります）",
		},
		{
			Kind:      "カートの中身",
			Items:     "商品、数量、カートで表示した価格、入れた日時と更新の日時",
			Purpose:   "送料と合計の計算と、ご注文の受付",
			Retention: "カートのCookieと同じ。ご注文いただいた分は、お支払いの後に減らします。" + keptInCopies,
		},
		{Kind: "ご注文の記録", Items: record, Purpose: "商品の発送・お渡しと、ご注文についての確認・ご連絡", Retention: keep},
		{
			Kind:      "決済とお届け先の情報（決済サービスの Stripe が受け取ります）",
			Items:     "お客さまが決済の画面で入力する、メールアドレス、お名前、電話番号、ご住所（配送のとき）、カードの情報。このサイトからは、注文番号、商品名・単価・数量、受け取り方、送料を渡します",
			Purpose:   "決済と、商品の発送・ご連絡",
			Retention: stripeKeep,
		},
	}
	if f.cfg.sendsMail() {
		var mails []string
		items := "メールアドレスと、メールの中身（注文番号、商品名と数量"
		if f.cfg.AcceptanceMail != acceptanceNone {
			mails = append(mails, "ご注文受付のお知らせ")
			items += "、お支払いの日と額、受け取り方、お届けやお受け渡しの時期"
		}
		if f.cfg.ShipmentMail {
			mails = append(mails, "発送のお知らせ")
			items += "、運送会社と送り状番号"
		}
		service := mailServiceName(f.cfg.mail.provider)
		rows = append(rows, web.PrivacyRow{
			Kind:      "メールの送信（送信サービスの " + service + " に渡します）",
			Items:     items + "など）",
			Purpose:   "同意をいただいたご注文に、" + strings.Join(mails, "と") + "を送るため",
			Retention: "このサイトのデータベースには、メールアドレスとメールの中身を保存しません。" + service + " での保存は、そのサービスの決まりによります",
		})
	}
	return []web.PrivacyNotice{{
		Title:       "カートとご注文で扱う情報",
		Lead:        "商品をカートに入れると、カートのためのCookieを発行します。お名前・ご住所・電話番号・メールアドレスは、決済サービスの Stripe の画面で入力していただき、このサイトのデータベースには保存しません。発送やご連絡に必要なときに、Stripe から読み取ります。カードの番号は、このサイトでは受け取りません。",
		Rows:        rows,
		UsesSession: true,
	}}
}

// mailServiceName は、お客さんに示す送信サービスの名前です。
func mailServiceName(provider string) string {
	if provider == providerCloudflare {
		return "Cloudflare Email Service"
	}
	return "SendGrid"
}
