import { useEffect, useState } from "react";
import { mutate } from "../../api/fetch";
import type { Grant, Target, User } from "../../portalTypes";
import {
  ErrorMessage,
  Feedback,
  Field,
  Toggle,
  useAction,
  useData,
} from "../common";
import { useAccounts } from "./TargetsPage";

export function GrantsPage() {
  const users = useData<User[]>("/api/admin/users", []);
  const targets = useData<Target[]>("/api/admin/targets", []);
  const grants = useData<Grant[]>("/api/admin/access-grants", []);
  const all = useAccounts(targets.data);
  const [uid, setUid] = useState("");
  const [aid, setAid] = useState("");
  const [connect, setConnect] = useState(false);
  const [view, setView] = useState(false);
  const action = useAction();
  useEffect(() => {
    const g = grants.data.find(
      (g) => g.user_id === uid && g.target_account_id === aid,
    );
    setConnect(g?.can_connect ?? false);
    setView(g?.can_view_shared ?? false);
  }, [uid, aid, grants.data]);
  return (
    <section>
      <h1>接続・閲覧権限</h1>
      <p>
        管理者にも接続権限を明示的に付与します。登録された踏み台経路の通過は、接続先への権限で許可します。踏み台への直接ログインは別に許可してください。
      </p>
      <ErrorMessage
        message={users.error || targets.error || grants.error || all.error}
      />
      <form
        className="portal-card"
        onSubmit={(e) => {
          e.preventDefault();
          void action.run(async () => {
            await mutate(
              `/api/admin/users/${uid}/access-grants/${aid}`,
              { can_connect: connect, can_view_shared: view },
              "PUT",
            );
            grants.refresh();
          });
        }}
      >
        <Field label="Conduit ユーザー">
          <select required value={uid} onChange={(e) => setUid(e.target.value)}>
            <option value="">選択してください</option>
            {users.data.map((u) => (
              <option key={u.id} value={u.id}>
                {u.display_name} ({u.login})
              </option>
            ))}
          </select>
        </Field>
        <Field label="SSH アカウント">
          <select required value={aid} onChange={(e) => setAid(e.target.value)}>
            <option value="">選択してください</option>
            {all.accounts
              .filter((a) => a.auth_type === "vault")
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.ssh_username}@
                  {targets.data.find((t) => t.id === a.target_id)?.name}
                </option>
              ))}
          </select>
        </Field>
        <Toggle
          label="SSH 接続を許可"
          checked={connect}
          onChange={setConnect}
        />
        <Toggle
          label="指定された共有の閲覧を許可"
          checked={view}
          onChange={setView}
        />
        <p>
          接続権限を取り消すと、対象の SSH
          接続も終了します。閲覧権限を取り消すと、共有の閲覧を停止します。
        </p>
        <Feedback action={action} />
        <button disabled={action.busy || !uid || !aid}>権限を保存</button>
      </form>
      <div className="portal-table-wrap">
        <table>
          <thead>
            <tr>
              <th>ユーザー</th>
              <th>SSH 接続</th>
              <th>接続</th>
              <th>閲覧</th>
            </tr>
          </thead>
          <tbody>
            {grants.data.map((g) => (
              <tr key={`${g.user_id}:${g.target_account_id}`}>
                <td>
                  {users.data.find((u) => u.id === g.user_id)?.display_name}
                </td>
                <td>
                  {
                    all.accounts.find((a) => a.id === g.target_account_id)
                      ?.ssh_username
                  }
                  @
                  {
                    targets.data.find(
                      (t) =>
                        t.id ===
                        all.accounts.find((a) => a.id === g.target_account_id)
                          ?.target_id,
                    )?.name
                  }
                </td>
                <td>{g.can_connect ? "許可" : "不可"}</td>
                <td>{g.can_view_shared ? "許可" : "不可"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
