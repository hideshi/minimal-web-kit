package shop

// 物販の管理画面の経路の登録と、画面の描き方・読み書きの誤りの応答の共通の部分。画面ごとの処理は shipping.go など。

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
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
	if name == "admin_order.html" && data["Scripts"] == true {
		// メールアドレスを出す注文の詳細だけ、コピーの部品（copy.js）を読み込むため自サイトのJSを許す。不変条件: SHOP-INV-88
		web.AllowScripts(w)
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
		// エラーの文は出さず、型の名前だけを出す（L-19。Q-85）
		f.logger.Error("shop admin failed", web.RequestIDAttr(w), slog.String("error_kind", fmt.Sprintf("%T", err)))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
	return false
}

// registerAdmin は、注文の管理と、在庫の一覧と、送料の設定の管理画面（受け取り方・送料区分・地域・地域の見本・送料の表）を登録します。送料の設定はシステム管理者とサイト管理者だけ（SHOP-INV-19）。
// 経路は文字列のリテラルで書く（管理画面の検査が、ソースに書いた経路と登録された経路を突き合わせる）。
func (f *Feature) registerAdmin(mux *web.IsolatedMux) {
	// 注文の管理は、設定（SHOP_ORDER_ROLES）で開くことにした役割だけ（SHOP-INV-31）
	mux.HandleFunc("GET /admin/shop/orders", f.orderPage(f.handleOrders))
	mux.HandleFunc("GET /admin/shop/orders/{id}", f.orderPage(f.handleOrder))
	mux.HandleFunc("GET /admin/shop/orders/{id}/edit", f.orderPage(f.handleEditOrder))
	mux.HandleFunc("POST /admin/shop/orders/{id}/edit", f.orderAction(f.handleSaveOrder))
	mux.HandleFunc("POST /admin/shop/orders/{id}/review", f.orderAction(f.handleClearReview))
	mux.HandleFunc("POST /admin/shop/orders/{id}/manual", f.orderAction(f.handleMarkManual))
	mux.HandleFunc("GET /admin/shop/orders/{id}/resend", f.orderPage(f.handleResendPage))
	mux.HandleFunc("POST /admin/shop/orders/{id}/resend", f.orderAction(f.handleResend))
	// 在庫の一覧も、商品を直せる役割（システム管理者とサイト管理者）だけ
	mux.HandleFunc("GET /admin/shop/stock", f.admin.Page(f.handleStock))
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
	mux.HandleFunc("GET /admin/shop/zones", f.admin.Page(f.handleZones))
	mux.HandleFunc("GET /admin/shop/zones/new", f.admin.Page(f.handleNewZone))
	mux.HandleFunc("POST /admin/shop/zones", f.admin.Form(f.handleSaveZone))
	mux.HandleFunc("GET /admin/shop/zones/{id}", f.admin.Page(f.handleZone))
	mux.HandleFunc("POST /admin/shop/zones/{id}", f.admin.Form(f.handleSaveZone))
	mux.HandleFunc("GET /admin/shop/zones/{id}/delete", f.admin.Page(f.handleZone))
	mux.HandleFunc("POST /admin/shop/zones/{id}/delete", f.admin.Form(f.handleDeleteZone))
	mux.HandleFunc("GET /admin/shop/zone-presets/{preset}", f.admin.Page(f.handlePresetConfirm))
	mux.HandleFunc("POST /admin/shop/zone-presets/{preset}", f.admin.Form(f.handleApplyPreset))
	mux.HandleFunc("GET /admin/shop/rates/{id}", f.admin.Page(f.handleRates))
	mux.HandleFunc("POST /admin/shop/rates/{id}", f.admin.Form(f.handleSaveRates))
}
