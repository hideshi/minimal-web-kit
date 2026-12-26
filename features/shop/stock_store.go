package shop

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// migrateStock は、在庫の列が無ければ足します。前の版の DB の行はそのまま残り、どの商品も「在庫を数えない」、どの注文も「減らしていない」で始まります。
// 在庫がなくなったときの扱いは「売り切れにする」、注文の行の売り方は「在庫品か受注生産」で始まります。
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
	if hasWhenOut == 0 { // 在庫数の列を照らすので、その後に足す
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

// stockQuery は、まだ渡していない注文だけを状態の索引で絞ってから数えます（終わった注文が増えても重くならない。DD-16）。
const stockQuery = `SELECT t.item_id, t.on_hand, t.when_out, COALESCE(u.sold, 0), COALESCE(u.held, 0), COALESCE(u.own, 0)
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
	WHERE t.on_hand IS NOT NULL AND t.item_id IN (SELECT value FROM json_each(?))`

// stockOf は、在庫を数える商品の在庫数・売約済み・決済中を読みます。数えない商品は返しません。
// owner は、決済中のうち本人の分を分けるための匿名の所有者です（空なら分けない）。受注生産として売れた行は数えず、
// ご注文後に用意する行は数えます（売れる数の負の分が、これから用意する数になる）。
// 不変条件: SHOP-INV-76、SHOP-INV-86
func stockOf(ctx context.Context, q rowsQuerier, itemIDs []int64, owner string) (map[int64]*stock, error) {
	ids, err := json.Marshal(itemIDs)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, stockQuery, owner, string(ids))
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

// onHandOf は、今の在庫数を読みます。保存では、書き込みのトランザクション（c）の中で読みます。数えない商品と、まだ販売条件の無い項目は nil です。
func onHandOf(ctx context.Context, c querier, itemID int64) (*int, error) {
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

// errGoodsUnknown は、在庫数から減らした分のある注文を、商品が手元にあるかを選ばずにキャンセルにしようとしたことです。
var errGoodsUnknown = errors.New("shop: whether the goods are at hand is not chosen")

// moveStock は、注文の状態の変更（ch）に合わせて在庫数と、行の減らした数を変え、在庫数の増減の合計を返します。
// 注文を保存するトランザクションの中で、今の状態が ch.Before と同じことを確かめた後に呼びます。
// 渡した（発送済み・受け渡し済み）ら数量だけ減らし、足りなければ0で止めます。渡す前に戻したら減らした数だけ戻します。
// キャンセルでは、商品が手元にあるときだけ戻します。今は数えていない商品と、消えた項目の在庫数は変えません。
// 不変条件: SHOP-INV-73、SHOP-INV-77、SHOP-INV-84
func moveStock(ctx context.Context, c *sql.Conn, orderID int64, ch orderChange) (change int, err error) {
	if delivered(ch.Before) == delivered(ch.Status) {
		return 0, nil
	}
	var before, taken, after int
	const onHand = `SELECT COALESCE(SUM(on_hand), 0) FROM shop_item_terms WHERE item_id IN (SELECT item_id FROM shop_order_lines WHERE order_id = ?)`
	if err := c.QueryRowContext(ctx, onHand, orderID).Scan(&before); err != nil {
		return 0, err
	}
	if err := c.QueryRowContext(ctx, `SELECT COALESCE(SUM(stock_taken), 0) FROM shop_order_lines WHERE order_id = ?`, orderID).Scan(&taken); err != nil {
		return 0, err
	}
	if delivered(ch.Status) {
		if _, err := c.ExecContext(ctx, `UPDATE shop_order_lines SET stock_taken = MIN(quantity, t.on_hand) FROM shop_item_terms t
			WHERE order_id = ? AND t.item_id = shop_order_lines.item_id AND t.on_hand IS NOT NULL AND shop_order_lines.made_to_order = 0`, orderID); err != nil {
			return 0, err
		}
		if _, err := c.ExecContext(ctx, `UPDATE shop_item_terms SET on_hand = on_hand - l.stock_taken FROM shop_order_lines l
			WHERE l.order_id = ? AND l.item_id = shop_item_terms.item_id AND l.stock_taken > 0`, orderID); err != nil {
			return 0, err
		}
	} else {
		if ch.Status == statusCancelled && taken > 0 && ch.Goods == "" {
			return 0, errGoodsUnknown
		}
		if ch.Status != statusCancelled || ch.Goods == goodsHere {
			// 数えていない商品（NULL）は、足しても NULL のまま
			if _, err := c.ExecContext(ctx, `UPDATE shop_item_terms SET on_hand = MIN(on_hand + l.stock_taken, ?) FROM shop_order_lines l
				WHERE l.order_id = ? AND l.item_id = shop_item_terms.item_id AND l.stock_taken > 0`, maxOnHand, orderID); err != nil {
				return 0, err
			}
		}
		if _, err := c.ExecContext(ctx, `UPDATE shop_order_lines SET stock_taken = 0 WHERE order_id = ?`, orderID); err != nil {
			return 0, err
		}
	}
	if err := c.QueryRowContext(ctx, onHand, orderID).Scan(&after); err != nil {
		return 0, err
	}
	return after - before, nil
}

// listedItem は、在庫の一覧の1商品です。Stock が nil なら、在庫を数えていない商品です。
type listedItem struct {
	ID              int64
	Title           string
	Draft, Unpriced bool
	Stock           *stock
}

// StockList は、在庫を数えている商品を売れる数の少ない順（同じなら新しい順）に、数えていない商品（価格があり、受注生産でないもの）を
// 新しい順に返します。
// 不変条件: SHOP-INV-76
func (s *Store) StockList(ctx context.Context) (counted, uncounted []listedItem, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id, i.title, i.status = 'draft', t.price_yen IS NULL, t.on_hand IS NOT NULL
		FROM shop_item_terms t JOIN catalog_items i ON i.id = t.item_id
		WHERE t.on_hand IS NOT NULL OR (t.price_yen IS NOT NULL AND t.made_to_order = 0)
		ORDER BY i.id DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var it listedItem
		var counts bool
		if err := rows.Scan(&it.ID, &it.Title, &it.Draft, &it.Unpriced, &counts); err != nil {
			return nil, nil, err
		}
		if counts {
			counted, ids = append(counted, it), append(ids, it.ID)
		} else {
			uncounted = append(uncounted, it)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, nil, err
	}
	stocks, err := stockOf(ctx, s.db, ids, "")
	if err != nil {
		return nil, nil, err
	}
	for i := range counted {
		counted[i].Stock = stocks[counted[i].ID]
	}
	// 2回の読み取りの間に数えるのをやめた商品は、今回は出さない
	counted = slices.DeleteFunc(counted, func(it listedItem) bool { return it.Stock == nil })
	slices.SortStableFunc(counted, func(a, b listedItem) int { return cmp.Compare(a.Stock.sellable(), b.Stock.sellable()) })
	return counted, uncounted, nil
}
