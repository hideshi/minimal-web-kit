package pages

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
	"minimal-web-kit/internal/web/richtext"
)

var adminPageNames = []string{"admin_pages.html", "admin_page_form.html", "admin_page_delete.html"}

var messages = notice.Messages{"created": "作成しました。", "saved": "変更を保存しました。", "published": "公開しました。", "released": "変更を保存しました。公開日時を過ぎているため、公開ページに出ています。", "scheduled": "公開を予約しました。公開日時から公開ページに出ます。", "unpublished": "下書きに戻しました。", "deleted": "削除しました。", "refetch": "リンク先のプレビューの取り直しを始めました。少し待ってから画面を開き直してください。"}

var fieldErrors = form.FieldErrors{
	"slug":            "URLは、英小文字・数字・ハイフンで2〜40文字にしてください（ハイフンで始めたり終えたりはできません）。",
	"slug_reserved":   "このURLは、サイトの他の機能が使っているため使えません。別のURLにしてください。",
	"slug_taken":      "このURLは、他のページが使っています。別のURLにしてください。",
	"title":           "タイトルは1〜200文字で、改行を含めずに入力してください。",
	"body":            "本文は5万文字以内で入力してください。",
	"body_limit":      "表か画像が多すぎるか、見出しより列の多い行があります。表は20列・200行まで、行の列は見出しの列以下、画像は100個までにしてください。",
	"body_image":      "本文の画像が見つかりません。削除された画像の行を直してください。",
	"nav_order":       "ナビに出す順は、0〜999の数字で入力してください（ナビに出さない場合は空にします）。",
	"publish_at":      "公開日時の形式が正しくありません。日付と時刻を選び直してください。",
	"publish_at_live": "公開中のページの公開日時を未来にはできません。先に「非公開（下書き）に戻す」を押してから、日時を保存してください。",
}

// SetAdmin は管理者認証を受け取り、管理画面のテンプレートを解析します。
func (f *Feature) SetAdmin(admin features.Admin) error {
	pages, err := web.ParsePages(admin.Layout(), viewsFS, adminPageNames...)
	if err != nil {
		return err
	}
	f.admin, f.adminPages = admin, pages
	return nil
}

// AdminNavLinks は管理画面のナビに「固定ページの管理」を加えます（システム管理者とサイト管理者）。
func (f *Feature) AdminNavLinks() []web.NavLink {
	return []web.NavLink{{Label: "固定ページの管理", Href: "/admin/pages"}}
}

// registerAdmin は管理画面の経路を登録します（PAGES-INV-4）。経路は文字列のリテラルで書く。
func (f *Feature) registerAdmin(mux *web.IsolatedMux) {
	mux.HandleFunc("GET /admin/pages", f.admin.Page(f.handleList))
	mux.HandleFunc("GET /admin/pages/new", f.admin.Page(f.handleNew))
	mux.HandleFunc("POST /admin/pages", f.admin.Form(f.handleSave))
	mux.HandleFunc("POST /admin/pages/preview", f.admin.Form(f.handlePreview))
	mux.HandleFunc("GET /admin/pages/{id}", f.admin.Page(f.handleEdit))
	mux.HandleFunc("POST /admin/pages/{id}", f.admin.Form(f.handleSave))
	mux.HandleFunc("POST /admin/pages/{id}/publish", f.admin.Form(f.handlePublish(true)))
	mux.HandleFunc("POST /admin/pages/{id}/unpublish", f.admin.Form(f.handlePublish(false)))
	mux.HandleFunc("POST /admin/pages/{id}/previews/refetch", f.admin.Form(f.handleRefetch))
	mux.HandleFunc("GET /admin/pages/{id}/delete", f.admin.Page(f.handleDeletePage))
	mux.HandleFunc("POST /admin/pages/{id}/delete", f.admin.Form(f.handleDelete))
}

func (f *Feature) renderAdmin(w http.ResponseWriter, status int, name string, data map[string]any) {
	var buf bytes.Buffer
	if err := f.adminPages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		f.logger.Error("pages render admin failed")
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (f *Feature) failed(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotFound):
		http.NotFound(w, r)
	case store.Busy(err):
		web.WriteBusy(w)
	default:
		f.logger.Error("pages admin failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
	return true
}

func (f *Feature) handleList(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	list, err := f.store.List(r.Context())
	if f.failed(w, r, err) {
		return
	}
	data := s.PageData("固定ページの管理", "/admin/pages")
	data["Pages"] = list
	data["Now"] = f.now()
	data["Notice"] = messages.From(r)
	f.renderAdmin(w, http.StatusOK, "admin_pages.html", data)
}

// pageForm は作成・編集の画面の入力と、欄のエラーです。
type pageForm struct {
	Input
	Invalid string
	// Warnings は、本文の部品についての書く人への警告です（無いカテゴリ、お問い合わせの行き先が無い、重なる飛び先等）
	Warnings []string
}

func (v pageForm) err(names ...string) string { return fieldErrors.For(v.Invalid, names...) }

func (v pageForm) Fields() []form.Field {
	return []form.Field{
		{ID: "page-title", Name: "title", Label: "タイトル", Value: v.Title, Required: true, MaxLength: maxTitleRunes, Error: v.err("title"), Hint: "1〜200文字、改行なし。ページの見出しになります。"},
		{ID: "page-slug", Name: "slug", Label: "URL", Value: v.Slug, Required: true, MaxLength: 40, Error: v.err("slug", "slug_reserved", "slug_taken"),
			Hint: "/ の後ろの部分（例: about → /about）。英小文字・数字・ハイフンで2〜40文字。公開中に変えると、前のURLは見られなくなります。"},
		{ID: "page-body", Name: "body", Label: "本文", Value: v.Body, Rows: 16, Error: v.err("body", "body_limit", "body_image"),
			Hint: "5万文字以内。書き方は下の「本文の書き方」を参照。公開する文章なので、個人情報は書かないでください。"},
		{ID: "page-nav-order", Name: "nav_order", Label: "ナビに出す順", Optional: true, Value: v.NavOrder, MaxLength: 3, Error: v.err("nav_order"),
			Hint: "0〜999。小さい順にサイトのナビに並びます。空ならナビに出しません。公開中のページだけが出ます。"},
		{ID: "page-publish-at", Name: "publish_at", Label: "公開日時", Optional: true, Type: "datetime-local", Value: v.PublishAt, Error: v.err("publish_at", "publish_at_live"),
			Hint: "決めた時刻に公開したいときに使います。未来の日時を入れて保存してから「公開を予約する」を押すと、その日時から公開されます。空欄で保存しても、今の日時は変わりません。予約中に過去の日時を保存すると、すぐ公開されます。日時を消すには「予約を取り消す（下書きに戻す）」を使います。時刻はサーバーのタイムゾーンです。"},
	}
}

func readInput(r *http.Request) Input {
	return Input{Slug: r.PostForm.Get("slug"), Title: r.PostForm.Get("title"), Body: r.PostForm.Get("body"), NavOrder: r.PostForm.Get("nav_order"), PublishAt: r.PostForm.Get("publish_at")}
}

// formPage は作成・編集の画面を描きます。preview があれば、フォームの上にプレビューを出します。
func (f *Feature) formPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, p Page, v pageForm, status int, preview *richtext.Doc) {
	title := "固定ページの編集"
	if p.ID == 0 {
		title = "固定ページの作成"
	}
	data := s.PageData(title, "/admin/pages")
	data["Page"] = p
	data["Form"] = v
	data["Now"] = f.now()
	data["IsHome"] = f.isHome(p.Slug) || (v.Slug != "" && f.isHome(v.Slug))
	data["Preview"] = preview
	data["Notice"] = messages.From(r)
	if p.ID != 0 {
		previews, err := f.store.Previews(r.Context(), p.ID)
		if f.failed(w, r, err) {
			return
		}
		data["Previews"] = previews
	}
	if f.media.Enabled() {
		number, _ := form.Int(r.PostForm.Get("media_page"), 1, 1, 10000)
		images, err := f.media.Page(r.Context(), number, "")
		if f.failed(w, r, err) {
			return
		}
		data["MediaPage"] = images
		data["MediaPager"] = form.ImageChoices{PageName: "media_page", FormAction: "/admin/pages/preview", Prev: images.Prev, Next: images.Next}
	}
	if status == http.StatusBadRequest && v.Invalid == "" {
		data["Error"] = "入力を確認してください。"
	}
	f.renderAdmin(w, status, "admin_page_form.html", data)
}

func (f *Feature) handleNew(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.formPage(w, r, s, Page{}, pageForm{}, http.StatusOK, nil)
}

func (f *Feature) handleEdit(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	p, err := f.store.Get(r.Context(), id)
	if f.failed(w, r, err) {
		return
	}
	in := Input{Slug: p.Slug, Title: p.Title, Body: p.Body, PublishAt: form.FormatLocalDateTime(p.PublishAt)}
	if p.NavOrder != nil {
		in.NavOrder = strconv.Itoa(*p.NavOrder)
	}
	f.formPage(w, r, s, p, pageForm{Input: in, Warnings: f.bodyWarnings(r.Context(), p.Body)}, http.StatusOK, nil)
}

// handleSave は作成・更新します。プレビューのボタン（formaction）は handlePreview に送られます。
func (f *Feature) handleSave(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	var p Page
	if r.PathValue("id") != "" {
		id, ok := web.PathID(w, r, "id")
		if !ok {
			return
		}
		var err error
		if p, err = f.store.Get(r.Context(), id); f.failed(w, r, err) {
			return
		}
	}
	in := readInput(r)
	id, err := f.save(r.Context(), p.ID, in, requestRetry())
	var invalid InputError
	if errors.As(err, &invalid) {
		f.formPage(w, r, s, p, pageForm{Input: in, Invalid: invalid.Field}, http.StatusBadRequest, nil)
		return
	}
	if f.failed(w, r, err) {
		return
	}
	f.logger.Info("pages page saved", slog.Int64("page_id", id))
	key := "saved"
	if p.ID == 0 {
		key = "created"
	} else if now := f.now(); p.Scheduled(now) {
		if after, err := f.store.Get(r.Context(), id); err == nil && after.Live(now) {
			key = "released"
		}
	}
	notice.Redirect(w, r, "/admin/pages/"+strconv.FormatInt(id, 10), key)
}

// handlePreview は、保存せずに本文を描いて、入力を残したフォームと一緒に返します（PAGES-INV-9）。
func (f *Feature) handlePreview(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	in := readInput(r)
	var p Page
	if raw := r.PostForm.Get("id"); raw != "" {
		id, ok := form.ID(raw)
		if !ok {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		var err error
		if p, err = f.store.Get(r.Context(), id); f.failed(w, r, err) {
			return
		}
	}
	if file := r.PostForm.Get("insert_media"); file != "" {
		images, err := f.media.Images(r.Context(), []string{file})
		if f.failed(w, r, err) {
			return
		}
		img, ok := images[file]
		if !ok {
			f.formPage(w, r, s, p, pageForm{Input: in, Invalid: "body_image"}, http.StatusBadRequest, nil)
			return
		}
		in.Body = appendImage(in.Body, richtext.ImageLine(img.Alt, file))
	}
	n, err := normalize(in, f.taken)
	if err != nil {
		// 画像を選んでいる途中は、入力の途中のことがあるので、誤りとして扱わずに描き直す
		if r.PostForm.Get("media_page") != "" || r.PostForm.Get("insert_media") != "" {
			f.formPage(w, r, s, p, pageForm{Input: in}, http.StatusOK, nil)
			return
		}
		var invalid InputError
		errors.As(err, &invalid)
		f.formPage(w, r, s, p, pageForm{Input: in, Invalid: invalid.Field}, http.StatusBadRequest, nil)
		return
	}
	doc, _ := richtext.ParseForPages(n.body)
	if doc.Hero != nil {
		doc.Hero.Title = in.Title
	}
	if f.failed(w, r, f.resolveImages(r.Context(), &doc, true)) {
		return
	}
	warnings := f.resolveParts(r.Context(), &doc, p.ID, true)
	f.formPage(w, r, s, p, pageForm{Input: in, Warnings: warnings}, http.StatusOK, &doc)
}

// appendImage は、本文の末尾に画像の行を足します。見やすさのため、前に空行を1つ置きます。
func appendImage(body, line string) string {
	if body == "" {
		return line + "\n"
	}
	return strings.TrimRight(body, "\r\n") + "\n\n" + line + "\n"
}

func (f *Feature) handlePublish(published bool) func(http.ResponseWriter, *http.Request, features.AdminSession) {
	return func(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
		id, ok := web.PathID(w, r, "id")
		if !ok {
			return
		}
		if f.failed(w, r, f.setPublished(r.Context(), id, published)) {
			return
		}
		key := "unpublished"
		if published {
			key = "published"
			if p, err := f.store.Get(r.Context(), id); err == nil && p.Scheduled(f.now()) {
				key = "scheduled"
			}
		}
		f.logger.Info("pages publication changed", slog.Int64("page_id", id))
		notice.Redirect(w, r, "/admin/pages/"+strconv.FormatInt(id, 10), key)
	}
}

func (f *Feature) handleDeletePage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	p, err := f.store.Get(r.Context(), id)
	if f.failed(w, r, err) {
		return
	}
	data := s.PageData("固定ページの削除", "/admin/pages")
	data["Page"] = p
	f.renderAdmin(w, http.StatusOK, "admin_page_delete.html", data)
}

func (f *Feature) handleDelete(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	if f.failed(w, r, f.store.Delete(r.Context(), id)) {
		return
	}
	f.afterChange(r.Context())
	f.logger.Info("pages page deleted", slog.Int64("page_id", id))
	notice.Redirect(w, r, "/admin/pages", "deleted")
}

// handleRefetch は、ページの全部のリンクのプレビューの取得を頼みます（取りに行くのは裏のワーカー。PAGES-INV-22）。
func (f *Feature) handleRefetch(w http.ResponseWriter, r *http.Request, _ features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := f.store.Get(r.Context(), id); f.failed(w, r, err) {
		return
	}
	if _, err := f.store.RequestAll(r.Context(), id); f.failed(w, r, err) {
		return
	}
	f.wake()
	notice.Redirect(w, r, "/admin/pages/"+strconv.FormatInt(id, 10), "refetch")
}

// save は、ページを保存してナビを更新します。管理画面以外の経路も、これを通します（PAGES-INV-6）。
// policy は、リンクのプレビューの取得をどの行について頼むかで、保存と同じトランザクションで記録します（PAGES-INV-22）。
// 合図はコミットの後に送ります。
func (f *Feature) save(ctx context.Context, id int64, in Input, policy requestPolicy) (int64, error) {
	saved, err := f.store.savePolicy(ctx, id, in, f.taken, policy)
	if err != nil {
		return saved, err
	}
	f.wake()
	f.afterChange(ctx)
	return saved, nil
}

// setPublished は、公開状態を変えてナビを更新します。管理画面以外の経路も、これを通します（PAGES-INV-6）。
func (f *Feature) setPublished(ctx context.Context, id int64, published bool) error {
	if err := f.store.SetPublished(ctx, id, published); err != nil {
		return err
	}
	f.afterChange(ctx)
	return nil
}

// afterChange は、ナビのスナップショットを作り直します。変更はコミット済みなので、利用者が接続を切っても続けます。
// 失敗したら、非公開にしたページのリンクを残さないよう、固定ページのリンクをナビから外します（PAGES-INV-6）。
// 定期のGC（Purge）か、次の変更で戻ります。
func (f *Feature) afterChange(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	f.rebuildMu.Lock()
	defer f.rebuildMu.Unlock()
	if err := f.refreshNav(ctx); err != nil {
		f.mu.Lock()
		f.nav = nil
		f.mu.Unlock()
		f.logger.Error("pages nav refresh failed")
	}
}
