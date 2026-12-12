# Ansible

このフォルダの使い道は 2 つある。

- 設定するときに、実機を読み取る（`playbooks/collect_state.yml`）。読み取り専用
- ラズパイにサービスを置く（`site.yml`）。ラズパイの設定を変えるので、管理者の許可を得てから流す

## 準備

制御側には WSL の Ubuntu、Linux、または Mac と、Python 3.11 以上を使う。以下のコマンドはこのリポジトリのルートで実行する。

```sh
python3 -m venv .venv
. .venv/bin/activate
pip install ansible-core ansible-pylibssh
cd ansible
export ANSIBLE_CONFIG="$PWD/ansible.cfg"
ansible-galaxy collection install -r requirements.yml -p collections
ansible-playbook playbooks/collect_state.yml --syntax-check
```

接続先は `../inventory/hosts.yml` の 1 つだけ。Windows のファイルシステム上から WSL で実行するときも、上の `ANSIBLE_CONFIG` の指定でリポジトリ内の設定を読み込める。

## 実機を読み取る

非公開の兄弟リポジトリ `homelab-private/inventory/` に同じ機器 ID の接続情報を置く。パスワードや IOS の enable パスワードは Ansible Vault で管理し、SSH 鍵を使う場合は SSH エージェントで渡す。RouterOS の出力が折り返されるときは、非公開インベントリでユーザー名に `+cet1024w` を付ける。接続前に機器の SSH ホスト鍵の指紋を信頼できる経路で確認し、制御側の `known_hosts` に登録する。

```sh
# ansible/ で実行
ansible-playbook -i ../inventory/hosts.yml -i ../../homelab-private/inventory/ \
  playbooks/collect_state.yml --ask-vault-pass
```

Vault を使わない場合は `--ask-vault-pass` を省く。プレイブックは機器の状態を表示コマンドと facts で読み取る。IOS の旧式 SSH アルゴリズムは IOS グループに限って使う。

Linux の 1 台だけを詳しく読む場合は、`--limit localhost,pi-cachedns -e homelab_collect_details=true` を付ける。追加の読み取りでは、ディスク、PCI 機器、ボードの型番、Docker と Compose の状態、Docker ネットワークの種類、対話なしで sudo が使えるかを確認する。sudo が使える場合は、待ち受けポートのプロセスと blog-editor の直近のログも取得する。

DNS の設定を確認するときは、対象を絞って `-e homelab_collect_dns=true` を付ける。sudo で Unbound の設定と参照先、BIND の設定とゾーン一覧を読み取る。BIND のゾーンを展開する場合は、`homelab_collect_bind_zones` にゾーンの `name` と、実機で確認したゾーンファイルの絶対 `path` を指定する。

収集した生データは `HOMELAB_RAW_STATE_DIR`、または `../homelab-private/raw-state/` の下に UTC の収集日と機器 ID ごとに保存する。同じ日の再収集では各機器の同名ファイルを更新するため、収集は一度に一つ実行する。生データや認証情報は非公開側で管理し、Git には載せない。読み取るのは設定するときで、正本と見比べるために使う。

## ラズパイにサービスを置く

| ロール | 中身 |
| --- | --- |
| `docker` | docker と compose がなければ入れる（secowl と anki のラズパイ） |
| `anki` | `services/anki/` を `/opt/anki` に送って起動する |
| `secowl` | 制御側の `~/Documents/programming/secowl` を rsync で送って起動する。private のリポジトリなので、ラズパイでは clone しない |
| `caddy` | 稼働中の secowl にラボ内 HTTPS の入口を追加し、Unbound に名前を登録する。`caddy_secowl_hostname` を指定したときに使う |
| `blog_editor` | 制御側で arm64 向けにビルドして送る。`blog` ユーザーの鍵を、MayugeStudio/blog に読み取り専用の deploy key として `gh` で登録し、clone して systemd で起動する |

配置先は、[インベントリ](../inventory/hosts.yml) の `blog_editor`、`secowl`、`anki`、`tailscale` のグループで決まる。

前提:

- 制御側からラズパイに SSH で入れる。ユーザー名と鍵は `~/.ssh/config` に書く。ラズパイでは sudo が使える
- 制御側に secowl と blog-editor が clone してあり、`gh` にログインしている。clone した場所は、既定では `~/Documents/programming/` の下。違う場所なら、非公開側のインベントリで `secowl_src` と `blog_editor_src` を設定する

パスワードはリポジトリに置かず、環境変数で渡す。

```sh
cd ansible
read -rs ANKI_SYNC_USER1 && export ANKI_SYNC_USER1             # 「ユーザー名:パスワード」を入力する
read -rs BLOG_EDITOR_PASSWORD && export BLOG_EDITOR_PASSWORD   # blog-editor のパスワードを入力する
ansible-playbook -i ../inventory/hosts.yml -i ../../homelab-private/inventory/ site.yml
```

サービスを 1 つだけ置くときは、`--limit pi-cachedns --tags anki` のように対象の機器とサービスを指定する。タグは `anki`、`secowl`、`blog_editor`、`tailscale` を使う。Anki と secowl のタグには Docker の準備も含まれる。Tailscale の初回登録は [Tailscale の手順](../services/tailscale/README.md) を参照する。反映する前に `--list-tasks` を付けて対象の作業を確認できる。

稼働中の secowl に HTTPS だけを足す場合は `--tags caddy` を使う。[Caddy の手順](../services/caddy/README.md)

2026-12-04 に、Colima の使い捨て VM（Ubuntu 24.04、arm64）をラズパイの代わりにして確かめた。

- `docker`、`anki`、`secowl`: 2 回流してエラーなし。anki は同期のログインができ、secowl は HTTP 200 を返した。`.env` は 0600
- `blog_editor`: 文法のチェックだけ。GitHub に deploy key を登録するので、まだ流していない

注意:

- `anki` と `secowl` は `build: always` なので、毎回作り直されて changed になる。更新を確実に反映するため
- secowl と blog-editor は、同じラズパイに置く。どちらも既定は 8080 なので、`inventory/hosts.yml` の `blog_editor_port` で、blog-editor を 8082（プレビューは 8083）にずらした

## 公開前に確認する

リポジトリのルートに戻り、Go 1.24 以上で実行する。

```sh
go run ./tools/labdata validate
go run ./tools/gen_docs
go run ./tools/gen_docs --check
go run ./tools/privacy_check --all
go run ./tools/export_diagrams --check
```

公開したくない固有名詞などは非公開側の `privacy/denylist.txt` に 1 行に 1 語ずつ書く。別のファイルを使う場合は `HOMELAB_PRIVACY_DENYLIST` にそのパスを設定する。リストが見つからない場合、`privacy_check` は注意を表示して、パターンによる検査を続ける。

図を更新したら `go run ./tools/export_diagrams` で SVG を生成する。Draw.io Desktop を自動で見つけられない場合は `DRAWIO_BIN` に実行ファイルを指定する。公開前には生成ファイルの差分も読み、機器名や自由記述欄に公開する意図のない情報が残っていないか確認する。

コミット前にステージ済みの内容を検査するフックは、リポジトリのルートで次のように有効化できる。正本、構成図の見た目、または生成結果にステージされていない変更があると、フックはコミットを止める。ステージした Draw.io の図には、全ページの SVG もステージする。Linux では必要に応じて先に `chmod +x .githooks/pre-commit` を実行する。

```sh
git config --local core.hooksPath .githooks
```
