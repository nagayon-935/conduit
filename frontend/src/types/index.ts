export type AuthType = "vault" | "password" | "pubkey";

/** Terminal pane layout: single / side-by-side / top-bottom / 2×2 grid */
export type LayoutType = "1" | "2v" | "2h" | "4";

export interface ApiError {
  error: string;
  code: string;
}

export interface SessionTab {
  id: string;
  sessionToken: string;
  host: string;
  port: number;
  user: string;
  expiresAt: string;
  name?: string;
  tag?: string;
  color?: string;
  ended?: boolean;
  /** Set when this tab is a read-only viewer connected via a share token. */
  shareToken?: string;
  shareCreator?: string;
  shareExpiresAt?: number;
  viewerCount?: number;
  environment?: string;
  recording?: boolean;
}

export interface User {
  id: string;
  login: string;
  display_name: string;
  role: "admin" | "user";
  enabled: boolean;
  must_change_password: boolean;
}

export interface Identity {
  user: User;
  csrf_token: string;
  expires_at: number;
  idle_expires_at?: number;
  reconnect_grace_minutes?: number;
}

export interface Target {
  id: string;
  name: string;
  host: string;
  port: number;
  environment: string;
  enabled: boolean;
  jump_account_id?: string;
}

export interface Account {
  id: string;
  target_id: string;
  ssh_username: string;
  auth_type: AuthType;
  enabled: boolean;
  sharing_enabled: boolean;
  recording_enabled: boolean;
}

export interface Destination {
  target: Target;
  account: Account;
  jump_account?: Account;
  jump_target?: Target;
}

export interface Session {
  id: string;
  owner_user_id: string;
  target_account_id: string;
  host: string;
  port: number;
  user: string;
  state: string;
  created_at: string;
  expires_at: string;
  viewer_count: number;
  ws_count: number;
  recording_enabled: boolean;
}

export interface Grant {
  user_id: string;
  target_account_id: string;
  can_connect: boolean;
  can_view_shared: boolean;
}

export interface Share {
  id: string;
  session_id: string;
  recipient_user_ids: string[];
  expires_at: number;
}

export interface Preferences {
  theme: string;
  font_size: number;
  favorites: string[];
}

export interface Log {
  id: string;
  owner_user_id?: string;
  host: string;
  port: number;
  user: string;
  connected_at: number;
  disconnected_at?: number;
  error?: string;
  termination_reason?: string;
  has_recording: boolean;
}

export interface SharedSession {
  session: Session;
  share: Share;
  creator_name: string;
}

export interface Audit {
  id: number;
  actor_user_id: string;
  action: string;
  resource_id: string;
  reason: string;
  created_at: number;
}

export interface Policy {
  revision: number;
  reconnect_grace_minutes: number;
  ssh_idle_minutes: number;
  login_absolute_hours: number;
  login_idle_minutes: number;
  share_ttl_minutes: number;
  recording_enabled: boolean;
  recording_retention_days: number;
  log_retention_days: number;
  audit_retention_days: number;
  recording_max_bytes: number;
}

export interface HealthStatus {
  status: string;
  active_sessions: number;
  storage: string;
  recording_enabled: boolean;
}
