package lending

// 試作 E3（experiment/lending-solid のブランチだけ。main には入れない）。
// 貸出の記録の画面を Solid で強化する。features/lending/ui の Vite で組み立てた1本のファイルを埋め込んで配る。
// Solid の画面は送信を fetch で行い、ここでは JSON で答える。JSが動かないときは、今のフォームの送信のまま。

import (
	"embed"
	"encoding/json"
	"net/http"

	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/notice"
)

//go:embed static/lending-solid.js
var solidFS embed.FS

const solidClientHeader = "X-Lending-Client"

var solidScriptURL = func() string {
	body, err := solidFS.ReadFile("static/lending-solid.js")
	if err != nil {
		panic(err)
	}
	return "/lending/static/lending-solid.js?v=" + web.ContentVersion(body)
}()

func (f *Feature) handleSolidScript(w http.ResponseWriter, r *http.Request) {
	body, err := solidFS.ReadFile("static/lending-solid.js")
	if err != nil {
		f.failed(w, r, err)
		return
	}
	web.VersionedCache(w, r, web.ContentVersion(body))
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write(body)
}

func solidClient(r *http.Request) bool { return r.Header.Get(solidClientHeader) == "solid" }

// lendReply は Solid の画面への答えです。行は0から数えます。
type lendReply struct {
	Location string              `json:"location,omitempty"`
	Recorded int64               `json:"recorded,omitempty"`
	Error    string              `json:"error,omitempty"`
	Fields   map[string]string   `json:"fields,omitempty"`
	Rows     map[int]lendRowNote `json:"rows,omitempty"`
}

type lendRowNote struct {
	Error  string `json:"error,omitempty"`
	Recent int64  `json:"recent,omitempty"`
}

func lendErrorReply(e *LendError) lendReply {
	rep := lendReply{Fields: map[string]string{}, Rows: map[int]lendRowNote{}}
	switch e.Field {
	case "due", "borrower":
		rep.Fields[e.Field] = fieldErrors[e.Field]
	case "lines":
		rep.Rows[0] = lendRowNote{Error: fieldErrors["lines"]}
	}
	for i, kind := range e.Rows {
		note := rep.Rows[i]
		switch kind {
		case rowUnavailable:
			note.Error = unavailableMessage
		case rowDuplicate:
			note.Error = duplicateMessage
		}
		rep.Rows[i] = note
	}
	for i, id := range e.Recent {
		note := rep.Rows[i]
		note.Recent = id
		rep.Rows[i] = note
	}
	return rep
}

func writeLendReply(w http.ResponseWriter, status int, rep lendReply) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(rep)
}

func lentReply(id int64) lendReply { return lendReply{Location: notice.URL(slipPath(id), "lent")} }
