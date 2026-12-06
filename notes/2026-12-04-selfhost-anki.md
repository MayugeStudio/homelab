# Anki のセルフホストと MCP（2026-12-04）

## 決めたこと

- AnkiWeb の代わりに、Anki 公式の同期サーバーを Pi で動かす。pip の `anki` パッケージを Docker で動かす（公式 Dockerfile は Rust ビルドで Pi には重い）。
- ポートは 27701。blog-editor と secowl が 8080 を使うため。
- MCP は同期サーバーではなく、Mac の Anki デスクトップ + AnkiConnect に繋ぐ。同期サーバーには操作用の API がないため。
- MCP サーバーは `@ankimcp/anki-mcp-server`（stdio）。更新が活発で、復習・同期までできる。

## やったこと

- `services/anki/` に Dockerfile、compose.yaml、手順を書いた。
- Mac（Colima, aarch64）で、ビルド・フルアップロード・フルダウンロード・誤パスワード拒否を確認した。
- Claude Code（ユーザースコープ）と Codex に `anki` MCP を登録し、どちらも起動することを確認した。
- `~/.npmrc` に入れてある外出先用のプロキシのせいで、家では npx が 407 になったので、この MCP だけ `npm_config_proxy=null` にした。

## 未解決

- Pi に SSH できないので、まだデプロイしていない（ユーザー名と鍵が未確認）。どの Pi に置くかも未決定。
- Mac の Anki に AnkiConnect（2055492159）が入っていない。入れるまで MCP は Anki に繋がらない。
- 初回同期は Mac からアップロードする（逆だと空で上書きされる）。
- 外から使うなら Tailscale か HTTPS（iPhone は TLS 1.2 が必要）。

## 2026-12-06 の追記

- npm のプロキシは、各自の `~/.npmrc` で設定し、このリポジトリには書かない。README の登録コマンドからは `npm_config_proxy=null` を外し、必要なときだけ足す書き方にした
