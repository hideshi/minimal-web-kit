package shop

import "database/sql"

// Store は物販の表を読み書きします。SQL の文は固定の文字列だけで作り、値は ? で渡します。
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }
