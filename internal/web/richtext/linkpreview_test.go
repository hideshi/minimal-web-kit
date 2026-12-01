package richtext

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// linkDump は、リンクのプレビューの並び（docs/richtext.md 2.5節）を "links(URL,URL)" にし、ほかは homeDump と同じ形にします。
func linkDump(doc Doc) string {
	var out []string
	for _, b := range doc.Blocks {
		if b.Kind == "links" {
			var us []string
			for _, l := range b.Links {
				if l.Desc != "" {
					us = append(us, l.URL+"«"+l.Desc+"»")
					continue
				}
				us = append(us, l.URL)
			}
			out = append(out, "links("+strings.Join(us, ",")+")")
			continue
		}
		if b.Kind == "cards" {
			out = append(out, lpDump(Doc{Blocks: []Block{b}}))
			continue
		}
		out = append(out, homeDump(Doc{Blocks: []Block{b}}))
	}
	return strings.Join(out, "\n")
}

// TestParseForPages_LinkPreviews は docs/richtext.md 6節の「リンクのプレビュー」の例を、そのまま確かめる。
func TestParseForPages_LinkPreviews(t *testing.T) {
	a := "リンク: https://a.example"
	links := func(n int) string {
		return "links(" + strings.TrimSuffix(strings.Repeat("https://a.example,", n), ",") + ")"
	}
	var fortyNine []string
	for i := range 49 {
		if i > 0 && i%24 == 0 {
			fortyNine = append(fortyNine, "")
		}
		fortyNine = append(fortyNine, a)
	}
	cases := []struct{ in, want string }{
		{"リンク: https://example.com/blog", "links(https://example.com/blog)"},
		{"リンク:   https://example.com/a  ", "links(https://example.com/a)"},
		{"リンク: https://a.example\nリンク: https://b.example", "links(https://a.example,https://b.example)"},
		{"リンク: https://a.example\n\nリンク: https://b.example", "links(https://a.example)\nlinks(https://b.example)"},
		{repeatLines(a, 25), links(24) + "\n" + links(1)},
		{strings.Join(fortyNine, "\n"), links(24) + "\n" + links(24) + "\np(" + a + ")"},
		{"リンク: /about", "p(リンク: /about)"},
		{"リンク: #features", "p(リンク: #features)"},
		{"リンク: http://example.com", "p(リンク: http://example.com)"},
		{"リンク: HTTPS://example.com", "p(リンク: HTTPS://example.com)"},
		{"リンク: https://example.com/a b", "p(リンク: https://example.com/a b)"},
		{"リンク: https://user@example.com", "p(リンク: https://user@example.com)"},
		{"リンク: https://example.com/\\a", "p(リンク: https://example.com/\\a)"},
		{"リンク:", "p(リンク:)"},
		{"リンク: ", "p(リンク:)"},
		{"リンク\\: https://example.com", "p(リンク: https://example.com)"},
		{" リンク: https://example.com", "p( リンク: https://example.com)"},
		{"リンク: [x](https://example.com)", "p(リンク: «L:https://example.com:x»)"},
		{"リンク: **https://example.com**", "p(リンク: «S:https://example.com»)"},
		{"カード: a | b\nリンク: https://example.com", "cards[grid-2,h2](a=b)\nlinks(https://example.com)"},
		{"リンク: https://example.com\nカード: a | b", "links(https://example.com)\ncards[grid-2,h2](a=b)"},
		{"帯: a | b\nリンク: https://example.com", "cta[h2](a=b;)\nlinks(https://example.com)"},
		{"リンク: https://example.com\n本文", "links(https://example.com)\np(本文)"},
	}
	for _, c := range cases {
		doc, err := ParseForPages(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got := linkDump(doc); got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

// TestParseForPages_LinkDescriptions は docs/richtext.md 6節の、行に説明を書いたリンクのプレビューの例を確かめる
// （説明の指定、URLの中の |、拒む文字、数え方）。
// 不変条件: PAGES-INV-27
func TestParseForPages_LinkDescriptions(t *testing.T) {
	d200 := strings.Repeat("あ", 200)
	d201 := strings.Repeat("あ", 201)
	desc := "リンク: https://example.com | 説明"
	var fortyNine []string
	for i := range 49 {
		if i > 0 && i%24 == 0 {
			fortyNine = append(fortyNine, "")
		}
		fortyNine = append(fortyNine, desc)
	}
	links := func(n int) string {
		return "links(" + strings.TrimSuffix(strings.Repeat("https://example.com«説明»,", n), ",") + ")"
	}
	cases := []struct{ in, want string }{
		{"リンク: https://example.com | 日本語の紹介", "links(https://example.com«日本語の紹介»)"},
		{"リンク: https://example.com\t|説明  ", "links(https://example.com«説明»)"},
		{"リンク: https://example.com | a | b", "links(https://example.com«a | b»)"},
		{"リンク: https://example.com | **太字** [x](/y) \\", "links(https://example.com«**太字** [x](/y) \\»)"},
		{"リンク: https://example.com/x|y", "links(https://example.com/x|y)"},
		{"リンク: https://example.com/x|y | 説明", "links(https://example.com/x|y«説明»)"},
		{"リンク: https://example.com/x|説明", "links(https://example.com/x|説明)"},
		{"リンク: https://example.com/x｜説明", "links(https://example.com/x｜説明)"},
		{"リンク: https://example.com|説明", "p(リンク: https://example.com|説明)"},
		{"リンク: https://example.com　| 説明", "links(https://example.com«説明»)"},
		{"リンク: https://example.com   |説明", "links(https://example.com«説明»)"},
		{"リンク: https://example.com | " + d200, "links(https://example.com«" + d200 + "»)"},
		{"リンク: https://example.com | a\\|b", "links(https://example.com«a\\|b»)"},
		{"リンク: https://example.com || 説明", "links(https://example.com«| 説明»)"},
		{"リンク: https://example.com | 開発者👨\u200d💻向け", "links(https://example.com«開発者👨\u200d💻向け»)"},
		{"リンク: https://example.com | a\nリンク: https://example.com | b", "links(https://example.com«a»,https://example.com«b»)"},
		{"リンク: https://example.com |", "p(リンク: https://example.com |)"},
		{"リンク: https://example.com |　", "p(リンク: https://example.com |)"},
		{"リンク: https://example.com 説明", "p(リンク: https://example.com 説明)"},
		{"リンク: https://example.com | " + d201, "p(リンク: https://example.com | " + d201 + ")"},
		{"リンク: https://example.com ｜ 説明", "p(リンク: https://example.com ｜ 説明)"},
		{"リンク: https://example.com a | 説明", "p(リンク: https://example.com a | 説明)"},
		{"リンク: /about | 説明", "p(リンク: /about | 説明)"},
		{"リンク: http://example.com | 説明", "p(リンク: http://example.com | 説明)"},
		{"リンク: https://example.com | a\u202eb", "p(リンク: https://example.com | a\u202eb)"},
		{"リンク: https://example.com | a\u2066b", "p(リンク: https://example.com | a\u2066b)"},
		{"リンク: https://example.com | a\u2028b", "p(リンク: https://example.com | a\u2028b)"},
		{"リンク: https://example.com | a\tb", "p(リンク: https://example.com | a\tb)"},
		{strings.Join(fortyNine, "\n"), links(24) + "\n" + links(24) + "\np(" + desc + ")"},
	}
	for _, c := range cases {
		doc, err := ParseForPages(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got := linkDump(doc); got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	// 同じURLで説明の違う行は、取りに行く先が1つ
	doc, err := ParseForPages("リンク: https://example.com | a\nリンク: https://example.com | b\nリンク: https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.LinkURLs(); !slices.Equal(got, []string{"https://example.com"}) {
		t.Errorf("LinkURLs: %v", got)
	}
}

// TestParseForPages_LinkURLs は、取りに行くURLが、読んだ行のURLから重複を除いた出現の順になることを確かめる。
func TestParseForPages_LinkURLs(t *testing.T) {
	doc, err := ParseForPages("リンク: https://b.example\nリンク: https://a.example\n\nリンク: https://b.example\nリンク: http://c.example")
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.LinkURLs(); !slices.Equal(got, []string{"https://b.example", "https://a.example"}) {
		t.Errorf("LinkURLs: %v", got)
	}
}

// TestParse_LinkLinesAreText は、社内文書（Parse）と ParseWithImages では、リンクのプレビューの行を段落として読むことを確かめる。
func TestParse_LinkLinesAreText(t *testing.T) {
	for _, parse := range []func(string) (Doc, error){Parse, ParseWithImages} {
		doc, err := parse("リンク: https://example.com")
		if err != nil {
			t.Fatal(err)
		}
		if got := linkDump(doc); got != "p(リンク: https://example.com)" {
			t.Errorf("got %s", got)
		}
		if len(doc.LinkURLs()) != 0 {
			t.Errorf("LinkURLs: %v", doc.LinkURLs())
		}
	}
}

// TestParseForPages_LinkLinearTime は、リンクの行の多い本文と、長い行を、決まった時間（1秒）の中で読めることを確かめる
// （処理の時間の回帰の検査。比例することは BenchmarkParseForPages_Links で見る）。
func TestParseForPages_LinkLinearTime(t *testing.T) {
	for name, body := range map[string]string{
		"lines": repeatLines("リンク: https://example.com", 10000),
		"long":  "リンク: " + strings.Repeat("a", 50000),
		"url":   "リンク: https://example.com/" + strings.Repeat("a", 49000),
		"desc":  "リンク: https://example.com | " + strings.Repeat("あ", 50000),
		"descs": repeatLines("リンク: https://example.com | "+strings.Repeat("あ", 200), 2000),
	} {
		start := time.Now()
		if _, err := ParseForPages(body); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
}

// BenchmarkParseForPages_Links は、リンクの行の多い本文を、大きさを変えて読みます（4倍でおよそ4倍の時間かを見る）。
func BenchmarkParseForPages_Links(b *testing.B) {
	unit := "リンク: https://example.com/a\nリンク: https://example.com/b\n\nリンク: x\n"
	for _, n := range []int{250, 1000, 4000} {
		body := strings.Repeat(unit, n)
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, err := ParseForPages(body); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
