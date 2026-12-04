# ansible

Pi にサービスを置く手順を自動化する。Mac から実行する。

| ロール | 中身 |
| --- | --- |
| `docker` | docker と compose が無ければ入れる（secowl / anki の Pi） |
| `anki` | `services/anki/` を `/opt/anki` に送って起動 |
| `secowl` | Mac の `~/Documents/programming/secowl` を rsync で送って起動（private なので Pi で clone しない） |
| `blog_editor` | Mac で arm64 ビルド → 送る。`blog` ユーザーの鍵を MayugeStudio/blog に読み取り専用 deploy key として `gh` で登録し、clone して systemd で起動 |

どの Pi に何を置くかは `inventory.ini` だけで決まる（今は仮）。

## 前提

- Mac から Pi に `ssh 10.0.20.1x` で入れる（ユーザー名と鍵は `~/.ssh/config` に書く）。Pi では sudo が使える。
- Mac に secowl と blog-editor が clone してあり、`gh` にログインしている。

## 実行

パスワードはリポジトリに置かず、環境変数で渡す。

```sh
cd ansible
ANKI_SYNC_USER1='ユーザー名:パスワード' BLOG_EDITOR_PASSWORD='...' ansible-playbook site.yml
```

1つだけ置くなら `--limit anki` のように絞る（そのときは使わない方のパスワードは不要）。

## 確認したこと（2026-12-04）

Colima の使い捨て VM（Ubuntu 24.04, arm64）を Pi の代わりにして確認した。

- `docker` / `anki` / `secowl`: 2回流してエラーなし。anki は同期ログインでき、secowl は HTTP 200 を返した。`.env` は 0600。
- `blog_editor`: 文法チェックのみ。GitHub に deploy key を登録するので、まだ流していない。

## 注意

- `anki` と `secowl` は `build: always` なので、毎回再ビルドされて changed になる。更新を確実に反映するためにそうしている。
- 同じ Pi に secowl と blog-editor を置くと 8080 がぶつかる。blog-editor は host_vars の `blog_editor_port` で変えられる。
