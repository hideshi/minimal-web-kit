package shop

import (
	"context"
	"errors"
	"path/filepath"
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
