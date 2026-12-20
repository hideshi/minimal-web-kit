package shop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// errUnexpectedValue は、拡張の口に、この拡張が作っていない値が渡されたときの不具合です。
var errUnexpectedValue = errors.New("shop: unexpected extension value")

// Store は物販の表を読み書きします。SQL の文は固定の文字列だけで作り、値は ? で渡します。
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// storedTerms は、保存した販売条件と、送料区分の名前（区分が空なら既定の区分の名前）です。
type storedTerms struct {
	itemTerms
	ClassName string
}

// ItemTerms は、項目の販売条件を読みます。行が無ければ空の条件（売らない）です。
func (s *Store) ItemTerms(ctx context.Context, itemID int64) (itemTerms, error) {
	terms, err := s.ItemTermsFor(ctx, []int64{itemID})
	if err != nil {
		return itemTerms{}, err
	}
	return terms[itemID].itemTerms, nil
}

// ItemTermsFor は、項目ごとの販売条件を読みます。行の無い項目は返しません。
func (s *Store) ItemTermsFor(ctx context.Context, itemIDs []int64) (map[int64]storedTerms, error) {
	ids, err := json.Marshal(itemIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.item_id, COALESCE(t.price_yen, 0), t.made_to_order, t.lead_time, COALESCE(c.name, d.name, '')
		FROM shop_item_terms t
		LEFT JOIN shop_classes c ON c.id = t.class_id
		LEFT JOIN shop_classes d ON d.is_default = 1
		WHERE t.item_id IN (SELECT value FROM json_each(?))`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]storedTerms{}
	for rows.Next() {
		var id int64
		var t storedTerms
		var mto int
		if err := rows.Scan(&id, &t.PriceYen, &mto, &t.LeadTime, &t.ClassName); err != nil {
			return nil, err
		}
		t.MadeToOrder = mto == 1
		out[id] = t
	}
	return out, rows.Err()
}

// SaveItemTerms は、カタログの保存のトランザクション（c）の中で販売条件を書きます。送料区分は変えません（区分の選択は TASK-4）。
// 不変条件: SHOP-INV-1、SHOP-INV-5
func (s *Store) SaveItemTerms(ctx context.Context, c *sql.Conn, itemID int64, t itemTerms) error {
	var price any
	if t.PriceYen > 0 {
		price = t.PriceYen
	}
	mto := 0
	if t.MadeToOrder {
		mto = 1
	}
	_, err := c.ExecContext(ctx, `INSERT INTO shop_item_terms (item_id, price_yen, made_to_order, lead_time) VALUES (?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET price_yen = excluded.price_yen, made_to_order = excluded.made_to_order, lead_time = excluded.lead_time`,
		itemID, price, mto, t.LeadTime)
	return err
}
