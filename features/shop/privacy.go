package shop

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"minimal-web-kit/internal/web"
)

// PrivacyNotices は、カートとご注文で扱うお客さんの情報を、公開のプライバシーポリシーに載せます。
// 保持の日数、送るメール、送信サービス、Stripe Link は、設定のとおりに書きます。docs/data-inventory.md の16節と揃えます。
// 不変条件: SHOP-INV-50
func (f *Feature) PrivacyNotices() []web.PrivacyNotice {
	const keptInCopies = "消す前に取ったバックアップには、その保持期間のあいだ残ります"

	// 同意と送信の状態は、メールを止めた後も前の注文の記録に残るので、設定によらず書く（Q-83）
	const record = "注文番号、商品名・単価・数量、発送の目安、受け取り方、送料の計算に使った都道府県、送料と合計、注文の状態と日時、運送会社と送り状番号、決済サービスで注文を指す番号、カートと同じ無記名のランダムID、メールを受け取ることへの同意とその日時、メールの送信の状態など、ご注文の処理に要る項目"
	keep := "ご注文の記録は、自動では消しません"
	if d := f.cfg.RetentionDays; d > 0 {
		keep = fmt.Sprintf("発送・お渡し・キャンセルが済んだご注文は、最後の更新から%sを過ぎた後に自動で消します（お届け先と送料の確認が済んでいないご注文は、済むまで残します）", retentionText(d))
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
			Purpose:   "同じブラウザのカートを見分けるためと、公開ページの上の「カート」に商品の点数を出すため（お問い合わせのページでは使いません）",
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
			Items:     "お客さまが決済の画面で入力する、メールアドレス、お名前、電話番号、ご住所（配送のとき）、カードの情報。このサイトからは、注文番号、商品名・単価・数量、受け取り方、送料、お届けやお受け渡しの時期の案内を渡します",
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
		kept := service + " での保存は、そのサービスの決まりによります"
		if f.cfg.mail.provider == providerGmail { // 送ったメールは、差出人のアカウントに残る（PS-54）
			kept = "送ったメールは、当サイトの Gmail の「送信済みメール」に残ります。Google での保存は、Google の決まりによります"
		}
		rows = append(rows, web.PrivacyRow{
			Kind:      "メールの送信（送信サービスの " + service + " に渡します）",
			Items:     items + "など）",
			Purpose:   "同意をいただいたご注文に、" + strings.Join(mails, "と") + "を送るため",
			Retention: "このサイトのデータベースには、メールアドレスとメールの中身を保存しません。" + kept,
		})
	}
	return []web.PrivacyNotice{{
		Title:       "カートとご注文で扱う情報",
		Lead:        "商品をカートに入れると、カートのためのCookieを発行します。お名前・ご住所・電話番号・メールアドレスは、決済サービスの Stripe の画面で入力していただき、このサイトのデータベースには保存しません。発送やご連絡に必要なときに、Stripe から読み取ります。カードの番号は、このサイトでは受け取りません。",
		Rows:        rows,
		UsesSession: true,
	}}
}

// retentionText は、保持の日数の書き方です。1年以上なら、読みやすいように年を添えます（0.5年の単位に丸めます）。
func retentionText(days int64) string {
	if days < 365 {
		return fmt.Sprintf("%d日", days)
	}
	years := math.Round(float64(days)/365*2) / 2
	return fmt.Sprintf("約%s年（%d日）", strconv.FormatFloat(years, 'f', -1, 64), days)
}

// mailServiceName は、お客さんに示す送信サービスの名前です。
func mailServiceName(provider string) string {
	switch provider {
	case providerCloudflare:
		return "Cloudflare Email Service"
	case providerGmail:
		return "Gmail（Google）"
	}
	return "SendGrid"
}
