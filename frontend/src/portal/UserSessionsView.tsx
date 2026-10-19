import type { Session } from "../portalTypes";
import { ErrorMessage } from "./common";

export function UserSessionsView({
  sessions,
  error,
  onRefresh,
  onOpenSession,
  onEndSession,
}: {
  sessions: Session[];
  error: string;
  onRefresh: () => void;
  onOpenSession: (session: Session) => void;
  onEndSession: (session: Session) => void;
}) {
  return (
    <section>
      <h1>自分のセッション</h1>
      <p>
        タブを閉じても SSH は猶予期間中保持されます。「終了」は SSH
        プロセスを終了します。
      </p>
      <ErrorMessage message={error} />
      <button onClick={onRefresh}>更新</button>
      {sessions.map((s) => (
        <article className="portal-card" key={s.id}>
          <h2>
            {s.user}@{s.host}:{s.port}
          </h2>
          <p>
            {s.state} · 閲覧者 {s.viewer_count} 名
            {s.recording_enabled && " · 録画中"}
          </p>
          {s.state !== "connected" && (
            <p>再接続期限: {new Date(s.expires_at).toLocaleString()}</p>
          )}
          <button onClick={() => onOpenSession(s)}>端末を開く</button>
          <button onClick={() => onEndSession(s)}>終了</button>
        </article>
      ))}
    </section>
  );
}
