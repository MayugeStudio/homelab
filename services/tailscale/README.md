# Tailscale

ラボ内の他のサービスに管理端末から接続するため、キャッシュ DNS と同じラズパイに置く。

制御側から `site.yml --limit pi-cachedns --tags tailscale` を実行すると、Tailscale を入れて `tailscaled` を起動する。Ubuntu 向けの署名済みパッケージを使う。[Tailscale のパッケージ配布元](https://pkgs.tailscale.com/stable/)

初回はラズパイで `sudo tailscale up --accept-dns=false` を実行して、表示された URL から管理者の tailnet に登録する。ラボ側の DNS 設定を使うため、tailnet の DNS 設定は受け入れない。参加状況は `tailscale status` で確認する。
