# homelab

![構成図](homelab.drawio.png)

## ネットワーク

| セグメント | 用途 |
| --- | --- |
| 192.168.1.0/24 | 家のルーター配下。MikroTik は .10 |
| 10.0.255.0/30 | MikroTik (.1) ↔ C3560 (.2) |
| 10.0.10.0/24 | VLAN10。Desktop、MacBook（DHCP）。GW は C3560 の .1 |
| 10.0.20.0/24 | VLAN20。Raspberry Pi。GW は C3560 の .1 |

## 機器

| 機器 | IP | OS | 役割 |
| --- | --- | --- | --- |
| Raspberry Pi | 10.0.20.10 | Ubuntu | 未確認（図では CacheDNS / Git / Log+AuthDNS のどれか） |
| Raspberry Pi | 10.0.20.11 | Ubuntu | 未確認 |
| Raspberry Pi | 10.0.20.12 | Ubuntu | 未確認 |

## サービス

| サービス | 置き場所 | 手順 |
| --- | --- | --- |
| blog-editor | 未決定 | [services/blog-editor](services/blog-editor/README.md) |
| secowl | 未決定 | [services/secowl](services/secowl/README.md) |
| anki（同期サーバー） | 未決定 | [services/anki](services/anki/README.md) |

会話の記録は [notes/](notes/)、エージェント向けのルールは [AGENTS.md](AGENTS.md)。
