#!/usr/bin/env python3
"""物販の機能のワイヤーを1枚の静的な HTML に書き出す。

もとにした画面の設計: docs/plans/shop/screens.md（承認の状態: 担当の案）。
見た目はキットの既存の画面に準じる。CSS はキットの internal/web/static/css/style.css を
書き出すときに読み込んで埋め込み（写しをリポジトリに置かない）、HTML はキットの部品
（internal/web/views/components.html）と管理画面の画面の型（docs/components.md の4節）の形で組む。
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
ROOT = HERE.parents[3]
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
SHOP = D["site"]["name"]
PFX = D["site"]["order_prefix"]
STOCK_LEAD = D["site"]["stock_lead"]
CATEGORY = D["site"]["category"]


def yen(n):
    return f"¥{n:,}"


def zone_index(pref):
    for i, z in enumerate(ZONES):
        if pref in z["prefs"]:
            return i
    return None


def goods_total(lines):
    return sum(ITEMS[l["item"]]["price"] * l["qty"] for l in lines)


def shipping(method_key, pref, lines):
    """CALC-2・CALC-3（数え方は区分ごとに1回）。送れないときは None と送れない区分を返す。"""
    m = METHODS[method_key]
    if m["free"] is not None and goods_total(lines) >= m["free"]:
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
        total += rate * (math.ceil(qty / cap) if cap else 1)
    return (None if ng else total), ng


# ---- キットの部品の形（internal/web/views/components.html に合わせる） ------------

_SEQ = [0]


def uniq(name):
    # 状態ごとの節が1枚の HTML に並ぶので、ラジオの組の名前を節ごとに分ける
    _SEQ[0] += 1
    return f"{name}-{_SEQ[0]}"


def described(fid, hint, err):
    if not (hint or err):
        return ""
    ids = " ".join(x for x in (f"{fid}-hint" if hint else "", f"{fid}-error" if err else "") if x)
    return f' aria-describedby="{ids}"' + (' aria-invalid="true"' if err else "")


def field(fid, label, value="", *, hint="", err="", required=False, optional=False, options=None, label_hidden=False):
    mark = '<span class="field-mark">（必須）</span>' if required else '<span class="field-mark">（任意）</span>' if optional else ""
    lc = ' class="visually-hidden"' if label_hidden else ""
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    d = described(fid, hint, err)
    if options is not None:
        opts = "".join(f'<option{" selected" if o == value else ""}>{h(o)}</option>' for o in options)
        ctl = f'<select id="{fid}" name="{fid}"{d}>{opts}</select>'
    else:
        ctl = f'<input type="text" id="{fid}" name="{fid}" value="{h(value)}"{d}>'
    return f'<div class="form-group"><label for="{fid}"{lc}>{h(label)}{mark}</label>{hp}{ep}{ctl}</div>'


def checkbox(fid, label, *, checked=False, hint="", err=""):
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    c = " checked" if checked else ""
    return f'<div class="form-group">{hp}{ep}<label class="choice"><input type="checkbox" id="{fid}" name="{fid}" value="1"{c}{described(fid, hint, err)}> {h(label)}</label></div>'


def choices(fid, legend, options, checked=(), *, multiple=False, inline=False, hint="", err="", required=False, raw_labels=False):
    name = uniq(fid)
    t = "checkbox" if multiple else "radio"
    mark = '<span class="field-mark">（必須）</span>' if required else ""
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    d = ""
    if hint or err:
        d = ' aria-describedby="' + " ".join(x for x in (f"{fid}-hint" if hint else "", f"{fid}-error" if err else "") if x) + '"'
    opts = "".join(
        f'<label class="choice"><input type="{t}" name="{name}" value="{i}"{" checked" if o in checked else ""}> {o if raw_labels else h(o)}</label>'
        for i, o in enumerate(options)
    )
    cls = "form-group choices" + (" choices-inline" if inline else "")
    return f'<fieldset class="{cls}"{d}><legend>{h(legend)}{mark}</legend>{hp}{ep}<div class="choices-options">{opts}</div></fieldset>'


def notice(text):
    return f'<p class="alert alert-info" role="status">{h(text)}</p>' if text else ""


def error(text):
    return f'<p class="alert alert-warning" role="alert">{h(text)}</p>' if text else ""


def caution(title, lines):
    # 設定の不足の注意書き。エラーではないので role を付けない（画面の設計の SCR-11 の「不足の節」）
    lis = "".join(f"<li>{h(l)}</li>" for l in lines)
    return f'<div class="alert alert-warning"><p>{h(title)}</p><ul class="richtext-list">{lis}</ul></div>'


def a_btn(text, href, kind="secondary"):
    return f'<a href="{href}" class="btn btn-{kind}">{h(text)}</a>'


def submit(text, kind="primary"):
    return f'<button type="submit" class="btn btn-{kind}">{h(text)}</button>'


def post_button(label, *, primary=False, row_name=""):
    rn = f'<span class="visually-hidden">（{h(row_name)}）</span>' if row_name else ""
    return f'<form method="post" action="#" class="inline-form"><button type="submit" class="btn {"btn-primary" if primary else "btn-secondary"}">{h(label)}{rn}</button></form>'


def action_bar(*parts):
    return f'<div class="action-bar">{"".join(parts)}</div>'


def confirm_actions(submit_text, back_text, back_href, primary=False):
    return action_bar(f'<form method="post" action="#" class="inline-form">{submit(submit_text, "primary" if primary else "danger")}</form>', a_btn(back_text, back_href))


def table(caption, head, rows, admin=True):
    cc = ' class="admin-caption"' if admin else ""
    th = "".join(f'<th scope="col">{h(c)}</th>' for c in head)
    body = "".join("<tr>" + "".join(f"<td>{c}</td>" for c in r) + "</tr>" for r in rows)
    return f'<div class="table-container"><table><caption{cc}>{h(caption)}</caption><thead><tr>{th}</tr></thead><tbody>{body}</tbody></table></div>'


def kv(caption, rows, admin=True):
    cc = ' class="admin-caption"' if admin else ""
    body = "".join(f'<tr><th scope="row">{h(k)}</th><td>{v}</td></tr>' for k, v in rows)
    return f'<div class="table-container"><table><caption{cc}>{h(caption)}</caption><tbody>{body}</tbody></table></div>'


def list_header(title, note="", actions=""):
    return f"<h1>{h(title)}</h1>{notice(note)}{actions}"


def cover(alt, w=640, hgt=400):
    # 代表画像の代わりの灰色の画像（外部の読み込みをしない）
    svg = f"<svg xmlns='http://www.w3.org/2000/svg' width='{w}' height='{hgt}'><rect width='100%' height='100%' fill='#d9dce0'/><text x='50%' y='50%' font-size='28' text-anchor='middle' fill='#4a5568' font-family='sans-serif'>photo</text></svg>"
    src = "data:image/svg+xml," + svg.replace("<", "%3C").replace(">", "%3E").replace("#", "%23")
    return f'<p class="media-image"><img class="content-image" src="{src}" alt="{h(alt)}" width="{w}" height="{hgt}"></p>'


# ---- 枠（public-shell・admin-shell に合わせる） ----------------------------------

SCREENS = []

PUBLIC_NAV = [("ホーム", "#top"), ("カタログ", "#SCR-2--default"), ("カート", "#SCR-3--default"), ("お問い合わせ", "#top")]


def public_shell(body, notes, current=""):
    links = "".join(f'<a href="{href}"{" aria-current=\"page\"" if label == current else ""}>{h(label)}</a>' for label, href in PUBLIC_NAV)
    comments = "".join(f"\n<!-- 注記: {h(n)} -->" for n in notes)  # 公開面は注記の欄を出さない
    return f"""<div class="wf-viewport wf-phone"><div class="wf-page">
<a href="#main-content" class="skip-link">本文へ移動</a>
<header><div class="site-header-inner public-header"><div><div class="site-title"><a href="#top" class="brand-link">{h(SHOP)}</a></div></div>
<nav class="public-nav" aria-label="メインナビゲーション"><details class="public-menu"><summary><span class="menu-closed"><svg class="menu-icon" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M3 6h18M3 12h18M3 18h18"/></svg>メニュー</span><span class="menu-open"><svg class="menu-icon" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="m5 5 14 14M19 5 5 19"/></svg>閉じる</span></summary>
<div class="public-menu-links">{links}<div class="public-menu-policy"><a href="#SCR-5--default">プライバシーポリシー</a></div></div></details></nav></div></header>
<main id="main-content" tabindex="-1">{comments}
{body}
</main>
<footer><div class="footer-inner"><p>&copy; 2026 {h(SHOP)}</p><p><a href="#SCR-5--default">プライバシーポリシー（保存データについて）</a></p><p><a href="#top">特定商取引法に基づく表記</a></p></div></footer>
</div></div>"""


ADMIN_NAV = [("お知らせの管理", "#top"), ("カタログの管理", "#SCR-6--default"), ("注文の管理", "#SCR-7--default"), ("送料の管理", "#SCR-11--default"), ("お問い合わせの管理", "#top"), ("パスキーの管理", "#top"), ("保存する情報", "#top"), ("アカウントの管理", "#top")]


def admin_shell(body, notes, current):
    nav = "".join(f'<a href="{href}"{" aria-current=\"true\"" if label == current else ""}>{h(label)}</a>' for label, href in ADMIN_NAV)
    note_html = ""
    if notes:
        lis = "".join(f"<li>{h(n)}</li>" for n in notes)
        note_html = f'<details class="wf-annot"><summary>注記（業務規則と画面の設計の箇所）</summary><ul class="richtext-list">{lis}</ul></details>'
    return f"""<div class="wf-viewport wf-desktop"><div class="wf-page admin-area">
<a href="#main-content" class="skip-link">本文へ移動</a>
<header><div class="site-header-inner"><div><div class="site-title"><a href="#top" class="brand-link">{h(SHOP)}</a></div><div class="site-subtitle">管理画面</div></div>
<nav aria-label="管理画面のナビゲーション">{nav}<a href="#top">サイトを表示</a>{post_button("ログアウト")}</nav></div></header>
<main id="main-content" class="admin-main" tabindex="-1">
{body}
</main>
<footer><div class="footer-inner"><p>&copy; 2026 {h(SHOP)}</p></div></footer>
</div></div>
{note_html}"""


def screen(sid, name, kind):
    entry = {"id": sid, "name": name, "kind": kind, "states": []}
    SCREENS.append(entry)

    def add(state, label, html):
        entry["states"].append({"id": f"{sid}--{state}", "label": label, "body": html})

    return add


# ---- SCR-1 カタログの項目の詳細（show.html の差分） ---------------------------------

def item_page(item, qty_err=""):
    it = ITEMS[item]
    purchase = ""
    if it["price"]:
        lead = f"受注生産: {it['lead']}" if it["mto"] else STOCK_LEAD
        purchase = f"""<section aria-labelledby="buy-heading"><h2 id="buy-heading">購入</h2>
<p><strong>{yen(it["price"])}</strong>（税込）</p>
<p>{h(lead)}</p>
<p>送料は、カートで受け取り方とお届け先の都道府県を選ぶと計算します。<a href="#SCR-3--default">カートを見る</a></p>
<form method="post" action="#" class="card">{field("cart-qty", "数量", "1", options=["1", "2", "3"], err=qty_err)}{submit("カートに入れる")}</form>
</section>"""
    return f"""<article><h1>{h(it["name"])}</h1>
{cover(it["name"])}
<p>カテゴリ: <a href="#SCR-2--default">{h(CATEGORY)}</a></p>
{purchase}
<div class="text-body"><p>（今のカタログの本文がここに続く）</p></div>
<p>更新: <time datetime="2026-12-01T10:00">2026年12月1日 10:00</time></p>
</article><p><a href="#SCR-2--default">カタログの一覧へ戻る</a></p>"""


def scr1():
    add = screen("SCR-1", "カタログの項目の詳細（差分）", "public")
    notes = ["SCR-1: 今の show.html の本文の前に「購入」の節を足すだけ", "SHOP-INV-2 価格を税込で表示", "SHOP-INV-8 Cookie はカートに入れたときに初めて発行", "SHOP-INV-54 在庫品は設定の発送の目安"]
    add("default", "在庫品", public_shell(item_page("shield"), notes, "カタログ"))
    add("mto", "受注生産", public_shell(item_page("pole"), notes + ["SHOP-INV-5 受注生産は項目ごとの目安"], "カタログ"))
    add("limit", "数量の上限を超えた", public_shell(item_page("pole", "この商品は1回のご注文で3つまでです。カートの数量を確かめてください。"), notes + ["SHOP-INV-6 1品3つまで"], "カタログ"))
    add("noprice", "価格が空（売らない）", public_shell(item_page("chain"), ["SHOP-INV-3 価格が空なら「購入」の節を出さない。理由も出さない"], "カタログ"))


# ---- SCR-2 公開一覧（list.html の差分） -------------------------------------------

def scr2():
    add = screen("SCR-2", "カタログの公開一覧（差分）", "public")
    cards = ""
    for it in D["items"]:
        target = "noprice" if not it["price"] else "mto" if it["mto"] else "default"
        price = f'<p>{yen(it["price"])}（税込）</p>' if it["price"] else ""
        cards += f'<li class="card card-link">{cover(it["name"], 320, 200)}<h3 class="card-title"><a href="#SCR-1--{target}">{h(it["name"])}</a></h3><p class="text-meta">{h(CATEGORY)}</p>{price}</li>'
    body = f"""<h1>カタログ</h1>
<form method="get" action="#" class="card"><p class="form-lead">公開中の項目を絞り込みます。検索条件はURLとブラウザ履歴に残るので、秘密の情報は入力しないでください。</p>
{field("catalog-q", "キーワード")}{field("catalog-category", "カテゴリ", "すべて", options=["すべて", CATEGORY])}
{action_bar(submit("絞り込む"), '<a href="#SCR-2--default">条件をリセットする</a>')}</form>
<section aria-labelledby="catalog-results-heading"><h2 id="catalog-results-heading" tabindex="-1">検索結果</h2>
<p>このページに{len(D["items"])}件（1ページ目）</p>
<ul class="card-list" role="list">{cards}</ul></section>"""
    add("default", "一覧", public_shell(body, ["SCR-2: カードに価格を足すだけ（絞り込みと htmx は今のまま）", "SHOP-INV-3 価格が空の項目は価格を出さない"], "カタログ"))


# ---- SCR-3 カート -----------------------------------------------------------------

def cart_page(lines, method_key, pref, *, price_changed=False, consent_err=False, top_error="", unavailable=None):
    fee, ng = shipping(method_key, pref, lines) if method_key else (None, [])
    rows = []
    for i, l in enumerate(lines):
        it = ITEMS[l["item"]]
        name = f'<a href="#SCR-1--{"mto" if it["mto"] else "default"}">{h(it["name"])}</a>'
        if it["mto"]:
            name += f'<br><span class="text-meta">受注生産: {h(it["lead"])}</span>'
        if price_changed and it.get("prev_price"):
            name += f'<br><strong>価格が変わりました（前: {yen(it["prev_price"])}）</strong>'
        if l["item"] == unavailable:
            name += '<p class="field-error">この商品は、今はお買い求めいただけません。カートから外してください。</p>'
        if it["class"] in ng:
            name += '<p class="field-error">この受け取り方では、選んだ都道府県へお送りできません。</p>'
        name += f'<br>単価 {yen(it["price"])}'
        # 数量のフォームの中なので、フォームを入れ子にせず formaction の送信ボタンにする
        name += f'<br><button type="submit" class="btn btn-secondary" formaction="#" name="remove" value="{i}">カートから外す<span class="visually-hidden">（{h(it["name"])}）</span></button>'
        qty = field(f"qty-{i}", f'{it["name"]}の数量', str(l["qty"]), options=["1", "2", "3"], label_hidden=True)
        rows.append([name, qty, yen(it["price"] * l["qty"])])
    goods = goods_total(lines)
    any_mto = any(ITEMS[l["item"]]["mto"] for l in lines)

    m_opts, checked = [], []
    for m in D["methods"]:
        if m["address"]:
            desc = f'送料 {yen(fee)}' if method_key == m["key"] and fee is not None else "送料はお届け先の都道府県で決まります"
            o = f'{m["name"]}（{desc}。{yen(m["free"])}以上で無料）'
        else:
            o = f'{m["name"]}（送料 {yen(m["flat"])}。住所の入力はありません）'
        m_opts.append(o)
        if method_key == m["key"]:
            checked.append(o)
    pref_field = ""
    if method_key is None or METHODS[method_key]["address"]:
        pref_field = field("cart-pref", "お届け先の都道府県", pref or "選んでください", options=["選んでください"] + PREFS, hint="お名前とご住所は、次の決済の画面で入力します。")

    if fee is None and ng:
        fee_txt, total_txt = "お送りできません", "—"
    elif fee is None:
        fee_txt, total_txt = "受け取り方を選ぶと計算します", "—"
    else:
        fee_txt, total_txt = yen(fee), yen(goods + fee)
    totals = kv("お支払いの合計", [("商品の合計", yen(goods)), ("送料", h(fee_txt)), ("合計（税込）", f"<strong>{h(total_txt)}</strong>")], admin=False)
    lead = f"在庫品は「{STOCK_LEAD}」、受注生産の商品は商品ごとの目安のとおりです。" if any_mto else STOCK_LEAD
    consent = ""
    if any_mto:
        consent = checkbox(
            "cart-consent", "注文に関するメールを受け取ることに同意する（必須）",
            hint="受注生産の商品は、ご注文をお受けしたことをメールでお知らせします（承諾等の通知）。発送のときは、運送会社と送り状番号もお知らせします。メールアドレスは決済の画面で入力したものを使い、ほかの目的には使いません。",
            err="承諾等の通知をメールでお送りするため、同意が必要です。" if consent_err else "",
        )
    return f"""<h1>カート</h1>
{error(top_error)}
<form method="post" action="#">
{table("カートの中身", ["商品", "数量", "小計"], rows, admin=False)}
{action_bar(submit("数量を更新する", "secondary"))}
</form>
<form method="post" action="#" class="card">
<h2>受け取り方と送料</h2>
{choices("cart-method", "受け取り方", m_opts, checked)}
{pref_field}
{action_bar(submit("送料を計算する", "secondary"))}
{totals}
<h2>ご注文の条件</h2>
<ul class="richtext-list">
<li>商品・数量・価格・送料は上の表のとおりです（価格は税込）。</li>
<li>お支払い: クレジットカード。次の決済の画面でお支払いいただいた時に代金をいただきます。</li>
<li>お届け: {h(lead)}</li>
<li>お申込みの撤回・返品: 条件は<a href="#top">特定商取引法に基づく表記</a>をご覧ください。</li>
</ul>
{consent}
{submit("決済へ進む")}
<p class="field-hint">決済へ進むと、決済サービス（Stripe）の画面に移ります。<a href="#SCR-5--default">プライバシーポリシー</a></p>
</form>"""


def scr3():
    add = screen("SCR-3", "カート", "public")
    c = D["cart"]
    notes = ["SHOP-INV-10 単価は今の価格", "SHOP-INV-23 注文の条件をカートに出す", "SHOP-INV-38 受注生産があると同意が必須", "SHOP-INV-51 JS なし。送信で計算し直す", "SHOP-INV-54 在庫品の発送の目安は設定の文"]
    add("default", "送料を計算した", public_shell(cart_page(c["lines"], c["method"], c["pref"]), notes, "カート"))
    add("first", "受け取り方を選ぶ前", public_shell(cart_page(c["lines"], None, None), notes, "カート"))
    add("hand", "手渡しを選んだ", public_shell(cart_page(c["lines"], "hand", None), notes + ["CALC-3 住所の要らない受け取り方は定額。都道府県の欄を出さない"], "カート"))
    add("price", "価格が変わった", public_shell(cart_page(c["lines"], c["method"], c["pref"], price_changed=True), notes + ["SHOP-INV-10 価格の変わった行に前の価格"], "カート"))
    ng = "お送りできない商品があります。ロングポンプ（青）は、この受け取り方では沖縄県へお送りできません。受け取り方を変えるか、カートから外してください。"
    add("cannot", "送れない・同意なしで押した", public_shell(cart_page(c["lines"], c["method"], "沖縄県", consent_err=True, top_error=ng), notes + ["SHOP-INV-11 決済へ進めない。ボタンは隠さない", "SHOP-INV-14 額の無い組み合わせは送れない"], "カート"))
    lu = [{"item": "pole", "qty": 1}, {"item": "jugg", "qty": 1}]
    add("unavailable", "買えなくなった商品がある", public_shell(cart_page(lu, c["method"], c["pref"], unavailable="jugg", top_error="お買い求めいただけない商品があります。ジャグ（ボール）をカートから外してから、決済へ進んでください。"), notes + ["SHOP-INV-11 非公開か価格が空になった商品があると決済へ進めない（AC-11）"], "カート"))
    add("stripe-fail", "決済の画面を作れなかった", public_shell(cart_page(c["lines"], c["method"], c["pref"], top_error="決済の画面を開けませんでした。カートの中身はそのままで、請求は起きていません。少し時間をおいて、もう一度「決済へ進む」を押してください。"), notes + ["SHOP-INV-22 AC-29"], "カート"))
    add("empty", "空", public_shell('<h1>カート</h1><p>カートに商品はありません。</p><p><a href="#SCR-2--default">カタログへ戻る</a></p>', ["受け取り方と決済の節は出さない"], "カート"))


# ---- SCR-4 完了・SCR-5 プライバシーポリシー -----------------------------------------

def scr4():
    add = screen("SCR-4", "ご注文の完了の案内", "public")
    o = D["orders"][0]
    body = f"""<h1>ご注文ありがとうございます。</h1>
<p>お支払いの手続きが済みました。お支払いの確認が済みしだい、ご注文をお受けします。</p>
<div class="card"><p>ご注文番号: <strong>{h(PFX + o["no"])}</strong></p></div>
<p>注文に関するメールに同意された方には、ご注文をお受けしたこと（受注生産の商品）と、発送のお知らせをメールでお送りします。</p>
<p>ご不明な点は<a href="#top">お問い合わせ</a>からご連絡ください。その際はご注文番号をお書き添えください。</p>
<p><a href="#SCR-2--default">カタログへ戻る</a></p>"""
    add("default", "支払いの後", public_shell(body, ["SHOP-INV-24 この画面を開いても注文の状態は変わらない", "SHOP-INV-53 注文番号"]))


def scr5():
    add = screen("SCR-5", "プライバシーポリシー（差分）", "public")
    body = """<h1>プライバシーポリシー</h1>
<p>（今のプライバシーポリシーの本文。下の節は物販を有効にしたときだけ足す）</p>
<h2>商品のご購入について</h2>
<ul class="richtext-list">
<li>カート: カートの中身をこのブラウザに結びつけるため、Cookie を使います。最後のご利用から30日で消えます。</li>
<li>注文の記録: 商品・数量・金額・状態・お届け先の都道府県・送り状番号・注文に関するメールへの同意の有無と日時を保存します。終わった注文は、運営者の決めた日数の後に消します（自動で消さない設定もあります）。お名前・ご住所・電話番号・メールアドレスは、このサイトには保存しません。</li>
<li>決済サービス（Stripe）: お支払いとお届け先の情報は、Stripe の画面で入力され、Stripe が保存します。</li>
<li>メールの送信サービス: 注文に関するメールを送るとき、メールアドレスとメールの中身を送信サービスに渡します。</li>
</ul>"""
    add("default", "物販を有効にしたとき", public_shell(body, ["SHOP-INV-50"]))


# ---- SCR-6 カタログの項目の編集（admin_form.html の差分） -------------------------------

def scr6():
    add = screen("SCR-6", "カタログの項目の作成・編集（差分）", "admin")

    def body(price, lead, perr="", lerr=""):
        top = error("入力内容を確認してください。") if (perr or lerr) else ""
        cls = [c["name"] + ("（既定）" if c["default"] else "") for c in D["classes"]]
        return f"""<h1>項目の編集</h1>{top}
<p>状態: 公開中（<a href="#SCR-1--mto">公開ページを見る</a>）</p>
<form method="post" action="#" class="card">
{field("item-title", "タイトル", ITEMS["pole"]["name"], required=True, hint="1〜200文字、改行なし。")}
<p class="field-hint">（今の欄: 本文・公開日時・カテゴリ・タグ・代表画像）</p>
<fieldset class="form-group"><legend>販売</legend>
{field("item-price", "価格", price, optional=True, hint="税込の円。空にすると販売しません。", err=perr)}
{field("item-shipping-class", "送料区分", "長物", options=cls)}
{checkbox("item-made-to-order", "受注生産", checked=True, hint="ご注文の後に作る商品。ご注文をお受けしたことをメールでお知らせします。")}
{field("item-lead", "発送までの目安", lead, hint="受注生産の商品は必須。期間か期限で書きます。例: 入金から3週間以内に発送", err=lerr)}
</fieldset>
{submit("変更を保存する")}
</form>
<h2>公開と削除</h2>
<p>公開・非公開の切り替えは、保存済みの内容に対して行います。編集中の内容は、先に保存してください。</p>
{action_bar(post_button("非公開（下書き）に戻す"), a_btn("削除する", "#top", "danger"))}
<p><a href="#top">カタログの一覧へ戻る</a></p>"""

    notes = ["SCR-6: 今の admin_form.html に「販売」の欄の組を足すだけ", "SHOP-INV-1 価格は1〜9,999,999", "SHOP-INV-5 受注生産は目安が必須"]
    add("default", "入力", admin_shell(body("12800", "入金から3週間以内に発送"), notes, "カタログの管理"))
    add("error", "入力の誤り", admin_shell(body("12,800円", "", "価格は1から9,999,999までの数字で入れてください。", "受注生産の商品は、発送までの目安を入れてください。"), notes, "カタログの管理"))


# ---- SCR-7〜SCR-10 注文 -------------------------------------------------------------

def order_by(no):
    return next(o for o in D["orders"] if o["no"] == no)


def totals(o):
    g = goods_total(o["lines"])
    f, _ = shipping(o["method"], o["pref"], o["lines"])
    return g, f, g + f


def scr7():
    add = screen("SCR-7", "注文の一覧", "admin")
    shown = [o for o in D["orders"] if o["status"] in ("支払い済み", "製作中") or o["check"]]
    target = {"7K3Q9P2M": "fail", "H4W8XRTA": "check", "2DNF6Y5C": "hand"}
    rows = [[h(PFX + o["no"]), h(o["paid"]), h(o["status"]), "要確認" if o["check"] else "", h(METHODS[o["method"]]["name"]), h(o["pref"] or "—"), yen(totals(o)[2]),
             f'<a href="#SCR-8--{target.get(o["no"], "default")}">詳細<span class="visually-hidden">（{h(PFX + o["no"])}）</span></a>'] for o in shown]
    st = ["決済待ち", "支払い済み", "製作中", "発送済み", "受け渡し済み", "キャンセル", "要確認"]
    filt = f'<form method="get" action="#" class="card">{choices("order-status", "状態で絞り込む", st, {"支払い済み", "製作中", "要確認"}, multiple=True, inline=True)}{submit("絞り込む", "secondary")}</form>'
    notes = ["SHOP-INV-31 開ける役割（既定はシステム管理者だけ）", "SHOP-INV-28 要確認は色でなく文字で", "届け先は一覧に出さない（読みに行かない）"]
    t = table("注文の一覧（支払いの新しい順）", ["注文番号", "支払いの日時", "状態", "要確認", "受け取り方", "都道府県", "合計", "操作"], rows)
    add("default", "一覧", admin_shell(list_header("注文の管理") + filt + t, notes, "注文の管理"))
    add("empty", "空", admin_shell(list_header("注文の管理") + filt + "<p>条件に合う注文はありません。</p>", notes, "注文の管理"))


def mail_state(v, applies):
    if not applies:
        return "送りません（対象外）"
    if v is None:
        return "まだ送っていません"
    if v == "失敗":
        return '<strong>送信に失敗しました。お客さまへは、ご自分のメールでお知らせください。</strong>'
    return h(v)


def detail_page(o, *, to_fail=False, flash=""):
    g, f, t = totals(o)
    m = METHODS[o["method"]]
    mto = any(ITEMS[l["item"]]["mto"] for l in o["lines"])
    chk = "なし"
    if o["check"]:
        chk = f'<strong>要確認</strong>: 選んだ都道府県（{h(o["pref"])}）と、お届け先の都道府県（{h(o["addr_pref"])}）が違います'
    if o["status"] == "発送済み":
        ship = mail_state(o["ship_mail"], m["address"] and o["consent"])
    else:
        ship = "まだ送っていません（発送済みにしたときに送ります）" if (m["address"] and o["consent"]) else "送りません（対象外）"
    state = kv("注文の状態", [
        ("状態", h(o["status"])), ("要確認", chk), ("受け取り方", h(m["name"])), ("都道府県", h(o["pref"] or "—")),
        ("運送会社", h(o["carrier"] or "—")), ("送り状番号", h(o["tracking"] or "—")),
        ("注文に関するメール", f'同意あり（{h(o["consent"])}）' if o["consent"] else "同意なし"),
        ("承諾等の通知", mail_state(o["accept_mail"], mto and o["consent"])), ("出荷の知らせ", ship),
        ("作った日時", h(o["created"])), ("支払いの日時", h(o["paid"])), ("最後に更新した日時", h(o["updated"])),
    ])
    lines = table("明細（注文の時の価格）", ["商品", "単価", "数量", "小計"], [[h(ITEMS[l["item"]]["name"]), yen(ITEMS[l["item"]]["price"]), str(l["qty"]), yen(ITEMS[l["item"]]["price"] * l["qty"])] for l in o["lines"]])
    sums = kv("合計", [("商品の合計", yen(g)), ("送料", yen(f)), ("合計", f"<strong>{yen(t)}</strong>")])
    if to_fail:
        to = error("お届け先を Stripe から読めませんでした。時間をおいて、この画面を開き直してください。")
    else:
        x = o["to"]
        to = kv("お届け先（開いたときに Stripe から読んだ値）", [("お名前", h(x["name"])), ("住所", h(x["addr"])), ("電話番号", h(x["tel"])), ("メールアドレス", h(x["mail"]))])
    edit_state = "shipped" if o["status"] == "発送済み" else "hand" if not m["address"] else "default"
    ops = f'<h2>状態と送り状番号</h2>{action_bar(a_btn("状態と送り状番号を編集する", "#SCR-9--" + edit_state))}'
    if o["check"]:
        ops += f'<h2>要確認</h2><p>お届け先を確かめたら、要確認を外してください。</p>{post_button("要確認を外す")}'
    if o["status"] == "発送済み" and o["consent"] and m["address"]:
        ops += f'<h2>出荷の知らせ</h2><p>送り状番号を直したときは、出荷の知らせをもう一度送れます。</p>{action_bar(a_btn("出荷の知らせを送り直す", "#SCR-10--default"))}'
    return f"""<h1>注文: {h(PFX + o["no"])}</h1>{notice(flash)}
{state}
<h2>明細</h2>{lines}{sums}
<h2>お届け先</h2>{to}
{ops}
<p><a href="#SCR-7--default">注文の一覧へ戻る</a></p>"""


def scr8():
    add = screen("SCR-8", "注文の詳細", "admin")
    notes = ["画面の型: 詳細（状態の表 → 操作ごとの h2）", "SHOP-INV-29 届け先は開いたときに Stripe から読み、保存しない", "SHOP-INV-30 明細は注文の時の写し"]
    add("default", "発送済み（送り直しできる）", admin_shell(detail_page(order_by("RB9MUE3S"), flash="変更を保存しました。出荷の知らせを送りました。"), notes + ["SHOP-INV-40 送り直しは確認の画面を経る"], "注文の管理"))
    add("check", "要確認", admin_shell(detail_page(order_by("H4W8XRTA")), notes + ["SHOP-INV-28 都道府県の食い違い", "受注生産を含まないので承諾等の通知は対象外"], "注文の管理"))
    add("fail", "届け先を読めない・送信の失敗", admin_shell(detail_page(order_by("7K3Q9P2M"), to_fail=True), notes + ["SHOP-INV-35 Stripe に届かなくてもほかの節は出す", "SHOP-INV-44 5回まで送り直して失敗"], "注文の管理"))
    add("hand", "手渡しの注文", admin_shell(detail_page(order_by("2DNF6Y5C")), notes + ["手渡しは出荷の知らせを送らない（運営者が手で書く）"], "注文の管理"))


TRANS = {
    ("支払い済み", True): ["支払い済み", "製作中", "発送済み", "キャンセル"],
    ("製作中", True): ["製作中", "発送済み", "キャンセル"],
    ("発送済み", True): ["発送済み", "支払い済み", "製作中"],
    ("支払い済み", False): ["支払い済み", "製作中", "受け渡し済み", "キャンセル"],
}


def edit_page(o, *, target=None, err=False):
    m = METHODS[o["method"]]
    pre = notice_box = ""
    if m["address"] and o["consent"] and o["ship_mail"] is None:
        notice_box = '<p class="alert alert-info">発送済みにして保存すると、お客さまに出荷の知らせ（運送会社と送り状番号）をメールで送ります。</p>'
    e = "発送済みにするには、運送会社と送り状番号を入れてください。" if err else ""
    carrier = ""
    if m["address"]:
        carrier = field("order-carrier", "運送会社", o["carrier"], err=e) + field("order-tracking", "送り状番号", o["tracking"], err=e)
    return f"""<h1>注文の編集</h1>{error("入力内容を確認してください。") if err else ""}
<p>注文: {h(PFX + o["no"])}</p>{notice_box}
<form method="post" action="#" class="card">
{choices("order-status", "状態", TRANS[(o["status"], m["address"])], {target or o["status"]}, hint="今の状態から移れる状態だけを出しています。")}
{carrier}
{submit("変更を保存する")}
</form>
<p><a href="#SCR-8--default">注文の詳細へ戻る</a></p>"""


def scr9():
    add = screen("SCR-9", "注文の編集", "admin")
    notes = ["SHOP-INV-32 移れる状態だけ", "SHOP-INV-33 発送済みには運送会社と送り状番号が必須", "SHOP-INV-34 手渡しは受け渡し済み、住所の要る注文は発送済み", "SHOP-INV-41 保存するとメールを送る注意"]
    add("default", "製作中の注文", admin_shell(edit_page(order_by("7K3Q9P2M")), notes, "注文の管理"))
    add("error", "発送済みで番号が空", admin_shell(edit_page(order_by("7K3Q9P2M"), target="発送済み", err=True), notes, "注文の管理"))
    add("shipped", "発送済みの注文（訂正）", admin_shell(edit_page(order_by("RB9MUE3S")), notes + ["TR-8 終わった状態から戻すのは誤りの訂正"], "注文の管理"))
    add("hand", "手渡しの注文", admin_shell(edit_page(order_by("2DNF6Y5C")), notes, "注文の管理"))


def scr10():
    add = screen("SCR-10", "出荷の知らせの送り直しの確認", "admin")
    o = order_by("RB9MUE3S")
    items = "".join(f'<br>{h(ITEMS[l["item"]]["name"])} × {l["qty"]}' for l in o["lines"])
    mail = f"""<div class="card"><div class="text-body">
<p>宛先: {h(o["to"]["mail"])}<br>件名: 【{h(SHOP)}】商品を発送しました（ご注文番号 {h(PFX + o["no"])}）</p>
<p>{h(o["to"]["name"])} 様</p>
<p>ご注文の商品を発送しました。</p>
<p>ご注文番号: {h(PFX + o["no"])}{items}<br>運送会社: {h(o["carrier"])}<br>送り状番号: {h(o["tracking"])}</p>
<p>{h(SHOP)}</p></div></div>"""
    body = f"""<h1>出荷の知らせの送り直しの確認</h1>
{error("送ると取り消せません。宛先と中身を確かめてください。")}
<p>注文 {h(PFX + o["no"])} の出荷の知らせを、今の運送会社と送り状番号でもう一度送ります。前に送ったメールは取り消せません。</p>
<h2>送るメール</h2>{mail}
{confirm_actions("送り直す", "送らずに戻る", "#SCR-8--default", primary=True)}"""
    add("default", "確認", admin_shell(body, ["画面の型: 取り消せない操作の確認", "SHOP-INV-40", "SHOP-INV-42 追跡のリンクは書かない", "文面の正本は設計の文面の観点で決める"], "注文の管理"))


# ---- SCR-11〜SCR-21 送料 ------------------------------------------------------------

COUNT_LABEL = {"per_class": "区分ごとに1回", "max_class": "いちばん高い区分の1回", "per_item": "1つずつ"}


def missing_rates():
    return [f'{METHODS[mk]["name"]}: {CLASSES[ck]["name"]} × {ZONES[zi]["name"]}'
            for mk, t in D["rates"].items() for ck, vals in t.items() for zi, v in enumerate(vals) if v is None]


def scr11():
    add = screen("SCR-11", "送料の設定（受け取り方の一覧）", "admin")
    rows = []
    for m in D["methods"]:
        ops = f'<a href="#SCR-12--edit">編集<span class="visually-hidden">（{h(m["name"])}）</span></a>'
        if m["address"]:
            ops += f' <a href="#SCR-19--default">送料の表<span class="visually-hidden">（{h(m["name"])}）</span></a>'
        rows.append([h(m["name"]), "要る" if m["address"] else "要らない", h(COUNT_LABEL[m["count"]]) if m["count"] else "—",
                     yen(m["flat"]) if m["flat"] is not None else "—", f'{yen(m["free"])}以上' if m["free"] else "なし", ops])
    actions = action_bar(a_btn("受け取り方を作成する", "#SCR-12--new", "primary"), '<a href="#SCR-13--default">送料区分の管理</a>', '<a href="#SCR-16--has">地域の管理</a>')
    t = table("受け取り方の一覧", ["名前", "住所", "数え方", "定額の送料", "送料無料", "操作"], rows)
    notes = ["SHOP-INV-13・14 不足は注意書き（error ではない）", "定額の送料の列は Q-18 の W-3"]
    lack = caution("設定に足りないところがあります。", ["額の無い区分と地域の組み合わせがあります（その組み合わせへは送れません）: " + "、".join(missing_rates())])
    add("default", "額の無い組み合わせがある", admin_shell(list_header("送料の管理", actions=actions) + lack + t, notes, "送料の管理"))
    add("ok", "不足なし", admin_shell(list_header("送料の管理", actions=actions) + t, notes, "送料の管理"))
    first = caution("設定に足りないところがあります。", ["受け取り方がありません。受け取り方を作ると、カートで送料を計算できます。", "どの地域にも入っていない都道府県があります: 47都道府県すべて"])
    first_actions = action_bar(a_btn("受け取り方を作成する", "#SCR-12--new", "primary"), '<a href="#SCR-13--default">送料区分の管理</a>', '<a href="#SCR-16--none">地域の管理</a>')
    add("first", "はじめて開いた", admin_shell(list_header("送料の管理", actions=first_actions) + first + "<p>受け取り方はまだありません。</p>", notes, "送料の管理"))


def scr12():
    add = screen("SCR-12", "受け取り方の作成・編集", "admin")
    addr_opts = ["要る（宅配便など。送料は都道府県で決まる）", "要らない（手渡し・店頭など。送料は定額）"]

    def body(m):
        new = m is None
        addr = addr_opts[0] if new or m["address"] else addr_opts[1]
        count = choices("method-count", "数え方", ["区分ごとに1回", "いちばん高い区分の1回", "1つずつ"], {"区分ごとに1回"}, hint="同じ区分の商品は「1箱に入る数」ごとに1箱と数えます。") if new or m["address"] else ""
        flat = "" if new or m["address"] else field("method-flat", "定額の送料", str(m["flat"]), hint="円。0 で無料。")
        tail = "" if new else action_bar(a_btn("削除する", "#SCR-20--default", "danger"))
        return f"""<h1>{"受け取り方の作成" if new else "受け取り方の編集"}</h1>
<form method="post" action="#" class="card">
{field("method-name", "名前", "" if new else m["name"], required=True, hint="カートと決済の画面に出ます。")}
{choices("method-address", "住所", addr_opts, {addr})}
{count}{flat}
{field("method-free", "送料無料になる商品の合計", "" if new or not m["free"] else str(m["free"]), optional=True, hint="円。空なら無料にしません。")}
{submit("受け取り方を作成する" if new else "変更を保存する")}
</form>{tail}
<p><a href="#SCR-11--default">送料の管理へ戻る</a></p>"""

    notes = ["CL-1 数え方は住所の要るときだけ", "CALC-3 住所の要らないときは定額"]
    add("new", "作成（住所が要る）", admin_shell(body(None), notes, "送料の管理"))
    add("edit", "編集（住所が要らない）", admin_shell(body(METHODS["hand"]), notes, "送料の管理"))


def class_items(key):
    return [i for i in D["items"] if i["class"] == key]


def scr13():
    add = screen("SCR-13", "送料区分の一覧と追加", "admin")
    rows = [[h(c["name"]) + ("（既定）" if c["default"] else ""), str(c["capacity"]) if c["capacity"] else "—", f'{len(class_items(c["key"]))}件',
             f'<a href="#SCR-14--{"default-class" if c["default"] else "default"}">編集<span class="visually-hidden">（{h(c["name"])}）</span></a>'] for c in D["classes"]]
    body = f"""{list_header("送料区分の管理")}
{table("送料区分の一覧", ["名前", "1箱に入る数", "使っている項目", "操作"], rows)}
<h2>送料区分の追加</h2>
<form method="post" action="#" class="card">{field("class-name", "名前", required=True, hint="1〜50文字、改行なし。同じ名前は使えません。")}{field("class-capacity", "1箱に入る数", optional=True, hint="空なら、数量によらず1箱と数えます。")}{submit("追加する")}</form>
<p><a href="#SCR-11--default">送料の管理へ戻る</a></p>"""
    add("default", "一覧と追加", admin_shell(body, ["SHOP-INV-17 既定の区分は消せない", "使っている項目の列は Q-18 の W-2（カタログの分類の一覧と同じ形）"], "送料の管理"))


def scr14():
    add = screen("SCR-14", "送料区分の編集", "admin")

    def body(c):
        hint = '<p>この区分は既定の区分です。消せません。区分を選んでいない項目と、ほかの区分を消したときの項目は、この区分の送料で計算します。</p>' if c["default"] else ""
        tail = "" if c["default"] else action_bar(a_btn("削除する", "#SCR-15--default", "danger"))
        return f"""<h1>送料区分の編集</h1>{hint}
<form method="post" action="#" class="card">{field("class-name", "名前", c["name"], required=True, hint="1〜50文字、改行なし。同じ名前は使えません。")}{field("class-capacity", "1箱に入る数", str(c["capacity"] or ""), optional=True, hint="空なら、数量によらず1箱と数えます。")}{submit("変更を保存する")}</form>{tail}
<p><a href="#SCR-13--default">送料区分の管理へ戻る</a></p>"""

    add("default", "区分の編集", admin_shell(body(CLASSES["long"]), ["SHOP-INV-17"], "送料の管理"))
    add("default-class", "既定の区分の編集", admin_shell(body(CLASSES["small"]), ["SHOP-INV-17 既定の区分に削除の操作を出さない"], "送料の管理"))


def scr15():
    add = screen("SCR-15", "送料区分の削除の確認", "admin")
    its = class_items("long")
    body = f"""<h1>送料区分の削除</h1>
<p>次の送料区分を削除します。削除すると元に戻せません。送料の表からこの区分の行が消え、この区分を選んでいた{len(its)}件の項目（{h("、".join(i["name"] for i in its))}）は、既定の区分「小物」の送料で計算するようになります。</p>
<p class="card">長物</p>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-14--default")}"""
    add("default", "確認", admin_shell(body, ["画面の型: 削除の確認", "SHOP-INV-17 項目が既定の区分になることを書く"], "送料の管理"))


def scr16():
    add = screen("SCR-16", "地域の一覧", "admin")
    notes = ["SHOP-INV-13 どの地域にも入らない県は不足として出す", "SHOP-INV-18 地域があるときの見本は置き換えの確認を経る"]
    rows = [[h(z["name"]), f'{len(z["prefs"])}', f'<a href="#SCR-17--default">編集<span class="visually-hidden">（{h(z["name"])}）</span></a>'] for z in ZONES]
    actions = action_bar(a_btn("地域を作成する", "#SCR-17--new", "primary"), '<a href="#SCR-11--default">送料の管理へ戻る</a>')
    has = f"""{list_header("地域の管理", actions=actions)}
{table("地域の一覧", ["名前", "都道府県の数", "操作"], rows)}
<h2>見本で置き換える</h2><p>今の地域と送料の表を消し、見本の地域で作り直します。</p>
{action_bar(a_btn("全国一律に置き換える", "#SCR-18--default"), a_btn("11地域に置き換える", "#SCR-18--default"))}"""
    none = f"""{list_header("地域の管理", actions=action_bar(a_btn("地域を作成する", "#SCR-17--new", "primary"), '<a href="#SCR-11--first">送料の管理へ戻る</a>'))}
{caution("設定に足りないところがあります。", ["どの地域にも入っていない都道府県があります: 47都道府県すべて"])}
<p>地域はまだありません。</p>
<h2>見本から作る</h2>
<ul class="richtext-list"><li>全国一律: 47都道府県を1つの地域にします。</li><li>11地域: 北海道・東北・関東・信越・北陸・中部・関西・中国・四国・九州・沖縄に分けます。</li></ul>
{action_bar(post_button("全国一律で作る"), post_button("11地域で作る"))}"""
    add("has", "地域がある", admin_shell(has, notes, "送料の管理"))
    add("none", "地域が無い", admin_shell(none, notes, "送料の管理"))


def scr17():
    add = screen("SCR-17", "地域の作成・編集", "admin")
    groups = [("北海道・東北", PREFS[0:7]), ("関東", PREFS[7:14]), ("中部", PREFS[14:23]), ("近畿", PREFS[23:30]), ("中国・四国", PREFS[30:39]), ("九州・沖縄", PREFS[39:47])]
    owner = {p: z["name"] for z in ZONES for p in z["prefs"]}

    def body(name, checked, err_pref=None, edit=True):
        err = f"{err_pref}は「{owner[err_pref]}」に入っています。先に「{owner[err_pref]}」から外してください。" if err_pref else ""
        sets = ""
        for g, ps in groups:
            labels = [h(p) + (f'<span class="text-meta">（{h(owner[p])}）</span>' if owner.get(p) and owner[p] != name else "") for p in ps]
            on = {labels[i] for i, p in enumerate(ps) if p in checked}
            sets += choices("zone-prefs", g, labels, on, multiple=True, inline=True, raw_labels=True)
        ep = f'<p class="field-error" id="zone-prefs-error">{h(err)}</p>' if err else ""
        tail = action_bar(a_btn("削除する", "#SCR-21--default", "danger")) if edit else ""
        return f"""<h1>{"地域の編集" if edit else "地域の作成"}</h1>{error("入力内容を確認してください。") if err else ""}
<form method="post" action="#" class="card">
{field("zone-name", "名前", name, required=True, hint="1〜50文字、改行なし。カートには出ません。")}
<fieldset class="form-group"{' aria-describedby="zone-prefs-hint zone-prefs-error"' if err else ' aria-describedby="zone-prefs-hint"'}><legend>都道府県</legend><p class="field-hint" id="zone-prefs-hint">（ ）の中は、その県が今入っている地域です。1つの県は1つの地域にだけ入れられます。</p>{ep}
{sets}</fieldset>
{submit("変更を保存する" if edit else "地域を作成する")}
</form>{tail}
<p><a href="#SCR-16--has">地域の管理へ戻る</a></p>"""

    notes = ["SHOP-INV-13 47都道府県はちょうど1つの地域に入る。ほかの地域の県には地域の名前を添える"]
    z = ZONES[1]
    add("default", "編集", admin_shell(body(z["name"], z["prefs"]), notes, "送料の管理"))
    add("error", "ほかの地域の県を選んだ", admin_shell(body(z["name"], z["prefs"] + ["茨城県"], "茨城県"), notes, "送料の管理"))
    add("new", "作成", admin_shell(body("", [], edit=False), notes, "送料の管理"))


def scr18():
    add = screen("SCR-18", "地域の見本で置き換えの確認", "admin")
    body = f"""<h1>地域の置き換えの確認</h1>
{error("置き換えると元に戻せません。")}
<p>今の地域と送料の表を消し、見本「全国一律」で作り直します。置き換えた後は、送料の表の額をすべて入れ直してください。</p>
<div class="card"><ul class="richtext-list"><li>消える地域（{len(ZONES)}件）: {h("、".join(z["name"] for z in ZONES))}</li><li>消える送料の表: 宅配便（送料区分{len(CLASSES)}件 × 地域{len(ZONES)}件）</li><li>作られる地域: 全国（47都道府県）</li></ul></div>
{confirm_actions("置き換える", "置き換えずに戻る", "#SCR-16--has")}"""
    add("default", "確認", admin_shell(body, ["画面の型: 取り消せない操作の確認", "SHOP-INV-18"], "送料の管理"))


def scr19():
    add = screen("SCR-19", "送料の表の編集", "admin")
    head = "".join(f'<th scope="col">{h(z["name"])}</th>' for z in ZONES)
    rows = ""
    for c in D["classes"]:
        cells = "".join(
            f'<td><label for="rate-{c["key"]}-{zi}" class="visually-hidden">{h(c["name"])}・{h(z["name"])}</label><input type="text" id="rate-{c["key"]}-{zi}" name="rate-{c["key"]}-{zi}" value="{"" if v is None else v}" inputmode="numeric"></td>'
            for zi, (z, v) in enumerate(zip(ZONES, D["rates"]["takkyu"][c["key"]])))
        rows += f'<tr><th scope="row">{h(c["name"])}</th>{cells}</tr>'
    body = f"""<h1>送料の表: 宅配便</h1>
<form method="post" action="#" class="card">
<p class="field-hint">1箱あたりの送料を円で入れます。空にした組み合わせへは送りません（カートで「お送りできません」と出ます）。0 は無料の意味です。</p>
<div class="table-container"><table><caption class="admin-caption">送料（円）: 行は送料区分、列は地域</caption><thead><tr><th scope="col">送料区分</th>{head}</tr></thead><tbody>{rows}</tbody></table></div>
{submit("変更を保存する")}
</form>
<p><a href="#SCR-11--default">送料の管理へ戻る</a></p>"""
    add("default", "宅配便", admin_shell(body, ["SHOP-INV-14 空は送れない。0円にしない"], "送料の管理"))


def scr20():
    add = screen("SCR-20", "受け取り方の削除の確認", "admin")
    body = f"""<h1>受け取り方の削除</h1>
<p>次の受け取り方を削除します。削除すると元に戻せません。カートで選べなくなります。これまでの注文の記録は残り、受け取り方の名前もそのまま出ます。</p>
<p class="card">手渡し（イベント会場）</p>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-12--edit")}"""
    add("default", "確認", admin_shell(body, ["画面の型: 削除の確認", "注文は受け取り方の名前の写しを持つ（ENT-4）"], "送料の管理"))


def scr21():
    add = screen("SCR-21", "地域の削除の確認", "admin")
    z = ZONES[1]
    body = f"""<h1>地域の削除</h1>
<p>次の地域を削除します。削除すると元に戻せません。{h("・".join(z["prefs"]))}（{len(z["prefs"])}県）は、どの地域にも入らなくなり、ほかの地域に入れるまでお送りできません。送料の表から、この地域の列が消えます。</p>
<p class="card">{h(z["name"])}</p>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-17--default")}"""
    add("default", "確認", admin_shell(body, ["画面の型: 削除の確認", "SHOP-INV-13"], "送料の管理"))


for f in (scr1, scr2, scr3, scr4, scr5, scr6, scr7, scr8, scr9, scr10, scr11, scr12, scr13, scr14, scr15, scr16, scr17, scr18, scr19, scr20, scr21):
    f()


# ---- キットの CSS を、1枚の中で画面ごとに当てられる形にする ---------------------------

def kit_css():
    """style.css を読み、次だけを書き換えて埋め込む（キットの CSS 自体は変えない）。
    - body の規則 → .wf-page（画面ごとの枠を body の代わりにする）
    - :root.admin-area → .wf-page.admin-area（管理画面の色）
    - 画面幅の @media → 枠の幅の @container（スマートフォンの枠でも狭い画面の見た目になる）
    """
    css = (ROOT / "internal/web/static/css/style.css").read_text(encoding="utf-8")
    css = re.sub(r"(?m)^body \{", ".wf-page {", css)
    css = css.replace("body:has(", ".wf-page:has(")
    css = css.replace(":root.admin-area", ".wf-page.admin-area")
    css = css.replace("@media (max-width: 39.99rem)", "@container wf (max-width: 39.99rem)")
    css = css.replace("@media (min-width: 40rem)", "@container wf (min-width: 40rem)")
    left = re.findall(r"@media[^{]*width[^{]*\{", css)
    assert not left, f"書き換えていない画面幅の @media がある: {left}"
    return css


WF_CSS = """
/* ワイヤーの道具（キットの画面には無いもの） */
html { background: #e4e4e4; }
.wf { display: none; padding: 0 0 2rem; }
.wf:target, #top { display: block; }
html:has(.wf:target:not(#top)) #top { display: none; }
.wf-index { max-width: 1100px; margin: 1rem auto; background: #fff; padding: 1.5rem; font-family: var(--font-base); line-height: 1.7; }
.wf-index table { border-collapse: collapse; width: 100%; }
.wf-index th, .wf-index td { border: 1px solid #b0b7bd; padding: .4rem .6rem; text-align: left; vertical-align: top; }
.wf-index th[scope=row] { white-space: nowrap; }
.wf-index td a { margin-right: .8em; }
.wf-bar { position: sticky; top: 0; z-index: 10; display: flex; flex-wrap: wrap; gap: .5rem 1rem; align-items: center; background: #333; color: #fff; padding: .5rem 1rem; font: 14px/1.5 var(--font-base); margin-bottom: 1rem; }
.wf-bar a { color: #fff; }
.wf-tabs { display: flex; flex-wrap: wrap; gap: .4rem; }
.wf-tab { border: 1px dashed #bbb; padding: 0 .6rem; border-radius: 999px; text-decoration: none; }
.wf-tab[aria-current] { background: #fff; color: #333; }
.wf-viewport { container: wf / inline-size; margin: 0 auto; background: #fff; outline: 2px solid #555; }
.wf-phone { width: 375px; }
.wf-desktop { max-width: 1100px; }
.wf-annot { max-width: 1100px; margin: .75rem auto; background: #fffbe6; border: 1px dashed #7a5a00; padding: .4rem .8rem; font: 14px/1.6 var(--font-base); }
.wf-annot ul { margin: .3rem 0 0 1.2rem; }
"""


def scope_ids(body, prefix):
    # 1枚の HTML に状態の節が並ぶので、節の中の id と参照を節ごとに分ける
    body = re.sub(r'\b(id|for)="([^"#]+)"', lambda m: f'{m.group(1)}="{prefix}-{m.group(2)}"', body)
    body = re.sub(r'\baria-describedby="([^"]+)"', lambda m: 'aria-describedby="' + " ".join(f"{prefix}-{x}" for x in m.group(1).split()) + '"', body)
    body = re.sub(r'\baria-labelledby="([^"]+)"', lambda m: f'aria-labelledby="{prefix}-{m.group(1)}"', body)
    return body.replace('href="#main-content"', f'href="#{prefix}-main-content"')


def render():
    toc = ""
    for s in SCREENS:
        st = "".join(f'<a href="#{x["id"]}">{h(x["label"])}</a>' for x in s["states"])
        toc += f'<tr><th scope="row"><a href="#{s["states"][0]["id"]}">{h(s["id"])}</a></th><td>{h(s["name"])}</td><td>{"公開" if s["kind"] == "public" else "管理"}</td><td>{st}</td></tr>'
    sections = ""
    for s in SCREENS:
        for x in s["states"]:
            tabs = "".join(f'<a class="wf-tab" href="#{y["id"]}"{" aria-current=\"true\"" if y["id"] == x["id"] else ""}>{h(y["label"])}</a>' for y in s["states"])
            sections += f"""<section class="wf" id="{x["id"]}" aria-label="{h(s["id"])} {h(s["name"])} {h(x["label"])}">
<div class="wf-bar"><a href="#top">画面の一覧へ</a><strong>{h(s["id"])} {h(s["name"])}</strong><span class="wf-tabs">{tabs}</span></div>
{scope_ids(x["body"], x["id"])}
</section>
"""
    return f"""<!DOCTYPE html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<!-- ワイヤー: 物販の機能。もとにした画面の設計: docs/plans/shop/screens.md（担当の案）。
     build.py が data.json とキットの style.css から書き出す。手で直さない。実装に流用しない -->
<title>物販の機能のワイヤー</title>
<style>{kit_css()}</style>
<style>{WF_CSS}</style></head>
<body>
<section class="wf wf-index" id="top"><h1>物販の機能のワイヤー（画面のたたき台）</h1>
<p>画面の設計（担当の案）を見て確かめるための、使い捨ての画面です。見た目はキットの今の画面（style.css と画面の部品）に合わせました。データはすべて作り物です。</p>
<p>ボタンは押しても動きません。画面と状態は、上の黒い帯のリンクで移ります（帯はワイヤーの道具で、実際の画面には出ません）。公開の画面はスマートフォンの幅（375px）、管理画面はパソコンの幅で描いています。管理画面の下の「注記」を開くと、関係する業務規則を見られます。</p>
<table><caption>画面と状態</caption><thead><tr><th scope="col">画面</th><th scope="col">名前</th><th scope="col">面</th><th scope="col">状態</th></tr></thead><tbody>{toc}</tbody></table>
</section>
{sections}</body></html>
"""


(HERE / "index.html").write_text(render(), encoding="utf-8")
print("wrote", HERE / "index.html", sum(len(s["states"]) for s in SCREENS), "states")
