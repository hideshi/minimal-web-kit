#!/usr/bin/env python3
"""在庫の管理のワイヤーを1枚の静的な HTML に書き出す。

もとにした画面の設計: ../screens.md（担当の案）。枠と部品と見た目は物販のワイヤー（../../shop/wireframe/build.py）の
関数とキットの style.css を使う。データは作り物。使い捨てで、実装に流用しない。
使い方: python3 build.py  → index.html を書き出す
"""
from pathlib import Path

HERE = Path(__file__).resolve().parent
SRC = HERE.parents[1] / "shop" / "wireframe" / "build.py"
W = {"__file__": str(SRC), "__name__": "wire"}
exec(compile(SRC.read_text(encoding="utf-8").split('\n(HERE / "index.html")')[0], str(SRC), "exec"), W)
h, field, checkbox, error, submit, yen = (W[k] for k in ("h", "field", "checkbox", "error", "submit", "yen"))
W["SCREENS"].clear()
W["ADMIN_NAV"][:] = [("お知らせの管理", "#top"), ("カタログの管理", "#SCR-6--default"), ("注文の管理", "#SCR-9--open"),
                     ("送料の管理", "#top"), ("在庫の一覧", "#SCR-22--default"), ("お問い合わせの管理", "#top"), ("パスキーの管理", "#top")]
screen = W["screen"]
public = lambda body, notes, cur="カタログ": W["public_shell"](body, notes, cur)
admin = lambda body, notes, cur, page=False: W["admin_shell"](body, notes, cur, page)

# 商品: 名前、価格、在庫数、売約済み、決済中（売れる数は計算する）
GOODS = [("風見の盾 小", 6800, 5, 5, 1), ("練習用の剣", 3200, 2, 1, 1), ("風見の盾 大", 9800, 5, 1, 1), ("持ち手の布", 700, 24, 3, 0)]
left = lambda g: g[2] - g[3] - g[4]


def stock_note(n):
    return '<p><strong>売り切れ</strong></p>' if n <= 0 else f"<p>残り{n}点</p>" if n <= 3 else ""


def detail(g, err="", top=""):
    n = left(g)
    buy = f'<p class="price">{yen(g[1])}（税込）</p>{stock_note(n)}'
    if n <= 0:
        buy += '<p><a href="#SCR-3--short">カートを見る</a></p>'
    else:
        buy += '<p>発送の目安: ご入金の確認後、3日以内に発送します。</p><p>送料は、カートで受け取り方とお届け先の都道府県を選ぶと計算します。<a href="#SCR-3--short">カートを見る</a></p>'
        buy += f'<form method="post" action="#" class="card">{field("cart-qty", "数量", "1", options=[str(i) for i in range(1, min(3, n) + 1)], err=err)}{submit("カートに入れる")}</form>'
    return f'{top}<article><h1>{h(g[0])}</h1>{W["cover"](g[0])}<section aria-labelledby="buy-heading"><h2 id="buy-heading">購入</h2>{buy}</section><div class="text-body"><p>（今のカタログの本文がここに続く）</p></div></article><p><a href="#SCR-2--default">カタログの一覧へ戻る</a></p>'


a = screen("SCR-1", "カタログの項目の詳細（差分）", "public")
a("default", "残り3点", public(detail(GOODS[2]), ["SHOP-INV-79", "AC-97"]))
a("many", "4点以上", public(detail(GOODS[3]), ["SHOP-INV-79 数を出さない"]))
a("soldout", "売り切れ", public(detail(GOODS[1]), ["SHOP-INV-79", "AC-96"]))
a("over", "残りより多く入れようとした", public(detail(GOODS[2], "残り3点です。今カートに2つ入っているので、あと1つまで入れられます。"), ["SHOP-INV-80", "AC-98"]))
a("gone", "開いた後に売り切れた", public(detail(GOODS[1], top=error("売り切れのため、カートに入れられませんでした。")), ["SHOP-INV-80"]))

LEAD = "入金から3週間以内に発送"
WAIT = [("風見の盾 青", 9800, 0, 0, 0), ("革の手甲", 4200, 2, 1, 0), ("留め具", 300, 0, 2, 0)]  # 在庫がなくなっても注文を受ける商品（Q-102）


def detail_wait(g, word="製作", LEAD=LEAD):
    n, link = left(g), '<p>送料は、カートで受け取り方とお届け先の都道府県を選ぶと計算します。<a href="#SCR-3--wait">カートを見る</a></p>'
    note = stock_note(n) if n > 0 else "<p><strong>在庫なし</strong></p>"
    when = f"<p>発送の目安: ご入金の確認後、3日以内に発送します。</p><p>在庫より多くご注文のときは、まとめてご注文後に{word}します（{LEAD}）。</p>" if n > 0 else f"<p>ご注文後に{word}: {LEAD}</p>"
    form = f'<form method="post" action="#" class="card">{field("cart-qty", "数量", "1", options=["1", "2", "3"])}{submit("カートに入れる")}</form>'
    return f'<article><h1>{h(g[0])}</h1>{W["cover"](g[0])}<section aria-labelledby="buy-heading"><h2 id="buy-heading">購入</h2><p class="price">{yen(g[1])}（税込）</p>{note}{when}{link}{form}</section></article>'


a("wait", "在庫なし・注文は受ける", public(detail_wait(WAIT[0]), ["SHOP-INV-86", "AC-117"]))
a("wait-left", "残り1点・注文は受ける", public(detail_wait(WAIT[1], "お取り寄せ", "入金から10日以内に発送"), ["SHOP-INV-86", "AC-117"]))

a = screen("SCR-2", "カタログの公開一覧（差分）", "public")
cards = "".join(f'<li class="card card-link">{W["cover"](g[0], 320, 200)}<h3 class="card-title"><a href="#SCR-1--{t}">{h(g[0])}</a></h3><p class="price">{yen(g[1])}（税込）</p>{stock_note(left(g))}</li>'
                for g, t in ((GOODS[3], "many"), (GOODS[2], "default"), (GOODS[1], "soldout")))
cards += f'<li class="card card-link">{W["cover"](WAIT[0][0], 320, 200)}<h3 class="card-title"><a href="#SCR-1--wait">{h(WAIT[0][0])}</a></h3><p class="price">{yen(WAIT[0][1])}（税込）</p><p>在庫なし・ご注文後に製作</p></li>'
a("default", "一覧", public(f'<h1>カタログ</h1><p>（絞り込みは今のまま）</p><section aria-labelledby="r"><h2 id="r">検索結果</h2><p>このページに4件（1ページ目）</p><ul class="card-list" role="list">{cards}</ul></section>', ["SHOP-INV-79"]))


def line(i, g, qty, note, buyable=True, lead=""):
    price = f'<p class="nowrap">{yen(g[1])}（税込）</p>' + (f"<p>{h(lead)}</p>" if lead else "") if buyable else ""
    q = field(f"qty-{i}", f"{g[0]}の数量", str(qty), label_hidden=True, options=[str(n) for n in range(1, 4)], extra_desc=f"note-{i}" if note else "")
    return f"""<li class="card cart-line"><div class="cart-line-info"><h3><a href="#SCR-1--default">{h(g[0])}</a></h3>{price}<div id="note-{i}">{f'<p class="field-error">{h(note)}</p>' if note else ""}</div></div>
<div class="cart-line-qty qty-select"><p class="cart-line-label" aria-hidden="true">数量</p>{q}<button type="button" class="btn btn-secondary">カートから外す</button></div>
<p class="cart-line-subtotal">小計 <span class="nowrap">{yen(g[1] * qty) if buyable else "—"}</span></p></li>"""


def cart(errs=()):
    one = ("風見の盾 大", 9800, 5, 4, 0)
    rows = line(1, one, 2, "残り1点です。数量を1にしてください。") + line(2, GOODS[1], 1, "売り切れました。「カートから外す」を押してください。", False) + line(3, GOODS[3], 1, "")
    top = error("決済へ進めませんでした。次を確かめてください。", errs) if errs else ""
    return f'<h1>カート</h1>{top}<div class="card"><p>商品の合計 {yen(9800 * 2 + 700)}（税込）・3点</p><p><a href="#top">受け取り方と決済へ</a></p></div><h2>カートの中身（価格は税込）</h2><ul class="cart-lines" role="list">{rows}</ul><p>（受け取り方と送料から下は今のまま）</p>{W["action_bar"](submit("決済へ進む"))}'


a = screen("SCR-3", "カート（差分）", "public")
a("short", "足りない・売り切れ", public(cart(), ["SHOP-INV-80", "AC-99"], "カート"))
a("refused", "「決済へ進む」を押した", public(cart([("風見の盾 大は残り1点です。数量を1にしてください。", "qty-1"), ("練習用の剣は売り切れました。「カートから外す」を押してください。", "qty-2")]), ["SHOP-INV-75", "SHOP-INV-80", "AC-100"], "カート"))

rows = line(1, WAIT[0], 1, "", lead=f"在庫なし・ご注文後に製作: {LEAD}") + line(2, WAIT[1], 2, "", lead="残り1点のため、2点まとめてご注文後にお取り寄せ: 入金から10日以内に発送") + line(3, GOODS[3], 1, "", lead="在庫品（ご注文後に用意する商品とまとめて発送）")
a("wait", "ご注文後に用意する商品", public(f'<h1>カート</h1><div class="card"><p>商品の合計 {yen(9800 + 4200 * 2 + 700)}（税込）・4点</p><p><a href="#top">受け取り方と決済へ</a></p></div><h2>カートの中身（価格は税込）</h2><ul class="cart-lines" role="list">{rows}</ul><p>（受け取り方と送料から下は今のまま）</p>{W["action_bar"](submit("決済へ進む"))}', ["SHOP-INV-86", "AC-118"], "カート"))

BASE = "お店にある数。発送を待っている分も含めて数えてください。発送済みか受け渡し済みにすると、自動で減ります。空にすると在庫を数えません。"
NOW = "今は、売約済み1点、決済中1点、売れる数3点です。"


OUTS = ["売り切れにする", "注文を受けて、作って送る", "注文を受けて、取り寄せて送る"]
LEAD_HINT = "受注生産の商品と、在庫がなくなっても注文を受ける商品では必須です。在庫がなくなっても注文を受ける商品では、在庫がある間のご注文には出ません。期間か期限で書きます。例: 入金から3週間以内に発送"


def item(value, hint, err="", mto=False, out=0, lead="", lead_err=""):
    f = field("item-price", "価格", "9800", hint="税込の円。空にすると販売しません。", optional=True)
    f += checkbox("item-mto", "受注生産", checked=mto) + field("item-lead", "発送までの目安", lead, hint=LEAD_HINT, err=lead_err) + field("item-stock", "在庫数", value, hint=hint, err=err, optional=True)
    f += field("item-out", "在庫がなくなったら", OUTS[out], hint="注文を受けるときは、「在庫数」と「発送までの目安」も入れてください。", options=OUTS)
    f += field("item-max", "1回のご注文の上限", "", hint="空なら3。1〜10の半角数字。", optional=True)
    return f'<h1>項目の編集</h1><form method="post" action="#" class="card"><p>（題名・本文・画像などは今のまま）</p><fieldset class="form-group"><legend>販売</legend>{f}</fieldset>{submit("変更を保存する")}</form>'


a = screen("SCR-6", "カタログの項目の作成・編集（差分）", "admin")
a("default", "数えている商品", admin(item("5", BASE + NOW), ["SHOP-INV-73", "AC-91"], "カタログの管理"))
a("new", "数えていない商品", admin(item("", BASE), ["SHOP-INV-73"], "カタログの管理"))
a("range", "範囲の誤り", admin(item("-1", BASE + NOW, "在庫数は、0〜9999の半角数字で入れてください。"), ["AC-91"], "カタログの管理"))
a("mto", "受注生産と両方", admin(item("5", BASE, "受注生産の商品には、在庫数を入れられません。空にするか、「受注生産」の印を外してください。", True), ["SHOP-INV-74", "AC-92"], "カタログの管理"))
a("moved", "開いた後に変わっていた", admin(item("4", BASE + "今は、売約済み0点、決済中1点、売れる数3点です。", "画面を開いた後に、在庫数が4に変わりました。今の数を確かめて、入れ直してください。"), ["SHOP-INV-81", "AC-93"], "カタログの管理"))
a("wait", "なくなっても注文を受ける", admin(item("0", BASE + "今は、売約済み0点、決済中0点、売れる数0点です。", out=1, lead=LEAD), ["SHOP-INV-85", "AC-116"], "カタログの管理"))
a("wait-err", "目安と在庫数が空", admin(item("", BASE, "在庫がなくなっても注文を受ける商品は、在庫数を入れてください。お店に無いときは0を入れます。", out=2, lead_err="在庫がなくなっても注文を受ける商品は、発送までの目安を入れてください。"), ["SHOP-INV-85", "AC-116"], "カタログの管理"))


def ask(err=""):
    return W["choices"]("order-returned", "商品は手元にありますか", ["ある（在庫数に戻す）", "ない、または傷んでいて売れない（在庫数に戻さない）"], [], err=err,
                        hint="キャンセルにするときだけ、選んでください。商品が2つ以上で、一部だけ手元にあるときは、「ある」を選んで保存した後に、在庫数を減らしてください。")


ASK = ask()


def order(status, states, note, extra="", chosen=""):
    rows = [("注文番号", "KZM-7K3Q9P2M"), ("商品と数量", "風見の盾 大 × 1"), ("受け取り方", "宅配便（宮城県）"), ("今の状態", status)]
    return f'<h1>注文の編集</h1>{W["kv"]("どの注文か", rows, hidden=True)}<p>{h(note)}</p><form method="post" action="#" class="card">{W["choices"]("order-status", "状態", states, [chosen or status])}{extra}{submit("変更を保存する")}</form><p><a href="#top">注文の詳細へ戻る</a></p>'


a = screen("SCR-9", "注文の編集（差分）", "admin")
a("open", "支払い済み", admin(order("支払い済み", ["支払い済み", "製作中", "発送済み", "キャンセル"], "発送済みにすると、在庫数が減ります。キャンセルにすると、商品はまた売れるようになります。傷んでいて売れないときは、保存した後に在庫数を減らしてください。"), ["SHOP-INV-76", "SHOP-INV-77", "運送会社と送り状番号の欄と、発送のお知らせの注意は今のまま（ここでは省いた）"], "注文の管理"))
a("shipped", "発送済み", admin(order("発送済み", ["発送済み", "支払い済み", "製作中", "キャンセル"], "支払い済みか製作中に戻すと、発送のときに減らした分だけ、在庫数が自動で増えます。発送の後に在庫数を自分で入れ直していたら、増えた後の数が実際の数と合っているか確かめてください。</p><p>返品や荷物の紛失のときは、戻さずにキャンセルにしてください。", ASK), ["SHOP-INV-77", "AC-110"], "注文の管理"))
a("return", "手元にあるかを選ばずにキャンセル", admin(order("発送済み", ["発送済み", "支払い済み", "製作中", "キャンセル"], "支払い済みか製作中に戻すと、発送のときに減らした分だけ、在庫数が自動で増えます。発送の後に在庫数を自分で入れ直していたら、増えた後の数が実際の数と合っているか確かめてください。</p><p>返品や荷物の紛失のときは、戻さずにキャンセルにしてください。", ask("商品が手元にあるかを選んでください。"), "キャンセル"), ["SHOP-INV-84", "AC-113"], "注文の管理"))
a("cancelled", "キャンセル", admin(order("キャンセル", ["キャンセル", "支払い済み", "製作中"], "支払い済みか製作中に戻すと、この注文の分がまた売約済みになります。"), ["SHOP-INV-76", "AC-108"], "注文の管理"))


WAIT_ROW = {WAIT[2][0]: ("取り寄せる", "お取り寄せ"), WAIT[0][0]: ("作る", "製作")}


def stock(goods, uncounted):
    out = "<h1>在庫の一覧</h1><p>売れる数は、在庫数から、売約済み（支払い済みで、まだ渡していない数）と決済中（お客さまが支払いの途中の数）を引いた数です。</p><p>受注生産の商品は、在庫を数えないので、ここには出ません。</p>"
    short = [g for g in goods if left(g) < 0 and g[0] not in WAIT_ROW]
    if short:
        out += '<div class="alert alert-warning"><p>在庫数が足りない商品があります。数え直すか、作り足してください。</p><ul class="richtext-list">' + "".join(f'<li><a href="#SCR-6--default">{h(g[0])}</a>: {-left(g)}点不足</li>' for g in short) + "</ul></div>"
    if goods:
        heads = [("商品", ""), ("在庫数", ""), ("売約済み", ""), ("決済中", ""), ("売れる数", "")]
        th = "".join(f'<th scope="col" role="columnheader">{k}' + (f'<br><span class="text-meta">{v}</span>' if v else "") + "</th>" for k, v in heads)
        body = ""
        for g in sorted(goods, key=left):
            n = left(g)
            cells = [f'<a href="#SCR-6--default">{h(g[0])}</a>', g[2], g[3], g[4], (f"<strong>あと{-n}点{WAIT_ROW[g[0]][0]}</strong>" if n < 0 else f"0（ご注文後に{WAIT_ROW[g[0]][1]}）") if g[0] in WAIT_ROW and n <= 0 else f"<strong>{-n}点不足</strong>" if n < 0 else "0（売り切れ）" if n == 0 else n]
            body += '<tr role="row">' + "".join(f'<td role="cell" data-label="{k}">{c}</td>' for (k, _), c in zip(heads, cells)) + "</tr>"
        out += f'<div class="table-container"><table class="table-stack" role="table"><caption class="admin-caption">在庫を数えている商品（売れる数の少ない順）</caption><thead role="rowgroup"><tr role="row">{th}</tr></thead><tbody role="rowgroup">{body}</tbody></table></div>'
    else:
        out += "<p>在庫を数えている商品はまだありません。</p>"
    if uncounted:
        out += '<h2>在庫を数えていない商品</h2><p>在庫数を入れると、売り切れたときに自動で止まります。</p><ul class="richtext-list">' + "".join(f'<li><a href="#SCR-6--new">{h(x)}</a></li>' for x in uncounted) + "</ul>"
    return out


a = screen("SCR-22", "在庫の一覧（新しい画面）", "admin")
notes = ["CALC-5", "SHOP-INV-83", "AC-94", "AC-111", "受注生産の商品と、価格の無い商品は、どちらの一覧にも出さない"]
a("default", "足りない商品あり", admin(stock(GOODS, ["補修のテープ"]), notes, "在庫の一覧", True))
a("wait", "なくなっても注文を受ける商品あり", admin(stock([*GOODS[1:], WAIT[0], WAIT[2]], []), [*notes, "AC-121"], "在庫の一覧", True))
a("fine", "足りている", admin(stock(GOODS[1:], []), notes, "在庫の一覧", True))
a("phone", "狭い幅", admin(stock(GOODS, ["補修のテープ"]), notes, "在庫の一覧", True).replace("wf-desktop", "wf-phone"))
a("empty", "まだ数えていない", admin(stock([], ["風見の盾 大", "練習用の剣"]), notes, "在庫の一覧", True))

html = W["render"]().replace("物販の機能のワイヤー", "在庫の管理のワイヤー").replace("ワイヤー: 物販の機能。もとにした画面の設計: docs/plans/shop/screens.md（担当の案。レビューの反映の後）", "ワイヤー: 在庫の管理。もとにした画面の設計: docs/plans/shop-stock/screens.md（担当の案）")
(HERE / "index.html").write_text(html, encoding="utf-8")
print("wrote", sum(len(s["states"]) for s in W["SCREENS"]), "states")
