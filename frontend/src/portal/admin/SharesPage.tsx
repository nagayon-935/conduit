import { useState } from "react";
import { mutate } from "../../api/fetch";
import type { Share } from "../../portalTypes";
import {
  Dialog,
  ErrorMessage,
  Feedback,
  Field,
  date,
  useAction,
  useData,
} from "../common";

export function SharesPage() {
  const list = useData<Share[]>("/api/admin/shares", []);
  const [editing, setEditing] = useState<Share | null>(null);
  const [reason, setReason] = useState("");
  const action = useAction();
  return (
    <section>
      <h1>共有の管理</h1>
      <ErrorMessage message={list.error} />
      <button onClick={list.refresh}>更新</button>
      {list.data.map((s) => (
        <article key={s.id} className="portal-card">
          <p>
            セッション {s.session_id} · {s.recipient_user_ids.length} 名 ·{" "}
            {date(s.expires_at)} まで
          </p>
          <button
            onClick={() => {
              setEditing(s);
              setReason("");
            }}
          >
            共有を停止
          </button>
        </article>
      ))}
      {editing && (
        <Dialog title="共有を停止" onClose={() => setEditing(null)}>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void action.run(async () => {
                await mutate(
                  `/api/admin/shares/${editing.id}`,
                  { reason },
                  "DELETE",
                );
                setEditing(null);
                list.refresh();
              });
            }}
          >
            <Field label="停止理由">
              <textarea
                required
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </Field>
            <Feedback action={action} />
            <button disabled={action.busy}>共有を停止</button>
          </form>
        </Dialog>
      )}
    </section>
  );
}
