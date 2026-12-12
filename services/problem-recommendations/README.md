# 会話から練習問題を勧めるサービス

整理済みの学習の記録から、技術の質問と答え、実際に行った作業、未解決のことを拾います。週のまとめをラボで保存し、Discord に短い振り返りとおすすめ問題を一通届けます。過去の週は本人用の Web で読み返せます。[要件定義書](要件定義書.md)

## 学習の記録の取り込みと Discord への配信

学習の記録のクローンがある端末で Python 3.11 以上と Ollama を使います。Ollama はクラウド機能を無効にして再起動し、ログに `Ollama cloud disabled: true` が出ていることを確認します。記録の整理はその端末の `127.0.0.1:11434` で行います。Discord に送る短文は技術の分類と問題一覧から組み立てます。 [Ollama のクラウド機能を無効にする方法](https://docs.ollama.com/faq#how-do-i-disable-ollamas-cloud-features)

入力は、技術の質問と答えなどを記した Markdown のフォルダです。フォルダ直下の `YYYY-MM-DD-テーマ.md` と、`YYYY-MM-DD-テーマ/index.md` を読みます。名前の日付をその記録の日として扱います。GitHub に置いた記録は、実行前に手元のクローンを更新します。

設定を Git の外に UTF-8 の JSON で置きます。相対パスは設定ファイルの場所から引きます。

| 項目 | 内容 |
| --- | --- |
| `project_id` | この配信に使う UUID。受け取り側にも同じ値を指定します。 |
| `learning_records_dir` | 日付付きの学習の記録を置いたフォルダ。 |
| `ollama_model` | 端末にインストール済みのローカルモデル名。 |
| `state_dir` | 抽出結果、週のまとめ、送信履歴を保管する本人用のフォルダ。 |
| `site_url` | 週の一覧を開くラボ内の HTTPS URL。例は `https://problem-recommendations.example.com/`。 |
| `ssh_target` | 自宅ラボの受け取り専用 SSH 接続先。形式は `problem-recommendations@<ラズパイのアドレス>`。 |
| `ssh_key` | このサービスの受け取り専用の SSH 秘密鍵ファイル。接続先のホスト鍵は普段使う `known_hosts` に登録します。 |
| `discord_webhook_file` | 自分だけが閲覧できるチャンネルの Webhook URL を 1 行で置いたファイル。 |
| `catalog` | 省略可。個別登録や解答済みを加える場合の問題一覧ファイル。 |
| `plans` | 省略可。利用中の有料プランを提供元からプラン名のリストへの対応で指定します。初期値では無料の問題を選びます。 |
| `start_week` | 省略可。取り込みを始める月曜日の日付。初回の既定値は直前の完了週です。 |

Windows のタスク スケジューラなどで、記録を読めるユーザーとして 1 日 1 回、ログオン時にも実行します。

```powershell
python -B services/problem-recommendations/publish.py <設定ファイル>
```

週の区切りは日本時間の月曜 0 時です。その時点までの取り込みを終えてから、週のまとめを配信します。休止中の分も Web で読めるように保存し、Discord では配信を実行する週に最大一通、最新の未配信分を送ります。送信結果が不明な週は Discord 上で確認し、その結果を記録します。

```powershell
python -B services/problem-recommendations/publish.py <設定ファイル> --status
python -B services/problem-recommendations/publish.py <設定ファイル> --confirm <週の開始日> sent
python -B services/problem-recommendations/publish.py <設定ファイル> --confirm <週の開始日> retry
```

`sent` は Discord に投稿があると確認した場合、`retry` は再送してよいと確認した場合に指定します。保存済みのまとめは `--render <空のフォルダ>` で閲覧用 HTML に書き出せます。書き出しにも本人の会話から得た情報が含まれるので、Git の外で扱います。

## 問題の一覧を更新する

[catalog.json](catalog.json) を Git の外へコピーし、設定の `catalog` で指定します。AtCoder は問題 ID とテーマを登録し、公開 API から問題名、コンテストの終了時刻、推定難易度を補います。CTF は個別に選んだ公開リンク、難しさ、無料・有料、確認日を登録します。有料の場合は `plan` も指定します。確認日から 30 日を過ぎた個別登録は候補から外れます。解いた問題が分かる場合は `solved` に `AtCoder:abc340_d` のように提供元と ID を入れます。 [AtCoder Problems の API](https://github.com/kenkoooo/AtCoderProblems/blob/main/doc/api.md)

## ラボで本人用 Web を配信する

Caddy と Unbound が稼働するラボのラズパイを使います。Ansible で週次ページの受け取り処理を置きます。このサービス専用の Ed25519 鍵を用意します。

| Ansible の変数 | 内容 |
| --- | --- |
| `problem_recommendations_hostname` | ラボ内で使う名前。例は `problem-recommendations.example.com`。 |
| `problem_recommendations_password_hash` | 本人が使う閲覧ユーザー `reader` の bcrypt のパスワードハッシュ。 |
| `problem_recommendations_upload_key` | このサービス専用の SSH 公開鍵。 |
| `problem_recommendations_project_id` | 配信の設定で使ったものと同じ UUID。 |

設定ファイルを Git の外に用意します。配置を管理者が許可したら、`ansible/` から対象のラズパイを指定して実行します。閲覧端末は Caddy の内部 CA を信頼している必要があります。 [閲覧端末でのルート証明書の扱い](../caddy/README.md#利用端末での信頼)

```sh
ansible-playbook -i ../inventory/hosts.yml -i <制御側のインベントリ> \
  problem_recommendations.yml --limit <配置先> -e @<設定ファイル>
```

配置後にラボ内から HTTPS を開きます。ログイン前の一覧、各週の URL、スタイルシートが 401 になることと、ログイン後に一覧から週の詳細を開けることを確認します。

## 検査

```sh
python -B -m unittest discover -s services/problem-recommendations
```

検査には合成した学習の記録と応答を使います。
