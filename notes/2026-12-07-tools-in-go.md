# 道具を Go で書く（2026-12-07）

## 決めたこと

- 道具の言語は、理由を示して選ぶ。実行の速さなどの利点を書く（管理者が決定）
  - 道具ごとに、言語が違ってもよい
- コンパイルする言語（Go、Rust）を先に考える。Python は、Python に向いた仕事にだけ使う。たとえば画像生成（管理者が決定）
- いまある道具は、すべて Go に移す（管理者が決定）
  - Go を選んだ理由: 1 つの実行ファイルになる。ライブラリの入れ忘れのような、環境の違いで困らない
  - XML と IP アドレスを扱う部品が、標準で入っている
  - Terraform、Tailscale、wireguard-go も Go で書かれている

## やったこと

- 4 つの道具とテストを、Python から Go に移した
  - `tools/labdata`: `data/` と `inventory/hosts.yml` の検査
  - `tools/gen_docs`: 文書と構成図を作る
  - `tools/privacy_check`: 秘密や個人情報を探す
  - `tools/export_diagrams`: draw.io の図を SVG に書き出す
- Python の道具とテスト、`pyproject.toml`、`requirements-dev.txt` を消した。コミット前の検査と CI も、Go で動かすようにした
- かかった時間を、この PC で比べた。どれも 2 回目以降の値

| コマンド | Python | Go（`go run`） | Go（ビルドした実行ファイル） |
| --- | --- | --- | --- |
| `labdata validate` | 3.1 秒 | 0.5〜0.6 秒 | 0.1 秒 |
| `gen_docs --check` | 1.1 秒 | 0.6〜1.0 秒 | 0.1 秒 |
| `privacy_check --all` | 25.6 秒 | 8〜12 秒 | 6〜7 秒 |
| `export_diagrams --check` | 3.1 秒 | 0.7〜0.9 秒 | 0.1 秒 |
| テスト | 14.6 秒 | 11 秒 | なし |

- 小さい道具では、`go run` がコンパイルする時間が、ほとんどを占める
- Ansible は Python で動く。Ansible を動かす PC には、これからも Python が要る

## 未解決

- この PC の Go は 1.24.4 で、Go のサポート期間を過ぎている。新しい版に上げるか決める
