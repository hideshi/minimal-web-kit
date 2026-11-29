package linkpreview

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// builder は、HTTPのクライアント・Transport・Dialer を作り、接続の項目に値を入れてよい唯一の関数です。
const builder = "newClient"

// guardedPkgs は、通信の型と関数を持つパッケージです。builder の外では、allowed にある名前だけを使えます
// （許す書き方を限定し、それ以外の生成・送信を拒む）。import の別名も解決します。
var guardedPkgs = map[string]string{"net/http": "http", "net": "net", "crypto/tls": "tls"}

// allowed は、builder の外で使ってよい名前です。クライアント・Transport・Dialer の型は、Fetcher の名前付きの項目の型にだけ書けます。
var allowed = map[string]map[string]bool{
	"net/http":   {"Request": true, "Response": true, "NewRequestWithContext": true, "MethodGet": true, "StatusOK": true},
	"net":        {"Error": true},
	"crypto/tls": {},
}

// fetcherFields は、Fetcher の項目として通信の型を書いてよい、項目の名前とその型（パス.名前、ポインターだけ）です。
// これ以外の名前・公開の項目・値の型・埋め込みには書けません（外から差し込む口や、検査を通らない送信を作らない）。
var fetcherFields = map[string]string{"client": "net/http.Client", "transport": "net/http.Transport", "dialer": "net.Dialer"}

// forbiddenAnywhere は、builder の中でも使わない名前です（検査つきの経路を通らない既定のクライアント等）。
var forbiddenAnywhere = map[string]map[string]bool{
	"net/http":   {"DefaultClient": true, "DefaultTransport": true, "Get": true, "Post": true, "Head": true, "PostForm": true, "ProxyFromEnvironment": true},
	"net":        {"Dial": true, "DialTimeout": true, "DialTCP": true, "DialUDP": true, "DialIP": true, "DialUnix": true},
	"crypto/tls": {"Dial": true, "DialWithDialer": true, "Client": true},
}

// forbiddenImports は、このパッケージで読み込まない、外へ出られるパッケージです。
var forbiddenImports = map[string]bool{
	"net/http/httputil": true, "net/rpc": true, "net/smtp": true, "os/exec": true, "unsafe": true, "plugin": true,
	"golang.org/x/net/proxy": true, "net/http/cookiejar": true,
}

// guardedFields は、builder の中だけで値を入れてよい項目です。
var guardedFields = map[string]bool{
	"DialContext": true, "DialTLSContext": true, "DialTLS": true, "Dial": true, "Proxy": true, "Transport": true,
	"Control": true, "check": true, "dialer": true, "transport": true, "client": true, "TLSNextProto": true, "Jar": true,
}

// pathViolations は、1つのファイルの、検査つきの経路を迂回できる書き方を返します。
func pathViolations(fset *token.FileSet, f *ast.File) []string {
	var out []string
	at := func(n ast.Node, msg string) { out = append(out, fset.Position(n.Pos()).String()+": "+msg) }

	// import の別名を解決する（名前 → パス）
	local := map[string]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if forbiddenImports[p] {
			at(imp, "imports "+p)
		}
		def, guarded := guardedPkgs[p]
		if !guarded {
			continue
		}
		name := def
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." || name == "_" {
			at(imp, "imports "+p+" as "+name)
			continue
		}
		local[name] = p
	}
	pkgOf := func(e ast.Expr) (pkg, name string, ok bool) {
		s, isSel := e.(*ast.SelectorExpr)
		if !isSel {
			return "", "", false
		}
		x, isIdent := s.X.(*ast.Ident)
		if !isIdent {
			return "", "", false
		}
		p, found := local[x.Name]
		return p, s.Sel.Name, found
	}

	// Fetcher の決まった項目の型の位置（ここだけは通信の型を書ける。fetcherFields）
	fieldPos := map[ast.Expr]string{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, sp := range gd.Specs {
			ts, ok := sp.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Fetcher" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, fl := range st.Fields.List {
				// 埋め込み・値の型・複数の名前は許さない。ポインターで、名前が1つのときだけ候補にする
				star, ok := fl.Type.(*ast.StarExpr)
				if !ok || len(fl.Names) != 1 {
					continue
				}
				fieldPos[star.X] = fl.Names[0].Name
			}
		}
	}

	for _, d := range f.Decls {
		fn, isFunc := d.(*ast.FuncDecl)
		inBuilder := isFunc && fn.Name.Name == builder && fn.Recv == nil
		if isFunc && fn.Name.IsExported() {
			// 外へ公開する関数は、通信の型・関数の型を受け取らない・返さない（外から経路を差し込む口を作らない）
			var fields []*ast.Field
			if fn.Type.Params != nil {
				fields = append(fields, fn.Type.Params.List...)
			}
			if fn.Type.Results != nil {
				fields = append(fields, fn.Type.Results.List...)
			}
			for _, fl := range fields {
				ast.Inspect(fl.Type, func(n ast.Node) bool {
					if _, ok := n.(*ast.FuncType); ok {
						at(fl, "exported "+fn.Name.Name+" takes or returns a func")
					}
					return true
				})
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				pkg, name, ok := pkgOf(x)
				if !ok {
					return true
				}
				switch {
				case forbiddenAnywhere[pkg][name]:
					at(x, "uses "+pkg+"."+name)
				case inBuilder, allowed[pkg][name]:
				case fieldPos[x] != "" && fetcherFields[fieldPos[x]] == pkg+"."+name:
				default:
					at(x, "uses "+pkg+"."+name+" outside "+builder)
				}
				return false
			case *ast.StructType:
				// Fetcher 以外の構造体と、公開の項目には、関数の型を置かない
				for _, fl := range x.Fields.List {
					for _, nm := range fl.Names {
						if _, isFn := fl.Type.(*ast.FuncType); isFn && nm.IsExported() {
							at(fl, "exported field "+nm.Name+" of a func type")
						}
					}
				}
			case *ast.CompositeLit:
				if !inBuilder {
					for _, el := range x.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok {
							if k, ok := kv.Key.(*ast.Ident); ok && guardedFields[k.Name] {
								at(kv, "sets "+k.Name+" outside "+builder)
							}
						}
					}
				}
			case *ast.CallExpr:
				if s, ok := x.Fun.(*ast.SelectorExpr); ok && (s.Sel.Name == "Do" || s.Sel.Name == "RoundTrip") {
					if inner, ok := s.X.(*ast.SelectorExpr); !ok || inner.Sel.Name != "client" {
						at(x, "sends a request without the guarded client")
					}
				}
			case *ast.AssignStmt:
				if inBuilder {
					return true
				}
				for _, l := range x.Lhs {
					if s, ok := l.(*ast.SelectorExpr); ok && guardedFields[s.Sel.Name] {
						at(x, "sets "+s.Sel.Name+" outside "+builder)
					}
				}
			}
			return true
		})
	}
	return out
}

// TestPath_NoBypass は、本番のコードで、HTTPのクライアント等を作る・接続の項目に値を入れるのが newClient の中だけで、
// それ以外では許した名前だけを使い、要求は検査つきのクライアントだけを通り、外から経路を差し込む口が無いことを確かめる
// （docs/plans/link-preview-plan.md 5.4節）。
// 不変条件: PAGES-INV-23
func TestPath_NoBypass(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, v := range pathViolations(fset, f) {
			t.Error(v)
		}
	}
	if checked == 0 {
		t.Fatal("no files checked")
	}
	if _, err := os.Stat("linkpreview.go"); err != nil {
		t.Fatal("the package file moved; update this test")
	}
}

// TestPath_CheckerFindsBypass は、上の検査が、迂回の書き方を見つけることを確かめる（落ちるべき例）。
func TestPath_CheckerFindsBypass(t *testing.T) {
	bad := []string{
		`package x; import "net/http"; func f() { http.Get("https://a") }`,
		`package x; import "net/http"; func f() { var c http.Client; c.Get("https://127.0.0.1/") }`,
		`package x; import h "net/http"; func f() { h.Get("https://a") }`,
		`package x; import h "net/http"; func f() { var c h.Client; c.Get("https://a") }`,
		`package x; import "net/http"; func f() { c := new(http.Client); c.Get("https://a") }`,
		`package x; import "net/http"; type C = http.Client; func f() { var c C; c.Get("https://a") }`,
		`package x; import "net/http"; type Fetcher struct { http.Client }`,
		`package x; import "net/http"; func f() { _ = &http.Client{} }`,
		`package x; import "net/http"; func f() { _ = &http.Transport{Proxy: nil} }`,
		`package x; import "net"; func f() { net.Dial("tcp", "127.0.0.1:443") }`,
		`package x; import n "net"; func f() { var d n.Dialer; d.Dial("tcp", "x") }`,
		`package x; import . "net/http"; func f() { Get("https://a") }`,
		`package x; import "os/exec"; func f() { exec.Command("curl") }`,
		`package x; func (f *Fetcher) g() { f.transport.DialContext = nil }`,
		`package x; func (f *Fetcher) g() { f.check = nil }`,
		`package x; import "net/http"; func (f *Fetcher) g(c *http.Client, r *http.Request) { c.Do(r) }`,
		`package x; import "net/http"; func Use(rt http.RoundTripper) {}`,
		`package x; func NewWith(dial func(string) error) {}`,
		`package x; type T struct { Dial func() }`,
		`package x; import "net/http"; func newClient() { _ = http.DefaultTransport }`,
		`package x; import "net/http"; type Fetcher struct { raw http.Client }; func bypass() { var f Fetcher; f.raw.Get("https://127.0.0.1/") }`,
		`package x; import "net/http"; type Fetcher struct { Client *http.Client }`,
		`package x; import "net/http"; type Fetcher struct { client http.Client }`,
		`package x; import "net/http"; type Fetcher struct { client *http.Transport }`,
		`package x; import "net"; type Fetcher struct { other *net.Dialer }`,
	}
	for _, s := range bad {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "bad.go", s, 0)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if len(pathViolations(fset, f)) == 0 {
			t.Errorf("not found: %s", s)
		}
	}
	good := `package x
import (
	"net"
	nh "net/http"
)
type Fetcher struct { client *nh.Client; dialer *net.Dialer }
func newClient() { _ = &nh.Client{Transport: nil}; _ = &net.Dialer{} }
func (f *Fetcher) g(r *nh.Request) (*nh.Response, error) { return f.client.Do(r) }
func h(err error) { var ne net.Error; _ = ne }`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "good.go", good, 0)
	if err != nil {
		t.Fatal(err)
	}
	if v := pathViolations(fset, f); len(v) != 0 {
		t.Errorf("false positive: %v", v)
	}
}
