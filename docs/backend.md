# Conduit バックエンド

Go で実装された HTTP / WebSocket サーバーです。Web および CLI のユーザー認証・権限管理・接続履歴・監査ログを SQLite で永続化し、Vault から発行した短命 SSH 証明書で Web ターミナル（TTL=5分）と `conduit-cli`（TTL=12時間）の両方に認証基盤を提供します。

## 技術スタック

| ライブラリ | 用途 |
|-----------|------|
| Go 1.25 | 言語 |
| `golang.org/x/crypto/ssh` | SSH クライアント・証明書認証・ホスト鍵検証 |
| `github.com/gorilla/websocket` | WebSocket サーバー |
| `modernc.org/sqlite` | 利用者・接続先・権限・履歴・監査イベントの永続化（Pure Go） |
| HashiCorp Vault HTTP API | SSH 証明書署名リクエスト |

## パッケージ構成

```
cmd/server/
├── main.go              # エントリポイント。依存を組み立てて HTTP サーバーを起動・グレースフルシャットダウン
└── offline.go           # オフライン管理コマンド（bootstrap-admin / reset-password）

cmd/cli/
└── main.go              # conduit-cli エントリポイント（login / logout / list / ssh / version）

internal/
├── api/
│   ├── handler.go       # Handler 構造体・ヘルスチェック・JSON レスポンス・ロギングミドルウェア
│   ├── auth.go          # ルート登録・Cookie/CSRF/Origin 検証・ログイン/ログアウト/パスワード変更
│   ├── users.go         # 管理者によるユーザー作成（一時パスワード自動生成）・更新・パスワードリセット
│   ├── targets.go       # 管理者による接続先・SSH アカウント管理、利用者向け許可済みターゲット一覧
│   ├── access.go        # 権限検査・セッション一覧/強制終了・アクセス権失効の即時反映・grant 管理
│   ├── registered.go    # POST /api/app/sessions（DNS ピン留め・CIDR 検証・SSH 接続確立）・録画配信
│   ├── sharing.go       # 1回限り WS チケット発行・GET /ws・セッション共有
│   ├── cli.go           # CLI 用 API（/api/cli/login, logout, targets, certs）・12h 証明書発行・known_hosts 抽出
│   ├── policies.go      # 運用設定（保持期間・タイムアウト・録画）
│   ├── logs.go          # 接続履歴・監査イベント・管理者ヘルスチェック・共有一覧
│   └── maintenance.go   # 定期メンテナンス（権限再検証・録画/ログ/監査/期限切れデータの保持期間処理）
├── cli/
│   ├── client.go        # Conduit サーバー向け HTTPS API クライアント
│   ├── config.go        # 設定ファイル・環境変数読込（CONDUIT_SERVER_URL 等）
│   ├── store.go         # CLI セッション・12h 証明書キャッシュ保存・ゼロ埋め削除・ターゲット解決
│   ├── runner.go        # 一時 ssh_config / known_hosts 生成（StrictHostKeyChecking yes）とネイティブ ssh 起動
│   └── tty.go           # TTY 判定
├── config/
│   ├── config.go        # 環境変数を読み込んで Config 構造体に変換
│   └── secret.go        # ログ出力等で伏せられるシークレット型
├── control/
│   ├── store.go         # SQLite スキーマ・トランザクション監査
│   ├── identity.go      # ユーザー認証・Web/CLI ログインセッション管理・初期管理者ブートストラップ
│   ├── models.go        # ドメインモデル（User, Target, Account, Grant, Share, Log, Audit）
│   ├── resources.go     # 汎用制御オブジェクト・共有・権限の保存/取得/削除
│   ├── logs.go          # 接続履歴・監査ログの記録・検索・保持期間削除
│   ├── policy.go        # 運用ポリシー定義（DefaultPolicy）
│   ├── password.go      # Argon2id パスワードハッシュ・一時パスワード・ランダムトークン生成
│   └── lock_*.go        # DB ファイルロック
├── recording/
│   └── recorder.go      # asciinema v2 (.cast) セッション録画レコーダー
├── session/
│   ├── session.go       # Session 構造体定義・WebSocket ブロードキャスト・状態遷移
│   ├── safews.go        # SafeConn（ミューテックスによる WebSocket 書き込み直列化）
│   ├── store.go         # インメモリセッションストア
│   └── manager.go       # セッションの作成・アタッチ・終了・GC（再接続猶予・アイドル期限切れ削除）
├── sshconn/
│   ├── keygen.go        # Ed25519 鍵ペア生成
│   └── dialer.go        # SSH クライアント接続・アドレスピン留め・ProxyJump・PTY リクエスト
├── tunnel/
│   ├── pump.go          # WebSocket ↔ SSH ストリームの双方向ブリッジ
│   └── pty.go           # PTY リサイズ処理
└── vault/
    ├── client.go        # VaultClient インターフェース・Client 実装
    └── certificate.go   # POST /v1/{mount}/sign/{role} で証明書署名（key_id・ttl 指定対応）
```

## 主な API エンドポイント

| メソッド | パス | 説明 |
|---------|------|------|
| `GET` | `/healthz` | Liveness ヘルスチェック |
| `GET` | `/api/auth/csrf` | CSRF トークン取得 |
| `POST` | `/api/auth/login` | Web ログイン（Cookie セッション発行） |
| `GET` | `/api/auth/me` | ログイン中ユーザー情報取得 |
| `POST` | `/api/auth/logout` | Web ログアウト（任意で所有 SSH セッションも終了） |
| `POST` | `/api/auth/password` | パスワード変更 |
| `POST` | `/api/cli/login` | CLI ログイン（Bearer トークン発行） |
| `POST` | `/api/cli/logout` | CLI ログアウト（トークン失効） |
| `GET` | `/api/cli/targets` | CLI ユーザーに許可された接続先・アカウント一覧 |
| `POST` | `/api/cli/certs` | CLI 用 12h 証明書署名と `known_hosts` エントリ返却 |
| `GET` | `/api/app/targets` | 利用者に許可された接続先・アカウント一覧 |
| `POST` | `/api/app/sessions` | 登録済みアカウントへ SSH 接続してセッションを作成 |
| `GET` | `/api/app/sessions` | 自分のアクティブセッション一覧 |
| `GET` / `DELETE` | `/api/app/sessions/{id}` | セッション詳細取得 / 終了 |
| `POST` | `/api/app/sessions/{id}/ws-ticket` | WebSocket 接続用の 1 回限りチケットを発行 |
| `GET` | `/api/app/sessions/{id}/share-candidates` | 共有先候補ユーザー一覧 |
| `GET` / `POST` | `/api/app/sessions/{id}/shares` | セッション共有の一覧・作成 |
| `DELETE` | `/api/app/sessions/{id}/shares/{share}` | セッション共有の停止 |
| `GET` | `/api/app/shared/{share}` | 共有セッション情報の取得 |
| `POST` | `/api/app/shared/{share}/ws-ticket` | 共有閲覧用 WS チケット発行 |
| `GET` | `/ws?ticket=...` | WebSocket にアップグレードしてターミナルストリームを開始 |
| `GET` | `/api/app/logs` | 自分の接続履歴一覧 |
| `GET` | `/api/app/recordings/{id}` | セッション録画（asciinema `.cast`）の取得 |
| `*` | `/api/admin/*` | 管理者 API（ユーザー・接続先・アカウント・権限・セッション・共有・設定・監査・全体履歴・稼働状態） |

## 接続フロー

### 認証方式

- **接続先アカウント**: `vault`（Vault 短命 SSH 証明書）のみに対応。
- **踏み台アカウント（任意・1 段）**: `vault` または `pubkey`（接続時にユーザーが秘密鍵/パスフレーズを指定）に対応。

### Web ターミナル接続

```text
POST /api/app/sessions
  1. Cookie / CSRF / Origin と対象アカウントへの connect 権限を検証
  2. 接続先（および踏み台）のホスト名を解決し、禁止アドレスと SSH_ALLOWED_CIDRS を検証して IP をピン留め
  3. メモリ上で Ed25519 鍵ペアを生成し、Vault から短命証明書（TTL=5m, key_id=conduit:<login>:web）を取得
  4. ピン留めした IP へ SSH 接続を確立し PTY を起動（踏み台 pubkey 時のみ指定された秘密鍵を使用）
  5. 接続中に権限や設定が変更されていないか再確認し、セッションと接続ログ（source="web"）を登録

POST /api/app/sessions/{id}/ws-ticket → GET /ws?ticket=<ticket>
  1. 30 秒有効・1 回限りのチケットを検証して消費
  2. WebSocket にアップグレードしセッションへアタッチ
  3. readPump / sshToClientPumpDrained: SSH stdout → 全 WebSocket へブロードキャスト
  4. writePump / StartStdinForwarder: WebSocket → SSH stdin（バイナリ=入力、テキスト=ping/resize 制御）
  5. WS 切断後も再接続猶予期間（デフォルト 5 分）セッションを保持
```

### conduit-cli 証明書発行

```text
POST /api/cli/certs
  1. Bearer トークンと対象アカウントへの connect 権限を検証
  2. サーバーで接続先・踏み台の DNS/IP と SSH_ALLOWED_CIDRS を検証（SSH 接続時の名前解決は CLI 端末側）
  3. KNOWN_HOSTS_PATH から対象ホスト・踏み台の検証済みホスト鍵エントリを抽出
  4. クライアントから送信された Ed25519 公開鍵に対し Vault で署名（TTL=12h, key_id=conduit:<login>:cli）
  5. 発行中に権限や設定が変更されていないか再確認し、接続ログ（source="cli"）を記録して証明書と known_hosts を返却
```

## 環境変数

| 変数名 | 必須 | デフォルト | 説明 |
|--------|------|-----------|------|
| `VAULT_ADDR` | ✅ | — | Vault サーバーのアドレス |
| `VAULT_TOKEN` | ✅ | — | Vault アクセストークン |
| `VAULT_SSH_ROLE` | ✅ | — | SSH 署名ロール名 |
| `VAULT_SSH_MOUNT` | | `ssh` | Vault SSH Secrets Engine マウントパス |
| `SERVER_PORT` | | `8080` | HTTP リッスンポート |
| `PUBLIC_URL` | | 同一ホスト | ブラウザのオリジン（本番は HTTPS URL） |
| `CONDUIT_DEV_HTTP` | | `false` | ローカル HTTP 開発モード有効化 |
| `KNOWN_HOSTS_PATH` | 本番必須 | — | SSH ホスト鍵検証用の `known_hosts` パス |
| `SSH_ALLOWED_CIDRS` | | 空（全拒否） | 接続を許可する SSH ターゲット/踏み台の CIDR（カンマ区切り） |
| `TRUSTED_PROXY_CIDRS` | | 空 | `X-Real-IP` ヘッダーを信頼するリバースプロキシの CIDR |
| `DB_PATH` | | `./data/conduit.db` | SQLite データベースファイルパス |
| `GRACE_PERIOD` | | `5m` | 切断後のセッション保持期間（初期値） |
| `SESSION_GC_INTERVAL` | | `1m` | 期限切れセッション GC 間隔 |
| `SESSION_IDLE_TIMEOUT` | | `30m` | 無入力セッションの自動切断時間（`0` で無効） |
| `RECORDING_ENABLED` | | 未設定 | 空でない値で録画を初期有効化。無効にするには未設定または空文字を使用 |
| `RECORDING_DIR` | | `./recordings` | セッション録画ファイルの保存先ディレクトリ |

## 起動

```bash
# 依存パッケージ取得
go mod download

# 開発
make dev

# ビルド
make build
./bin/conduit

# Docker
docker compose up -d --build
```

## テスト

```bash
# 全テスト（レースディテクター付き）
make test

# カバレッジ
go test -race -count=1 -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

Go の統合テストはプロセス内の SSH サーバーと模擬 Vault を使います。テスト実行にはローカルポートを開ける環境と、race 検出用の C コンパイラが必要です。

## Docker

`docker/backend/Dockerfile` はマルチステージビルドで構成されています：

1. **builder**: Go アルパインイメージで `CGO_ENABLED=0` のスタティックバイナリをビルド
2. **runtime**: Alpine に `ca-certificates` と `tzdata` のみを追加した軽量イメージ
