# Conduit バックエンド

Go で実装された HTTP / WebSocket サーバーです。Web ユーザー認証・権限管理・監査を SQLite で永続化し、Vault から発行した短命 SSH 証明書（または登録アカウントに応じた認証方式）でブラウザと SSH サーバーの間をブリッジします。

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
└── main.go              # conduit-cli エントリポイント

internal/
├── api/
│   ├── handler.go       # Handler 構造体・ヘルスチェック・JSON レスポンス・ロギングミドルウェア
│   ├── auth.go          # ルート登録・Cookie/CSRF/Origin 検証・ログイン/ログアウト/パスワード変更
│   ├── access.go        # 権限検査・セッション一覧/強制終了・アクセス権失効の即時反映・grant 管理
│   ├── admin_users.go   # 管理者によるユーザー・接続先・SSH アカウント管理
│   ├── registered.go    # POST /api/app/sessions（DNS ピン留め・CIDR 検証・SSH 接続確立）・録画配信
│   ├── sharing.go       # 1回限り WS チケット発行・GET /ws・セッション共有
│   ├── policies.go      # 運用設定（保持期間・タイムアウト・録画）と個人表示設定
│   ├── logs.go          # 接続履歴・監査イベント・管理者ヘルスチェック・共有一覧
│   └── maintenance.go   # 定期メンテナンス（権限再検証・録画/ログ/監査/期限切れデータの保持期間処理）
├── config/
│   └── config.go        # 環境変数を読み込んで Config 構造体に変換
├── control/
│   ├── store.go         # SQLite スキーマ・トランザクション監査・汎用オブジェクト/ログ/共有永続化
│   ├── identity.go      # ユーザー認証・ログインセッション管理・初期管理者ブートストラップ
│   └── password.go      # パスワードハッシュ・ランダムトークン生成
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
    └── certificate.go   # POST /v1/{mount}/sign/{role} で証明書署名
```

## 主な API エンドポイント

| メソッド | パス | 説明 |
|---------|------|------|
| `GET` | `/healthz` | Liveness ヘルスチェック |
| `GET` | `/api/auth/csrf` | CSRF トークン取得 |
| `POST` | `/api/auth/login` | ログイン（Cookie セッション発行） |
| `GET` | `/api/auth/me` | ログイン中ユーザー情報取得 |
| `POST` | `/api/auth/logout` | ログアウト（任意で所有 SSH セッションも終了） |
| `POST` | `/api/auth/password` | パスワード変更 |
| `GET` | `/api/app/targets` | 利用者に許可された接続先・アカウント一覧 |
| `POST` | `/api/app/sessions` | 登録済みアカウントへ SSH 接続してセッションを作成 |
| `GET` | `/api/app/sessions` | 自分のアクティブセッション一覧 |
| `DELETE` | `/api/app/sessions/{id}` | セッションを終了 |
| `POST` | `/api/app/sessions/{id}/ws-ticket` | WebSocket 接続用の 1 回限りチケットを発行 |
| `GET` | `/ws?ticket=...` | WebSocket にアップグレードしてターミナルストリームを開始 |
| `GET` / `POST` | `/api/app/sessions/{id}/shares` | セッション共有の一覧・作成 |
| `GET` | `/api/app/logs` | 自分の接続履歴一覧 |
| `GET` | `/api/app/recordings/{id}` | セッション録画（asciinema `.cast`）の取得 |
| `GET` / `PATCH` | `/api/app/preferences` | 個人の表示設定・お気に入り更新 |
| `*` | `/api/admin/*` | 管理者 API（ユーザー・接続先・アカウント・権限・設定・監査・全体履歴） |

## 接続フロー

```
POST /api/app/sessions
  1. Cookie / CSRF / Origin と対象アカウントへの connect 権限を検証
  2. 接続先（および踏み台）のホスト名を解決し、禁止アドレスと SSH_ALLOWED_CIDRS を検証して IP をピン留め
  3. 認証方式に応じて認証情報を準備（Vault の場合はメモリ上で Ed25519 鍵ペアを生成し短命証明書を取得）
  4. ピン留めした IP へ SSH 接続を確立し PTY を起動
  5. 接続中に権限や設定が変更されていないか再確認し、セッションと接続ログを登録

POST /api/app/sessions/{id}/ws-ticket → GET /ws?ticket=<ticket>
  1. 30 秒有効・1 回限りのチケットを検証して消費
  2. WebSocket にアップグレードしセッションへアタッチ
  3. readPump / sshToClientPumpDrained: SSH stdout → 全 WebSocket へブロードキャスト
  4. writePump / StartStdinForwarder: WebSocket → SSH stdin（バイナリ=入力、テキスト=ping/resize 制御）
  5. WS 切断後も再接続猶予期間（デフォルト 15 分）セッションを保持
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
| `GRACE_PERIOD` | | `15m` | 切断後のセッション保持期間（初期値） |
| `SESSION_GC_INTERVAL` | | `1m` | 期限切れセッション GC 間隔 |
| `SESSION_IDLE_TIMEOUT` | | `30m` | 無入力セッションの自動切断時間（`0` で無効） |
| `RECORDING_ENABLED` | | `false` | セッション録画の初期有効状態 |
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
go test -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

## Docker

`docker/backend/Dockerfile` はマルチステージビルドで構成されています：

1. **builder**: Go アルパインイメージで `CGO_ENABLED=0` のスタティックバイナリをビルド
2. **runtime**: Alpine に `ca-certificates` と `tzdata` のみを追加した軽量イメージ
