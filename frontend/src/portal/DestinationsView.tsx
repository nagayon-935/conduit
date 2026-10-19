import { useState } from "react";
import type { Destination, Log, Session } from "../portalTypes";
import { ErrorMessage, Field, date } from "./common";

export function DestinationsView({
  destinations,
  loading,
  error,
  favorites,
  recentLogs,
  sessions,
  onToggleFavorite,
  onConnect,
  onOpenSession,
}: {
  destinations: Destination[];
  loading: boolean;
  error: string;
  favorites: string[];
  recentLogs: Log[];
  sessions: Session[];
  onToggleFavorite: (accountId: string) => void;
  onConnect: (destination: Destination) => void;
  onOpenSession: (session: Session) => void;
}) {
  const [query, setQuery] = useState("");
  const filtered = destinations
    .filter((d) =>
      `${d.target.name} ${d.target.host} ${d.target.environment} ${d.account.ssh_username}`
        .toLowerCase()
        .includes(query.toLowerCase()),
    )
    .sort(
      (a, b) =>
        Number(favorites.includes(b.account.id)) -
        Number(favorites.includes(a.account.id)),
    );

  return (
    <section>
      <h1>接続先</h1>
      <p>
        許可された SSH
        アカウントから接続します。接続先が表示されない場合は管理者に権限を依頼してください。
      </p>
      <ErrorMessage message={error} />
      <Field label="接続先を検索">
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="接続先名・環境・ホスト・SSH ユーザー名"
        />
      </Field>
      {loading ? (
        <p>読み込み中…</p>
      ) : filtered.length === 0 ? (
        <div className="portal-empty">
          {query
            ? "検索条件に一致する接続先がありません。"
            : "接続できる接続先がまだありません。管理者に接続権限を依頼してください。"}
        </div>
      ) : (
        <div className="portal-grid">
          {filtered.map((d) => (
            <article className="portal-card" key={d.account.id}>
              <div className="portal-row">
                <span
                  className={`portal-badge ${/prod|本番/i.test(d.target.environment) ? "production" : ""}`}
                >
                  {d.target.environment || "環境未設定"}
                </span>
                <button
                  aria-label={`${d.target.name} をお気に入り${favorites.includes(d.account.id) ? "から外す" : "に追加"}`}
                  onClick={() => onToggleFavorite(d.account.id)}
                >
                  {favorites.includes(d.account.id) ? "★" : "☆"}
                </button>
              </div>
              <h2>{d.target.name}</h2>
              <p>
                {d.account.ssh_username}@{d.target.host}:{d.target.port}
              </p>
              <p>
                {d.account.auth_type}
                {d.jump_target && ` · ${d.jump_target.name} 経由`}
              </p>
              <button onClick={() => onConnect(d)}>接続</button>
            </article>
          ))}
        </div>
      )}
      <h2>最近の接続</h2>
      {recentLogs.slice(0, 5).map((log) => (
        <div className="portal-row" key={log.id}>
          <span>
            {log.user}@{log.host} · {date(log.connected_at)}
            {log.error && ` · ${log.error}`}
          </span>
        </div>
      ))}
      <h2>保持中のセッション</h2>
      {sessions.length === 0 ? (
        <p>保持中のセッションはありません。</p>
      ) : (
        sessions.map((s) => (
          <div className="portal-row" key={s.id}>
            <span>
              {s.user}@{s.host} ·{" "}
              {s.state === "connected"
                ? "接続中"
                : `再接続期限 ${new Date(s.expires_at).toLocaleString()}`}
            </span>
            <button onClick={() => onOpenSession(s)}>開く</button>
          </div>
        ))
      )}
    </section>
  );
}
