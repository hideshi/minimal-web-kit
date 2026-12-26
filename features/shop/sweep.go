package shop

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// 定期の片づけ（起動時と1時間ごと。DD-7 の J-2〜J-5）の範囲です。残りは次の回に回します。
const (
	purgeRows           = 500              // 1回に消す・外す行の数（J-3〜J-5）
	stripeEventKeepDays = 30               // 受けた出来事の記録を残す日数（J-5）
	ownerLinkSeconds    = 24 * 3600        // 注文と匿名の所有者の結びつきを、支払いから残す秒数（SHOP-INV-27）
	sweepQueries        = 20               // 1回に Stripe へ照会する注文の数（J-2）
	missingKeepSeconds  = 3 * 24 * 3600    // Stripe に無い決済の画面の注文を、期限から残す秒数（通知の再送が終わる長さ。PS-25、Q-61）
	sweepDeadline       = 30 * time.Second // 照会の全体の期限（J-2。起動を長く止めない）
)

// sweepCount は、片づけ1回の件数と、最初の失敗です（L-13）。
type sweepCount struct {
	expired, paid, failed int
	unbound, purged       int64
	events                int64
	firstErr              error
}

func (c *sweepCount) fail(err error) {
	c.failed++
	if c.firstErr == nil {
		c.firstErr = err
	}
}

// Purge は、起動時と1時間ごとに Core から呼ばれ、注文と所有者の結びつきを外し、保持の日数（設定したときだけ。起動の時の回を除く）を
// 過ぎた終わった注文と、受けた出来事の記録と、期限切れの注文を消します。
// 1つが失敗してもほかを続けます。返すのは DB の失敗だけで、Stripe に照会できなかったことは数えて次の回に照会し直します。
// 不変条件: SHOP-INV-26、SHOP-INV-27、SHOP-INV-48、SHOP-INV-49
func (f *Feature) Purge(ctx context.Context) error {
	if f.store == nil {
		return nil
	}
	now := f.now()
	var c sweepCount
	var unlinkErr, purgeErr, eventsErr error
	if c.unbound, unlinkErr = f.store.UnlinkOwners(ctx, now-ownerLinkSeconds, purgeRows); unlinkErr != nil {
		c.fail(unlinkErr)
	}
	if c.purged, purgeErr = f.purgeOrders(ctx, now); purgeErr != nil {
		c.fail(purgeErr)
	}
	if c.events, eventsErr = f.store.PurgeStripeEvents(ctx, now-stripeEventKeepDays*24*3600, purgeRows); eventsErr != nil {
		c.fail(eventsErr)
	}
	// Stripe を待つものは最後にする
	sweepErr := f.sweepOverdue(ctx, now, &c)
	if c != (sweepCount{}) {
		// 消したものも失敗も無い回は出さない（Core の放置セッションの片づけと同じ）
		attrs := []any{slog.Int("expired", c.expired), slog.Int("paid", c.paid), slog.Int64("purged", c.purged), slog.Int64("unbound", c.unbound), slog.Int64("events", c.events), slog.Int("failed", c.failed)}
		if c.failed > 0 {
			f.logger.Warn("shop sweep", append(attrs, failureAttrs(c.firstErr)...)...)
		} else {
			f.logger.Info("shop sweep", attrs...)
		}
	}
	return errors.Join(unlinkErr, purgeErr, eventsErr, sweepErr)
}

// purgeOrders は、保持の日数を設定したときだけ、過ぎた注文を消し、消した数を返します（J-4）。消すと戻せないので、起動の時の回では消さず、
// 日数と対象の件数を記録に出します。打ち間違えた日数や、進んだ時計に、消える前に気づけるようにするためです（Q-81）。
// 不変条件: SHOP-INV-48、SHOP-INV-49
func (f *Feature) purgeOrders(ctx context.Context, now int64) (int64, error) {
	days := f.cfg.RetentionDays
	if days <= 0 {
		return 0, nil
	}
	before := now - days*24*3600
	if f.retentionNoticed {
		return f.store.PurgeOrders(ctx, before, purgeRows)
	}
	due, err := f.store.CountDueOrders(ctx, before)
	if err != nil {
		return 0, err
	}
	f.retentionNoticed = true
	level := slog.LevelInfo
	if due > 0 {
		level = slog.LevelWarn
	}
	f.logger.Log(ctx, level, "shop retention", slog.Int64("days", days), slog.Int64("due", due))
	return 0, nil
}

// sweepOverdue は、期限を過ぎた決済待ちの注文を1件ずつ Stripe に照会し、期限切れなら消し、支払われていれば通知の受け口と同じ反映をします
// （通知が届かなかったときの備え）。Stripe に決済の画面が無ければ、期限から3日で消します（鍵を替えた後に残り、そのブラウザが決済へ
// 進めなくなるため）。どれとも読めないものは残します。返すのは DB の失敗だけです。
// 不変条件: SHOP-INV-26
func (f *Feature) sweepOverdue(ctx context.Context, now int64, c *sweepCount) error {
	orders, err := f.store.OverduePending(ctx, now, sweepQueries)
	if err != nil {
		c.fail(err)
		return err
	}
	limit := f.sweepDeadline
	if limit <= 0 {
		limit = sweepDeadline
	}
	// 期限は照会にだけ掛ける。読めた結果の保存は、期限が来ても終わらせる
	asking, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var dbErrs []error
	for _, o := range orders {
		id := o.sessionID
		if asking.Err() != nil {
			break
		}
		s, err := f.stripe.readPayment(asking, id)
		via := ""
		if err == nil && s.Status == "expired" {
			via = viaSweep
		} else if sessionMissing(err) && now-o.expiresAt >= missingKeepSeconds {
			via = viaMissing
		}
		switch {
		case err == nil && s.PaymentStatus == "paid":
			if err := f.applyPaid(ctx, nil, "", s, now); err != nil {
				c.fail(err)
				dbErrs = append(dbErrs, err)
			} else {
				c.paid++
			}
			continue
		case via != "":
			removed, err := f.applyExpired(ctx, nil, "", id, via, now)
			if err != nil {
				c.fail(err)
				dbErrs = append(dbErrs, err)
			} else if removed {
				c.expired++
			}
			continue
		case err == nil:
			err = &stripeError{Kind: kindUnexpected} // 期限を過ぎたのに、終わっていないか、終わったのに未払い
		}
		c.fail(err)
		if err := f.store.PostponePending(ctx, id, now); err != nil {
			dbErrs = append(dbErrs, err)
		}
		var se *stripeError
		if errors.As(err, &se) && sharedFailure(se.Kind) {
			break
		}
	}
	return errors.Join(dbErrs...)
}

// sessionMissing は、Stripe が「その決済の画面は無い」と答えたか（404 で、コードが resource_missing）です。ほかの 404 は含めません。
func sessionMissing(err error) bool {
	var se *stripeError
	return errors.As(err, &se) && se.Status == http.StatusNotFound && se.Code == "resource_missing"
}

// sharedFailure は、残りの注文でも同じになる失敗（鍵の誤り、回数の制限、届かない、時間切れ）かです。その回の照会をやめ、次の回に回します。
// 起動時の片づけは待ち受けの前に走るので、時間切れを注文の数だけ待たないためでもあります。
func sharedFailure(kind string) bool {
	switch kind {
	case kindAuth, kindRateLimited, kindNetwork, kindTimeout:
		return true
	}
	return false
}
