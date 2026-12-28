package richtext

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// videoDump は、動画を "video[見出し](題=説明;ファイル名;ボタン)"、画像を "image(ファイル名)" にし、ほかは homeDump のままにします。
func videoDump(doc Doc) string {
	var out []string
	for _, b := range doc.Blocks {
		switch b.Kind {
		case "video":
			cta := b
			cta.Kind = "cta"
			head, buttons, _ := strings.Cut(homeDump(Doc{Blocks: []Block{cta}}), ";")
			out = append(out, "video"+strings.TrimPrefix(head, "cta")+";"+b.File+";"+buttons)
		case "image":
			out = append(out, "image("+b.File+")")
		default:
			out = append(out, homeDump(Doc{Blocks: []Block{b}}))
		}
	}
	return strings.Join(out, "\n")
}

// TestParseForPages_Video は docs/richtext.md 6節の「動画」の例を、そのまま確かめる。
func TestParseForPages_Video(t *testing.T) {
	fa, fb := testID+".jpg", strings.Repeat("a", 32)+".png"
	a, b := ImageLine("画像A", fa), ImageLine("画像B", fb)
	x := "ボタン: [x](/x)"
	cases := []struct{ in, want string }{
		{"動画: 紹介 | 51秒\n" + a + "\nボタン: [見る](https://example.com/v)", "video[h2](紹介=51秒;" + fa + ";https://example.com/v:見る)"},
		{"動画: a | b", "video[h2](a=b;;)"},
		{"動画: a | b\n" + a, "video[h2](a=b;" + fa + ";)"},
		{"動画: a | b\n" + x, "video[h2](a=b;;/x:x)"},
		{"動画: a | b\n" + a + "\n" + b + "\n" + x, "video[h2](a=b;" + fa + ";)\nimage(" + fb + ")\nbtn(/x:x)"},
		{"動画: a | b\n" + x + "\n" + a, "video[h2](a=b;;/x:x)\nimage(" + fa + ")"},
		{"動画: a | b\n" + a + "\n" + x + "\nボタン: [y](/y)\nボタン: [z](/z)", "video[h2](a=b;" + fa + ";/x:x)\nbtn(/y:y,/z:z)"},
		{"動画: a | b\n\n" + a + "\n" + x, "video[h2](a=b;;)\nimage(" + fa + ")\nbtn(/x:x)"},
		{"動画: a | b\n" + a + "\n\n" + x, "video[h2](a=b;" + fa + ";)\nbtn(/x:x)"},
		{"動画: a | b\n本文\n" + a, "video[h2](a=b;;)\np(本文)\nimage(" + fa + ")"},
		{"動画: a | b\nボタン: x[y](/y)\nボタン: [z](/z)", "video[h2](a=b;;)\np(ボタン: x«L:/y:y»)\nbtn(/z:z)"},
		{"動画: a | b\n![](/media/x.jpg)", "video[h2](a=b;;)\np(![](/media/x.jpg))"},
		{"動画: a | b\n動画: c | d\n" + a, "video[h2](a=b;;)\nvideo[h2](c=d;" + fa + ";)"},
		{"帯: a | b\n" + a + "\n" + x, "cta[h2](a=b;)\nimage(" + fa + ")\nbtn(/x:x)"},
		{"## 利点\n動画: a | b", "h2(利点)\nvideo[h3](a=b;;)"},
		{"動画: **a** [b](/b) | [c](/c)", "video[h2](«S:a» [b](/b)=[c](/c);;)"},
		{"動画: [**a**](/x) | b", "video[h2]([«S:a»](/x)=b;;)"},
		{"動画: a\\|b | c", "video[h2](a|b=c;;)"},
		{"動画: ab", "p(動画: ab)"},
		{"動画: a | b | c", "p(動画: a | b | c)"},
		{"動画:  | b", "p(動画:  | b)"},
		{"動画: a | ", "p(動画: a |)"},
		{"動画:", "p(動画:)"},
		{"動画\\: a | b", "p(動画: a | b)"},
		{" 動画: a | b", "p( 動画: a | b)"},
		{"動画：a | b", "p(動画：a | b)"},
	}
	for _, c := range cases {
		doc, err := ParseForPages(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got := videoDump(doc); got != c.want {
			t.Errorf("%q\n got: %s\nwant: %s", c.in, got, c.want)
		}
	}
	// 社内文書と ParseWithImages は、動画の行を読まない
	if doc, err := Parse("動画: a | b\n" + x); err != nil || videoDump(doc) != "p(動画: a | b⏎ボタン: «L:/x:x»)" {
		t.Errorf("Parse: %s, %v", videoDump(doc), err)
	}
	if doc, err := ParseWithImages("動画: a | b\n" + a); err != nil || videoDump(doc) != "p(動画: a | b)\nimage("+fa+")" {
		t.Errorf("ParseWithImages: %s, %v", videoDump(doc), err)
	}
}

// TestDoc_VideoImages は、動画のサムネイルを、独立した画像と同じに出てくる順で数え、上限にも数え、URLを解決することを確かめる。
// 不変条件: PAGES-INV-28, MEDIA-INV-8
func TestDoc_VideoImages(t *testing.T) {
	fa, fb := testID+".jpg", strings.Repeat("a", 32)+".png"
	unit := "動画: a | b\n" + ImageLine("x", fa) + "\n"
	doc, err := ParseForPages(unit + "\n" + ImageLine("y", fb) + "\n" + unit)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Images(); !slices.Equal(got, []string{fa, fb}) {
		t.Fatalf("images: %v", got)
	}
	doc.ResolveImages(func(file string) (string, int, int, bool) { return "/x/" + file, 4, 3, file == fa })
	if v := doc.Blocks[0]; v.Src != "/x/"+fa || v.Width != 4 || v.Height != 3 || doc.Blocks[1].Src != "" {
		t.Fatalf("resolve: %+v", doc.Blocks)
	}
	if doc, err := ParseForPages(strings.Repeat(unit, MaxImages)); err != nil || len(doc.Blocks) != MaxImages {
		t.Fatalf("%d videos: %d, %v", MaxImages, len(doc.Blocks), err)
	}
	if _, err := ParseForPages(strings.Repeat(unit, MaxImages+1)); !errors.Is(err, ErrLimit) {
		t.Fatalf("over the limit: %v", err)
	}
	// サムネイルの無い動画では、解決の関数を呼ばない
	none, _ := ParseForPages("動画: a | b")
	none.ResolveImages(func(string) (string, int, int, bool) { t.Error("resolved a missing thumbnail"); return "", 0, 0, false })
}

// TestParseForPages_VideoLinearTime は、動画の多い長い本文で、読む時間が長さに比例することを確かめる。
func TestParseForPages_VideoLinearTime(t *testing.T) {
	checkLinear(t, ParseForPages, map[string]growing{
		"videos": {10000, repeated("", "動画: a | b\nボタン: [x](/x)\n", "")},
		"pipes":  {50000, repeated("動画: ", "|", "")},
	})
}
