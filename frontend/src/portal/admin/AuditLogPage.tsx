import { useState } from "react";
import type { Audit } from "../../portalTypes";
import { ErrorMessage, date, useData } from "../common";

export function AuditLogPage() {
  const [cursor, setCursor] = useState(0);
  const list = useData<Audit[]>(`/api/admin/audit-events?cursor=${cursor}`, []);
  return (
    <section>
      <h1>監査ログ</h1>
      <p>
        ユーザー、接続先、権限、共有、管理者による終了・録画閲覧の履歴です。
      </p>
      <ErrorMessage message={list.error} />
      <div className="portal-table-wrap">
        <table>
          <thead>
            <tr>
              <th>日時</th>
              <th>操作者</th>
              <th>操作</th>
              <th>対象</th>
              <th>理由</th>
            </tr>
          </thead>
          <tbody>
            {list.data.map((a) => (
              <tr key={a.id}>
                <td>{date(a.created_at)}</td>
                <td>{a.actor_user_id}</td>
                <td>{a.action}</td>
                <td>{a.resource_id}</td>
                <td>{a.reason}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {cursor > 0 && <button onClick={() => setCursor(0)}>最新に戻る</button>}
      {list.data.length === 50 && (
        <button onClick={() => setCursor(list.data[49].id)}>次の 50 件</button>
      )}
    </section>
  );
}
