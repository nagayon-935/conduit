# Conduit — Web SSH Terminal & CLI

[![CI](https://github.com/nagayon-935/Conduit/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/nagayon-935/Conduit/actions/workflows/ci.yml)
[![Coverage Status](https://coveralls.io/repos/github/nagayon-935/conduit/badge.svg?branch=main)](https://coveralls.io/github/nagayon-935/conduit?branch=main)
[![Go Version](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)](https://go.dev/doc/go1.25)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> ⚠️ **開発中 (Work in Progress)**
> このプロジェクトは現在開発中であり、実環境での動作確認は行っていません。
> 本番環境での使用は推奨しません。

10 数人規模の運用・開発チームに向けた、Linux / OpenSSH サーバー向けの統合 SSH 基盤です（ネットワーク機器の独自 CLI や SSH パスワード認証は対象外です）。
HashiCorp Vault が発行する短命 SSH 証明書で認証し、**Web ターミナル**と **`conduit-cli`** の両方から統一された権限管理・ホスト鍵検証・接続監査のもとに SSH 接続できます。

- **Web ターミナル**: 5 分 TTL の証明書を発行し、ワンクリック接続・WebSocket 経由のリアルタイム操作・asciinema v2 セッション録画・読み取り専用ライブ共有に対応。
- **`conduit-cli`**: Conduit サーバー経由で 12 時間 TTL の証明書と検証済み `known_hosts` を自動取得・キャッシュし、手元のネイティブ `ssh` コマンドで接続。

---

## アーキテクチャ

```text
Browser (/login, /app, /admin)              Local terminal (conduit-cli)
    │ Cookie + CSRF + Origin                   │ HTTPS (Bearer token)
    ▼                                          ▼
                  Conduit Server (Go)
                      ├─ /api/auth/*     (Web ログイン・パスワード変更)
                      ├─ /api/app/*      (接続・セッション・共有・録画)
                      ├─ /api/admin/*    (ユーザー・接続先・権限・監査・運用設定)
                      ├─ /api/cli/*      (CLI ログイン・接続先一覧・12h 証明書発行)
                      └─ /ws?ticket=…    (Cookie に紐づく 1 回限りチケット)
                           │
                           ├─ HashiCorp Vault (Conduit Server のみが署名要求)
                           │    └─ key_id=conduit:<login>:web|cli (Web=5m / CLI=12h)
                           ├─ SQLite (利用者・権限・履歴・監査・運用設定)
                           ├─ asciinema .cast (Web セッション録画)
                           └─ Linux / OpenSSH 接続先 (任意で 1 段の踏み台経由)
```

Conduit のログインユーザーと接続先の SSH アカウントを分離しています。同じ SSH ユーザー名（例: `ubuntu`）を複数人で共有しても、Vault 証明書の `key_id`（`conduit:<login>:web|cli`）で、接続先の sshd ログから利用者と接続経路を追跡できます。Conduit の履歴には Web セッションと CLI 証明書の発行を記録し、端末録画は Web セッションで利用できます。
Vault へのアクセス権限を持つのは Conduit Server のみであり、利用者端末へ Vault トークンを配布する必要はありません。

初回管理者作成、既存データ移行、復旧、権限・期限・共有の詳細は [導入手順](docs/admin-user-implementation.md)、設計の根拠は [分離設計](docs/admin-user-design.md) を参照してください。

## 技術スタック

### バックエンド

- **Go 1.25**
- `golang.org/x/crypto/ssh` — SSH クライアント・証明書認証・`known_hosts` 検証
- `github.com/gorilla/websocket` — WebSocket サーバー
- `modernc.org/sqlite` — 利用者・権限・履歴・監査の永続化（cgo 不要の Pure Go SQLite）
- HashiCorp Vault HTTP API — SSH 証明書署名（Web: 5m / CLI: 12h）
- asciinema v2 (`.cast`) — セッション録画フォーマット

### フロントエンド

- **React 18 + TypeScript**
- `@xterm/xterm` — ターミナルエミュレータ（WebGL レンダラー）
- `@xterm/addon-fit` — ウィンドウサイズ自動追従
- `@xterm/addon-webgl` — GPU アクセラレーション描画
- `@xterm/addon-search` — ターミナル内検索
- `asciinema-player` — 録画再生プレイヤー
- Vite 5 — ビルドツール・開発サーバー

### CLI

- **Cobra** — コマンドラインインターフェース
- **Viper** — 設定ファイル・環境変数読み込み

---

## ディレクトリ構成

```text
.
├── cmd/
│   ├── server/          # Web サーバーのエントリポイント (bootstrap-admin / reset-password 含む)
│   └── cli/             # conduit-cli のエントリポイント
├── internal/
│   ├── api/             # HTTP ハンドラー (auth, access, cli, logs, maintenance, policies, registered, sharing, targets, users)
│   ├── cli/             # conduit-cli の API クライアント・設定・キャッシュ・ssh 実行ランナー
│   ├── config/          # 環境変数設定・シークレット型
│   ├── control/         # 永続 DB・本人確認・利用者・対象・権限・監査
│   ├── recording/       # asciinema v2 録画レコーダー
│   ├── session/         # 所有者付き SSH 状態・GC・SafeConn
│   ├── sshconn/         # 鍵生成・SSH ダイアル・ProxyJump・ホスト鍵検証
│   ├── tunnel/          # WebSocket↔SSH ポンプ・PTY リサイズ
│   └── vault/           # Vault クライアント
├── tests/               # E2E 統合テスト
└── frontend/            # React フロントエンド
    └── src/
        ├── portal/      # ログイン・接続先一覧・作業場・履歴・共有・管理者画面
        ├── api/         # Cookie・CSRF 対応 REST クライアント
        ├── components/  # Terminal, TerminalPool, TerminalStatusBar, TabBar, SearchOverlay
        ├── hooks/       # useTerminal, useWebSocket, useSearchController, useFontSizeShortcuts
        ├── themes/      # ターミナルカラーテーマ定義
        ├── utils/       # format, searchHistory
        └── types/       # 型定義
```

---

## 本番デプロイ

詳細は [DEPLOY.md](DEPLOY.md) を参照してください。

### 接続先 SSH サーバーのセットアップ

Conduit から接続したい Linux / OpenSSH サーバーで以下のスクリプトを実行します：

```bash
curl -fsSL https://raw.githubusercontent.com/nagayon-935/Conduit/main/scripts/setup-ssh-server.sh \
  | bash -s http://<VaultのIP>:8200
```

またはリポジトリをクローンしている場合：

```bash
bash scripts/setup-ssh-server.sh http://<VaultのIP>:8200
```

スクリプトが行うこと：

1. Vault から CA 公開鍵を取得し `/etc/ssh/trusted-ca.pub` に保存
2. `/etc/ssh/sshd_config` に `TrustedUserCAKeys` を追記
3. `sshd` を再読み込み

---

## ユーザーガイド

### ログインと接続

管理者がアカウントを作成（またはパスワードをリセット）すると 16 文字の一時パスワードが自動生成されます。ユーザーは受け取ったアカウントでログインし、初回ログイン時にパスワードを変更します。

「接続先」では管理者に許可された接続先を検索・選択してワンクリックで接続します。接続先はすべて Vault 証明書認証（短命証明書をサーバー上で都度発行）を使用するため、接続先に対するパスワードや秘密鍵の入力は不要です。踏み台（ProxyJump）が `pubkey` 認証に設定されている場合のみ、接続時に踏み台用の SSH 秘密鍵（および必要に応じてパスフレーズ）を指定します。SSH 秘密情報はブラウザや DB に保存しません。

### 作業場・セッション・共有

複数の端末をタブで利用できます。履歴や管理画面へ移動しても端末接続は裏で維持され、公開 ID とタブ配置をブラウザに保持して、再読み込み時は所有権と生存状態を確認して再接続します。

タブを閉じても SSH セッションは既定で **5 分間**保持されます。「自分のセッション」の「終了」は SSH プロセスを終了します。ログアウト時にもすべての自分の SSH を終了するか選択できます。

共有は指定したログインユーザーへの**読み取り専用ライブ共有**です。閲覧者もログインが必要で、リンクを知っているだけでは閲覧できません。共有の停止・期限切れ・権限取り消しを行うと、既存の閲覧接続も即座に切断されます。

「接続履歴」では自分の接続履歴と録画を再生できます。管理者は管理画面で全体の履歴・録画・監査ログを確認し、理由を記録してセッションや共有を停止できます。

---

## ターミナル操作

### キーボードショートカット

| ショートカット | 機能 |
|---------------|------|
| `Ctrl` + `=`（macOS は `Cmd` + `=` も可） | フォントサイズを拡大 |
| `Ctrl` + `-`（macOS は `Cmd` + `-` も可） | フォントサイズを縮小 |
| `Ctrl` + `F` | ターミナル内検索を開く / 閉じる |
| `Enter` | 次の検索結果へ |
| `Shift` + `Enter` | 前の検索結果へ |
| `Escape` | 検索を閉じる |

ショートカットは選択中の端末に適用します。

---

## conduit-cli

`conduit-cli` は、ローカルのターミナルから Conduit サーバーに認証し、12 時間有効な Vault SSH 証明書と検証済み `known_hosts` を受け取ってネイティブの `ssh` コマンドを実行するクライアントです。手元に `VAULT_ADDR` や `VAULT_TOKEN` を持つ必要はありません。

### ビルド

```bash
make build-cli
# → bin/conduit-cli
```

### 設定方法（環境変数・フラグ・設定ファイル）

設定値は次の優先順位で解決されます：

1. コマンドラインフラグ
2. 環境変数
3. 設定ファイル（`--config`、または設定ディレクトリ内の `config.yaml`）
4. デフォルト値

| 環境変数 | フラグ | 説明 |
|---------|--------|------|
| `CONDUIT_SERVER_URL` | `--server` | Conduit サーバーの URL（例: `https://conduit.example.com`） |
| `CONDUIT_CA_CERT` | `--ca-cert` | 自己署名証明書等のサーバー TLS CA 証明書パス |
| `CONDUIT_INSECURE` | `--insecure` | サーバー TLS 証明書検証をスキップ（検証用・非推奨） |
| `CONDUIT_KNOWN_HOSTS` | `--known-hosts` | サーバーから `known_hosts` が配布されない開発時等のフォールバック先 |
| `CONDUIT_JUMP_IDENTITY` | `--jump-identity` | `pubkey` 認証の踏み台で使う秘密鍵パス |
| `CONDUIT_LOG_LEVEL` | `--log-level` | ログレベル（`silent` / `info` / `debug`、既定: `silent`） |
| `CONDUIT_CONFIG` | — | 設定・セッション・証明書キャッシュのディレクトリ。既定は `$XDG_CONFIG_HOME/conduit` または `~/.config/conduit` |
| — | `--config` | 読み込む設定ファイルを指定 |

設定ファイル `~/.config/conduit/config.yaml` の例：

```yaml
server:
  url: "https://conduit.example.com"
  ca_cert: "$HOME/.config/conduit/ca.crt"
  insecure: false

ssh:
  known_hosts: "$HOME/.ssh/known_hosts"
  jump_identity: "$HOME/.ssh/id_bastion"

log:
  level: "silent"              # silent | info | debug
```

### サブコマンドと使用例

初回ログイン前に、ブラウザで Web UI（`/login`）にログインして一時パスワードを変更しておく必要があります。

```bash
# 1. Conduit サーバーにログイン（Bearer トークンを ~/.config/conduit/session.json に保存）
./bin/conduit-cli login --server https://conduit.example.com -u alice

# 自己署名証明書を使う場合
export CONDUIT_CA_CERT="$PWD/nginx/certs/server.crt"
./bin/conduit-cli login --server https://192.168.1.100 -u alice

# 2. 接続が許可されているターゲット一覧を表示
./bin/conduit-cli list

# 3. ターゲットへ SSH 接続（ターゲット名 / user@ターゲット名 / host[:port] / account_id で指定可）
./bin/conduit-cli ssh web-prod
./bin/conduit-cli ssh ubuntu@web-prod
./bin/conduit-cli ssh web-prod --account ubuntu

# pubkey 認証の踏み台経由で接続する場合
./bin/conduit-cli ssh --jump-identity ~/.ssh/id_bastion db-internal

# リモートコマンド実行・詳細ログ表示・キャッシュを無視して新規証明書を取得
./bin/conduit-cli ssh web-prod -- ls -la
./bin/conduit-cli ssh -vv --no-cache web-prod

# 4. ログアウト（サーバー上の CLI トークンを失効させ、ローカルのセッションとキャッシュをゼロ埋め削除）
./bin/conduit-cli logout

# 5. バージョン確認
./bin/conduit-cli version
```

### 証明書キャッシュ・`known_hosts` 配布・制限事項

- **12 時間キャッシュと自動更新**: 発行された Ed25519 秘密鍵と 12h 証明書は `~/.config/conduit/cache/` にパーミッション `0600` でキャッシュされ、有効期限の残り 60 秒を切るか接続先・踏み台構成が変化すると自動で新規発行されます。
- **`known_hosts` の自動配布**: サーバーの `KNOWN_HOSTS_PATH` から対象ホスト・踏み台の公開鍵が自動配布され、一時 `ssh_config` に `StrictHostKeyChecking yes` を設定してネイティブ `ssh` を起動します。
- **即時強制切断の対象外**: `conduit-cli` の証明書は一度発行されると **TTL（12 時間）満了まで接続先 sshd で有効**です。Web セッションのような管理者からの即時強制切断やセッション録画・ライブ共有の対象にはなりません（権限剥奪や `logout` は以後の新規証明書発行を拒否します）。

### 終了コード

| コード | 意味 |
|--------|------|
| `0` | 正常終了 |
| `ssh` の終了コード | `ssh` コマンド自体が返したコード |
| `1` | 引数・設定ファイル・環境変数・ターゲット解決のエラー |
| `2` | 認証・サーバー API エラー |
| `3` | 鍵生成エラー |
| `4` | `ssh` コマンドが見つからない |
| `130` | ユーザーによる中断（Ctrl+C / SIGTERM） |

---

## ローカル開発セットアップ

### 前提条件

- Go 1.25+
- Node.js 20（CI・Docker ビルドと同じ系列）
- HashiCorp Vault（SSH Secrets Engine 有効化済み）

### 環境変数

| 変数 | 既定値 | 内容 |
| --- | --- | --- |
| `VAULT_ADDR` / `VAULT_TOKEN` / `VAULT_SSH_ROLE` | 必須 | サーバー側の Vault 連携 |
| `VAULT_SSH_MOUNT` | `ssh` | SSH Secrets Engine |
| `SERVER_PORT` | `8080` | API リッスンポート。Vite の既定プロキシ先は `8888` |
| `PUBLIC_URL` | リクエストの同一ホスト | ブラウザで使うオリジン。本番は HTTPS、Vite は `http://localhost:5173` を明示 |
| `CONDUIT_DEV_HTTP` | 無効 | `true` で明示的な HTTP 開発用 Cookie・ホスト鍵未設定の例外 |
| `KNOWN_HOSTS_PATH` | 本番は必須 | 接続先と踏み台の known_hosts |
| `SSH_ALLOWED_CIDRS` | 空（全拒否） | SSH 接続先・踏み台の許可ネットワーク（カンマ区切り） |
| `TRUSTED_PROXY_CIDRS` | 空 | `X-Real-IP` を信用するプロキシの送信元だけを指定 |
| `DB_PATH` | `./data/conduit.db` | 永続 SQLite。Web のメモリストアは廃止 |
| `GRACE_PERIOD` | `5m` | 初期の SSH 再接続猶予 |
| `SESSION_GC_INTERVAL` | `1m` | SSH の GC 間隔 |
| `SESSION_IDLE_TIMEOUT` | `30m` | 初期の SSH 無入力期限。`0` で無効 |
| `RECORDING_ENABLED` | 未設定（無効） | 初期の録画設定。空文字で無効、空でない値で有効 |
| `RECORDING_DIR` | `./recordings` | 録画ディレクトリ（DB と合わせて永続化） |

期限・録画・保持期間は管理画面の運用設定で変更できます。DB に保存済みの運用設定が初期環境変数より優先します。

初期管理者作成と具体的な起動例は [導入手順](docs/admin-user-implementation.md#初回セットアップ) を参照してください。

### バックエンド起動

```bash
# 依存パッケージ取得
go mod download

# ビルド & 起動
make build
make run

# または開発モード（go run）
make dev
```

### フロントエンド起動

```bash
cd frontend
npm ci
npm run dev   # http://localhost:5173 で起動
```

> Vite の既定プロキシ先は `localhost:8888` です。`SERVER_PORT=8888` と `PUBLIC_URL=http://localhost:5173` を設定してください。
> Vite の開発サーバーが `/api` と `/ws` を自動プロキシします。

### CLI ビルド

```bash
make build-cli
# または両方まとめて
make build-all
```

---

## テスト

```bash
# 全テスト（レースディテクター付き）
make test

# カバレッジレポート
go test -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

フロントエンドは `cd frontend && npm test && npm run build` で検証します。Go の統合テストでは Cookie ログイン、対象登録、grant、Vault 署名、実際の SSH 端末入出力・再接続を通して確認します。

---

## CI/CD とリリース

| 契機 | 実行内容 |
| --- | --- |
| ブランチへの push、`main` 宛てのプルリクエスト | Go の vet・race テスト・カバレッジ、フロントエンドのテスト・型検査・ビルド、本番 Compose 構成の検証と両イメージのビルド |
| `main` への push の CI 成功 | 対象コミットが CD 開始時の `main` 先頭なら backend と frontend を GHCR に公開。デプロイが有効な環境では両イメージを digest 指定で起動 |
| バージョンタグ（例 `v1.2.3`）の push | タグのコードで CI を実行。成功後、両イメージを公開し、Linux amd64・arm64 用のサーバーと CLI、`frontend-dist.tar.gz` を GitHub Release に添付 |

本番デプロイの有効化とバージョンを指定した更新手順は [デプロイ手順](DEPLOY.md#github-actions-からのデプロイ) を参照してください。

## API

- `/api/auth/*`: Web ログイン・ログアウト・パスワード変更
- `/api/app/*`: 所有する接続・履歴・録画・ライブ共有
- `/api/admin/*`: 管理者によるユーザー・接続先・grant・運用管理
- `/api/cli/*`: `conduit-cli` 向け Bearer トークン認証（`login`, `logout`, `targets`, `certs`）

Web 側の変更 API は Cookie、`X-CSRF-Token`、同一オリジンの `Origin` が必要です。

Web 端末の接続作成は `POST /api/app/sessions` に `target_account_id`（`pubkey` 踏み台経由時のみ `jump_credentials`）を送ります。ホスト・SSH 名・認証方式・踏み台の上書きは拒否します。レスポンスの `id` は公開 ID であり、接続能力を持つトークンではありません。

端末は所有者・共有宛先の権限を検証して `ws-ticket` から 30 秒のチケットを発行し、Cookie とともに `/ws?ticket=...` で一回限り使用します。Binary frame は端末入出力、Text frame は ping/resize の JSON 制御です。

`GET /healthz` は公開の最小 liveness です。旧匿名 API・旧 WS token/share 接続は廃止しました。現行の API は [バックエンド](docs/backend.md)、権限と運用手順は [管理者ガイド](docs/admin-user-implementation.md) を参照してください。

---

## ライセンス

MIT
