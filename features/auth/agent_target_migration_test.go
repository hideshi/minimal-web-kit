package auth

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"minimal-web-kit/internal/store"
)

func columnsOf(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// TestMigrateAgentTargets は、連携先のMCPのための列と索引が、新しいDB・今の版のDB（列が無い）・ロールの移行が要る古いDBで
// そろい、2回目の起動で何もせず、今の行を変えず、CHECK と一意の索引と外部キーが効くことを確かめる。
// 不変条件: AUTH-INV-31
func TestMigrateAgentTargets(t *testing.T) {
	newDB := func(t *testing.T) *sql.DB {
		s, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "a.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s.DB()
	}
	for name, open := range map[string]func(t *testing.T) *sql.DB{
		"new":       newDB,
		"old roles": func(t *testing.T) *sql.DB { db, _ := oldRolesDB(t, "('admin', 'member')"); return db },
		"current version": func(t *testing.T) *sql.DB {
			db := newDB(t)
			if _, err := db.Exec(migrationSQL); err != nil { // 列の無い今の版
				t.Fatal(err)
			}
			// 移行の前からある、このシステムのMCPのトークン
			for _, q := range []string{
				"INSERT INTO auth_oidc_clients (client_id, label, redirect_uri) VALUES ('pre', 'Claude', 'http://localhost/callback')",
				"INSERT INTO auth_agent_clients (client_id) VALUES ('pre')",
				`INSERT INTO auth_agent_tokens (token_hash, request_id, client_id, sub, resource, scope, account_epoch, client_epoch, grant_epoch, created_at, expires_at)
					VALUES ('pre', 'r', 'pre', 's', 'r', 'mcp', '1', '1', '1', 1, 2)`,
			} {
				if _, err := db.Exec(q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			return db
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := open(t)
			for range 2 { // 2回目の起動は何もしない
				if err := Migrate(db); err != nil {
					t.Fatal(err)
				}
			}
			if name == "current version" {
				// 前からのトークンは、連携先を持たない（このシステムのMCPのトークンとして確かめられる）形で残る
				var n int
				if err := db.QueryRow("SELECT COUNT(*) FROM auth_agent_tokens WHERE token_hash = 'pre' AND target_client_id IS NULL AND target_client_epoch IS NULL AND target_grant_epoch IS NULL").Scan(&n); err != nil || n != 1 {
					t.Errorf("the token from before the migration: %d %v", n, err)
				}
			}
			if !slices.Contains(columnsOf(t, db, "auth_oidc_clients"), "agent_resource") {
				t.Error("agent_resource missing")
			}
			for _, table := range []string{"auth_agent_requests", "auth_agent_tokens"} {
				cols := columnsOf(t, db, table)
				for _, c := range []string{"target_client_id", "target_client_epoch", "target_grant_epoch"} {
					if !slices.Contains(cols, c) {
						t.Errorf("%s.%s missing", table, c)
					}
				}
			}
			mustExec := func(q string, args ...any) {
				t.Helper()
				if _, err := db.Exec(q, args...); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			mustExec("INSERT INTO auth_oidc_clients (client_id, label, redirect_uri) VALUES ('b', 'B', 'https://b.example/admin/sso/callback'), ('c', 'C', 'https://c.example/admin/sso/callback'), ('agent', 'Claude', 'http://localhost/callback')")
			mustExec("INSERT INTO auth_agent_clients (client_id) VALUES ('agent')")
			// 一意の索引: NULL は何件でもよく、値は1件だけ
			mustExec("UPDATE auth_oidc_clients SET agent_resource = 'https://b.example/mcp' WHERE client_id = 'b'")
			if _, err := db.Exec("UPDATE auth_oidc_clients SET agent_resource = 'https://b.example/mcp' WHERE client_id = 'c'"); err == nil {
				t.Error("duplicate agent_resource was accepted")
			}
			req := func(id, target string, ce, ge any, sub string) error {
				var tgt any
				if target != "" {
					tgt = target
				}
				_, err := db.Exec(`INSERT INTO auth_agent_requests (request_id, flow_hash, client_id, redirect_uri, state, challenge, resource, scope, sub, expires_at, target_client_id, target_client_epoch, target_grant_epoch)
					VALUES (?, 'f', 'agent', 'http://localhost/cb', 's', 'c', 'r', 'mcp', ?, 1, ?, ?, ?)`, id, sub, tgt, ce, ge)
				return err
			}
			// 要求の表の3つの形
			for _, c := range []struct {
				id, target string
				ce, ge     any
				sub        string
			}{{"own", "", nil, nil, ""}, {"pending", "b", nil, nil, ""}, {"approved", "b", 1, 1, "s"}} {
				if err := req(c.id, c.target, c.ce, c.ge, c.sub); err != nil {
					t.Errorf("%s: %v", c.id, err)
				}
			}
			for _, c := range []struct {
				id, target string
				ce, ge     any
				sub        string
			}{{"half", "b", 1, nil, "s"}, {"no-target", "", 1, 1, "s"}, {"pending-with-sub", "b", nil, nil, "s"}, {"approved-no-sub", "b", 1, 1, ""}, {"fk", "nope", nil, nil, ""}} {
				if err := req(c.id, c.target, c.ce, c.ge, c.sub); err == nil {
					t.Errorf("%s was accepted", c.id)
				}
			}
			tok := func(hash, target string, ce, ge any) error {
				var tgt any
				if target != "" {
					tgt = target
				}
				_, err := db.Exec(`INSERT INTO auth_agent_tokens (token_hash, request_id, client_id, sub, resource, scope, account_epoch, client_epoch, grant_epoch, created_at, expires_at, target_client_id, target_client_epoch, target_grant_epoch)
					VALUES (?, 'r', 'agent', 's', 'r', 'mcp', '1', '1', '1', 1, 2, ?, ?, ?)`, hash, tgt, ce, ge)
				return err
			}
			if err := tok("own", "", nil, nil); err != nil {
				t.Errorf("own token: %v", err)
			}
			if err := tok("target", "b", 1, 1); err != nil {
				t.Errorf("target token: %v", err)
			}
			if err := tok("half", "b", 1, nil); err == nil {
				t.Error("half token was accepted")
			}
			// 連携先を消すと、その連携先を対象にする要求・トークンが消え、このシステムのMCPの行は残る
			mustExec("DELETE FROM auth_oidc_clients WHERE client_id = 'b'")
			var reqs, toks int
			_ = db.QueryRow("SELECT COUNT(*) FROM auth_agent_requests").Scan(&reqs)
			_ = db.QueryRow("SELECT COUNT(*) FROM auth_agent_tokens WHERE token_hash <> 'pre'").Scan(&toks)
			if reqs != 1 || toks != 1 {
				t.Errorf("after deleting the client: %d requests, %d tokens", reqs, toks)
			}
		})
	}
}
