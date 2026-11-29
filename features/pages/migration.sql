-- 固定ページ機能（features/pages）のテーブル。保存項目は docs/data-inventory.md の8節。
-- 公開する文章で、個人情報は入れない運用。作者のアカウントは保存しない。owners には紐づけない。
CREATE TABLE IF NOT EXISTS pages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    slug TEXT NOT NULL UNIQUE CHECK (length(slug) BETWEEN 2 AND 40),
    title TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    nav_order INTEGER CHECK (nav_order IS NULL OR nav_order >= 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    publish_at INTEGER -- 予約公開の開始日時（Unix秒）。NULLなら公開すればすぐ出る
);

-- リンクのプレビュー（本文の「リンク: 」の行）の、リンク先から取った題名・説明・画像。ページごとに持つ。
-- 行は保存のトランザクションで本文とそろえる。requested=1 の行だけを裏の取得が取りに行く（docs/domain/pages.md）。
CREATE TABLE IF NOT EXISTS page_link_previews (
    page_id INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'failed')),
    requested INTEGER NOT NULL DEFAULT 0 CHECK (requested IN (0, 1)),
    requested_at INTEGER,
    reason TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    image TEXT NOT NULL DEFAULT '',
    fetched_at INTEGER,
    token TEXT NOT NULL,
    PRIMARY KEY (page_id, url)
);
CREATE INDEX IF NOT EXISTS page_link_previews_requested ON page_link_previews (requested, requested_at);
