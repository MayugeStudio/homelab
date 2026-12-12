> 自動生成。編集は data/hardware.yml へ

# ハードウェア部品表

**11 台**（稼働中 9 台、導入予定 1 台、引退 1 台）。要確認 **44 件**（表に表示しない項目も含む）。

## 稼働中

| 名前 | 役割 | 分類 | メーカー | 型番 | CPU | メモリ | ストレージ | OS | ラボ内外 | メモ |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 家庭ルーター | インターネットへの出口（ラボの外） | router | 要確認 | 要確認 | 要確認 | 要確認 | 要確認 | 要確認 | ラボ外 | — |
| MikroTik hEX | ラボの出口ルーター（NAT とファイアウォール） | router | MikroTik | hEX | 要確認 | 要確認 | 要確認 | RouterOS（バージョン要確認） | ラボ内 | — |
| Cisco Catalyst 3560-CX | L3 スイッチ（VLAN 間ルーティング） | switch | Cisco | Catalyst 3560-CX | 要確認 | 要確認 | 要確認 | IOS（バージョン要確認） | ラボ内 | ファンレス |
| Raspberry Pi（キャッシュ DNS） | Unbound によるキャッシュ DNS とラボ内の権威 DNS、Caddy による secowl の HTTPS、blog-editor、Anki 同期。Tailscale は参加承認待ち | server | Raspberry Pi | Raspberry Pi 4 Model B Rev 1.5 | 4 論理 CPU（OS 認識値） | 約 3.7 GiB（OS 認識値） | 58.2 GiB（MMC） | Ubuntu 26.04（arm64） | ラボ内 | — |
| Raspberry Pi（予備） | 予備 | server | Raspberry Pi | Raspberry Pi 4 Model B Rev 1.5 | 4 論理 CPU（OS 認識値） | 約 3.7 GiB（OS 認識値） | 58.2 GiB（MMC） | Ubuntu 26.04（arm64） | ラボ内 | 旧ログ受信用の rsyslog は停止し、自動起動を無効にした |
| Raspberry Pi（予備） | 予備 | server | Raspberry Pi | Raspberry Pi 4 Model B Rev 1.5 | 4 論理 CPU（OS 認識値） | 約 3.7 GiB（OS 認識値） | 58.2 GiB（MMC） | Ubuntu 26.04（arm64） | ラボ内 | ラボ内の権威 DNS はキャッシュ DNS の機器に移した。旧 BIND は切り戻し用に稼働している |
| デスクトップ PC | 作業用（VLAN10） | client | 要確認 | 要確認 | Intel Core i9-9900K（8 コア、16 スレッド） | 約 60.5 GiB（OS 認識値） | Samsung 970 EVO Plus 2 TB（NVMe） | Ubuntu 26.04（x86_64） | ラボ内 | GPU は NVIDIA GeForce RTX 3070 Ti |
| MacBook | 作業用（VLAN10） | client | Apple | 要確認 | 要確認 | 要確認 | 要確認 | macOS | ラボ内 | — |
| 管理用ノート PC | 管理と作業（VLAN10。家庭 LAN の Wi-Fi にもつながる） | client | 要確認 | 要確認 | 要確認 | 要確認 | 要確認 | Windows 11 | ラボ内 | — |

## 導入予定

| 名前 | 役割 | 分類 | メーカー | 型番 | CPU | メモリ | ストレージ | OS | ラボ内外 | メモ |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 後継ミニ PC（Proxmox 予定） | 仮想化ホスト（予定） | hypervisor | 要確認 | 要確認 | 要確認 | 要確認 | 要確認 | Proxmox VE（予定） | ラボ外 | 機種は選定中 |

## 引退

| 名前 | 役割 | 分類 | メーカー | 型番 | CPU | メモリ | ストレージ | OS | ラボ内外 | メモ |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| ミニ PC（Proxmox） | 仮想化ホスト | hypervisor | 要確認 | 要確認 | 要確認 | 要確認 | 要確認 | Proxmox VE | ラボ外 | 故障したため引退 |
