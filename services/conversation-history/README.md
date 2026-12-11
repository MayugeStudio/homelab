# 会話履歴の閲覧

Windows の T3 Code からホームラボの会話を取り込み、ラズパイで配信する。スマホからラボ内の HTTPS に接続して、一覧と会話の本文を読む。[要件定義書](要件定義書.md)

## 配置する

ラズパイで Caddy と Unbound が稼働していることを確認する。制御側に、閲覧アプリの非公開リポジトリから `receive.py` を用意する。同期用の鍵は、Windows で新しく作った Ed25519 鍵を使う。ラズパイでの鍵の権限は、会話ページの受け取りに限る。

次の変数を、Git の外にある制御側の設定ファイルで渡す。

| 変数 | 内容 |
| --- | --- |
| `conversation_history_src` | 制御側で `receive.py` を置いたフォルダ |
| `conversation_history_hostname` | ラボ内で使う名前。例は `conversation-history.example.com` |
| `conversation_history_password_hash` | 閲覧ユーザー `reader` のパスワードを bcrypt でハッシュ化した値 |
| `conversation_history_upload_key` | 同期用の SSH 公開鍵の 1 行 |
| `conversation_history_project_id` | T3 Code のホームラボプロジェクト ID |
| `conversation_history_ca_export` | 制御側に取得する公開ルート証明書のパス。必要なときに指定する |
| `conversation_history_mobile_hostname` | スマホ用の入口を有効にする制御端末の Tailscale のマシン名。例は `desktop` |
| `conversation_history_mobile_ip` | 同じ制御端末の Tailscale IPv4。スマホ用の入口を使うときに指定する |

`ansible/` から、普段使う制御側のインベントリを指定して実行する。

```sh
ansible-playbook -i ../inventory/hosts.yml -i "$HOME/.config/homelab/ansible-hosts.yml" \
  playbooks/collect_state.yml --limit localhost,pi-cachedns \
  -e homelab_collect_conversation_history_preflight=true
ansible-playbook -i ../inventory/hosts.yml -i "$HOME/.config/homelab/ansible-hosts.yml" \
  site.yml --limit pi-cachedns --tags conversation_history \
  -e @"$HOME/.config/homelab/conversation-history.json"
```

Windows の同期手順は、閲覧アプリの README を参照する。

## スマホで開く

スマホを制御端末と同じ Tailscale ネットワークにつなぐ。制御端末のユーザーセッションで、ラズパイへの転送を起動しておく。スマホが Caddy の内部 CA を信頼していることを確かめる。[Caddy の公開ルート証明書の扱い](../caddy/README.md#利用端末での信頼)

`https://desktop:8443/` の形式で設定した名前を開く。MagicDNS がマシン名を解決する。ユーザー名 `reader` と閲覧用パスワードを入力すると、同期済みの一覧を読める。ラボ内の DNS が直接使える端末では、ラズパイに設定したラボ内の名前も使える。[MagicDNS の名前解決](https://tailscale.com/docs/features/magicdns)

## 配信を止める

Windows の同期タスクを停止する。制御端末では `systemctl --user disable --now homelab-conversation-history.socket` を実行する。ラズパイの `/etc/caddy/conf.d/conversation-history.caddy` と `/etc/unbound/unbound.conf.d/homelab-conversation-history.conf` を外す。両方の設定を検証してから再読み込みする。再開しない場合は、同期アカウントの公開鍵を外し、`/srv/conversation-history/data` にある配信済みの会話ページを削除する。
