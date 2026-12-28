# 本番デプロイ手順 (deploy.md)

Linuxサーバーに単一の実行ファイルを置き、前段のリバースプロキシでHTTPSを終端する構成の手順です。
想定する環境は、さくらのVPS・XserverのVPS・AWS EC2などのLinuxサーバーです。Windows Server・BSD等は対象外です。

この手順は一般的な構成の例です。各サービス上での動作は確認していません。公開範囲の変更や外部通信は `AGENTS.md` の承認境界に従ってください。

## 1. 置き場所の選び方

| 置き場所 | 可否 | 理由 |
|---|---|---|
| VPS・EC2等のLinuxサーバー | 対象 | 常駐プロセスを動かし、SQLiteのファイルを保存できる |
| 常駐プロセスを動かせない共用レンタルサーバー | 対象外 | サーバーを常駐させられない |
| Cloudflare Workers・Pages等のサーバーレス環境 | 対象外 | Goの実行ファイルとSQLiteのファイルを置けない |
| Cloudflareのプロキシ・Tunnelを前段に置く | 可 | アプリはVPS等で動かし、Cloudflareは前段のHTTPS終端として使う。通信内容とアクセス記録がCloudflareを通る点を、利用者への説明（`/privacy` 等）に含める |

## 2. ビルド

開発機で、サーバーのCPUに合わせてビルドします。SQLiteドライバはC言語のSQLiteをGoへ変換したものなので、CGOは不要です。ただし、SQLiteの層はメモリ安全ではありません（READMEの「依存モジュール」）。

```sh
make test && make verify

# x86_64（多くのVPS、EC2のIntel・AMD）
GOOS=linux GOARCH=amd64 make build
# arm64（EC2のGraviton等）
GOOS=linux GOARCH=arm64 make build
```

`bin/minimal-web-kit` 1本に、テンプレート・CSS・JS・マイグレーションが埋め込まれます。有効にした機能（`cmd/server/features.go` の登録）もビルド時に決まるため、Site・お知らせ機能の有効化はビルドの前に行います。

## 3. サーバーの準備

専用のユーザーとデータ用ディレクトリを作ります。DBには利用者のデータが入るため、他のユーザーから読めないようにします。

```sh
sudo useradd --system --home /var/lib/minimal-web-kit --shell /usr/sbin/nologin mwk
sudo install -d -o mwk -g mwk -m 0700 /var/lib/minimal-web-kit
sudo install -d -m 0755 /etc/minimal-web-kit
```

実行ファイルを転送して配置します。

```sh
scp bin/minimal-web-kit user@server:/tmp/
ssh user@server 'sudo install -m 0755 /tmp/minimal-web-kit /usr/local/bin/minimal-web-kit && rm /tmp/minimal-web-kit'
```

## 4. 設定

`/etc/minimal-web-kit/env` に環境変数を書きます（`sudo install -m 0640 -o root -g mwk` で作成）。`example.com` は実際のドメインに置き換えてください。

```sh
DB_PATH=/var/lib/minimal-web-kit/app.db
# HTTPSで公開するため必須
SECURE_COOKIE=true
# 表示する日時のタイムゾーン（EC2等は既定がUTCのことが多い）
TZ=Asia/Tokyo

# Siteを有効にした場合
CONTACT_FORM_URL=https://forms.example.com/...

# 管理者認証（お知らせ機能を含む）を有効にした場合
AUTH_ORIGIN=https://example.com
AUTH_RP_ID=example.com
# 別ドメインのフロントエンドからAPIを読む場合だけ（既定は許可なし）
# NEWS_CORS_ORIGINS=https://front.example.com
```

- 値に空白や `&` 等の記号を含む場合は、`"..."` で囲みます（7節でシェルからも読み込むため）。
- 待受は既定の `127.0.0.1:8080` のままにします。外部からの接続はリバースプロキシだけが受けます。`ADDR` で `127.0.0.1` 以外に変える場合は、承認が必要です。
- `AUTH_ORIGIN` が https で `SECURE_COOKIE=true` でない場合、`AUTH_RP_ID` が `AUTH_ORIGIN` のホストと合わない場合は、起動時にエラーで止まります。
- `AUTH_RP_ID` は `AUTH_ORIGIN` のホストと同じにします。同じ値を、別のDBを持つサイトや検証環境で使わないでください（ポートだけ違う環境も、同じ RP ID です）。キットは、サーバーで消したパスキーを端末のログインの選択肢から外させます（Signal API）。共有すると、向こうで有効なパスキーまで外させます。上位ドメイン（例: `example.com` を `admin.example.com` で使う）にした場合は、この知らせを止めます。
- 同期型のパスキー（Googleパスワードマネージャー等）を使わせる場合だけ、`AUTH_ALLOW_SYNCED_PASSKEYS=true` を足します。締め出されにくくなる代わりに、同期の提供者のアカウントの守りに頼り、複製を検出できなくなります（README の管理者認証の節）。綴りを間違えると起動時にエラーで止まります。
- 許可を後で外すと、同期型のパスキーではログインできなくなります。外す前に、各システム管理者が端末固定型（Windows Hello・セキュリティキー等）を1つ以上持っているかを、パスキーの端末名で確かめてください（登録時に種類が分かる端末名を付けておく）。締め出された場合は7節の `auth-recover -account <ID>` で戻します。ログでは `reason=synced_credential` が原因の目印です。

## 5. 常駐させる（systemd）

`/etc/systemd/system/minimal-web-kit.service`:

```ini
[Unit]
Description=minimal-web-kit
After=network.target

[Service]
User=mwk
Group=mwk
EnvironmentFile=/etc/minimal-web-kit/env
WorkingDirectory=/var/lib/minimal-web-kit
ExecStart=/usr/local/bin/minimal-web-kit
Restart=on-failure
# 権限の制限
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/minimal-web-kit

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now minimal-web-kit
sudo systemctl status minimal-web-kit
```

アプリのログは標準出力に出て、journaldに保存されます。保持期間は `/etc/systemd/journald.conf` の `MaxRetentionSec` 等で決めてください。停止時（SIGTERM）は処理中のリクエストを待ってから終了します。

## 6. HTTPSの終端（リバースプロキシ）

例として、証明書を自動で取得・更新するCaddyの設定です（`/etc/caddy/Caddyfile`）。

```text
example.com {
	reverse_proxy 127.0.0.1:8080
}
```

- nginx等を使う場合も、`127.0.0.1:8080` へ転送し、HTTPSで受けます。
- **プロキシのアクセスログに注意してください。** nginxは既定で、IPアドレス・User-Agent・URLを記録します。アプリはこれらを記録しない作りなので、プロキシ側で記録しないか、保持期間を決めて `/privacy` の説明と合わせます。Caddyは `log` を書かなければアクセスログを出しません。
- ファイアウォールでは、SSHと80・443番だけを開けます。8080番は外部に開けません。
- 大量のリクエストへの対策（レート制限等）は、キットの範囲外です。プロキシやCloudflare等で行います。
- **`/static/` のキャッシュ**: 同梱のレイアウトは、CSS・アイコンを中身の版付きのURL（`?v=` に中身のハッシュ）で読み込みます（同梱の htmx `/static/js/htmx.min.js`、カタログの公開一覧のJS `/catalog/static/`、貸出の記録の画面のJS `/lending/static/` も同じです）。キットは、版が一致すれば `public, max-age=31536000, immutable`、版が無いか古ければ `public, max-age=600` を指定します。前段にCDNを置くときは、次の2つを別々に確かめてください。
  - **ブラウザ向けの期間**: Cloudflare の Browser Cache TTL は、元の応答の期間が設定より短いと、設定の値まで引き上げます。版の無いURL（OGPの画像等）も10分で返したいなら、「Respect Existing Headers」にします。版付きのURLは1年を指定しているため、この設定の影響を受けません。
  - **キャッシュのキー**: `/static/` のキャッシュのキーにクエリ（`v`）を含めます。Cloudflare のキャッシュレベルを「Ignore Query String」にすると、違う版のURLが同じキャッシュになり、更新が届きません（既定の「Standard」は含めます）。
  - **確かめ方**: 配備の前後で、HTMLの中のCSSのURL（`?v=` の値）が変わり、新しいURLが新しい中身を返すことを確かめます。古い版のURLにも今の中身を返す作りのため、同じ稼働版に違う `v` を送って中身を比べても確かめられません。
- **前段がページを書き換える機能に注意してください。** Cloudflareの Email Address Obfuscation（登録時に自動でオン）は、HTMLのメールアドレスを書き換えて、復元用のJavaScriptを差し込みます。このキットのCSPではそのJavaScriptが動かないため、書き換えられたメールアドレスは人にも「[email protected]」と見えます。管理画面の応答には `Cache-Control: no-transform` を付けているため、書き換えられません（受信箱の返信先などはそのまま読めます）。公開ページは書き換えの対象のままなので、メールアドレスは訪問者にも読めなくなります。公開ページにメールアドレスを載せず、お問い合わせのフォームを案内してください。Rocket Loader・Zaraz・Web Analyticsの自動挿入も、CSPで動かないため使いません。

### HSTS（`Strict-Transport-Security`）

`SECURE_COOKIE=true` のとき、アプリはすべての応答に `Strict-Transport-Security: max-age=31536000`（1年）を付けます。ブラウザは一度受け取ると、期間中そのホスト名にHTTPSだけで接続します。`includeSubDomains` と `preload` は付けません（同じドメインのほかのホストに効かせないため）。

- **一度覚えたブラウザは、期間中HTTPで開けず、証明書の警告も押し切れなくなります。** 有効にする前に、次を確かめてください。
  - 証明書が自動で更新される（Caddy、Cloudflareの証明書等）。
  - 同じホスト名で、HTTPだけの別のサービス（別のポートの管理ツール等）を動かしていない。HSTSはポートを問わずホスト名に効きます。
- **戻し方**: `SECURE_COOKIE` を外すとヘッダーが付かなくなりますが、それだけではブラウザは忘れません。前段（プロキシやCloudflare）で `Strict-Transport-Security: max-age=0` をHTTPSの応答に付けると、次にHTTPSで訪れたブラウザから忘れます。一度だけ訪れて、その後来ない人のブラウザには届かず、期間が切れるまで残ります。
- 前段でもHSTSを付けている場合は、どちらか一方にします（値が違うと、どちらが効くかがブラウザ任せになります）。

### 管理画面へのアクセス元を絞る（任意）

管理画面（`/admin/...`）はパスキーで守っていますが、インターネットから画面には届きます。前段で、管理画面に届く人を絞ると、守りが重なります（例: Cloudflare Access（Zero Trust）で `/admin/*` にログインを求める、ファイアウォールやWAFで接続元のIPアドレスを限る）。設定の手順は、使うサービスの公式の案内に従ってください（[Cloudflare Access のアプリケーションの追加](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/self-hosted-public-app/)）。

- **絞るのは `/admin/*` だけにします。** ホスト全体を絞ると、公開ページと、下の表の機械が使う経路が止まります。
- 絞る前に、システム管理者が絞った後も入れることを確かめます。入れなくなったら、前段の設定を外して戻します（アプリの設定とDBは変わりません）。
- `/admin/*` を絞ると、絞った前段のログインを通れない人は、管理画面に入れません。次の表の「ほかのサイトの利用者が通る」経路を使っていれば、その人たちも前段のログインを通れるようにします。

| 経路 | 使う人・物 | 絞ってよいか |
|---|---|---|
| `/admin/oidc/authorize`・`/admin/oidc/continue`・`/admin/oidc/approve` | 共通認証の連携先のサイトでログインする人のブラウザ（共通認証の提供機能） | 連携先の利用者も前段を通れるなら、絞ってよい |
| `/admin/sso/start`・`/admin/sso/callback` | このサイトの管理画面に、認証基盤でログインする人のブラウザ（共通認証の利用機能） | 絞ってよい（管理画面の利用者と同じ人） |
| `/admin/agent/authorize`・`/admin/agent/continue`・`/admin/agent/approve` | AIエージェントの接続に同意する人のブラウザ（MCP） | 同意する人が前段を通れるなら、絞ってよい |
| `/oidc/token`・`/oidc/check`・`/oidc/keys`・`/oidc/agent-check` | 連携先のサーバー（共通認証の提供機能。`/oidc/agent-check` は連携先のMCPの要求ごとの照会） | **絞らない**。サーバーどうしの通信で、前段のログインを通れない |
| `/agent/token`・`/mcp` | AIエージェントのクライアント（MCP） | **絞らない**。トークンで守っている |
| `/.well-known/openid-configuration`・`/.well-known/oauth-authorization-server`・`/.well-known/oauth-protected-resource`・`/.well-known/oauth-protected-resource/mcp` | 連携先のサーバー、AIエージェントのクライアント | **絞らない**。公開の設定情報 |
| `/api/news`・`/api/news/{id}` | ほかのサイト（お知らせ機能のJSON） | **絞らない**。公開の記事だけを返す |
| `/shop/stripe/webhook` | Stripe のサーバー（物販機能の支払いの通知） | **絞らない**。通知の署名で守っている。絞ると、支払われた注文が支払い済みにならない |

この表は、機械やほかのサイトが使う経路を、ソースの登録と照らして `test/deploy_routes_test.go` が確かめます。

MCPを有効にする場合、サーバーは `Host` を `AUTH_ORIGIN` のホストと比べます。上の設定はそのまま通ります。nginxでは `proxy_set_header Host $host;` が要ります（既定の書き換えでは `/mcp` が403になります）。

## 7. システム管理者のパスキーの初回登録（管理者認証・お知らせ機能を有効にした場合）

サーバー上で、サーバーと同じ設定（同じ `DB_PATH`・`AUTH_ORIGIN`）で実行します。Goは不要です。

```sh
sudo -u mwk sh -c 'set -a; . /etc/minimal-web-kit/env; exec /usr/local/bin/minimal-web-kit auth-setup'
```

表示された `https://example.com/admin/setup#token=...` を15分以内に開き、パスキーを登録します。2人目からは、管理画面の「アカウントの管理」で登録URLを発行します。

システム管理者全員がパスキーを失った場合は、同じ形で `auth-recover -account <ID>` を実行します（確認の入力あり。`-account` を省くとシステム管理者の一覧を表示します）。1人分だけ初期化する場合は `-only <ID>` を使います。サーバーの稼働中に実行して構いません。

## 8. バックアップ

データベースはSQLiteだけを対象にします。1台のサーバーで動かす構成で、自動の切り替えや複数台の構成はありません。そのぶん、**サーバーごと失っても戻せること**を運用で守ります。

稼働中のDBファイルをそのままコピーすると、書き込み途中の内容（WAL）が欠けることがあります。`backup` コマンドで整合した複製を作ります。作った直後に検査し、既にあるファイルは上書きしません。権限は所有者だけが読める0600です。

```sh
sudo -u mwk sh -c 'set -a; . /etc/minimal-web-kit/env; exec minimal-web-kit backup /var/lib/minimal-web-kit/backup-$(date +%F).db'
```

- **サーバーの外に置く**: 同じサーバーの複製は、ディスクの故障やサーバーの解約で一緒に失います。毎日、別の場所へ送ります。キットは外へ送りません。`rclone` 等の既存のツールで送り、送り先での暗号化と、期限で消す設定を決めます。送り先はプライバシーポリシーの説明に足します。
- **失う量の目安**: 毎日送るなら、失うのは最大1日分です。送っていなければ、サーバーを失うと全部失います。
- 複製には利用者のデータと記事が含まれます。保存先の権限と保持期間を決め、期限を過ぎたものは削除します。
- 管理画面やアカウント削除で消したデータも、削除前の複製には残ります。この点は `docs/data-inventory.md` の説明と合わせてください。

### 複製を確かめる・戻す

`verify-backup` は、複製が壊れていないこと、外部キーの違反が無いこと、このキットのDBであることを確かめ、表ごとの行数を表示します。中身は表示せず、複製も変えません。

```sh
minimal-web-kit verify-backup /path/to/backup.db
```

戻す手順です。**複製を取っただけでは戻せるか分かりません。** 数か月に1回、手元や別のサーバーで試してください。

次の手順は、途中で失敗すると止まり、それ以降を実行しません。サーバーを止め、複製を検査し、今のDBを一式残してから戻します。戻す間は、運用コマンドを含めて、他のプロセスからDBを開かないでください。`-wal`・`-shm` のファイルが残ると、古いDBの続きとして読まれ、戻した内容が壊れます。

```sh
sudo sh -eu -s -- /path/to/backup.db <<'EOF'
systemctl stop minimal-web-kit
if systemctl is-active --quiet minimal-web-kit; then exit 1; fi
/usr/local/bin/minimal-web-kit verify-backup "$1"
cd /var/lib/minimal-web-kit
saved=before-restore-$(date +%Y%m%d-%H%M%S)
mkdir -m 0700 "$saved"
cp -p app.db "$saved/"
for f in app.db-wal app.db-shm; do
  if [ -e "$f" ]; then cp -p "$f" "$saved/"; fi
done
install -m 0600 -o mwk -g mwk "$1" app.db.restore
rm -f app.db-wal app.db-shm
mv app.db.restore app.db
EOF
```

起動の前に、次を確かめます。

- 複製より後に、アカウントの停止、ロールの変更、パスキーの削除をしていたら、複製の時点に戻ります。戻した後でやり直してください。急ぐなら、外からの経路を閉じたまま起動して行います。
- 複製より後に登録したパスキーは、戻したDBにありません。そのパスキーでログインを試すと「無い」と答え、端末のログインの選択肢から外させます。別のパスキーでログインして登録し直してください。DBのパスを取り違えて起動したときも同じことが起きます。Googleパスワードマネージャーなら、正しいDBに戻した後、本人が別のパスキーでログインすれば戻りますが、ほかの提供者で戻るかは確かめていません。
- MCPを使っているなら、複製より後に止めた接続や取り消した許可も、複製の時点に戻ります。起動の前に、下の1つ目のコマンドで接続のIDを調べ、2つ目で1つずつ停止します（古いトークンも消えます）。起動したら「MCPの設定」で許可を見直してから、使う接続だけを再開します。使う人はクライアントから接続し直します。共通認証の提供機能で `oidc-revoke-all` を実行する場合も、許可は複製の時点に戻るので、停止と見直しは要ります。

```sh
sudo -u mwk sqlite3 -readonly /var/lib/minimal-web-kit/app.db 'SELECT client_id, label, enabled FROM auth_oidc_clients JOIN auth_agent_clients USING (client_id);'
sudo -u mwk sh -c 'set -a; . /etc/minimal-web-kit/env; exec minimal-web-kit agent-client -client <ID> -disable'
```

- 共通認証の提供機能を使っているなら、起動の前に全連携先のログインを失効させます。

```sh
sudo -u mwk sh -c 'set -a; . /etc/minimal-web-kit/env; exec minimal-web-kit oidc-revoke-all -yes'
```

起動して画面を確かめます: `sudo systemctl start minimal-web-kit`。古い版の複製でも、起動時に今の表へ移行します。確かめたら、残した `before-restore-...` のディレクトリを消します。個人情報を含むため、残し続けないでください。

複製より後の書き込みは戻りません。別のサーバーへ戻すときは、環境ファイルと、共通認証の鍵のファイルも必要です。これらは複製に入らないため、別に保管してください。

## 9. 更新

1. 開発機でテストとビルドを行う（2節）。
2. サーバーでバックアップを取る（8節）。
3. 戻せるように今の実行ファイルを残し、置き換えて再起動する。

置き換える前に、動いている実行ファイルが、手順を組んだときに確かめた版のままかを確かめます。間にほかの更新が入っていたら、新しい版を古い版で上書きしてしまうためです。`<今のハッシュ>` には、手順を組む直前に `sha256sum /usr/local/bin/minimal-web-kit` で読んだ値を入れます。一致しなければ何も変えずに止まるので、版を決め直してください。

```sh
sh -eu -c '
echo "<今のハッシュ>  /usr/local/bin/minimal-web-kit" | sha256sum -c -
sudo cp -p /usr/local/bin/minimal-web-kit /usr/local/bin/minimal-web-kit.prev
sudo install -m 0755 /tmp/minimal-web-kit /usr/local/bin/minimal-web-kit
sudo systemctl restart minimal-web-kit
'
```

1行ずつ貼ると、確かめが失敗しても次の行が動きます。全体を `sh -eu -c` で包んだまま貼ってください。

テーブルの追加は起動時に自動で行います。既存のテーブル・データは原則として変更しません。例外は、旧形式の表の移行です。お問い合わせの表 `contact_messages` は、状態が既読（`read`）の版から更新すると、起動時に作り直します（既読は完了になり、行は残ります）。この更新の後は古い実行ファイルに戻せないため、戻すときは更新の前のバックアップからDBごと戻してください。再起動が終わるまで、別のバックアップを重ねないでください。お知らせ機能の旧称「CMS」の版から更新する場合は、環境ファイルの `CMS_CORS_ORIGINS` を `NEWS_CORS_ORIGINS` に改名してください（旧名が残っていると起動を止めます）。記事の表は起動時に自動で改名し、記事は残ります。ただし、管理者認証がアカウント導入前の版だった場合は、起動を止めてログに `auth old schema found` を出します。バックアップの後に `auth-recover -reset-schema` を7節と同じ形で実行し、表示されたURLでパスキーを登録し直してください（管理者認証の表だけを作り直し、お知らせの記事等は残ります）。一般ユーザーのロールを足す版へ更新すると、`auth_accounts`（共通認証の利用側は `federated_accounts`）を起動時に作り直し、旧称の `member` を `site_admin` に写します（DBと同じ場所に `pre-migration-*-roles-*.db` の複製を作ります）。この更新の後に古い実行ファイルへ戻すと、古い版は一般ユーザーを止められず、公開サイトの編集を許してしまいます。古い版の画面ではロールも変えられません。戻すときは、先に一般ユーザーを停止してください。ログイン状態は再起動後も続きますが、ログインの途中だった操作や、再起動前に開いた管理画面のフォームの送信は失敗します。ページを開き直してください。

お知らせ・カタログの本文でリンクの記法を読む版（[本文の書き方](richtext.md) 7節）へ更新すると、既存の本文のうち、`[文字](URL)` の形と、`\` の後ろに `\`・`[`・`]`・`(`・`)` が続く所の見え方が変わります（前は文字のまま、後はリンクか1文字）。更新の前に、8節の複製に対して次のSQLを実行し、当たる記事を確かめます。出るのは機能の名前と記事の番号だけで、本文は出ません。下書きも含みます。SQLでは記法を正確に読めないため、広めに拾います（当たっても変わらない記事があります）。管理画面で当たった記事を開き、意図しないリンクや `\` の消え方が無いかを見て、必要なら `\[` と書き直します。`sqlite3` が無ければ `sudo apt install sqlite3` で入れます。お知らせかカタログの一方しか使っていなければ、使っていない方の `SELECT` を消します（表が無いと失敗します）。

```sh
sqlite3 -readonly /path/to/backup.db <<'EOF'
SELECT 'news', id FROM news_posts
 WHERE instr(body, '\\') OR instr(body, '\[') OR instr(body, '\]') OR instr(body, '\(') OR instr(body, '\)')
    OR instr(body, '](https://') OR instr(body, '](/')
UNION ALL
SELECT 'catalog', id FROM catalog_items
 WHERE instr(body, '\\') OR instr(body, '\[') OR instr(body, '\]') OR instr(body, '\(') OR instr(body, '\)')
    OR instr(body, '](https://') OR instr(body, '](/');
EOF
```

お問い合わせの表の作り直しの途中で止まると、作業用の表 `contact_messages_legacy` が残り、起動を止めます。この場合はバックアップから戻してください。

表を作り直す移行は、その前に、DBと同じ場所へ `pre-migration-<機能>-<日時>.db` の複製を自動で作ります。複製に失敗したら移行せず、起動を止めます。この複製は自動では消えません。個人情報を含むため、更新を確かめたら削除してください。

### 業務記録を使う場合

業務記録（`make add-records`）の表は、定義（`features/records/defs`）の手順から起動の時に作り・移します（[仕様](domain/records.md) の8節）。更新の前に、**これから配備する実行ファイル**で、本番のDBに確認のコマンドを実行します。DBを読むだけで、表と行は変えません。稼働中に実行して構いません。

```sh
sudo -u mwk sh -c 'set -a; . /etc/minimal-web-kit/env; exec /tmp/minimal-web-kit records-check'
```

- 種類ごとに、当てる手順（追加・改名・削除・型の変換）が出ます。
- `CANNOT CONVERT` は、型の変換で変換できない行の種類・項目・IDです（値は出ません）。今の版の画面で直してから配備します。
- `STOP` は、起動が止まる理由です（定義の分岐、前の版の実行ファイル、表を消した種類、手で変えたDB）。直してから配備します。
- 最後の `Rollback:` が戻し方です。`the executable only` なら実行ファイルだけ、`restore the database` なら、起動の時に作る移行の前の複製（`pre-migration-records-<日時>.db`）からDBも戻します。その時は、複製のファイル名をリリースの記録に残します（ログの `records migration applied` の `backup` にも出ます）。

改名・削除・型の変換の後に、DBを戻さずに前の版を起動すると、前の版は起動を止めます（値が分かれる前に止まる）。やめた種類の表を消すときは、そのやめた種類をデプロイした後に、同じ形で `minimal-web-kit records-drop <種類>` を実行し、出た複製のファイル名を残します。

### 戻し方

更新の前に、前の版が更新後のDBを読み書きできるかを確かめておきます。起動できるだけでは足りません。主な読み書きを、DBの複製で試します。

| 前の版との関係 | 戻し方 |
|---|---|
| 読み書きできると確かめた（表の追加だけの更新は、ここに当たることが多い） | 実行ファイルだけを戻す。データは失わない |
| 読み書きできない（列の必須化、値の意味の変更、表の作り直し等） | 8節の手順で更新の前の複製を戻し、前の版で起動する。複製より後のデータは失う |
| 分からない、移行の途中で止まった | 複製を戻す扱いにする。先に、失うデータを確かめる |
| 設定の誤りで起動しない | 戻さずに、設定を直す |

実行ファイルを戻す手順です。

```sh
sudo install -m 0755 /usr/local/bin/minimal-web-kit.prev /usr/local/bin/minimal-web-kit
sudo systemctl restart minimal-web-kit
```

複製も戻すときは、8節の手順の後、起動の前に、実行ファイルを戻します。実行ファイルと一緒に、環境ファイルとsystemdの設定も前の組み合わせに戻します。漏洩した秘密の値は、前の値に戻さないでください。

## 10. 公開前の確認

- `https://example.com/` が表示され、`http://` はHTTPSへ転送される。
- Cookieが発行される画面（Base版の画面、管理画面のログイン後）で、Cookieに `Secure` が付いている（ブラウザの開発者ツールで確認）。
- `curl -sI https://example.com/` の応答に `Strict-Transport-Security: max-age=31536000` が1つだけある（6節のHSTS）。
- `http://<サーバーのIP>:8080/` に外部から接続できない。
- 管理者認証を有効にした場合、パスキーで登録・ログインできる。お知らせ機能を有効にした場合、`/news` と `/api/news` が表示される。
- DBのディレクトリが `mwk` 以外から読めない（`ls -ld /var/lib/minimal-web-kit`）。
- プロキシ・journald・バックアップの保持期間を決めてある。
- CSSの中身を変えて配備したら、本番のHTMLのCSSのURLの `?v=` が配備の前と変わり、その応答が `Cache-Control: public, max-age=31536000, immutable` で新しい中身を返す（6節の `/static/` のキャッシュ）。版はファイルごとの中身から作るため、テンプレートだけの変更ではCSSの版は変わらない。そのときは、HTMLに変更が出ていることを確かめる。

## 11. Siteだけを静的ホスティングに置く

SiteのLP（`/`）とプライバシーポリシー（`/privacy`）は、Cookieも保存データも使わないため、静的ファイルとして書き出して、Cloudflare Workersの静的アセット等の静的ホスティングに置けます。サーバーやDBは不要です。

```sh
# Siteだけを有効にした状態で
SITE_URL=https://example.com CONTACT_FORM_URL=https://forms.example.com/... go run ./cmd/server export-static dist
```

| 書き出すファイル | 内容 |
|---|---|
| `index.html` | `/` |
| `privacy.html` | `/privacy`（Cloudflare Workersの静的アセットは、既定の設定で `privacy.html` を `/privacy` で配信します） |
| `static/css/style.css` | CSS |
| `static/img/ogp.png` | SNSのカード用画像 |
| `static/video/promo.mp4`、`promo.jpg` | トップの紹介動画と表紙の画像。サイトが置いた場合だけ。Safariでの再生には、配信先が範囲の取得（`Range`）に対応している必要があるので、使うサービスで確かめる |
| `favicon.ico`、`static/img/favicon.svg` 等 | ブラウザのタブ等に出るアイコン |
| `robots.txt`、`sitemap.xml` | 検索エンジン向け。`sitemap.xml` は `SITE_URL` を設定した場合だけ |
| `404.html` | 存在しないパスに返すページ。Cloudflare Workersでは `wrangler.jsonc` の `assets.not_found_handling` を `"404-page"` にすると使われます |
| `_headers` | Goのサーバーと同じセキュリティヘッダー（CSP、`X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy`）を全経路に付ける設定。HSTSは含めません（配信サービスのHTTPSの設定で付けます。6節のHSTSの注意と同じ） |

- お知らせ機能等、セッションや管理画面を使う機能が有効な場合は、静的にできないため書き出しを拒否します。
- 書き出し先に、この処理が作るもの以外のファイルがある場合も拒否します（上書き・削除しません）。
- `CONTACT_FORM_URL` は書き出すときにHTMLへ埋め込まれます。文言や設定を変えたら、書き出し直して配信し直します。
- アクセスの記録は配信サービス側に残ります。`/privacy` の文面を、実際に使うサービスに合わせて編集してください。
- 書き出すHTMLは、CSS・アイコンを版付きのURL（`/static/css/style.css?v=…`）で参照します。書き出したHTMLが、書き出しに含まれない `/static/` のファイルを参照していれば、書き出しを拒否します。配信先が `?v=` 付きのURLにファイルを返すかは、使うサービスで確かめてください。
- `_headers` の書式は [Cloudflare Workersの静的アセットのヘッダー](https://developers.cloudflare.com/workers/static-assets/headers/) に従います。他のサービスでは、同等の設定に置き換えてください。


## カタログを使う場合

`make add-catalog` はAuthも有効にします。`/admin/catalog` はシステム管理者・サイト管理者の両方が使えます。AuthのOrigin・RP ID・Secure Cookieは既存の管理者認証の設定を適用してください。カタログはSQLiteを使うため静的書き出しはできません。
公開一覧だけ同梱htmx（Coreの `/static/js/htmx.min.js`）とcatalog.jsを自サイトから読み込み、CSPのscript-srcをselfにします。CDNや外部APIへの通信はありません。プロキシでCSPを上書きする場合はこの画面だけの例外と、他画面のnoneを維持してください。カタログのHTMLはno-storeを維持し、通常/断片/履歴復元のVaryを削除しないでください。
公開ページの「カタログ」という呼び名を変えるときは、`/etc/minimal-web-kit/env` に `CATALOG_LABEL=ギア一覧` のように書いて再起動します（20文字まで。使えない値では起動しません）。URLと管理画面の呼び名は変わりません。
データは明示削除まで保持し、機能を外しても残ります。バックアップとWALの保持・削除は運営者が決めてください。取得・保存内容はデータ台帳6節にあります。

## 備品の貸出を使う場合

`make add-lending` は管理者認証も有効にします。表は起動の時に作り、外への通信はありません。返却済みの貸出は閉じてから1年、取り消した貸出は閉じてから30日で、起動時と定期の処理が消します（期間はコードの定数 `closedRetention`・`canceledRetention` で、変えたらデータ台帳の15節とログイン後の説明も直します）。

`make remove-lending` で登録を外すと、表は残り、この掃除も止まります。借りた人のアカウントIDが期間を過ぎても残るので、使うのをやめたら、バックアップを取った後に表を消します。

```sh
sudo -u mwk sqlite3 /var/lib/minimal-web-kit/app.db 'DROP TABLE lending_lines; DROP TABLE lending_slips; DROP TABLE lending_items;'
```

消した値も、それまでのバックアップには、その保持の期間だけ残ります。

## 物販を使う場合

`make add-shop` は、カタログと管理者認証も有効にします。設定の名前・既定・範囲は README の環境変数の表が正本です。ここには、公開までの順番と、運用で気をつけることを書きます。Stripe の画面の名前は変わることがあります（2026-12-23 に公式の資料で確認。実際の画面では確かめていません）。

### Stripe の準備

テスト環境（sandbox）で 1〜4 を済ませて一通り確かめてから、本番の環境で同じことを繰り返します。鍵と署名の秘密は、環境ごとに別です。

1. **口座**: 入金を受ける口座の通貨を円にします。支払いの最低額（50円）は円の口座のときの値で、ほかの通貨では、それより高い額の注文も Stripe に断られることがあります。
2. **秘密鍵**: [API キー](https://docs.stripe.com/keys/restricted-api-keys)の画面で、権限を絞った鍵を作ります。全部の権限を持つ鍵は使いません。サイトが呼ぶのは、決済の画面（Checkout Session）の作成・終了・読み取りだけなので、その「書き込み」（読み取りを含む）から始めます。テスト環境でログに `kind=auth` が出たら、Stripe の画面でその鍵の要求の記録を開き、足りないと書かれた権限だけを足します。
   本番の鍵には、使える場所の制限（[アクセスポリシー](https://docs.stripe.com/keys#access-policies)）も付けます。鍵が漏れても、ほかの場所からは使えず、使おうとされると Stripe から知らせが届きます。サーバーから外へ出る IPv4 アドレスが固定なら、種類「IP addresses」でそのアドレスだけを許します。固定でなければ、種類「Advanced」で、サーバーの事業者（ASN）と国で絞ります。サーバーを移すか、外へ出るアドレスが変わるときは、先に新しいアドレスをポリシーに足します。足さないと Stripe に断られ、お客さんが決済へ進めなくなります。付けた後と変えた後は、「決済へ進む」で決済の画面が開くことを確かめます。
3. **支払いの通知（Webhook）**: [通知の宛先](https://docs.stripe.com/webhooks)を作り、次のとおりにします。

   | 項目 | 値 |
   |---|---|
   | 受け取る範囲 | 自分のアカウント |
   | 形式 | **Snapshot**。Thin（画面でおすすめと出る方）は、このサイトでは読めません |
   | API の版 | 選べるものでよい。サイトは、版で変わらない欄だけを読み、中身は自分の版（`features/shop/stripe.go` の `stripeAPIVersion`）で Stripe から読み直します |
   | 出来事 | `checkout.session.completed` と `checkout.session.expired` の2つ |
   | URL | `https://example.com/shop/stripe/webhook`（転送されない URL） |

4. **鍵のファイル**: 秘密鍵と、宛先の画面に出る署名の秘密（`whsec_` で始まる）を、別々のファイルに1行で書きます。履歴に残さないよう、エディタで書きます。

   ```sh
   sudo install -m 0600 -o mwk -g mwk /dev/null /etc/minimal-web-kit/stripe-secret-key
   sudo install -m 0600 -o mwk -g mwk /dev/null /etc/minimal-web-kit/stripe-webhook-secret
   sudoedit /etc/minimal-web-kit/stripe-secret-key
   sudoedit /etc/minimal-web-kit/stripe-webhook-secret
   ```

- **Stripe のアカウントを、このキットのほかのサイトと共有しないでください。** 通知はアカウントの全部の宛先に届くので、相手のサイトで支払いがあるたびに「注文の無い支払い」の知らせが届きます。
- 扱う商品が Stripe の[禁止・制限の対象](https://stripe.com/legal/restricted-businesses)に当たらないかを、始める前に運営者が確かめます。

### サイトの設定

`/etc/minimal-web-kit/env` に足します。`SITE_URL` と、4節の `AUTH_ORIGIN` は同じオリジンにします。違うと起動しません。`AUTH_ORIGIN` を書き忘れると、カートの操作が全部断られます（起動のログに `shop config_warning` が出ます）。

```sh
SITE_URL=https://example.com
SHOP_STRIPE_SECRET_KEY_FILE=/etc/minimal-web-kit/stripe-secret-key
SHOP_STRIPE_WEBHOOK_SECRET_FILE=/etc/minimal-web-kit/stripe-webhook-secret
SHOP_STOCK_LEAD_TIME="ご入金の確認後、3日以内に発送します。"
SHOP_LEGAL_PAGE_PATH=/legal
# 注文に関するメールを送る場合（送らないなら SHOP_ACCEPTANCE_MAIL=none だけを書く）
SHOP_ACCEPTANCE_MAIL=made_to_order
SHOP_SHIPMENT_MAIL=on
SHOP_MAIL_FROM=shop@example.com
SHOP_SELLER_NAME="販売業者の名称"
SHOP_SELLER_ADDRESS="販売業者の住所"
SHOP_SELLER_PHONE="販売業者の電話番号"
MAIL_PROVIDER=sendgrid
MAIL_API_KEY_FILE=/etc/minimal-web-kit/mail-api-key
```

- **メールの送信サービス**: 送信に使うドメインを、サービスの側で登録・認証しておきます。鍵は、メールを送る権限だけにします。鍵のファイルは、起動する前に、Stripe の鍵と同じ形で作ります（所有者だけが読める形でないと起動しません）。

  ```sh
  sudo install -m 0600 -o mwk -g mwk /dev/null /etc/minimal-web-kit/mail-api-key
  sudoedit /etc/minimal-web-kit/mail-api-key
  ```

  Cloudflare Email Service は、お客さんに送るには有料の Workers のプランが要り、2026-12-19 に見た時点で公開ベータです。`MAIL_CLOUDFLARE_ACCOUNT_ID` も要ります。

  ドメインを用意せずに小さく始めるなら、Gmail からも送れます（[Gmail から送る場合](#gmail-から送る場合)）。
- **特定商取引法に基づく表記**のページを作り、`SHOP_LEGAL_PAGE_PATH` のパスで開けることを確かめます。中身は運営者が決めます。
- メールを送るなら、カートの同意の欄の文（お知らせの種類・宛先・送り元・形式）が、法律の求める示し方として足りるかを、運営者が確かめます。画面には法律の用語（承諾等の通知）を出しません。
- **プライバシーポリシー**: `/privacy` に、カートの Cookie、注文の記録、Stripe、メールの送信サービスの説明が、設定のとおりに自動で載ります。これは雛形です。利用目的、外国の事業者の扱い、窓口などは `minimal-web-kit-privacy` のスキルで運営者が決めます。
- **お問い合わせ**: 配送やキャンセルの相談を受ける窓口が要ります。`make add-contact` か外部のフォームを有効にします。

起動したら、管理画面の「送料の管理」で、受け取り方・地域・送料の表を作ります。足りない設定はその画面に出ます。カタログの項目に価格を付けると、カートに入れられるようになります。

### Gmail から送る場合

ドメインの登録も送信サービスの契約も要らず、どの宛先にも送れます。試すときや、注文の少ないうちに向きます。

1. **お店専用の Google アカウントを作る。** ふだん使うアカウントは使わないでください。アプリパスワードが漏れると、そのアカウントのメールを読まれたり、メールを送られたりするおそれがあります。
2. そのアカウントで[2段階認証](https://myaccount.google.com/security)を有効にし、[アプリパスワード](https://myaccount.google.com/apppasswords)を作る。16文字の値が出るのは1回だけです。ログインのパスワードとは別のもので、後から1つだけ取り消せます。会社や学校のアカウントと、2段階認証をセキュリティキーだけにしたアカウント、高度な保護機能のアカウントでは、作れないことがあります。
3. 鍵のファイル（`/etc/minimal-web-kit/mail-api-key`）を上と同じ手順で作り、アプリパスワードを1行で書く。
4. `env` のメールの設定を、次のようにする。`MAIL_CLOUDFLARE_ACCOUNT_ID` と `SHOP_MAIL_API_BASE` は書かない。

   ```sh
   SHOP_MAIL_FROM=お店のアカウント@gmail.com
   MAIL_PROVIDER=gmail
   MAIL_API_KEY_FILE=/etc/minimal-web-kit/mail-api-key
   ```

- **差出人**は、アプリパスワードを作ったアカウントのアドレスと同じにします。サイトはこのアドレスでログインするので、違うと送れません。
- **送信数の上限**: Google の説明では、1日に500通を超えると送れなくなり、1〜24時間で戻ります。上限に達したお知らせは、6時間ずつあけて送り直します。
- **パスワードを変えると止まる**: Google アカウントのパスワードを変えると、アプリパスワードは全部取り消されます。お知らせが止まり、ログに `shop mail blocked` が出ます。作り直してファイルを書き換え、再起動します。
- **届かなかった知らせ**は、Gmail が受け付けた後なら、サイトには返らず、お店の Gmail の受信トレイに届きます。注文の詳細は「送信済み」のままなので、受信トレイも見てください。
- **送ったメールの写し**が、お客さんのアドレスつきで、お店の Gmail の「送信済みメール」に残ります。要らなくなったら消してください。`/privacy` にも、残ることが自動で載ります。
- **通信**: サーバーから `smtp.gmail.com` の465番へつなぎます。メールの送信の口を閉じているホスティングでは送れません。`openssl s_client -connect smtp.gmail.com:465 </dev/null` でつながるかを確かめられます。
- Google は、アプリパスワードを多くの場合に勧めていません。注文が増えたら、独自ドメインと送信サービスへの切り替えを検討してください。`MAIL_PROVIDER` と鍵と差出人を替えて再起動すれば切り替わります。

### 公開の前に確かめる

試験のサイトをほかの人にも触ってもらうときは、`SHOP_MAIL_ALLOWED_TO` に、メールを受け取ってよい人のアドレスを並べます（例: `SHOP_MAIL_ALLOWED_TO=a@example.com,b@example.com`）。架空のつもりで入れたアドレスに実在の持ち主がいても、注文のメールは届きません。本番の設定には入れないでください。

テスト環境の鍵で、[テスト用のカード](https://docs.stripe.com/testing)を使って通します。

1. カートから決済へ進み、支払う。完了の案内に注文番号が出て、管理画面の「注文の管理」に「支払い済み」で載る。
2. 注文の詳細に届け先が出る。選んだ都道府県と届け先が同じなら、要確認の印が付かない。同じなのに印が付くときは、Stripe が返す都道府県の書き方をサイトが読めていません。読めない注文には印が付くので、発送の前に詳細で届け先を見て外します。
3. 支払わずに閉じた注文が、決済の画面の期限（60分。在庫を数える商品を含む注文は35分）の後に消える。
4. メールを送る設定なら、受付と発送のお知らせが届く。
5. 決済の画面に、カードのほかの支払い方法が出ない。

確かめたら、鍵と署名の秘密を本番のものに替えます。テストの注文が残らないよう、公開用のデータベースは分けておくと確実です。

替えて再起動したら、本番の側でも次を確かめます。

1. 起動のログに、`setting=SHOP_STRIPE_SECRET_KEY_FILE` の `shop config_warning` が出ない。出たら、秘密鍵がテスト用のままで、本物のカードでは支払えません。`setting=SHOP_MAIL_ALLOWED_TO` も出ないこと。出たら、お客さんにお知らせが届きません。
2. 価格の低い商品を1つ、ご自分のカードで買う。すぐに「注文の管理」に「支払い済み」で出て、注文の詳細の「Stripe でこの支払いを開く」が、テストでない画面を開く。数分たっても一覧に出ないなら、通知の宛先か署名の秘密が本番のものになっていません。そのままでも、決済の画面の期限（60分）の後の定期の確かめ（1時間ごと）で一覧に出るので、後から見ただけでは気づけません。支払ったらすぐに見て、ログに `shop webhook rejected` が無いことと、Stripe の宛先の画面で配信が成功していることも確かめます。
3. Stripe の管理画面で返金し、注文を「キャンセル」にする（発送した後でもできる。在庫を数えている商品なら、商品が手元にあるかを選ぶ）。

### 前段の回数の制限（推奨）

「決済へ進む」（`/cart/checkout`）は、押すたびに Stripe を呼びます。サイトには、IP ごとの回数の上限がありません。連打や機械の送信は、リバースプロキシや CDN で抑えます（例: 同じ IP から `/cart/checkout` へ10秒に5回まで）。`/shop/stripe/webhook` は**絞りません**（6節の表）。カートと完了の案内（`/cart`・`/shop/`）は、前段でキャッシュさせません。

公開ページのヘッダーに、お客さんごとのカートの点数が出ます。アプリはHTMLの応答を全部 `no-store` で返すので、**前段のCDNでHTMLをキャッシュする規則（Cloudflare の「Cache Everything」等）を作らないでください**。作ると、ほかの人の点数や古い点数が見えることがあります。CSS・画像・`sitemap.xml` のキャッシュは今までどおりです。公開ページもアプリに毎回届くので、確かめるには `curl -sI https://example.com/` で `Cache-Control: no-store` を見ます。

### Stripe Link

Link は、カードと届け先を Stripe に保存し、次の買い物で自動で入れる、Stripe のサービスです。このキットは**既定で止めています**。カードのほかの支払い方法を足すものではなく、注文の処理も変わりません。

- **利点**: 2回目からの入力が減る。ほかのサイトで Link に登録した人も使える。手数料はカードと同じ。
- **欠点**: Stripe が、メールアドレスや Cookie で Link の利用者を見分ける。Link の利用者の取引の情報を、Stripe が特典の案内などに使うことがある（利用者は Link の設定で止められる）。お客さんに、このサイトのほかにもう1つのサービスの説明が要る。
- **有効にする**: (1) 先にテスト環境で、Stripe の管理画面の[支払い方法の設定](https://docs.stripe.com/payments/link/checkout-link)で Link を有効にし、`SHOP_STRIPE_LINK=on` で起動する。(2) 決済の画面に Link の案内が出ること、Link で払っても注文が「支払い済み」になること、注文の詳細に届け先が出ること、日本のお客さんに見える文を確かめる。テスト環境の Link に本物の情報を入れない。(3) プライバシーポリシーに、Link での Stripe の情報の扱いを書くかを運営者が決める（`/privacy` の Stripe の行には、1文が自動で足されます）。(4) 本番で同じ設定をして再起動する。
- **止める**: `SHOP_STRIPE_LINK=off` にするか、行を消して再起動する。その後に作る決済の画面には出ない。すでに開いている画面には、期限（長くて60分）まで残る。お客さんが Link に保存した情報は Stripe にあり、消すのはお客さん本人。

### 運用で見るもの

ログは `journalctl -u minimal-web-kit` で見ます。「運営者への通知」で届くのは、注文の新着、注文の無い支払い、メールの送信エラー（`shop mail failed` の `final=true`）、鍵か設定の誤りによるメールの停止（`shop mail blocked`）の件数だけです。次の表のほかの行は、届きません。

| ログ | 意味と、すること |
|---|---|
| `shop payment without order` | 支払いがあったのに、注文がデータベースに無い。欄の `session`（決済の画面の識別子）と `order`（注文番号）で、Stripe の管理画面の支払いを探し、お客さんに連絡して、発送か返金を決める。バックアップから戻した後にも起きる |
| `shop order expired` の `via=missing` | 期限から3日たっても、Stripe に決済の画面が無かったので、決済待ちの注文を消した。鍵を替えた覚えが無ければ、鍵とアカウントが正しいかを確かめる |
| `shop sweep` の `failed` が続く | 期限切れの注文を Stripe に確かめられていない。`kind=auth` は鍵か権限、`network`・`timeout` は通信、`rate_limited` は回数の制限。1回だけなら、次の回（1時間後）が続きをする。続く間は、その注文の商品が「決済中」のままで、ほかの人に売れない（支払われたかもしれないため）。確かめられない間は、期限の切れた注文が在庫を押さえたままになり、その分は売り切れに見える |
| `shop checkout failed` の `kind=out_of_stock` | 決済の画面を作っている間に、ほかの人が先に買うなどして在庫が変わった。画面を終わらせてカートへ案内したので、請求は起きておらず、することは無い |
| `shop webhook rejected` の `reason=signature` | 署名の秘密が合わない。続くなら、宛先の画面の秘密とファイルを照らす。`timestamp` はサーバーの時計のずれ |
| `shop webhook failed` | Stripe から読み直せないか、保存に失敗した。Stripe が最大3日、送り直す。直した後は、Stripe の画面から送り直すこともできる |
| `shop checkout failed` | お客さんが決済へ進めなかった。`kind=auth` なら、鍵か権限 |
| `shop mail failed` の `final=true` | もう送り直さない。注文の詳細に「失敗」と出るので、ご自分で知らせて「自分で知らせた」と記録する |
| `shop mail blocked` | 鍵か設定の誤りで、注文のメールが止まっている。`service` が `mail` なら送信サービス（`MAIL_API_KEY_FILE`・差出人の認証・アカウントの識別子。Gmail なら、アプリパスワードと、差出人がそのアカウントのアドレスか）、`stripe` なら Stripe の鍵を直して起動し直す。待っているメールは、起動の後にすぐ試す |
| `shop mail run failed` | お知らせのメールの送信の回が、データベースを読み書きできずに途中で終わった。続くと、お知らせが1通も出ない。サーバーの空き容量と、データベースのファイルの権限を確かめる |
| `shop stripe read failed` | 届け先かメールアドレスを、Stripe から読めなかった。`stage` が場面（注文の詳細、同じ送り状番号の照らし合わせ、メールの送信、送り直し）、`kind` が理由（上の `shop sweep` と同じ） |
| `shop config invalid` | 設定の誤りで起動しない。`reason` に、設定の名前と、満たすべき形が出る（値は出ない） |
| `shop config_warning` | 起動はしたが、公開には向かない設定がある。`setting` が `AUTH_ORIGIN` ならカートの操作が断られ、`SHOP_STRIPE_SECRET_KEY_FILE` なら鍵がテスト用 |
| `shop retention` | 起動した時の、保持の日数と、消す対象の件数（下の「保持とバックアップ」） |

### 鍵を替える

- **署名の秘密**: Stripe の画面で新しい秘密に替えるとき、前の秘密をしばらく有効にしておけます。ファイルを書き換えて再起動した後に、前の秘密を止めます。
- **秘密鍵**: 同じアカウントの新しい鍵を作り、ファイルを書き換えて再起動し、注文の詳細に届け先が出ることを確かめてから、前の鍵を止めます。
- **別のアカウントや環境の鍵に替える**（テストから本番を含む）: 前のアカウントの注文の届け先は、読めなくなります。発送の終わっていない注文が無いときに替えます。替える前に決済の画面を開いたお客さんは、最長3日ほど、同じブラウザで決済へ進めません。

### 保持とバックアップ

- 注文は、既定では自動で消えません。帳簿や書類として残す期間は、運営者が決めます。`SHOP_ORDER_RETENTION_DAYS` を設定する前に、8節の複製を取ります。起動した時のログ（`shop retention` の `due`）が思った数と違えば、1時間の内に止めて直します。
- 消した注文も、消す前の複製には、その複製の保持期間のあいだ残ります。届け先とメールアドレスは複製に入りません。ただし、注文が持つ Stripe の識別子と鍵があれば、Stripe から読めます。
- 返金は Stripe の管理画面でします。注文を「キャンセル」にしても返金されません。

### 在庫数を付けた後に、前の版へ戻すとき

在庫の管理の前の版に戻すと、起動はしますが在庫を見ないので、戻している間は売り切れの商品も売れます。戻す前に、残りの少ない商品を下書きにします。データは失われません。新しい版に上げ直すと、その間の注文も売約済みに数え、足りない商品は「在庫の一覧」に出ます。その間に発送した分は在庫数から減っていないので、数え直します。

### 決済中の在庫が空かないとき

払わずに閉じた注文の在庫は、決済の画面の期限（35分）の後、Stripe からの期限切れの通知で空きます。通知が届かないときは、1時間ごとの片づけ（1回20件まで）が Stripe に確かめて空けます。それまでは、買える商品も売り切れに見えます。期限だけで空けないのは、期限の間際に支払われた分を、二重に売らないためです。

### やめるとき

`make remove-shop` で登録を外すと、表は残り、定期の片づけも止まります（消す日数を過ぎても残ります）。先に、発送の終わっていない注文を片づけ、Stripe の通知の宛先を消します。残した表を消すのは、バックアップを取り、残す期間の要る記録が無いことを確かめた後です。

```sh
sudo -u mwk sqlite3 /var/lib/minimal-web-kit/app.db 'DROP TABLE shop_mails; DROP TABLE shop_parcels; DROP TABLE shop_order_lines; DROP TABLE shop_orders; DROP TABLE shop_cart_lines; DROP TABLE shop_item_terms; DROP TABLE shop_rates; DROP TABLE shop_zone_prefectures; DROP TABLE shop_zones; DROP TABLE shop_methods; DROP TABLE shop_classes; DROP TABLE shop_stripe_events;'
```

## 画像を使う場合

`make add-media` は管理者認証も有効にします。画像はDBに入るため、書き込み先のフォルダは増えません。

- **バックアップの容量**: 毎日DB全体を複製するため、画像の容量は世代の分だけ増えます。`MEDIA_TOTAL_LIMIT_MB`（既定300）いっぱいなら、14世代で約4GB、30世代で約9GBです。画像は圧縮が効きにくいです。`VACUUM INTO` は複製の間、DBと同じ容量を追加で使い、`pre-migration-*.db` も画像の分だけ大きくなります。
- **容量の監視**: 全体の上限は画像の合計で、DBファイルの大きさの上限ではありません。消した領域はSQLiteの中で再利用され、ファイルは自動では縮みません。DBの実サイズ、WAL、複製を作る間の空き容量を確かめます。空きが無いと、画像以外の書き込みも失敗します。その場合は古い複製を消して空きを作ります。
- **メモリ**: 加工は同時に1件です。手元の測定で、4MB・1,250万画素の写真で約57MB、2,400万画素の通常のJPEGで約89MB、1,200万画素のプログレッシブ（4:4:4）で約225MBでした（[測定](experiments/media-image-processing.md)）。本番の値は実機で確かめ、小さなサーバーでは systemd の `MemoryMax=` を検討します。超えるとサイト全体が再起動します。
- **`/media/` のキャッシュ**: 公開の画像は `public, max-age=86400` です。公開を取り消しても、CDNとブラウザに残った分は最長1日表示され得ます。Browser Cache TTL を1日より長くすると、この期間も延びます。CDNの消去は作っていません。急ぐときはCDNの管理画面で消します。404は `no-store` で、公開した直後に404が残りません。Cloudflareは拡張子でキャッシュを決めるため、`/media/*.jpg`・`/media/*.png` は既定の設定でキャッシュされます。
- **前段の本文の上限**: 追加の経路は本文が約8MBになります。リバースプロキシを使うなら、`client_max_body_size` 等を `/admin/media` だけ広げます。
- **プライバシー**: 画像には人の顔や名札が写り得ます。削除した画像も、複製の保持期間のあいだ残ります。プライバシーポリシーは `minimal-web-kit-privacy` のスキルで見直してください。
- 取得・保存内容はデータ台帳の12節にあります。画像機能を有効にすると、静的書き出しは使えません。

## トップページを固定ページで書く場合（任意）

`make add-pages` で固定ページを有効にしたサイトでは、トップページ（`/`）を固定ページで書けます（[README](../README.md) の固定ページの節、[仕様](domain/pages.md) の PAGES-INV-15〜17）。

1. 管理画面かMCPで、トップに使う固定ページ（例: スラッグ `home`）を下書きで作り、プレビューで確かめます。
2. `.env` に `HOME_PAGE_SLUG=home` を書き、サービスを再起動します。スラッグの形が違う、固定ページの機能が無い、既存の経路（`privacy` 等）に当たるときは起動しません。
3. ページを公開すると、`/` がそのページになります。公開する前は、今のトップのままです。

- **キャッシュ**: 設定中は `/` を `no-store` で返します（公開・非公開をすぐ反映するため）。前段のCDNで `/` をキャッシュする規則を作っているなら、外します。
- **戻し方**: ページを非公開に戻すと、すぐ今のトップに戻ります。設定ごとやめるときは `HOME_PAGE_SLUG` を消して再起動します。`/{スラッグ}` から `/` への転送は一時的な転送（302）なので、ブラウザに残りません。
- **確かめ方**: `curl -sI https://example.com/` で `Cache-Control: no-store` と、`Set-Cookie` が無いことを見ます。

## 固定ページのリンクのプレビューを使う場合（任意）

本文に `リンク: https://…` の行を書くと、サーバーがリンク先の題名・説明・画像を取りに行きます（[README](../README.md) の固定ページの節、[仕様](domain/pages.md) の PAGES-INV-22〜26）。設定は要りません。行を書かなければ、外へ通信しません。

- **外への通信**: 取りに行くのは、管理者が保存・取り直し・MCPの作成と更新をした後だけで、サーバーの裏の処理が行います。サーバーから外向きの `https`（443番）の通信を許していない構成では、取得はすべて失敗し、文字のリンクで出ます。
- **相手に伝わるもの**: サーバーのIPアドレス、固定のUser-Agent（`minimal-web-kit-linkpreview`）、本文に書いたURL。閲覧者の情報は送りません。プライバシーポリシーの変更は通常要りません（閲覧者の情報の扱いは変わらない）。
- **画像の容量**: 取った画像は画像の機能に入り、全体の容量の上限に数えます。取り直しで使われなくなった画像は自動では消えないので、ときどき画像の管理の画面で確かめます。
- **停止**: 再起動の時に取りに行く途中だったリンクは、次の起動で続けて取ります。

## 共通認証の利用側でMCPを使う場合（任意）

ログインを認証基盤（共通認証の提供機能）に任せたサイト（利用側）でも、MCPを使えます（[README](../README.md) のMCPの節、[仕様](domain/federatedauth.md) の FEDAUTH-INV-10・11、[計画](plans/federated-mcp-plan.md)）。トークンは認証基盤が出し、利用側はMCPの要求のたびに認証基盤へ照会します。

1. **バックアップ**: 認証基盤と利用側の両方のバックアップを取ります（8節）。
2. **認証基盤を先に更新する**: 新しい版で起動すると、表に列が足されます（`auth_oidc_clients.agent_resource` 等。データは変えません）。認証基盤でもMCPを有効にしておきます（`make add-mcp`。機能のツールは「MCPの設定」で有効にするまで出ません）。
3. **利用側のMCPを許す**: 認証基盤のサーバーで `minimal-web-kit oidc-client-agent <利用側のclient_id> on` を実行します。`agent_resource: https://利用側/mcp` と出ます（`AUTH_ORIGIN` を設定した環境で実行します。無いと、認証基盤自身と比べられないので断ります）。
4. **接続を登録する**: 認証基盤の「MCPの設定」で、AIのクライアントの接続を登録し（今のものを使ってもよい）、使う人に利用を許可します。使う人には、認証基盤で利用側への利用許可（`oidc-grant`）も要ります。
5. **利用側に一度ログインする**: 使う人は、利用側に普通にログインして、利用側のアカウントを作っておきます（無いと、MCPの要求は401になります）。
6. **利用側を更新する**: 新しい版にして `make add-mcp` で有効にし、「MCPの設定」で使う機能を有効にします。利用側に新しい保存データは増えません。
7. **AIのクライアントでつなぐ**: 例えば Claude Code では、接続先のURLに `https://利用側/mcp`、`--client-id` に手順4のクライアントのID、`--callback-port` に手順4の接続の戻り先のポートを指定して足し、`/mcp` で認証します（認証基盤の接続の詳細に出るコマンドの、末尾の名前とURLを替えたものです）。claude.ai のカスタムコネクタでは、認証基盤で「claude.ai」を選んで登録した接続のIDを OAuth Client ID に、`https://利用側/mcp` をURLに入れ、Secretは空にします。認証基盤の画面でパスキーと同意を行います。

- **前段の制限**: 認証基盤の `/oidc/agent-check` は、利用側のサーバーからの通信です。管理画面の入口を絞っていても、ここは絞りません（6節の表）。
- **止め方**: 利用側のMCPを直ちに止めるには、認証基盤で `oidc-client-agent <利用側のclient_id> off` を実行します（その利用側向けのトークンも消えます）。利用者ごとに止めるなら、認証基盤で利用許可を取り消すか、利用側で利用者を停止します。どれも次の要求から効きます。
- **障害のとき**: 認証基盤が止まっている・利用側の資格情報が拒まれている間、利用側のMCPは503で、何も実行しません。ブラウザでのログインには影響しません。
- **戻し方**: 認証基盤を古い版へ戻しても、足した列は残ったまま古い版で動きます。利用側の照会は404になり、MCPは503で実行しません。

## お問い合わせを使う場合

`make add-contact` は管理者認証も有効にします。`/contact` の送信は、管理者認証と同じ `AUTH_ORIGIN` と比べて、他のサイトからの送信を拒否します（`Sec-Fetch-Site` を送らない古いブラウザからは送れません）。`/contact` はセッションもCookieも使わず、応答は `no-store` です。前段でキャッシュさせないでください。

- **前段のレート制限（推奨）**: アプリはIPアドレスを扱わないため、IPごとの連打は前段で抑えます。Cloudflareの無料プランのレート制限のルールは、1つだけ・条件はパスだけ（GETとPOSTを区別できない）・数える時間と止める時間は10秒です（2026-10-29に公式の資料で確認）。条件を `/contact` で始まるパスに限り、「同じIPから10秒に5回まで」のように掛けると、連打を少し抑えられます。
- **保持期間とバックアップ**: お問い合わせは受付から `CONTACT_RETENTION_DAYS`（既定90日）で消えます。対応中のものは最長 `CONTACT_ACTIVE_MAX_DAYS`（既定365日）まで残ります。8節の複製には、その複製の保持期間のあいだ残ります。プライバシーポリシーの雛形の表（自動で載る）に加え、サイト独自の説明で、合わせた最長の期間を書いてください。
- **受信箱を開ける人**: 既定はシステム管理者だけです。サイト管理者にも任せるなら `CONTACT_ROLES=admin,site_admin` を設定して再起動します。お客様の連絡先を読み、お問い合わせを削除できる人が増えるので、先にサイト管理者のアカウントの一覧を見直してください。戻すときは設定を外して再起動します。
- **効き目の確認**: 公開後しばらく、ログの `contact submission` の `result`（`saved`・`honeypot`・`too_fast`・`expired`・`bad_token`・`replayed`・`invalid_*`・`over_limit`）の件数を見ます。`honeypot` が人の送信らしい時間帯に多ければ、自動入力で見えない欄が埋まっている可能性があります。
- **到着に気づく**: 既定では通知が無いので、管理画面の受信箱を定期的に見てください。保持期間を過ぎると、未読のままでも消えます。Slack・Discord で新着の件数を受け取るなら、「運営者への通知」を設定します。
- 外部のCAPTCHA（Cloudflare Turnstile等）は、上の対策で防げなくなったときの最後の手段です。外部のスクリプトとJavaScriptが要るため、承認境界3・4に当たります。

## 運営者への通知（任意）

お問い合わせの新着や、パスキー・アカウントの変更などを、Slack か Discord で受け取ります。送るのはサイト名・出来事の種類・件数・時刻だけです（[仕様](domain/notify.md)）。複数のサイトで同じ URL を使えば、1つのチャンネルに集まります。

1. Webhook を作る。Slack は、Slack のアプリの「Incoming Webhooks」を有効にし、投稿するチャンネルを選んで URL（`https://hooks.slack.com/services/…`）を得ます。Discord は、チャンネルの設定の「連携サービス」→「ウェブフック」で URL（`https://discord.com/api/webhooks/…`）を得ます。URL を知る人は誰でもそのチャンネルに投稿できるので、秘密として扱います。
2. URL をファイルに置く。チャットや履歴に URL を残さないよう、エディタで書きます。

   ```sh
   sudo install -m 0600 -o mwk -g mwk /dev/null /etc/minimal-web-kit/notify-webhook-url
   sudoedit /etc/minimal-web-kit/notify-webhook-url   # URL を1行で書く
   ```

3. `/etc/minimal-web-kit/env` に足して、再起動する。`SITE_NAME` が無いと起動しません（同じチャンネルでサイトを見分けるため）。

   ```sh
   NOTIFY_WEBHOOK_URL_FILE=/etc/minimal-web-kit/notify-webhook-url
   SITE_NAME=サイトの名前
   ```

4. 確かめる。再起動から約1分後に「[サイトの名前] 起動しました。」が届きます。届かなければ、`journalctl -u minimal-web-kit` で `notify send failed`（応答のコードか `connection`）と `notify webhook gone`（URL が消された。再起動まで送らない）を探します。URL の形や権限が違えば、起動の時点で `notify setup failed` で止まります。

- **届くもの**: お問い合わせの新着（1時間ごと。スパムを含むことがある）、パスキーの登録・削除・無効化、アカウントの作成・削除・権限の変更・停止・再開、登録URLの発行、AIエージェントの接続の承認、MCPの設定の変更、認証の拒否の連続（10分に10件以上）、予期しない停止、物販の注文の新着・注文の無い支払い・メールの送信エラー（送り直しをやめたとき）・鍵か設定の誤りによるメールの停止、起動。覚えのない操作の通知が来たら、管理画面とログを確かめてください。
- **送信の通信**: サーバーから `hooks.slack.com` か `discord.com` へ HTTPS で送ります。外向きの通信を絞っている場合は許可します。環境変数のプロキシの設定（`HTTPS_PROXY`）に従います。
- **停止の時間**: 停止のときは、まとめ待ちの件数を最大5秒かけて送ります。処理中のリクエストを待つ時間（最大10秒）と合わせて、systemd の停止の待ち時間（既定90秒）に収まります。強制終了のときと、停止の途中で送信に失敗したとき（停止の途中は送り直しません）は、まとめ待ちの件数（最大1時間分）が失われます。お問い合わせ自体はDBに残ります。
- **外部に残るもの**: サイト名、出来事の種類と件数、時刻が、Slack・Discord に残ります。個人の情報は送らないので、プライバシーポリシーの変更は通常要りません。
- **止める**: `NOTIFY_WEBHOOK_URL_FILE` の行を消して再起動します。URL が漏れたら、Slack・Discord の側で Webhook を消して作り直し、ファイルを書き換えて再起動します。
- **サブコマンド**（`auth-recover`・`agent-client` 等）の操作は知らせません。

## お知らせのLINEでの一斉配信（任意）

公開中のお知らせの題名と URL を、LINE 公式アカウントの友だち全員に一斉送信します。管理画面の記事の編集の画面から、確認の画面で文面を見てから、1記事に1回だけ送ります（[仕様](domain/news.md) の NEWS-INV-19〜25）。

1. LINE 公式アカウントで Messaging API を有効にし、LINE Developers コンソールのそのチャネルで、チャネル ID とチャネルシークレットを確かめる（画面の名前は LINE の側で変わることがあります）。チャネルシークレットを知る人は誰でもトークンを発行して友だち全員に送れるので、秘密として扱います。キットは送るたびに15分有効のトークンを発行して使い捨て、長期のチャネルアクセストークンは使いません。
2. チャネルシークレットをファイルに置く。チャットや履歴に残さないよう、エディタで書きます。

   ```sh
   sudo install -m 0600 -o mwk -g mwk /dev/null /etc/minimal-web-kit/line-channel-secret
   sudoedit /etc/minimal-web-kit/line-channel-secret   # チャネルシークレットを1行で書く
   ```

3. `/etc/minimal-web-kit/env` に足して、再起動する。`SITE_URL`（記事の URL を作る）と `SITE_NAME`（文面の先頭に出す）が無いと起動しません。

   ```sh
   LINE_CHANNEL_ID=チャネルID（数字）
   LINE_CHANNEL_SECRET_FILE=/etc/minimal-web-kit/line-channel-secret
   SITE_URL=https://example.com
   SITE_NAME=サイトの名前
   ```

4. 確かめる。公開中の記事の編集の画面に「LINEで一斉配信する」のボタン（緑）が出ます。試すときは、友だちが自分だけの LINE 公式アカウントで配信してください（取り消せません）。`journalctl -u minimal-web-kit` の `news line broadcast` の `result` で結果が分かります（`sent`・`already_accepted` は送信済み、`token_failed` はチャネル ID かシークレットの誤りか通信の失敗、`rejected`・`rate_limited` は LINE が断った、`uncertain` は受け付けたか分からない）。設定の形や権限が違えば、起動の時点で止まります。

- **送るもの**: サイト名・題名・記事の URL の1通だけです。本文・画像は送りません。通知は毎回届きます。送った文面は取り消せず、LINE の側と友だちのトークに残ります。
- **通数**: 友だちの人数ぶん、LINE 公式アカウントの月の通数を使います（ブロックした人は数えない）。上限を超えると LINE が断り、送られません。プランと通数は LINE 公式アカウントの管理画面で確かめます。
- **結果が分からないとき**: 時間切れや LINE の障害で結果が分からなければ、記事の編集の画面に期限（最初の送信から23時間）が出ます。その前にもう一度配信すると、すでに届いていれば LINE が2回目を止めるので、同じメッセージが2通届くことはありません（キットは同じ再送の鍵で送り直します）。期限を過ぎたら、2通届くのを防げないため、キットからは配信しません。LINE 公式アカウントの管理画面か友だちのトークで確かめ、届いていなければ LINE の管理画面から送ってください。
- **送信の通信**: サーバーから `api.line.me` へ HTTPS で送ります（トークンの発行と一斉送信の2つの URL だけ）。外向きの通信を絞っている場合は許可します。環境変数のプロキシの設定（`HTTPS_PROXY`）に従います。
- **個別のやり取り**: キットは個別の送信・友だちの管理・リッチメニューを扱いません。LINE 公式アカウントの管理画面かアプリのチャットで行います。
- **プライバシーポリシー**: キットは友だちの情報を受け取りません。LINE 公式アカウントを運営すること自体の説明（友だちの情報を LINE が扱うこと等）は、運営者が自分のポリシーで書きます。
- **止める**: `LINE_CHANNEL_ID` と `LINE_CHANNEL_SECRET_FILE` の行を消して再起動します。送った記録はDBに残ります。チャネルシークレットが漏れたら、LINE Developers コンソールで発行し直し、ファイルを書き換えて再起動します。発行済みのトークンは取り消せませんが、15分で切れます。

## WordPressからの移行

`cmd/wpimport` は、WordPressの書き出し（WXR）と、手元に取ったアップロードのフォルダから、お知らせ・固定ページ・画像へ移す道具です。サーバーとは別の実行ファイルで、外部へ通信しません。設計と決めたことは [wordpress-import-plan.md](plans/wordpress-import-plan.md)。

### 移るもの・移らないもの

| WordPress | キット | 扱い |
|---|---|---|
| 投稿（公開・予約・下書き・承認待ち） | お知らせの下書き | 段落・行・リンクだけ。見出しは段落、リストは「・」の行、表は「 / 」でつないだ行になる。カテゴリを1つ（未分類を除き、Yoastの主カテゴリがあればそれ）。公開日時は残す |
| 固定ページ（同上） | 固定ページの下書き | 見出し・段落・リスト・表・リンク・強調・画像の行。親子は1階層になる。使えないスラッグは `page-<ID>` |
| 添付のJPEG・PNG | 画像 | 画像機能と同じ縮小・再エンコード（EXIFを落とす）。説明は代替テキスト → 本文の alt → キャプション → 仮の文 |
| アイキャッチ | お知らせの代表画像 | 無ければ本文の最初の画像 |
| お知らせの本文の途中の画像 | 移さない | 報告に記事ごとの旧URLと説明を出す |
| パスワード保護の記事 | 保護なしの下書き | 報告に出す。転送の対象にしない |
| 非公開・ゴミ箱、メニュー、その他の投稿タイプ（お問い合わせのプラグインの受信等） | 移さない | 種類と件数だけ報告する。題名は出さない |
| コメント、作者（名前・メールアドレス） | 移さない | 読み飛ばし、値を持たない |
| WebP・GIF・SVG・PDF・動画・音声 | 移さない | 拡張子ごとの件数を報告する。必要なら手で変換して画像機能で足す |
| テーマ・ページビルダーの見た目、プラグインの機能、ショートコード（`[caption]`・`[gallery]` 以外） | 移さない | 表示の時に中身を作るブロック（最新の投稿・検索等）は名前と数を報告する |
| タグ、2つ目以降のカテゴリ | 移さない | 数を報告する |

### 手順

1. **準備（手元）**: WordPressの管理画面の「ツール → エクスポート」で「すべてのコンテンツ」を書き出す。`wp-content/uploads` をフォルダごと手元に取る（FTP・ホスティングの管理画面等。道具はダウンロードしない）。キットの側で、移す先の機能を有効にしておく（`make add-news`・`make add-pages`・`make add-media`）。表の無い機能の記事は取り込まず、報告に出す。
2. **道具を作る**: `CGO_ENABLED=0 go build -trimpath -o bin/wpimport ./cmd/wpimport`（サーバーと同じ `GOOS`・`GOARCH` で）。
3. **試しの実行**: 8節の複製を手元に取り、それに対して試す。DBは変えず、報告だけを書きます。画像も実際に加工するので、容量の上限（`MEDIA_TOTAL_LIMIT_MB`。サーバーと同じ値を環境変数で渡す）に当たるかが分かります。

   ```sh
   bin/wpimport -wxr export.xml -uploads ./uploads -db backup.db -report report-dry.md -dry-run
   ```

   報告の「記事ごと」「移せなかった画像」「お知らせの本文から外した画像」を読み、移らない物を確かめます。古いサイトが `www` の有り無しや `http` でも配信していたなら、`-old-origin` を複数指定します（既定は書き出しの `base_blog_url`）。画像のURLが `/wp-content/uploads/` の下でなければ、`-uploads-url` で接頭辞を指定します。
4. **取り込み（サーバー）**: サーバーを止め（同時の書き込みを避ける。止めないと複製を作れないことがあります）、8節のバックアップを取ってから実行します。稼働DBは読むだけで、`-out` の作業DBに取り込みます（読むために、稼働DBの横に `-wal`・`-shm` の空のファイルができることがあります。稼働DBの中身は変わりません）。

   ```sh
   sudo systemctl stop minimal-web-kit
   sudo -u mwk sh -c 'set -a; . /etc/minimal-web-kit/env; exec /usr/local/bin/wpimport -wxr /tmp/export.xml -uploads /tmp/uploads -db /var/lib/minimal-web-kit/app.db -out /var/lib/minimal-web-kit/app.import.db -report /tmp/report.md -redirects /tmp/redirects.csv -map /var/lib/minimal-web-kit/wpimport-map.csv -new-origin https://example.com'
   ```

   失敗したら作業DBは消え、稼働DBはそのままです。成功したら、8節の「戻す」と同じ手順で、作業DBを稼働DBの位置に置き換えます。置き換える前の稼働DBは、`before-restore-...` のディレクトリに移行前の複製として残ります。

   ```sh
   sudo sh -eu -s -- /var/lib/minimal-web-kit/app.import.db <<'EOF'
   if systemctl is-active --quiet minimal-web-kit; then exit 1; fi
   /usr/local/bin/minimal-web-kit verify-backup "$1"
   cd /var/lib/minimal-web-kit
   saved=before-restore-$(date +%Y%m%d-%H%M%S)
   mkdir -m 0700 "$saved"
   cp -p app.db "$saved/"
   for f in app.db-wal app.db-shm; do
     if [ -e "$f" ]; then cp -p "$f" "$saved/"; fi
   done
   install -m 0600 -o mwk -g mwk "$1" app.db.restore
   rm -f app.db-wal app.db-shm
   mv app.db.restore app.db
   rm "$1"
   EOF
   sudo systemctl start minimal-web-kit
   ```
5. **確かめる**: サーバーを起動し、管理画面で下書きを開いて、本文・画像・カテゴリを確かめてから公開します。取り込んだ記事は全部下書きです。仮の説明の画像は、報告の一覧から説明を書き直します。本文に個人情報が無いかも、人が確かめます（道具は作者とコメントを移しませんが、本文の中は確かめません）。
6. **転送（Cloudflare）**: 移行先を公開して確かめた後に、`-redirects` のCSVを Cloudflare の「一括リダイレクト（Bulk Redirects）」の一覧に読み込み、一括リダイレクトのルールで有効にします（[公式の案内](https://developers.cloudflare.com/rules/url-forwarding/bulk-redirects/)）。全件下書きのまま有効にすると、古いURLが404へ転送されます。先に1件で試し、日本語のスラッグの記事が転送されるか（パーセント符号化の扱い）を確かめます。CSVは見出しの行の無い7列（旧URL・新URL・301・4つの FALSE）で、旧URLはスキームを除いた「ホスト＋パス」です（http と https の両方に当たる）。転送の対象は、公開・予約公開で保護の無い記事と、取り込んだ画像の旧URL（元の画像と、本文に出た小さい版）です。画像は、使っている記事を公開するまで404です。画像を古いサイトとは別のホスト（CDN等）から配信していた場合、そのホストはCloudflareの外のため、画像の行は出しません。無料プランは一括転送の合計が10,000件まで、クエリ（`?p=` 等）は旧URLに書けません（2026-11-03に公式の資料で確認）。
7. **後片付け**: 確かめたら、手元とサーバーの WXR・アップロードのフォルダの複製・試しに使ったDBの複製・移行前の稼働DBを消します。WXRには作者のメールアドレスやコメントが入っています。対応表（`-map`）は、二重に取り込まないための印なので、移行を終えるまで残します。題名や個人情報は書いていません。

- **検証した範囲（2026-11-03、手元）**: お知らせ・固定ページ・画像を有効にしたサーバーで、手順2〜5を手元のコマンドに置き換えて通した（WordPressの公式のテーマの試験データ。お知らせ58件・固定ページ21件・画像17枚。取り込みは0.9秒、道具のメモリの最大値は44MB）。稼働DBの中身が変わらないこと、置き換えた後にサーバーがエラーなく起動すること、管理画面から公開した記事・固定ページの表示、転送のCSVの転送先が公開した記事で200になることを確かめた。systemd・sudo・ファイルの所有者、Cloudflareの一括転送、日本語のスラッグの転送、実際のサイトの書き出し、大きな写真（数MB）の多いサイトでのメモリは確かめていない（画像は1枚ずつ加工するため、メモリは最大の1枚で決まる）。
- 同じ対応表のパスがあると、道具は止まります。誤って2回取り込んだときは、移行前の複製へ戻します。途中からの再開や、後日の差分の追加はできません。
- 道具の報告・CSV・対応表・標準出力には、取り込んだ記事の題名と、外した画像の旧URL・説明のほかは、本文も個人情報も書きません。取り込まなかった記事は題名も書きません。
