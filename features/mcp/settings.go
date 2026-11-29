package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
	"minimal-web-kit/internal/web"
	"minimal-web-kit/internal/web/notice"
)

type setting struct {
	Enabled    bool
	Generation int64
}

type settingsStore struct {
	db  *sql.DB
	now func() time.Time
}

func (s *settingsStore) all(ctx context.Context) (map[string]setting, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT feature, enabled, generation FROM mcp_feature_settings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]setting{}
	for rows.Next() {
		var name string
		var v setting
		if err := rows.Scan(&name, &v.Enabled, &v.Generation); err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, rows.Err()
}

// set は有効・無効を変え、世代を進めます。同じ値でも世代は進み、古い確認は使えなくなります（MCP-INV-5）。
func (s *settingsStore) set(ctx context.Context, feature string, enabled bool) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mcp_feature_settings (feature, enabled, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (feature) DO UPDATE SET enabled = excluded.enabled, generation = generation + 1, updated_at = excluded.updated_at`,
		feature, enabled, s.now().Unix())
	return err
}

type settingRow struct {
	Name, Label string
	Enabled     bool
	Notice      bool // 有効にする前に確認の画面を出す
	Reads       int
	Writes      int
}

var settingsMessages = notice.Messages{"enabled": "MCPを有効にしました。", "disabled": "MCPを無効にしました。"}

func (f *Feature) handleSettings(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	settings, err := f.store.all(r.Context())
	if err != nil {
		f.logger.Error("mcp settings read failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	rows := f.settingRows(settings)
	data := s.PageData("MCPの設定", "/admin/mcp")
	data["Rows"] = rows
	data["IsAdmin"] = s.IsAdmin()
	data["Notice"] = settingsMessages.From(r)
	if managed := f.auth.ClientsManagedAt(); managed != "" {
		// 接続は認証基盤で管理する（MCP-INV-10）。つなぎ方に要るこのシステムのMCPのURLを出す
		data["ManagedAt"] = managed
		data["Resource"] = f.auth.Resource()
	} else if s.IsAdmin() {
		if err := f.addClientData(r.Context(), data, clientInput{Redirect: defaultRedirect}); err != nil {
			f.logger.Error("mcp clients read failed", web.RequestIDAttr(w))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
	}
	f.render(w, http.StatusOK, "admin_mcp.html", data)
}

func (f *Feature) settingRows(settings map[string]setting) []settingRow {
	var rows []settingRow
	for _, u := range f.units {
		row := settingRow{Name: u.name, Label: u.label, Enabled: settings[u.name].Enabled, Notice: u.notice != ""}
		for _, t := range u.tools {
			if t.Effect == features.MCPRead {
				row.Reads++
			} else {
				row.Writes++
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (f *Feature) render(w http.ResponseWriter, status int, page string, data map[string]any) {
	web.NoTransform(w)
	var buf bytes.Buffer
	if err := f.pages[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		f.logger.Error("mcp render failed", web.RequestIDAttr(w))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// enableNotice は、機能が有効化の前に見せる注意を返します。無ければ空です。
func enableNotice(m features.MCPFeature) string {
	if n, ok := m.(features.MCPEnableNoticeFeature); ok {
		return n.MCPEnableNotice()
	}
	return ""
}

// unitFor は、名前の単位を返します。無ければ false です。
func (f *Feature) unitFor(name string) (unit, bool) {
	for _, u := range f.units {
		if u.name == name {
			return u, true
		}
	}
	return unit{}, false
}

// handleEnablePage は、有効化の前の確認の画面です。何も変えません。注意を持たない機能には出しません。
func (f *Feature) handleEnablePage(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	name := r.PathValue("feature")
	u, ok := f.unitFor(name)
	if !ok || u.notice == "" {
		http.NotFound(w, r)
		return
	}
	data := s.PageData("MCPの有効化の確認", "/admin/mcp")
	data["Name"], data["Label"], data["Message"] = name, u.label, u.notice
	f.render(w, http.StatusOK, "admin_mcp_enable.html", data)
}

func (f *Feature) handleChange(enabled bool) func(http.ResponseWriter, *http.Request, features.AdminSession) {
	return func(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
		name := r.PathValue("feature")
		u, known := f.unitFor(name)
		if !known {
			http.NotFound(w, r)
			return
		}
		// 注意を持つ機能は、確認の画面を経る。誤操作を防ぐ確認で、権限の境界ではない
		// 不変条件: MCP-INV-12
		if enabled && r.PostForm.Get("confirmed") != "1" && u.notice != "" {
			http.Redirect(w, r, "/admin/mcp/features/"+name+"/enable", http.StatusSeeOther) // #nosec G710 -- name は登録済みの単位の名前（unitFor で確かめた）で、行き先は自サイトの固定のパス
			return
		}
		err := f.store.set(r.Context(), name, enabled)
		if store.Busy(err) {
			web.WriteBusy(w)
			return
		} else if err != nil && !errors.Is(err, context.Canceled) {
			f.logger.Error("mcp settings write failed", web.RequestIDAttr(w))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if err == nil { // 要求が取り消されて書けなかったときは記録しない（運営者への通知が数える）
			f.logger.Info("mcp setting changed", slog.String("feature", name), slog.Bool("enabled", enabled))
		}
		key := "disabled"
		if enabled {
			key = "enabled"
		}
		notice.Redirect(w, r, "/admin/mcp", key)
	}
}
