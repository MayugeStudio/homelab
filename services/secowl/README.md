# secowl

リポジトリ: [MayugeStudio/secowl](https://github.com/MayugeStudio/secowl)

RSS でセキュリティ・ネットワークのニュースを集め、SQLite に保存し、Web ページで見せる。

## 配置

配置先は [インベントリ](../../inventory/hosts.yml) の `secowl` グループです。[Ansible の配置手順](../../ansible/README.md#ラズパイにサービスを置く) に従い、制御側のクローンを転送して Docker Compose で起動します。Go のバイナリ名は `network-news` です。SQLite のデータは Docker の名前付きボリューム `news-data` にあります。

## 閲覧

secowl は HTTP の 8080 番で動きます。ラボ内では Caddy に設定した名前で HTTPS の入口を開けます。利用端末の設定は [Caddy の手順](../caddy/README.md#利用端末での信頼) にあります。
