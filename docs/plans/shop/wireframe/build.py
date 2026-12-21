#!/usr/bin/env python3
"""物販の機能のワイヤーを1枚の静的な HTML に書き出す。

もとにした画面の設計: docs/plans/shop/screens.md（承認の状態: 担当の案。画面のレビューの指摘と Q-19〜Q-22 の反映の後）。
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
SITE = D["site"]


def yen(n):
    return f"¥{n:,}"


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


def field(fid, label, value="", *, hint="", err="", required=False, optional=False, options=None, label_hidden=False,
          placeholder="", datalist=None, extra_desc=""):
    mark = '<span class="field-mark">（必須）</span>' if required else '<span class="field-mark">（任意）</span>' if optional else ""
    lc = ' class="visually-hidden"' if label_hidden else ""
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    d = described(fid, hint, err)
    if extra_desc:  # 行の誤りなど、欄の外の段落を結ぶ
        d = d.replace('aria-describedby="', f'aria-describedby="{extra_desc} ') if d else f' aria-describedby="{extra_desc}"'
    if options is not None:
        opts = "".join(f'<option{" selected" if o == value else ""}>{h(o)}</option>' for o in options)
        ctl = f'<select id="{fid}" name="{fid}"{d}>{opts}</select>'
    else:
        ph = f' placeholder="{h(placeholder)}"' if placeholder else ""
        dl = f' list="{fid}-list"' if datalist else ""
        ctl = f'<input type="text" id="{fid}" name="{fid}" value="{h(value)}"{ph}{dl}{d}>'
        if datalist:
            ctl += f'<datalist id="{fid}-list">' + "".join(f'<option value="{h(x)}">' for x in datalist) + "</datalist>"
    return f'<div class="form-group"><label for="{fid}"{lc}>{h(label)}{mark}</label>{hp}{ep}{ctl}</div>'


def textarea(fid, label, value="", *, hint="", err="", rows=3):
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    return f'<div class="form-group"><label for="{fid}">{h(label)}</label>{hp}{ep}<textarea id="{fid}" name="{fid}" rows="{rows}"{described(fid, hint, err)}>{h(value)}</textarea></div>'


def checkbox(fid, label, *, checked=False, hint="", err="", required=False):
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    c = " checked" if checked else ""
    r = " required" if required else ""
    return f'<div class="form-group">{hp}{ep}<label class="choice"><input type="checkbox" id="{fid}" name="{fid}" value="1"{c}{r}{described(fid, hint, err)}> {h(label)}</label></div>'


def choices(fid, legend, options, checked=(), *, multiple=False, inline=False, hint="", err="", required=False,
            raw_labels=False, disabled=(), invalid=()):
    name = uniq(fid)
    t = "checkbox" if multiple else "radio"
    mark = '<span class="field-mark">（必須）</span>' if required else ""
    hp = f'<p class="field-hint" id="{fid}-hint">{h(hint)}</p>' if hint else ""
    ep = f'<p class="field-error" id="{fid}-error">{h(err)}</p>' if err else ""
    d = ""
    if hint or err:
        d = ' aria-describedby="' + " ".join(x for x in (f"{fid}-hint" if hint else "", f"{fid}-error" if err else "") if x) + '"'
    opts = ""
    for i, o in enumerate(options):
        attrs = (" checked" if o in checked else "") + (" disabled" if o in disabled else "") + (' aria-invalid="true"' if o in invalid else "")
        first = f' id="{fid}-0"' if err and i == 0 else ""  # 上のエラーの一覧から移る先（フォーカスを受ける入力欄。再レビューのアクセシビリティ）
        opts += f'<label class="choice"><input type="{t}" name="{name}" value="{i}"{first}{attrs}> {"<span>" + o + "</span>" if raw_labels else h(o)}</label>'
    cls = "form-group choices" + (" choices-inline" if inline else "")
    return f'<fieldset class="{cls}"{d}><legend>{h(legend)}{mark}</legend>{hp}{ep}<div class="choices-options">{opts}</div></fieldset>'


def notice(text):
    return f'<p class="alert alert-info" role="status">{h(text)}</p>' if text else ""


def error(text, items=None):
    # 部品 error（role="alert"）。原因が複数のときは、場所へのページ内のリンクつきの一覧を添える
    if not text:
        return ""
    if not items:
        return f'<p class="alert alert-warning" role="alert">{h(text)}</p>'
    lis = "".join(f'<li><a href="#@{a}">{h(t)}</a></li>' for t, a in items)
    return f'<div class="alert alert-warning" role="alert"><p>{h(text)}</p><ul class="richtext-list">{lis}</ul></div>'


def caution(title, lines, *, ordered=False, raw=False):
    # 失敗ではない注意書き。開いただけで読み上げが割り込まないよう role を付けない
    lis = "".join(f"<li>{l if raw else h(l)}</li>" for l in lines)
    tag = "ol" if ordered else "ul"
    head = f"<p>{h(title)}</p>" if title else ""
    return f'<div class="alert alert-warning">{head}<{tag} class="richtext-list">{lis}</{tag}></div>'


def a_btn(text, href, kind="secondary"):
    return f'<a href="{href}" class="btn btn-{kind}">{h(text)}</a>'


def submit(text, kind="primary", formaction="", novalidate=False):
    fa = f' formaction="{formaction}"' if formaction else ""
    nv = " formnovalidate" if novalidate else ""
    return f'<button type="submit" class="btn btn-{kind}"{fa}{nv}>{h(text)}</button>'


def post_button(label, *, primary=False, row_name=""):
    rn = f'<span class="visually-hidden">（{h(row_name)}）</span>' if row_name else ""
    return f'<form method="post" action="#" class="inline-form"><button type="submit" class="btn {"btn-primary" if primary else "btn-secondary"}">{h(label)}{rn}</button></form>'


def action_bar(*parts):
    return f'<div class="action-bar">{"".join(parts)}</div>'


def confirm_actions(submit_text, back_text, back_href, primary=False, show_submit=True):
    sub = f'<form method="post" action="#" class="inline-form">{submit(submit_text, "primary" if primary else "danger")}</form>' if show_submit else ""
    return action_bar(sub, a_btn(back_text, back_href))


def table(caption, head, rows, admin=True, tid=""):
    cc = ' class="admin-caption"' if admin else ""
    idattr = f' id="{tid}"' if tid else ""
    th = "".join(f'<th scope="col">{h(c)}</th>' for c in head)
    body = "".join("<tr>" + "".join(f"<td>{c}</td>" for c in r) + "</tr>" for r in rows)
    return f'<div class="table-container"{idattr}><table><caption{cc}>{h(caption)}</caption><thead><tr>{th}</tr></thead><tbody>{body}</tbody></table></div>'


def kv(caption, rows, admin=True, tid="", hidden=False):
    # hidden: 直前の h2 と同じ題を目で二度読ませないよう、表の題は読み上げだけにする（指摘 U-27）
    cc = ' class="visually-hidden"' if hidden else ' class="admin-caption"' if admin else ""
    idattr = f' id="{tid}"' if tid else ""
    body = "".join(f'<tr><th scope="row">{h(k)}</th><td>{v}</td></tr>' for k, v in rows)
    if tid:
        idattr += ' tabindex="-1"'  # ページ内のリンクで移ったときにフォーカスが付いてくる
    return f'<div class="table-container"{idattr}><table><caption{cc}>{h(caption)}</caption><tbody>{body}</tbody></table></div>'


def list_header(title, note="", actions=""):
    return f"<h1>{h(title)}</h1>{notice(note)}{actions}"


def dt(s):
    # キットの部品 datetime の形
    if not s:
        return "—"
    day, hm = s.split(" ")
    y, mo, da = day.split("-")
    return f'<time datetime="{day}T{hm}">{int(y)}年{int(mo)}月{int(da)}日 {hm}</time>'


def date_only(s):
    day = s.split(" ")[0]
    y, mo, da = day.split("-")
    return f"{int(y)}年{int(mo)}月{int(da)}日"


def svg_src(w, hgt, label):
    svg = f"<svg xmlns='http://www.w3.org/2000/svg' width='{w}' height='{hgt}'><rect width='100%' height='100%' fill='#d9dce0'/><text x='50%' y='50%' font-size='{max(10, hgt // 8)}' text-anchor='middle' dominant-baseline='middle' fill='#4a5568' font-family='sans-serif'>{label}</text></svg>"
    return "data:image/svg+xml," + svg.replace("<", "%3C").replace(">", "%3E").replace("#", "%23")


def cover(alt, w=640, hgt=400):
    # 代表画像の代わりの灰色の画像（外部の読み込みをしない）
    return f'<p class="media-image"><img class="content-image" src="{svg_src(w, hgt, "photo")}" alt="{h(alt)}" width="{w}" height="{hgt}"></p>'


def thumb():
    # カートの行の小さい絵。名前の隣の飾りなので alt="" （Q-19）
    return f'<img src="{svg_src(64, 64, "img")}" alt="" width="64" height="64" class="wf-thumb">'


# ---- 計算（CALC-1〜CALC-4） -----------------------------------------------------

def zone_index(pref):
    for i, z in enumerate(ZONES):
        if pref in z["prefs"]:
            return i
    return None


def line_ok(l):
    it = ITEMS[l["item"]]
    return it["price"] is not None and it["public"] and not l.get("gone")


def goods_total(lines):
    # CALC-1: 買える行の小計の和
    return sum(ITEMS[l["item"]]["price"] * l["qty"] for l in lines if line_ok(l))


def shipping(method_key, pref, lines, rates=None):
    """CALC-2・CALC-3（数え方は区分ごとに1回）。送れないときは (None, 送れない区分) を返す。
    「送れない」を無料のラインより先に見る（Q-20 の Q-R1）。"""
    rates = rates or D["rates"]
    m = METHODS[method_key]
    ok = [l for l in lines if line_ok(l)]
    if not m["address"]:
        free = m["free"] is not None and goods_total(ok) >= m["free"]
        return (0 if free else m["flat"]), []
    zi = zone_index(pref)
    by_class = {}
    for l in ok:
        c = ITEMS[l["item"]]["class"]
        by_class[c] = by_class.get(c, 0) + l["qty"]
    ng = [c for c in by_class if zi is None or rates[method_key][c][zi] is None]
    if ng:
        return None, ng
    if m["free"] is not None and goods_total(ok) >= m["free"]:
        return 0, []
    total = 0
    for c, qty in by_class.items():
        cap = CLASSES[c]["capacity"]
        total += rates[method_key][c][zi] * (math.ceil(qty / cap) if cap else 1)
    return total, []


def rates_filled():
    f = D["fill_for_ok"]
    r = json.loads(json.dumps(D["rates"]))
    zi = next(i for i, z in enumerate(ZONES) if z["name"] == f["zone"])
    r[f["method"]][f["class"]][zi] = f["rate"]
    return r


# ---- 枠（public-shell・admin-shell に合わせる） ----------------------------------

SCREENS = []

PUBLIC_NAV = [("ホーム", "#top"), ("カタログ", "#SCR-2--default"), ("お問い合わせ", "#top")]


def public_shell(body, notes, current=""):
    links = "".join(f'<a href="{href}"{" aria-current=\"page\"" if label == current else ""}>{h(label)}</a>' for label, href in PUBLIC_NAV)
    cart_cur = ' aria-current="page"' if current == "カート" else ""
    comments = "".join(f"\n<!-- 注記: {h(n)} -->" for n in notes)  # 公開面は注記の欄を出さない
    return f"""<div class="wf-viewport wf-phone"><div class="wf-page">
<a href="#main-content" class="skip-link">本文へ移動</a>
<header><div class="site-header-inner public-header"><div><div class="site-title"><a href="#top" class="brand-link">{h(SHOP)}</a></div><p class="wf-cart-link"><a href="#SCR-3--default"{cart_cur}>カート</a></p></div>
<nav class="public-nav" aria-label="メインナビゲーション"><details class="public-menu"><summary><span class="menu-closed"><svg class="menu-icon" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M3 6h18M3 12h18M3 18h18"/></svg>メニュー</span><span class="menu-open"><svg class="menu-icon" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="m5 5 14 14M19 5 5 19"/></svg>閉じる</span></summary>
<div class="public-menu-links">{links}<div class="public-menu-policy"><a href="#SCR-5--default">プライバシーポリシー</a></div></div></details></nav></div></header>
<main id="main-content" tabindex="-1">{comments}
{body}
</main>
<footer><div class="footer-inner"><p>&copy; 2026 {h(SHOP)}</p><p><a href="#SCR-5--default">プライバシーポリシー（保存データについて）</a></p><p><a href="#top">特定商取引法に基づく表記</a></p></div></footer>
</div></div>"""


ADMIN_NAV = [("お知らせの管理", "#top"), ("カタログの管理", "#SCR-6--default"), ("注文の管理", "#SCR-7--default"), ("送料の管理", "#SCR-11--default"), ("お問い合わせの管理", "#top"), ("パスキーの管理", "#top"), ("保存する情報", "#top"), ("アカウントの管理", "#top")]


def admin_shell(body, notes, current, page=False):
    # キットの決まり: 開いているページそのものは aria-current="page"、その配下は "true"
    cur = "page" if page else "true"
    nav = "".join(f'<a href="{href}"{f" aria-current=\"{cur}\"" if label == current else ""}>{h(label)}</a>' for label, href in ADMIN_NAV)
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
    in_cart = next(l["qty"] for l in D["cart"]["lines"] if l["item"] == "pole")
    rest = 3 - in_cart
    msg = f"この商品は1回のご注文で3つまでです。カートに{in_cart}つ入っているので、あと{rest}つまで入れられます。4つ以上ご希望のときは、お問い合わせください。"
    add("limit", "数量の上限を超えた", public_shell(item_page("pole", msg), notes + ["SHOP-INV-6 1品3つまで。今の数とあと入れられる数を出す（AC-6）。お問い合わせの機能が無効なら最後の文を出さない"], "カタログ"))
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

def consent_case(lines, method_key):
    """同意の欄の文（screens.md の SCR-3「同意の欄の文」の表）。(欄, 説明) を返す。欄は 必須／任意／None。"""
    a = SITE["scope"] == "全注文" or (SITE["scope"] == "受注生産だけ" and any(ITEMS[l["item"]]["mto"] for l in lines if line_ok(l)))
    b = SITE["ship_notice"] and method_key is not None and METHODS[method_key]["address"]
    if a and b:
        return "必須", "ご注文受付のお知らせ（承諾等の通知）と、発送のお知らせ（運送会社と送り状番号）を、電子メールでお送りします。"
    if a:
        return "必須", "ご注文受付のお知らせ（承諾等の通知）を、電子メールでお送りします。"
    if b:
        return "任意", "発送のお知らせ（運送会社と送り状番号）を、電子メールでお送りします。同意しなくても、ご注文いただけます。"
    return None, ""


MAIL_USE = "メールアドレスは、ご注文に関するお知らせを送るためだけに使い、ほかの目的には使いません。"


def cart_page(lines, method_key, pref, *, consent_err=False, submit_errors=(), top_error="", flash="", confirming=False, notes_out=None):
    """submit_errors: 「決済へ進む」で進めなかった原因（method, pref, consent, mismatch, stripe）。行の誤りは lines から導く。"""
    fee, ng = shipping(method_key, pref, lines) if method_key and (pref or not METHODS[method_key]["address"]) else (None, [])
    ship_ng = bool(ng)
    rows, errs = [], []
    mixed = any(ITEMS[l["item"]]["mto"] for l in lines if line_ok(l))  # 受注生産を含むと、注文はまとめて1回で発送（いちばん遅い目安）
    for i, l in enumerate(lines):
        it = ITEMS[l["item"]]
        gone = l.get("gone")
        ok = line_ok(l)
        nm = "取り扱いを終えた商品" if gone == "deleted" else it["name"]
        # 商品ごとのカード（2026-12-20 に依頼者が表から変えた）。情報・数量・小計
        cell = thumb() if it.get("image") and gone != "deleted" else ""
        cell += f'<h3><a href="#SCR-1--{"mto" if it["mto"] else "default"}">{h(nm)}</a></h3>' if ok else f"<h3>{h(nm)}</h3>"
        if ok:
            cell += f'<p class="nowrap">{yen(it["price"])}（税込）</p>'
            if it["mto"]:  # 行ごとの発送の目安（案 C）
                cell += f'<p class="text-meta">受注生産: {h(it["lead"])}</p>'
            elif mixed:
                cell += '<p class="text-meta">在庫品（受注生産の商品とまとめて発送）</p>'
            else:
                cell += f'<p class="text-meta">在庫品: {h(STOCK_LEAD)}</p>'
            if l.get("seen") and l["seen"] != it["price"]:
                cell += f'<p><strong>価格が変わりました（前: {yen(l["seen"])}）</strong></p>'
        row_err, top_err = "", ""
        if not ok:  # 行の中では名前を繰り返さない（指摘 V-2）
            row_err, top_err = "今はお求めいただけません。数量を0にして外してください。", f"{nm}は、今はお求めいただけません。数量を0にして外してください。"
        elif ship_ng and it["class"] in ng:
            row_err = f"この受け取り方では{pref}へお送りできません。"
            top_err = f"{it['name']}は、この受け取り方では{pref}へお送りできません。"
        if row_err:
            cell += f'<p class="field-error" id="row-{i}-error">{h(row_err)}</p>'
            errs.append((top_err, f"qty-{i}"))
        qopts = [str(l["qty"]), "0（カートから外す）"] if not ok else ["0（カートから外す）", "1", "2", "3"]
        qty = field(f"qty-{i}", f'{nm}の数量', str(l["qty"]), options=qopts, label_hidden=True,
                    extra_desc=f"row-{i}-error" if row_err else "")
        sub = yen(it["price"] * l["qty"]) if ok else "—"
        rows.append(f'<li class="card cart-line"><div class="cart-line-info">{cell}</div>'
                    f'<div class="cart-line-qty qty-select"><p class="cart-line-label" aria-hidden="true">数量</p>{qty}</div>'
                    f'<p class="cart-line-subtotal">小計 <span class="nowrap">{sub}</span></p></li>')
    goods = goods_total(lines)
    any_mto = any(ITEMS[l["item"]]["mto"] for l in lines if line_ok(l))

    m_opts, checked = [], []
    for m in D["methods"]:
        if m["address"]:
            o = f'<strong>{h(m["name"])}</strong><br><span class="text-meta">送料は地域と商品で決まります。'
            o += f'{yen(m["free"])}以上で送料無料。</span>' if m["free"] else "</span>"
        else:
            o = f'<strong>{h(m["name"])}</strong><br><span class="text-meta">送料 {yen(m["flat"])}。{h(m["desc"])}</span>'
        m_opts.append(o)
        if method_key == m["key"]:
            checked.append(o)
    merr = "受け取り方を選んでください。" if "method" in submit_errors else ""
    perr = "お届け先の都道府県を選んでください。" if "pref" in submit_errors else ""
    if merr:
        errs.insert(0, (merr, "cart-method-0"))
    if perr:
        errs.insert(1 if merr else 0, (perr, "cart-pref"))
    pref_field = field("cart-pref", "お届け先の都道府県", pref or "選んでください", options=["選んでください"] + PREFS,
                       hint="住所の要る受け取り方（宅配便など）のときだけ使います。お名前とご住所は、次の決済の画面で入力します。", err=perr)

    if method_key is None:
        fee_txt, total_txt = "受け取り方を選ぶと計算します", "—"
    elif fee is None and ship_ng:
        fee_txt, total_txt = "お送りできません", "—"
    elif fee is None:
        fee_txt, total_txt = "お届け先の都道府県を選ぶと計算します", "—"
    else:
        fee_txt = yen(fee) + ("（送料無料）" if fee == 0 and METHODS[method_key]["free"] is not None and goods >= METHODS[method_key]["free"] else "")
        if METHODS[method_key]["address"]:
            fee_txt += f"（{pref}）"
        total_txt = yen(goods + fee)
    totals = kv("合計（税込）", [("商品の合計", yen(goods)), ("送料", h(fee_txt)), ("合計", f"<strong>{h(total_txt)}</strong>")], admin=False, tid="cart-total")

    kind, text = consent_case(lines, method_key)
    consent = ""
    if kind:
        cerr = "お知らせをメールで受け取ることへの同意が必要です。" if consent_err else ""
        if cerr:
            errs.append((cerr, "cart-consent"))
        consent = f"""<h2>メールでのお知らせ</h2>
<p>{h(text)}</p>
<p>宛先: 決済の画面で入力するメールアドレス。送り元: {h(SITE["mail_from"])}（{h(SITE["seller"])}）。形式: テキストのメール。{h(MAIL_USE)}（<a href="#SCR-5--default">プライバシーポリシー</a>）</p>
{checkbox("cart-consent", f"上のお知らせを電子メールで受け取ることに同意します（{kind}）", err=cerr, required=kind == "必須")}"""
    if "mismatch" in submit_errors:
        errs.append(("数量・受け取り方・都道府県か価格が、表示した時と変わったため、計算し直しました。送料と合計とご注文の条件を確かめて、もう一度「決済へ進む」を押してください。", "cart-total"))
    if "stripe" in submit_errors:
        errs.append(("決済の画面を開けませんでした。カートの中身はそのままで、請求は起きていません。少し時間をおいて、もう一度「決済へ進む」を押してください。", "cart-total"))
    top = error("決済へ進めませんでした。次を確かめてください。", errs) if submit_errors or consent_err else ""
    fee_line = "上の表のとおり" if fee is not None else "お送りできません（上の表）" if ship_ng else "受け取り方を選ぶと、上の表に出ます"
    lead = "上の表の商品ごとの目安のとおり。ご注文の商品は、まとめて1回で発送します（受注生産の商品を含むときは、いちばん遅い目安に合わせます）。"
    count = sum(l["qty"] for l in lines if line_ok(l))
    if fee is None:
        ship_state = "お送りできません（下の表）" if ship_ng else "受け取り方を選ぶと計算します" if method_key is None else "お届け先の都道府県を選ぶと計算します"
    else:
        ship_state = yen(fee) + ("（送料無料）" if fee == 0 and METHODS[method_key]["free"] is not None and goods >= METHODS[method_key]["free"] else "")
    total_line = f"合計 {h(total_txt)}（税込）" if total_txt != "—" else f"商品の合計 {yen(goods)}（税込）"
    summary = "" if confirming else f"""<div class="card"><p><strong>{total_line}</strong>・{count}点</p><p>送料: {h(ship_state)}</p><p><a href="#@cart-delivery">受け取り方と決済へ</a></p></div>"""  # 案 A。決済ボタンは上に置かない
    m = METHODS.get(method_key) if method_key else None
    lead_label = "発送の時期"
    if m and not m["address"]:  # 手渡し: 受け取り方の説明を引渡時期に出す（SHOP-INV-58、Q-36 の P-6）
        lead_label, lead = "お受け渡しの時期", m["desc"]
    togo = ""
    if m and fee and m["free"] is not None and goods < m["free"]:  # 案 B。送れないときは fee が None なので出ない
        togo = f'<p>あと {yen(m["free"] - goods)} で送料無料になります（{h(m["name"])}）。</p>'
    elif m and fee == 0 and m["free"] is not None and goods >= m["free"]:
        togo = "<p>送料無料の対象です。</p>"
    recalc = submit("数量と送料を計算し直す", "secondary", formaction="#", novalidate=True)  # 同意の前でも送れる（指摘 R-1）
    proceed = recalc if confirming else f'{recalc}{submit("決済へ進む")}'
    conf = notice("前の決済の画面で、お支払いが済んでいます。確認できると、お支払い済みの商品はこのカートから外れます。少し待ってから、この画面を開き直してください。") if confirming else ""
    once = f'<p><strong>合計 {h(total_txt)}（税込・{count}点）</strong></p>' if total_txt != "—" and not confirming else ""  # 案 D
    return f"""<h1>カート</h1>
{notice(flash)}{conf}{top}{summary}
<form method="post" action="#">
<h2>カートの中身（価格は税込）</h2>
<ul class="cart-lines" role="list">{"".join(rows)}</ul>
<p><a href="#SCR-2--default">買い物を続ける</a></p>
<h2 id="cart-delivery" tabindex="-1">受け取り方と送料</h2>
{choices("cart-method", "受け取り方", m_opts, checked, raw_labels=True, err=merr)}
{pref_field}
{totals}{togo}
<h2>ご注文の条件</h2>
<ul class="richtext-list">
<li>商品・数量・価格: 上の「カートの中身」のとおり（税込）</li>
<li>送料: {h(fee_line)}</li>
<li>お支払い: カード。次の決済の画面でお支払いいただいた時</li>
<li>{lead_label}: {h(lead)}</li>
<li>申込みの期間と返品・キャンセル: <a href="#top">特定商取引法に基づく表記</a>のとおり</li>
</ul>
{consent}
<input type="hidden" name="shown_total" value="{h(total_txt)}">
<input type="hidden" name="shown_method" value="{h(method_key or "")}"><input type="hidden" name="shown_pref" value="{h(pref or "")}">
{once}{action_bar(proceed)}
<p class="field-hint">「決済へ進む」を押すと、決済サービス（Stripe）の画面に移ります。</p>
</form>"""


def scr3():
    add = screen("SCR-3", "カート", "public")
    c = D["cart"]
    L = c["lines"]
    notes = ["SHOP-INV-10 単価は今の価格。行の価格と違えば前の価格を出す", "SHOP-INV-23 注文の条件をカートに出す", "SHOP-INV-51 JS なし。表・受け取り方・同意・決済へ進むは1つのフォーム", "SHOP-INV-54 在庫品の発送の目安は設定の文", "Q-19 カートの行に代表画像（alt なし）", "SHOP-INV-12 ヘッダーはカートへのリンクだけ（個数を出さない）", "SHOP-INV-38 受付のお知らせを送る注文は同意が必須。方法・送り元・形式を示す", "「計算し直す」は formnovalidate（同意の前でも送れる。指摘 R-1）", "SHOP-INV-56 表示した時の合計・受け取り方・都道府県・数量を hidden で添える", "上の要約の箱（合計・点数・送料の状態・受け取り方へのリンク）。決済ボタンは上に置かない（利用者の依頼の案 A）", "SHOP-INV-15 あと○円で送料無料（案 B。送れないときは出さない）", "行ごとの発送の目安（案 C）。SHOP-INV-65 受注生産を含む注文はまとめて1回で発送（Q-27）", "ボタンの直前の合計に点数（案 D）"]
    add("default", "送料を計算した", public_shell(cart_page(L, c["method"], c["pref"]), notes, "カート"))
    add("added", "カートに入れた後", public_shell(cart_page(L, None, None, flash="カートに入れました。"), notes + ["SCR-1 の「カートに入れる」の後"], "カート"))
    add("first", "受け取り方を選ぶ前", public_shell(cart_page(L, None, None), notes, "カート"))
    add("hand", "手渡しを選んだ", public_shell(cart_page(L, "hand", None), notes + ["CALC-3 定額。都道府県は使わない（SHOP-INV-16）", "SHOP-INV-58 受け取り方の説明", "同意は受付のお知らせだけ（手渡しに発送のお知らせは無い）"], "カート"))
    nm = [{"item": "shield", "qty": 1, "seen": 7500}, {"item": "jugg", "qty": 2, "seen": 3200}]
    add("nomto", "受注生産なし（同意は任意）", public_shell(cart_page(nm, "takkyu", "宮城県"), notes + ["SHOP-INV-43 受付のお知らせの対象でない注文で、発送のお知らせを送る設定なら同意は任意（AC-54）"], "カート"))
    add("nomto-hand", "受注生産なし・手渡し（同意の欄なし）", public_shell(cart_page(nm, "hand", None), notes + ["SHOP-INV-43 どちらのお知らせも当たらないときは同意の欄を出さない"], "カート"))
    fr = [{"item": "pole", "qty": 2, "seen": 12800}, {"item": "qtip", "qty": 1, "seen": 9800}]
    add("free", "送料無料になった", public_shell(cart_page(fr, "takkyu", "東京都"), notes + ["SHOP-INV-15 無料のライン以上は送料0円"], "カート"))
    add("free-ng", "送料無料の額でも送れない", public_shell(cart_page(fr, "takkyu", "沖縄県", submit_errors=("ship",)), notes + ["Q-20 の Q-R1 送れないが無料のラインより先（AC-60）"], "カート"))
    pc = [dict(L[0]), dict(L[1], seen=700)]
    add("price", "価格が変わった", public_shell(cart_page(pc, c["method"], c["pref"]), notes + ["SHOP-INV-10 行の価格（入れた時の価格）と今の価格が違う。この画面（新しい価格を見せた画面）から送ると揃い、消える"], "カート"))
    add("cannot", "送れない・同意なしで押した", public_shell(cart_page(L, c["method"], "沖縄県", consent_err=True, submit_errors=("ship",)), notes + ["SHOP-INV-11 決済へ進めない。ボタンは隠さない", "SHOP-INV-14 額の無い組み合わせは送れない", "原因を全部、場所へのリンクつきで上に並べる"], "カート"))
    add("nochoice", "受け取り方を選ばずに押した", public_shell(cart_page(L, None, None, submit_errors=("method",)), notes + ["SHOP-INV-11 受け取り方が無いと決済へ進めない"], "カート"))
    lu = [{"item": "pole", "qty": 1, "seen": 12800}, {"item": "jugg", "qty": 1, "seen": 3200, "gone": "private"}, {"item": "shield", "qty": 1, "seen": 7500, "gone": "deleted"}]
    add("unavailable", "買えなくなった商品がある", public_shell(cart_page(lu, c["method"], c["pref"], submit_errors=("row",)), notes + ["SHOP-INV-11 非公開・価格が空・削除の行は小計を「—」にして合計から外す（AC-11、CALC-1）", "削除された項目は名前を引けないので「取り扱いを終えた商品」"], "カート"))
    add("mismatch", "合計が変わった", public_shell(cart_page(L, c["method"], "北海道", submit_errors=("mismatch",)), notes + ["SHOP-INV-56 都道府県を選び直して計算せずに押した。合計が同じでも選び直しなら戻す（AC-62）"], "カート"))
    add("confirming", "お支払いの確認中", public_shell(cart_page(L, c["method"], c["pref"], confirming=True), notes + ["SHOP-INV-55 押した応答で、前の決済の画面が支払い済みと分かった。覚えておかない（AC-61）", "「計算し直す」は残す"], "カート"))
    add("stripe-fail", "決済の画面を作れなかった", public_shell(cart_page(L, c["method"], c["pref"], submit_errors=("stripe",)), notes + ["SHOP-INV-22 AC-29", "SHOP-INV-55 前の決済の画面を Stripe に確かめられないときも同じ文。ボタンは残す"], "カート"))
    add("empty", "空", public_shell('<h1>カート</h1><p>カートに商品はありません。</p><p><a href="#SCR-2--default">カタログの一覧へ</a></p>', ["受け取り方と決済の節は出さない"], "カート"))


# ---- SCR-4 完了・SCR-5 プライバシーポリシー -----------------------------------------

def order_by(no):
    return next(o for o in D["orders"] if o["no"] == no)


def scr4():
    add = screen("SCR-4", "ご注文の完了の案内", "public")
    back = '<p><a href="#SCR-2--default">カタログの一覧へ戻る</a></p>'
    contact = '<p>ご不明な点は<a href="#top">お問い合わせ</a>からご連絡ください。</p>' if SITE["contact"] else ""

    def paid(o):
        m = METHODS[o["method"]]
        mto = any(ITEMS[l["item"]]["mto"] for l in o["lines"])
        flow = ""
        if m["address"]:
            flow = "<p>ご入金を確かめた後、発送します。"
            if SITE["ship_notice"] and o["consent"]:
                flow += "発送したら、運送会社と送り状番号をメールでお知らせします。"
            flow += "</p>"
            leads = [f'{ITEMS[l["item"]]["name"]}は{ITEMS[l["item"]]["lead"]}' for l in o["lines"] if ITEMS[l["item"]]["mto"]]
            if leads:  # 注文の行に写した目安（指摘 R-14）
                flow += '<ul class="richtext-list">' + "".join(f"<li>発送までの目安: {h(x)}</li>" for x in leads) + "</ul>"
        else:
            flow = f'<p>受け取り方: {h(m["name"])}</p><p>{h(m["desc"])}</p>'
        mail = "<p>ご注文受付のお知らせを、決済の画面で入力したメールアドレスへお送りします。</p>" if (mto or SITE["scope"] == "全注文") and o["consent"] else ""
        return f"""<h1>ご注文ありがとうございます</h1>
<div class="card"><p>ご注文番号: <strong>{h(PFX + o["no"])}</strong></p><p>この番号を控えてください。お問い合わせのときにお伝えください。</p></div>
<h2>この後の流れ</h2>{flow}{mail}{contact}{back}"""

    notes = ["SHOP-INV-24 この画面を開いても注文の状態は変わらない", "SHOP-INV-59 決済を始めたブラウザにだけ番号を出す", "SHOP-INV-53 注文番号"]
    add("default", "支払い済み（宅配便）", public_shell(paid(order_by("Q2ZX7HNC")), notes))
    add("hand", "支払い済み（手渡し）", public_shell(paid(order_by("2DNF6Y5C")), notes + ["SHOP-INV-58 受け取り方の説明"]))
    p = order_by("W5PJ3KDA")
    add("confirming", "確認中", public_shell(f"""<h1>お支払いを確認しています</h1>
<div class="card"><p>ご注文番号: <strong>{h(PFX + p["no"])}</strong></p></div>
<p>お支払いの手続きは終わっています。確認には少し時間がかかることがあります。少し待ってから、この画面を開き直してください。</p>{contact}{back}""", notes + ["注文が決済待ち（通知の前）"]))
    add("unknown", "番号を出せない", public_shell(f"""<h1>ご注文の完了の案内</h1>
<p>この画面では、ご注文の内容を表示できません。決済を終えた時と同じブラウザで開いてください。</p>
<p>ご注文番号は、ご注文受付のお知らせのメール（同意いただいた方）にも書いてあります。</p>{contact}{back}""", notes + ["URL を直接開いた・書き換えた・別のブラウザ・支払いから1日たった（AC-34、AC-63、SHOP-INV-27）"]))


def scr5():
    add = screen("SCR-5", "プライバシーポリシー（差分）", "public")

    def body(days):
        keep = f"発送・受け渡し・キャンセルの後、最後の更新から{days}日たった注文の記録は、自動で消します。" if days else "注文の記録は、自動では消しません。"
        return f"""<h1>プライバシーポリシー</h1>
<p>（今のプライバシーポリシーの本文。下の節は物販を有効にしたときだけ足す）</p>
<h2>商品のご購入について</h2>
<ul class="richtext-list">
<li>カート: カートの中身をこのブラウザに結びつけるため、Cookie を使います。最後のご利用から30日で消えます。</li>
<li>注文の記録: 商品・数量・金額・状態・お届け先の都道府県・送り状番号・お知らせへの同意の有無と日時を保存します。{h(keep)}お名前・ご住所・電話番号・メールアドレスは、このサイトには保存しません。</li>
<li>決済サービス（Stripe）: お支払いとお届け先の情報は、Stripe の画面で入力され、Stripe が保存します。</li>
<li>メールの送信サービス: ご注文に関するお知らせを送るとき、メールアドレスとお知らせの中身を送信サービスに渡します。{h(MAIL_USE)}</li>
</ul>"""

    add("default", "保持の日数あり", public_shell(body(SITE["retention_days"]), ["SHOP-INV-50", "保持の文は設定の値で出し分ける（AC-45）"]))
    add("keep", "自動で消さない", public_shell(body(None), ["SHOP-INV-48 既定は自動で消さない"]))


# ---- SCR-6 カタログの項目の編集（admin_form.html の差分） -------------------------------

def scr6():
    add = screen("SCR-6", "カタログの項目の作成・編集（差分）", "admin")

    def body(price, lead, perr="", lerr="", scope="受注生産だけ"):
        cls = [c["name"] + ("（既定）" if c["default"] else "") for c in D["classes"]]
        mto_hint = "支払いの後に作る商品です。" + ("この商品を含むご注文には、ご注文受付のお知らせをメールで送ります。" if scope != "送らない" else "")
        return f"""<h1>項目の編集</h1>
<p>状態: 公開中（<a href="#SCR-1--mto">公開ページを見る</a>）</p>
<form method="post" action="#" class="card">
{field("item-title", "タイトル", ITEMS["pole"]["name"], required=True, hint="1〜200文字、改行なし。")}
<p class="field-hint">（今の欄: 本文・公開日時・カテゴリ・タグ・代表画像）</p>
<fieldset class="form-group"><legend>販売</legend>
{field("item-price", "価格", price, optional=True, hint="税込の円。空にすると販売しません。", err=perr)}
{field("item-shipping-class", "送料区分", "長物", options=cls)}
{checkbox("item-made-to-order", "受注生産", checked=True, hint=mto_hint)}
{field("item-lead", "発送までの目安（受注生産のとき必須）", lead, hint="期間か期限で書きます。例: 入金から3週間以内に発送", err=lerr)}
</fieldset>
{submit("変更を保存する")}
</form>
<h2>公開と削除</h2>
<p>公開・非公開の切り替えは、保存済みの内容に対して行います。編集中の内容は、先に保存してください。</p>
{action_bar(post_button("非公開（下書き）に戻す"), a_btn("削除する", "#top", "danger"))}
<p><a href="#top">カタログの一覧へ戻る</a></p>"""

    notes = ["SCR-6: 今の admin_form.html に「販売」の欄の組を足すだけ", "SHOP-INV-1 価格は1〜9,999,999", "SHOP-INV-5 受注生産は目安が必須", "誤りは欄にだけ出す（汎用の文を出さない）"]
    add("default", "入力", admin_shell(body("12800", "入金から3週間以内に発送"), notes, "カタログの管理"))
    add("error", "入力の誤り", admin_shell(body("12,800円", "", "カンマや「円」を付けず、半角の数字だけで入れてください（1〜9,999,999）。", "受注生産の商品は、発送までの目安を入れてください。"), notes, "カタログの管理"))
    add("noscope", "お知らせを送らない設定", admin_shell(body("12800", "入金から3週間以内に発送", scope="送らない"), notes + ["送る範囲が「送らない」なら受注生産の説明にメールの文を出さない"], "カタログの管理"))


# ---- SCR-7〜SCR-10 注文 -------------------------------------------------------------

def totals(o):
    g = goods_total(o["lines"])
    f, _ = shipping(o["method"], o["pref"], o["lines"])
    return g, f, g + f


def is_mto(o):
    return any(ITEMS[l["item"]]["mto"] for l in o["lines"])


def line_lead(l):
    it = ITEMS[l["item"]]
    return f"受注生産: {it['lead']}" if it["mto"] else f"在庫品: {STOCK_LEAD}"


DETAIL_STATE = {"7K3Q9P2M": "fail", "H4W8XRTA": "check", "2DNF6Y5C": "hand", "RB9MUE3S": "default", "Q2ZX7HNC": "paid"}
EDIT_STATE = {"7K3Q9P2M": "default", "RB9MUE3S": "shipped", "2DNF6Y5C": "hand", "H4W8XRTA": "paid", "Q2ZX7HNC": "paid"}


def marks(o):
    m = []
    if o["check"]:
        m.append("要確認")
    if o["accept_mail"] == "失敗" or o["ship_mail"] == "失敗":  # 「手で知らせた」は印にしない（SHOP-INV-62）
        m.append("送信に失敗")
    return m


def scr7():
    add = screen("SCR-7", "注文の一覧", "admin")
    shown = [o for o in D["orders"] if o["status"] != "決済待ち" and (o["status"] in ("支払い済み", "製作中") or marks(o))]
    shown.sort(key=lambda o: o["paid"], reverse=True)
    rows = []
    for o in shown:
        first = ITEMS[o["lines"][0]["item"]]["name"]
        more = f"ほか{len(o['lines']) - 1}点" if len(o["lines"]) > 1 else ""
        goods = h(first) + (f"<br>{h(more)}" if more else "")
        if is_mto(o):
            goods += '<br><span class="text-meta">受注生産を含む</span>'
        st = h(o["status"]) + "".join(f"<br><strong>{h(x)}</strong>" for x in marks(o))
        m = METHODS[o["method"]]
        recv = h(m["name"]) + (f"（{h(o['pref'])}）" if m["address"] else "")
        no = f'<a href="#SCR-8--{DETAIL_STATE[o["no"]]}" class="wf-nowrap">{h(PFX + o["no"])}</a>'
        rows.append([no, dt(o["paid"]), goods, st, recv, yen(totals(o)[2])])
    st_opts = ["支払い済み", "製作中", "発送済み", "受け渡し済み", "キャンセル"]
    filt = f"""<form method="get" action="#" class="card">{choices("order-status", "状態", st_opts, {"支払い済み", "製作中"}, multiple=True, inline=True)}
{choices("order-mark", "印", ["要確認か、メールの送信に失敗した注文は、状態を問わず出す"], {"要確認か、メールの送信に失敗した注文は、状態を問わず出す"}, multiple=True)}
{submit("絞り込む", "secondary")}</form>"""
    notes = ["SHOP-INV-31 開ける役割（既定はシステム管理者だけ）", "SHOP-INV-28・44 印は色でなく文字で", "決済待ちは出さない", "届け先は一覧に出さない（読みに行かない）", "Q-20 の Q-R4 商品の列に受注生産を含むか（印だけ。目安は自由な文なので詳細に出す。指摘 R-8）", "SHOP-INV-62 自分で知らせたと記録した注文は印に当たらない"]
    t = table("注文の一覧（支払いの新しい順）", ["注文番号", "支払いの日時", "商品", "状態", "受け取り方", "合計"], rows)
    add("default", "一覧", admin_shell(list_header("注文の管理") + filt + t, notes, "注文の管理", page=True))
    add("empty", "空", admin_shell(list_header("注文の管理") + filt + "<p>条件に合う注文はありません。</p>", notes, "注文の管理", page=True))


def mail_cell(kind, o):
    m = METHODS[o["method"]]
    if kind == "accept":
        if not (is_mto(o) or SITE["scope"] == "全注文"):
            return "送らない（理由: 受付のお知らせの対象外）"
        if not o["consent"]:
            return "送らない（理由: 同意なし）"
        v, at = o["accept_mail"], o["accept_at"]
    else:
        if not m["address"]:
            return "送らない（理由: 手渡し）"
        if not SITE["ship_notice"]:
            return "送らない（理由: 設定）"
        if not o["consent"]:
            return "送らない（理由: 同意なし）"
        if o["status"] != "発送済み" and not o["ship_mail"]:
            return "発送済みにしたときに送ります"
        v, at = o["ship_mail"], o["ship_at"]
    if v == "失敗":
        return "<strong>失敗</strong>"
    if v == "取り消し":
        return "取り消し（発送済みから戻したため）"
    return h(v or "—")  # 送信の日時は持たないので出さない（指摘 R-12）


def template_text(o):
    g, f, t = totals(o)
    items = "、".join(f'{ITEMS[l["item"]]["name"]} × {l["qty"]}' for l in o["lines"])
    leads = "\n".join(f'・{ITEMS[l["item"]]["name"]}: {line_lead(l).split(": ", 1)[1]}' for l in o["lines"])
    return f"""（お名前）様

{SITE["seller"]}です。このたびはご注文いただき、ありがとうございます。
次のとおり、ご注文をお受けしました。

ご注文番号: {PFX + o["no"]}
商品と数量: {items}
お受けした金額: {yen(t)}（代金の総額 {yen(t)}。うち送料 {yen(f)}）
お受けした日: {date_only(o["paid"])}
お届けの時期:
{leads}

販売業者: {SITE["seller"]}
住所: {SITE["seller_addr"]}
電話番号: {SITE["seller_tel"]}"""


def detail_page(o, *, to_fail=False, flash="", sending=False, manual=False):
    g, f, t = totals(o)
    m = METHODS[o["method"]]
    if sending:
        o = dict(o, ship_mail="送信中", ship_at=None)
    if manual:
        o = dict(o, accept_mail="手で知らせた")
    alerts = ""
    if o["check"]:
        zi1, zi2 = zone_index(o["pref"]), zone_index(o["addr_pref"])
        if to_fail:
            effect = "お届け先の都道府県を読めないため、地域を比べられません。"
        elif zi1 == zi2:
            effect = f"どちらも「{ZONES[zi1]['name']}」なので、送料は変わりません。"
        else:  # 額は出さない（Q-23 の P-3）
            effect = f"地域が「{ZONES[zi1]['name']}」から「{ZONES[zi2]['name']}」に変わります。送料が変わることがあります。"
        alerts += f'<div class="alert alert-warning"><p><strong>要確認</strong>: 選んだ都道府県（{h(o["pref"])}）と、お届け先の都道府県（{h(o["addr_pref"])}）が違います。{h(effect)}</p><p>お届け先を確かめたら、要確認を外してください。</p>{post_button("要確認を外す")}</div>'
    if o["accept_mail"] == "失敗":
        alerts += f'<div class="alert alert-warning"><p><strong>ご注文受付のお知らせ（承諾等の通知）を送れませんでした。</strong>お客さまへ、ご自分のメールで送ってください。送ったら「自分で知らせたことを記録する」を押してください。</p><p><a href="#@template-text">お知らせの文のひな形へ</a></p>{post_button("自分で知らせたことを記録する")}</div>'
    edit_label = "状態と送り状番号を編集する" if m["address"] else "状態を編集する"
    top_ops = action_bar(a_btn(edit_label, "#SCR-9--" + EDIT_STATE[o["no"]], "primary"))
    state = kv("状態", [
        ("状態", h(o["status"])), ("要確認", "あり" if o["check"] else "なし"),
        ("受け取り方", h(m["name"]) + (f"（{h(o['pref'])}）" if m["address"] else "")),
        ("注文の日時", dt(o["created"])), ("支払いの日時", dt(o["paid"])), ("最後の更新の日時", dt(o["updated"])),
    ], hidden=True)
    ship = ""
    if m["address"]:
        ship = "<h2>発送</h2>" + kv("発送", [("運送会社", h(o["carrier"] or "—")), (parcels_label(o["tracking"]), "<br>".join(h(x) for x in o["tracking"]) or "—")], hidden=True)
    mail = kv("メール", [
        ("お知らせへの同意", f'あり（{dt(o["consent"])}）' if o["consent"] else "なし"),
        ("承諾等の通知", mail_cell("accept", o)), ("出荷の知らせ", mail_cell("ship", o)),
    ], hidden=True)
    resend = ""
    if o["status"] == "発送済み" and o["consent"] and m["address"] and SITE["ship_notice"]:
        if o["ship_mail"] == "送信中":
            resend = "<p>出荷の知らせは送信中です。送り終わると、送り直せるようになります。</p>"
        else:
            resend = f'<p>送り状番号を直したときは、出荷の知らせをもう一度送れます。</p>{action_bar(a_btn("出荷の知らせを送り直す", "#SCR-10--default"))}'
    lines = table("明細（注文の時の写し）", ["商品", "発送の目安", "単価", "数量", "小計"],
                  [[h(ITEMS[l["item"]]["name"]), h(line_lead(l)), yen(ITEMS[l["item"]]["price"]), str(l["qty"]), yen(ITEMS[l["item"]]["price"] * l["qty"])] for l in o["lines"]])
    sums = kv("お支払い", [("商品の合計", yen(g)), ("送料", yen(f)), ("合計（税込）", f"<strong>{yen(t)}</strong>")])
    to_title = "お届け先" if m["address"] else "ご連絡先"
    if to_fail:
        to = '<div class="alert alert-warning"><p>お届け先を Stripe から読めませんでした。時間をおいて、この画面を開き直してください。</p></div>'
    else:
        x = o["to"]
        rows = [("お名前", h(x["name"]))] + ([("住所", h(x["addr"]))] if m["address"] else []) + [("電話番号", h(x["tel"])), ("メールアドレス", h(x["mail"]))]
        to = kv(f"{to_title}（開いたときに Stripe から読んだ値）", rows)
    tmpl = ""
    if o["accept_mail"] == "失敗":
        tmpl = f"""<h2 id="template-heading">ご注文受付のお知らせの文のひな形</h2>
<p>宛先は「{to_title}」のメールアドレスです。（お名前）を直して、ご自分のメールで送ってください。</p>
<div class="form-group"><label for="template-text">お知らせの文</label><textarea id="template-text" rows="18" readonly>{h(template_text(o))}</textarea></div>"""
    return f"""<h1>注文: {h(PFX + o["no"])}</h1>{notice(flash)}
{alerts}{top_ops}
<h2>状態</h2>{state}
{ship}
<h2>メール</h2>{mail}{resend}
<h2>明細</h2>{lines}{sums}
<h2>{to_title}</h2>{to}
{tmpl}
<p><a href="#SCR-7--default">注文の一覧へ戻る</a></p>"""


def scr8():
    add = screen("SCR-8", "注文の詳細", "admin")
    notes = ["画面の型: 詳細（状態の表 → 操作ごとの h2）。主な操作は h1 の直下にも置く", "SHOP-INV-29 届け先は開いたときに Stripe から読み、保存しない", "SHOP-INV-30 明細は注文の時の写し（受注生産の目安も。Q-20 の Q-R4）"]
    add("default", "発送済み（送り直しできる）", admin_shell(detail_page(order_by("RB9MUE3S"), flash="保存しました。出荷の知らせの送信を受け付けました。"), notes + ["SHOP-INV-40 送り直しは確認の画面を経る", "送信は後（EV-2）なので「受け付けました」"], "注文の管理"))
    add("sending", "出荷の知らせを送信中", admin_shell(detail_page(order_by("RB9MUE3S"), sending=True), notes + ["SHOP-INV-57 送信が待ちの間は送り直しを出さない"], "注文の管理"))
    add("paid", "支払い済み", admin_shell(detail_page(order_by("Q2ZX7HNC")), notes, "注文の管理"))
    add("check", "要確認", admin_shell(detail_page(order_by("H4W8XRTA")), notes + ["SHOP-INV-28 都道府県の食い違い。地域が同じかだけ出し、額は出さない（Q-23 の P-3）", "受注生産を含まないので承諾等の通知は対象外"], "注文の管理"))
    add("check-zone", "要確認（地域が違う）", admin_shell(detail_page(dict(order_by("H4W8XRTA"), addr_pref="福岡県", to=dict(order_by("H4W8XRTA")["to"], addr=order_by("H4W8XRTA")["to"]["addr"].replace("兵庫県", "福岡県"), tel="092-000-0000"))), notes + ["SHOP-INV-28 地域が違えば、送料が変わることがあるとだけ出す（額は出さない。Q-23 の P-3、AC-73）"], "注文の管理"))
    add("fail", "届け先を読めない・送信の失敗", admin_shell(detail_page(order_by("7K3Q9P2M"), to_fail=True), notes + ["SHOP-INV-35 Stripe に届かなくてもほかの節は出す（role なしの注意書き）", "SHOP-INV-44 5回まで送り直して失敗", "SHOP-INV-60 ひな形（Q-20 の Q-R8）", "SHOP-INV-62 送ったら「自分で知らせたことを記録する」"], "注文の管理"))
    add("manual", "自分で知らせたと記録した", admin_shell(detail_page(order_by("7K3Q9P2M"), to_fail=True, manual=True, flash="自分で知らせたことを記録しました。"), notes + ["SHOP-INV-62 記録すると失敗の印と注意書きとひな形が消え、メールの表に「手で知らせた」（AC-70）"], "注文の管理"))
    add("cancelled", "出荷の知らせを取り消した", admin_shell(detail_page(dict(order_by("RB9MUE3S"), status="製作中", ship_mail="取り消し"), flash="保存しました。まだ送っていなかった出荷の知らせは取り消しました。"), notes + ["SHOP-INV-64 発送済みから戻したとき、待ちの出荷の知らせは送らない（AC-72）"], "注文の管理"))
    add("hand", "手渡しの注文", admin_shell(detail_page(order_by("2DNF6Y5C")), notes + ["手渡しは出荷の知らせを送らない（運営者が手で書く）", "見出しは「ご連絡先」、住所の行は出さない"], "注文の管理"))


TRANS = {
    ("支払い済み", True): ["支払い済み", "製作中", "発送済み", "キャンセル"],
    ("製作中", True): ["製作中", "支払い済み", "発送済み", "キャンセル"],
    ("発送済み", True): ["発送済み", "支払い済み", "製作中"],
    ("支払い済み", False): ["支払い済み", "製作中", "受け渡し済み", "キャンセル"],
}


def parcels_label(nums):
    # 荷物が複数なら「送り状番号（2個口）」（Q-27）
    return f"送り状番号（{len(nums)}個口）" if len(nums) > 1 else "送り状番号"


def edit_page(o, *, target=None, carrier=None, tracking=None, err=False, terr="", other_empty=False):
    m = METHODS[o["method"]]
    carrier = o["carrier"] if carrier is None else carrier
    tracking = o["tracking"] if tracking is None else tracking
    opts = TRANS[(o["status"], m["address"])]
    paras = ""
    if "キャンセル" in opts:
        paras += "<p>キャンセルにしても、返金はされません。返金は Stripe の管理画面で行ってください。</p>"
    if m["address"] and o["consent"] and SITE["ship_notice"] and o["ship_mail"] is None:
        paras += "<p>発送済みにして保存すると、お客さまに出荷の知らせ（運送会社と送り状番号）をメールで送ります。</p>"
    if o["status"] == "発送済み":
        paras += "<p>送り状番号を直しても、出荷の知らせは自動では送り直しません。直した後、注文の詳細から送り直してください。</p>"
        if m["address"] and o["consent"] and SITE["ship_notice"]:
            paras += "<p>発送済みから戻すと、まだ送っていない出荷の知らせは取り消します（送りません）。</p>"
    fields = ""
    if m["address"]:
        ce = "運送会社を選んでください。" if err and not carrier and not other_empty else ""
        # 固定の一覧（SHOP-INV-68）。一覧に無い名前は「その他」と名前の欄で持つ
        known = carrier in D["carriers"]
        sel = {carrier} if known else ({"その他"} if (carrier or other_empty) else set())
        other = "" if known else (carrier or "")
        oe = "運送会社の名前を入れてください。" if other_empty else ""
        te = terr or ("送り状番号を入れてください。" if err and not tracking else "")
        fields = choices("order-carrier", "運送会社", D["carriers"] + ["その他"], sel, inline=True, err=ce) + field("order-carrier-other", "その他の運送会社の名前", other, err=oe, hint="「その他」を選んだときだけ入れてください。ほかを選んだときは使いません。") + textarea("order-tracking", "送り状番号", "\n".join(tracking), err=te, rows=3,
                  hint="1行に1つ。荷物が複数のときは、行を分けて入れてください。別の注文とまとめて送るときは、同じ運送会社と送り状番号を入れてください。まとめられるのは、お届け先の氏名と住所が同じ注文だけです（送料の差額の返金は Stripe の管理画面で行います）。")
    items = "、".join(f'{ITEMS[l["item"]]["name"]} × {l["qty"]}' for l in o["lines"])
    recv = h(m["name"]) + (f"（{h(o['pref'])}）" if m["address"] else "")
    summary = kv("どの注文か", [("注文番号", h(PFX + o["no"])), ("商品と数量", h(items)), ("受け取り方", recv), ("今の状態", h(o["status"]))])
    return f"""<h1>注文の編集</h1>
{summary}
{paras}
<form method="post" action="#" class="card">
{choices("order-status", "状態", opts, {target or o["status"]}, hint="今の状態と、そこから移れる状態だけを出しています。")}
{fields}
{submit("変更を保存する")}
</form>
<p><a href="#SCR-8--{DETAIL_STATE[o["no"]]}">注文の詳細へ戻る</a></p>"""


def scr9():
    add = screen("SCR-9", "注文の編集", "admin")
    notes = ["SHOP-INV-32 移れる状態だけ。製作中から支払い済みへ戻せる（TR-17、Q-20 の Q-R5）", "SHOP-INV-33 発送済みには運送会社と1つ以上の送り状番号が必須", "SHOP-INV-66 送り状番号は荷物ごとに1行。別の注文と同じ番号は、お届け先の氏名と住所が同じときだけ入れられる（手でまとめる。Q-27、Q-29）", "SHOP-INV-68 運送会社は固定の5社と「その他」（名前を入れる）から選ぶ（Q-31）", "SHOP-INV-34 手渡しは受け渡し済み、住所の要る注文は発送済み", "SHOP-INV-41 保存するとメールを送る注意", "注意は本文の段落（error を使わない）"]
    add("default", "製作中の注文", admin_shell(edit_page(order_by("7K3Q9P2M")), notes, "注文の管理"))
    add("error", "発送済みで送り状番号が空", admin_shell(edit_page(order_by("7K3Q9P2M"), target="発送済み", carrier="ヤマト運輸", tracking=[], err=True), notes + ["空の欄にだけエラー（指摘 F-21）"], "注文の管理"))
    add("other-error", "その他を選び名前が空", admin_shell(edit_page(order_by("7K3Q9P2M"), target="発送済み", carrier="", tracking=["4821-1102-3345"], other_empty=True), notes + ["「その他」のときだけ名前が要る（SHOP-INV-68、AC-81）"], "注文の管理"))
    add("multi", "発送済みにする（荷物が2つ）", admin_shell(edit_page(order_by("7K3Q9P2M"), target="発送済み", carrier="ヤマト運輸", tracking=["4821-1102-3345", "4821-1102-3351"]), notes + ["長物2本で1箱・小物3つで1箱（送料も2箱分）。送り状番号を行ごとに2つ（Q-27、AC-74）"], "注文の管理"))
    other = PFX + "RB9MUE3S"
    add("shared-mismatch", "ほかの注文と同じ番号（お届け先が違う）", admin_shell(edit_page(order_by("7K3Q9P2M"), target="発送済み", carrier="ヤマト運輸", tracking=["4821-0937-5516"],
        terr=f"送り状番号 4821-0937-5516 は注文 {other} にも入っています。お届け先の氏名か住所が違うため、まとめられません。別々に梱包し、別の送り状番号を入れてください。"),
        notes + ["保存しない。ほかの注文の氏名と住所は出さない（SHOP-INV-66、Q-29、AC-77）", "比べた氏名と住所は残さない"], "注文の管理"))
    add("shared-unread", "ほかの注文と同じ番号（Stripe から読めない）", admin_shell(edit_page(order_by("7K3Q9P2M"), target="発送済み", carrier="ヤマト運輸", tracking=["4821-0937-5516"],
        terr=f"送り状番号 4821-0937-5516 は注文 {other} にも入っています。お届け先が同じかを Stripe から確かめられなかったため、保存していません。時間をおいて、もう一度保存してください。"),
        notes + ["Stripe に接続できない・時間切れ・拒否のときは保存しない（SHOP-INV-66、AC-78）"], "注文の管理"))
    add("paid", "支払い済みの注文", admin_shell(edit_page(order_by("Q2ZX7HNC")), notes, "注文の管理"))
    add("shipped", "発送済みの注文（訂正）", admin_shell(edit_page(order_by("RB9MUE3S")), notes + ["TR-8 終わった状態から戻すのは誤りの訂正", "SHOP-INV-64 戻すと待ちの出荷の知らせは取り消す"], "注文の管理"))
    add("hand", "手渡しの注文", admin_shell(edit_page(order_by("2DNF6Y5C")), notes, "注文の管理"))


def scr10():
    add = screen("SCR-10", "出荷の知らせの送り直しの確認", "admin")
    o = order_by("RB9MUE3S")
    items = "".join(f'<br>{h(ITEMS[l["item"]]["name"])} × {l["qty"]}' for l in o["lines"])
    mail = f"""<div class="card"><div class="text-body">
<p>宛先: {h(o["to"]["mail"])}<br>件名: 【{h(SHOP)}】商品を発送しました（ご注文番号 {h(PFX + o["no"])}）</p>
<p>{h(o["to"]["name"])} 様</p>
<p>ご注文の商品を発送しました。</p>
<p>ご注文番号: {h(PFX + o["no"])}{items}<br>運送会社: {h(o["carrier"])}<br>{parcels_label(o["tracking"])}: {"、".join(h(x) for x in o["tracking"])}</p>
<p>{h(SHOP)}</p></div></div>"""
    body = f"""<h1>出荷の知らせの送り直しの確認</h1>
<p>注文 {h(PFX + o["no"])} の出荷の知らせを、今の運送会社と送り状番号で、お客さまにもう一度送ります。送ると取り消せません。宛先と中身を確かめてください。</p>
<h2>送るメール</h2>{mail}
{confirm_actions("送り直す", "送らずに戻る", "#SCR-8--default", primary=True)}"""
    notes = ["画面の型: 取り消せない操作の確認", "SHOP-INV-40", "SHOP-INV-42 追跡のリンクは書かない", "SHOP-INV-57 送信が待ちになった後の2回目は送らない", "文面の正本は設計の文面の観点で決める"]
    add("default", "確認", admin_shell(body, notes, "注文の管理"))
    fail = f"""<h1>出荷の知らせの送り直しの確認</h1>
{error("お客さまのメールアドレスを Stripe から読めませんでした。時間をおいて、この画面を開き直してください。")}
<p>注文 {h(PFX + o["no"])} の出荷の知らせを送り直すには、宛先を確かめる必要があります。</p>
{confirm_actions("送り直す", "送らずに戻る", "#SCR-8--default", primary=True, show_submit=False)}"""
    add("readfail", "宛先を読めない", admin_shell(fail, notes, "注文の管理"))


# ---- SCR-11〜SCR-21 送料 ------------------------------------------------------------

COUNT_LABEL = {"per_class": "区分ごとに1回", "max_class": "いちばん高い区分の1回", "per_item": "1つずつ"}
METHOD_EDIT = {"takkyu": "edit-takkyu", "hand": "edit"}


def missing_rates(rates):
    return [(METHODS[mk], f'{METHODS[mk]["name"]}の {CLASSES[ck]["name"]} × {ZONES[zi]["name"]}')
            for mk, t in rates.items() for ck, vals in t.items() for zi, v in enumerate(vals) if v is None]


def settings_sections(rates, *, zones=True):
    rows = []
    for m in D["methods"]:
        ops = f'<a href="#SCR-12--{METHOD_EDIT[m["key"]]}">編集<span class="visually-hidden">（{h(m["name"])}）</span></a>'
        if m["address"]:
            ops += f' <a href="#SCR-19--default">送料の表<span class="visually-hidden">（{h(m["name"])}）</span></a>'
        rows.append([h(m["name"]), "要る" if m["address"] else "要らない", h(COUNT_LABEL[m["count"]]) if m["count"] else "—",
                     yen(m["flat"]) if m["flat"] is not None else "—", f'{yen(m["free"])}以上' if m["free"] else "—", ops])
    t = table("受け取り方の一覧", ["名前", "住所の入力", "数え方", "定額の送料", "送料無料になる商品の合計", "操作"], rows)
    zhref = "#SCR-16--has" if zones else "#SCR-16--none"
    return f"""<h2>受け取り方（{len(D["methods"])}件）</h2>
{action_bar(a_btn("受け取り方を作成する", "#SCR-12--new", "primary"))}
{t}
<h2>送料区分（{len(D["classes"])}件）</h2>
<p><a href="#SCR-13--default">送料区分の管理</a></p>
<h2>地域（{len(ZONES) if zones else 0}件）</h2>
<p><a href="{zhref}">地域の管理</a></p>"""


def scr11():
    add = screen("SCR-11", "送料の設定（受け取り方の一覧）", "admin")
    notes = ["SHOP-INV-19 システム管理者とサイト管理者だけ（ナビの「送料の管理」）", "SHOP-INV-13・14 不足は注意書き（error ではない）。順と、直す画面へのリンク", "定額の送料の列は Q-18 の W-3", "件数は「○件」（キットの5節）", "注意書きは足りない行だけ（番号は設定の順のまま。はじめて開いたときは4行とも）"]
    miss = missing_rates(D["rates"])
    lack = caution("設定に足りないところがあります。", [  # 足りない行だけ出す（指摘 V-6）
        "4. 送料の表: 額の無い組み合わせがあります（その組み合わせへは送れません）: " + "、".join(f'<a href="#SCR-19--default">{h(t)}</a>' for _, t in miss),
    ], raw=True)
    add("default", "額の無い組み合わせがある", admin_shell(list_header("送料の管理") + lack + settings_sections(D["rates"]), notes, "送料の管理", page=True))
    assert not missing_rates(rates_filled())
    add("ok", "不足なし", admin_shell(list_header("送料の管理") + settings_sections(rates_filled()), notes + ["data.json の fill_for_ok で長物 × 沖縄を入れた後の値"], "送料の管理", page=True))
    first = caution("はじめに、次の順に設定します。", [
        '1. 地域: どの地域にも入っていない都道府県があります（47都道府県すべて） → <a href="#SCR-16--none">地域の管理</a>',
        '2. 送料区分: 既定の区分「小物」があります。長い商品などは区分を足します → <a href="#SCR-13--first">送料区分の管理</a>',
        '3. 受け取り方: まだありません → <a href="#SCR-12--new">受け取り方を作成する</a>',
        "4. 送料の表: 受け取り方を作ると入れられます",
    ], raw=True)
    body = list_header("送料の管理") + first + f"""<h2>受け取り方（0件）</h2>{action_bar(a_btn("受け取り方を作成する", "#SCR-12--new", "primary"))}<p>受け取り方はまだありません。</p>
<h2>送料区分（1件）</h2><p><a href="#SCR-13--first">送料区分の管理</a></p><h2>地域（0件）</h2><p><a href="#SCR-16--none">地域の管理</a></p>"""
    add("first", "はじめて開いた", admin_shell(body, notes, "送料の管理", page=True))


def scr12():
    add = screen("SCR-12", "受け取り方の作成・編集", "admin")
    addr_opts = ["要る（宅配便など）", "要らない（手渡しなど）"]
    count_opts = [
        "区分ごとに1回<br><span class=\"text-meta\">例: 小物2つと長物1つ → 小物の送料1回＋長物の送料1回（1箱に入る数を超えると、その箱の数だけ）</span>",
        "いちばん高い区分の1回<br><span class=\"text-meta\">例: 小物2つと長物1つ → 長物の送料1回</span>",
        "1つずつ<br><span class=\"text-meta\">例: 小物2つと長物1つ → 小物の送料2回＋長物の送料1回</span>",
    ]

    def body(m):
        new = m is None
        address = new or m["address"]
        if new:
            addr = choices("method-address", "住所の入力", addr_opts, {addr_opts[0]}, hint="作った後は変えられません。")
        else:
            addr = f'<p>住所の入力: {"要る" if m["address"] else "要らない"}（作った後は変えられません）</p>'
        count = choices("method-count", "数え方", count_opts, {count_opts[0]}, raw_labels=True, hint="住所の要る受け取り方で使います。") if new or m["address"] else ""
        flat = field("method-flat", "定額の送料", "" if new else str(m["flat"]), hint="円。住所の要らない受け取り方で使います。0 で無料。") if new or not m["address"] else ""
        tail = "" if new else action_bar(a_btn("削除する", "#SCR-20--" + ("default" if not m["address"] else "takkyu"), "danger"))
        desc = "" if new else m["desc"]
        return f"""<h1>{"受け取り方の作成" if new else "受け取り方の編集"}</h1>
<form method="post" action="#" class="card">
{field("method-name", "名前", "" if new else m["name"], required=True, hint="カートと決済の画面に出ます。")}
{field("method-desc", "説明", desc, hint="カート・決済の画面・完了の案内・受付のメールに出します。住所の要らない受け取り方（手渡しなど）では、お渡しの時期として出すので必ず書いてください。日時と場所を後で決める場合は、決め方と、いつまでに渡すかを書いてください。受注生産の商品の目安より早い期限は書かないでください。例: ご注文の後、メールで日時と場所をご相談します。ご入金から1か月以内にお渡しします。")}
{addr}
{count}{flat}
{field("method-free", "送料無料になる商品の合計", "" if new or not m["free"] else str(m["free"]), optional=True, hint="円。この額以上のご注文は送料0円。空なら無料にしません。")}
{submit("受け取り方を作成する" if new else "変更を保存する")}
</form>{tail}
<p><a href="#SCR-11--default">送料の設定の一覧へ戻る</a></p>"""

    notes = ["CL-1 数え方は住所の要るときだけ使う", "CALC-3 住所の要らないときは定額", "SHOP-INV-58 説明", "SHOP-INV-61 住所の要否は作成の時だけ", "作成では欄を切り替えず両方出す（JS なし。指摘 F-14）"]
    add("new", "作成", admin_shell(body(None), notes, "送料の管理"))
    add("edit-takkyu", "編集（住所が要る）", admin_shell(body(METHODS["takkyu"]), notes, "送料の管理"))
    add("edit", "編集（住所が要らない）", admin_shell(body(METHODS["hand"]), notes, "送料の管理"))


def class_items(key):
    return [i for i in D["items"] if i["class"] == key]


CLASS_EDIT = {"small": "default-class", "middle": "middle", "long": "default"}


def scr13():
    add = screen("SCR-13", "送料区分の一覧と追加", "admin")
    for state, label, classes in (("default", "一覧と追加", D["classes"]), ("first", "はじめ（既定の区分だけ）", [c for c in D["classes"] if c["default"]])):
        scr13_state(add, state, label, classes)


def scr13_state(add, state, label, classes):
    rows = [[h(c["name"]) + ("（既定）" if c["default"] else ""), str(c["capacity"]) if c["capacity"] else "—", f'{len(class_items(c["key"]))}件',
             f'<a href="#SCR-14--{CLASS_EDIT[c["key"]]}">編集<span class="visually-hidden">（{h(c["name"])}）</span></a>'] for c in classes]
    body = f"""{list_header("送料区分の管理")}
{table("送料区分の一覧", ["名前", "1箱に入る数", "使っている項目", "操作"], rows)}
<h2>送料区分の追加</h2>
<form method="post" action="#" class="card">{field("class-name", "名前", required=True, hint="1〜50文字、改行なし。同じ名前は使えません。")}{field("class-capacity", "1箱に入る数", optional=True, hint="空なら、数量によらず1箱と数えます。")}{submit("追加する")}</form>
<p><a href="#SCR-11--default">送料の設定の一覧へ戻る</a></p>"""
    back = "#SCR-11--first" if state == "first" else "#SCR-11--default"
    body = body.replace('<a href="#SCR-11--default">送料の設定の一覧へ戻る</a>', f'<a href="{back}">送料の設定の一覧へ戻る</a>')
    add(state, label, admin_shell(body, ["SHOP-INV-17 既定の区分は消せない", "使っている項目の列は Q-18 の W-2（カタログの分類の一覧と同じ形）"], "送料の管理"))


def scr14():
    add = screen("SCR-14", "送料区分の編集", "admin")

    def body(c):
        hint = '<p>この区分は既定の区分です。消せません。区分を選んでいない項目と、ほかの区分を消したときの項目は、この区分の送料で計算します。</p>' if c["default"] else ""
        tail = "" if c["default"] else action_bar(a_btn("削除する", "#SCR-15--default", "danger"))
        return f"""<h1>送料区分の編集</h1>{hint}
<form method="post" action="#" class="card">{field("class-name", "名前", c["name"], required=True, hint="1〜50文字、改行なし。同じ名前は使えません。")}{field("class-capacity", "1箱に入る数", str(c["capacity"] or ""), optional=True, hint="空なら、数量によらず1箱と数えます。")}{submit("変更を保存する")}</form>{tail}
<p><a href="#SCR-13--default">送料区分の一覧へ戻る</a></p>"""

    add("default", "長物の編集", admin_shell(body(CLASSES["long"]), ["SHOP-INV-17"], "送料の管理"))
    add("middle", "中型の編集", admin_shell(body(CLASSES["middle"]), ["SHOP-INV-17"], "送料の管理"))
    add("default-class", "既定の区分の編集", admin_shell(body(CLASSES["small"]), ["SHOP-INV-17 既定の区分に削除の操作を出さない"], "送料の管理"))


def scr15():
    add = screen("SCR-15", "送料区分の削除の確認", "admin")
    its = class_items("long")
    body = f"""<h1>送料区分の削除</h1>
<p>次の送料区分を削除します。削除すると元に戻せません。送料の表からこの区分の列が消え、この区分を選んでいた{len(its)}件の項目（{h("、".join(i["name"] for i in its))}）は、既定の区分「小物」の送料で計算するようになります。</p>
<p class="card">長物</p>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-14--default")}"""
    add("default", "確認", admin_shell(body, ["画面の型: 削除の確認", "SHOP-INV-17 項目が既定の区分になることを書く"], "送料の管理"))


ZONE_KEY = {z["name"]: f"z{i}" for i, z in enumerate(ZONES)}


def scr16():
    add = screen("SCR-16", "地域の一覧", "admin")
    notes = ["SHOP-INV-13 どの地域にも入らない県は不足として出す", "SHOP-INV-18 地域があるときの見本は置き換えの確認を経る", "都道府県は名前で並べる（指摘 U-35）。見本はページの下に離す（指摘 U-36）"]
    rows = [[h(z["name"]), h("、".join(z["prefs"])), f'<a href="#SCR-17--{ZONE_KEY[z["name"]]}">編集<span class="visually-hidden">（{h(z["name"])}）</span></a>'] for z in ZONES]
    has = f"""{list_header("地域の管理")}
{table("地域の一覧", ["名前", "都道府県", "操作"], rows)}
{action_bar(a_btn("地域を作成する", "#SCR-17--new", "primary"))}
<p><a href="#SCR-11--default">送料の設定の一覧へ戻る</a></p>
<h2>見本で作り直す</h2><p>今の地域と送料の表を消して、見本に置き換えます。置き換えた後は、送料の表を入れ直すまで、住所の要る受け取り方ではご注文を受けられません。</p>
{action_bar(a_btn("全国一律に置き換える", "#SCR-18--default"), a_btn("11地域に置き換える", "#SCR-18--default"))}"""
    none = f"""{list_header("地域の管理")}
{caution("", ["どの地域にも入っていない都道府県があります: 47都道府県すべて"])}
<p>地域はまだありません。</p>
<p>見本から作るか、地域を作成してください。</p>
{action_bar(a_btn("地域を作成する", "#SCR-17--new", "primary"))}
<p><a href="#SCR-11--first">送料の設定の一覧へ戻る</a></p>
<h2>見本から作る</h2>
<ul class="richtext-list"><li>全国一律: 47都道府県を1つの地域にします。</li><li>11地域: 北海道・東北・関東・信越・北陸・中部・関西・中国・四国・九州・沖縄に分けます。</li></ul>
{action_bar(post_button("全国一律で作る"), post_button("11地域で作る"))}"""
    add("has", "地域がある", admin_shell(has, notes, "送料の管理"))
    add("none", "地域が無い", admin_shell(none, notes, "送料の管理"))


def scr17():
    add = screen("SCR-17", "地域の作成・編集", "admin")
    groups = [("北海道・東北地方", PREFS[0:7]), ("関東地方", PREFS[7:14]), ("中部地方", PREFS[14:23]), ("近畿地方", PREFS[23:30]), ("中国・四国地方", PREFS[30:39]), ("九州・沖縄地方", PREFS[39:47])]
    owner = {p: z["name"] for z in ZONES for p in z["prefs"]}

    def body(name, checked, err_pref=None, edit=True, full=False):
        title = "地域の編集" if edit else "地域の作成"
        back = '<p><a href="#SCR-16--has">地域の一覧へ戻る</a></p>'
        if full:  # 作成で選べる県が無い（指摘 R-10）
            return f"""<h1>{title}</h1>
<p>どの都道府県も、ほかの地域に入っています。新しい地域を作るには、先にほかの地域から県を外してください。</p>
{back}"""
        err = f"{err_pref}は「{owner[err_pref]}」に入っています。先に「{owner[err_pref]}」から外してください。" if err_pref else ""
        sets = ""
        for gi, (g, ps) in enumerate(groups):
            mine = [p for p in ps if not (owner.get(p) and owner[p] != name) or p == err_pref]
            others = [p for p in ps if owner.get(p) and owner[p] != name and p != err_pref]
            fid = f"zone-prefs-{gi}"
            hint = ("ほかの地域の県: " + "、".join(f"{p}（{owner[p]}）" for p in others)) if others else ""
            if mine:
                e = err if err_pref in mine else ""
                sets += choices(fid, g, mine, set(checked) & set(mine), multiple=True, inline=True, hint=hint, err=e, invalid={err_pref} if e else ())
            else:  # 選べる県が無い地方は、チェックボックスを置かず文だけ
                sets += f'<div class="form-group"><p><strong>{h(g)}</strong></p><p class="field-hint">{h(hint)}</p></div>'
        tail = action_bar(a_btn("削除する", "#SCR-21--default", "danger")) if edit else ""
        return f"""<h1>{title}</h1>
<form method="post" action="#" class="card">
{field("zone-name", "名前", name, required=True, hint="1〜50文字、改行なし。カートには出ません。")}
<h2>都道府県</h2>
<p class="field-hint">どの地域にも入っていない県と、この地域の県を選べます。ほかの地域の県を移すときは、先にその地域から外してください。</p>
{sets}
{submit("変更を保存する" if edit else "地域を作成する")}
</form>{tail}
{back}"""

    notes = ["SHOP-INV-13 47都道府県はちょうど1つの地域に入る。ほかの地域の県はチェックボックスにせず、地方ごとに文で地域の名前を添えて並べる（指摘 U-38）", "地方ごとに1つの fieldset（入れ子にしない。指摘 U-39）。見出しは JIS の地方に「地方」を付ける"]
    for z in ZONES:
        add(ZONE_KEY[z["name"]], f"編集（{z['name']}）", admin_shell(body(z["name"], z["prefs"]), notes, "送料の管理"))
    z = ZONES[1]
    add("error", "ほかの地域の県が送られた", admin_shell(body(z["name"], z["prefs"] + ["茨城県"], "茨城県"), notes + ["選べない形でも要求が来たときのサーバーの拒否。誤りのもとのチェックに aria-invalid"], "送料の管理"))
    add("new", "作成（選べる県が無い）", admin_shell(body("", [], edit=False, full=True), notes + ["今のダミーデータでは、どの県も地域に入っている（指摘 R-10）"], "送料の管理"))
    free = set(ZONES[-1]["prefs"])
    owner_save = dict(owner)
    for p in free:
        owner.pop(p)
    add("new-free", "作成（どの地域にも入っていない県がある）", admin_shell(body("", [], edit=False), notes + [f"地域「{ZONES[-1]['name']}」を消した後を仮定し、その県だけを選べる"], "送料の管理"))
    owner.clear(); owner.update(owner_save)


def scr18():
    add = screen("SCR-18", "地域の見本で置き換えの確認", "admin")
    body = f"""<h1>地域の置き換えの確認</h1>
<p>今の地域と送料の表を消し、見本「全国一律」で作り直します。置き換えると元に戻せません。</p>
<p>置き換えた後、送料の表を入れ直すまで、住所の要る受け取り方（宅配便）ではご注文を受けられません。</p>
<div class="card"><ul class="richtext-list"><li>消える地域（{len(ZONES)}件）: {h("、".join(z["name"] for z in ZONES))}</li><li>消える送料の表: 宅配便（地域{len(ZONES)}件 × 送料区分{len(CLASSES)}件）</li><li>作られる地域: 全国（47都道府県）</li></ul></div>
{confirm_actions("置き換える", "置き換えずに戻る", "#SCR-16--has", primary=True)}"""
    add("default", "確認", admin_shell(body, ["画面の型: 取り消せない操作の確認（注意は本文の段落）", "SHOP-INV-18"], "送料の管理"))


def scr19():
    add = screen("SCR-19", "送料の表の編集", "admin")
    head = "".join(f'<th scope="col">{h(c["name"])}</th>' for c in D["classes"])
    rows = ""
    for zi, z in enumerate(ZONES):
        cells = ""
        for c in D["classes"]:
            v = D["rates"]["takkyu"][c["key"]][zi]
            fid = f'rate-{c["key"]}-{zi}'
            cells += f'<td><label for="{fid}" class="visually-hidden">{h(z["name"])}・{h(c["name"])}</label><input type="text" id="{fid}" name="{fid}" value="{"" if v is None else v}" placeholder="送れない" inputmode="numeric"></td>'
        rows += f'<tr><th scope="row">{h(z["name"])}</th>{cells}</tr>'
    m = METHODS["takkyu"]
    unit = "商品1つあたりの送料" if m["count"] == "per_item" else "1箱あたりの送料"
    body = f"""<h1>送料の表: {h(m["name"])}</h1>
<form method="post" action="#" class="card">
<p class="field-hint">{unit}を円で入れます。空欄の組み合わせへはお送りしません（カートで「お送りできません」と出ます）。0 は無料の意味です。</p>
<div class="table-container"><table><caption class="admin-caption">送料（円）: 行は地域、列は送料区分</caption><thead><tr><th scope="col">地域</th>{head}</tr></thead><tbody>{rows}</tbody></table></div>
{submit("変更を保存する")}
</form>
<p><a href="#SCR-11--default">送料の設定の一覧へ戻る</a></p>"""
    add("default", "宅配便", admin_shell(body, ["SHOP-INV-14 空は送れない。0円にしない", "行は地域（11）、列は送料区分（3）（指摘 F-15）", "説明は数え方で変える"], "送料の管理"))


def scr20():
    add = screen("SCR-20", "受け取り方の削除の確認", "admin")

    def body(m, last=False):
        extra = "住所の要る受け取り方なので、送料の表も消えます。" if m["address"] else ""
        if last:
            extra += "消すと受け取り方が無くなり、ご注文を受けられなくなります。"
        return f"""<h1>受け取り方の削除</h1>
<p>次の受け取り方を削除します。削除すると元に戻せません。カートで選べなくなります。{h(extra)}これまでの注文の記録は残り、受け取り方の名前もそのまま出ます。</p>
<p class="card">{h(m["name"])}</p>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-12--" + METHOD_EDIT[m["key"]])}"""

    notes = ["画面の型: 削除の確認", "注文は受け取り方の名前の写しを持つ（ENT-4）"]
    add("default", "手渡しの削除", admin_shell(body(METHODS["hand"]), notes, "送料の管理"))
    add("takkyu", "宅配便の削除（送料の表も消える）", admin_shell(body(METHODS["takkyu"]), notes, "送料の管理"))
    add("last", "最後の1つ", admin_shell(body(METHODS["takkyu"], last=True), notes + ["指摘 U-42 最後の1つを消すと買えない"], "送料の管理"))


def scr21():
    add = screen("SCR-21", "地域の削除の確認", "admin")
    z = ZONES[1]
    body = f"""<h1>地域の削除</h1>
<p>次の地域を削除します。削除すると元に戻せません。{h("・".join(z["prefs"]))}（{len(z["prefs"])}県）は、どの地域にも入らなくなり、ほかの地域に入れるまでお送りできません。送料の表から、この地域の行が消えます。</p>
<p class="card">{h(z["name"])}</p>
{confirm_actions("削除する", "削除せずに戻る", "#SCR-17--" + ZONE_KEY[z["name"]])}"""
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
.wf:target, .wf:has(:target), #top { display: block; }
html:has(.wf:not(#top):target, .wf:not(#top) :target) #top { display: none; }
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
/* 画面の設計で決めた見た目のうち、キットの style.css に無いもの（設計のデザインシステムで決める。上流へ返すもの） */
.wf-thumb { float: left; margin: 0 .6rem .3rem 0; }
.wf-nowrap { white-space: nowrap; }
.wf-cart-link { margin: .25rem 0 0; }
"""


def scope_ids(body, prefix):
    # 1枚の HTML に状態の節が並ぶので、節の中の id と参照を節ごとに分ける
    body = re.sub(r'\b(id|for|list)="([^"#]+)"', lambda m: f'{m.group(1)}="{prefix}-{m.group(2)}"', body)
    body = re.sub(r'\baria-describedby="([^"]+)"', lambda m: 'aria-describedby="' + " ".join(f"{prefix}-{x}" for x in m.group(1).split()) + '"', body)
    body = re.sub(r'\baria-labelledby="([^"]+)"', lambda m: f'aria-labelledby="{prefix}-{m.group(1)}"', body)
    body = re.sub(r'href="#@([^"]+)"', lambda m: f'href="#{prefix}-{m.group(1)}"', body)  # 画面の中のページ内のリンク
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
<!-- ワイヤー: 物販の機能。もとにした画面の設計: docs/plans/shop/screens.md（担当の案。レビューの反映の後）。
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
