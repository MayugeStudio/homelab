# homelab

自宅のネットワーク実験環境（ホームラボ）を、コードで記録するリポジトリです。機器ごとの役割と設定の方針を YAML で書き、文書と図に書き出します。設定するときは、Ansible で実機を読み取って確かめます。読み取った内容は Git に載せません。ラズパイに置くサービスの手順も、ここにまとめます。

> **English:** A home lab documented as code. YAML files describe each device's role and intended settings, and the tools generate Markdown and diagrams from them. When settings change, Ansible reads the devices read-only to check them against the YAML; what it reads is not stored in Git. The repository also holds how a few services are self-hosted on the Raspberry Pis. Secrets live in a separate private repository. Documents are written in Japanese.

## ネットワーク構成

![ネットワーク構成図](docs/diagrams/exports/topology.svg)

- 家庭 LAN の内側に、MikroTik hEX（出口ルーター）と Cisco Catalyst 3560（L3 スイッチ）の 2 段でラボを作っています
- VLAN10 は作業用のクライアント、VLAN20 は Raspberry Pi のサーバーです
- 機器の一覧は [HBOM（ハードウェアの部品表）](docs/generated/hbom.md)、アドレスは [IP アドレス計画](docs/generated/ip-plan.md) にあります。どちらも正本から自動で作っています

## 設計の正本と生成した文書

| 種類 | 置き場所 | 作り方 |
| --- | --- | --- |
| 設計の正本 | `data/*.yml`、`inventory/hosts.yml` | 人と AI が手で編集する |
| 生成した文書 | `docs/generated/` | 正本から自動で作る |

設定の項目そのものは、正本に書いて公開します。機器から読み取った内容は、設定するときの確認にだけ使い、Git に載せません。認証情報は、非公開のリポジトリにだけ置きます。理由は、[要件定義書](docs/要件定義書.md) の 4 章にあります。ここで使っている名前は、[用語集](docs/用語集.md) で確認待ちです。

## サービス

ラズパイに置くサービスです。どのラズパイに置くかは、まだ決めていません。`inventory/hosts.yml` に仮の割り当てがあり、Ansible で置けます。

| サービス | 中身 | 手順 |
| --- | --- | --- |
| blog-editor | Hugo のブログを編集する Web のエディタ | [services/blog-editor](services/blog-editor/README.md) |
| secowl | セキュリティとネットワークのニュースを RSS で集め、Web で見せる | [services/secowl](services/secowl/README.md) |
| anki（同期サーバー） | AnkiWeb の代わりに、Anki の同期を受ける | [services/anki](services/anki/README.md) |

## フォルダ構成

| フォルダ | 中身 |
| --- | --- |
| `data/` | 設計の正本（機器とネットワーク）と、検査用のスキーマ |
| `inventory/` | Ansible の接続先。認証情報は含まない |
| `ansible/` | 実機を読み取るプレイブックと、ラズパイにサービスを置くロール |
| `services/` | サービスごとの手順と設定ファイル |
| `mcp/` | このリポジトリを、MCP でエージェントから読み書きする設定 |
| `tools/` | 検査、文書の生成、伏せ字、図の書き出し |
| `docs/` | 生成した文書、構成図、要件定義書、用語集 |
| `explainers/` | 日付ごとの図解アーカイブ |
| `notes/` | 日付とトピックごとの作業記録 |
| `tests/` | ツールのテスト。合成データだけを使う |

## 使い方

Python 3.11 以上で動きます。

```sh
python -m pip install -r requirements-dev.txt
python -m tools.labdata validate      # 正本とインベントリを検査する
python -m tools.gen_docs              # docs/generated/ を作り直す
python -m tools.privacy_check --all   # 秘密や識別子が混ざっていないか調べる
python -m tools.export_diagrams       # 図を SVG に書き出す（draw.io が必要）
python -m pytest -q
```

コミット前の検査を有効にするには、次を 1 回だけ実行します。

```sh
git config --local core.hooksPath .githooks
```

実機を読み取る手順と、ラズパイにサービスを置く手順は [ansible/README.md](ansible/README.md) にあります。

## これからやること

- 管理用 PC をラボの中につなぎ、実機を初めて読み取る
- どのラズパイに、どのサービスを置くかを決める
- 後継のミニ PC に Proxmox を入れ、Terraform で VM を管理する
- 外出先からラボへの入口を作る。先に脅威モデルを書く
- ログ用のラズパイを使って、ブルーチームの練習環境を作る
- ラボの中でローカル LLM を動かし、秘密を含むデータは外部の API に送らずに扱う

## 文書

- [要件定義書](docs/要件定義書.md)。決めたことと、その理由は 4 章
- [用語集](docs/用語集.md)。名前と、その確認の状態
- [図解アーカイブ](explainers/README.md)
- [作業記録](notes/)
- [AI エージェント向けの決まり](AGENTS.md)
