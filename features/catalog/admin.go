package catalog

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/form"
	"minimal-web-kit/internal/web/notice"
	"minimal-web-kit/internal/web/page"
)

var messages = notice.Messages{"saved": "変更を保存しました。", "published": "公開しました。", "released": "変更を保存しました。公開日時を過ぎているため、公開ページに出ています。", "scheduled": "公開を予約しました。公開日時から公開ページに出ます。", "unpublished": "下書きに戻しました。", "deleted": "削除しました。"}

// itemErrors は、項目の入力の誤りの文言。欄のエラーはその欄に、タグの数・存在はタグ選択の部品にエラーの場所が無いため画面全体に出す。
var itemErrors = form.FieldErrors{
	"title":           "タイトルは1〜200文字で、改行を含めずに入力してください。",
	"body":            "本文は5万文字以内で入力してください。",
	"category":        "選んだカテゴリが見つかりません。選び直してください。",
	"new_tags":        "新規タグの名前は、1行に1つ、各50文字以内で入力してください。",
	"cover":           "選んだ画像が見つかりません。選び直してください。",
	"tags":            "タグは、新規タグを含めて合計20個までです。選んだタグが削除されていた場合は、選び直してください。",
	"publish_at":      "公開日時の形式が正しくありません。日付と時刻を選び直してください。",
	"publish_at_live": "公開中の項目の公開日時を未来にはできません。先に「非公開（下書き）に戻す」を押してから、日時を保存してください。",
}

type itemForm struct {
	Title, Body, Category, NewTags string
	PublishAt                      string // 公開日時（datetime-local の値）
	Cover                          string // 代表画像のファイル名
	Tags                           []int64
	Invalid                        string // 誤りのある欄（InputError.Field）
	// Posted は送られた値です。nil なら保存済みの値を描きます（拡張の欄の組に渡す）。
	Posted url.Values
	// ExtensionError は、拡張の欄の誤りです。
	ExtensionError *features.CatalogFieldError
}

func (itemForm) LogValue() slog.Value { return slog.StringValue("[catalog form]") }

// publishAtHint は、公開日時の欄の説明です。公開のボタンは保存済みの日時に従います。
const publishAtHint = "決めた時刻に公開したいときに使います。未来の日時を入れて保存してから「公開を予約する」を押すと、その日時から公開されます。空欄で保存しても、今の日時は変わりません。予約中に過去の日時を保存すると、すぐ公開されます。日時を消すには「予約を取り消す（下書きに戻す）」を使います。時刻はサーバーのタイムゾーンです。"

func (v itemForm) fieldError(name string) string { return itemErrors.For(v.Invalid, name) }
func (v itemForm) Fields() []form.Field {
	return []form.Field{
		{ID: "item-title", Name: "title", Label: "タイトル", Value: v.Title, Required: true, MaxLength: 200, Error: v.fieldError("title"), Hint: "1〜200文字、改行なし。"},
		{ID: "item-body", Name: "body", Label: "本文", Value: v.Body, Rows: 12, Error: v.fieldError("body"), Hint: "5万文字以内のプレーンテキスト。空行で段落を分けます。リンクは [文字](URL) と書きます（URLは https:// か / で始まるサイト内のパス）。記号の [ を文字として書くときは \\[ と書きます。HTMLは文字として表示されます。個人情報は書かないでください。"},
		{ID: "item-publish-at", Name: "publish_at", Label: "公開日時", Optional: true, Type: "datetime-local", Value: v.PublishAt, Error: v.fieldError("publish_at") + v.fieldError("publish_at_live"), Hint: publishAtHint},
	}
}

// categoryField は、項目のカテゴリの選択欄。
func (v itemForm) categoryField(categories []Classification) form.Field {
	field := form.Field{ID: "item-category", Name: "category", Label: "カテゴリ", Error: v.fieldError("category"), Options: []form.Option{{Value: "", Label: "未分類"}}}
	for _, c := range categories {
		id := idString(c.ID)
		field.Options = append(field.Options, form.Option{Value: id, Label: c.Name, Selected: id == v.Category})
	}
	return field
}

// newTagsField は、新規タグの入力欄。
func (v itemForm) newTagsField() form.Field {
	return form.Field{ID: "item-new-tags", Name: "new_tags", Label: "新規タグとして追加する名前", Optional: true, Value: v.NewTags, Rows: 3, Error: v.fieldError("new_tags"), Hint: "1行に1つ、各50文字以内。項目の保存と同時に追加します。同名のタグがある場合はそれを使います。個人情報は書かないでください。"}
}
func readInput(r *http.Request) (itemForm, Input, error) {
	v := itemForm{Title: r.PostForm.Get("title"), Body: r.PostForm.Get("body"), Category: r.PostForm.Get("category"), NewTags: r.PostForm.Get("new_tags")}
	v.Cover = r.PostForm.Get("cover")
	v.PublishAt = r.PostForm.Get("publish_at")
	in := Input{Title: v.Title, Body: v.Body, Cover: v.Cover}
	at, ok := form.ParseLocalDateTime(v.PublishAt)
	if !ok {
		return v, in, InputError{"publish_at"}
	}
	in.PublishAt = at
	if len(r.PostForm["tag"]) > 20 {
		return v, in, InputError{"tags"}
	}
	if v.Category != "" {
		id, ok := form.ID(v.Category)
		if !ok {
			return v, in, InputError{"category"}
		}
		in.CategoryID = id
	}
	for _, raw := range r.PostForm["tag"] {
		id, ok := form.ID(raw)
		if !ok {
			return v, in, InputError{"tags"}
		}
		v.Tags = append(v.Tags, id)
	}
	in.TagIDs = v.Tags
	if strings.TrimSpace(v.NewTags) != "" {
		for _, name := range strings.Split(strings.ReplaceAll(v.NewTags, "\r\n", "\n"), "\n") {
			if strings.TrimSpace(name) != "" {
				in.NewTags = append(in.NewTags, name)
			}
		}
	}
	return v, in, nil
}
func (f *Feature) adminData(s features.AdminSession, title string, r *http.Request) map[string]any {
	data := s.PageData(title, "/admin/catalog")
	data["Notice"] = messages.From(r)
	data["Now"] = f.store.now()
	return data
}
func (f *Feature) renderAdmin(w http.ResponseWriter, status int, name string, data map[string]any) {
	f.render(w, status, f.adminPages[name], "layout", data)
}
func (f *Feature) handleAdminList(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	pg, ok := page.Parse(r, 20, 5000)
	if !ok {
		http.Error(w, "Bad Request", 400)
		return
	}
	items, err := f.store.List(r.Context(), false, Filter{}, pg.Limit(), pg.Offset())
	if !f.result(w, r, err) {
		return
	}
	items = page.Trim(&pg, items)
	if pg.Number >= 5000 {
		pg.Next = 0
	}
	pg.Base = "/admin/catalog"
	pg.Label = "カタログ管理のページ送り"
	pg.PrevText = "前のページ"
	pg.NextText = "次のページ"
	data := f.adminData(s, "カタログの管理", r)
	data["Items"] = items
	data["Page"] = pg
	f.renderAdmin(w, 200, "admin_list.html", data)
}
func (f *Feature) itemFormPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, item Item, v itemForm, status int) {
	categories, err := f.store.Classifications(r.Context(), "categories", false)
	if !f.result(w, r, err) {
		return
	}
	tags, err := f.store.Classifications(r.Context(), "tags", false)
	if !f.result(w, r, err) {
		return
	}
	data := f.adminData(s, "カタログ項目の編集", r)
	if item.ID == 0 {
		data["Title"] = "カタログ項目の作成"
	}
	data["Item"] = item
	data["Form"] = v
	fields, category, newTags := v.Fields(), []form.Field{v.categoryField(categories)}, []form.Field{v.newTagsField()}
	data["Fields"], data["Category"], data["NewTags"] = fields, category, newTags
	data["TagField"] = tagField(tags, v.Tags)
	fieldsets, err := f.extensionFieldsets(r, item.ID, v)
	if !f.result(w, r, err) {
		return
	}
	data["Extensions"] = fieldsets
	groups := [][]form.Field{fields, category, newTags} // 画面に並ぶ順
	for _, set := range fieldsets {
		groups = append(groups, set.Fields)
	}
	focusFirstError(groups)
	if f.media.Enabled() {
		number, _ := form.Int(r.PostForm.Get("media_page"), 1, 1, 10000)
		images, err := f.media.Page(r.Context(), number, v.Cover)
		if !f.result(w, r, err) {
			return
		}
		cover := features.CoverChoices(images, v.Cover, v.fieldError("cover"))
		cover.Autofocus = cover.Error != "" // 誤りは1度に1つなので、ほかの欄とは重ならない
		data["Cover"] = cover
	}
	if v.Invalid == "tags" {
		data["Error"] = itemErrors["tags"]
	} else if status == 400 && v.Invalid == "" && v.ExtensionError == nil {
		data["Error"] = "入力を確認してください。"
	} else if status == 503 {
		data["Error"] = "一時的に保存できませんでした。時間を置いて再試行してください。"
		w.Header().Set("Retry-After", "1")
	}
	// タグ選択の部品（combobox.js）を読み込むため、この画面だけ自サイトのJSを許す。
	f.renderScripted(w, status, f.adminPages["admin_form.html"], "layout", data)
}

// focusFirstError は、誤りのある最初の欄にフォーカスを移します。長い画面で、保存できていないことと直す所に気づけるようにします。
func focusFirstError(groups [][]form.Field) {
	for _, fields := range groups {
		if i := slices.IndexFunc(fields, func(v form.Field) bool { return v.Error != "" }); i >= 0 {
			fields[i].Autofocus = true
			return
		}
	}
}

// extensionFieldsets は、拡張（物販など）が足す欄の組です。誤りはその拡張の組にだけ渡します。
func (f *Feature) extensionFieldsets(r *http.Request, itemID int64, v itemForm) ([]features.CatalogFieldset, error) {
	var sets []features.CatalogFieldset
	for _, ext := range f.extensions {
		set, err := ext.ItemFieldset(r.Context(), itemID, v.Posted, v.ExtensionError)
		if err != nil {
			return nil, err
		}
		sets = append(sets, set)
	}
	return sets, nil
}

// parseExtensions は、拡張の欄を検査します。最初の誤りを返します。
func (f *Feature) parseExtensions(r *http.Request) ([]extensionValue, *features.CatalogFieldError) {
	values := make([]extensionValue, 0, len(f.extensions))
	for _, ext := range f.extensions {
		value, err := ext.ParseItem(r.Context(), r.PostForm)
		var invalid *features.CatalogFieldError
		if errors.As(err, &invalid) {
			return nil, invalid
		}
		if err != nil {
			return nil, &features.CatalogFieldError{Field: ext.ExtensionName(), Message: "入力が正しくありません。"}
		}
		values = append(values, extensionValue{ext: ext, value: value})
	}
	return values, nil
}

// tagField は、項目のタグ選択の部品に渡す値です。上限は新規タグを含めた合計で、保存時にも検査します。
func tagField(tags []Classification, ids []int64) form.Combobox {
	field := form.Combobox{ID: "item-tags", Name: "tag", Label: "タグ", Hint: "新規タグを含め合計20個まで。", Limit: 20}
	for _, tag := range tags {
		field.Options = append(field.Options, form.Option{Value: strconv.FormatInt(tag.ID, 10), Label: tag.Name, Selected: slices.Contains(ids, tag.ID)})
	}
	return field
}
func (f *Feature) handleNew(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.itemFormPage(w, r, s, Item{}, itemForm{}, 200)
}
func (f *Feature) handleEdit(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	item, err := f.store.Get(r.Context(), id, false)
	if !f.result(w, r, err) {
		return
	}
	v := itemForm{Title: item.Title, Body: item.Body, Cover: item.CoverFile, PublishAt: form.FormatLocalDateTime(item.PublishAt)}
	if item.CategoryID > 0 {
		v.Category = idString(item.CategoryID)
	}
	for _, tag := range item.Tags {
		v.Tags = append(v.Tags, tag.ID)
	}
	f.itemFormPage(w, r, s, item, v, 200)
}
func (f *Feature) handleSave(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	var item Item
	if r.PathValue("id") != "" {
		id, ok := web.PathID(w, r, "id")
		if !ok {
			return
		}
		var err error
		item, err = f.store.Get(r.Context(), id, false)
		if !f.result(w, r, err) {
			return
		}
	}
	v, in, err := readInput(r)
	v.Posted = r.PostForm
	if r.PostForm.Get("media_page") != "" {
		// 画像の一覧のページ送り。保存せずに入力を描き直す
		f.itemFormPage(w, r, s, item, v, 200)
		return
	}
	in.SetCover = f.media.Enabled()
	if err == nil {
		in.Extensions, v.ExtensionError = f.parseExtensions(r)
		if v.ExtensionError != nil {
			f.itemFormPage(w, r, s, item, v, 400)
			return
		}
	}
	id := item.ID
	if err == nil {
		id, err = f.store.Save(r.Context(), id, in)
	}
	// 拡張の欄の誤りのうち、保存の時に初めて分かるもの（項目も保存されていない）
	if errors.As(err, &v.ExtensionError) {
		f.itemFormPage(w, r, s, item, v, 400)
		return
	}
	if store.Busy(err) {
		f.itemFormPage(w, r, s, item, v, 503)
		return
	}
	if errors.Is(err, ErrInvalidInput) {
		var invalid InputError
		if errors.As(err, &invalid) {
			v.Invalid = invalid.Field
		}
		f.itemFormPage(w, r, s, item, v, 400)
		return
	}
	if !f.result(w, r, err) {
		return
	}
	f.logger.Info("catalog item saved", slog.Int64("item_id", id))
	key := "saved"
	if now := f.store.now(); item.Scheduled(now) {
		if after, err := f.store.Get(r.Context(), id, false); err == nil && after.Live(now) {
			key = "released"
		}
	}
	notice.Redirect(w, r, "/admin/catalog/"+idString(id), key)
}
func (f *Feature) handlePublish(published bool) func(http.ResponseWriter, *http.Request, features.AdminSession) {
	return func(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
		id, ok := web.PathID(w, r, "id")
		if !ok {
			return
		}
		if !f.result(w, r, f.store.SetPublished(r.Context(), id, published)) {
			return
		}
		key := "unpublished"
		if published {
			key = "published"
			if item, err := f.store.Get(r.Context(), id, false); err == nil && item.Scheduled(f.store.now()) {
				key = "scheduled"
			}
		}
		f.logger.Info("catalog publication changed", slog.Int64("item_id", id))
		notice.Redirect(w, r, "/admin/catalog/"+idString(id), key)
	}
}
func (f *Feature) handleDeletePage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	item, err := f.store.Get(r.Context(), id, false)
	if !f.result(w, r, err) {
		return
	}
	data := f.adminData(s, "カタログ項目の削除", r)
	data["Item"] = item
	f.renderAdmin(w, 200, "admin_delete.html", data)
}
func (f *Feature) handleDelete(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	if !f.result(w, r, f.store.Delete(r.Context(), id)) {
		return
	}
	f.logger.Info("catalog item deleted", slog.Int64("item_id", id))
	notice.Redirect(w, r, "/admin/catalog", "deleted")
}
func kindTitle(kind string) string {
	if kind == "categories" {
		return "カテゴリ"
	}
	return "タグ"
}

// classificationField は分類名の入力欄。追加と編集で同じ説明を使う。
func classificationField(name, fieldError string) form.Field {
	return form.Field{ID: "classification-name", Name: "name", Label: "名前", Value: name, Required: true, MaxLength: 50, Error: fieldError, Hint: "1〜50文字、改行なし。同じ名前は使えません。実名などの個人情報は入力しないでください。"}
}

// classificationError は保存の失敗を、入力欄のエラーか画面全体のエラーに分ける。どちらでもなければ空。
func classificationError(w http.ResponseWriter, kind string, err error) (status int, fieldError, pageError string) {
	switch {
	case store.Busy(err):
		w.Header().Set("Retry-After", "1")
		return 503, "", "一時的に保存できませんでした。時間を置いて再試行してください。"
	case errors.Is(err, ErrDuplicateName):
		return 400, "同じ名前の" + kindTitle(kind) + "があります。別の名前にしてください。", ""
	case errors.Is(err, ErrInvalidInput):
		return 400, "名前は1〜50文字で、改行を含めずに入力してください。", ""
	}
	return 0, "", ""
}
func (f *Feature) handleClassifications(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	f.classificationsPage(w, r, s, 200, "", "", "")
}

// classificationsPage は一覧と追加のフォームを描画する。追加に失敗したときは、入力した名前とエラーを添える。
func (f *Feature) classificationsPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, status int, name, fieldError, pageError string) {
	kind := r.PathValue("kind")
	values, err := f.store.ClassificationUsages(r.Context(), kind)
	if errors.Is(err, ErrInvalidInput) {
		http.NotFound(w, r)
		return
	}
	if !f.result(w, r, err) {
		return
	}
	data := f.adminData(s, kindTitle(kind)+"の管理", r)
	data["Kind"] = kind
	data["Values"] = values
	data["KindTitle"] = kindTitle(kind)
	data["Field"] = classificationField(name, fieldError)
	data["Error"] = pageError
	f.renderAdmin(w, status, "admin_classifications.html", data)
}
func (f *Feature) classificationPage(w http.ResponseWriter, r *http.Request, s features.AdminSession, v Classification, count, status int, deleting bool, fieldError, pageError string) {
	action := "の編集"
	if deleting {
		action = "の削除"
	}
	data := f.adminData(s, kindTitle(r.PathValue("kind"))+action, r)
	data["Value"] = v
	data["Kind"] = r.PathValue("kind")
	data["KindTitle"] = kindTitle(r.PathValue("kind"))
	data["Count"] = count
	data["Deleting"] = deleting
	data["Field"] = classificationField(v.Name, fieldError)
	data["Error"] = pageError
	f.renderAdmin(w, status, "admin_classification.html", data)
}
func (f *Feature) handleClassification(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	v, n, err := f.store.Classification(r.Context(), r.PathValue("kind"), id)
	if errors.Is(err, ErrInvalidInput) {
		http.NotFound(w, r)
		return
	}
	if !f.result(w, r, err) {
		return
	}
	f.classificationPage(w, r, s, v, n, 200, strings.HasSuffix(r.URL.Path, "/delete"), "", "")
}
func (f *Feature) handleSaveClassification(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	kind := r.PathValue("kind")
	if _, err := classificationTable(kind); err != nil {
		http.NotFound(w, r)
		return
	}
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		id, ok = web.PathID(w, r, "id")
		if !ok {
			return
		}
	}
	name := r.PostForm.Get("name")
	_, err := f.store.SaveClassification(r.Context(), kind, id, name)
	if status, fieldError, pageError := classificationError(w, kind, err); status != 0 {
		if id == 0 {
			f.classificationsPage(w, r, s, status, name, fieldError, pageError)
		} else {
			f.classificationPage(w, r, s, Classification{ID: id, Name: name}, 0, status, false, fieldError, pageError)
		}
		return
	}
	if !f.result(w, r, err) {
		return
	}
	f.logger.Info("catalog classification saved")
	notice.Redirect(w, r, "/admin/catalog/classifications/"+kind, "saved")
}
func (f *Feature) handleDeleteClassification(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	id, ok := web.PathID(w, r, "id")
	if !ok {
		return
	}
	kind := r.PathValue("kind")
	if _, err := classificationTable(kind); err != nil {
		http.NotFound(w, r)
		return
	}
	if !f.result(w, r, f.store.DeleteClassification(r.Context(), kind, id)) {
		return
	}
	f.logger.Info("catalog classification deleted")
	notice.Redirect(w, r, "/admin/catalog/classifications/"+kind, "deleted")
}
func (f *Feature) registerAdmin(mux *web.IsolatedMux) {
	mux.HandleFunc("GET /admin/catalog", f.admin.Page(f.handleAdminList))
	mux.HandleFunc("GET /admin/catalog/new", f.admin.Page(f.handleNew))
	mux.HandleFunc("POST /admin/catalog", f.admin.Form(f.handleSave))
	mux.HandleFunc("GET /admin/catalog/{id}", f.admin.Page(f.handleEdit))
	mux.HandleFunc("POST /admin/catalog/{id}", f.admin.Form(f.handleSave))
	mux.HandleFunc("POST /admin/catalog/{id}/publish", f.admin.Form(f.handlePublish(true)))
	mux.HandleFunc("POST /admin/catalog/{id}/unpublish", f.admin.Form(f.handlePublish(false)))
	mux.HandleFunc("GET /admin/catalog/{id}/delete", f.admin.Page(f.handleDeletePage))
	mux.HandleFunc("POST /admin/catalog/{id}/delete", f.admin.Form(f.handleDelete))
	// 経路は文字列のリテラルで書く（管理画面の検査が、ソースに書いた経路と登録された経路を突き合わせる）。
	// {kind} の1つの経路にすると GET /admin/catalog/{id}/delete と重なるため、種類ごとに登録する
	mux.HandleFunc("GET /admin/catalog/classifications/categories", f.admin.Page(withKind("categories", f.handleClassifications)))
	mux.HandleFunc("POST /admin/catalog/classifications/categories", f.admin.Form(withKind("categories", f.handleSaveClassification)))
	mux.HandleFunc("GET /admin/catalog/classifications/categories/{id}", f.admin.Page(withKind("categories", f.handleClassification)))
	mux.HandleFunc("POST /admin/catalog/classifications/categories/{id}", f.admin.Form(withKind("categories", f.handleSaveClassification)))
	mux.HandleFunc("GET /admin/catalog/classifications/categories/{id}/delete", f.admin.Page(withKind("categories", f.handleClassification)))
	mux.HandleFunc("POST /admin/catalog/classifications/categories/{id}/delete", f.admin.Form(withKind("categories", f.handleDeleteClassification)))
	mux.HandleFunc("GET /admin/catalog/classifications/tags", f.admin.Page(withKind("tags", f.handleClassifications)))
	mux.HandleFunc("POST /admin/catalog/classifications/tags", f.admin.Form(withKind("tags", f.handleSaveClassification)))
	mux.HandleFunc("GET /admin/catalog/classifications/tags/{id}", f.admin.Page(withKind("tags", f.handleClassification)))
	mux.HandleFunc("POST /admin/catalog/classifications/tags/{id}", f.admin.Form(withKind("tags", f.handleSaveClassification)))
	mux.HandleFunc("GET /admin/catalog/classifications/tags/{id}/delete", f.admin.Page(withKind("tags", f.handleClassification)))
	mux.HandleFunc("POST /admin/catalog/classifications/tags/{id}/delete", f.admin.Form(withKind("tags", f.handleDeleteClassification)))
}

// withKind は、分類の種類を経路の値 kind として処理に渡す。
func withKind(kind string, next func(http.ResponseWriter, *http.Request, features.AdminSession)) func(http.ResponseWriter, *http.Request, features.AdminSession) {
	return func(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
		r.SetPathValue("kind", kind)
		next(w, r, s)
	}
}
