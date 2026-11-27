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

interface UserPasswordResponse extends User {
  temporary_password?: string;
}

interface IssuedPassword {
  login: string;
  password: string;
}

export function UsersPage() {
  const list = useData<User[]>("/api/admin/users", []);
  const [editing, setEditing] = useState<User | null>(null);
  const [issued, setIssued] = useState<IssuedPassword | null>(null);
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
          onSaved={(issuedPassword) => {
            list.refresh();
            setEditing(null);
            if (issuedPassword) setIssued(issuedPassword);
          }}
        />
      )}
      {issued && (
        <IssuedPasswordDialog
          issued={issued}
          onClose={() => setIssued(null)}
        />
      )}
    </section>
  );
}

function IssuedPasswordDialog({
  issued,
  onClose,
}: {
  issued: IssuedPassword;
  onClose: () => void;
}) {
  const [copied, setCopied] = useState(false);
  return (
    <Dialog title="一時パスワードを発行しました" onClose={onClose}>
      <p>
        ユーザー <strong>{issued.login}</strong> の一時パスワードです。
        このダイアログを閉じると再表示できません。初回ログイン時にパスワード変更が必要です。
      </p>
      <Field label="一時パスワード">
        <input type="text" readOnly value={issued.password} />
      </Field>
      <div style={{ display: "flex", gap: "8px", marginTop: "12px" }}>
        <button
          type="button"
          onClick={() => {
            void navigator.clipboard
              ?.writeText(issued.password)
              .then(() => setCopied(true));
          }}
        >
          {copied ? "コピーしました" : "コピー"}
        </button>
        <button type="button" onClick={onClose}>
          閉じる
        </button>
      </div>
    </Dialog>
  );
}

function UserEditor({
  value,
  onClose,
  onSaved,
}: {
  value: User;
  onClose: () => void;
  onSaved: (issued?: IssuedPassword) => void;
}) {
  const [u, setUser] = useState(value);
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
            if (u.id) {
              await mutate(`/api/admin/users/${u.id}`, payload, "PATCH");
              onSaved();
            } else {
              const res = await mutate<UserPasswordResponse>(
                "/api/admin/users",
                {
                  login: u.login,
                  display_name: u.display_name,
                  role: u.role,
                },
              );
              onSaved(
                res.temporary_password
                  ? { login: res.login, password: res.temporary_password }
                  : undefined,
              );
            }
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
        {u.id ? (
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
        ) : (
          <p>
            一時パスワードは自動で生成されます。作成後に表示されるパスワードを本人へ伝えてください。
          </p>
        )}
        <Feedback action={action} />
        <button disabled={action.busy}>{u.id ? "保存" : "作成してパスワード発行"}</button>
      </form>
      {u.id && (
        <form
          className="portal-danger"
          onSubmit={(e) => {
            e.preventDefault();
            void action.run(async () => {
              const res = await mutate<UserPasswordResponse>(
                `/api/admin/users/${u.id}/reset-password`,
                {},
              );
              onSaved(
                res.temporary_password
                  ? { login: res.login, password: res.temporary_password }
                  : undefined,
              );
            });
          }}
        >
          <h3>パスワードをリセット</h3>
          <p>
            新しい一時パスワードを自動生成し、すべてのログインと SSH
            接続を終了します。次のログイン時に変更が必要です。
          </p>
          <button disabled={action.busy}>一時パスワードを再発行</button>
        </form>
      )}
    </Dialog>
  );
}
