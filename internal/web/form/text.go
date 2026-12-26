// Package form は、フォーム入力の検査を行う部品です。
// 利用者の入力は、保存・表示の前に必ずここで検査します（自動エスケープの回避はしない）。
package form

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrInvalid は入力が制約を満たさないことを示します。理由は利用者に返さず、固定の文言で修正を求めます。
var ErrInvalid = errors.New("form: invalid input")

// Text は複数行の文章を検査します。改行をLFに揃え、UTF-8・制御文字（改行・タブ以外）・文字数を確認します。
// required なら、空白だけの入力も拒否します。前後の空白は残します（本文の字下げ等を保つため）。
func Text(s string, maxRunes int, required bool) (string, error) {
	if !utf8.ValidString(s) {
		return "", ErrInvalid
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", ErrInvalid
		}
	}
	if required && strings.TrimSpace(s) == "" {
		return "", ErrInvalid
	}
	if utf8.RuneCountInString(s) > maxRunes {
		return "", ErrInvalid
	}
	return s, nil
}

// Line は1行の値（タイトル、名前等）を検査します。前後の空白を除き、改行・タブを含む入力を拒否します。
// タブは表示で幅が変わり、一覧や表の中で値の区切りと見分けにくいため、1行の値には認めない。
func Line(s string, maxRunes int, required bool) (string, error) {
	s, err := Text(strings.TrimSpace(s), maxRunes, required)
	if err != nil || strings.ContainsAny(s, "\n\t") {
		return "", ErrInvalid
	}
	return s, nil
}

// Int はクエリ等の整数を解析します。未指定（空文字）なら def を返し、数値でない・範囲外なら ok=false を返します。
func Int(raw string, def, min, max int) (n int, ok bool) {
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

// ID は、データの番号（1以上の整数）を読みます。半角の数字だけを受け付け、先頭のゼロ（"01"）、符号（"+1"）、範囲外は ok=false にします。
// 同じ番号を1通りの書き方にだけ対応させ、URLの重複やキャッシュの分かれを防ぎます。
func ID(raw string) (id int64, ok bool) {
	if raw == "" || raw[0] == '0' || strings.TrimLeft(raw, "0123456789") != "" {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil
}

// Field は、共通の画面部品 "field"（入力欄）に渡す値です。ラベル・説明・エラーを入力欄に関連付けて描画します。
type Field struct {
	ID        string // 入力欄のid。説明は ID+"-hint"、エラーは ID+"-error" になる
	Name      string
	Label     string
	Hint      string // 入力の条件等の説明（任意）
	Error     string // この欄のエラー（任意）。表示すると aria-invalid="true" になる
	Value     string
	Type      string // 既定は "text"（例: "datetime-local"、"email"、単独のチェックボックスは "checkbox"）
	MaxLength int    // 0なら指定しない
	Rows      int    // 1以上なら複数行（textarea）
	Required  bool
	Optional  bool     // ラベルに「（任意）」を添える。Required が優先する
	Options   []Option // 1つ以上あれば選択（select）。Selected の付いたものを選んだ状態にする
	// LabelHidden はラベルを画面に出さず、読み上げソフトにだけ伝える（表の中の欄等、見出しで意味が分かる場合）
	LabelHidden bool
	Readonly    bool   // 表示用の欄（登録URL等、選んでコピーする値）
	Accept      string // Type が "file" のとき、選べるファイルの種類（例: "image/jpeg,image/png"）
	Checked     bool   // Type が "checkbox" のとき、選んだ状態にする（Value の既定は "1"）
	// Autofocus は、画面を開いたときにこの欄へフォーカスを移す（例: 明細の表で「行を足す」で足した行の最初の欄）。1画面に1つだけ使う
	Autofocus bool
	// DescribedBy は、欄の外にある説明の id（空白区切り）です。aria-describedby に Hint・Error の後に足す（例: カードの行の誤りの文）
	DescribedBy string
}

// ImageChoices は、共通の画面部品 "image-choices"（縮小表示つきのラジオの組）と "image-pager" に渡す値です。
// 先頭に「なし」の選択肢を出します。Prev・Next は、ページ送りのボタンの値です（無ければ0）。
type ImageChoices struct {
	ID, Name, Legend, Hint, Error string
	PageName                      string // ページ送りのボタンの name
	FormAction                    string // ページ送りのボタンの送り先（空ならフォームの送り先）
	Autofocus                     bool   // 最初の選択肢（「なし」）へフォーカスを移す（誤りのある最初の欄のとき。1画面に1つ）
	Prev, Next                    int
	Options                       []ImageChoice
}

// ImageChoice は ImageChoices の選択肢です。Value はファイル名です。
type ImageChoice struct {
	Value, Src, Alt string
	Selected        bool
}

// NoneSelected は、どの選択肢も選ばれていないかを返します（「なし」を選んだ状態にする）。
func (c ImageChoices) NoneSelected() bool {
	for _, o := range c.Options {
		if o.Selected {
			return false
		}
	}
	return true
}

// Choices は、共通の画面部品 "choices"（同じ名前のラジオ・チェックボックスの組）に渡す値です。
type Choices struct {
	ID       string // 説明は ID+"-hint"、エラーは ID+"-error" になる
	Name     string
	Legend   string // 組の見出し
	Hint     string
	Error    string
	Required bool
	Multiple bool // true ならチェックボックス（複数選択）、false ならラジオ
	Inline   bool // true なら選択肢を横に並べて折り返す（タグ等、短い選択肢が多いとき）
	// Autofocus は、画面を開いたときに最初の選択肢へフォーカスを移す（例: 誤りのある最初の欄）。1画面に1つだけ使う
	Autofocus bool
	Empty     string // 選択肢が無いときに出す文（空なら何も出さない）
	Options   []Option
}

// ActionLink は、操作の並びの1つです。Primary なら主のボタンとして描きます。
type ActionLink struct {
	Label, Href string
	Primary     bool
}

// ListHeader は、一覧の画面の先頭（見出し、完了の案内、操作の並び）です。画面の部品 "list-header" に渡します。
type ListHeader struct {
	Title   string
	Notice  any
	Actions []ActionLink
}

// PostButton は、共通の画面部品 "post-button"（ボタン1つのPOSTフォーム）の値です。
// テンプレートでは postButton 関数で作り、primaryButton・rowName・hiddenField で指定を足します。
type PostButton struct {
	Action, CSRFToken, Label string
	Primary                  bool   // 主操作のボタンにする。既定は btn-secondary
	RowName                  string // 表の行のボタンで、どの行かを読み上げる補足
	Hidden                   []HiddenField
}

// HiddenField は、フォームの隠し欄です。
type HiddenField struct{ Name, Value string }

// PostButtonOption は、PostButton の任意の指定です。
type PostButtonOption func(*PostButton)

// NewPostButton は、PostButton の値を作ります。
func NewPostButton(action, csrfToken, label string, options ...PostButtonOption) PostButton {
	b := PostButton{Action: action, CSRFToken: csrfToken, Label: label}
	for _, apply := range options {
		apply(&b)
	}
	return b
}

// PrimaryButton は、主操作のボタンにします。
func PrimaryButton() PostButtonOption { return func(b *PostButton) { b.Primary = true } }

// RowName は、表の行のボタンの補足を足します。
func RowName(name string) PostButtonOption { return func(b *PostButton) { b.RowName = name } }

// HiddenInput は隠し欄を足します。値は文字列でも数値でも構いません。
func HiddenInput(name string, value any) PostButtonOption {
	return func(b *PostButton) { b.Hidden = append(b.Hidden, HiddenField{name, fmt.Sprint(value)}) }
}

// PublishActions は、共通の画面部品 "publish-actions"（編集画面の「公開と削除」の節）の値です。
// テンプレートでは publishActions 関数で作ります。
type PublishActions struct {
	Toggle     PostButton // 公開・非公開を切り替えるボタン
	DeleteHref string     // 削除の確認画面のURL
}

// Confirm は、共通の画面部品 "confirm-actions"（削除の確認画面の操作の並び）に渡す値です。
type Confirm struct {
	Action    string // 削除を送信する先
	Back      string // 「削除せずに戻る」の行き先
	CSRFToken string
	Submit    string // 送信ボタンの文言。空なら「削除する」
	// 以下は、削除でない取り消せない操作の確認（例: LINEでの一斉配信）に使う
	BackText string   // 戻るリンクの文言。空なら「削除せずに戻る」。「〜ずに戻る」の形にする
	Primary  bool     // 送信ボタンを btn-primary にする（既定は btn-danger）
	Hidden   []Hidden // 送信に添える固定の値（例: 確認した文面のハッシュ）
}

// Hidden は、フォームに添える隠しの値です。利用者の入力ではなく、サーバーが作った値だけを入れます。
type Hidden struct {
	Name, Value string
}

// Combobox は、共通の画面部品 "combobox"（入力で候補を絞り込み、複数を選ぶ部品）に渡す値です。
// JSが動かない場合は、同じ名前のチェックボックスの一覧として送信します。
type Combobox struct {
	ID      string // 要素のidの接頭辞。1画面に複数置くときは別の値にする
	Name    string // 送信する名前。選んだ値ごとに繰り返す
	Label   string // 選ぶものの名前（例: "タグ"）
	Hint    string // 上限等の説明（任意）
	Limit   int    // 選べる数の上限。0なら上限なし。送信内容の検査はサーバー側で別に行う
	Options []Option
}

// Option は Combobox・Choices の候補と、Field の選択肢です。
type Option struct {
	Value    string
	Label    string
	Selected bool
	// Invalid は、Choices の組のエラーの原因になった選択肢に aria-invalid を付ける（例: ほかの地域に入っている県）。
	// 組の Error と一緒に使う
	Invalid bool
}

// Paragraphs は本文を空行で段落に、段落内を改行で行に分けます。表示時はテンプレートがエスケープします。
func Paragraphs(body string) [][]string {
	var result [][]string
	for _, block := range strings.Split(body, "\n\n") {
		block = strings.Trim(block, "\n")
		if strings.TrimSpace(block) == "" {
			continue
		}
		result = append(result, strings.Split(block, "\n"))
	}
	return result
}

// FieldErrors は、誤りのある欄の名前（例: "title"）から、その欄に出す文言を引く表です。
type FieldErrors map[string]string

// For は、invalid（誤りのある欄の名前）が names のどれかなら、その文言を返します。違えば空を返します。
// 1つの入力欄に複数の誤りの種類があるとき（例: "slug" と "slug_taken"）は、names に並べます。
func (e FieldErrors) For(invalid string, names ...string) string {
	for _, n := range names {
		if invalid == n {
			return e[n]
		}
	}
	return ""
}
