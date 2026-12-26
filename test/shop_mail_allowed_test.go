package test

import (
	"strings"
	"testing"
	"time"
)

// TestShopMail_OnlyToAllowedAddresses は、送ってよい宛先を設定したら、ほかの宛先には送信サービスへつながずに送らず、
// 失敗にも送り直しにもしないことを確かめます（TC-287）。
// 不変条件: SHOP-INV-91
func TestShopMail_OnlyToAllowedAddresses(t *testing.T) {
	const withheld = "送っていません（テスト用の設定で、送る宛先を限っているため）"
	for name, c := range map[string]struct {
		allowed string
		sent    bool
	}{
		"not listed":     {"owner@example.test, client@example.test", false},
		"part of a name": {"x" + mailTo, false},
		"listed":         {"owner@example.test, " + strings.ToUpper(mailTo), true},
		"not set":        {"", true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMailShop(t, map[string]string{"SHOP_MAIL_ALLOWED_TO": c.allowed, "SHOP_SHIPMENT_MAIL": "on"}, nil)
			id := e.seedOrder(orderSeed{number: "T-LIST", status: "shipped", mail: "waiting"})
			e.exec(`UPDATE shop_orders SET consent = 1 WHERE id = ?`, id)
			e.exec(`INSERT INTO shop_mails (order_id, kind, status, next_at, created_at, updated_at) VALUES (?, 'shipment', 'waiting', 0, 0, 0)`, id)
			e.runOnce()
			e.now = e.now.Add(48 * time.Hour)
			e.runOnce()
			admin := e.session("admin")
			body, list := e.page(admin, orderDetailPath(id)), e.page(admin, ordersPath)
			mustNotContain(t, body, acceptanceFailed, shipmentFailed, markManualButton)
			mustNotContain(t, list, listFailedMark)
			if n := len(e.logLines("shop mail failed")); n != 0 {
				t.Errorf("L-10 has %d lines, want 0", n)
			}
			mustNotContain(t, e.run.logs.String(), "@example.test", "@EXAMPLE.TEST")
			if n := e.count(`SELECT count(*) FROM shop_orders WHERE id = ? AND status = 'shipped'`, id); n != 1 {
				t.Error("the order's status changed")
			}
			if c.sent {
				e.wantStatus(id, "acceptance", "sent", 1)
				e.wantStatus(id, "shipment", "sent", 1)
				if e.mail.count() != 2 {
					t.Errorf("sent %d mails, want 2", e.mail.count())
				}
				mustNotContain(t, body, withheld)
				return
			}
			for _, kind := range []string{"acceptance", "shipment"} {
				if r := e.row(id, kind); r.status != "cancelled" || r.failure != "restricted" || r.attempts != 1 || r.lease != nil {
					t.Errorf("%s = %+v", kind, r)
				}
			}
			if e.mail.count() != 0 {
				t.Errorf("sent %d mails, want 0", e.mail.count())
			}
			if n := strings.Count(body, withheld); n != 2 {
				t.Errorf("the reason is shown %d times, want 2", n)
			}
			if n := len(e.logLines("shop mail withheld")); n != 2 {
				t.Errorf("L-23 has %d lines, want 2", n)
			}
		})
	}
}

// TestShopMail_AllowedAddressesSetting は、宛先の一覧の形が違えば起動せず、正しければ値を出さずに警告することを確かめます（TC-288）。
// 不変条件: SHOP-INV-91
func TestShopMail_AllowedAddressesSetting(t *testing.T) {
	start := func(value string) (string, error) {
		_, logs, err := startShop(t, shopStart{env: map[string]string{"SHOP_ACCEPTANCE_MAIL": "all", "SHOP_MAIL_ALLOWED_TO": value}})
		return logs, err
	}
	for _, value := range []string{",", "a@canary.test,", "見本 <a@canary.test>", "canary", "a@canary.test b@canary.test"} {
		logs, err := start(value)
		if err == nil || !strings.Contains(err.Error(), "config_invalid: SHOP_MAIL_ALLOWED_TO ") {
			t.Errorf("%q: err = %v", value, err)
			continue
		}
		mustNotContain(t, err.Error()+logs, "canary")
	}
	for value, warns := range map[string]bool{"a@canary.test, b@canary.test": true, "": false, "  ": false} {
		logs, err := start(value)
		if err != nil {
			t.Errorf("%q: %v", value, err)
		}
		if got := strings.Contains(logs, "setting=SHOP_MAIL_ALLOWED_TO"); got != warns {
			t.Errorf("%q: warned = %v, want %v", value, got, warns)
		}
		mustNotContain(t, logs, "canary")
	}
}
