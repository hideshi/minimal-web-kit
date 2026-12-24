-- migration.sql: 物販（カート・注文・送料の表・メールの送信）のスキーマ定義
-- 届け先の氏名・住所・メールアドレス・電話番号の列は、どの表にも作らない（Stripe から読むだけ。SHOP-INV-29）。
-- 日時は UNIX エポック秒（キットのほかの表と同じ）。
-- カタログの項目の表（catalog_items）を指すので、カタログの機能と一緒に有効にする。

-- 送料区分。is_default の行は1つだけ（部分の一意の索引）。per_box が NULL なら数量によらず1箱。
CREATE TABLE IF NOT EXISTS shop_classes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    per_box INTEGER CHECK (per_box IS NULL OR per_box >= 1),
    is_default INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_shop_classes_default ON shop_classes(is_default) WHERE is_default = 1;

-- 既定の区分は、はじめから1つある（SHOP-INV-17。消せないので、作り直すことは無い）。
INSERT INTO shop_classes (name, is_default) SELECT '通常', 1 WHERE NOT EXISTS (SELECT 1 FROM shop_classes WHERE is_default = 1);

-- 項目の販売条件。価格が NULL なら売らない。class_id が NULL なら既定の区分。
-- 受注生産の印があれば、発送までの目安は空にできない。max_quantity は1回の注文の上限で、NULL なら3（SHOP-INV-6。Q-44）。
-- on_hand は手元の数で、NULL なら在庫を数えない（SHOP-INV-73・74。Q-99）。前の版の DB には migrateStock（stock_store.go）が同じ制約で足す。
-- when_out は手元の数がなくなったときの扱い（空=売り切れにする、make=作って送る、order=取り寄せて送る。SHOP-INV-85。Q-102）。これも migrateStock が足す。
CREATE TABLE IF NOT EXISTS shop_item_terms (
    item_id INTEGER PRIMARY KEY REFERENCES catalog_items(id) ON DELETE CASCADE,
    price_yen INTEGER CHECK (price_yen IS NULL OR price_yen BETWEEN 1 AND 9999999),
    class_id INTEGER REFERENCES shop_classes(id) ON DELETE SET NULL,
    made_to_order INTEGER NOT NULL DEFAULT 0 CHECK (made_to_order IN (0, 1)),
    lead_time TEXT NOT NULL DEFAULT '' CHECK (length(lead_time) <= 200),
    max_quantity INTEGER CHECK (max_quantity IS NULL OR max_quantity BETWEEN 1 AND 10),
    on_hand INTEGER CHECK (on_hand IS NULL OR (typeof(on_hand) = 'integer' AND on_hand BETWEEN 0 AND 9999 AND made_to_order = 0)),
    when_out TEXT NOT NULL DEFAULT '' CHECK (when_out = '' OR (when_out IN ('make', 'order') AND on_hand IS NOT NULL AND lead_time <> '')),
    CHECK (made_to_order = 0 OR lead_time <> '')
);

-- カートの1行。匿名の所有者（ブラウザ）ごと。項目が消えても行は残す（item_id に参照の制約を付けない）。
-- 数量は上限の最大の10までを守る。商品ごとの上限は処理で守る（上限を下げても行は変えない。SHOP-INV-70）。
CREATE TABLE IF NOT EXISTS shop_cart_lines (
    owner_id TEXT NOT NULL REFERENCES owners(id) ON DELETE CASCADE,
    item_id INTEGER NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    seen_price_yen INTEGER NOT NULL,
    added_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (owner_id, item_id)
);

-- 受け取り方。住所が要るなら数え方があり定額が無い。要らないなら数え方が無く定額があり、説明が必須。
CREATE TABLE IF NOT EXISTS shop_methods (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    needs_address INTEGER NOT NULL CHECK (needs_address IN (0, 1)),
    counting TEXT CHECK (counting IS NULL OR counting IN ('per_class', 'max_class', 'per_item')),
    free_from_yen INTEGER CHECK (free_from_yen IS NULL OR free_from_yen >= 0),
    flat_yen INTEGER CHECK (flat_yen IS NULL OR flat_yen >= 0),
    sort INTEGER NOT NULL DEFAULT 0,
    CHECK (needs_address = 1 OR description <> ''),
    CHECK ((needs_address = 1 AND counting IS NOT NULL AND flat_yen IS NULL)
        OR (needs_address = 0 AND counting IS NULL AND flat_yen IS NOT NULL))
);

-- 地域。
CREATE TABLE IF NOT EXISTS shop_zones (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    sort INTEGER NOT NULL DEFAULT 0
);

-- 都道府県の割り当て。1つの県は高々1つの地域（主キー）。入っていない県は不足として出す。
CREATE TABLE IF NOT EXISTS shop_zone_prefectures (
    pref_code INTEGER PRIMARY KEY CHECK (pref_code BETWEEN 1 AND 47),
    zone_id INTEGER NOT NULL REFERENCES shop_zones(id) ON DELETE CASCADE
);

-- 送料の表の1枠。行が無い組み合わせは送れない。
CREATE TABLE IF NOT EXISTS shop_rates (
    method_id INTEGER NOT NULL REFERENCES shop_methods(id) ON DELETE CASCADE,
    zone_id INTEGER NOT NULL REFERENCES shop_zones(id) ON DELETE CASCADE,
    class_id INTEGER NOT NULL REFERENCES shop_classes(id) ON DELETE CASCADE,
    yen INTEGER NOT NULL CHECK (yen BETWEEN 0 AND 9999999),
    PRIMARY KEY (method_id, zone_id, class_id)
);

-- 注文。決済待ちは所有者ごとに1つ（部分の一意の索引）。合計は商品の合計と送料の和。
-- owner_id は完了の案内のためだけに持ち、支払いから1日で外す。所有者が消えても注文は残る。
CREATE TABLE IF NOT EXISTS shop_orders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    number TEXT NOT NULL UNIQUE,
    owner_id TEXT REFERENCES owners(id) ON DELETE SET NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'paid', 'making', 'shipped', 'handed_over', 'cancelled')),
    needs_review INTEGER NOT NULL DEFAULT 0,
    method_name TEXT NOT NULL,
    method_description TEXT NOT NULL DEFAULT '',
    needs_address INTEGER NOT NULL,
    zone_name TEXT NOT NULL DEFAULT '',
    pref_code INTEGER,
    items_total_yen INTEGER NOT NULL,
    shipping_yen INTEGER NOT NULL,
    total_yen INTEGER NOT NULL,
    stripe_session_id TEXT NOT NULL UNIQUE,
    stripe_payment_intent_id TEXT,
    stripe_expires_at INTEGER NOT NULL,
    carrier TEXT NOT NULL DEFAULT '',
    consent INTEGER NOT NULL,
    consent_at INTEGER,
    created_at INTEGER NOT NULL,
    paid_at INTEGER,
    shipped_at INTEGER,
    updated_at INTEGER NOT NULL,
    CHECK (total_yen = items_total_yen + shipping_yen)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_shop_orders_pending_owner ON shop_orders(owner_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_shop_orders_status ON shop_orders(status, updated_at);
-- 支払いから1日で所有者との結びつきを外す片づけ（DD-7 の J-3）。結びつきの残る注文だけを持つ
CREATE INDEX IF NOT EXISTS idx_shop_orders_linked ON shop_orders(paid_at) WHERE owner_id IS NOT NULL;

-- 注文の行。決済の作成の時に写す。項目が消えても行は残す（item_id に参照の制約を付けない）。
-- stock_taken は、発送か受け渡しの時に手元の数から減らした数（Q-99）。after_order は、在庫が足りずにご注文後に用意すると約束した行の用意のしかた（空=在庫品か受注生産。SHOP-INV-86。Q-104）。前の版の DB には migrateStock（stock_store.go）が同じ制約で足す。
CREATE TABLE IF NOT EXISTS shop_order_lines (
    order_id INTEGER NOT NULL REFERENCES shop_orders(id) ON DELETE CASCADE,
    line_no INTEGER NOT NULL,
    item_id INTEGER,
    name TEXT NOT NULL,
    unit_price_yen INTEGER NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    made_to_order INTEGER NOT NULL,
    lead_time TEXT NOT NULL DEFAULT '',
    stock_taken INTEGER NOT NULL DEFAULT 0 CHECK (typeof(stock_taken) = 'integer' AND stock_taken BETWEEN 0 AND quantity),
    after_order TEXT NOT NULL DEFAULT '' CHECK (after_order IN ('', 'make', 'order')),
    PRIMARY KEY (order_id, line_no)
);

-- 荷物（送り状番号）。同じ注文に同じ番号は1つ。ほかの注文との照らし合わせは処理で行う。
CREATE TABLE IF NOT EXISTS shop_parcels (
    order_id INTEGER NOT NULL REFERENCES shop_orders(id) ON DELETE CASCADE,
    tracking_no TEXT NOT NULL CHECK (length(tracking_no) BETWEEN 1 AND 40),
    UNIQUE (order_id, tracking_no)
);

CREATE INDEX IF NOT EXISTS idx_shop_parcels_tracking ON shop_parcels(tracking_no);

-- メールの送信の意図。注文と種類ごとに1行。送り直しは同じ行を waiting に戻す。
-- last_failure には失敗の種類の語だけを入れ、宛先・本文・相手の応答は入れない。
CREATE TABLE IF NOT EXISTS shop_mails (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id INTEGER NOT NULL REFERENCES shop_orders(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('acceptance', 'shipment')),
    status TEXT NOT NULL CHECK (status IN ('waiting', 'sent', 'failed', 'manual', 'cancelled')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_at INTEGER NOT NULL,
    lease_until INTEGER,
    last_failure TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (order_id, kind)
);

CREATE INDEX IF NOT EXISTS idx_shop_mails_due ON shop_mails(status, next_at);

-- 受けた Stripe の出来事。同じ出来事を2回処理しない。30日で消す。
CREATE TABLE IF NOT EXISTS shop_stripe_events (
    event_id TEXT PRIMARY KEY,
    received_at INTEGER NOT NULL
);
