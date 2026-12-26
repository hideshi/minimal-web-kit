package shop

import (
	"context"
	"database/sql"
	"errors"

	"minimal-web-kit/internal/store"
)

// errSoldOut は、在庫を数える項目が売り切れのときのエラーです（自分の決済待ちの分は売れる数に数える）。
var errSoldOut = errors.New("shop item_sold_out")

// errUnavailable は、公開中で価格のある項目ではないときのエラーです（DD-5 の item_unavailable）。
var errUnavailable = errors.New("shop item_unavailable")

// limitError は、上限を超えるときのエラーです（DD-5 の quantity_limit）。InCart は今カートにある数、Limit はその項目の上限です。
// ByStock は、上限が1回の注文の上限でなく、売れる数で決まったことです（SHOP-INV-80）。
type limitError struct {
	InCart, Limit int
	ByStock       bool
}

func (*limitError) Error() string { return "shop quantity_limit" }

// cartLimitError は、カートの画面から送られた行のうち、上限を超えるものです（項目 → 今の数と上限）。
type cartLimitError map[int64]limitError

func (cartLimitError) Error() string { return "shop quantity_limit" }

// cartLine は、カートの1行と、今の項目の状態です。
// 項目が削除されていれば Exists が false、公開中で価格があり、売り切れでなければ Buyable が true です。
type cartLine struct {
	ItemID      int64
	Quantity    int
	SeenPrice   int // 入れたとき、または最後に今の価格を見せた画面から送ったときの単価
	Exists      bool
	Published   bool
	Title       string
	PriceYen    int // 今の価格。空なら0
	MadeToOrder bool
	LeadTime    string
	Buyable     bool
	SoldOut     bool   // 公開中で価格はあるが、本人に売れる数が無い
	Limit       int    // 今の項目の1回の注文の上限（決めていなければ3）と、本人に売れる数の、小さい方
	ByStock     bool   // Limit が売れる数で決まった
	Counted     bool   // 在庫を数える項目
	Left        int    // 在庫を数える項目の、本人に売れる数（足りなければ負の数。数えない項目は0）
	AfterOrder  string // 在庫が足りず、ご注文後に用意する行の用意のしかた（SHOP-INV-86）。空は在庫品か受注生産
	ClassID     int64  // 今の項目の送料区分（空や消した区分なら既定の区分。SHOP-INV-17）
}

// CartLines は、所有者のカートの行を、入れた順に読みます。所有者で必ず絞ります（SHOP-INV-7）。
// 不変条件: SHOP-INV-7、SHOP-INV-11、SHOP-INV-80、SHOP-INV-86
func (s *Store) CartLines(ctx context.Context, owner string, now int64) ([]cartLine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.item_id, l.quantity, l.seen_price_yen,
			i.id IS NOT NULL,
			COALESCE(i.status = 'published' AND (i.publish_at IS NULL OR i.publish_at <= ?), 0),
			COALESCE(i.title, ''), COALESCE(t.price_yen, 0), COALESCE(t.made_to_order, 0), COALESCE(t.lead_time, ''), COALESCE(t.max_quantity, 0),
			COALESCE(t.class_id, (SELECT id FROM shop_classes WHERE is_default = 1), 0)
		FROM shop_cart_lines l
		LEFT JOIN catalog_items i ON i.id = l.item_id
		LEFT JOIN shop_item_terms t ON t.item_id = l.item_id
		WHERE l.owner_id = ?
		ORDER BY l.added_at, l.item_id`, now, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []cartLine
	for rows.Next() {
		var l cartLine
		var exists, published, mto int
		if err := rows.Scan(&l.ItemID, &l.Quantity, &l.SeenPrice, &exists, &published, &l.Title, &l.PriceYen, &mto, &l.LeadTime, &l.Limit, &l.ClassID); err != nil {
			return nil, err
		}
		l.Exists, l.Published, l.MadeToOrder = exists == 1, published == 1, mto == 1
		l.Buyable = l.Exists && l.Published && l.PriceYen > 0
		l.Limit = limitOf(l.Limit)
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].ItemID
	}
	stocks, err := stockOf(ctx, s.db, ids, owner)
	if err != nil {
		return nil, err
	}
	for i := range out {
		l := &out[i]
		s := stocks[l.ItemID]
		l.Limit, l.ByStock = quantityLimit(l.Limit, s)
		if s != nil {
			l.Counted, l.Left, l.AfterOrder = true, s.sellableToOwner(), s.afterOrder(l.Quantity)
		}
		l.SoldOut = l.Buyable && l.Limit == 0
		l.Buyable = l.Buyable && !l.SoldOut
	}
	return out, nil
}

// querier は、読む口です（*sql.DB と *sql.Conn）。
type querier interface {
	rowsQuerier
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// saleItem は、買える項目の価格と、本人が選べる数の上限です。ByStock は、上限が売れる数で決まったことです。
type saleItem struct {
	Price, Limit int
	ByStock      bool
}

// purchasable は、公開中で価格のある項目の価格と、owner（空なら所有者なし）が選べる数の上限を読みます。
// 公開中で価格のある項目でなければ errUnavailable、売り切れなら errSoldOut です。
// 不変条件: SHOP-INV-3、SHOP-INV-6、SHOP-INV-80
func purchasable(ctx context.Context, q querier, itemID int64, owner string, now int64) (item saleItem, err error) {
	var limit int
	err = q.QueryRowContext(ctx, `SELECT t.price_yen, COALESCE(t.max_quantity, 0) FROM catalog_items i JOIN shop_item_terms t ON t.item_id = i.id
		WHERE i.id = ? AND i.status = 'published' AND (i.publish_at IS NULL OR i.publish_at <= ?) AND t.price_yen IS NOT NULL AND t.price_yen > 0`,
		itemID, now).Scan(&item.Price, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		return item, errUnavailable
	}
	if err != nil {
		return item, err
	}
	stocks, err := stockOf(ctx, q, []int64{itemID}, owner)
	if err != nil {
		return item, err
	}
	if item.Limit, item.ByStock = quantityLimit(limitOf(limit), stocks[itemID]); item.Limit == 0 {
		return item, errSoldOut
	}
	return item, nil
}

// CartQuantity は、所有者のカートにある項目の数です。無ければ0です。
func (s *Store) CartQuantity(ctx context.Context, owner string, itemID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT quantity FROM shop_cart_lines WHERE owner_id = ? AND item_id = ?`, owner, itemID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// CartCount は、所有者のカートの数量の合計です。空なら0です。今は買えない行も、カートに残っている間は数えます。
// 不変条件: SHOP-INV-7、SHOP-INV-12
func (s *Store) CartCount(ctx context.Context, owner string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(quantity), 0) FROM shop_cart_lines WHERE owner_id = ?`, owner).Scan(&n)
	return n, err
}

// AddToCart は、所有者のカートに項目を qty 個足します。足して上限（1回の注文の上限か売れる数の小さい方）を超えるなら
// 何も変えず limitError を返します。
// 行の単価は、今の価格（この要求で見せた価格）にそろえます。
// 不変条件: SHOP-INV-3、SHOP-INV-6、SHOP-INV-7、SHOP-INV-10、SHOP-INV-80
func (s *Store) AddToCart(ctx context.Context, owner string, itemID int64, qty int, now int64) error {
	return store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		item, err := purchasable(ctx, c, itemID, owner, now)
		if err != nil {
			return err
		}
		var inCart int
		err = c.QueryRowContext(ctx, `SELECT quantity FROM shop_cart_lines WHERE owner_id = ? AND item_id = ?`, owner, itemID).Scan(&inCart)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if inCart+qty > item.Limit {
			return &limitError{InCart: inCart, Limit: item.Limit, ByStock: item.ByStock}
		}
		_, err = c.ExecContext(ctx, `INSERT INTO shop_cart_lines (owner_id, item_id, quantity, seen_price_yen, added_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (owner_id, item_id) DO UPDATE SET quantity = quantity + excluded.quantity, seen_price_yen = excluded.seen_price_yen, updated_at = excluded.updated_at`,
			owner, itemID, qty, item.Price, now, now)
		return err
	})
}

// cartChange は、カートの画面から送られた1行の数量と、その画面で見せた単価です。ShownPrice が0なら単価は送られていません。
type cartChange struct {
	ItemID     int64
	Quantity   int
	ShownPrice int
}

// UpdateCart は、所有者のカートにある行だけを変えます（無い項目は足さない）。数量0の行は外します。
// 行を、今の数より多く、かつその項目の上限より多くする要求があれば、何も変えず cartLimitError を返します。上限は、売れる数の方が小さければ売れる数です
// （上限を下げた後の行は、今の数のままなら送れる。SHOP-INV-70）。
// 送られた単価が今の価格と同じときだけ、行の単価を今の価格にそろえます（前の価格の画面から送られたときは、そろえない）。
// 不変条件: SHOP-INV-6、SHOP-INV-7、SHOP-INV-10、SHOP-INV-70、SHOP-INV-80
func (s *Store) UpdateCart(ctx context.Context, owner string, changes []cartChange, now int64) error {
	return store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		over := cartLimitError{}
		fixed := map[int64]bool{}
		ids := make([]int64, len(changes))
		for i, ch := range changes {
			ids[i] = ch.ItemID
		}
		stocks, err := stockOf(ctx, c, ids, owner)
		if err != nil {
			return err
		}
		for _, ch := range changes {
			var inCart, limit int
			err := c.QueryRowContext(ctx, `SELECT l.quantity, COALESCE(t.max_quantity, 0) FROM shop_cart_lines l
				LEFT JOIN shop_item_terms t ON t.item_id = l.item_id
				WHERE l.owner_id = ? AND l.item_id = ?`, owner, ch.ItemID).Scan(&inCart, &limit)
			if errors.Is(err, sql.ErrNoRows) {
				continue // カートに無い項目は変えない
			}
			if err != nil {
				return err
			}
			// 買えない行（売り切れを含む）は、今の数か0だけを受ける。ほかの数は変えずに残す（SCR-3 の選択肢。CR-5）
			if ch.Quantity != 0 && ch.Quantity != inCart {
				if _, perr := purchasable(ctx, c, ch.ItemID, owner, now); errors.Is(perr, errUnavailable) || errors.Is(perr, errSoldOut) {
					fixed[ch.ItemID] = true
					continue
				} else if perr != nil {
					return perr
				}
			}
			if limit, byStock := quantityLimit(limitOf(limit), stocks[ch.ItemID]); ch.Quantity > limit && ch.Quantity > inCart {
				over[ch.ItemID] = limitError{InCart: inCart, Limit: limit, ByStock: byStock}
			}
		}
		if len(over) > 0 {
			return over
		}
		for _, ch := range changes {
			if fixed[ch.ItemID] {
				continue
			}
			if ch.Quantity == 0 {
				if _, err := c.ExecContext(ctx, `DELETE FROM shop_cart_lines WHERE owner_id = ? AND item_id = ?`, owner, ch.ItemID); err != nil {
					return err
				}
				continue
			}
			if _, err := c.ExecContext(ctx, `UPDATE shop_cart_lines SET quantity = ?, updated_at = ? WHERE owner_id = ? AND item_id = ?`,
				ch.Quantity, now, owner, ch.ItemID); err != nil {
				return err
			}
			if ch.ShownPrice <= 0 {
				continue
			}
			if _, err := c.ExecContext(ctx, `UPDATE shop_cart_lines SET seen_price_yen = ?
				WHERE owner_id = ? AND item_id = ? AND ? = (SELECT t.price_yen FROM shop_item_terms t WHERE t.item_id = shop_cart_lines.item_id)`,
				ch.ShownPrice, owner, ch.ItemID, ch.ShownPrice); err != nil {
				return err
			}
		}
		return nil
	})
}

// ItemTitle は、項目の題名を読みます（上限の画面に出す。公開中で価格のある項目だけを呼ぶ）。
func (s *Store) ItemTitle(ctx context.Context, itemID int64) (string, error) {
	var title string
	err := s.db.QueryRowContext(ctx, `SELECT title FROM catalog_items WHERE id = ?`, itemID).Scan(&title)
	return title, err
}
