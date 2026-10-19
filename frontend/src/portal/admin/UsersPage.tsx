import { useState } from "react";
import { mutate } from "../../api/fetch";
import type { User } from "../../portalTypes";
import {
  Dialog,
  ErrorMessage,
  Feedback,
  Field,
  Toggle,
  useAction,
  useData,
} from "../common";

export function UsersPage() {
  const list = useData<User[]>("/api/admin/users", []);
  const [editing, setEditing] = useState<User | null>(null);
  return (
    <section>
      <h1>ユーザー管理</h1>
      <p>
        Conduit のログインユーザーを管理します。SSH
        のユーザー名は接続先ごとに設定します。
      </p>
      <ErrorMessage message={list.error} />
      <button
        onClick={() =>
          setEditing({
            id: "",
            login: "",
            display_name: "",
            role: "user",
            enabled: true,
            must_change_password: true,
          })
        }
      >
        ユーザーを追加
      </button>
      {list.loading && <p>読み込み中…</p>}
      <div className="portal-table-wrap">
        <table>
          <thead>
            <tr>
              <th>表示名</th>
              <th>ログイン名</th>
              <th>役割</th>
              <th>状態</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data.map((u) => (
              <tr key={u.id}>
                <td>{u.display_name}</td>
                <td>{u.login}</td>
                <td>{u.role === "admin" ? "管理者" : "ユーザー"}</td>
                <td>
                  {!u.enabled
                    ? "無効"
                    : u.must_change_password
                      ? "パスワード変更待ち"
                      : "有効"}
                </td>
                <td>
                  <button onClick={() => setEditing(u)}>編集</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editing && (
        <UserEditor
          key={editing.id}
          value={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            list.refresh();
            setEditing(null);
          }}
        />
      )}
    </section>
  );
}

function UserEditor({
  value,
  onClose,
  onSaved,
}: {
  value: User;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [u, setUser] = useState(value);
  const [password, setPassword] = useState("");
  const action = useAction();
  const payload = {
    display_name: u.display_name,
    role: u.role,
    enabled: u.enabled,
  };
  return (
    <Dialog
      title={u.id ? "ユーザーを編集" : "ユーザーを追加"}
      onClose={onClose}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void action.run(async () => {
            if (u.id)
              await mutate(`/api/admin/users/${u.id}`, payload, "PATCH");
            else
              await mutate("/api/admin/users", {
                login: u.login,
                display_name: u.display_name,
                role: u.role,
                password,
              });
            onSaved();
          });
        }}
      >
        <Field label="ログイン名">
          <input
            value={u.login}
            disabled={!!u.id}
            required
            onChange={(e) => setUser({ ...u, login: e.target.value })}
          />
        </Field>
        <Field label="表示名">
          <input
            value={u.display_name}
            required
            onChange={(e) => setUser({ ...u, display_name: e.target.value })}
          />
        </Field>
        <Field label="役割">
          <select
            value={u.role}
            onChange={(e) =>
              setUser({ ...u, role: e.target.value as User["role"] })
            }
          >
            <option value="user">ユーザー</option>
            <option value="admin">管理者</option>
          </select>
        </Field>
        {u.id && (
          <>
            <Toggle
              label="有効"
              checked={u.enabled}
              onChange={(enabled) => setUser({ ...u, enabled })}
            />
            <p>
              無効化すると、このユーザーの SSH
              接続と共有も終了します。役割を変更すると、ログインし直す必要があります。
            </p>
          </>
        )}
        {!u.id && (
          <Field label="初回パスワード（12 文字以上）">
            <input
              type="password"
              minLength={12}
              required
              autoComplete="new-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
        )}
        <Feedback action={action} />
        <button disabled={action.busy}>保存</button>
      </form>
      {u.id && (
        <form
          className="portal-danger"
          onSubmit={(e) => {
            e.preventDefault();
            void action.run(async () => {
              await mutate(`/api/admin/users/${u.id}/reset-password`, {
                password,
              });
              setPassword("");
              onSaved();
            });
          }}
        >
          <h3>パスワードをリセット</h3>
          <p>
            すべてのログインと SSH
            接続を終了します。次のログイン時に変更が必要です。
          </p>
          <Field label="仮パスワード">
            <input
              type="password"
              minLength={12}
              required
              autoComplete="new-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          <button disabled={action.busy}>リセット</button>
        </form>
      )}
    </Dialog>
  );
}
