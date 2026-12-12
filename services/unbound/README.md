# Unbound のラボ内ゾーン

ラボの正引きと逆引きのゾーンを `pi-cachedns` の Unbound から返す。ゾーンファイルと、それを参照する `lab.conf` は制御端末の非公開フォルダに置く。元の設定は `collect_state.yml` を使って確認する。

## 反映

先に本番とは別のポートで Unbound を起動し、候補の正引きと逆引き、既存の名前、外部名の解決を確認する。候補の `lab.conf` にはゾーンファイルの配置先 `/etc/unbound/homelab-zones/<版>/` を指定する。`auth-zone` にはローカルのファイルを指定する。

制御端末の設定には、`unbound_release_id` にファイルの内容から求めた SHA-256、`unbound_release_source` に候補の絶対パス、`unbound_previous_config_sha256` に収集時の `lab.conf` の SHA-256 を指定する。`unbound_zone_files` は候補のゾーンファイル名の一覧。`unbound_zone_probes` は確認する DNS の `name`、`type`、`answers` の一覧。

```sh
ansible-playbook -i inventory/hosts.yml -i "$HOME/.config/homelab/ansible-hosts.yml" \
  ansible/playbooks/unbound_zones.yml -e "@$HOME/.config/homelab/unbound-zones/active.json"
```

プレイブックは正引きと逆引きを照合する。切り替えに失敗した場合は、退避した `lab.conf` を読み直す。反映後はラボ内の端末から、普段使う名前と secowl の HTTPS を確認する。
