package convert

import (
	"strings"
	"testing"

	"minimal-web-kit/internal/lineartime"
)

// TestConvert_LinearTime は、意地悪な本文でも、変換の時間が長さに比例することを、入力と出力先ごとに確かめる。
// 入力ごとの比は -v で出る。例: go test -v -run TestConvert_LinearTime ./cmd/wpimport/convert
func TestConvert_LinearTime(t *testing.T) {
	type input struct {
		n                   int
		before, unit, after string
		tooDeep             bool // 入れ子が深く、HTMLの読み取りが途中で止まってもよい（止まらない入力が止まったら、計測の意味が無いので落とす）
	}
	// 入れ子のリストは、深さを10段に固定し、閉じた入れ子の数で伸ばす。深さで伸ばすと、x/net/html の読み取りが
	// 要素ごとに開いている要素をさかのぼるため、キットの処理が比例していても比が上がる。
	// 全部を1つの外側のリストに入れるのは、キットが項目を1つのブロックにため、項目の数の二乗の処理を比に出すため。
	const inner = 9
	nested := "<li>a" + strings.Repeat("<ul><li>a", inner) + strings.Repeat("</li></ul>", inner) + "</li>"
	text := strings.Repeat("a", 20)
	for name, c := range map[string]input{
		// 1つの figure の中のどの画像も、figure の文字の全部をキャプションとして持つ。画像ごとに全文を読む・書くと二乗になる
		"long caption":      {n: 2000, before: "<figure>", unit: `<img class="wp-image-30" alt="">` + text, after: "</figure>"},
		"unresolved images": {n: 2000, before: "<figure>", unit: `<img class="wp-image-99" alt="">` + text, after: "</figure>"},
		"images in table":   {n: 2000, before: "<figure><table>", unit: `<tr><td><img class="wp-image-30" alt=""></td><td>` + text + "</td></tr>", after: "</table></figure>"},
		// 隣の文字に1つずつ継ぎ足すたびに全部を写すと二乗になる（写すのは軽いので、長くしないと比に出ない）
		"text pieces": {n: 40000, before: "<figure>", unit: "<span>" + text + "</span>", after: "</figure>"},
		"link pieces": {n: 40000, before: `<a href="/x">`, unit: "<span>" + text + "</span>", after: "</a>"},

		"nested lists":    {n: 3000, before: "<ul>", unit: nested, after: "</ul>"},
		"nested strong":   {n: 400, unit: "<strong>a"},
		"deep lists":      {n: 3000, unit: "<ul><li>a", tooDeep: true},
		"deep strong":     {n: 5000, unit: "<strong>a", tooDeep: true},
		"many images":     {n: 3000, before: "<figure>", unit: `<img class="wp-image-30" alt="">a`, after: "</figure>"},
		"many links":      {n: 5000, unit: `<a href="/x">a</a>`},
		"many captions":   {n: 1500, unit: `[caption]<img class="wp-image-30">c[/caption]`},
		"many galleries":  {n: 1500, unit: `[gallery ids="30,31"]`},
		"brackets":        {n: 50000, unit: "["},
		"stars":           {n: 50000, unit: "*"},
		"table cells":     {n: 300, before: "<table>", unit: "<tr>" + strings.Repeat("<td>a</td>", 30), after: "</table>"},
		"classic newline": {n: 20000, unit: "a\n\n"},
		"comments":        {n: 5000, unit: "<!-- wp:latest-posts /-->"},
		"patterns":        {n: 2500, unit: `<!-- wp:block {"ref":9} /-->`},
	} {
		build := func(n int) string { return c.before + strings.Repeat(c.unit, n) + c.after }
		for target, label := range map[Target]string{Page: "page", News: "news"} {
			t.Run(name+"/"+label, func(t *testing.T) {
				lineartime.Check(t, name+"/"+label, c.n, build, func(in string) {
					if r := Convert(in, 5, target, fake{}); r.Notes["unreadable_html"] > 0 && !c.tooDeep {
						t.Fatal("the HTML was not read to the end: the time does not mean anything")
					}
				})
			})
		}
	}
}
