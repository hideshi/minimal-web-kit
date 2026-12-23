---------------------------- MODULE Tracking ----------------------------
(* 同じ送り状番号の同時の保存。Q-33 の (3)。対応する設計: design.md の DD-6「同時の操作」、R-4。
   運送会社と番号は1組だけを扱う。注文の届け先は Stripe にあり、支払いの後は変わらないとみなす。
   運営者ごとに: (1) トランザクションの外で、同じ番号のほかの注文の組を読む →
   (2) Stripe から届け先を読んで比べる（読めないことがある）→
   (3) 書き込みのトランザクションで組を読み直し、同じなら保存する（SQLite は書き込みを1つずつ通す）。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS Orders, Admins, GroupA, Reread  \* GroupA: 届け先（氏名と住所）が同じ注文の組。ほかの注文はそれぞれ別の届け先

Recipient[o \in Orders] == IF o \in GroupA THEN "A" ELSE o

VARIABLES has,       \* 番号を持つ注文の集合
          apc, target, seen, ok

vars == <<has, apc, target, seen, ok>>

Init == /\ has = {}
        /\ apc = [a \in Admins |-> "idle"]
        /\ target = [a \in Admins |-> CHOOSE o \in Orders : TRUE]
        /\ seen = [a \in Admins |-> {}]
        /\ ok = [a \in Admins |-> FALSE]

Begin(a) == /\ apc[a] = "idle"
            /\ \E o \in Orders \ has :
                 /\ target' = [target EXCEPT ![a] = o]
                 /\ seen' = [seen EXCEPT ![a] = has \ {o}]
            /\ apc' = [apc EXCEPT ![a] = "compare"]
            /\ UNCHANGED <<has, ok>>

Compare(a) == /\ apc[a] = "compare"
              /\ \/ /\ ok' = [ok EXCEPT ![a] = \A o \in seen[a] : Recipient[o] = Recipient[target[a]]]
                    /\ apc' = [apc EXCEPT ![a] = "commit"]
                 \/ /\ apc' = [apc EXCEPT ![a] = "idle"]   \* Stripe を読めない: 保存しない
                    /\ UNCHANGED ok
              /\ UNCHANGED <<has, target, seen>>

Commit(a) == /\ apc[a] = "commit"
             /\ IF ok[a] /\ (Reread => (has \ {target[a]}) = seen[a])
                  THEN has' = has \cup {target[a]}
                  ELSE UNCHANGED has
             /\ apc' = [apc EXCEPT ![a] = "idle"]
             /\ UNCHANGED <<target, seen, ok>>

(* 番号を外す（直す）保存。届け先の確かめは要らない *)
Remove == /\ \E o \in has : has' = has \ {o}
          /\ UNCHANGED <<apc, target, seen, ok>>

Next == \E a \in Admins : Begin(a) \/ Compare(a) \/ Commit(a)
        \/ Remove

Spec == Init /\ [][Next]_vars

SameRecipient == \A o1, o2 \in has : Recipient[o1] = Recipient[o2]
\* 到達の確かめ: 同じ届け先の2つの注文が同じ番号を持てる
NeverShared == Cardinality(has) <= 1
=============================================================================
