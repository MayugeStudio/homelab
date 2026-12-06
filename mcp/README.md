# MCP 設定

どのディレクトリで作業していても、エージェントがこのリポジトリを読み書きできるようにする。
専用サーバーは作らず、公式の filesystem MCP サーバーにこのリポジトリの clone を渡すだけ。

前提: このリポジトリを `~/Documents/programming/homelab` に clone しておく。

```sh
gh repo clone MayugeStudio/homelab ~/Documents/programming/homelab
```

## Claude Code

```sh
claude mcp add --scope user homelab -- npx -y @modelcontextprotocol/server-filesystem ~/Documents/programming/homelab
```

## Codex

`~/.codex/config.toml` に追記する（`~` は展開されないので絶対パスで書く）。

```toml
[mcp_servers.homelab]
command = "npx"
args = ["-y", "@modelcontextprotocol/server-filesystem", "/Users/<ユーザー名>/Documents/programming/homelab"]
```

## 使い方

会話の最後に「今の話を homelab に記録して」と言えば、`AGENTS.md` のルールに従って `notes/` に書かれる。

filesystem MCP では git が使えないので、commit と push は手で行うか、homelab ディレクトリで作業しているエージェントに頼む。
