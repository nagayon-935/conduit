# Conduit デプロイ手順

> ⚠️ **開発中 / 動作未検証** — 本番運用は自己責任でお願いします。

## 構成概要

1台の VM 上に Vault と Conduit（nginx + backend + frontend）をまとめて構築します。

```
[ブラウザ] / [conduit-cli]
    ↓ HTTPS (443)
[VM Ubuntu 24.04]
  nginx (TLS終端)
  Conduit backend
  frontend (静的配信)
  Vault (8200 / localhost・ラボ内のみ)
    ↓ SSH (22)
[接続先 SSH サーバー群]
```

---

## 前提条件

VM に必要なもの:

```bash
# Docker + Docker Compose のインストール
sudo apt update && sudo apt install -y ca-certificates curl
sudo install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/ubuntu/gpg \
  | sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] \
  https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" \
  | sudo tee /etc/apt/sources.list.d/docker.list > /dev/null
sudo apt update && sudo apt install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin
sudo usermod -aG docker $USER
# 一度ログアウト・ログインして docker グループを反映
```

---

## 1. リポジトリをクローン

```bash
git clone https://github.com/nagayon-935/Conduit.git
cd Conduit
```

---

## 2. Vault のセットアップ

### 2-1. vault-data ディレクトリのパーミッションを設定

Vault コンテナは UID 100 (vault ユーザー) で動作します。ホスト側のデータディレクトリの所有者を合わせておかないと起動に失敗します。

```bash
mkdir -p vault-data
sudo chown -R 100:100 vault-data
```

> `docker logs conduit-vault` に `permission denied` が出る場合はこの手順が抜けています。

### 2-2. Vault を起動

```bash
docker compose -f docker-compose.vault.yml up -d
```

起動を確認:

```bash
docker logs -f conduit-vault
# "==> Vault server started!" が表示されたら OK（Ctrl+C で抜ける）
```

### 2-3. Vault を初期化

```bash
bash scripts/vault-init-prod.sh
```

スクリプトが対話的に以下を実行します:
1. Vault の初期化（Unseal Keys x5 + Root Token を生成）
2. **Unseal Keys と Root Token を安全な場所に保存してください（再表示不可）**
3. Unseal（3つのキーを入力）
4. SSH Secrets Engine の有効化・CA 生成・ロール作成
5. Conduit 専用トークンの発行

スクリプト終了後に表示される `VAULT_TOKEN` の値を控えておいてください。

### 2-4. 自動 Unseal のセットアップ（推奨）

VM 再起動後に自動で Unseal されるよう設定します:

```bash
sudo bash scripts/vault-auto-unseal-setup.sh
```

手順 2-3 で控えた Unseal Key を入力します（通常 3 つ）。

### 2-5. ファイアウォール設定

Vault は同一 VM 内とラボ内ネットワークからのみアクセスできるように制限します。外部に 8200 を公開しないでください。

```bash
# Vault ポートをラボ内ネットワーク (例: 192.168.1.0/24) のみに制限
sudo ufw allow from 192.168.1.0/24 to any port 8200
sudo ufw deny 8200
sudo ufw enable
```

---

## 3. SSH サーバー側の設定（各接続先サーバー）

### 3-1. Vault CA 公開鍵を取得

```bash
curl http://<VMのIP>:8200/v1/ssh/public_key
```

### 3-2. 公開鍵を SSH サーバーに追加

各接続先 SSH サーバーで以下を実行:

```bash
# CA 公開鍵を保存
curl http://<VMのIP>:8200/v1/ssh/public_key \
  | sudo tee /etc/ssh/trusted-ca.pub

# sshd_config に TrustedUserCAKeys を追加
echo "TrustedUserCAKeys /etc/ssh/trusted-ca.pub" \
  | sudo tee -a /etc/ssh/sshd_config

# ssh を再読み込み
sudo systemctl reload ssh
```

### 3-3. 接続ユーザーの確認

Conduit から証明書認証でログインするユーザーが存在することを確認:

```bash
# 例: ubuntu ユーザーで接続する場合
id ubuntu  # ユーザーが存在するか確認
```

---

## 4. Conduit のセットアップ

### 4-1. 自己署名 TLS 証明書を生成

```bash
bash scripts/gen-self-signed-cert.sh
# VM の IP を指定する場合:
# bash scripts/gen-self-signed-cert.sh 192.168.1.100
```

### 4-2. 環境変数ファイルを作成

```bash
cp .env.prod.example .env.prod
```

`.env.prod` を編集して実際の値を設定:

```bash
# 同一 VM 上の Vault を指す。backend コンテナからは VM の LAN IP で到達する
# （localhost はコンテナ内部を指してしまうため使わないこと）
VAULT_ADDR=http://<VMのLAN IP>:8200
VAULT_TOKEN=<vault-init-prod.sh で発行されたトークン>
VAULT_SSH_ROLE=conduit
VAULT_SSH_MOUNT=ssh
SERVER_PORT=8080
GRACE_PERIOD=5m
SESSION_GC_INTERVAL=1m
PUBLIC_URL=https://<VMのIPまたはホスト名>
SSH_ALLOWED_CIDRS=192.168.1.0/24
DB_PATH=/app/data/conduit.db
RECORDING_DIR=/app/recordings
KNOWN_HOSTS_PATH=/app/config/known_hosts
```

> ℹ️ backend は Docker コンテナ内で動くため `VAULT_ADDR` に `localhost` / `127.0.0.1` は使えません（コンテナ自身を指してしまいます）。同一 VM でも VM の LAN IP（証明書生成で指定した IP）を指定してください。

### 4-3. 既知ホスト鍵と初期管理者を準備

`config/known_hosts.example` を参考に、信頼できる経路で照合した接続先・踏み台の SSH ホスト鍵を `config/known_hosts` に配置します。本番ではファイルを backend に読み取り専用でマウントします。対象のネットワークは `SSH_ALLOWED_CIDRS` に指定します。

```bash
docker compose -f docker-compose.prod.yml build
docker compose -f docker-compose.prod.yml run --rm --no-deps backend \
  ./conduit bootstrap-admin --login admin
```

端末に表示せず一時パスワードを入力します。既存サーバーを更新する場合は先に停止して DB・録画をバックアップしてください。初期化・移行・復旧の詳細は [導入手順](docs/admin-user-implementation.md) を参照してください。

### 4-4. Conduit を起動

```bash
docker compose -f docker-compose.prod.yml up -d --build
```

### 4-5. 動作確認

```bash
# ヘルスチェック
curl -k https://localhost/healthz

# ログ確認
docker compose -f docker-compose.prod.yml logs -f
```

ブラウザで `https://<VMのIP>` を開いてください。
自己署名証明書の警告が出た場合は「詳細設定」→「続行」で進めてください。

---

## 接続方法

### Web ブラウザ

ブラウザで設定した `PUBLIC_URL` を開き、Conduit 管理者アカウントでログインして初回パスワードを変更します。管理画面で接続先、SSH アカウント、利用者、権限を登録してください。ユーザー画面では許可された接続先を選択してワンクリックで接続します。

### conduit-cli

ローカル端末から `conduit-cli` で接続する場合は、まず Web ブラウザで初回パスワード変更を済ませたうえでログインします。自己署名 TLS 証明書を使用している環境では `--ca-cert`（または `CONDUIT_CA_CERT` / `config.yaml` の `server.ca_cert`）で証明書ファイルを指定してください：

```bash
conduit-cli login --server https://<VMのIPまたはホスト名> --ca-cert ./nginx/certs/server.crt -u <ログインID>
conduit-cli list
conduit-cli ssh <ターゲット名>
```

> ℹ️ `conduit-cli` 用の SSH 証明書は TTL=12h で発行・ローカルキャッシュされます。Vault トークンをクライアント端末へ配布する必要はありません。

DB と録画には Compose の永続ボリュームを使用します。通常の `down` はデータを保持します。バックアップは backend を停止して DB と録画を合わせて取得してください。`down -v` は永続データを削除します。

---

## 緊急アクセス経路（Break-glass）の確保

Conduit は SSH パスワード認証を廃止し、接続先の認証を Vault 発行の SSH 証明書に一本化しています。そのため、**Vault 自体が停止・Sealed 状態・トークン失効に陥ると、Conduit（Web・`conduit-cli` の新規発行）経由ではどのサーバーにも SSH 接続できなくなります**。

障害復旧不能を防ぐため、運用ルールとして以下を必ず確保してください：

1. **Vault ホスト（および最低 1 台の管理経路）への独立アクセス**: クラウドコンソール（AWS SSM / GCP Serial Console / Proxmox・VMware コンソール等）または Conduit 外で管理する緊急用（Break-glass）SSH 鍵を必ず維持してください。
2. **接続先サーバーの `sshd_config` 設定**: 緊急用アカウントまたは管理者の緊急用公開鍵（`~/.ssh/authorized_keys`）を完全に塞がない構成にしておき、Vault 障害時に直接ログインして復旧作業を行える状態を保ってください。
3. **Unseal Keys と Root Token の保管**: Vault を別管理の場所へ安全に保管し、再起動後の復旧手順を事前に確認しておいてください。

---

## 起動・停止・再起動

```bash
# Vault
docker compose -f docker-compose.vault.yml start   # 起動
docker compose -f docker-compose.vault.yml stop    # 停止

# Conduit
docker compose -f docker-compose.prod.yml start    # 起動
docker compose -f docker-compose.prod.yml stop     # 停止
docker compose -f docker-compose.prod.yml down && docker compose -f docker-compose.prod.yml up -d  # 再起動（.env.prod の変更を反映させる場合）
# ※ restart コマンドは .env.prod の変更を読み込まないため、環境変数を変更した場合は down → up を使うこと
```

### Vault の自動 Unseal（VM 再起動後）

VM を再起動すると Vault が Sealed 状態になります。自動 Unseal を設定することで、再起動後も自動的に Unseal されます。

#### 自動 Unseal のセットアップ（初回のみ）

```bash
sudo bash scripts/vault-auto-unseal-setup.sh
```

スクリプトが対話的に以下を行います:
1. Unseal Key を入力（通常 3 つ）→ リポジトリ内 `unseal-keys` に保存（root のみ読み取り可・mode 600）
2. `/usr/local/bin/vault-auto-unseal.sh` を配置
3. systemd サービス + タイマーを作成・有効化（VM 起動 30 秒後に自動実行）

セットアップ後は VM を再起動するだけで Vault が自動的に Unseal されます。

```bash
# ログ確認
journalctl -u vault-auto-unseal.service -f

# 手動で今すぐ Unseal
sudo systemctl start vault-auto-unseal.service

# タイマー状態確認
systemctl status vault-auto-unseal.timer
```

> ⚠️ Unseal Key はリポジトリ内 `unseal-keys` に平文で保存されます（`.gitignore` 済み）。本番環境では
> [HashiCorp Vault Auto Unseal (Transit/KMS)](https://developer.hashicorp.com/vault/docs/configuration/seal) の利用を推奨します。

#### 手動 Unseal（自動 Unseal を設定していない場合）

```bash
docker exec conduit-vault vault operator unseal  # ×3回（Unseal Keys を使用）
```

---

## アップデート

```bash
# リポジトリを更新
git pull

# Vault
docker compose -f docker-compose.vault.yml pull
docker compose -f docker-compose.vault.yml up -d

# Conduit — フロントのビルドも Docker 内で完結
docker compose -f docker-compose.prod.yml up -d --build
```

---

## トラブルシューティング

### Vault が起動しない（permission denied）

`docker logs conduit-vault` に以下が出る場合:

```
storage migration check error: error="open /vault/data/core/_migration: permission denied"
```

vault-data ディレクトリの所有者が合っていません:

```bash
docker compose -f docker-compose.vault.yml down
sudo chown -R 100:100 vault-data
docker compose -f docker-compose.vault.yml up -d
```

### Vault の再初期化（データを完全にリセットする場合）

```bash
# 1. コンテナとボリュームを削除
docker compose -f docker-compose.vault.yml down -v

# 2. vault-data を削除して再作成
sudo rm -rf vault-data
mkdir -p vault-data
sudo chown -R 100:100 vault-data

# 3. 起動
docker compose -f docker-compose.vault.yml up -d

# 4. 起動確認（"Vault server started!" が出るまで待つ）
docker logs -f conduit-vault

# 5. 初期化
bash scripts/vault-init-prod.sh

# 6. 自動 Unseal の再セットアップ
sudo bash scripts/vault-auto-unseal-setup.sh
```

> ⚠️ 再初期化すると CA が再生成されます。接続先 SSH サーバーの `/etc/ssh/trusted-ca.pub` も更新が必要です。

### vault-init-prod.sh が "Vault が起動していません" でループする

Vault がまだポート 8200 でリッスンしていません。ログを確認してから再実行してください:

```bash
docker logs conduit-vault          # エラーがないか確認
curl http://localhost:8200/v1/sys/health  # 応答があれば起動済み
bash scripts/vault-init-prod.sh
```

### Vault が Sealed

```bash
docker exec conduit-vault vault status
docker exec conduit-vault vault operator unseal  # ×3回
```

自動 Unseal が設定済みの場合は以下でも可:

```bash
sudo systemctl start vault-auto-unseal.service
```

### 502 Bad Gateway

Conduit バックエンドが起動していない可能性があります:

```bash
docker compose -f docker-compose.prod.yml logs backend
```

### SSH connection failed

1. Vault が Unseal されているか確認: `curl http://<VMのIP>:8200/v1/sys/health`
2. SSH サーバーに CA 公開鍵が設定されているか確認
3. 接続ユーザーが SSH サーバーに存在するか確認
```
