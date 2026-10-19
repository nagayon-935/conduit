import { useState } from "react";
import { mutate } from "../../api/fetch";
import type { Session } from "../../portalTypes";
import {
  Dialog,
  ErrorMessage,
  Feedback,
  Field,
  useAction,
  useData,
} from "../common";

export function SessionsPage() {
  const list = useData<Session[]>("/api/admin/sessions", []);
  const [ending, setEnding] = useState<Session | null>(null);
  const [reason, setReason] = useState("");
  const action = useAction();
  return (
    <section>
      <h1>全ユーザーのセッション</h1>
      <p>管理者は接続の状態を確認し、理由を記録して終了できます。</p>
      <ErrorMessage message={list.error} />
      <button onClick={list.refresh}>更新</button>
      <div className="portal-table-wrap">
        <table>
          <thead>
            <tr>
              <th>所有者</th>
              <th>SSH 接続</th>
              <th>状態</th>
              <th>閲覧者</th>
              <th>作成</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data.map((s) => (
              <tr key={s.id}>
                <td>{s.owner_user_id}</td>
                <td>
                  {s.user}@{s.host}:{s.port}
                </td>
                <td>{s.state}</td>
                <td>{s.viewer_count}</td>
                <td>{new Date(s.created_at).toLocaleString()}</td>
                <td>
                  <button
                    onClick={() => {
                      setEnding(s);
                      setReason("");
                    }}
                  >
                    終了
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {ending && (
        <Dialog title="セッションを終了" onClose={() => setEnding(null)}>
          <p>
            {ending.user}@{ending.host} の SSH プロセスを終了します。
          </p>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void action.run(async () => {
                await mutate(
                  `/api/admin/sessions/${ending.id}`,
                  { reason },
                  "DELETE",
                );
                list.refresh();
                setEnding(null);
              });
            }}
          >
            <Field label="終了理由（監査ログに記録）">
              <textarea
                required
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </Field>
            <Feedback action={action} />
            <button disabled={action.busy}>セッションを終了</button>
          </form>
        </Dialog>
      )}
    </section>
  );
}
