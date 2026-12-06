# Ansible で機器を読み取る

制御側には WSL の Ubuntu または Linux と Python 3.11 以上を使う。以下のコマンドはこのリポジトリのルートで実行する。

```sh
python3 -m venv .venv
. .venv/bin/activate
python -m pip install -r requirements-dev.txt ansible-core ansible-pylibssh
cd ansible
export ANSIBLE_CONFIG="$PWD/ansible.cfg"
ansible-galaxy collection install -r requirements.yml -p collections
ansible-playbook playbooks/collect_state.yml --syntax-check
```

## 収集する

Windows のファイルシステム上から WSL で実行するときも、上の `ANSIBLE_CONFIG` の指定でリポジトリ内の設定を読み込める。

非公開の兄弟リポジトリ `homelab-private/inventory/` に同じ機器 ID の接続情報を置く。パスワードや IOS の enable パスワードは Ansible Vault で管理し、SSH 鍵を使う場合は SSH エージェントで渡す。RouterOS の出力が折り返されるときは、非公開インベントリでユーザー名に `+cet1024w` を付ける。接続前に機器の SSH ホスト鍵の指紋を信頼できる経路で確認し、制御側の `known_hosts` に登録する。

```sh
# ansible/ で実行
ansible-playbook -i ../inventory/hosts.yml -i ../../homelab-private/inventory/ \
  playbooks/collect_state.yml --ask-vault-pass
```

Vault を使わない場合は `--ask-vault-pass` を省く。プレイブックは機器の状態を表示コマンドと facts で読み取る。IOS の旧式 SSH アルゴリズムは IOS グループに限って使う。

収集した生データは `HOMELAB_RAW_STATE_DIR`、または `../homelab-private/raw-state/` の下に UTC の収集日と機器 ID ごとに保存する。同じ日の再収集では各機器の同名ファイルを更新するため、収集は一度に一つ実行する。生データや認証情報は非公開側で管理し、Git には載せない。読み取るのは設定するときで、正本と見比べるために使う。

## 公開前に確認する

リポジトリのルートに戻って実行する。

```sh
python -m tools.labdata validate
python -m tools.gen_docs
python -m tools.gen_docs --check
python -m tools.privacy_check --all
python -m tools.export_diagrams --check
```

公開したくない固有名詞などは非公開側の `privacy/denylist.txt` に 1 行に 1 語ずつ書く。別のファイルを使う場合は `HOMELAB_PRIVACY_DENYLIST` にそのパスを設定する。リストが見つからない場合、`privacy_check` は注意を表示して、パターンによる検査を続ける。

図を更新したら `python -m tools.export_diagrams` で SVG を生成する。Draw.io Desktop を自動で見つけられない場合は `DRAWIO_BIN` に実行ファイルを指定する。公開前には生成ファイルの差分も読み、機器名や自由記述欄に公開する意図のない情報が残っていないか確認する。

コミット前にステージ済みの内容を検査するフックは、リポジトリのルートで次のように有効化できる。正本と生成した Markdown にステージされていない変更があると、フックはコミットを止める。ステージした Draw.io の図には、全ページの SVG もステージする。Linux では必要に応じて先に `chmod +x .githooks/pre-commit` を実行する。

```sh
git config --local core.hooksPath .githooks
```
