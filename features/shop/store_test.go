package shop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"minimal-web-kit/internal/store"
)

// TestSaveRates_OnlyAddressMethods は、送料の表の保存が、住所の要らない受け取り方を拒み、表の行を作らないことを確かめます。
// 画面の処理も同じ確かめをするが、読み書きの層でも守る（TC-56 の送料の表の部分）。
// 不変条件: SHOP-INV-61
func TestSaveRates_OnlyAddressMethods(t *testing.T) {
	s, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "shop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	db := s.DB()
	if _, err := db.Exec(migrationSQL); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st := NewStore(db)
	if err := st.ApplyPreset(ctx, presets[0]); err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO shop_methods (name, description, needs_address, flat_yen, sort) VALUES ('手渡し', '相談します。', 0, 0, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	hand, _ := res.LastInsertId()
	var zone, class int64
	if err := db.QueryRow(`SELECT (SELECT id FROM shop_zones), (SELECT id FROM shop_classes WHERE is_default = 1)`).Scan(&zone, &class); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRates(ctx, hand, map[rateCell]int{{zone, class}: 500}); !errors.Is(err, errNotFound) {
		t.Errorf("SaveRates for a hand-over method = %v, want errNotFound", err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM shop_rates`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rates = %d (%v), want 0", n, err)
	}
}

// TestStockQuery_ReadsOnlyOpenOrders は、終わった注文が増えても、在庫の読み取りがまだ渡していない注文だけを索引で引くことを
// 実行計画で確かめます（TC-324）。
func TestStockQuery_ReadsOnlyOpenOrders(t *testing.T) {
	s, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "shop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	db := s.DB()
	if _, err := db.Exec(migrationSQL); err != nil {
		t.Fatal(err)
	}
	if err := migrateStock(db); err != nil {
		t.Fatal(err)
	}
	// 1000 件に1件だけが、まだ渡していない注文
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20020)
		INSERT INTO shop_orders (id, number, status, method_name, needs_address, items_total_yen, shipping_yen, total_yen, stripe_session_id, stripe_expires_at, consent, created_at, updated_at)
		SELECT i, 'ORD-' || i, CASE WHEN i > 20000 THEN 'paid' ELSE 'shipped' END, '宅配便', 1, 1000, 0, 1000, 'cs_' || i, 1, 0, 1, i FROM n;
		CREATE TABLE catalog_items (id INTEGER PRIMARY KEY);
		INSERT INTO catalog_items (id) VALUES (1);
		INSERT INTO shop_item_terms (item_id, price_yen, on_hand) VALUES (1, 1000, 50);
		INSERT INTO shop_order_lines (order_id, line_no, item_id, name, unit_price_yen, quantity, made_to_order, lead_time) SELECT id, 1, 1, '棒', 1000, 1, 0, '' FROM shop_orders`); err != nil {
		t.Fatal(err)
	}
	stocks, err := stockOf(context.Background(), db, []int64{1}, "")
	if err != nil || stocks[1] == nil || stocks[1].Sold != 20 || stocks[1].Held != 0 {
		t.Fatalf("stock = %+v (%v), want 20 sold", stocks[1], err)
	}
	rows, err := db.Query("EXPLAIN QUERY PLAN "+stockQuery, "", "[1]")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	text := strings.Join(plan, "\n")
	if !strings.Contains(text, "SEARCH o USING INDEX idx_shop_orders_status (status=?)") || strings.Contains(text, "SCAN o") || strings.Contains(text, "SCAN l") {
		t.Errorf("the plan reads finished orders:\n%s", text)
	}
}
