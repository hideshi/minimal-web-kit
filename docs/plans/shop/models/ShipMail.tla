---------------------------- MODULE ShipMail ----------------------------
(* 出荷の知らせの送信と、運営者の発送済み・戻す・送り直し・自分で知らせた。Q-33 の (2)。
   対応する設計: design.md の DD-6（shop_mails）、DD-7（J-1）。
   1つの注文。同意あり、出荷の知らせ on、住所の要る受け取り方を前提にする。
   送る担当は1つのプロセスの1つの繰り返し（落ちて戻ることはある）。 *)
EXTENDS Naturals

CONSTANTS MaxOps,          \* 運営者の操作の回数の上限（探索を有限にする）
          MaxAttempts,     \* 最初の送信と送り直しの合計の上限（SHOP-INV-44 では 6）
          LostAck,         \* 送信サービスが受け付けたのに応答が届かないことがあるか
          RevertGuard,     \* 送信の権利が取られている間（送っている最中）は、戻す保存を受けないか
          CrashAnytime,    \* 担当が、送信サービスが受け付けた後・結果の保存の前にも落ちうるか
          ReshipFix        \* 取り消しの後にもう一度発送済みにしたら、送信の行を waiting に戻すか（Q-36 の P-4。TR-21）

VARIABLES status,    \* 注文: paid, shipped
          mail,      \* none, waiting, sent, failed, manual, cancelled
          attempts, lease, wpc, ops,
          intents,   \* 送る意図の数（初めて発送済み + 送り直し）
          sends,     \* 送信サービスが受け付けた数（お客さんに届いた数）
          badSends,  \* 注文が発送済みでないときに受け付けられた数
          shipped1   \* 一度でも発送済みになったか

vars == <<status, mail, attempts, lease, wpc, ops, intents, sends, badSends, shipped1>>

Init == /\ status = "paid" /\ mail = "none" /\ attempts = 0 /\ lease = FALSE
        /\ wpc = "idle" /\ ops = 0 /\ intents = 0 /\ sends = 0 /\ badSends = 0 /\ shipped1 = FALSE

(* 運営者: 発送済みにする。初めてなら同じ保存で送信の行を waiting で作る（TR-12）。
   取り消しの後なら waiting に戻し、新しい1通の意図にする（TR-21） *)
Ship == /\ ops < MaxOps /\ status = "paid"
        /\ status' = "shipped" /\ ops' = ops + 1 /\ shipped1' = TRUE
        /\ IF mail = "none" \/ (ReshipFix /\ mail = "cancelled")
             THEN mail' = "waiting" /\ intents' = intents + 1 /\ attempts' = 0
             ELSE UNCHANGED <<mail, intents, attempts>>
        /\ UNCHANGED <<lease, wpc, sends, badSends>>

(* 運営者: 戻す。waiting なら cancelled（SHOP-INV-64。TR-20） *)
Revert == /\ ops < MaxOps /\ status = "shipped"
          /\ (RevertGuard => ~(mail = "waiting" /\ lease))
          /\ status' = "paid" /\ ops' = ops + 1
          /\ mail' = IF mail = "waiting" THEN "cancelled" ELSE mail
          /\ intents' = IF mail = "waiting" THEN intents - 1 ELSE intents
          /\ UNCHANGED <<attempts, lease, wpc, sends, badSends, shipped1>>

(* 運営者: 送り直す。発送済みで waiting でないとき（SHOP-INV-57。TR-16）。cancelled は送り直しの元にしない *)
Resend == /\ ops < MaxOps /\ status = "shipped" /\ mail \in {"sent", "failed", "manual"}
          /\ mail' = "waiting" /\ attempts' = 0 /\ ops' = ops + 1 /\ intents' = intents + 1
          /\ UNCHANGED <<status, lease, wpc, sends, badSends, shipped1>>

Manual == /\ ops < MaxOps /\ mail = "failed"
          /\ mail' = "manual" /\ ops' = ops + 1
          /\ UNCHANGED <<status, attempts, lease, wpc, intents, sends, badSends, shipped1>>

(* 送る担当: 実行の権利を取る。条件に waiting・権利が空・注文が発送済みを入れた1つの更新 *)
Claim == /\ wpc = "idle" /\ mail = "waiting" /\ ~lease /\ status = "shipped" /\ attempts < MaxAttempts
         /\ lease' = TRUE /\ attempts' = attempts + 1 /\ wpc' = "sending"
         /\ UNCHANGED <<status, mail, ops, intents, sends, badSends, shipped1>>

(* 送信サービスへ送る。受け付けた・一時的・恒久的・受け付けたが応答が消えた *)
Send == /\ wpc = "sending"
        /\ \/ /\ sends' = sends + 1 /\ wpc' = "acked"
              /\ badSends' = IF status = "shipped" THEN badSends ELSE badSends + 1
           \/ /\ wpc' = "temp" /\ UNCHANGED <<sends, badSends>>
           \/ /\ wpc' = "perm" /\ UNCHANGED <<sends, badSends>>
           \/ /\ LostAck /\ sends' = sends + 1 /\ wpc' = "temp"
              /\ badSends' = IF status = "shipped" THEN badSends ELSE badSends + 1
        /\ UNCHANGED <<status, mail, attempts, lease, ops, intents, shipped1>>

(* 結果の保存。権利を持っていて waiting のときだけ。 *)
Commit == /\ wpc \in {"acked", "temp", "perm"}
          /\ IF lease /\ mail = "waiting"
               THEN mail' = CASE wpc = "acked" -> "sent"
                              [] wpc = "perm" -> "failed"
                              [] attempts >= MaxAttempts -> "failed"
                              [] OTHER -> "waiting"
               ELSE UNCHANGED mail
          /\ lease' = FALSE /\ wpc' = "idle"
          /\ UNCHANGED <<status, attempts, ops, intents, sends, badSends, shipped1>>

(* 担当が落ちる。権利は期限で外れる（5分） *)
Crash == /\ wpc # "idle"
         /\ (CrashAnytime \/ wpc = "sending")
         /\ wpc' = "idle" /\ lease' = FALSE
         /\ UNCHANGED <<status, mail, attempts, ops, intents, sends, badSends, shipped1>>

(* 落ちて権利が外れたまま回数を使い切った行は、拾い出しの時に failed にする *)
GiveUp == /\ wpc = "idle" /\ mail = "waiting" /\ ~lease /\ attempts >= MaxAttempts
          /\ mail' = "failed"
          /\ UNCHANGED <<status, attempts, lease, wpc, ops, intents, sends, badSends, shipped1>>

Next == GiveUp \/ Ship \/ Revert \/ Resend \/ Manual \/ Claim \/ Send \/ Commit \/ Crash

Spec == Init /\ [][Next]_vars

\* 性質
NoSendWhenNotShipped == badSends = 0          \* 送らないとき（戻した後）に届かない
AtMostOnePerIntent == sends <= intents        \* 意図1つに1通まで
NoMailWithoutShip == mail # "none" => shipped1 \* 発送済みにしないと送信の行が無い
NoStuckCancelled == ~(status = "shipped" /\ mail = "cancelled") \* 発送済みなのに知らせが取り消しのまま止まらない（レビューの D-5・D-20）
\* 到達の確かめ
NeverSent == mail # "sent"
NeverCancelled == mail # "cancelled"
NeverFailed == mail # "failed"
=============================================================================
