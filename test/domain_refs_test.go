package test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// invariantLocation は、不変条件の表の最後の列（守る場所）です。
var (
	invariantLocation = regexp.MustCompile(`(?m)^\|\s*([A-Z]+-INV-\d+)\s*\|.*\|([^|]*)\|\s*$`)
	codeSpan          = regexp.MustCompile("`([^`]+)`")
	identifier        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
)

// TestDomain_LocationsExist は、docs/domain/*.md の「守る場所」の列に書いた識別子が、今のコードにあることを検証します。
// 関数の改名や削除で、文書だけが古くなることを防ぎます。条件の内容が実装と合っているかは確かめません。
func TestDomain_LocationsExist(t *testing.T) {
	source := codeSource(t)
	docs, err := filepath.Glob("../docs/domain/*.md")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, doc := range docs {
		body, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range invariantLocation.FindAllStringSubmatch(string(body), -1) {
			found := 0
			for _, name := range codeNames(row[2]) {
				found++
				checked++
				if !inCode(source, name) {
					t.Errorf("%s の %s の守る場所 %s がコードに無い", filepath.Base(doc), row[1], name)
				}
			}
			if found == 0 {
				t.Errorf("%s の %s の守る場所に、コードの識別子が無い", filepath.Base(doc), row[1])
			}
		}
	}
	if checked == 0 {
		t.Fatal("no locations were checked")
	}
	t.Logf("checked %d locations", checked)
}

// codeNames は、文の中の `…` のうち、コードの識別子の形のものを返します。
func codeNames(text string) []string {
	var names []string
	for _, span := range codeSpan.FindAllStringSubmatch(text, -1) {
		if identifier.MatchString(span[1]) {
			names = append(names, span[1])
		}
	}
	return names
}

// inCode は、識別子かファイル名がコードにあるかを返します。a.B は B を探します。
func inCode(source, name string) bool {
	word := name[strings.LastIndex(name, ".")+1:]
	for _, suffix := range []string{".sql", ".go", ".js", ".html"} {
		if strings.HasSuffix(name, suffix) {
			word = name
		}
	}
	return hasWord(source, word)
}

// hasWord は、word が前後を英数字と _ に続けずに source にあるかを返します（正規表現の \b と同じ区切り）。
// コードの全体を識別子の数だけ読むので、正規表現を使わない（-race で数分かかり、テスト全体が時間切れになる）。
func hasWord(source, word string) bool {
	if word == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(source[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		if (start == 0 || !wordByte(source[start-1])) && (end == len(source) || !wordByte(source[end])) {
			return true
		}
		from = start + 1
	}
}

func wordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// TestDomain_HasWord は、名前の一部だけの一致を、あるとしないことを検証します。
func TestDomain_HasWord(t *testing.T) {
	for _, c := range []struct {
		source, word string
		want         bool
	}{
		{"func Save() {}", "Save", true},
		{"Save", "Save", true},
		{"SaveAll s_Save Save2", "Save", false},
		{"SaveAll, x.Save(", "Save", true},
		{"保存Save保存", "Save", true},
		{"store.go", "store.go", true},
		{"storeXgo", "store.go", false},
		{"", "Save", false},
	} {
		if got := hasWord(c.source, c.word); got != c.want {
			t.Errorf("hasWord(%q, %q) = %v", c.source, c.word, got)
		}
		if re := regexp.MustCompile(`\b` + regexp.QuoteMeta(c.word) + `\b`).MatchString(c.source); re != c.want {
			t.Errorf("regexp(%q, %q) = %v", c.source, c.word, re)
		}
	}
}

// codeSource は、テスト以外のコードとファイル名をつないで返します。
func codeSource(t *testing.T) string {
	t.Helper()
	var code strings.Builder
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != ".." && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
				return filepath.SkipDir
			}
			switch d.Name() {
			case "bin", "dist", "data", "node_modules", "docs":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, "_test.go") || !(strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".sql") || strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".js")) {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		code.WriteString(string(body))
		code.WriteString("\n" + filepath.Base(path) + "\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return code.String()
}
