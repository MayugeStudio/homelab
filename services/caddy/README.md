# Caddy

ラボ内の端末から、secowl をポート番号なしの HTTPS で開く。Unbound が名前をラズパイの IPv4 に向ける。Caddy はその IPv4 の TCP 443 番で受け、同じ機器の `127.0.0.1:8080` へ転送する。既存の secowl の起動設定や、ほかのアプリの経路は今回の設定に含めない。

## Let’s Encrypt で使う

公開 DNS の DNS-01 で、secowl の名前一つの証明書を発行する。Certbot はラズパイで動かす。Cloudflare の対象ゾーンに絞った `Zone:Zone:Read` と `Zone:DNS:Edit` の API トークンを、root だけが読める設定ファイルに置く。公開 DNS に検証用 TXT が一時的に置かれる。ラボの接続には Unbound の A レコードを使う。[Certbot の Cloudflare プラグイン](https://certbot-dns-cloudflare.readthedocs.io/en/stable/)

ラズパイに `certbot` と `python3-certbot-dns-cloudflare` をパッケージから入れる。`--cert-name` と `-d` には、Caddy で使う同じ名前を指定する。まず `--dry-run` を足して試し、成功後に外して発行する。

```sh
sudo certbot certonly --dns-cloudflare \
  --dns-cloudflare-credentials /etc/letsencrypt/dns-credentials/secowl-cloudflare.ini \
  --cert-name secowl.example.com -d secowl.example.com
```

発行後、`ansible/` で対象の Caddy ロールを実行する。インベントリの `caddy_secowl_letsencrypt: true` により、Certbot の証明書を使う。

```sh
ansible-playbook -i ../inventory/hosts.yml -i "$HOME/.config/homelab/ansible-hosts.yml" \
  site.yml --limit pi-cachedns --tags caddy -e caddy_secowl_hostname=secowl.example.com
curl https://secowl.example.com/
```

`certbot.timer` が自動更新する。更新用のフックが、secowl の証明書を取得したときに Caddy に再読込を指示する。`sudo certbot renew --cert-name secowl.example.com --dry-run --run-deploy-hooks` で、更新の試行と現在の証明書の再読込を確認できる。[Certbot の更新手順](https://eff-certbot.readthedocs.io/en/stable/using.html#renewing-certificates)

## 内部 CA で使う

事前に `collect_state.yml` を `--limit localhost,pi-cachedns -e homelab_collect_caddy_preflight=true` で実行する。初回は Caddy が未導入で、TCP 443 番が空き、Unbound が稼働していることを確かめる。`/etc/unbound/unbound.conf.d/*.conf` を読み込む構成で、追加する名前がまだ使われていないことを確かめる。

`ansible/` で実行する。`secowl.example.com` はラボで使う名前に置き換える。接続情報は普段の制御側インベントリを使う。

```sh
ca_dir=$(mktemp -d)
ansible-playbook -i ../inventory/hosts.yml -i "$HOME/.config/homelab/ansible-hosts.yml" \
  site.yml --limit pi-cachedns --tags caddy \
  -e caddy_secowl_hostname=secowl.example.com \
  -e caddy_secowl_letsencrypt=false \
  -e "caddy_secowl_ca_export=$ca_dir/root.crt"
```

先に Caddy が HTTPS で secowl を返すことを確認し、その後に Unbound を再読み込みする。利用端末をラボ内 DNS につなぎ、既存の名前解決と secowl の URL を確認する。

```sh
curl --cacert "$ca_dir/root.crt" https://secowl.example.com/
```

## 利用端末での信頼

ブラウザーで使う端末には、信頼できる経路で取得した `root.crt` をルート CA の公開証明書として登録する。CA の秘密鍵とサーバー証明書の秘密鍵は Caddy のデータ領域で保護する。データ領域を引き継ぐと、同じ CA を復元できる。[Caddy の内部 CA](https://caddyserver.com/docs/running#local-https-with-systemd)

## 切り替えを戻す

Let’s Encrypt から内部 CA へ戻す場合は、インベントリの `caddy_secowl_letsencrypt` を `false` にして Caddy ロールを実行する。内部 CA での HTTPS を確認した後、Certbot から Caddy を再読込するフックが外れる。

今回追加する DNS 設定は `/etc/unbound/unbound.conf.d/homelab-secowl.conf` にある。これを取り除き、`unbound-checkconf` で検査してから Unbound を再読み込みする。Caddy を停止し、自動起動を無効にする。secowl は元の HTTP の入口で利用できる。
