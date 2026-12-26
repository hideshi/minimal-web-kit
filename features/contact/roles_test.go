package contact

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"minimal-web-kit/features/auth/authtest"
)

// 受信箱を開ける役割が、CONTACT_ROLES の値のとおりであること。閲覧・状態・メモは設定で開いた役割だけ、
// 削除はどの設定でもシステム管理者だけで、できない役割には導線も出さない。拒否したときは中身を見せず、何も変えない。
// 書き込みは、その役割の有効なCSRFトークンで送る（CSRFの検査で先に止まると、権限を確かめられないため）。
// 不変条件: CONTACT-INV-3, CONTACT-INV-16
// ユースケース: UC-CONTACT-2, UC-CONTACT-3
func TestAdmin_Roles(t *testing.T) {
	const (
		inboxLink  = `href="/admin/contact"`
		spamLink   = `href="/admin/contact/spam/delete"`
		bodyCanary = "本文カナリア"
	)
	for _, c := range []struct {
		setting, role string
		open          bool // 受信箱を開けるか
	}{
		{"", "admin", true}, {"", "site_admin", false}, {"", "user", false},
		{"admin", "admin", true}, {"admin", "site_admin", false}, {"admin", "user", false},
		{"admin,site_admin", "admin", true}, {"admin,site_admin", "site_admin", true}, {"admin,site_admin", "user", false},
	} {
		t.Run("roles="+c.setting+"/"+c.role, func(t *testing.T) {
			f, routes, core, _, clock := setupRoles(t, c.setting)
			who := authtest.NewSessionWithRole(t, core.DB(), c.role)
			id := addRow(t, core.DB(), statusUnread, *clock, *clock)
			spam := addRow(t, core.DB(), statusSpam, *clock, *clock)
			if _, err := core.DB().Exec("UPDATE contact_messages SET body = ?", bodyCanary); err != nil {
				t.Fatal(err)
			}
			path := "/admin/contact/" + itoa(id)
			deletePath := path + "/delete"

			home := adminRequest(routes, http.MethodGet, "/admin/passkeys", who, nil)
			if home.Code != http.StatusOK || strings.Contains(home.Body.String(), inboxLink) != c.open {
				t.Errorf("nav: %d, want the inbox link: %v", home.Code, c.open)
			}
			for _, p := range []string{"/admin/contact", "/admin/contact/all", path} {
				w := adminRequest(routes, http.MethodGet, p, who, nil)
				want := http.StatusForbidden
				if c.open {
					want = http.StatusOK
				}
				if w.Code != want || strings.Contains(w.Body.String(), bodyCanary) != c.open {
					t.Errorf("GET %s: %d, want %d", p, w.Code, want)
				}
				link := spamLink
				if p == path {
					link = `href="` + deletePath + `"`
				}
				if strings.Contains(w.Body.String(), link) != (c.role == "admin") {
					t.Errorf("GET %s: the delete link is wrong for %s", p, c.role)
				}
				if w := adminRequest(routes, http.MethodGet, p, nil, nil); w.Code != http.StatusSeeOther {
					t.Errorf("anonymous GET %s: %d", p, w.Code)
				}
			}

			token := authtest.CSRFToken(t, routes, "/admin/passkeys", who)
			post := func(p, name, value string) int {
				return adminRequest(routes, http.MethodPost, p, who, url.Values{name: {value}, "csrf_token": {token}}).Code
			}
			want, note, status := http.StatusForbidden, "", statusUnread
			if c.open {
				want, note, status = http.StatusSeeOther, "引き継ぎ", statusActive
			}
			if got := post(path+"/status", "status", statusActive); got != want {
				t.Errorf("status: %d, want %d", got, want)
			}
			if got := post(path+"/note", "note", "引き継ぎ"); got != want {
				t.Errorf("note: %d, want %d", got, want)
			}
			if m, err := f.store.Get(t.Context(), id); err != nil || m.Note != note || m.Status != status {
				t.Errorf("saved: status %q note %q %v", m.Status, m.Note, err)
			}

			page, action, left := http.StatusForbidden, http.StatusForbidden, 2
			if c.role == "admin" {
				page, action, left = http.StatusOK, http.StatusSeeOther, 0
			}
			for _, p := range []string{deletePath, "/admin/contact/spam/delete"} {
				if w := adminRequest(routes, http.MethodGet, p, who, nil); w.Code != page {
					t.Errorf("GET %s: %d, want %d", p, w.Code, page)
				}
				if got := post(p, "x", ""); got != action {
					t.Errorf("POST %s: %d, want %d", p, got, action)
				}
			}
			if got := count(t, core); got != left {
				t.Errorf("%d messages left, want %d (spam %d)", got, left, spam)
			}
		})
	}
}

// 決めた2つの値のほかなら、設定の名前を示して起動を止めること。
// 不変条件: CONTACT-INV-3
func TestLoadConfig_Roles(t *testing.T) {
	for _, v := range []string{"site_admin", "user", "admin,user", "admin, site_admin", "site_admin,admin", "all", "ADMIN"} {
		_, err := LoadConfig(func(k string) string {
			if k == "CONTACT_ROLES" {
				return v
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), "CONTACT_ROLES") {
			t.Errorf("CONTACT_ROLES=%q: %v, want an error naming the setting", v, err)
		}
	}
}
