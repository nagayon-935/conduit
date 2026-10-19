import type { HealthStatus } from "../../portalTypes";
import { ErrorMessage, useData } from "../common";

export function HealthPage() {
  const list = useData<HealthStatus>("/api/admin/health", {
    status: "",
    active_sessions: 0,
    storage: "",
    recording_enabled: false,
  });
  return (
    <section>
      <h1>稼働状態</h1>
      <ErrorMessage message={list.error} />
      <button onClick={list.refresh}>更新</button>
      <dl className="portal-card">
        <dt>サーバー</dt>
        <dd>{list.data.status}</dd>
        <dt>SSH セッション</dt>
        <dd>{list.data.active_sessions}</dd>
        <dt>保存先</dt>
        <dd>{list.data.storage}</dd>
        <dt>録画</dt>
        <dd>{list.data.recording_enabled ? "有効" : "無効"}</dd>
      </dl>
    </section>
  );
}
