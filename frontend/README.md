# Conduit フロントエンド

React + TypeScript で実装された Web SSH ターミナル & 管理ポータル UI です。

## 技術スタック

| ライブラリ | バージョン | 用途 |
|-----------|-----------|------|
| React | 18 | UI フレームワーク |
| TypeScript | 5 | 型安全 |
| Vite | 5 | ビルドツール・開発サーバー |
| @xterm/xterm | 6 | ターミナルエミュレータ |
| @xterm/addon-fit | 0.11 | ウィンドウサイズ自動追従 |
| @xterm/addon-webgl | 0.19 | WebGL レンダラー（GPU 描画） |
| @xterm/addon-search | 0.16 | ターミナル内テキスト検索 |
| asciinema-player | 3 | セッション録画再生 |

## ディレクトリ構成

```
src/
├── api/
│   └── fetch.ts              # Cookie・CSRF 対応 REST クライアント・再認証イベント通知
├── portal/                   # ポータル画面（ログイン・ユーザー作業場・管理者画面）
│   ├── Admin.tsx             # 管理者ページルーター
│   ├── admin/                # UsersPage, TargetsPage, GrantsPage, SessionsPage, SharesPage, AuditLogPage, SettingsPage, HealthPage
│   ├── AuthForms.tsx         # ログイン・強制パスワード変更フォーム
│   ├── ConnectDialog.tsx     # pubkey 踏み台用の秘密鍵/パスフレーズ入力ダイアログ
│   ├── DestinationsView.tsx  # 許可済み接続先検索・ワンクリック接続・最近の接続・保持中セッション
│   ├── Logs.tsx              # 接続履歴・asciinema 録画プレイヤー
│   ├── Sharing.tsx           # 共有リンク作成・閲覧先選択ダイアログ
│   ├── UserSessionsView.tsx  # 自分のセッション一覧・再接続・終了
│   ├── Workspace.tsx         # 複数タブ・共有閲覧・接続管理
│   └── common.tsx            # 共通 UI コンポーネント
├── components/
│   ├── Terminal.tsx          # ターミナル本体・WebSocket 連携
│   ├── TerminalPool.tsx      # 複数タブ分のターミナルインスタンス保持
│   ├── TerminalStatusBar.tsx # 接続状態・再接続期限・共有ボタン・タブ閉じる
│   ├── TabBar.tsx            # タブバー（ドラッグ並べ替え対応）
│   └── SearchOverlay.tsx     # ターミナル内検索オーバーレイ
├── hooks/
│   ├── useTerminal.ts        # xterm インスタンス・フォントサイズ・検索
│   ├── useWebSocket.ts       # WebSocket 接続管理・ワンタイムチケット取得
│   ├── useSearchController.ts# 検索履歴・前後移動制御
│   └── useFontSizeShortcuts.ts # Ctrl/Cmd + = / - フォントサイズショートカット
├── themes/                   # ターミナルカラーテーマ定義
├── utils/
│   ├── format.ts             # 再接続期限等のフォーマット
│   └── searchHistory.ts      # 検索履歴保持
├── types/                    # ターミナル型定義
├── portalTypes.ts            # ポータル・管理 API 型定義
├── constants.ts              # アプリ定数（フォントサイズ範囲など）
└── App.tsx                   # ルートコンポーネント・認証状態・ナビゲーション
```

## 開発サーバーの起動

```bash
npm ci
npm run dev   # http://localhost:5173
```

バックエンドが `localhost:8888` で起動している必要があります（`SERVER_PORT=8888`, `PUBLIC_URL=http://localhost:5173`, `CONDUIT_DEV_HTTP=true`）。
Vite の開発サーバーが `/api` と `/ws` を自動的にプロキシします（`vite.config.ts` 参照）。

## テスト・ビルド

```bash
npm test      # vitest run
npm run build # tsc && vite build（dist/ に出力）
```

本番用 Docker イメージは `dist/` を nginx の `/usr/share/nginx/html` に組み込みます。CD はこのイメージを Compose の `nginx` サービスとして起動します。開発サーバーのプロキシ設定は `vite.config.ts`、本番の API・WebSocket 転送設定は [nginx.conf](../nginx/nginx.conf) にあります。

## 主な機能

- **接続先（DestinationsView）**: 許可された接続先を検索し、ワンクリックで接続（`pubkey` 踏み台経由時のみ `ConnectDialog` で秘密鍵・パスフレーズを入力）
- **タブ作業場（Workspace / TabBar / TerminalPool）**: 複数ホストへの同時接続をタブで切り替え、ドラッグ＆ドロップで並べ替え可能。他画面へ移動しても裏で接続を維持し、タブを閉じた場合は再接続猶予期間（既定 5 分）内であれば再接続可能
- **読み取り専用ライブ共有**: 許可された閲覧ユーザーを指定して共有リンク（`/app/shared/{id}`）を発行
- **録画再生（Logs）**: 終了済み Web セッションを `asciinema-player` で再生
- **キーボードショートカット**:

| ショートカット | 機能 |
|---------------|------|
| `Ctrl` / `Cmd` + `=` | フォントサイズを拡大 |
| `Ctrl` / `Cmd` + `-` | フォントサイズを縮小 |
| `Ctrl` + `F` | ターミナル内検索を開く / 閉じる |
| `Enter` | 次の検索結果へ |
| `Shift` + `Enter` | 前の検索結果へ |
| `Escape` | 検索を閉じる |

## コード分割（チャンク）

Vite ビルドは以下のチャンクに分割されます：

| チャンク | 含まれるもの |
|---------|------------|
| `react` | react, react-dom |
| `xterm` | @xterm/xterm, addon-fit, addon-webgl, addon-search |
| `index` | アプリケーションコード |
