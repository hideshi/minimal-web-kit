package shop

// 在庫の一覧の画面（SCR-22）。数だけを出し、注文の番号も買った人のことも出しません。開くだけでは何も変えません。

import (
	"net/http"

	"minimal-web-kit/features"
)

// stockRow は、在庫の一覧の表の1行です。
type stockRow struct {
	listedItem
	Left   string
	Strong bool
}

// lackItem は、足りない商品の注意書きの1行です。
type lackItem struct {
	ID          int64
	Title, Text string
}

// handleStock は、在庫の一覧（SCR-22）です。在庫がなくなった後も注文を受ける商品は、足りなくても注意書きに入れません。
// 不変条件: SHOP-INV-76、SHOP-INV-83
func (f *Feature) handleStock(w http.ResponseWriter, r *http.Request, s features.AdminSession) {
	counted, uncounted, err := f.store.StockList(r.Context())
	if !f.result(w, r, err) {
		return
	}
	var lacks []lackItem
	rows := make([]stockRow, 0, len(counted))
	for _, it := range counted {
		row := stockRow{listedItem: it}
		row.Left, row.Strong = it.Stock.leftLabel()
		rows = append(rows, row)
		if n := it.Stock.lacks(); n > 0 {
			lacks = append(lacks, lackItem{ID: it.ID, Title: it.Title, Text: lackText(n)})
		}
	}
	data := s.PageData("在庫の一覧", "/admin/shop/stock")
	data["Rows"], data["Lacks"], data["Uncounted"] = rows, lacks, uncounted
	f.renderAdmin(w, http.StatusOK, "admin_stock.html", data)
}
