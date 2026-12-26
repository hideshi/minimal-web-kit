package shop

import (
	"context"
	"errors"
	"io"
	"log/slog"
)

// 物販の記録の出来事の段と種類の語（design.md の DD-9。この一覧が正本で、ほかの値は出さない）。

// 失敗の段（L-2・L-16 の stage）。
const (
	stageStripeExpire     = "stripe_expire"
	stageStripeCreate     = "stripe_create"
	stageStore            = "store"
	stageStripeRead       = "stripe_read"
	stageStripeCompensate = "stripe_compensate"
)

// 届け先を読めなかった場面（L-12 の stage）。
const (
	stageDetail  = "detail"  // 注文の詳細
	stageCompare = "compare" // 同じ送り状番号の照らし合わせ
	stageMail    = "mail"    // メールの送信の前の宛先
	stageResend  = "resend"  // 出荷の知らせの送り直しの確認の宛先
)

// メールの送信の失敗の種類（L-10 の kind。shop_mails の last_failure にも残す）。
const (
	mailTemporary   = "temporary"            // 時間をおいて送り直す
	mailRateLimited = "rate_limited"         // 送信サービスが待ち時間を示したか（429）、Gmail の1日の上限に達した。その時間より早く送り直さない
	mailPermanent   = "permanent"            // 送り直さない
	mailUndelivered = "undelivered"          // 送信サービスが、宛先に届かなかったと示した。送り直さない
	mailUnreadable  = "recipient_unreadable" // 宛先を Stripe から読めない（時間をおいて送り直す）
	mailAbandoned   = "abandoned"            // 送り始めた担当が落ち、もう送り直さない。届いたかは分からない
	mailRestricted  = "restricted"           // 送ってよい宛先の設定に無いので、送らずに取り消しにした（失敗ではない。L-10 には出さない）
	mailOff         = "mail_off"             // メールを送らない設定になったので、送らずに失敗にした
)

// 同じ送り状番号の照らし合わせで保存しなかった理由（L-8 の reason）。
const (
	sharedMismatch   = "shared_mismatch"   // 届け先の氏名か住所が違う
	sharedUnreadable = "shared_unreadable" // 届け先を読めない
	sharedChanged    = "shared_changed"    // 比べた後、保存の前に、同じ番号の注文が増えた
)

// 失敗の種類（L-2・L-13・L-16 の kind）。
const (
	kindNetwork     = "network"          // 接続できない、名前を引けない、接続が切れた
	kindTimeout     = "timeout"          // 時間切れ
	kindRateLimited = "rate_limited"     // 429
	kindAuth        = "auth"             // 401・403（鍵の誤り・権限）
	kindServer      = "server"           // 5xx
	kindRejected    = "rejected"         // そのほかの 4xx（確定した拒否）
	kindUnexpected  = "unexpected"       // 応答の形・額・URL が合わない
	kindConflict    = "conflict"         // 保存の時に、カートか番号が見積もりと違った
	kindOutOfStock  = "out_of_stock"     // 保存の時に、在庫が足りないか、見せた売り方で売れなくなっていた
	kindDB          = "db"               // DB の失敗
	kindInternal    = "internal"         // 乱数を読めないなど、プロセスの中の失敗
	kindPaid        = "already_complete" // 前の決済の画面が支払われていた（終わらせずに止めた）
)

// 通知の受け口の拒否の理由（L-3 の reason）。
const (
	reasonSize      = "size"      // 本文が大きすぎる
	reasonSignature = "signature" // 署名が無いか合わない
	reasonTimestamp = "timestamp" // 署名の時刻が今と離れている
	reasonParse     = "parse"     // 本文を読めないか、形が合わない
)

// 期限切れの注文を消したきっかけ（L-6 の via）。
const (
	viaWebhook = "webhook" // 期限切れの通知
	viaSweep   = "sweep"   // 定期の片づけの照会
	viaMissing = "missing" // 期限から3日たっても、Stripe に決済の画面が無い
)

// failureAttrs は、失敗を記録の欄（kind と、相手の失敗なら status・code）にします。エラーの文は出しません（L-2・L-13・L-16）。
func failureAttrs(err error) []any {
	var se *stripeError
	if errors.As(err, &se) {
		attrs := []any{slog.String("kind", se.Kind)}
		if se.Status != 0 {
			attrs = append(attrs, slog.Int("status", se.Status))
		}
		if se.Code != "" {
			attrs = append(attrs, slog.String("code", se.Code))
		}
		return attrs
	}
	kind := kindDB
	switch {
	case errors.Is(err, errCartMoved), errors.Is(err, errNumberTaken):
		kind = kindConflict
	case errors.Is(err, errStockMoved):
		kind = kindOutOfStock
	case errors.Is(err, context.DeadlineExceeded):
		// 「決済へ進む」全体の期限が、DB の処理の途中で切れた（review-brief-13 の R8-2）
		kind = kindTimeout
	case errors.Is(err, errPreviousPaid):
		kind = kindPaid
	case errors.Is(err, errRandom):
		kind = kindInternal
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		kind = kindUnexpected
	}
	return []any{slog.String("kind", kind)}
}
