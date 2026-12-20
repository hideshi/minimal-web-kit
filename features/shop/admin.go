package shop

// 物販の管理画面の経路の登録と、画面の描き方・読み書きの誤りの応答の共通の部分。画面ごとの処理は shipping.go など。

import (
	"bytes"
	"errors"
	"net/http"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
)

func (f *Feature) adminData(s features.AdminSession, title string, r *http.Request) map[string]any {
	data := s.PageData(title, "/admin/shop/methods")
	data["Notice"] = settingsMessages.From(r)
	return data
}

func (f *Feature) renderAdmin(w http.ResponseWriter, status int, name string, data map[string]any) {
	var b bytes.Buffer
	if err := f.adminPages[name].ExecuteTemplate(&b, "layout", data); err != nil {
		f.logger.Error("shop render failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}

// result は、読み書きの誤りを応答にします。誤りが無ければ真です。
func (f *Feature) result(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case store.Busy(err):
		web.WriteBusy(w)
	case errors.Is(err, errNotFound):
		http.NotFound(w, r)
	default:
		f.logger.Error("shop settings failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
	return false
}

// registerAdmin は、送料の設定の管理画面を登録します。どれもシステム管理者とサイト管理者だけ（SHOP-INV-19）。
// 経路は文字列のリテラルで書く（管理画面の検査が、ソースに書いた経路と登録された経路を突き合わせる）。
func (f *Feature) registerAdmin(mux *web.IsolatedMux) {
	mux.HandleFunc("GET /admin/shop/methods", f.admin.Page(f.handleMethods))
	mux.HandleFunc("GET /admin/shop/methods/new", f.admin.Page(f.handleNewMethod))
	mux.HandleFunc("POST /admin/shop/methods", f.admin.Form(f.handleSaveMethod))
	mux.HandleFunc("GET /admin/shop/methods/{id}", f.admin.Page(f.handleMethod))
	mux.HandleFunc("POST /admin/shop/methods/{id}", f.admin.Form(f.handleSaveMethod))
	mux.HandleFunc("GET /admin/shop/methods/{id}/delete", f.admin.Page(f.handleMethod))
	mux.HandleFunc("POST /admin/shop/methods/{id}/delete", f.admin.Form(f.handleDeleteMethod))
	mux.HandleFunc("GET /admin/shop/classes", f.admin.Page(f.handleClasses))
	mux.HandleFunc("POST /admin/shop/classes", f.admin.Form(f.handleSaveClass))
	mux.HandleFunc("GET /admin/shop/classes/{id}", f.admin.Page(f.handleClass))
	mux.HandleFunc("POST /admin/shop/classes/{id}", f.admin.Form(f.handleSaveClass))
	mux.HandleFunc("GET /admin/shop/classes/{id}/delete", f.admin.Page(f.handleClass))
	mux.HandleFunc("POST /admin/shop/classes/{id}/delete", f.admin.Form(f.handleDeleteClass))
}
