package shop

// 物販の記録の出来事の段と種類の語（design.md の DD-9。この一覧が正本で、ほかの値は出さない）。

// 決済の失敗の段（L-2 の stage）。
const (
	stageStripeExpire     = "stripe_expire"
	stageStripeCreate     = "stripe_create"
	stageStore            = "store"
	stageStripeCompensate = "stripe_compensate"
)

// 失敗の種類（L-2 の kind）。
const (
	kindNetwork     = "network"          // 接続できない、名前を引けない、接続が切れた
	kindTimeout     = "timeout"          // 時間切れ
	kindRateLimited = "rate_limited"     // 429
	kindAuth        = "auth"             // 401・403（鍵の誤り・権限）
	kindServer      = "server"           // 5xx
	kindRejected    = "rejected"         // そのほかの 4xx（確定した拒否）
	kindUnexpected  = "unexpected"       // 応答の形・額・URL が合わない
	kindConflict    = "conflict"         // 保存の時に、カートか番号が見積もりと違った
	kindDB          = "db"               // DB の失敗
	kindInternal    = "internal"         // 乱数を読めないなど、プロセスの中の失敗
	kindPaid        = "already_complete" // 前の決済の画面が支払われていた（終わらせずに止めた）
)
