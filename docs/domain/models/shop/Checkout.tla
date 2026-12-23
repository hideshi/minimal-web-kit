---------------------------- MODULE Checkout ----------------------------
(* 決済の始め直し・Stripe の通知の受け口・期限切れの照会（J-2）の組み合わせ。
   Q-33 の (1)。対応する設計: design.md の DD-4、DD-6、DD-7、DD-8。
   1つのカート（匿名の所有者）だけを扱う。支払った後にカートへ入れ直す新しい買い物は扱わない。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS Tabs,      \* 同じカートで「決済へ進む」を押すタブ
          MaxSess,   \* Stripe に作れる決済の画面の数の上限（探索を有限にする）
          UseLock,   \* プロセスの中の所有者ごとの排他を使うか
          CartCheck  \* 注文の保存のトランザクションで、カートがまだ空でないこと（支払い済みで空にされていないこと）を確かめるか

Sess == 1..MaxSess
None == 0

VARIABLES sStatus,   \* Stripe の決済の画面: none, open, complete, expired
          urlGiven,  \* 閲覧者に URL を渡した決済の画面
          order,     \* 決済の画面ごとの注文: none, pending, paid, deleted
          events,    \* Stripe が送った出来事（何度でも、どの順でも届く）
          paidCount, \* 支払い済みにした回数（運営者への通知と承諾等の通知の作成の回数）
          noOrder,   \* 注文の無い支払いの回数
          cartFull,  \* カートに商品がある
          lock,      \* 排他を持つタブ
          pc, prev, cur, res, nextS

vars == <<sStatus, urlGiven, order, events, paidCount, noOrder, cartFull, lock, pc, prev, cur, res, nextS>>

Init ==
  /\ sStatus = [s \in Sess |-> "none"]
  /\ urlGiven = {}
  /\ order = [s \in Sess |-> "none"]
  /\ events = {}
  /\ paidCount = [s \in Sess |-> 0]
  /\ noOrder = 0
  /\ cartFull = TRUE
  /\ lock = None
  /\ pc = [t \in Tabs |-> "idle"]
  /\ prev = [t \in Tabs |-> None]
  /\ cur = [t \in Tabs |-> None]
  /\ res = [t \in Tabs |-> "none"]
  /\ nextS = 1

PendingOf == {s \in Sess : order[s] = "pending"}

Release(t) == lock' = IF lock = t THEN None ELSE lock

(* 手順1と2の前半: 排他を取り、決済待ちの注文を読む（DD-8「決済の始め直し」） *)
Start(t) ==
  /\ pc[t] = "idle" /\ cartFull
  /\ (UseLock => lock = None)
  /\ lock' = IF UseLock THEN t ELSE lock
  /\ prev' = [prev EXCEPT ![t] = IF PendingOf = {} THEN None ELSE CHOOSE s \in PendingOf : TRUE]
  /\ pc' = [pc EXCEPT ![t] = IF PendingOf = {} THEN "create" ELSE "expire"]
  /\ UNCHANGED <<sStatus, urlGiven, order, events, paidCount, noOrder, cartFull, cur, res, nextS>>

(* 前の決済の画面を終わらせる要求（PS-38）。開いている画面だけ終わらせられる。
   開いていない画面（支払い済み・期限切れ）への要求は拒まれる。届かない、届いたが応答が消える、を含む。
   応答で expired と確かめられなかったら、手順2の後半で画面の状態を読む（D-1 の直し） *)
Expire(t) ==
  /\ pc[t] = "expire"
  /\ LET s == prev[t] IN
     \/ /\ sStatus[s] = "open"          \* 届いて終わった
        /\ sStatus' = [sStatus EXCEPT ![s] = "expired"]
        /\ events' = events \cup {<<s, "expired">>}
        /\ \/ /\ res' = [res EXCEPT ![t] = "expired"]
              /\ pc' = [pc EXCEPT ![t] = "afterExpire"]
           \/ /\ res' = [res EXCEPT ![t] = "check"]   \* 応答が消えた
              /\ pc' = [pc EXCEPT ![t] = "read"]
     \/ /\ sStatus[s] # "open"          \* 拒まれた（既に終わっている・支払い済み）
        /\ res' = [res EXCEPT ![t] = "check"]
        /\ pc' = [pc EXCEPT ![t] = "read"]
        /\ UNCHANGED <<sStatus, events>>
     \/ /\ res' = [res EXCEPT ![t] = "check"]  \* 届かない
        /\ pc' = [pc EXCEPT ![t] = "read"]
        /\ UNCHANGED <<sStatus, events>>
  /\ UNCHANGED <<urlGiven, order, paidCount, noOrder, cartFull, lock, prev, cur, nextS>>

(* 手順2の後半: GET で前の画面の状態を読む。読めなければ fail *)
ReadPrev(t) ==
  /\ pc[t] = "read"
  /\ \/ res' = [res EXCEPT ![t] = sStatus[prev[t]]]
     \/ res' = [res EXCEPT ![t] = "fail"]
  /\ pc' = [pc EXCEPT ![t] = "afterExpire"]
  /\ UNCHANGED <<sStatus, urlGiven, order, events, paidCount, noOrder, cartFull, lock, prev, cur, nextS>>

(* 応答か読んだ状態が expired のときだけ前の注文を消し、作成へ。complete（checkout_previous_paid）・open・失敗（checkout_previous_open）なら作らない *)
AfterExpire(t) ==
  /\ pc[t] = "afterExpire"
  /\ IF res[t] = "expired"
       THEN /\ order' = [order EXCEPT ![prev[t]] = IF @ = "pending" THEN "deleted" ELSE @]
            /\ pc' = [pc EXCEPT ![t] = "create"]
            /\ UNCHANGED lock
       ELSE /\ pc' = [pc EXCEPT ![t] = "idle"]
            /\ Release(t)
            /\ UNCHANGED order
  /\ UNCHANGED <<sStatus, urlGiven, events, paidCount, noOrder, cartFull, prev, cur, res, nextS>>

(* 決済の画面の作成。成功、時間切れ（Stripe では作られたが応答が無い）、失敗 *)
Create(t) ==
  /\ pc[t] = "create"
  /\ IF nextS > MaxSess
       THEN /\ pc' = [pc EXCEPT ![t] = "idle"] /\ Release(t)
            /\ UNCHANGED <<sStatus, cur, nextS>>
       ELSE \/ /\ sStatus' = [sStatus EXCEPT ![nextS] = "open"]
               /\ cur' = [cur EXCEPT ![t] = nextS]
               /\ nextS' = nextS + 1
               /\ pc' = [pc EXCEPT ![t] = "store"]
               /\ UNCHANGED lock
            \/ /\ sStatus' = [sStatus EXCEPT ![nextS] = "open"]   \* 時間切れ
               /\ nextS' = nextS + 1
               /\ pc' = [pc EXCEPT ![t] = "idle"] /\ Release(t)
               /\ UNCHANGED cur
            \/ /\ pc' = [pc EXCEPT ![t] = "idle"] /\ Release(t)  \* 失敗
               /\ UNCHANGED <<sStatus, cur, nextS>>
  /\ UNCHANGED <<urlGiven, order, events, paidCount, noOrder, cartFull, prev, res>>

(* 注文の保存。部分の一意の索引で、所有者の決済待ちは1つだけ。失敗なら作った画面を終わらせる（補償。失敗しうる） *)
Store(t) ==
  /\ pc[t] = "store"
  /\ LET s == cur[t] IN
     \/ /\ PendingOf = {}
        /\ (CartCheck => cartFull)
        /\ order' = [order EXCEPT ![s] = "pending"]
        /\ pc' = [pc EXCEPT ![t] = "redirect"]
        /\ UNCHANGED <<sStatus, events, lock>>
     \/ /\ \/ /\ sStatus[s] = "open"
              /\ sStatus' = [sStatus EXCEPT ![s] = "expired"]
              /\ events' = events \cup {<<s, "expired">>}
           \/ UNCHANGED <<sStatus, events>>        \* 補償も失敗
        /\ pc' = [pc EXCEPT ![t] = "idle"] /\ Release(t)
        /\ UNCHANGED order
  /\ UNCHANGED <<urlGiven, paidCount, noOrder, cartFull, prev, cur, res, nextS>>

Redirect(t) ==
  /\ pc[t] = "redirect"
  /\ urlGiven' = urlGiven \cup {cur[t]}
  /\ pc' = [pc EXCEPT ![t] = "idle"] /\ Release(t)
  /\ UNCHANGED <<sStatus, order, events, paidCount, noOrder, cartFull, prev, cur, res, nextS>>

(* 閲覧者は、URL を持っている開いた画面ならどれでも払える（戻る、前のタブ） *)
Pay(s) ==
  /\ s \in urlGiven /\ sStatus[s] = "open"
  /\ sStatus' = [sStatus EXCEPT ![s] = "complete"]
  /\ events' = events \cup {<<s, "completed">>}
  /\ UNCHANGED <<urlGiven, order, paidCount, noOrder, cartFull, lock, pc, prev, cur, res, nextS>>

(* Stripe の期限 *)
TimeOut(s) ==
  /\ sStatus[s] = "open"
  /\ sStatus' = [sStatus EXCEPT ![s] = "expired"]
  /\ events' = events \cup {<<s, "expired">>}
  /\ UNCHANGED <<urlGiven, order, paidCount, noOrder, cartFull, lock, pc, prev, cur, res, nextS>>

MarkPaid(s) ==
  /\ order' = [order EXCEPT ![s] = "paid"]
  /\ paidCount' = [paidCount EXCEPT ![s] = @ + 1]
  /\ cartFull' = FALSE

(* 通知の受け口。同じ出来事が何度でも届く。状態の条件（決済待ちだけ）で反映する *)
Deliver(e) ==
  /\ e \in events
  /\ LET s == e[1] IN
     IF e[2] = "completed"
       THEN IF order[s] = "pending"
              THEN MarkPaid(s) /\ UNCHANGED noOrder
              ELSE IF order[s] = "paid"
                     THEN UNCHANGED <<order, paidCount, cartFull, noOrder>>
                     ELSE /\ noOrder' = noOrder + 1
                          /\ UNCHANGED <<order, paidCount, cartFull>>
       ELSE /\ order' = [order EXCEPT ![s] = IF @ = "pending" THEN "deleted" ELSE @]
            /\ UNCHANGED <<paidCount, cartFull, noOrder>>
  /\ UNCHANGED <<sStatus, urlGiven, events, lock, pc, prev, cur, res, nextS>>

(* J-2: 決済待ちの注文を Stripe に照会してから消す・支払い済みにする *)
Sweep(s) ==
  /\ order[s] = "pending"
  /\ \/ /\ sStatus[s] = "expired"
        /\ order' = [order EXCEPT ![s] = "deleted"]
        /\ UNCHANGED <<paidCount, cartFull>>
     \/ /\ sStatus[s] = "complete"
        /\ MarkPaid(s)
  /\ UNCHANGED <<sStatus, urlGiven, events, noOrder, lock, pc, prev, cur, res, nextS>>

Next ==
  \/ \E t \in Tabs : Start(t) \/ Expire(t) \/ ReadPrev(t) \/ AfterExpire(t) \/ Create(t) \/ Store(t) \/ Redirect(t)
  \/ \E s \in Sess : Pay(s) \/ TimeOut(s) \/ Sweep(s)
  \/ \E e \in events : Deliver(e)

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ sStatus \in [Sess -> {"none", "open", "complete", "expired"}]
  /\ order \in [Sess -> {"none", "pending", "paid", "deleted"}]
  /\ urlGiven \subseteq Sess

\* 性質
AtMostOnePayment == Cardinality({s \in Sess : sStatus[s] = "complete"}) <= 1
CompleteKeepsOrder == \A s \in Sess : sStatus[s] = "complete" => order[s] \in {"pending", "paid"}
OnePending == Cardinality(PendingOf) <= 1
PaidOnce == \A s \in Sess : paidCount[s] <= 1
NoOrphanPayment == noOrder = 0
\* 到達の確かめ（違反すれば、その状態に到達している）
NeverPaid == \A s \in Sess : order[s] # "paid"
NeverRetried == nextS <= 2
NeverPrevPaid == \A t \in Tabs : ~(pc[t] = "afterExpire" /\ res[t] = "complete")
=============================================================================
