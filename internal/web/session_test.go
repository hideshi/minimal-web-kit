package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"minimal-web-kit/internal/store"
)

func sessionCookies(w *httptest.ResponseRecorder) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookieName {
			out = append(out, c)
		}
	}
	return out
}

// TestSessionCookie_ExtendedOnUse は、セッションを照合した応答で、同じ値の Cookie の期限が30日に延び、属性は発行の時と同じなことを
// 確かめます。サーバーの側の期限（最後の利用から30日）と合わせるためです。
func TestSessionCookie_ExtendedOnUse(t *testing.T) {
	for _, secure := range []bool{false, true} {
		s := store.NewMemoryStore()
		sm := NewSessionManager(s, secure)
		seed := httptest.NewRecorder()
		if _, _, err := sm.EnsureSession(seed, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
			t.Fatal(err)
		}
		issued := sessionCookies(seed)
		if len(issued) != 1 || issued[0].MaxAge != store.MaxSessionAgeSec {
			t.Fatalf("issued %v", issued)
		}
		h := sm.ResolveOwner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 既にあるセッションを使う画面でも、Cookie は1つだけ
			if _, _, err := sm.EnsureSession(w, r); err != nil {
				t.Error(err)
			}
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: issued[0].Value})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		got := sessionCookies(w)
		if len(got) != 1 || got[0].Raw != issued[0].Raw {
			t.Errorf("secure %v: %v, want %q again", secure, got, issued[0].Raw)
		}
	}
}

// TestSessionCookie_NotIssuedByLooking は、Cookie が無い要求には発行せず、知らない Cookie は延ばさずに消すことを確かめます。
func TestSessionCookie_NotIssuedByLooking(t *testing.T) {
	sm := NewSessionManager(store.NewMemoryStore(), false)
	h := sm.ResolveOwner(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if len(w.Header().Values("Set-Cookie")) != 0 {
		t.Errorf("a cookie without a session: %v", w.Header().Values("Set-Cookie"))
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "unknown"})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if got := sessionCookies(w); len(got) != 1 || got[0].Value != "" || got[0].MaxAge >= 0 {
		t.Errorf("an unknown session: %v, want one deletion", got)
	}
}

// TestSessionCookie_DeletedOnce は、セッションを破棄した応答が、延ばす Cookie を残さず、消す Cookie だけを返すことを確かめます。
func TestSessionCookie_DeletedOnce(t *testing.T) {
	s := store.NewMemoryStore()
	sm := NewSessionManager(s, false)
	seed := httptest.NewRecorder()
	_, csrf, err := sm.EnsureSession(seed, httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	token := sessionCookies(seed)[0].Value
	handler, err := NewHandler(s, sm, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/account/delete-all", strings.NewReader(url.Values{"csrf_token": {csrf}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	w := httptest.NewRecorder()
	handler.Routes(nil, nil).ServeHTTP(w, req)
	if got := sessionCookies(w); w.Code != http.StatusSeeOther || len(got) != 1 || got[0].Value != "" || got[0].MaxAge >= 0 {
		t.Errorf("%d %v, want one deletion", w.Code, got)
	}
	h := sha256.Sum256([]byte(token))
	if _, err := s.GetSessionOwner(context.Background(), hex.EncodeToString(h[:])); err == nil {
		t.Error("the session is left")
	}
}
