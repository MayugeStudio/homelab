# blog-editor と secowl をセルフホストする（2026-12-03, Claude）

## やりたいこと

- blog-editor と secowl を自宅ラボの Raspberry Pi でセルフホストする。
- 自宅ラボの話を、Claude と Codex の両方が読めるように記録する（このリポジトリの `notes/` と `mcp/`）。

## 確認したこと

- Raspberry Pi 3台は VLAN20 の 10.0.20.10 / .11 / .12 にいる。Mac（VLAN10）から C3560（10.0.10.1）経由で届く。
- 3台とも Ubuntu（OpenSSH 10.2p1 Ubuntu）。SSH 鍵でのログインはまだ通らない（ユーザー名と鍵が分からない）。
- blog-editor: テストが通り、linux/arm64 向けにビルドできる。
- secowl: GitHub のリポジトリは空。中身は Mac の `network-news`（git 管理なし）。linux/arm64 向けにビルドできる。
- 図（`homelab.drawio`）では Pi の役割は CacheDNS / Git / Log+AuthoritativeDNS。どの IP がどれかは未確認。

## 未解決

- [ ] Pi の SSH ユーザー名と、どの鍵を使うか（`~/.ssh/config` に追加する）
- [ ] どの Pi に何を置くか
- [x] network-news を secowl に改名して push した（2026-12-04）
- [ ] blog-editor で保存した記事をどう push / 公開するか
- [ ] blog-editor と secowl のポートがどちらも 8080
