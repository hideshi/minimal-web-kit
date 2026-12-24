package shop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// migrateStock は、在庫の列が無ければ足します。前の版の DB の行はそのまま残り、どの商品も「在庫を数えない」、どの注文も「減らしていない」で始まります。
// 手元の数がなくなったときの扱いは「売り切れにする」、注文の行の売り方は「在庫品か受注生産」で始まります。
// 不変条件: SHOP-INV-73、SHOP-INV-74、SHOP-INV-85
func migrateStock(db *sql.DB) error {
	var hasOnHand, hasTaken, hasWhenOut, hasAfterOrder int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM pragma_table_info('shop_item_terms') WHERE name = 'on_hand'),
		(SELECT COUNT(*) FROM pragma_table_info('shop_order_lines') WHERE name = 'stock_taken'),
		(SELECT COUNT(*) FROM pragma_table_info('shop_item_terms') WHERE name = 'when_out'),
		(SELECT COUNT(*) FROM pragma_table_info('shop_order_lines') WHERE name = 'after_order')`).Scan(&hasOnHand, &hasTaken, &hasWhenOut, &hasAfterOrder); err != nil {
		return err
	}
	if hasOnHand == 0 {
		if _, err := db.Exec(`ALTER TABLE shop_item_terms ADD COLUMN on_hand INTEGER
			CHECK (on_hand IS NULL OR (typeof(on_hand) = 'integer' AND on_hand BETWEEN 0 AND 9999 AND made_to_order = 0))`); err != nil {
			return err
		}
	}
	if hasTaken == 0 {
		if _, err := db.Exec(`ALTER TABLE shop_order_lines ADD COLUMN stock_taken INTEGER NOT NULL DEFAULT 0
			CHECK (typeof(stock_taken) = 'integer' AND stock_taken BETWEEN 0 AND quantity)`); err != nil {
			return err
		}
	}
	if hasWhenOut == 0 { // 手元の数の列を照らすので、その後に足す
		if _, err := db.Exec(`ALTER TABLE shop_item_terms ADD COLUMN when_out TEXT NOT NULL DEFAULT ''
			CHECK (when_out = '' OR (when_out IN ('make', 'order') AND on_hand IS NOT NULL AND lead_time <> ''))`); err != nil {
			return err
		}
	}
	if hasAfterOrder == 0 {
		if _, err := db.Exec(`ALTER TABLE shop_order_lines ADD COLUMN after_order TEXT NOT NULL DEFAULT ''
			CHECK (after_order IN ('', 'make', 'order'))`); err != nil {
			return err
		}
	}
	return nil
}

// rowsQuerier は、DB そのものと、書き込みのトランザクションのどちらからも読むための口です。
type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// stockOf は、在庫を数える商品の手元の数・売約済み・決済中を読みます。数えない商品は返しません。
// owner は、決済中のうち本人の分を分けるための匿名の所有者です（空なら分けない）。受注生産として売れた行は数えず、
// ご注文後に用意する行は数えます（売れる数の負の分が、これから用意する数になる）。
// 不変条件: SHOP-INV-76、SHOP-INV-86
func stockOf(ctx context.Context, q rowsQuerier, itemIDs []int64, owner string) (map[int64]*stock, error) {
	ids, err := json.Marshal(itemIDs)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT t.item_id, t.on_hand, t.when_out, COALESCE(u.sold, 0), COALESCE(u.held, 0), COALESCE(u.own, 0)
		FROM shop_item_terms t
		LEFT JOIN (
			SELECT l.item_id,
				SUM(CASE WHEN o.status = 'pending' THEN 0 ELSE l.quantity END) AS sold,
				SUM(CASE WHEN o.status = 'pending' THEN l.quantity ELSE 0 END) AS held,
				SUM(CASE WHEN o.status = 'pending' AND o.owner_id = ? THEN l.quantity ELSE 0 END) AS own
			FROM shop_orders o JOIN shop_order_lines l ON l.order_id = o.id
			WHERE o.status IN ('pending', 'paid', 'making') AND l.made_to_order = 0
			GROUP BY l.item_id
		) u ON u.item_id = t.item_id
		WHERE t.on_hand IS NOT NULL AND t.item_id IN (SELECT value FROM json_each(?))`, owner, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*stock{}
	for rows.Next() {
		var id int64
		var s stock
		if err := rows.Scan(&id, &s.OnHand, &s.WhenOut, &s.Sold, &s.Held, &s.OwnHeld); err != nil {
			return nil, err
		}
		out[id] = &s
	}
	return out, rows.Err()
}

// onHandOf は、書き込みのトランザクションの中で、今の手元の数を読みます。数えない商品と、まだ販売条件の無い項目は nil です。
func onHandOf(ctx context.Context, c *sql.Conn, itemID int64) (*int, error) {
	var n sql.NullInt64
	err := c.QueryRowContext(ctx, "SELECT on_hand FROM shop_item_terms WHERE item_id = ?", itemID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !n.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v := int(n.Int64)
	return &v, nil
}
