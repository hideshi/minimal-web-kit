#!/usr/bin/env python3
"""物販の機能のワイヤーを1枚の静的な HTML に書き出す。

もとにした画面の設計: docs/plans/shop/screens.md（承認の状態: 担当の案）。
ダミーデータの正本は data.json。JavaScript は使わない（画面と状態はページ内のリンクで移る）。
ワイヤーは意見を引き出すための使い捨て。実装に流用しない。

使い方: python3 build.py  → index.html を書き出す
"""
import json
import math
import re
from html import escape as h
from pathlib import Path

HERE = Path(__file__).resolve().parent
D = json.loads((HERE / "data.json").read_text(encoding="utf-8"))

ITEMS = {i["key"]: i for i in D["items"]}
CLASSES = {c["key"]: c for c in D["classes"]}
METHODS = {m["key"]: m for m in D["methods"]}
ZONES = D["zones"]
PREFS = (  # JIS X 0401 の順
    "北海道 青森県 岩手県 宮城県 秋田県 山形県 福島県 茨城県 栃木県 群馬県 埼玉県 千葉県 東京都 神奈川県 "
    "新潟県 富山県 石川県 福井県 山梨県 長野県 岐阜県 静岡県 愛知県 三重県 滋賀県 京都府 大阪府 兵庫県 奈良県 和歌山県 "
    "鳥取県 島根県 岡山県 広島県 山口県 徳島県 香川県 愛媛県 高知県 福岡県 佐賀県 長崎県 熊本県 大分県 宮崎県 鹿児島県 沖縄県"
).split()
assert len(PREFS) == 47 and sorted(PREFS) == sorted(p for z in ZONES for p in z["prefs"]), "地域の都道府県が47にちょうど1回ずつ入っていない"
_SEQ = [0]


def uniq(name):
    # 状態ごとの節が1枚の HTML に並ぶので、ラジオの組の名前を節ごとに分ける
    _SEQ[0] += 1
    return f"{name}-{_SEQ[0]}"
SHOP = D["site"]["name"]
PFX = D["site"]["order_prefix"]


def yen(n):
    return f"¥{n:,}"


def zone_index(pref):
    for i, z in enumerate(ZONES):
        if pref in z["prefs"]:
            return i
    return None


def shipping(method_key, pref, lines):
    """CALC-2・CALC-3。送れないときは None と送れない区分の名前を返す。"""
    m = METHODS[method_key]
    goods = sum(ITEMS[l["item"]]["price"] * l["qty"] for l in lines)
    if m["free"] is not None and goods >= m["free"]:
        return 0, []
    if not m["address"]:
        return m["flat"], []
    zi = zone_index(pref)
    by_class = {}
    for l in lines:
        c = ITEMS[l["item"]]["class"]
        by_class[c] = by_class.get(c, 0) + l["qty"]
    total, ng = 0, []
    for c, qty in by_class.items():
        rate = D["rates"][method_key][c][zi]
        if rate is None:
            ng.append(c)
            continue
        cap = CLASSES[c]["capacity"]
        boxes = math.ceil(qty / cap) if cap else 1
        total += rate * boxes  # per_class
    return (None if ng else total), ng


def goods_total(lines):
    return sum(ITEMS[l["item"]]["price"] * l["qty"] for l in lines)


# ---- 枠と共通の部品 ----------------------------------------------------

SCREENS = []  # (id, name, kind, [(state_id, state_name, html, notes)])


def screen(sid, name, kind):
    entry = {"id": sid, "name": name, "kind": kind, "states": []}
    SCREENS.append(entry)

    def add(state, label, body, notes=None):
        entry["states"].append({"id": f"{sid}--{state}", "label": label, "body": body, "notes": notes or []})

    return add


def public_frame(title, body, notes):
    # 公開面は注記の欄を出さず、HTML のコメントにする（dev-wireframe 手順4）
    comments = "".join(f"\n<!-- 注記: {h(n)} -->" for n in notes)
    return f"""<div class="device phone">
<header class="site-header"><span class="site-name">{h(SHOP)}</span>
<nav aria-label="公開メニュー"><a href="#SCR-2--default">カタログ</a> <a href="#SCR-3--default">カート</a> <a href="#SCR-5--default">プライバシーポリシー</a></nav></header>
<main>{comments}
<h1>{h(title)}</h1>
{body}
</main>
<footer class="site-footer"><a href="#">特定商取引法に基づく表記</a></footer>
</div>"""


ADMIN_NAV = [("お知らせ", "#"), ("カタログ", "#SCR-6--default"), ("注文", "#SCR-7--default"), ("送料", "#SCR-11--default"), ("アカウント", "#")]


def admin_frame(title, body, notes, current):
    nav = "".join(
        f'<li><a href="{href}"{" aria-current=\"page\"" if label == current else ""}>{h(label)}</a></li>' for label, href in ADMIN_NAV
    )
    note_html = ""
    if notes:
        lis = "".join(f"<li>{h(n)}</li>" for n in notes)
        note_html = f'<details class="annot"><summary>注記（業務規則と画面の設計の箇所）</summary><ul>{lis}</ul></details>'
    return f"""<div class="device desktop">
<header class="admin-header"><span class="site-name">{h(SHOP)} 管理画面</span><span class="who">管理者としてログイン中</span></header>
<div class="admin-body"><nav aria-label="管理メニュー"><ul>{nav}</ul></nav>
<main>
<h1>{h(title)}</h1>
{body}
</main></div>
</div>
{note_html}"""


def notice(text):
    return f'<p class="notice" role="status">{h(text)}</p>'


def error_box(text):
    return f'<div class="error" role="alert"><p>{h(text)}</p></div>'


def caution(lines):
    lis = "".join(f"<li>{h(l)}</li>" for l in lines)
    return f'<div class="caution"><p><strong>設定に足りないところがあります</strong></p><ul>{lis}</ul></div>'


def field(label, control, help_text="", err="", required=False, fid=""):
    req = '<span class="req">（必須）</span>' if required else ""
    e = f'<p class="field-error" id="{fid}-err">{h(err)}</p>' if err else ""
    hp = f'<p class="help">{h(help_text)}</p>' if help_text else ""
    cls = "field has-error" if err else "field"
    return f'<div class="{cls}"><label for="{fid}">{h(label)}{req}</label>{hp}{e}{control}</div>'


def text_input(fid, value="", err=False, size=""):
    inv = ' aria-invalid="true"' if err else ""
    return f'<input id="{fid}" type="text" value="{h(value)}"{inv}{size}>'


def select(fid, options, selected=None, err=False):
    inv = ' aria-invalid="true"' if err else ""
    opts = "".join(f'<option{" selected" if o == selected else ""}>{h(o)}</option>' for o in options)
    return f'<select id="{fid}"{inv}>{opts}</select>'


def radios(legend, name, options, checked=None, help_text="", err=""):
    name = uniq(name)
    items = "".join(
        f'<label class="choice"><input type="radio" name="{name}"{" checked" if o == checked else ""}> {h(o)}</label>' for o in options
    )
    hp = f'<p class="help">{h(help_text)}</p>' if help_text else ""
    e = f'<p class="field-error">{h(err)}</p>' if err else ""
    return f'<fieldset class="field{" has-error" if err else ""}"><legend>{h(legend)}</legend>{hp}{e}{items}</fieldset>'


def btn(text, kind="primary", href=None, disabled=False):
    if href:
        return f'<a class="btn btn-{kind}" href="{href}">{h(text)}</a>'
    d = " disabled" if disabled else ""
    return f'<button type="button" class="btn btn-{kind}"{d}>{h(text)}</button>'


def table(caption, head, rows, cls=""):
    th = "".join(f'<th scope="col">{h(c)}</th>' for c in head)
    body = ""
    for r in rows:
        cells = ""
        for i, c in enumerate(r):
            tag = "th" if i == 0 else "td"
            scope = ' scope="row"' if i == 0 else ""
            cells += f"<{tag}{scope}>{c}</{tag}>"
        body += f"<tr>{cells}</tr>"
    return f'<table class="{cls}"><caption>{h(caption)}</caption><thead><tr>{th}</tr></thead><tbody>{body}</tbody></table>'


def kv(rows, caption):
    body = "".join(f'<tr><th scope="row">{h(k)}</th><td>{v}</td></tr>' for k, v in rows)
    return f'<table class="kv"><caption>{h(caption)}</caption><tbody>{body}</tbody></table>'


def confirm_actions(primary, back, back_href, danger=True):
    kind = "danger" if danger else "primary"
    return f'<div class="actions">{btn(primary, kind)} {btn(back, "secondary", back_href)}</div>'


# ---- SCR-1 カタログの項目の詳細 ----------------------------------------

def scr1():
    add = screen("SCR-1", "カタログの項目の詳細（差分）", "public")

    def body(item, qty_err=""):
        it = ITEMS[item]
        lead = f'<p>受注生産: {h(it["lead"])}</p>' if it["mto"] else ""
        purchase = f"""<section class="purchase" aria-labelledby="buy-h"><h2 id="buy-h">購入</h2>
<p class="price">{yen(it["price"])}<span class="tax">（税込）</span></p>
{lead}
<p>送料は、カートで受け取り方とお届け先の都道府県を選ぶと計算します。<a href="#SCR-3--default">カートを見る</a></p>
{field("数量", select("qty", ["1", "2", "3"], "1", bool(qty_err)), err=qty_err, fid="qty")}
{btn("カートに入れる")}
</section>"""
        return f"""<p class="img-ph">（商品の写真）</p>
{purchase}
<h2>商品について</h2><p>（今のカタログの本文がここに続く）</p>"""

    notes = ["SCR-1: 今の show.html に「購入」の節を足すだけ", "SHOP-INV-2 価格を税込で表示", "SHOP-INV-8 Cookie はカートに入れたときに初めて発行"]
    add("default", "在庫品", public_frame(ITEMS["shield"]["name"], body("shield"), notes))
    add("mto", "受注生産", public_frame(ITEMS["pole"]["name"], body("pole"), notes + ["SHOP-INV-5 受注生産は発送までの目安を出す"]))
    add("limit", "数量の上限を超えた", public_frame(ITEMS["pole"]["name"], body("pole", "この商品は1回のご注文で3つまでです。カートの数量を確かめてください。"), notes + ["SHOP-INV-6 1品3つまで"]))
    noprice = f"""<p class="img-ph">（商品の写真）</p>
<h2>商品について</h2><p>（今のカタログの本文がここに続く）</p>"""
    add("noprice", "価格が空（売らない）", public_frame(ITEMS["chain"]["name"], noprice, ["SHOP-INV-3 価格が空なら「購入」の節を出さない。理由も出さない"]))


# ---- SCR-2 公開一覧 ------------------------------------------------------

def scr2():
    add = screen("SCR-2", "カタログの公開一覧（差分）", "public")
    cards = ""
    for it in D["items"]:
        price = f'<p class="price">{yen(it["price"])}<span class="tax">（税込）</span></p>' if it["price"] else ""
        cards += f'<li class="card"><a href="#SCR-1--{"mto" if it["mto"] and it["price"] else "default" if it["price"] else "noprice"}"><span class="img-ph small">（写真）</span><span class="card-title">{h(it["name"])}</span></a>{price}</li>'
    body = f'<p>（今の絞り込みと並び替えはそのまま）</p><ul class="cards">{cards}</ul>'
    add("default", "一覧", public_frame("カタログ", body, ["SCR-2: カードに価格を足すだけ", "SHOP-INV-3 価格が空の項目は価格を出さない"]))


# ---- SCR-3 カート --------------------------------------------------------

def cart_body(lines, method_key, pref, *, price_changed=False, consent_err=False, top_error="", unavailable=None):
    rows = []
    ng_classes = []
    if method_key:
        fee, ng_classes = shipping(method_key, pref, lines)
    else:
        fee = None
    for idx, l in enumerate(lines):
        it = ITEMS[l["item"]]
        name = f'<a href="#SCR-1--default">{h(it["name"])}</a>'
        if it["mto"]:
            name += f'<br><span class="sub">受注生産: {h(it["lead"])}</span>'
        if price_changed and it.get("prev_price"):
            name += f'<br><span class="warn">価格が変わりました（前: {yen(it["prev_price"])}）</span>'
        if l["item"] == unavailable:
            name += '<br><span class="warn">この商品は、今はお買い求めいただけません。カートから外してください。</span>'
        if it["class"] in ng_classes:
            name += '<br><span class="warn">この受け取り方では、選んだ都道府県へお送りできません。</span>'
        qty = f'<label class="visually-hidden" for="q{idx}">{h(it["name"])}の数量</label>' + select(f"q{idx}", ["1", "2", "3"], str(l["qty"]))
        remove = f'<button type="button" class="btn btn-secondary btn-small">カートから外す<span class="visually-hidden">: {h(it["name"])}</span></button>'
        rows.append([name, yen(it["price"]), qty, yen(it["price"] * l["qty"]), remove])
    goods = goods_total(lines)
    t = table("カートの中身", ["商品", "単価", "数量", "小計", "操作"], rows, "cart")
    any_mto = any(ITEMS[l["item"]]["mto"] for l in lines)

    method_opts = []
    for m in D["methods"]:
        if m["address"]:
            if method_key == m["key"] and fee is not None:
                desc = f'（送料 {yen(fee)}。{yen(m["free"])}以上で無料）'
            else:
                desc = f'（送料はお届け先の都道府県で決まります。{yen(m["free"])}以上で無料）'
        else:
            desc = f'（送料 {yen(m["flat"])}。住所の入力はありません）'
        method_opts.append(m["name"] + desc)
    checked = None
    if method_key:
        m = METHODS[method_key]
        checked = [o for o in method_opts if o.startswith(m["name"])][0]
    pref_field = ""
    if method_key is None or METHODS[method_key]["address"]:
        pref_field = field("お届け先の都道府県", select("pref", ["選んでください"] + PREFS, pref or "選んでください"), "お名前とご住所は、次の決済の画面で入力します。", fid="pref")

    consent = ""
    if any_mto:
        cerr = "承諾等の通知をメールでお送りするため、同意が必要です。" if consent_err else ""
        inv = ' aria-invalid="true"' if consent_err else ""
        consent = f"""<fieldset class="field{" has-error" if consent_err else ""}"><legend>注文に関するメール<span class="req">（必須）</span></legend>
<p class="help">受注生産の商品は、ご注文をお受けしたことをメールでお知らせします（承諾等の通知）。発送のときは運送会社と送り状番号もお知らせします。メールアドレスは決済の画面で入力したものを使い、ほかの目的には使いません。<a href="#SCR-5--default">プライバシーポリシー</a></p>
{f'<p class="field-error">{h(cerr)}</p>' if cerr else ""}
<label class="choice"><input type="checkbox"{inv}> 注文に関するメールを受け取ることに同意する</label></fieldset>"""

    if fee is None and method_key and ng_classes:
        fee_txt, total_txt = "お送りできません", "—"
    elif fee is None:
        fee_txt, total_txt = "受け取り方を選ぶと計算します", "—"
    else:
        fee_txt, total_txt = yen(fee), yen(goods + fee)
    totals = kv([("商品の合計", yen(goods)), ("送料", h(fee_txt)), ("合計（税込）", f"<strong>{h(total_txt)}</strong>")], "お支払いの合計")

    lead_lines = "在庫品はご入金の確認後1週間以内、受注生産の商品は商品ごとの目安までに発送します。" if any_mto else "ご入金の確認後、1週間以内に発送します。"
    terms = f"""<section aria-labelledby="terms-h"><h2 id="terms-h">ご注文の条件</h2><ul>
<li>商品・数量・価格・送料は上の表のとおりです（価格は税込）。</li>
<li>お支払い: クレジットカード。次の決済の画面でお支払いいただいた時に代金をいただきます。</li>
<li>お届け: {h(lead_lines)}</li>
<li>お申込みの撤回・返品: 条件は<a href="#">特定商取引法に基づく表記</a>をご覧ください。</li>
</ul></section>"""

    err = error_box(top_error) if top_error else ""
    return f"""{err}{t}
<div class="actions">{btn("数量を更新する", "secondary")}</div>
<h2>受け取り方と送料</h2>
{radios("受け取り方", "method", method_opts, checked)}
{pref_field}
<div class="actions">{btn("送料を計算する", "secondary")}</div>
{totals}
{terms}
{consent}
<div class="actions">{btn("決済へ進む")}</div>
<p class="help">決済へ進むと、決済サービスの画面に移ります。</p>"""


def scr3():
    add = screen("SCR-3", "カート", "public")
    c = D["cart"]
    base_notes = ["SHOP-INV-10 単価は今の価格", "SHOP-INV-23 注文の条件をカートに出す", "SHOP-INV-38 受注生産があると同意が必須", "SHOP-INV-51 JS なし。送信で計算し直す"]
    add("default", "送料を計算した", public_frame("カート", cart_body(c["lines"], c["method"], c["pref"]), base_notes))
    add("first", "受け取り方を選ぶ前", public_frame("カート", cart_body(c["lines"], None, None), base_notes))
    add("hand", "手渡しを選んだ", public_frame("カート", cart_body(c["lines"], "hand", None), base_notes + ["CALC-3 住所の要らない受け取り方は定額。都道府県の欄を出さない"]))
    add("price", "価格が変わった", public_frame("カート", cart_body(c["lines"], c["method"], c["pref"], price_changed=True), base_notes + ["SHOP-INV-10 価格の変わった行に前の価格"]))
    ng_msg = "お送りできない商品があります。ロングポンプ（青）は、この受け取り方では沖縄県へお送りできません。受け取り方を変えるか、カートから外してください。"
    add("cannot", "送れない・同意なしで押した", public_frame("カート", cart_body(c["lines"], c["method"], "沖縄県", consent_err=True, top_error=ng_msg), base_notes + ["SHOP-INV-11 買えない・送れない商品があると決済へ進めない。ボタンは隠さない", "SHOP-INV-14 額の無い組み合わせは送れない"]))
    lines_u = [{"item": "pole", "qty": 1}, {"item": "jugg", "qty": 1}]
    add("unavailable", "買えなくなった商品がある", public_frame("カート", cart_body(lines_u, c["method"], c["pref"], unavailable="jugg", top_error="お買い求めいただけない商品があります。ジャグ（ボール）をカートから外してから、決済へ進んでください。"), base_notes + ["SHOP-INV-11 非公開か価格が空になった商品があると決済へ進めない", "AC-11 の表示は、カートに残る行と、決済へ進むを押した後のエラー"]))
    add("stripe-fail", "決済の画面を作れなかった", public_frame("カート", cart_body(c["lines"], c["method"], c["pref"], top_error="決済の画面を開けませんでした。カートの中身はそのままで、請求は起きていません。少し時間をおいて、もう一度「決済へ進む」を押してください。"), base_notes + ["SHOP-INV-22 AC-29"]))
    empty = f'<p>カートに商品はありません。</p><p><a href="#SCR-2--default">カタログへ戻る</a></p>'
    add("empty", "空", public_frame("カート", empty, ["受け取り方と決済の節は出さない"]))


# ---- SCR-4 完了 ------------------------------------------------------------

def scr4():
    add = screen("SCR-4", "ご注文の完了の案内", "public")
    o = D["orders"][0]
    body = f"""<p>お支払いの手続きが済みました。お支払いの確認が済みしだい、ご注文をお受けします。</p>
<p>ご注文番号: <strong>{h(PFX + o["no"])}</strong></p>
<p>注文に関するメールに同意された方には、ご注文をお受けしたこと（受注生産の商品）と、発送のお知らせをメールでお送りします。</p>
<p>ご不明な点は<a href="#">お問い合わせ</a>からご連絡ください。その際はご注文番号をお書き添えください。</p>
<p><a class="btn btn-secondary" href="#SCR-2--default">カタログへ戻る</a></p>"""
    add("default", "支払いの後", public_frame("ご注文ありがとうございます。", body, ["SHOP-INV-24 この画面を開いても注文の状態は変わらない", "SHOP-INV-53 注文番号"]))


# ---- SCR-5 プライバシーポリシー -------------------------------------------

def scr5():
    add = screen("SCR-5", "プライバシーポリシー（差分）", "public")
    body = """<p>（今のプライバシーポリシーの本文。下の節は物販を有効にしたときだけ足す）</p>
<h2>商品のご購入について</h2>
<ul>
<li>カート: カートの中身をこのブラウザに結びつけるため、Cookie を使います。最後のご利用から30日で消えます。</li>
<li>注文の記録: 商品・数量・金額・状態・お届け先の都道府県・送り状番号・注文に関するメールへの同意の有無と日時を保存します。終わった注文は、運営者の決めた日数の後に消します（自動で消さない設定もあります）。お名前・ご住所・電話番号・メールアドレスは、このサイトには保存しません。</li>
<li>決済サービス（Stripe）: お支払いとお届け先の情報は、Stripe の画面で入力され、Stripe が保存します。</li>
<li>メールの送信サービス: 注文に関するメールを送るとき、メールアドレスとメールの中身を送信サービスに渡します。</li>
</ul>"""
    add("default", "物販を有効にしたとき", public_frame("プライバシーポリシー", body, ["SHOP-INV-50"]))


# ---- SCR-6 カタログの項目の編集 -------------------------------------------

def scr6():
    add = screen("SCR-6", "カタログの項目の作成・編集（差分）", "admin")

    def body(price, mto, lead, perr="", lerr=""):
        top = error_box("入力内容を確認してください。") if (perr or lerr) else ""
        cls_names = [c["name"] + ("（既定）" if c["default"] else "") for c in D["classes"]]
        chk = " checked" if mto else ""
        return f"""{top}<p>（今の項目の欄: 名前・説明・写真・公開など）</p>
<fieldset class="group"><legend>販売</legend>
{field("価格", text_input("price", price, bool(perr)), "税込の円。空にすると販売しません。", perr, fid="price")}
{field("送料区分", select("cls", cls_names, "長物"), fid="cls")}
<div class="field"><label class="choice"><input type="checkbox"{chk}> 受注生産</label><p class="help">ご注文の後に作る商品。ご注文をお受けしたことをメールでお知らせします。</p></div>
{field("発送までの目安", text_input("lead", lead, bool(lerr)), "期間か期限で書きます。例: 入金から3週間以内に発送", lerr, required=mto, fid="lead")}
</fieldset>
<div class="actions">{btn("変更を保存する")} <a href="#">カタログの一覧へ戻る</a></div>"""

    notes = ["SCR-6: 今の admin_form.html に「販売」の欄の組を足すだけ", "SHOP-INV-1 価格は1〜9,999,999", "SHOP-INV-5 受注生産は目安が必須"]
    add("default", "入力", admin_frame("項目の編集", body("12800", True, "入金から3週間以内に発送"), notes, "カタログ"))
    add("error", "入力の誤り", admin_frame("項目の編集", body("12,800円", True, "", "価格は1から9,999,999までの数字で入れてください。", "受注生産の商品は、発送までの目安を入れてください。"), notes, "カタログ"))


# ---- SCR-7〜10 注文 ----------------------------------------------------------

def order_total(o):
    goods = goods_total(o["lines"])
    fee, _ = shipping(o["method"], o["pref"], o["lines"])
    return goods, fee, goods + fee


def scr7():
    add = screen("SCR-7", "注文の一覧", "admin")
    shown = [o for o in D["orders"] if o["status"] in ("支払い済み", "製作中") or o["check"]]
    rows = []
    for o in shown:
        _, _, total = order_total(o)
        rows.append([h(PFX + o["no"]), h(o["paid"]), h(o["status"]), "要確認" if o["check"] else "", h(METHODS[o["method"]]["name"]), h(o["pref"] or "—"), yen(total), f'<a href="#SCR-8--{"check" if o["check"] else "fail" if o["no"] == "7K3Q9P2M" else "default"}">詳細<span class="visually-hidden">: {h(PFX + o["no"])}</span></a>'])
    statuses = ["決済待ち", "支払い済み", "製作中", "発送済み", "受け渡し済み", "キャンセル", "要確認"]
    on = {"支払い済み", "製作中", "要確認"}
    filt = "".join(f'<label class="choice"><input type="checkbox"{" checked" if s in on else ""}> {s}</label>' for s in statuses)
    head = f'<form class="filter"><fieldset><legend>状態で絞り込む</legend>{filt}</fieldset>{btn("絞り込む", "secondary")}</form>'
    notes = ["SHOP-INV-31 開ける役割（既定はシステム管理者だけ）", "SHOP-INV-28 要確認は色でなく文字で", "届け先は一覧に出さない（読みに行かない）"]
    body = head + table("注文", ["注文番号", "支払いの日時", "状態", "要確認", "受け取り方", "都道府県", "合計", "操作"], rows)
    add("default", "一覧", admin_frame("注文の管理", body, notes, "注文"))
    add("empty", "空", admin_frame("注文の管理", head + "<p>条件に合う注文はありません。</p>", notes, "注文"))


def order_by(no):
    return [o for o in D["orders"] if o["no"] == no][0]


def mail_state(v, applies):
    if not applies:
        return "送りません（対象外）"
    if v is None:
        return "まだ送っていません"
    if v == "失敗":
        return '<span class="warn">送信に失敗しました。お客さまへは、ご自分のメールでお知らせください。</span>'
    return h(v)


def detail_body(o, *, to_fail=False, flash=""):
    goods, fee, total = order_total(o)
    any_mto = any(ITEMS[l["item"]]["mto"] for l in o["lines"])
    m = METHODS[o["method"]]
    check = "なし"
    if o["check"]:
        check = f'<strong>要確認</strong>: 選んだ都道府県（{h(o["pref"])}）と、お届け先の都道府県（{h(o["addr_pref"])}）が違います。{btn("要確認を外す", "secondary")}'
    consent = f'同意あり（{h(o["consent"])}）' if o["consent"] else "同意なし"
    state = kv([
        ("状態", h(o["status"])), ("要確認", check), ("受け取り方", h(m["name"])), ("都道府県", h(o["pref"] or "—")),
        ("運送会社", h(o["carrier"] or "—")), ("送り状番号", h(o["tracking"] or "—")), ("注文に関するメール", consent),
        ("承諾等の通知", mail_state(o["accept_mail"], any_mto and o["consent"])),
        ("出荷の知らせ", mail_state(o["ship_mail"], m["address"] and o["consent"] and o["status"] == "発送済み") if o["status"] == "発送済み" else "まだ送っていません（発送済みにしたときに送ります）" if m["address"] and o["consent"] else "送りません（対象外）"),
        ("作った日時", h(o["created"])), ("支払いの日時", h(o["paid"])), ("最後に更新した日時", h(o["updated"])),
    ], "注文の状態")
    rows = [[h(ITEMS[l["item"]]["name"]), yen(ITEMS[l["item"]]["price"]), str(l["qty"]), yen(ITEMS[l["item"]]["price"] * l["qty"])] for l in o["lines"]]
    lines = table("明細（注文の時の価格）", ["商品", "単価", "数量", "小計"], rows)
    sums = kv([("商品の合計", yen(goods)), ("送料", yen(fee)), ("合計", f"<strong>{yen(total)}</strong>")], "合計")
    if to_fail:
        to = '<p class="warn">お届け先を Stripe から読めませんでした。時間をおいて、この画面を開き直してください。</p>'
    else:
        t = o["to"]
        to = kv([("お名前", h(t["name"])), ("住所", h(t["addr"])), ("電話番号", h(t["tel"])), ("メールアドレス", h(t["mail"]))], "お届け先（Stripe から読んだ値）")
    ops = [btn("編集", "secondary", "#SCR-9--" + ("shipped" if o["status"] == "発送済み" else "hand" if not m["address"] else "default"))]
    if o["status"] == "発送済み" and o["consent"] and m["address"]:
        ops.append(btn("出荷の知らせを送り直す", "secondary", "#SCR-10--default"))
    fl = notice(flash) if flash else ""
    return f"""{fl}<div class="actions">{" ".join(ops)}</div>
{state}
<h2>明細</h2>{lines}{sums}
<h2>お届け先</h2>{to}
<p><a href="#SCR-7--default">注文の一覧へ戻る</a></p>"""


def scr8():
    add = screen("SCR-8", "注文の詳細", "admin")
    notes = ["SHOP-INV-29 届け先は開いたときに Stripe から読み、保存しない", "SHOP-INV-30 明細は注文の時の写し", "応答はキャッシュさせない（設計で確かめる）"]
    o = order_by("RB9MUE3S")
    add("default", "発送済み（送り直しできる）", admin_frame(f"注文: {PFX + o['no']}", detail_body(o, flash="変更を保存しました。出荷の知らせを送りました。"), notes + ["SHOP-INV-40 送り直しは確認の画面を経る"], "注文"))
    o = order_by("H4W8XRTA")
    add("check", "要確認", admin_frame(f"注文: {PFX + o['no']}", detail_body(o), notes + ["SHOP-INV-28 都道府県の食い違い", "受注生産を含まないので承諾等の通知は対象外"], "注文"))
    o = order_by("7K3Q9P2M")
    add("fail", "届け先を読めない・送信の失敗", admin_frame(f"注文: {PFX + o['no']}", detail_body(o, to_fail=True), notes + ["SHOP-INV-35 Stripe に届かなくてもほかの節は出す", "SHOP-INV-44 5回まで送り直して失敗"], "注文"))
    o = order_by("2DNF6Y5C")
    add("hand", "手渡しの注文", admin_frame(f"注文: {PFX + o['no']}", detail_body(o), notes + ["手渡しは出荷の知らせを送らない（運営者が手で書く）"], "注文"))


TRANS = {
    ("支払い済み", True): ["支払い済み", "製作中", "発送済み", "キャンセル"],
    ("製作中", True): ["製作中", "発送済み", "キャンセル"],
    ("発送済み", True): ["発送済み", "支払い済み", "製作中"],
    ("支払い済み", False): ["支払い済み", "製作中", "受け渡し済み", "キャンセル"],
}


def edit_body(o, *, target=None, err=False):
    m = METHODS[o["method"]]
    opts = TRANS[(o["status"], m["address"])]
    pre = ""
    if m["address"] and o["consent"] and o["ship_mail"] is None:
        pre = '<p class="caution-inline">発送済みにして保存すると、お客さまに出荷の知らせ（運送会社と送り状番号）をメールで送ります。</p>'
    top = error_box("入力内容を確認してください。") if err else ""
    e = "発送済みにするには、運送会社と送り状番号を入れてください。" if err else ""
    carrier = ""
    if m["address"]:
        carrier = field("運送会社", text_input("carrier", o["carrier"], err), err=e, fid="carrier") + field("送り状番号", text_input("tracking", o["tracking"], err), err=e, fid="tracking")
    return f"""{top}{pre}
{radios("状態", "status", opts, target or o["status"], "今の状態から移れる状態だけを出しています。")}
{carrier}
<div class="actions">{btn("変更を保存する")} <a href="#SCR-8--default">注文の詳細へ戻る</a></div>"""


def scr9():
    add = screen("SCR-9", "注文の編集", "admin")
    notes = ["SHOP-INV-32 移れる状態だけ", "SHOP-INV-33 発送済みには運送会社と送り状番号が必須", "SHOP-INV-34 手渡しは受け渡し済み、住所の要る注文は発送済み", "SHOP-INV-41 保存するとメールを送る注意"]
    o = order_by("7K3Q9P2M")
    add("default", "製作中の注文", admin_frame("注文の編集", f"<p>注文: {h(PFX + o['no'])}</p>" + edit_body(o), notes, "注文"))
    add("error", "発送済みで番号が空", admin_frame("注文の編集", f"<p>注文: {h(PFX + o['no'])}</p>" + edit_body(o, target="発送済み", err=True), notes, "注文"))
    o = order_by("RB9MUE3S")
    add("shipped", "発送済みの注文（訂正）", admin_frame("注文の編集", f"<p>注文: {h(PFX + o['no'])}</p>" + edit_body(o), notes + ["TR-8 終わった状態から戻すのは誤りの訂正"], "注文"))
    o = order_by("2DNF6Y5C")
    add("hand", "手渡しの注文", admin_frame("注文の編集", f"<p>注文: {h(PFX + o['no'])}</p>" + edit_body(o), notes, "注文"))


def scr10():
    add = screen("SCR-10", "出荷の知らせの送り直しの確認", "admin")
    o = order_by("RB9MUE3S")
    item_lines = "\n".join(f'{ITEMS[l["item"]]["name"]} × {l["qty"]}' for l in o["lines"])
    mail = f"""宛先: {o["to"]["mail"]}
件名: 【{SHOP}】商品を発送しました（ご注文番号 {PFX + o["no"]}）

{o["to"]["name"]} 様

ご注文の商品を発送しました。

ご注文番号: {PFX + o["no"]}
{item_lines}
運送会社: {o["carrier"]}
送り状番号: {o["tracking"]}

{SHOP}"""
    body = f"""{error_box("送ると取り消せません。宛先と中身を確かめてください。")}
<p>直した送り状番号で、出荷の知らせをもう一度送ります。前に送ったメールは取り消せません。</p>
<h2>送るメール</h2><pre class="mail">{h(mail)}</pre>
{confirm_actions("送り直す", "送らずに戻る", "#SCR-8--default", danger=False)}"""
    add("default", "確認", admin_frame("出荷の知らせの送り直しの確認", body, ["SHOP-INV-40", "SHOP-INV-42 追跡のリンクは書かない", "文面の正本は設計の文面の観点で決める"], "注文"))


# ---- SCR-11〜21 送料 ---------------------------------------------------------

COUNT_LABEL = {"per_class": "区分ごとに1回", "max_class": "いちばん高い区分の1回", "per_item": "1つずつ"}


def missing_rates():
    out = []
    for mk, table_ in D["rates"].items():
        for ck, vals in table_.items():
            for zi, v in enumerate(vals):
                if v is None:
                    out.append(f'{METHODS[mk]["name"]}: {CLASSES[ck]["name"]} × {ZONES[zi]["name"]}')
    return out


def scr11():
    add = screen("SCR-11", "送料の設定（受け取り方の一覧）", "admin")
    rows = []
    for m in D["methods"]:
        ops = f'<a href="#SCR-12--edit">編集<span class="visually-hidden">: {h(m["name"])}</span></a>'
        if m["address"]:
            ops += f' <a href="#SCR-19--default">送料の表<span class="visually-hidden">: {h(m["name"])}</span></a>'
        rows.append([h(m["name"]), "要る" if m["address"] else "要らない", h(COUNT_LABEL[m["count"]] if m["count"] else "—"), yen(m["free"]) + "以上" if m["free"] else "なし", ops])
    links = '<p><a href="#SCR-13--default">送料区分</a> ・ <a href="#SCR-16--has">地域</a></p>'
    t = table("受け取り方", ["名前", "住所", "数え方", "送料無料", "操作"], rows)
    add_btn = f'<div class="actions">{btn("受け取り方を作成する", "primary", "#SCR-12--new")}</div>'
    notes = ["SHOP-INV-13・14 不足は注意書き（error ではない）"]
    lack = caution(["額の無い区分と地域の組み合わせがあります（その組み合わせへは送れません）: " + "、".join(missing_rates())])
    add("default", "額の無い組み合わせがある", admin_frame("送料の管理", lack + add_btn + t + links, notes, "送料"))
    add("ok", "不足なし", admin_frame("送料の管理", add_btn + t + links, notes, "送料"))
    first = caution(["受け取り方がありません。受け取り方を作ると、カートで送料を計算できます。", "どの地域にも入っていない都道府県があります: 47都道府県すべて"])
    add("first", "はじめて開いた", admin_frame("送料の管理", first + add_btn + '<p>受け取り方はまだありません。</p><p><a href="#SCR-13--default">送料区分</a> ・ <a href="#SCR-16--none">地域</a></p>', notes, "送料"))


def method_form(m, new):
    name = "" if new else m["name"]
    addr = "要る（宅配便など。送料は都道府県で決まる）" if (new or m["address"]) else "要らない（手渡し・店頭など。送料は定額）"
    addr_opts = ["要る（宅配便など。送料は都道府県で決まる）", "要らない（手渡し・店頭など。送料は定額）"]
    count = radios("数え方", "count", ["区分ごとに1回", "いちばん高い区分の1回", "1つずつ"], "区分ごとに1回", "同じ区分の商品は「1箱に入る数」ごとに1箱と数えます。") if (new or m["address"]) else ""
    flat = field("定額の送料", text_input("flat", "" if new else str(m["flat"])), "円。0 で無料。", fid="flat") if not (new or m["address"]) else ""
    free = field("送料無料になる商品の合計", text_input("free", "" if new or not m["free"] else str(m["free"])), "円。空なら無料にしません。", fid="free")
    delete = "" if new else f'<p><a class="btn btn-danger" href="#SCR-20--default">削除</a></p>'
    act = "受け取り方を作成する" if new else "変更を保存する"
    return f"""{field("名前", text_input("mname", name), "カートと決済の画面に出ます。", required=True, fid="mname")}
{radios("住所", "addr", addr_opts, addr)}
{count}{flat}{free}
<div class="actions">{btn(act)} <a href="#SCR-11--default">送料の管理へ戻る</a></div>{delete}"""


def scr12():
    add = screen("SCR-12", "受け取り方の作成・編集", "admin")
    notes = ["CL-1 数え方は住所の要るときだけ", "CALC-3 住所の要らないときは定額"]
    add("new", "作成（住所が要る）", admin_frame("受け取り方の作成", method_form(None, True), notes, "送料"))
    add("edit", "編集（住所が要らない）", admin_frame("受け取り方の編集", method_form(METHODS["hand"], False), notes, "送料"))


def scr13():
    add = screen("SCR-13", "送料区分の一覧と追加", "admin")
    rows = [[h(c["name"]) + (' <span class="tag">既定</span>' if c["default"] else ""), f'{c["capacity"]}' if c["capacity"] else "—", f'<a href="#SCR-14--{"default-class" if c["default"] else "default"}">編集<span class="visually-hidden">: {h(c["name"])}</span></a>'] for c in D["classes"]]
    t = table("送料区分", ["名前", "1箱に入る数", "操作"], rows)
    form = f"""<h2>送料区分を追加する</h2>{field("名前", text_input("cname"), required=True, fid="cname")}{field("1箱に入る数", text_input("cap"), "空なら、数量によらず1箱と数えます。", fid="cap")}<div class="actions">{btn("追加する")}</div>"""
    body = t + form + '<p><a href="#SCR-11--default">送料の管理へ戻る</a></p>'
    add("default", "一覧と追加", admin_frame("送料区分", body, ["SHOP-INV-17 既定の区分は消せない。行に「既定」"], "送料"))


def scr14():
    add = screen("SCR-14", "送料区分の編集", "admin")

    def body(c):
        delete = "" if c["default"] else '<p><a class="btn btn-danger" href="#SCR-15--default">削除</a></p>'
        note = '<p class="help">この区分は既定の区分です。消せません。区分を選んでいない項目と、ほかの区分を消したときの項目は、この区分の送料で計算します。</p>' if c["default"] else ""
        return f"""{note}{field("名前", text_input("cname", c["name"]), required=True, fid="cname")}{field("1箱に入る数", text_input("cap", str(c["capacity"] or "")), "空なら、数量によらず1箱と数えます。", fid="cap")}<div class="actions">{btn("変更を保存する")} <a href="#SCR-13--default">送料区分へ戻る</a></div>{delete}"""

    add("default", "区分の編集", admin_frame("送料区分の編集", body(CLASSES["long"]), ["SHOP-INV-17"], "送料"))
    add("default-class", "既定の区分の編集", admin_frame("送料区分の編集", body(CLASSES["small"]), ["SHOP-INV-17 既定の区分に削除の操作を出さない"], "送料"))


def scr15():
    add = screen("SCR-15", "送料区分の削除の確認", "admin")
    n = sum(1 for i in D["items"] if i["class"] == "long")
    body = f"""<p>送料区分「長物」を削除します。元に戻せません。</p>
<ul><li>送料の表から「長物」の行が消えます。</li><li>「長物」を選んでいた{n}件の項目（ロングポンプ（青）、Qティップ）は、既定の区分「小物」の送料で計算するようになります。</li></ul>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-14--default")}"""
    add("default", "確認", admin_frame("送料区分の削除", body, ["SHOP-INV-17 項目が既定の区分になることを書く"], "送料"))


def zone_table():
    rows = [[h(z["name"]), f'{len(z["prefs"])}', f'<a href="#SCR-17--default">編集<span class="visually-hidden">: {h(z["name"])}</span></a>'] for z in ZONES]
    return table("地域", ["名前", "都道府県の数", "操作"], rows)


def scr16():
    add = screen("SCR-16", "地域の一覧", "admin")
    notes = ["SHOP-INV-13 どの地域にも入らない県は不足として出す", "SHOP-INV-18 地域があるときの見本は置き換えの確認を経る"]
    has = f"""{zone_table()}
<div class="actions">{btn("地域を作成する", "primary", "#SCR-17--new")}</div>
<h2>見本で置き換える</h2><p>今の地域と送料の表を消し、見本の地域で作り直します。</p>
<div class="actions">{btn("全国一律に置き換える", "secondary", "#SCR-18--default")} {btn("11地域に置き換える", "secondary", "#SCR-18--default")}</div>
<p><a href="#SCR-11--default">送料の管理へ戻る</a></p>"""
    none = f"""{caution(["どの地域にも入っていない都道府県があります: 47都道府県すべて"])}
<p>地域はまだありません。見本から作るか、自分で作ってください。</p>
<h2>見本から作る</h2>
<ul><li>全国一律: 47都道府県を1つの地域にします。</li><li>11地域: 北海道・東北・関東・信越・北陸・中部・関西・中国・四国・九州・沖縄に分けます。</li></ul>
<div class="actions">{btn("全国一律で作る")} {btn("11地域で作る")}</div>
<div class="actions">{btn("地域を作成する", "secondary", "#SCR-17--new")}</div>
<p><a href="#SCR-11--first">送料の管理へ戻る</a></p>"""
    add("has", "地域がある", admin_frame("地域", has, notes, "送料"))
    add("none", "地域が無い", admin_frame("地域", none, notes, "送料"))


def pref_choices(zone_name, checked, err_pref=None):
    out = ""
    groups = [("北海道・東北", PREFS[0:7]), ("関東", PREFS[7:14]), ("中部", PREFS[14:23]), ("近畿", PREFS[23:30]), ("中国・四国", PREFS[30:39]), ("九州・沖縄", PREFS[39:47])]
    owner = {p: z["name"] for z in ZONES for p in z["prefs"]}
    for g, ps in groups:
        items = ""
        for p in ps:
            other = owner.get(p)
            tag = f'<span class="sub">（{h(other)}）</span>' if other and other != zone_name else ""
            c = " checked" if p in checked else ""
            inv = ' aria-invalid="true"' if p == err_pref else ""
            items += f'<label class="choice inline"><input type="checkbox"{c}{inv}> {h(p)}{tag}</label>'
        out += f'<fieldset class="pref-group"><legend>{h(g)}</legend>{items}</fieldset>'
    return out


def scr17():
    add = screen("SCR-17", "地域の作成・編集", "admin")
    notes = ["SHOP-INV-13 47都道府県はちょうど1つの地域に入る。ほかの地域の県には地域の名前を添える"]
    z = ZONES[1]

    def body(name, checked, err_pref=None, edit=True):
        err = f"{err_pref}は「関東」に入っています。先に「関東」から外してください。" if err_pref else ""
        top = error_box("入力内容を確認してください。") if err else ""
        e = f'<p class="field-error">{h(err)}</p>' if err else ""
        delete = '<p><a class="btn btn-danger" href="#SCR-21--default">削除</a></p>' if edit else ""
        act = "変更を保存する" if edit else "地域を作成する"
        return f"""{top}{field("名前", text_input("zname", name), required=True, fid="zname")}
<fieldset class="field{" has-error" if err else ""}"><legend>都道府県</legend><p class="help">（ ）の中は、その県が今入っている地域です。</p>{e}{pref_choices(name, checked, err_pref)}</fieldset>
<div class="actions">{btn(act)} <a href="#SCR-16--has">地域へ戻る</a></div>{delete}"""

    add("default", "編集", admin_frame("地域の編集", body(z["name"], z["prefs"]), notes, "送料"))
    add("error", "ほかの地域の県を選んだ", admin_frame("地域の編集", body(z["name"], z["prefs"] + ["茨城県"], "茨城県"), notes, "送料"))
    add("new", "作成", admin_frame("地域の作成", body("", [], edit=False), notes, "送料"))


def scr18():
    add = screen("SCR-18", "地域の見本で置き換えの確認", "admin")
    names = "、".join(z["name"] for z in ZONES)
    body = f"""{error_box("置き換えると元に戻せません。")}
<p>今の地域と送料の表を消し、見本「全国一律」で作り直します。</p>
<ul><li>消える地域（11件）: {h(names)}</li><li>消える送料の表: 宅配便（送料区分3件 × 地域11件）。置き換えた後は、送料の表の額をすべて入れ直してください。</li><li>作られる地域: 全国（47都道府県）</li></ul>
{confirm_actions("置き換える", "置き換えずに戻る", "#SCR-16--has")}"""
    add("default", "確認", admin_frame("地域の置き換えの確認", body, ["SHOP-INV-18"], "送料"))


def scr19():
    add = screen("SCR-19", "送料の表の編集", "admin")
    head = "".join(f'<th scope="col">{h(z["name"])}</th>' for z in ZONES)
    body_rows = ""
    for c in D["classes"]:
        cells = ""
        for zi, z in enumerate(ZONES):
            v = D["rates"]["takkyu"][c["key"]][zi]
            cells += f'<td><label class="visually-hidden" for="r-{c["key"]}-{zi}">{h(c["name"])} {h(z["name"])}</label><input id="r-{c["key"]}-{zi}" class="num" type="text" value="{"" if v is None else v}"></td>'
        body_rows += f'<tr><th scope="row">{h(c["name"])}</th>{cells}</tr>'
    t = f'<div class="scroll"><table class="rates"><caption>送料（円）: 行は送料区分、列は地域</caption><thead><tr><th scope="col">送料区分</th>{head}</tr></thead><tbody>{body_rows}</tbody></table></div>'
    body = f"""<p class="help">1箱あたりの送料を円で入れます。空にした組み合わせへは送りません（カートで「お送りできません」と出ます）。0 は無料の意味です。</p>
{t}
<div class="actions">{btn("変更を保存する")} <a href="#SCR-11--default">送料の管理へ戻る</a></div>"""
    add("default", "宅配便", admin_frame("送料の表: 宅配便", body, ["SHOP-INV-14 空は送れない。0円にしない"], "送料"))


def scr20():
    add = screen("SCR-20", "受け取り方の削除の確認", "admin")
    body = f"""<p>受け取り方「手渡し（イベント会場）」を削除します。元に戻せません。</p>
<ul><li>カートで選べなくなります。</li><li>これまでの注文の記録は残り、受け取り方の名前もそのまま出ます。</li></ul>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-12--edit")}"""
    add("default", "確認", admin_frame("受け取り方の削除", body, ["注文は受け取り方の名前の写しを持つ（ENT-4）"], "送料"))


def scr21():
    add = screen("SCR-21", "地域の削除の確認", "admin")
    z = ZONES[1]
    body = f"""<p>地域「{h(z["name"])}」を削除します。元に戻せません。</p>
<ul><li>{h("・".join(z["prefs"]))}（{len(z["prefs"])}県）は、どの地域にも入らなくなり、ほかの地域に入れるまでお送りできません。</li><li>送料の表から「{h(z["name"])}」の列が消えます。</li></ul>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-17--default")}"""
    add("default", "確認", admin_frame("地域の削除", body, ["SHOP-INV-13"], "送料"))


for f in (scr1, scr2, scr3, scr4, scr5, scr6, scr7, scr8, scr9, scr10, scr11, scr12, scr13, scr14, scr15, scr16, scr17, scr18, scr19, scr20, scr21):
    f()

CSS = """
:root{--fg:#1a1a1a;--muted:#555;--line:#888;--bg:#fff;--panel:#f2f2f2;--accent:#1a1a1a;--danger:#8a1c1c;--focus:#0047ab}
*{box-sizing:border-box}
body{margin:0;font-family:system-ui,"Hiragino Sans","Noto Sans JP",sans-serif;color:var(--fg);background:#e4e4e4;line-height:1.6}
a{color:var(--fg)}
:focus-visible{outline:3px solid var(--focus);outline-offset:2px}
.wf{display:none;padding:16px}
.wf:target,#top{display:block}
body:has(.wf:target:not(#top)) #top{display:none}
.index{max-width:1100px;margin:0 auto;background:var(--bg);padding:24px}
.toc{width:100%}.toc th[scope=row]{white-space:nowrap}.toc .states a{margin-right:.8em;white-space:nowrap}
.wf-bar{display:flex;flex-wrap:wrap;gap:12px;align-items:center;background:#333;color:#fff;padding:8px 12px;margin:-16px -16px 16px;font-size:.9rem}
.wf-bar a{color:#fff}.wf-id{font-weight:bold}
.wf-tabs{display:flex;flex-wrap:wrap;gap:6px}
.tab{border:1px dashed #bbb;padding:2px 8px;border-radius:12px;text-decoration:none}
.tab.on{background:#fff;color:#333}
.device{background:var(--bg);margin:0 auto;border:2px solid #555}
.phone{width:375px;container-type:inline-size}
.desktop{max-width:1100px}
.site-header{border-bottom:2px solid var(--line);padding:10px 14px}
.site-header nav a{margin-right:10px;font-size:.9rem}
.site-name{font-weight:bold;display:block}
.site-footer{border-top:1px solid var(--line);padding:10px 14px;font-size:.85rem}
main{padding:14px}
h1{font-size:1.4rem;margin:.2em 0 .6em}h2{font-size:1.1rem;margin:1.4em 0 .5em;border-bottom:1px solid var(--line)}
.admin-header{display:flex;justify-content:space-between;background:var(--panel);border-bottom:2px solid var(--line);padding:10px 14px}
.admin-body{display:flex}
.admin-body nav{width:150px;border-right:1px solid var(--line);padding:10px}
.admin-body nav ul{list-style:none;margin:0;padding:0}
.admin-body nav a{display:block;padding:4px 6px}
.admin-body nav a[aria-current]{background:#ddd;font-weight:bold}
.admin-body main{flex:1;min-width:0}
table{border-collapse:collapse;margin:.6em 0;width:100%}
caption{text-align:left;font-weight:bold;padding:4px 0}
th,td{border:1px solid var(--line);padding:6px 8px;text-align:left;vertical-align:top}
thead th{background:var(--panel)}
.kv th{width:30%;background:var(--panel)}
.scroll{overflow-x:auto}
.rates input.num{width:5.5em}
.field{margin:12px 0;border:0;padding:0}
fieldset.field{border:1px solid #ccc;padding:8px 12px}
.group{border:1px solid var(--line);padding:8px 14px;margin:12px 0}
label{font-weight:bold;display:block}
.choice{font-weight:normal;display:block;margin:4px 0}
.choice.inline{display:inline-block;margin-right:12px}
.pref-group{border:0;padding:0;margin:6px 0}.pref-group legend{font-weight:bold;font-size:.9rem}
input[type=text],select{font:inherit;padding:6px;border:1px solid #333;min-width:8em;max-width:100%}
[aria-invalid=true]{border:2px solid var(--danger);outline:1px solid var(--danger)}
.help{color:var(--muted);font-size:.9rem;margin:2px 0}
.req{font-weight:normal;font-size:.85rem;margin-left:4px}
.field-error{color:var(--danger);font-weight:bold;margin:2px 0}
.has-error{border-left:4px solid var(--danger);padding-left:8px}
.error{border:2px solid var(--danger);padding:6px 10px;margin:8px 0;color:var(--danger);font-weight:bold}
.notice{border:2px solid #2e6b2e;padding:6px 10px}
.caution{border:2px dashed #7a5a00;padding:4px 12px;margin:8px 0}
.caution-inline{border-left:4px solid #7a5a00;padding:4px 8px}
.warn{color:var(--danger);font-weight:bold}
.sub{color:var(--muted);font-size:.85rem;font-weight:normal}
.btn{display:inline-block;font:inherit;padding:8px 14px;border:2px solid var(--accent);background:var(--bg);color:var(--fg);text-decoration:none;cursor:default}
.btn-primary{background:var(--accent);color:#fff}
.btn-danger{border-color:var(--danger);background:var(--danger);color:#fff}
.btn-small{padding:3px 8px;font-size:.85rem}
.actions{display:flex;flex-wrap:wrap;gap:10px;align-items:center;margin:12px 0}
.price{font-size:1.3rem;font-weight:bold;margin:4px 0}.tax{font-size:.85rem;font-weight:normal}
.purchase{border:2px solid var(--line);padding:4px 12px;margin:10px 0}
.img-ph{background:#ddd;text-align:center;padding:40px 0;color:#555;margin:0}
.img-ph.small{padding:20px 0;display:block}
.cards{list-style:none;padding:0;display:grid;grid-template-columns:1fr 1fr;gap:10px}
.card{border:1px solid var(--line);padding:6px}.card-title{display:block;font-weight:bold}
.tag{border:1px solid #333;font-size:.8rem;padding:0 4px;font-weight:normal}
.filter fieldset{border:1px solid #ccc}.filter .choice{display:inline-block;margin-right:12px}
pre.mail{background:var(--panel);border:1px solid var(--line);padding:10px;white-space:pre-wrap;font-family:inherit}
.annot{max-width:1100px;margin:10px auto;background:#fffbe6;border:1px dashed #7a5a00;padding:6px 12px}
.visually-hidden{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
@container (max-width:400px){.cart thead{display:none}.cart tr,.cart th,.cart td{display:block;border:0}.cart tr{border:1px solid var(--line);margin-bottom:8px}}
"""


def scope_ids(body, prefix):
    # 1枚の HTML に状態の節が並ぶので、節の中の id と参照を節ごとに分ける
    return re.sub(r'\b(id|for|aria-labelledby)="([^"#]+)"', lambda m: f'{m.group(1)}="{prefix}-{m.group(2)}"', body)


def render():
    toc = ""
    for s in SCREENS:
        st = " ".join(f'<a href="#{x["id"]}">{h(x["label"])}</a>' for x in s["states"])
        toc += f'<tr><th scope="row"><a href="#{s["states"][0]["id"]}">{h(s["id"])}</a></th><td>{h(s["name"])}</td><td>{"公開" if s["kind"] == "public" else "管理"}</td><td class="states">{st}</td></tr>'
    sections = ""
    for s in SCREENS:
        for x in s["states"]:
            tabs = " ".join(
                f'<a class="tab{" on" if y["id"] == x["id"] else ""}" href="#{y["id"]}"{" aria-current=\"true\"" if y["id"] == x["id"] else ""}>{h(y["label"])}</a>' for y in s["states"]
            )
            sections += f"""<section class="wf" id="{x["id"]}" aria-label="{h(s["id"])} {h(s["name"])} {h(x["label"])}">
<div class="wf-bar"><a href="#top">画面の一覧へ</a><span class="wf-id">{h(s["id"])} {h(s["name"])}</span><span class="wf-tabs" aria-label="状態の切り替え（デモの操作）">{tabs}</span></div>
{scope_ids(x["body"], x["id"])}
</section>"""
    return f"""<!DOCTYPE html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<!-- ワイヤー: 物販の機能。もとにした画面の設計: docs/plans/shop/screens.md（担当の案）。build.py が data.json から書き出す。手で直さない -->
<title>物販の機能のワイヤー</title><style>{CSS}</style></head>
<body>
<section class="wf index" id="top"><h1>物販の機能のワイヤー（画面のたたき台）</h1>
<p>画面の設計（担当の案）を見て確かめるための、使い捨ての画面です。見た目の仕上げではなく、情報の並びと操作の置き場所を見てください。データはすべて作り物です。</p>
<p>ボタンは押しても動きません。画面と状態は、画面の上の帯のリンクで移ります（帯はワイヤーの道具で、実際の画面には出ません）。管理画面の下の「注記」を開くと、関係する業務規則を見られます。</p>
<table class="toc"><caption>画面と状態</caption><thead><tr><th scope="col">画面</th><th scope="col">名前</th><th scope="col">面</th><th scope="col">状態</th></tr></thead><tbody>{toc}</tbody></table>
</section>
{sections}
</body></html>
"""


(HERE / "index.html").write_text(render(), encoding="utf-8")
print("wrote", HERE / "index.html", sum(len(s["states"]) for s in SCREENS), "states")
