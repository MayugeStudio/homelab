# MCP 設定

どのディレクトリで作業していても、エージェントがこのリポジトリを読み書きできるようにする。
専用サーバーは作らず、公式の filesystem MCP サーバーにこのリポジトリの clone を渡すだけ。

以下では `~/Documents/programming/homelab` をクローン先の例にします。設定には実際のクローン先を使います。

```sh
gh repo clone MayugeStudio/homelab ~/Documents/programming/homelab
```

## Claude Code

```sh
claude mcp add --scope user homelab -- npx -y @modelcontextprotocol/server-filesystem ~/Documents/programming/homelab
```

## Codex

`~/.codex/config.toml` に追記する。`~` は展開されないので、clone した場所を絶対パスで書く。この値は自分の設定ファイルにだけ書き、このリポジトリには書かない。

```toml
[mcp_servers.homelab]
command = "npx"
args = ["-y", "@modelcontextprotocol/server-filesystem", "<clone した場所の絶対パス>"]
```

## 使い方

この設定例の filesystem MCP で読み書きできるのは、公開リポジトリのクローンの中です。

作業記録を残すときは、公開・非公開のリポジトリを同じ親フォルダに並べます。両方をローカルで開けるエージェントを `homelab` で使い、`AGENTS.md` に沿って非公開側の `notes/` に記録します。作業を再開するときは、非公開側の README から関連資料をたどります。
