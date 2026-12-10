# Caddy

ラボ内の端末から、secowl をポート番号なしの HTTPS で開く。Unbound が名前をラズパイの IPv4 に向ける。Caddy はその IPv4 の TCP 443 番で受け、同じ機器の `127.0.0.1:8080` へ転送する。既存の secowl の起動設定や、ほかのアプリの経路は今回の設定に含めない。

## 導入

事前に `collect_state.yml` を `--limit localhost,pi-cachedns -e homelab_collect_caddy_preflight=true` で実行する。初回は Caddy が未導入で、TCP 443 番が空き、Unbound が稼働していることを確かめる。`/etc/unbound/unbound.conf.d/*.conf` を読み込む構成で、追加する名前がまだ使われていないことを確かめる。

`ansible/` で実行する。`secowl.example.com` はラボで使う名前に置き換える。接続情報は普段の制御側インベントリを使う。

```sh
ca_dir=$(mktemp -d)
ansible-playbook -i ../inventory/hosts.yml -i "$HOME/.config/homelab/ansible-hosts.yml" \
  site.yml --limit pi-cachedns --tags caddy \
  -e caddy_secowl_hostname=secowl.example.com \
  -e "caddy_secowl_ca_export=$ca_dir/root.crt"
```

先に Caddy が HTTPS で secowl を返すことを確認し、その後に Unbound を再読み込みする。利用端末をラボ内 DNS につなぎ、既存の名前解決と secowl の URL を確認する。

```sh
curl --cacert "$ca_dir/root.crt" https://secowl.example.com/
```

## 利用端末での信頼

ブラウザーで使う端末には、信頼できる経路で取得した `root.crt` をルート CA の公開証明書として登録する。CA の秘密鍵とサーバー証明書の秘密鍵は Caddy のデータ領域で保護する。データ領域を引き継ぐと、同じ CA を復元できる。[Caddy の内部 CA](https://caddyserver.com/docs/running#local-https-with-systemd)

## 切り替えを戻す

今回追加する DNS 設定は `/etc/unbound/unbound.conf.d/homelab-secowl.conf` にある。これを取り除き、`unbound-checkconf` で検査してから Unbound を再読み込みする。Caddy を停止し、自動起動を無効にする。secowl は元の HTTP の入口で利用できる。
