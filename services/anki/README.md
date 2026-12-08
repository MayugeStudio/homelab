# anki

Anki 公式の同期サーバー（`python -m anki.syncserver`）を Docker で動かし、AnkiWeb の代わりにする。
MCP は同期サーバーには繋がらない（同期サーバーには API がない）。Mac の Anki デスクトップに AnkiConnect を入れ、そこへ MCP サーバーを繋ぐ。

```
Claude / Codex ──MCP(stdio)──> anki-mcp-server ──HTTP:8765──> Anki デスクトップ (Mac, AnkiConnect)
                                                                   │ 同期
iPhone / Android の Anki ─────────────────────────────────────> anki-sync (Pi, :27701)
```

| 項目 | 値 |
| --- | --- |
| 置き場所 | 10.0.20.10 のラズパイ（2026-12-07 に決定） |
| ポート | 27701（blog-editor と secowl が 8080 を使うのでずらした） |
| バージョン | `Dockerfile` の `ANKI_VERSION`。Mac の Anki と同じにする（2026-12-04 時点 26.9.3） |
| データ | `./data`（Pi 上の compose.yaml と同じディレクトリ） |

## 同期サーバー

公式 Dockerfile は Rust からビルドするので Pi だと遅い。pip の `anki` パッケージに同じサーバーが入っているので、それを使う。

Pi の Docker ビルドで PyPI の名前を引けなかったため、パッケージを取得するビルド中は Pi のネットワークを使う。[Docker Compose のビルドネットワーク](https://docs.docker.com/reference/compose-file/build/#network)

Pi で:

```sh
git clone https://github.com/MayugeStudio/homelab.git ~/homelab
cd ~/homelab/services/anki
cp .env.example .env   # SYNC_USER1=ユーザー名:パスワード に書き換える
docker compose up -d --build
```

2026-12-04 に Mac（Colima, aarch64）で次を確認済み:
- イメージがビルドできる（arm64 の wheel がある）
- 新しいコレクションからフルアップロード → 別のコレクションへフルダウンロードでノードが届く
- 間違ったパスワードは `SyncError` で拒否される

### バージョンを上げるとき

クライアントだけ新しくすると同期できなくなることがある。Mac の Anki を上げたら `ANKI_VERSION` も上げて `docker compose up -d --build`。

## クライアントの設定

- デスクトップ: 設定 → 同期 → 「セルフホストの同期サーバー」に `http://<pi>:27701/`。AnkiWeb アカウント欄に `.env` のユーザー名とパスワード。
- AnkiDroid: 設定 → 同期 → カスタム同期サーバー。
- AnkiMobile (iPhone): HTTP のままでも LAN 内なら動く。外から使うなら Tailscale を使う（HTTPS にする場合 TLS 1.2 を有効にしないと -9836 エラーになる）。

初回同期で「アップロード」か「ダウンロード」を聞かれる。今のデータは Mac にあるので、**Mac から最初にアップロード**する。逆を選ぶと空のコレクションで上書きされる。

## MCP

AnkiConnect 経由で操作する [@ankimcp/anki-mcp-server](https://github.com/ankimcp/anki-mcp-server) を使う。カードの追加・検索・復習・同期までできる。

1. Mac の Anki で ツール → アドオン → 新たにアドオンを取得 → `2055492159`（AnkiConnect）を入れて Anki を再起動する。
2. 登録する（Node.js 22.12 以上）。

Claude Code:

```sh
claude mcp add --scope user anki -- npx -y @ankimcp/anki-mcp-server --stdio
```

Codex:

```sh
codex mcp add anki -- npx -y @ankimcp/anki-mcp-server --stdio
```

MCP を使っている間は Anki デスクトップを起動しておく必要がある。

### 注意

- npm のプロキシは、各自の `~/.npmrc` で設定する。このリポジトリには書かない
- `~/.npmrc` のプロキシがその場所で使えないと、npx が 407 で失敗する。そのときは、登録のコマンドに `-e npm_config_proxy=null`（Codex は `--env npm_config_proxy=null`）を足して、この MCP だけプロキシを外す
- `npm i -g` で入れると依存の `@modelcontextprotocol/server` が新しすぎて起動しない（2026-12-04, v0.28.0）。npx で動かす。
