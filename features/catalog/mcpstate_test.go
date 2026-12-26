package catalog

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"minimal-web-kit/features"
)

// stateExtension は、今の状態を返すだけの拡張です。
type stateExtension struct {
	features.CatalogExtension
	now   string
	saved int
}

func (e *stateExtension) MCPState(context.Context, *sql.Conn, int64) (string, error) {
	return e.now, nil
}

func (e *stateExtension) SaveItem(context.Context, *sql.Conn, int64, any) error {
	e.saved++
	return nil
}

// 保存のトランザクションの中でも、拡張の値（販売条件など）が確認の時点と同じかを照らす。
// 実行の直前の照合の後に、注文の発送などで在庫数だけが変わった場合に当たる。
// 不変条件: MCP-INV-4
func TestSaveIfUnchanged_ChecksExtensionState(t *testing.T) {
	s := setup(t, false).f.store
	ctx := context.Background()
	id := mustSave(t, s, Input{Title: "棒"})
	item, err := s.Get(ctx, id, false)
	if err != nil {
		t.Fatal(err)
	}
	ext := &stateExtension{now: "在庫 3"}
	in := Input{Title: "新しい棒", Extensions: []extensionValue{{ext: ext, state: "在庫 5"}}}
	if _, err := s.SaveIfUnchanged(ctx, id, in, mcpState(item)); !errors.Is(err, features.ErrMCPConflict) {
		t.Errorf("saved over a changed extension: %v", err)
	}
	if got, err := s.Get(ctx, id, false); err != nil || got.Title != "棒" || ext.saved != 0 {
		t.Errorf("after the conflict: %q, saved %d, %v", got.Title, ext.saved, err)
	}
	ext.now = "在庫 5"
	if _, err := s.SaveIfUnchanged(ctx, id, in, mcpState(item)); err != nil || ext.saved != 1 {
		t.Errorf("unchanged extension: %v, saved %d", err, ext.saved)
	}
}
