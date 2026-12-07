# secowl

リポジトリ: [MayugeStudio/secowl](https://github.com/MayugeStudio/secowl)

RSS でセキュリティ・ネットワークのニュースを集め、SQLite に保存し、Web ページで見せる。

## 現状（2026-12-03）

- 2026-12-04 に Mac の `network-news` を `~/Documents/programming/secowl` に改名して push した。
- Go のモジュール名とバイナリ名は `network-news` のまま。
- `Dockerfile` と `compose.yaml` があり、vendor 同梱なのでビルド時にネットワークは不要。
- arm64 向けにビルドできることを確認済み。テストはまだない。

## やること

1. Pi で clone して `docker compose up -d --build`。

| 項目 | 値 |
| --- | --- |
| 置き場所 | 10.0.20.10 のラズパイ（2026-12-07 に決定） |
| ポート | 8080（同じ台の blog-editor は、8082 にずらした） |
| データ | Docker の名前付きボリューム `news-data` |
