package shop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"minimal-web-kit/features"
	"minimal-web-kit/internal/store"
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
	ClassName   string
	ClassNumber int64 // 使う区分の番号。区分が空なら既定の区分の番号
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
	return termsOf(ctx, s.db, itemIDs)
}

// termsOf は、DB か、書き込みのトランザクションから、項目ごとの販売条件を読みます。
func termsOf(ctx context.Context, q rowsQuerier, itemIDs []int64) (map[int64]storedTerms, error) {
	ids, err := json.Marshal(itemIDs)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT t.item_id, COALESCE(t.price_yen, 0), t.made_to_order, t.lead_time, COALESCE(c.name, d.name, ''), COALESCE(t.class_id, 0), COALESCE(t.max_quantity, 0), t.when_out, COALESCE(c.id, d.id, 0)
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
		if err := rows.Scan(&id, &t.PriceYen, &mto, &t.LeadTime, &t.ClassName, &t.ClassID, &t.MaxQuantity, &t.WhenOut, &t.ClassNumber); err != nil {
			return nil, err
		}
		t.MadeToOrder = mto == 1
		out[id] = t
	}
	return out, rows.Err()
}

// SaveItemTerms は、カタログの保存のトランザクション（c）の中で販売条件と送料区分を書きます。検査の後に区分が消されていたら、
// 既定の区分（NULL）にします（区分を消したときと同じ。SHOP-INV-17）。
// 在庫数は、画面を開いた時の数と今の数を照らして決めます（newOnHand）。
// 不変条件: SHOP-INV-1、SHOP-INV-5、SHOP-INV-6、SHOP-INV-74、SHOP-INV-81、SHOP-INV-85
func (s *Store) SaveItemTerms(ctx context.Context, c *sql.Conn, itemID int64, t itemTerms) error {
	current, err := onHandOf(ctx, c, itemID)
	if err != nil {
		return err
	}
	onHand, invalid := newOnHand(t, current)
	if invalid != nil {
		return invalid
	}
	if t.WhenOut != whenOutStop && onHand == nil {
		// 画面を開いた後に、在庫数が空にされていた。空のままでは注文を受けられない
		empty := ""
		return &features.CatalogFieldError{Field: "on_hand", Message: whenOutOnHandMessage, Current: &empty}
	}
	var price any
	if t.PriceYen > 0 {
		price = t.PriceYen
	}
	mto := 0
	if t.MadeToOrder {
		mto = 1
	}
	_, err = c.ExecContext(ctx, `INSERT INTO shop_item_terms (item_id, price_yen, made_to_order, lead_time, class_id, max_quantity, on_hand, when_out) VALUES (?, ?, ?, ?, (SELECT id FROM shop_classes WHERE id = ?), ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET price_yen = excluded.price_yen, made_to_order = excluded.made_to_order, lead_time = excluded.lead_time, class_id = excluded.class_id, max_quantity = excluded.max_quantity, on_hand = excluded.on_hand, when_out = excluded.when_out`,
		itemID, price, mto, t.LeadTime, t.ClassID, nullIfZero(t.MaxQuantity), onHand, t.WhenOut)
	return err
}

// ---- 送料の設定（受け取り方・送料区分） ----

var (
	// errNotFound は、指した行が無いことを示します。
	errNotFound = errors.New("shop: not found")
	// errDuplicateName は、同じ名前の受け取り方か送料区分があることを示します。
	errDuplicateName = errors.New("shop: duplicate name")
	// errDefaultClassUndeletable は、既定の送料区分を消す要求です（default_class_undeletable。SHOP-INV-17）。
	errDefaultClassUndeletable = errors.New("shop: default class undeletable")
)

// ShipMethod は受け取り方です。FreeFromYen が0なら無料のラインなし。住所が要らないときだけ FlatYen を使う。
type ShipMethod struct {
	ID           int64
	Name         string
	Description  string
	NeedsAddress bool
	Counting     Counting
	FreeFromYen  int
	FlatYen      int
}

// ShipClass は送料区分です。PerBox が0なら1箱に入る数は空。Items は、その区分を選んだ項目の数です。
type ShipClass struct {
	ID        int64
	Name      string
	PerBox    int
	IsDefault bool
	Items     int
}

// execer は、DB そのものと、書き込みのトランザクションのどちらでも書くための口です。
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// nullIfZero は、0を NULL として渡します。
func nullIfZero(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// nameTaken は、名前の一意の制約に当たった誤りを errDuplicateName に替えます。
func nameTaken(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") && strings.Contains(err.Error(), ".name") {
		return errDuplicateName
	}
	return err
}

// Methods は、受け取り方を並びの順に読みます。
func (s *Store) Methods(ctx context.Context) ([]ShipMethod, error) {
	return methodsOf(ctx, s.db)
}

func methodsOf(ctx context.Context, q rowsQuerier) ([]ShipMethod, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, description, needs_address, COALESCE(counting, ''), COALESCE(free_from_yen, 0), COALESCE(flat_yen, 0)
		FROM shop_methods ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShipMethod
	for rows.Next() {
		var m ShipMethod
		var needs int
		if err := rows.Scan(&m.ID, &m.Name, &m.Description, &needs, &m.Counting, &m.FreeFromYen, &m.FlatYen); err != nil {
			return nil, err
		}
		m.NeedsAddress = needs == 1
		out = append(out, m)
	}
	return out, rows.Err()
}

// Method は、受け取り方を1つ読みます。
func (s *Store) Method(ctx context.Context, id int64) (ShipMethod, error) {
	m := ShipMethod{ID: id}
	var needs int
	err := s.db.QueryRowContext(ctx, `SELECT name, description, needs_address, COALESCE(counting, ''), COALESCE(free_from_yen, 0), COALESCE(flat_yen, 0)
		FROM shop_methods WHERE id = ?`, id).Scan(&m.Name, &m.Description, &needs, &m.Counting, &m.FreeFromYen, &m.FlatYen)
	if errors.Is(err, sql.ErrNoRows) {
		return m, errNotFound
	}
	m.NeedsAddress = needs == 1
	return m, err
}

// CreateMethod は受け取り方を作ります。住所が要るなら数え方を、要らないなら定額を保存します（もう片方は NULL）。
// 不変条件: SHOP-INV-58（説明の CHECK）
func (s *Store) CreateMethod(ctx context.Context, m ShipMethod) (int64, error) {
	return createMethod(ctx, s.db, m)
}

func createMethod(ctx context.Context, x execer, m ShipMethod) (int64, error) {
	needs, counting, flat := 0, any(nil), any(m.FlatYen)
	if m.NeedsAddress {
		needs, counting, flat = 1, string(m.Counting), nil
	}
	res, err := x.ExecContext(ctx, `INSERT INTO shop_methods (name, description, needs_address, counting, free_from_yen, flat_yen, sort)
		VALUES (?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(sort), 0) + 1 FROM shop_methods))`,
		m.Name, m.Description, needs, counting, nullIfZero(m.FreeFromYen), flat)
	if err != nil {
		return 0, nameTaken(err)
	}
	return res.LastInsertId()
}

// UpdateMethod は受け取り方を変えます。住所の要否は変えず、保存済みの要否に合う欄（数え方か定額）だけを書きます。
// 不変条件: SHOP-INV-61
func (s *Store) UpdateMethod(ctx context.Context, m ShipMethod) error {
	return updateMethod(ctx, s.db, m)
}

func updateMethod(ctx context.Context, x execer, m ShipMethod) error {
	res, err := x.ExecContext(ctx, `UPDATE shop_methods SET name = ?, description = ?,
		counting = CASE WHEN needs_address = 1 THEN ? ELSE NULL END,
		flat_yen = CASE WHEN needs_address = 0 THEN ? ELSE NULL END,
		free_from_yen = ?
		WHERE id = ?`, m.Name, m.Description, string(m.Counting), m.FlatYen, nullIfZero(m.FreeFromYen), m.ID)
	return store.AffectedOne(res, nameTaken(err), errNotFound)
}

// DeleteMethod は受け取り方を消します。送料の表の行も消えます（CASCADE）。注文は名前の写しを持つので残ります。
func (s *Store) DeleteMethod(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shop_methods WHERE id = ?`, id)
	return store.AffectedOne(res, err, errNotFound)
}

// Classes は、送料区分と、その区分を選んだ項目の数を読みます。既定の区分が先、ほかは名前の順。
// 区分を選んでいない項目（class_id が NULL）は既定の区分に数えます。
func (s *Store) Classes(ctx context.Context) ([]ShipClass, error) {
	return classesOf(ctx, s.db)
}

func classesOf(ctx context.Context, q rowsQuerier) ([]ShipClass, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.name, COALESCE(c.per_box, 0), c.is_default,
		(SELECT count(*) FROM shop_item_terms t WHERE t.class_id = c.id OR (c.is_default = 1 AND t.class_id IS NULL))
		FROM shop_classes c ORDER BY c.is_default DESC, c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShipClass
	for rows.Next() {
		var c ShipClass
		var def int
		if err := rows.Scan(&c.ID, &c.Name, &c.PerBox, &def, &c.Items); err != nil {
			return nil, err
		}
		c.IsDefault = def == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// Class は、送料区分を1つ読みます。
func (s *Store) Class(ctx context.Context, id int64) (ShipClass, error) {
	classes, err := s.Classes(ctx)
	if err != nil {
		return ShipClass{}, err
	}
	for _, c := range classes {
		if c.ID == id {
			return c, nil
		}
	}
	return ShipClass{}, errNotFound
}

// SaveClass は、送料区分を作るか（id が0）変えます。既定の印は変えません（SHOP-INV-17）。
func (s *Store) SaveClass(ctx context.Context, id int64, name string, perBox int) (int64, error) {
	return saveClass(ctx, s.db, id, name, perBox)
}

func saveClass(ctx context.Context, x execer, id int64, name string, perBox int) (int64, error) {
	if id == 0 {
		res, err := x.ExecContext(ctx, `INSERT INTO shop_classes (name, per_box) VALUES (?, ?)`, name, nullIfZero(perBox))
		if err != nil {
			return 0, nameTaken(err)
		}
		return res.LastInsertId()
	}
	res, err := x.ExecContext(ctx, `UPDATE shop_classes SET name = ?, per_box = ? WHERE id = ?`, name, nullIfZero(perBox), id)
	return id, store.AffectedOne(res, nameTaken(err), errNotFound)
}

// DeleteClass は、既定でない送料区分を消します。その区分の項目は既定の区分になります（ON DELETE SET NULL）。
// 不変条件: SHOP-INV-17
func (s *Store) DeleteClass(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shop_classes WHERE id = ? AND is_default = 0`, id)
	if err := store.AffectedOne(res, err, errNotFound); !errors.Is(err, errNotFound) {
		return err
	}
	var def int
	err = s.db.QueryRowContext(ctx, `SELECT is_default FROM shop_classes WHERE id = ?`, id).Scan(&def)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errNotFound
	case err != nil:
		return err
	}
	return errDefaultClassUndeletable
}

// ClassExists は、送料区分があるかです（カタログの項目の区分の選択の検査）。
func (s *Store) ClassExists(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM shop_classes WHERE id = ?`, id).Scan(&n)
	return n == 1, err
}

// ---- 送料の設定（地域・送料の表） ----

// ShipZone は地域です。Codes は入っている都道府県のコード（昇順）。
type ShipZone struct {
	ID    int64
	Name  string
	Codes []int
}

// prefectureTaken は、ほかの地域に入っている都道府県を足す要求です（prefecture_taken。SHOP-INV-13）。
type prefectureTaken struct {
	Code     int
	ZoneName string
}

func (e *prefectureTaken) Error() string { return "shop: prefecture taken" }

// rateCell は、送料の表の1枠（地域×送料区分）です。
type rateCell struct{ ZoneID, ClassID int64 }

// Zones は、地域を作った順に読みます。
func (s *Store) Zones(ctx context.Context) ([]ShipZone, error) {
	return zonesOf(ctx, s.db)
}

func zonesOf(ctx context.Context, q rowsQuerier) ([]ShipZone, error) {
	rows, err := q.QueryContext(ctx, `SELECT z.id, z.name, COALESCE(p.pref_code, 0)
		FROM shop_zones z LEFT JOIN shop_zone_prefectures p ON p.zone_id = z.id
		ORDER BY z.sort, z.id, p.pref_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShipZone
	for rows.Next() {
		var id int64
		var name string
		var code int
		if err := rows.Scan(&id, &name, &code); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, ShipZone{ID: id, Name: name})
		}
		if code > 0 {
			out[len(out)-1].Codes = append(out[len(out)-1].Codes, code)
		}
	}
	return out, rows.Err()
}

// Zone は、地域を1つ読みます。
func (s *Store) Zone(ctx context.Context, id int64) (ShipZone, error) {
	zones, err := s.Zones(ctx)
	if err != nil {
		return ShipZone{}, err
	}
	for _, z := range zones {
		if z.ID == id {
			return z, nil
		}
	}
	return ShipZone{}, errNotFound
}

// SaveZone は、地域を作るか変え、都道府県を置き換えます。ほかの地域にある都道府県が入っていたら、何も変えずに *prefectureTaken を返します。
// 不変条件: SHOP-INV-13
func (s *Store) SaveZone(ctx context.Context, id int64, name string, codes []int) (int64, error) {
	err := store.Atomic(ctx, s.db, func(c *sql.Conn) (err error) {
		id, err = saveZone(ctx, c, id, name, codes)
		return err
	})
	return id, err
}

// saveZone は、SaveZone のトランザクション（c）の中の部分です。
func saveZone(ctx context.Context, c *sql.Conn, id int64, name string, codes []int) (int64, error) {
	for _, code := range codes {
		var other string
		err := c.QueryRowContext(ctx, `SELECT z.name FROM shop_zone_prefectures p JOIN shop_zones z ON z.id = p.zone_id
			WHERE p.pref_code = ? AND p.zone_id <> ?`, code, id).Scan(&other)
		switch {
		case err == nil:
			return 0, &prefectureTaken{Code: code, ZoneName: other}
		case !errors.Is(err, sql.ErrNoRows):
			return 0, err
		}
	}
	if id == 0 {
		res, err := c.ExecContext(ctx, `INSERT INTO shop_zones (name, sort) VALUES (?, (SELECT COALESCE(MAX(sort), 0) + 1 FROM shop_zones))`, name)
		if err != nil {
			return 0, nameTaken(err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	} else {
		res, err := c.ExecContext(ctx, `UPDATE shop_zones SET name = ? WHERE id = ?`, name, id)
		if err := store.AffectedOne(res, nameTaken(err), errNotFound); err != nil {
			return 0, err
		}
		if _, err := c.ExecContext(ctx, `DELETE FROM shop_zone_prefectures WHERE zone_id = ?`, id); err != nil {
			return 0, err
		}
	}
	for _, code := range codes {
		if _, err := c.ExecContext(ctx, `INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (?, ?)`, code, id); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// DeleteZone は、地域を消します。都道府県の割り当てと、送料の表のこの地域の行も消える（参照の CASCADE）。
func (s *Store) DeleteZone(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shop_zones WHERE id = ?`, id)
	return store.AffectedOne(res, err, errNotFound)
}

// ApplyPreset は、今の地域（と送料の表）を全部消して、見本の地域を作ります。
// 不変条件: SHOP-INV-18（確認を経たかは呼ぶ側が確かめる）
func (s *Store) ApplyPreset(ctx context.Context, p preset) error {
	return store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		if _, err := c.ExecContext(ctx, `DELETE FROM shop_zones`); err != nil {
			return err
		}
		for i, z := range p.Zones {
			res, err := c.ExecContext(ctx, `INSERT INTO shop_zones (name, sort) VALUES (?, ?)`, z.Name, i+1)
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			for _, code := range z.Codes {
				if _, err := c.ExecContext(ctx, `INSERT INTO shop_zone_prefectures (pref_code, zone_id) VALUES (?, ?)`, code, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// AllRates は、受け取り方ごとの送料の表です。
func (s *Store) AllRates(ctx context.Context) (map[int64]map[rateCell]int, error) {
	return ratesOf(ctx, s.db)
}

func ratesOf(ctx context.Context, q rowsQuerier) (map[int64]map[rateCell]int, error) {
	rows, err := q.QueryContext(ctx, `SELECT method_id, zone_id, class_id, yen FROM shop_rates`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[rateCell]int{}
	for rows.Next() {
		var m int64
		var cell rateCell
		var yen int
		if err := rows.Scan(&m, &cell.ZoneID, &cell.ClassID, &yen); err != nil {
			return nil, err
		}
		if out[m] == nil {
			out[m] = map[rateCell]int{}
		}
		out[m][cell] = yen
	}
	return out, rows.Err()
}

// SaveRates は、1つの受け取り方の送料の表を置き換えます。住所の要らない受け取り方には書かない（errNotFound）。
// 無い地域・区分の枠は書かない（画面を開いた後に消されたもの）。
func (s *Store) SaveRates(ctx context.Context, methodID int64, rates map[rateCell]int) error {
	return store.Atomic(ctx, s.db, func(c *sql.Conn) error {
		var n int
		if err := c.QueryRowContext(ctx, `SELECT count(*) FROM shop_methods WHERE id = ? AND needs_address = 1`, methodID).Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			return errNotFound
		}
		if _, err := c.ExecContext(ctx, `DELETE FROM shop_rates WHERE method_id = ?`, methodID); err != nil {
			return err
		}
		for cell, yen := range rates {
			if _, err := c.ExecContext(ctx, `INSERT INTO shop_rates (method_id, zone_id, class_id, yen)
				SELECT ?, z.id, k.id, ? FROM shop_zones z, shop_classes k WHERE z.id = ? AND k.id = ?`, methodID, yen, cell.ZoneID, cell.ClassID); err != nil {
				return err
			}
		}
		return nil
	})
}
