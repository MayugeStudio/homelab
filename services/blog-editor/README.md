# blog-editor

リポジトリ: [MayugeStudio/blog-editor](https://github.com/MayugeStudio/blog-editor)

Go の単一バイナリなので Docker は使わず、systemd で動かす。

| 項目 | 値 |
| --- | --- |
| 置き場所 | 10.0.20.10 のラズパイ（2026-12-07 に決定） |
| ポート | 8082（エディタ）、8083（プレビュー）。secowl が 8080 を使うので、既定の 8080 と 8081 からずらした |
| 必要なもの | `hugo`、ブログリポジトリ（MayugeStudio/blog）の clone |

## デプロイ手順

Mac でビルドする（2026-12-03 に arm64 でビルドできることとテストが通ることを確認済み）。

```sh
cd ~/Documents/programming/blog-editor
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o blog-editor .
scp blog-editor blog-editor.service <pi>:/tmp/
```

Pi で:

```sh
sudo apt install -y hugo git
sudo useradd -m -d /srv/blog blog
sudo -u blog git clone git@github.com:MayugeStudio/blog.git /srv/blog/blog  # privacy-check: allow
sudo install -m 755 /tmp/blog-editor /usr/local/bin/blog-editor
echo "BLOG_EDITOR_PASSWORD=..." | sudo tee /etc/blog-editor.env >/dev/null  # privacy-check: allow
sudo chmod 600 /etc/blog-editor.env
sudo install -m 644 /tmp/blog-editor.service /etc/systemd/system/
sudo systemctl enable --now blog-editor
```

## 注意

- apt の `hugo` は古いことがある。ブログの `hugo.toml` が要求するバージョンと合わなければ、GitHub Releases の arm64 版を入れる。
- blog-editor は保存するだけで、`git commit` / `push` はしない。公開するには Pi 上で push するか、別途仕組みを作る。
- GitHub の既定ブランチに Hugo のソースがない場合は、制御側にあるサイトのディレクトリを `blog_site_src` に指定する。Ansible は `/srv/blog/site/` にファイルを配置する。エディタで保存した内容を保つため、配置先にあるファイルは上書きしない。
- secowl も 8080 を使う。同じラズパイに置くので、blog-editor のポートをずらした。Ansible で置くときは、`inventory/hosts.yml` の値を使う。
