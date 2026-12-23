package shop

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"minimal-web-kit/internal/web"
)

// maxStripeEventBytes は、通知の本文の上限です（DD-4）。超えたら 413 で、何もしません。
const maxStripeEventBytes = 64 << 10

// stripeEventTolerance は、通知の署名の時刻と今の時刻のずれを許す秒数です（PS-24。前後とも、ちょうどまで受ける）。
const stripeEventTolerance = 300

// 受ける出来事の種類です（PS-24）。決済の画面が支払われた、期限が切れた。ほかの種類は何もせず 200 を返します。
const (
	eventCheckoutCompleted = "checkout.session.completed"
	eventCheckoutExpired   = "checkout.session.expired"
)

// loggableEventID は、記録に出してよい出来事の識別子の形です（DD-9 の欄の値の制限）。
var loggableEventID = regexp.MustCompile(`^evt_[A-Za-z0-9_]{1,251}$`)

// stripeEvent は、通知の本文のうち読む欄です。支払いの状態と届け先は本文から読まず、Stripe から読み直します（SHOP-INV-24）。
type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID string `json:"id"`
		} `json:"object"`
	} `json:"data"`
}

// handleStripeWebhook は、Stripe の通知を受けます（POST /shop/stripe/webhook）。セッション・CSRF・出どころは見ず、署名だけで信じます。
// 応答は状態コードだけです。200 は受け終えたこと、500 は Stripe に送り直させることを表します（DD-4）。
// 不変条件: SHOP-INV-24、SHOP-INV-25、SHOP-INV-26、SHOP-INV-27、SHOP-INV-28、SHOP-INV-29、SHOP-INV-36、SHOP-INV-63
func (f *Feature) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	reject := func(status int, reason string) {
		f.logger.Warn("shop webhook rejected", web.RequestIDAttr(w), slog.String("reason", reason))
		w.WriteHeader(status)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(http.StatusRequestEntityTooLarge, reasonSize)
			return
		}
		reject(http.StatusBadRequest, reasonParse) // 本文の途中で切れた
		return
	}
	at, ok := verifyStripeSignature(f.cfg.keys.webhook, r.Header.Get("Stripe-Signature"), body)
	if !ok {
		reject(http.StatusBadRequest, reasonSignature)
		return
	}
	now := f.now()
	if at < now-stripeEventTolerance || at > now+stripeEventTolerance {
		reject(http.StatusBadRequest, reasonTimestamp)
		return
	}
	var ev stripeEvent
	if json.Unmarshal(body, &ev) != nil || !stripeObjectID.MatchString(ev.ID) || ev.Type == "" {
		reject(http.StatusBadRequest, reasonParse)
		return
	}
	if ev.Type != eventCheckoutCompleted && ev.Type != eventCheckoutExpired {
		return
	}
	if !stripeObjectID.MatchString(ev.Data.Object.ID) {
		reject(http.StatusBadRequest, reasonParse)
		return
	}
	if stage, err := f.applyEvent(r.Context(), web.RequestIDAttr(w), ev, now); err != nil {
		f.logger.Error("shop webhook failed", append([]any{web.RequestIDAttr(w), slog.String("stage", stage)}, failureAttrs(err)...)...)
		w.WriteHeader(http.StatusInternalServerError)
	}
}

// applyEvent は、出来事の決済の画面を Stripe から読み直し、読んだ状態に従って反映します。出来事の種類では決めません
// （期限切れの通知でも、支払われていれば支払い済みにする）。失敗したときは段を返します。
// 不変条件: SHOP-INV-24、SHOP-INV-26
func (f *Feature) applyEvent(ctx context.Context, requestID slog.Attr, ev stripeEvent, now int64) (stage string, err error) {
	s, err := f.stripe.readPayment(ctx, ev.Data.Object.ID)
	if err != nil {
		return stageStripeRead, err
	}
	if s.Metadata["order_number"] == "" {
		return "", nil // このサイトの決済ではない
	}
	base := []any{requestID}
	switch {
	case s.PaymentStatus == "paid":
		if err := f.applyPaid(ctx, base, ev.ID, s, now); err != nil {
			return stageStore, err
		}
	case ev.Type == eventCheckoutExpired && s.Status == "expired":
		if _, err := f.applyExpired(ctx, base, ev.ID, s.ID, viaWebhook, now); err != nil {
			return stageStore, err
		}
	}
	// ほかは、まだ支払われても終わってもいない。何も書かない（同じ出来事が後でもう一度届いても反映できる）
	return "", nil
}

// applyPaid は、支払われたと読めた決済の画面の注文を支払い済みにし、結果を記録に出します。
// eventID は通知の出来事の識別子で、定期の片づけの照会では空です。
func (f *Feature) applyPaid(ctx context.Context, base []any, eventID string, s sessionPayment, now int64) error {
	res, err := f.store.MarkPaid(ctx, paidEvent{EventID: eventID, SessionID: s.ID, PaymentIntentID: s.PaymentIntent, DeliveredPref: prefectureCode(s.state())}, f.cfg.sendsAcceptance, now)
	if err != nil {
		return err
	}
	switch res.Outcome {
	case paidNow:
		// mail は、承諾等の通知を作ったかです
		f.logger.Info("shop order paid", append(base, slog.String("order", res.Number), slog.Bool("review", res.Review), slog.Bool("mail", res.Mail))...)
	case paidNoOrder:
		attrs := base
		if loggableEventID.MatchString(eventID) {
			attrs = append(attrs, slog.String("event", eventID))
		}
		attrs = append(attrs, slog.String("session", s.ID))
		if number := s.Metadata["order_number"]; validOrderNumber(f.cfg.OrderPrefix, number) {
			attrs = append(attrs, slog.String("order", number))
		}
		f.logger.Error("shop payment without order", attrs...)
	}
	return nil
}

// applyExpired は、期限が切れたと読めた決済の画面の決済待ちの注文を消し、消したら記録に出します。
func (f *Feature) applyExpired(ctx context.Context, base []any, eventID, sessionID, via string, now int64) (removed bool, err error) {
	number, err := f.store.ExpirePending(ctx, eventID, sessionID, now)
	if err != nil || number == "" {
		return false, err
	}
	level := slog.LevelInfo
	if via == viaMissing {
		level = slog.LevelWarn // 期限切れを確かめずに消した。鍵の取り違えなら、運営者が見る必要がある
	}
	f.logger.Log(ctx, level, "shop order expired", append(base, slog.String("order", number), slog.String("via", via))...)
	return true, nil
}

// verifyStripeSignature は、Stripe-Signature の見出し（t=時刻,v1=署名,...）を確かめ、署名の時刻を返します（PS-24）。
// v1 は複数あってよく（秘密の切り替えの間）、どれか1つが合えばよい。比べるのは時間が一定の方法です。v0 などほかの版は見ません。
// 不変条件: SHOP-INV-24
func verifyStripeSignature(secret, header string, body []byte) (at int64, ok bool) {
	var t string
	var sent [][]byte
	for _, part := range strings.Split(header, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch key {
		case "t":
			t = value
		case "v1":
			if b, err := hex.DecodeString(value); err == nil {
				sent = append(sent, b)
			}
		}
	}
	at, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return 0, false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t + "."))
	mac.Write(body)
	want := mac.Sum(nil)
	for _, b := range sent {
		if hmac.Equal(b, want) {
			return at, true
		}
	}
	return 0, false
}
