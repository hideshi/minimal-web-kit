-- migration.sql: 備品の貸出のスキーマ定義
-- アカウントIDは、認証の表と外部キーでつながない。削除済みのIDは「削除済みのアカウント」として扱う。
-- 業務記録（records_ の表）とはつながない。

-- 備品。貸出中かは保存せず、解放していない明細があるかで決める。
CREATE TABLE IF NOT EXISTS lending_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    asset_number TEXT NOT NULL UNIQUE,
    memo TEXT NOT NULL DEFAULT '',
    retired INTEGER NOT NULL DEFAULT 0 CHECK (retired IN (0, 1)),
    revision INTEGER NOT NULL DEFAULT 1,
    updated_at INTEGER NOT NULL
);

-- 貸出伝票。状態は伝票の操作だけが書く。closed_at は open のときだけ NULL（保持の期間の起点）。
CREATE TABLE IF NOT EXISTS lending_slips (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    borrower_account INTEGER NOT NULL,
    recorded_by INTEGER NOT NULL,
    due_date TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('open', 'closed', 'canceled')),
    revision INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    closed_at INTEGER,
    CHECK ((state = 'open') = (closed_at IS NULL))
);

CREATE INDEX IF NOT EXISTS idx_lending_slips_borrower ON lending_slips(borrower_account);
CREATE INDEX IF NOT EXISTS idx_lending_slips_state ON lending_slips(state, closed_at);

-- 貸出の明細。released_at と release_kind は同時に空か、同時に埋まる。
CREATE TABLE IF NOT EXISTS lending_lines (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    slip_id INTEGER NOT NULL REFERENCES lending_slips(id) ON DELETE CASCADE,
    item_id INTEGER NOT NULL REFERENCES lending_items(id) ON DELETE RESTRICT,
    released_at INTEGER,
    release_kind TEXT CHECK (release_kind IN ('returned', 'canceled')),
    CHECK ((released_at IS NULL) = (release_kind IS NULL)),
    UNIQUE (slip_id, item_id)
);

CREATE INDEX IF NOT EXISTS idx_lending_lines_item ON lending_lines(item_id);

-- 1つの備品は、同時に1つの解放していない明細にだけ入る。
CREATE UNIQUE INDEX IF NOT EXISTS lending_lines_open_item ON lending_lines(item_id) WHERE released_at IS NULL;

-- 解放した明細と、閉じた伝票は書き換えない。消すのは保持の期間の掃除だけ（削除は止めない）。
CREATE TRIGGER IF NOT EXISTS lending_lines_frozen BEFORE UPDATE ON lending_lines
WHEN OLD.released_at IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'lending line is released');
END;

CREATE TRIGGER IF NOT EXISTS lending_slips_frozen BEFORE UPDATE ON lending_slips
WHEN OLD.state != 'open'
BEGIN
    SELECT RAISE(ABORT, 'lending slip is closed');
END;

-- 閉じた伝票には明細を足さない（明細の追加は貸出中の伝票だけ）。
CREATE TRIGGER IF NOT EXISTS lending_lines_open_slip BEFORE INSERT ON lending_lines
WHEN (SELECT state FROM lending_slips WHERE id = NEW.slip_id) IS NOT 'open'
BEGIN
    SELECT RAISE(ABORT, 'lending slip is not open');
END;
