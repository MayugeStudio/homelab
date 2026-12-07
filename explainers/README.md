# 図解アーカイブ

ラボで調べたことを、日付ごとに図解して残します。新しいものを上に足します。

| 日付 | テーマ | 図 |
| --- | --- | --- |
| 2026-12-07 | [いまの機材で始める形と、クラウドとラズパイの分け方](2026-12-07-cloud-or-pi/index.md) | 1 台から始めて分ける形、置き場所を決める 5 つの問い |
| 2026-12-07 | [WireGuard と Tailscale の仕組み](2026-12-07-wireguard-tailscale-mechanism/index.md) | WireGuard でつながるまで、Tailscale でつながるまで、NAT 越え |
| 2026-12-07 | [自前の WireGuard と Tailscale で、外出先から家に入る道の違い](2026-12-07-wireguard-or-tailscale/index.md) | 2 つの道と、それぞれが越える壁 |
| 2026-12-06 | [外出先からの入口で、決まっていることと決まっていないこと](2026-12-06-remote-access/index.md) | 入口のいまの地図、次の一歩 |
| 2026-12-06 | [Ansible と Terraform の違いと、このラボで Ansible を軸にする理由](2026-12-06-ansible-terraform/index.md) | 2 つの道具の役割 |
| 2026-12-06 | [家庭 LAN からラボの中が見えない理由](2026-12-06-lab-reachability/index.md) | ARP と ping の順番、プライバシーセパレーター、ラボへ届かない 2 つの壁 |
| 2026-12-06 | [UDP が塞がれたネットワークから VPN がつながらない理由](2026-12-06-udp-blocked-vpn/index.md) | UDP と TCP 443 の中継 |

## 足し方

- フォルダ名は `YYYY-MM-DD-テーマ` にし、中に `index.md` と `diagrams/` を置く
- 図は draw.io で作り、`python -m tools.export_diagrams` で `diagrams/exports/` に SVG を書き出す
- その日の状態を残すものなので、あとから中身を書き換えない。分かったことが変わったら、新しい日付で足す
