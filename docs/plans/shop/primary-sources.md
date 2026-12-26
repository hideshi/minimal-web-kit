# 物販の機能の一次情報の記録

型: 一次情報の記録（hideshi/agent-skills `dev-statutory-grounding`・`dev-external-domain-survey`、`99e361c` の版）。工程 `primary-source` の成果物。取得日は、記していないものは 2026-12-19。

法的な判断はしない。規則と規約に書いてあることと、それがこの機能のどの判断を縛るかだけを書く。当てはまるか、足りるかの判断が要る所は [questions.md](questions.md) に問いとして返した。引用は原文のまま写し、省いた所は「（略）」と書いた。写した後に、取得した原文と機械的に照合した（照合の手順は末尾）。

## 対象と範囲

| 対象 | 種類 | 今回触れる範囲 | 範囲の外 |
|---|---|---|---|
| 特定商取引に関する法律（特商法）と、その施行令・施行規則・通達 | 公的な規則 | 通信販売の広告の表示、最終確認の画面の表示、承諾等の通知と電磁的方法での通知、通知への承諾 | 返品の特約の書き方の中身、定期購入、電話勧誘 |
| 消費税法 | 公的な規則 | 価格の表示（総額表示） | 税額の計算、インボイス |
| 所得税法・同施行規則、電子帳簿保存法、国税庁のタックスアンサー | 公的な規則 | 個人事業者の帳簿書類と電子取引の記録の保存の期間 | 法人、記帳の方法、青色申告特別控除の要件 |
| 個人情報の保護に関する法律（個人情報保護法） | 公的な規則 | 不要になった個人データの消去、外部への委託 | 安全管理措置の詳細、外国にある第三者への提供 |
| Stripe（Checkout Sessions、Webhook、冪等キー、回数の制限、API キー、領収メール、Link） | 外部のシステム | 決済の画面の作成（受け付ける支払い方法と Link の出し方を含む）、決済の通知の受け取りと署名の検証、届け先の読み取り、送り状 No. の書き込み | Payment Links、サブスクリプション、Connect、返金の API |
| Stripe の禁止・制限の業種の一覧 | 外部のサービスの利用規約・利用条件 | 物販の機能で売る商品の種類 | Stripe サービス契約の全文（読んでいない。PS-29） |
| Cloudflare Email Service（Email Sending の REST API） | 外部のシステムと利用条件 | 承諾等の通知を1通ずつ送る | Email Routing、Workers のバインディング、SMTP |
| Twilio SendGrid（v3 Mail Send） | 外部のシステムと利用条件 | 承諾等の通知を1通ずつ送る | マーケティングのメール、予約送信、統計 |
| Gmail の送信サーバー（`smtp.gmail.com`）とアプリパスワード | 外部のシステムと利用条件 | 承諾等の通知を1通ずつ送る | Gmail API、OAuth、Workspace の SMTP リレー |

未施行の改正: e-Gov 法令 API v2 の改正の一覧（`/api/2/law_revisions/{法令ID}`）で、未施行の版（UnEnforced）を取り、下の項目が引く条文を今の版と比べた（2026-12-19）。

- 特商法には 2027-07-22 施行の版がある。第11条・第12条の6・第13条は変わらない。
- 消費税法には 2027-01-01〜2030-06-19 施行の7つの版がある。第63条は変わらない。
- 個人情報保護法には 2027-01-17〜2028-12-23 施行の5つの版がある。第22条は変わらない。第27条は 2028-07-16 と 2028-12-23 の版で変わるが、ここで引く第5項第1号の文は変わらない。
- 所得税法の第148条、所得税法施行規則の第63条、電子帳簿保存法の第7条は、未施行の版でも変わらない。
- 特商法施行令と特商法施行規則には、未施行の版が無い。

## 項目

<!-- dev-artifact: 一次情報の項目 v2 -->
| 識別子 | 対象 | 出典（名、段、URL、版・施行日） | 引用 | 状態 |
|---|---|---|---|---|
| PS-1 | 特商法 | 特商法 第11条。段1（法律）。`https://laws.e-gov.go.jp/law/351AC0000000057`。版 `351AC0000000057_20260812_508AC0000000064`、施行日 2026-08-12 | 「販売業者又は役務提供事業者は、通信販売をする場合の商品若しくは特定権利の販売条件又は役務の提供条件について広告をするときは、主務省令で定めるところにより、当該広告に、当該商品若しくは当該権利又は当該役務に関する次の事項を表示しなければならない。」「一　商品若しくは権利の販売価格又は役務の対価（販売価格に商品の送料が含まれない場合には、販売価格及び商品の送料）」「二　商品若しくは権利の代金又は役務の対価の支払の時期及び方法」「三　商品の引渡時期若しくは権利の移転時期又は役務の提供時期」（略。第4号は申込みの期間、第5号は申込みの撤回又は解除、第6号は省令で定める事項） | 確認済み |
| PS-2 | 特商法 | 特商法 第12条の6 第1項。段・URL・版は PS-1 と同じ | 「（略）当該特定申込みに係る書面又は手続が表示される映像面に、次に掲げる事項を表示しなければならない。」「一　当該売買契約に基づいて販売する商品若しくは特定権利又は当該役務提供契約に基づいて提供する役務の分量」「二　当該売買契約又は当該役務提供契約に係る第十一条第一号から第五号までに掲げる事項」 | 確認済み |
| PS-3 | 特商法 | 特商法 第12条の6 第2項。段・URL・版は PS-1 と同じ | 「一　当該書面の送付又は当該手続に従つた情報の送信が通信販売に係る売買契約又は役務提供契約の申込みとなることにつき、人を誤認させるような表示」「二　前項各号に掲げる事項につき、人を誤認させるような表示」（略。柱書は「次に掲げる表示をしてはならない」） | 確認済み |
| PS-4 | 特商法 | 特商法 第13条 第1項。段・URL・版は PS-1 と同じ | 「（略）当該商品若しくは当該権利の代金又は当該役務の対価の全部又は一部を受領したときは、遅滞なく、主務省令で定めるところにより、その申込みを承諾する旨又は承諾しない旨（略）その他の主務省令で定める事項をその者に書面により通知しなければならない。」「ただし、当該商品若しくは当該権利の代金又は当該役務の対価の全部又は一部を受領した後遅滞なく当該商品を送付し、若しくは当該権利を移転し、又は当該役務を提供したときは、この限りでない。」 | 確認済み |
| PS-5 | 特商法 | 特商法 第13条 第2項。段・URL・版は PS-1 と同じ | 「販売業者又は役務提供事業者は、前項の規定による書面による通知に代えて、政令で定めるところにより、当該申込みをした者の承諾を得て、当該書面に記載すべき事項を電磁的方法により提供することができる。」 | 確認済み |
| PS-6 | 特商法 | 特商法施行令 第8条。段1（政令）。`https://laws.e-gov.go.jp/law/351CO0000000295`。版 `351CO0000000295_20260601_508CO0000000173`、施行日 2026-06-01 | 「法第十三条第二項の規定による承諾は、販売業者又は役務提供事業者が、主務省令で定めるところにより、あらかじめ、当該承諾に係る申込みをした者に対し同項の規定による電磁的方法による提供に用いる電磁的方法の種類及び内容を示した上で、当該申込みをした者から書面等によつて得るものとする。」「販売業者又は役務提供事業者は、前項の承諾を得た場合であつても、当該承諾に係る申込みをした者から書面等により法第十三条第二項の規定による電磁的方法による提供を受けない旨の申出があつたときは、当該電磁的方法による提供をしてはならない。」 | 確認済み |
| PS-7 | 特商法 | 特商法施行規則 第37条。段1（省令）。`https://laws.e-gov.go.jp/law/351M50000400089`。版 `351M50000400089_20260521_508M60000402002`、施行日 2026-05-21 | 「一　申込みを承諾する旨又は承諾しない旨（略）」「二　販売業者又は役務提供事業者の氏名又は名称、住所及び電話番号」「三　受領した金銭の額及びそれ以前に受領した金銭があるときはその合計額」「四　当該金銭を受領した年月日」「五　申込みを受けた商品名及びその数量又は権利若しくは役務の種類」「六　申込みを承諾するときは、その商品の引渡時期若しくは権利の移転時期又は役務の提供時期」 | 確認済み |
| PS-8 | 特商法 | 特商法施行規則 第38条。段・URL・版は PS-7 と同じ | 「一　申込みを承諾しない旨を通知するときは、既に受領している金銭を直ちに返還する旨及びその方法を記載すること。」「二　商品の引渡時期若しくは権利の移転時期又は役務の提供時期は期間又は期限をもつて表示すること。」 | 確認済み |
| PS-9 | 特商法 | 特商法施行規則 第39条 第2項・第3項。段・URL・版は PS-7 と同じ | 「一　前項第一号イ又はロに掲げる方法にあつては、申込みをした者がファイルへの記録を出力することによる書面を作成することができるものであること。」「販売業者又は役務提供事業者は、第一項に掲げる方法により法第十三条第一項本文の規定による書面による通知に代えて当該通知すべき事項を提供するときは、申込みをした者が当該事項を明瞭に読むことができるように表示しなければならない。」 | 確認済み |
| PS-10 | 特商法 | 特商法施行規則 第40条。段・URL・版は PS-7 と同じ | 「令第八条第一項の規定により示すべき方法の種類及び内容は、次に掲げる事項とする。」「一　前条第一項に規定する方法のうち販売業者又は役務提供事業者が使用するもの」「二　ファイルへの記録の方式」 | 確認済み |
| PS-11 | 特商法 | 特商法施行規則 第41条。段・URL・版は PS-7 と同じ | 「ロ　販売業者又は役務提供事業者の使用に係る電子計算機に備えられたファイルに記録された第四十条に掲げる電磁的方法の種類及び内容を電気通信回線を通じて申込みをした者の閲覧に供し、当該電子計算機に備えられたファイルに承諾等をする旨を記録する方法」「前項に掲げる方法は、販売業者又は役務提供事業者がファイルへの記録を出力することにより書面を作成できるものでなければならない。」 | 確認済み |
| PS-12 | 特商法 | 消費者庁次長・経済産業省大臣官房商務・サービス審議官「特定商取引に関する法律等の施行について」（令和6年11月19日）第2章第3節8(1)。段2（通達）。`https://www.no-trouble.caa.go.jp/pdf/20241119la02_00.pdf`。版は令和6年11月19日（同日から運用） | 「法第１３条第１項において「遅滞なく」とは、取引実態から１週間程度と考えられる。」 | 確認済み |
| PS-13 | 特商法 | 同 第2章第3節8(3)。段・URL・版は PS-12 と同じ | 「クレジットカードが利用される場合においては、（略）クレジットカードの利用による立替払に伴う購入者の銀行口座からの金銭の引落しが商品の引渡し若しくは当該権利の移転又は当該役務の提供前に行われることが明らかな場合において、クレジット会社が購入者等の銀行口座から金銭を引き落としたときは、と解して同項を運用されたい。」 | 確認済み |
| PS-14 | 消費税法 | 消費税法 第63条。段1（法律）。`https://laws.e-gov.go.jp/law/363AC0000000108`。版 `363AC0000000108_20261218_508AC0000000102`、施行日 2026-12-18 | 「事業者（第九条第一項本文の規定により消費税を納める義務が免除される事業者を除く。）は、不特定かつ多数の者に課税資産の譲渡等（略）を行う場合（略）において、あらかじめ課税資産の譲渡等に係る資産又は役務の価格を表示するときは、当該資産又は役務に係る消費税額及び地方消費税額の合計額に相当する額を含めた価格を表示しなければならない。」 | 確認済み |
| PS-15 | 帳簿の保存 | 所得税法施行規則 第63条 第1項・第4項（根拠の法律は所得税法 第148条 第1項）。段1（省令・法律）。`https://laws.e-gov.go.jp/law/340M50000040011`、`https://laws.e-gov.go.jp/law/340AC0000000033`。版 `340M50000040011_20261211_508M60000040017`（施行日 2026-12-11）、`340AC0000000033_20261201_508AC0000000012`（施行日 2026-12-01） | 「第六十条第一項（決算）に規定する青色申告者は、次に掲げる帳簿及び書類を整理し、起算日から七年間（第三号に掲げる書類のうち、現金預金取引等関係書類に該当する書類以外のものにあつては、五年間）、（略）保存しなければならない。」（略。保存の場所の定め）「第一項及び第二項に規定する起算日とは、帳簿についてはその閉鎖の日の属する年の翌年三月十五日の翌日をいい、書類についてはその作成又は受領の日の属する年の翌年三月十五日の翌日をいう。」 | 確認済み |
| PS-16 | 帳簿の保存 | 国税庁 タックスアンサー No.2080「白色申告者の記帳・帳簿等保存制度」（令和8年4月1日現在法令等）。段2（官庁の手引き）。`https://www.nta.go.jp/taxes/shiraberu/taxanswer/shotoku/2080.htm` | 「上記(1)イに該当する方は、帳簿や書類を5年間（記帳制度適用者が記帳制度に基づいて作成した帳簿については7年間）、その方の住所地や事業所などの所在地に整理して保存する必要があります。」 | 確認済み |
| PS-17 | 帳簿の保存 | 電子計算機を使用して作成する国税関係帳簿書類の保存方法等の特例に関する法律（電子帳簿保存法） 第7条。段1（法律）。`https://laws.e-gov.go.jp/law/410AC0000000025`。版 `410AC0000000025_20250401_507AC0000000013`、施行日 2025-04-01 | 「所得税（源泉徴収に係る所得税を除く。）及び法人税に係る保存義務者は、電子取引を行った場合には、財務省令で定めるところにより、当該電子取引の取引情報に係る電磁的記録を保存しなければならない。」 | 確認済み |
| PS-18 | 個人情報保護法 | 個人情報保護法 第22条。段1（法律）。`https://laws.e-gov.go.jp/law/415AC0000000057`。版 `415AC0000000057_20261102_508AC0000000062`、施行日 2026-11-02 | 「個人情報取扱事業者は、利用目的の達成に必要な範囲内において、個人データを正確かつ最新の内容に保つとともに、利用する必要がなくなったときは、当該個人データを遅滞なく消去するよう努めなければならない。」 | 確認済み |
| PS-19 | 個人情報保護法 | 同 第27条 第5項 第1号。段・URL・版は PS-18 と同じ | 「次に掲げる場合において、当該個人データの提供を受ける者は、前各項の規定の適用については、第三者に該当しないものとする。」「一　個人情報取扱事業者が利用目的の達成に必要な範囲内において個人データの取扱いの全部又は一部を委託することに伴って当該個人データが提供される場合」 | 確認済み |
| PS-20 | Stripe | Stripe API の OpenAPI 仕様（`stripe/openapi` の `spec3.json`）の `POST /v1/checkout/sessions`。`https://raw.githubusercontent.com/stripe/openapi/master/openapi/spec3.json`。版 `2026-09-30.endive` | `line_items`: 「For `payment` mode, there is a maximum of 100 line items」。`shipping_options`: 「The shipping rate options to apply to this Session. Up to a maximum of 5.」。`expires_at`: 「It can be anywhere from 30 minutes to 24 hours after Checkout Session creation. By default, this value is 24 hours from creation.」。`ui_mode`: 「The UI mode of the Session. Defaults to `hosted_page`.」。`phone_number_collection`: 「Controls phone number collection settings for the session.」。`shipping_address_collection.allowed_countries` の値に `JP` がある。`line_items[].price_data` の項目は `currency`、`product`、`product_data`、`recurring`、`tax_behavior`、`unit_amount`、`unit_amount_decimal` | 確認済み |
| PS-21 | Stripe | 同仕様の `checkout.session` オブジェクトと、Webhook の宛先で選べる出来事。URL・版は PS-20 と同じ | オブジェクトに `customer_details`、`collected_information`、`payment_intent`、`payment_status`、`status`、`url`、`expires_at` がある。出来事に `checkout.session.completed`、`checkout.session.expired`、`checkout.session.async_payment_succeeded`、`checkout.session.async_payment_failed` がある | 確認済み |
| PS-22 | Stripe | 同仕様の `POST /v1/payment_intents/{intent}` の `shipping`。URL・版は PS-20 と同じ | `shipping` に `carrier`（maxLength 5000）と `tracking_number`（maxLength 5000）がある | 確認済み |
| PS-23 | Stripe | Stripe Docs「Idempotent requests」。`https://docs.stripe.com/api/idempotent_requests` | 「For API v1, Stripe automatically removes keys after they’re at least 24 hours old.」「Idempotency keys are up to 255 characters long.」「The idempotency layer compares incoming parameters to those of the original request and errors if they’re not the same to prevent accidental misuse.」「For API v1, all `POST` requests accept idempotency keys.」 | 確認済み |
| PS-24 | Stripe | Stripe Docs「Receive Stripe events in your webhook endpoint」の署名の検証。`https://docs.stripe.com/webhooks` | 「The `signed_payload` string is created by concatenating:」（略。タイムスタンプ、`.`、受け取ったままの本文）「Compute an HMAC with the SHA-256 hash function. Use an active endpoint signing secret as the key, and use the `signed_payload` string as the message.」「Use a constant-time string comparison to compare the expected signature to every `v1` signature in the header.」「Our libraries have a default tolerance of 5 minutes between the timestamp and the current time.」 | 確認済み |
| PS-25 | Stripe | 同ページの再送と重複。URL は PS-24 と同じ | 「Stripe attempts to deliver events to your destination for up to three days with an exponential back off in live mode.」「Webhook endpoints might occasionally receive the same event more than once.」「Make sure that your event destination isn’t dependent on receiving events in a specific order.」 | 確認済み |
| PS-26 | Stripe | Stripe Docs「Rate limits」。`https://docs.stripe.com/rate-limits` | 「If you exceed the limits, you get `429 Too Many Requests` HTTP status responses.」。表に、全体の上限は本番で「100 requests per second」、個々の API は「25 requests per second」 | 確認済み |
| PS-27 | Stripe | Stripe Docs「API keys」。`https://docs.stripe.com/keys` | 「Full-access keys start with `sk_` and keys with limited permissions start with `rk_`. Grant only the permissions your integration needs.」 | 確認済み |
| PS-28 | Stripe | Stripe Docs「Receipts」。`https://docs.stripe.com/receipts` | 「For Checkout Sessions, set payment_intent_data.receipt_email.」（リンクの URL は略）「The payment is in live mode. Test payments don’t trigger automatic receipt emails（略）」。領収メールに特商法施行規則第37条の事項（承諾の旨、引渡時期など）を載せられるかは、このページに書かれていない | 未確認 |
| PS-29 | Stripe の利用条件 | Stripe「Prohibited and Restricted Businesses」（Last updated: 2026-09-22）。`https://stripe.com/legal/restricted-businesses` | 禁止に「Illegal weapons and accessories」「Improperly marked replicas of modern firearms, including toys」。制限（要相談）に「Legal firearms and other weapons」「Other weapons not listed above (e.g., stun guns, swords not meant as replicas, pepper spray, machetes)」。Stripe サービス契約の本文は読んでいない | 未確認 |
| PS-30 | Cloudflare Email Service | Cloudflare Docs「REST API」（Email Sending）。`https://developers.cloudflare.com/email-service/api/send-emails/rest-api/` | 「The REST API allows you to send emails from any application using a standard HTTP request to `POST /accounts/{account_id}/email/sending/send`.」「Authenticate with a Cloudflare API token that has permission to send emails.」（リンクの URL は略）「An HTTP `200` response means Email Sending accepted the request. It does not guarantee delivery to the recipient.」。エラーの表に 409（`sending_not_ready`、後で再試行）、429（`throttled`）、500、503 と、400・401・403 の各コード。応答の `result` の欄に「`permanent_bounces` - Email addresses that permanently bounced」「`suppressed_recipients` - Email addresses dropped because they are on the suppression list」（リンクは略。2026-12-22 に読み直して足した） | 確認済み |
| PS-31 | Cloudflare Email Service | Cloudflare Docs「Limits」。`https://developers.cloudflare.com/email-service/platform/limits/` | 「**Workers Paid plan, with a sending domain**: Any recipient.」「**Workers Free plan, with a sending domain**: Only verified destination addresses in your account.」（リンクは略）「New accounts start with a conservative daily quota and scale up over time based on your sending behavior, deliverability rates, and account standing.」。1日の上限に達したときの REST API の応答は HTTP `429` | 確認済み |
| PS-32 | Cloudflare Email Service | Cloudflare Docs「Pricing」。`https://developers.cloudflare.com/email-service/platform/pricing/` | 表の Workers Paid の送信: 「3,000 included per month, then $0.35 per 1,000 emails」。Workers Free の送信: 「Free, to verified destination addresses only」 | 確認済み |
| PS-33 | Cloudflare Email Service | Cloudflare Docs「Changelog」（Email Service、2026-04-16 の項。ページの更新日 2026-10-15）。`https://developers.cloudflare.com/email-service/platform/changelog/` | 「**Email Sending now in public beta**」。一般提供（GA）の告知は変更履歴に見当たらない（無いことの確認ではない） | 確認済み |
| PS-34 | Cloudflare の利用条件 | Cloudflare Docs「FAQ」（Email Service）。`https://developers.cloudflare.com/email-service/reference/faq/` | 「Can I use Email Service for marketing emails?」「No. Email Service supports transactional email only.」。Cloudflare の製品ごとの利用規約（Service-Specific Terms）の本文は読んでいない | 確認済み |
| PS-35 | SendGrid | Twilio SendGrid Docs「Send email with Twilio SendGrid」（v3 Mail Send）。`https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send` | 「POST /v3/mail/send」「Base url: https://api.sendgrid.com ( for global users and subusers )」「Base url: https://api.eu.sendgrid.com ( for EU regional subusers )」。ヘッダー `Authorization` の既定 「Bearer <<YOUR_API_KEY_HERE>>」。応答の一覧に 202（Accepted）、400、401、403、404、405、413、500 | 確認済み |
| PS-36 | SendGrid | Twilio SendGrid Docs「Rate Limits」。`https://www.twilio.com/docs/sendgrid/api-reference/how-to-use-the-sendgrid-v3-api/rate-limits` | 「If you exceed that limit, the API returns an HTTP 429 (Too Many Requests) status code.」。応答に `X-RateLimit-Limit`・`X-RateLimit-Remaining`・`X-RateLimit-Reset` が付く。Mail Send の上限の値は、このページに書かれていない | 確認済み |
| PS-37 | SendGrid の利用条件 | Twilio「Acceptable Use Policy」。`https://www.twilio.com/legal/aup`。版（改定の日）はページから読めなかった | 「（略）including any of the foregoing that require (a) consent be obtained prior to transmitting, recording, collecting, or monitoring data or communications or (b) compliance with opt-out requests for any data or communications.」。SendGrid の料金とプランは読んでいない | 未確認 |
| PS-38 | Stripe | 同仕様の `POST /v1/checkout/sessions/{session}/expire`（Expire a Checkout Session）。URL・版は PS-20 と同じ。取得日 2026-12-19 | 「A Checkout Session can be expired when it is in one of these statuses: <code>open</code>」「After it expires, a customer can’t complete a Checkout Session and customers loading the Checkout Session see a message saying the Checkout Session is expired.」 | 確認済み |
| PS-39 | Stripe | 同仕様の `POST /v1/checkout/sessions` の `allowed_payment_method_types` と `wallet_options`。URL・版は PS-20 と同じ。取得日 2026-12-20 | `allowed_payment_method_types`: 「A list of the types of payment methods (e.g., `card`) this Checkout Session can accept.」「Unlike `payment_method_types`, this acts as a filter on the dynamically computed set of eligible payment methods rather than an explicit static list.」。`wallet_options` の `link` の `display` の値は `auto` と `never` | 確認済み |
| PS-40 | Stripe | Stripe Docs「Link with Checkout」。`https://docs.stripe.com/payments/link/checkout-link`。取得日 2026-12-20 | 「Checkout supports Link with no additional fees, and the same pricing applies as for other card payments.」（リンクの URL は略）「Restricting payment method types doesn’t disable Link on its own. When a Checkout Session accepts cards, Checkout can offer Link to save and autofill card details, even if `allowed_payment_method_types` lists only `card`.」「To hide Link for one Checkout Session without changing your Dashboard settings, set wallet_options.link.display to `never` when you create the Checkout Session.」（リンクの URL は略） | 確認済み |
| PS-41 | Stripe | Stripe Docs「Link in different payment integrations」。`https://docs.stripe.com/payments/link/link-payment-integrations`。取得日 2026-12-20 | 「All Link transactions confirm immediately, and successful payments settle to your Stripe balance on the same timeline as card payments, regardless of the payment method that funds the payment.」「To include Link in a card integration, pass `card` in the `allowed_payment_method_types` parameter.」「Passing `link` in the `allowed_payment_method_types` parameter always treats Link as a payment method, even if you also pass `card`.」 | 確認済み |
| PS-42 | Stripe | Stripe Docs「Payment method support」の決済手段の表の Link の行。`https://docs.stripe.com/payments/payment-methods/payment-method-support`。取得日 2026-12-20 | Link の行の事業者の所在の欄に「JP」がある。お客さんの所在の欄は「Most locations」。Link の銀行払い（Instant Bank Payments）と Klarna の資料には「Available in: US」とある。日本の買い手に出る画面と、Link のプライバシーポリシーの本文は読んでいない（`link.com` は取得できなかった） | 確認済み |
| PS-43 | Stripe | Stripe Docs「Manage default payment methods in the Dashboard」。`https://docs.stripe.com/upgrades/manage-payment-methods`。取得日 2026-12-20 | 「By default, Stripe enables cards and other common payment methods.」。Link がアカウントの作成の時から有効かは、このページに書かれていない | 確認済み |
| PS-44 | Stripe のプライバシーポリシー | Stripe「Privacy Policy」（Last updated: November 20, 2026）。`https://stripe.com/privacy`。取得日 2026-12-20。地域ごとの版の違いは確かめていない | 「For example, Stripe may use cookies and similar technologies or the data you provide to our Business Users (such as when you input your email address on a Business User’s website) to recognize you and help you use Link when visiting our Business User’s website.」「Where permitted by applicable law, and where required with your consent or other notice requirements, we may use your Transaction Data with your Link account (where one is available) to derive insights, personalize offers and communications, and make them available to Business Users. You may opt-out by managing applicable data-sharing and advertising preferences through your Link Settings.」 | 確認済み |
| PS-45 | Stripe | Stripe API Reference「Create a Checkout Session」の `custom_text` の `submit` の `message`。`https://docs.stripe.com/api/checkout/sessions/create`。取得日 2026-12-21 | 「Text can be up to 1200 characters in length.」 | 確認済み |
| PS-46 | Stripe | Stripe Docs「Supported currencies」の「Minimum and maximum charge amounts」。`https://docs.stripe.com/currencies`。取得日 2026-12-21 | 「Stripe enforces a minimum payment amount for all charges to make sure the Stripe fee doesn’t exceed your charge.」「The minimum amount you can charge depends on the payout bank account settlement currency.」最低額の表に「50 JPY」 | 確認済み |
| PS-47 | Stripe | Stripe の OpenAPI の仕様（`https://github.com/stripe/openapi` の `spec3.json`。版 `2026-09-30.endive`）の `checkout.session`。取得日 2026-12-21 | `collected_information`・`shipping_details`・`address.state` はどの段も null がありうる。最上位の `shipping_details` は無い。`state` の説明は ISO 3166-2 に触れるだけで、日本の都道府県の書き方は書かれていない。`payment_status` は `paid`・`unpaid`・`no_payment_required`、`payment_intent` は展開しなければ文字列の識別子か null | 確認済み（日本の `state` の書き方は未確認） |
| PS-48 | Stripe | Stripe Docs「API keys」の「Access policies」。`https://docs.stripe.com/keys`。取得日 2026-12-24 | 「Configure access policies on all live-mode keys.」「If someone attempts a request using a key they can’t access, Stripe blocks the request and notifies you.」種類は IP addresses（IPv4 か CIDR）と Advanced（ASN、国、遮る出どころ） | 確認済み |
| PS-49 | Stripe | Stripe の API の `POST /v1/checkout/sessions` の `adaptive_pricing.enabled`（Stripe の MCP で読んだ）と、Stripe Docs「Adaptive Pricing」。`https://docs.stripe.com/payments/currencies/localize-prices/adaptive-pricing`。取得日 2026-12-24 | 「Defaults to your dashboard setting」「Your customers pay: 2–4%」API が返す決済の画面の通貨は、作ったときの通貨のまま | 確認済み |
| PS-50 | Gmail | Google for Developers「IMAP, POP, and SMTP for Gmail」。`https://developers.google.com/workspace/gmail/imap/imap-smtp`。Google Workspace Help「Send email from a printer, scanner, or app」。`https://knowledge.workspace.google.com/admin/gmail/send-email-from-a-printer-scanner-or-app`。取得日 2026-12-26（要約で読んだ） | 送信サーバーは `smtp.gmail.com`。465番は最初から TLS、587番は STARTTLS。利用者名は完全なメールアドレス、2段階認証が有効ならパスワードはアプリパスワード。Workspace のアカウントの上限は1日2,000通 | 確認済み |
| PS-51 | Google アカウント | Google Account Help「Sign in with app passwords」。`https://support.google.com/accounts/answer/185833`。取得日 2026-12-26（要約で読んだ） | 16桁の値。2段階認証が要る。セキュリティキーだけの2段階認証、会社や学校などのアカウント、高度な保護機能のアカウントでは、選べないことがある。アカウントのパスワードを変えると全部取り消される。「aren't recommended and are unnecessary in most cases」 | 確認済み |
| PS-52 | Gmail | Gmail Help「Limits for sending & getting mail」。`https://support.google.com/mail/answer/22839`。取得日 2026-12-26（要約で読んだ） | 「more than 500 emails sent in a day」で送れなくなり、「within 1 to 24 hours」で戻る | 確認済み |
| PS-53 | Gmail | Google Workspace Help「Gmail SMTP errors and codes」（Last updated: 2026-12-03）。`https://knowledge.workspace.google.com/admin/support/troubleshooting/gmail-smtp-errors-and-codes`。取得日 2026-12-26（要約で読んだ） | 535「Username and Password not accepted.」、534「Application-specific password required.」、530「Authentication required.」、454 4.7.0「Too many sign-in attempts, try again later.」、550 5.4.5「Daily user sending limit exceeded.」、421 4.7.0・4.7.28、450 4.2.1、452 4.2.2、550 5.1.1、550 5.2.1、552 5.2.2、553 5.1.2・5.1.3 | 確認済み |
| PS-54 | Gmail | 公式の文書では見つけられなかった（取得日 2026-12-26） | SMTP で送ったメールの写しが、差出人のアカウントの「送信済みメール」に残ること | 未確認（人が本物の Gmail で確かめる。[real-service-check.md](real-service-check.md) の B） |

## 抽出と縛る判断

| 識別子 | 抽出したもの | どの判断を縛るか | 再調査のきっかけ |
|---|---|---|---|
| PS-1 | 広告に表示する事項: 価格（送料を含まないなら送料も）、支払いの時期と方法、引渡時期、申込みの期間、申込みの撤回・解除 | 公開の画面（項目の詳細・カート）に出す情報（AC-1、AC-14、AC-46）。特定商取引法に基づく表記のページの中身は運用サイトで書く（キットの範囲外） | 特商法の改正の公布 |
| PS-2 | 最終確認の画面に表示する事項: 分量と、PS-1 の第1号〜第5号 | AC-30 の中身。分量・価格・送料・支払いの時期と方法・引渡時期・申込みの期間・撤回や解除を、支払いのボタンのある画面か、その前の画面のどこに出すか（Stripe の決済の画面に何を出せるかは設計で決める。PS-20 の `custom_text`） | 同上 |
| PS-3 | 申込みになることと、表示した事項を誤認させる表示の禁止 | カートの画面と Stripe の決済の画面の文言（設計の文面の観点） | 同上 |
| PS-4 | 代金を受け取ったら、遅滞なく承諾等の通知を書面で出す。受け取った後に遅滞なく発送すれば要らない | REQ-11 の送る範囲の設定（「受注生産だけ」と「全注文」）。受注生産の項目を含む注文で通知を送る根拠。当てはまるかの判断は運営者（Q-12） | 同上 |
| PS-5 | 書面に代えて電磁的方法で出すには、申込みをした者の承諾が要る | AC-47（同意の欄）。同意の無い注文でメールを送らない | 同上 |
| PS-6 | 承諾は、使う方法の種類と内容をあらかじめ示した上で、書面等で得る。受けない旨の申出があれば電磁的方法で出してはならない | 同意の欄に出す説明（PS-10 の2つ）。同意の有無を注文に残す（承認境界2）。申出を受けたときの扱い（運営者が書面で送る運用。Q-13） | 同上 |
| PS-7 | 通知の事項: 承諾の旨、販売業者の氏名又は名称・住所・電話番号、受け取った額と合計、受け取った日、商品名と数量、引渡時期 | AC-48 の文面の欄。販売業者の名称・住所・電話番号を設定で持つ（新しい設定の項目。設計で決める） | 特商法施行規則の改正の公布 |
| PS-8 | 承諾しないときは返還の旨と方法を書く。引渡時期は期間か期限で書く | 項目の「発送までの目安」の書き方（AC-46。例「入金から3週間以内」）。サイトは「承諾しない」通知を送らない（承諾しない注文は運営者が Stripe で返金し、自分で知らせる運用。Q-13） | 同上 |
| PS-9 | 電磁的方法は、受け取った人が出力して書面にできること、明瞭に読めるように表示すること | メールの形式（本文をテキストで送る。添付や外部の画像に頼らない） | 同上 |
| PS-10 | 示す種類と内容: 使う方法（例: 電子メールで送信）、ファイルへの記録の方式（例: テキスト形式） | 同意の欄の説明の文（AC-47） | 同上 |
| PS-11 | 承諾は、示した種類と内容を閲覧させ、承諾する旨を記録する方法で取れる。記録は出力して書面にできること | 同意の有無と同意した時刻を注文に残す（承認境界2）。管理画面の注文の詳細で見られる | 同上 |
| PS-12 | 「遅滞なく」は1週間程度 | 送る範囲「受注生産だけ」の既定の値の説明（発送が1週間程度を超える項目に受注生産の印を付ける、と管理画面で案内する。当てはめは運営者） | 通達の改正・廃止 |
| PS-13 | カードのときは、引渡しより前に口座から引き落とされることが明らかな場合に、引き落とした時に当てはめる | 同上。当てはまるかの判断は運営者（Q-12） | 同上 |
| PS-14 | 消費税を納める義務のある事業者は、税込の総額を表示する（免税事業者を除く） | 価格を税込で持ち「¥5,000（税込）」と出す（AC-1）。免税事業者のサイトの表示は運営者が文言を選ぶ（「（税込）」を出さない設定を作るかは設計で決める） | 消費税法の改正の公布 |
| PS-15 | 青色申告者の帳簿と書類は、起算日から7年（現金預金取引等関係書類以外の書類は5年）。起算日は翌年3月15日の翌日 | REQ-12 の保持の日数の設定の説明（キットは日数の既定を持たず、既定は「自動で消さない」）。注文の記録が帳簿書類に当たるかは運営者が確かめる | 所得税法施行規則の改正の公布 |
| PS-16 | 白色申告者は、書類5年、記帳制度に基づく帳簿7年 | 同上 | タックスアンサーの更新 |
| PS-17 | 電子取引の取引情報は電磁的記録で保存する | 同上。Stripe の決済の記録と注文の記録のどちらを保存の対象にするかは運営者が決める（キットは判断しない） | 電子帳簿保存法の改正の公布 |
| PS-18 | 個人データは、使う必要がなくなったら遅滞なく消すよう努める | 届け先の氏名・住所・連絡先をサイトに保存しない設計（AC-42）。メールアドレスは送信の後に捨てる | 個人情報保護法の改正の公布 |
| PS-19 | 利用目的の範囲で取扱いを委託して渡すときは、第三者への提供に当たらない | メールアドレスと通知の中身を送信サービス（Cloudflare・SendGrid・Gmail）へ渡すこと、プライバシーポリシーの記載（AC-45）。委託に当たるかの当てはめは運営者 | 同上 |
| PS-20 | 明細は100行まで。送料の選択肢は5つまで。決済の画面の期限は30分〜24時間（既定24時間）。既定の画面は Stripe の画面（`hosted_page`）。日本の住所を集められる。電話番号を集められる。価格をその場で渡せる（`price_data`） | カートの行の上限（商品の数×3 では100を超えない。設計で上限を確かめる）。送料は計算した1つだけを渡す。注文の期限切れ（AC-35）。電話番号を取る（Q-5） | Stripe API の版の更新、半年ごと |
| PS-21 | 決済の画面から届け先と連絡先を読める。完了・期限切れ・後から確定する支払いの出来事がある | 注文の状態の遷移と通知の受け口（AC-31、AC-35）。届け先は開いたときに読む（AC-38、AC-40）。後から確定する支払いはカードだけにして扱わない（やらないこと） | 同上 |
| PS-22 | 支払いに運送会社と送り状 No. を書き込める | 送り状 No. を Stripe にも書くか（設計で決める。書くなら外部通信が増える） | 同上 |
| PS-23 | 冪等キーは24時間以上たつと消える。255文字まで。同じキーで違う値を送るとエラー。個人の情報をキーに使わない（原文: 「Avoid using sensitive data」） | 決済へ進む要求の二重送信の防ぎ方（キーをカートの中身から作るか、注文ごとに作るか。設計の外部連携の観点） | Stripe の文書の更新 |
| PS-24 | 署名は「タイムスタンプ.本文」の HMAC-SHA256。定数時間で比べる。ライブラリの既定の許容は5分 | Webhook の受け口の検証（AC-32）。標準ライブラリの `crypto/hmac` と `crypto/sha256` で作る（go.mod を変えない） | 同上 |
| PS-25 | 本番では最大3日、間隔をあけて再送する。同じ出来事が2回以上届くことがある。順番は保証されない | 出来事の識別子で二重の処理を防ぐ（AC-33、AC-49）。順番に頼らない状態の遷移 | 同上 |
| PS-26 | 超えると 429。本番の全体の上限 100 回/秒、個々の API 25 回/秒 | 再試行の設計（429 は時間をおいて再試行） | 同上 |
| PS-27 | 権限を絞った鍵（`rk_`）を作れる | REQ-9 の鍵の説明（制限付きの鍵を勧め、要る権限を本番の手順書に書く） | 同上 |
| PS-28 | Checkout では領収メールの宛先を設定でき、本番の支払いで自動の領収メールが出る | 承諾等の通知を Stripe の領収メールで代えられるかは未確認のため、サイトから送る方針（Q-1）を変えない | 同上 |
| PS-29 | 武器の類いは、違法なものは禁止、合法なものも制限（要相談） | 運用サイトで売る商品（Jugger の競技用の用具）がこの区分に当たるかは運営者が Stripe に確かめる（Q-14）。キットの機能の設計は縛らない | 一覧の更新（Last updated の日付）、売る商品の追加 |
| PS-30 | 任意のサーバーから REST API で送れる。API トークンで認証。200 は受け付けで、届いたことではない。409・429・5xx は後で再試行、400・401・403 は確定した拒否 | `internal/mail` の Cloudflare の送り方。エラーの分類（AC-50 の一時的な失敗と恒久的な失敗） | Email Service の変更履歴、半年ごと |
| PS-31 | お客さんに送るには Workers Paid と送信用ドメインが要る。1日の上限は実績で増え、超えると 429 | 運用の手順書（本番の手順で、プランとドメインの登録を確かめる）。429 を一時的な失敗として扱う | 同上 |
| PS-32 | Workers Paid で月3,000通まで込み、以降1,000通あたり $0.35 | 運営者の費用（キットの設計は縛らない） | 同上 |
| PS-33 | Email Sending は 2026-04-16 から public beta。GA の告知は見当たらない | README とデプロイの手順書に、ベータであることを書く。送信サービスを選べる作り（Q-10）で、ほかのサービスへ替えられるようにする | 同上 |
| PS-34 | 取引のメール（transactional）だけに使える。マーケティングのメールには使えない | 承諾等の通知は取引のメールとして送る。販促のメールは作らない（やらないこと） | 同上 |
| PS-35 | `POST /v3/mail/send` に API キーを Bearer で送る。成功は 202。EU の地域のサブユーザーは別のベースURL | `internal/mail` の SendGrid の送り方。ベースURLを設定で選べるようにするか（設計で決める） | SendGrid の文書の更新、半年ごと |
| PS-36 | 上限を超えると 429。残りの回数と戻る時刻がヘッダーで分かる | 429 を一時的な失敗として扱い、`X-RateLimit-Reset` を待ちの目安にする | 同上 |
| PS-37 | 送る前に同意が要る法令や、配信の停止の求めに従うことを求める | 承諾等の通知はお客さんの同意を取って送る（PS-5・PS-6 と合う）。料金とプランは運営者が確かめる | AUP の改定、SendGrid のプランの変更 |
| PS-38 | 開いている（`open`）決済の画面は、サイトから終わらせられる。終わった画面ではお客さんは支払えない | 決済へ進むを2回押した・戻って押し直したときに、前の決済の画面を終わらせてから新しく作る（SHOP-INV-55、AC-61）。`open` でない（支払い済みなど）ときは終わらせられない | Stripe API の版の更新、半年ごと |
| PS-39 | 決済の画面の作成で、受け付ける支払い方法を絞れる（Stripe の管理画面で有効なものの中から）。Link を出すかを1回ごとに `never` で止められる | 支払い方法を `card` だけに明示し、Link は既定で止める（SHOP-INV-67、AC-79） | Stripe API の版の更新、半年ごと |
| PS-40 | カードを受け付けると、支払い方法をカードだけにしても Link が出うる。止めるのは管理画面か1回ごとの指定。手数料は増えない | Link を出すかを Stripe の管理画面に任せず、サイトの設定で決める（SHOP-INV-67、Q-28） | Link の資料の更新、半年ごと |
| PS-41 | Link の取引はすぐに確定する。`card` だけを渡すと、Link で払ってもカードの支払いとして届く。`link` を渡すと別の型になる | Link を有効にしても、支払い完了の通知で注文を確定する作りのまま（後から確定する支払いにならない）。`link` は渡さない | 同上 |
| PS-42 | 日本の事業者で Link を使える。Link の銀行払いと後払いは米国だけ | キットの既定（止める）と、有効にしたときの手順書の前提。日本の買い手に出る画面は運営者がテスト環境で確かめる | 同上 |
| PS-43 | Stripe の管理画面では、カードのほかの一般的な支払い方法も既定で有効になる | 支払い方法を明示し、管理画面の設定（コンビニ払いなど後から確定する支払い）に任せない（SHOP-INV-67） | 同上 |
| PS-44 | Stripe は、事業者のサイトで入れたメールアドレスや Cookie で Link の利用者を見分け、Link のアカウントと取引の情報から特典などを作って事業者に出すことがある（利用者は止められる） | Link を既定で止める理由（データの最小化）。有効にするサイトは、プライバシーポリシーに Stripe（Link）の扱いを書く（Q-28） | Stripe のプライバシーポリシーの改定 |
| PS-45 | `custom_text.submit` の文は1200文字まで | 決済の画面に出す文の長さ（DD-13。Q-51） | Stripe API の版の更新、半年ごと |
| PS-46 | 支払いには最低額がある。精算の口座の通貨が円なら50円 | 合計が最低額に届かない注文の扱い（Q-52）。人が Stripe のテスト環境で確かめる項目 | 最低額の表の更新、半年ごと |
| PS-47 | 届け先の都道府県は `collected_information.shipping_details.address.state`。日本の書き方は仕様に無い | 要確認の印（AC-36）。日本語・ローマ字・ISO の番号を読む。人が Stripe のテスト環境で確かめる項目 | Stripe API の版の更新 |
| PS-48 | 鍵を使える場所を、IPv4 アドレスか、事業者（ASN）と国で絞れる | 本番の手順書の鍵の準備（漏れた鍵をほかの場所から使わせない） | 同上 |
| PS-49 | 現地の通貨で払えるようにする機能は、要求で止められ、省くと管理画面の設定に従う | 決済の作成の要求（円の合計のまま払ってもらう） | 同上 |
| PS-50 | 任意のサーバーから、TLS とアプリパスワードで送れる | `features/shop/mail_gmail.go`（465番。差出人のアドレスで認証） | 文書の更新、半年ごと |
| PS-51 | アプリパスワードは16文字で、パスワードを変えると取り消される | 起動時の形の検証、手順書（専用のアカウント、取り消されたとき） | 同上 |
| PS-52 | 1日500通まで。1〜24時間で戻る | 上限のときの送り直しの間隔（6時間） | 同上 |
| PS-53 | 応答の番号で、認証・上限・宛先・一時的な失敗を分けられる | `smtpFailure` の分け方 | 同上 |
| PS-54 | 送ったメールの写しが、お店のアカウントに残る | `/privacy` と手順書の記載 | 人の確かめの後 |

## 利用規約との照らし合わせ

こちらの使い方: 運営者が、キットの物販の機能を有効にし、自分のサーバー（Go）から Stripe・Cloudflare・SendGrid の API と Gmail の送信サーバーを、運営者の鍵で呼ぶ。お客さんが買った商品の決済を作り、支払いの後に承諾等の通知を1通送る。

| 規約・条件 | 照らし合わせ | 根拠 |
|---|---|---|
| Stripe の禁止・制限の業種の一覧 | 判断が要る（運用サイトの商品。Q-14） | PS-29 |
| Stripe サービス契約 | 未確認（本文を読んでいない） | PS-29 |
| Cloudflare Email Service の用途の制限 | 沿う（承諾等の通知は取引のメール） | PS-34 |
| Cloudflare の製品ごとの利用規約 | 未確認（本文を読んでいない） | PS-34 |
| Twilio Acceptable Use Policy | 沿う（同意を取ってから送る）。改定の日は未確認 | PS-37 |
| Gmail の利用条件（プログラム ポリシー） | 未確認（本文を読んでいない。運営者が確かめる） | PS-50 |
| Stripe のプライバシーポリシー（Link） | 判断が要る（Link を有効にするサイトのプライバシーポリシーの書き方。運営者が決める。Q-28） | PS-44 |

未確認のうち、設計の分岐に影響するもの:

- PS-28（領収メールで承諾等の通知を代えられるか）: 方針は「サイトから送る」と決めてあり、分岐は塞がない。
- PS-29 の Stripe サービス契約と、PS-34 の Cloudflare の製品ごとの規約: どちらもキットの設計の分岐には影響しない。運営者が契約の時に読む（本番の手順書に書く）。
- 承諾等の通知の当てはめ（PS-4・PS-13）: 送る範囲を設定で選べるので、設計の分岐には影響しない（Q-12）。
- PS-42・PS-43（日本の買い手に出る Link の画面、Link が管理画面で最初から有効か）: キットは要求のたびに支払い方法と Link の出し方を指定するので、設計の分岐には影響しない。有効にする運営者がテスト環境で確かめる（手順書に書く）。

## 関係の判定

| 相手 | 相手のモデルの使い方 | 公開と版の管理 | 相手の変更への合わせ方 |
|---|---|---|---|
| Stripe | 翻訳して隔離する（注文・状態はサイトのモデル。Stripe の識別子だけを持つ） | 公開。API の版で管理（`Stripe-Version`） | こちらが合わせる。版を固定して送る |
| Cloudflare Email Service | 翻訳して隔離する（`internal/mail` の送り方の1つ） | 公開。public beta で、版の番号は無い | こちらが合わせる。ベータのため変わりやすい |
| SendGrid | 翻訳して隔離する（同上） | 公開。v3 の API | こちらが合わせる |
| Gmail | 翻訳して隔離する（同上） | 公開。SMTP（標準の規格） | こちらが合わせる |

## 照合の手順

引用は、取得した原文（e-Gov 法令 API v2 の本文、通達の PDF から取り出した本文、各社の文書の Markdown か HTML）と、空白を除いて部分一致するかをスクリプトで照合した。「（略）」の前後は別々に照合した。
