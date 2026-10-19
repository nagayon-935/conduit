import { Logs } from "./Logs";
import { AuditLogPage } from "./admin/AuditLogPage";
import { GrantsPage } from "./admin/GrantsPage";
import { HealthPage } from "./admin/HealthPage";
import { SessionsPage } from "./admin/SessionsPage";
import { SettingsPage } from "./admin/SettingsPage";
import { SharesPage } from "./admin/SharesPage";
import { TargetsPage } from "./admin/TargetsPage";
import { UsersPage } from "./admin/UsersPage";

export const adminPages: Record<string, string> = {
  users: "ユーザー",
  targets: "接続先",
  grants: "接続・閲覧権限",
  sessions: "セッション",
  shares: "共有",
  logs: "接続履歴",
  audit: "監査ログ",
  settings: "運用設定",
  health: "稼働状態",
};

export function Admin({ page }: { page: string }) {
  switch (page) {
    case "targets":
      return <TargetsPage />;
    case "grants":
      return <GrantsPage />;
    case "sessions":
      return <SessionsPage />;
    case "shares":
      return <SharesPage />;
    case "logs":
      return <Logs admin />;
    case "audit":
      return <AuditLogPage />;
    case "settings":
      return <SettingsPage />;
    case "health":
      return <HealthPage />;
    default:
      return <UsersPage />;
  }
}
