# Ansible と Terraform の違いと、このラボで Ansible を軸にする理由

- 日付: 2026-12-06
- きっかけ: Ansible を軸にすると決めた。どちらが業界の標準なのか、だれが作ったのかを確かめたくなった

## 2 つの道具の役割

![Terraform は VM を用意し、Ansible は機器と VM の中を設定する](diagrams/exports/iac-roles.svg)

- Terraform は、資源を用意する道具です。VM やクラウドの資源を、API を通して作ったり消したりします。これをプロビジョニングといいます
- Terraform は、作ったものの一覧を state ファイルに覚えます。次に実行すると、コードと state の差だけを直します
- Ansible は、中身を整える道具です。できあがった機械や機器に SSH で入り、設定を入れます。これを構成管理といいます
- Ansible は、相手の機器に専用のソフト（エージェント）を入れません。SSH で入れる機器なら、古いものでも扱えます
- 現場では、2 つを組み合わせることがよくあります。Terraform で VM を作り、Ansible でその中を設定します

## だれが作ったか

| 年 | できごと |
| --- | --- |
| 2012 | Ansible が公開される |
| 2014 | HashiCorp が Terraform を公開する |
| 2015 | Red Hat が、Ansible を作った会社を買収する |
| 2019 | IBM が Red Hat を買収する |
| 2023 | HashiCorp が Terraform のライセンスを、オープンソースの MPL 2.0 から BSL 1.1 に変える。反発した人たちが OpenTofu として分かれ、Linux Foundation で開発を続ける |
| 2025 | IBM が HashiCorp の買収を終える（2 月）。OpenTofu が CNCF の Sandbox プロジェクトになる（4 月） |

- いまは、Ansible も Terraform も IBM のグループの製品です。Ansible は Red Hat が、Terraform は IBM の中の HashiCorp が開発しています
- BSL は、ソースコードは読めますが、競合する商用サービスには使えないライセンスです。自宅のラボで使うぶんには影響しません
- OpenTofu は、Terraform とほぼ同じ書き方で使えます。ライセンスを気にするなら、こちらも選べます

## どれくらい使われているか

Stack Overflow の 2025 年の開発者調査で、過去 1 年に本格的に使った人の割合です。この質問には 24,473 人が答えました。1 人が複数を選べます。

| 道具 | 回答者全体 | 仕事で開発している人 |
| --- | --- | --- |
| Terraform | 17.8% | 18.7% |
| Ansible | 11.7% | 11.2% |

- これは開発者の利用率です。売上のシェアではありません
- 両方を使う人も多くいます。比べるときは、担当が違うことを前提にします
- ネットワーク機器の自動化に絞ると、Ansible がよく使われています
  - 2020 年の NetDevOps 調査では、設定の生成と投入で Ansible が最も選ばれていました
  - 2023 年の NANOG の調査では、回答者の 94% が Python を、46% 以上が Ansible を使っていました

まとめると、クラウドの資源を用意する場面では Terraform が標準です。ネットワーク機器やサーバーの中を設定する場面では Ansible が標準です。どちらが上というより、担当が違います。

## このラボで Ansible を軸にする理由

| 機器 | Ansible | Terraform |
| --- | --- | --- |
| Cisco Catalyst 3560 | 使える。SSH でコマンドを打つ方式（`network_cli`）で扱う | 使いにくい。Cisco 向けのプロバイダーは、新しい IOS XE の RESTCONF などの API を前提にしている。3560 の古い IOS には、その API がない |
| MikroTik hEX | 使える。`community.routeros` のコレクションがある | コミュニティ製のプロバイダーがある |
| Raspberry Pi | 使える。Linux の設定は Ansible の得意分野 | VM ではないので、出番がない |
| 後継ミニ PC の VM（将来） | VM の中の設定に使う | VM を作るところに使う |

いまあるラボの機器は、どれも SSH で入れます。だから、いまは Ansible だけで足ります。Terraform（または OpenTofu）は、後継のミニ PC で VM を作る段階で使います。

## アルゴリズムの話: 依存関係のグラフとトポロジカルソート

- Terraform は、資源どうしの依存関係を、有向非巡回グラフ（DAG）にします。たとえば「VM は、ネットワークができてから作る」という関係です
- グラフをトポロジカルソートの順にたどり、依存の終わったものから作ります。互いに依存しないものは、並行して作ります
- 依存が輪になっていると、順番が決まりません。Terraform はこれをエラー（Cycle）として止めます。競技プログラミングの閉路検出と同じ考え方です
- Ansible は、タスクを上から順に実行します。そのかわり、各モジュールは「いまの状態を見て、違うときだけ変える」ように作られています。何回実行しても同じ結果になる性質を、冪等性といいます

## 関わる概念

IaC（Infrastructure as Code）、プロビジョニング、構成管理、エージェントレス、state ファイル、冪等性、ライセンス（MPL と BSL）、有向非巡回グラフとトポロジカルソート

## 出典

- [IBM Completes Acquisition of HashiCorp（IBM、2025-02-27）](https://newsroom.ibm.com/2025-02-27-ibm-completes-acquisition-of-hashicorp,-creates-comprehensive,-end-to-end-hybrid-cloud-platform)
- [Linux Foundation Launches OpenTofu（Linux Foundation、2023）](https://www.linuxfoundation.org/press/announcing-opentofu)
- [OpenTofu（CNCF のプロジェクトページ）](https://www.cncf.io/projects/opentofu/)
- [Stack Overflow Developer Survey 2025: Technology](https://survey.stackoverflow.co/2025/technology#most-popular-technologies-platform-platform)
- [NetDevOps Survey: The Increasingly Automated Life of NetOps（F5）](https://www.f5.com/company/blog/NetDevOps-survey-the-increasingly-automated-life-of-NetOps)
- [2023 State of Network Automation Survey Results（NANOG 88）](https://www.slideshare.net/chrisgrundemann/2023-state-of-network-automation-survey-results-nanog-88)
