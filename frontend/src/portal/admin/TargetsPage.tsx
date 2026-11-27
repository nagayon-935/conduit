import { useEffect, useState } from "react";
import { apiFetch, mutate } from "../../api/fetch";
import type { Account, Target } from "../../portalTypes";
import {
  Dialog,
  ErrorMessage,
  Feedback,
  Field,
  Toggle,
  useAction,
  useData,
} from "../common";

const emptyTarget: Target = {
  id: "",
  name: "",
  host: "",
  port: 22,
  environment: "development",
  enabled: true,
};
const emptyAccount: Account = {
  id: "",
  target_id: "",
  ssh_username: "",
  auth_type: "vault",
  enabled: true,
  sharing_enabled: false,
  recording_enabled: true,
};

export function useAccounts(targets: Target[]) {
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    void Promise.all(
      targets.map((t) =>
        apiFetch<Account[]>(`/api/admin/targets/${t.id}/accounts`, {
          signal: controller.signal,
        }),
      ),
    )
      .then((groups) => {
        setAccounts(groups.flat());
        setError("");
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError((e as Error).message);
      });
    return () => controller.abort();
  }, [targets]);
  return { accounts, error };
}

export function TargetsPage() {
  const list = useData<Target[]>("/api/admin/targets", []);
  const all = useAccounts(list.data);
  const [editing, setEditing] = useState<Target | null>(null);
  const [account, setAccount] = useState<Account | null>(null);
  return (
    <section>
      <h1>接続先管理</h1>
      <p>
        接続先、SSH
        アカウント、踏み台を登録します。変更すると、その設定を使用中の接続は終了します。
      </p>
      <ErrorMessage message={list.error || all.error} />
      <button onClick={() => setEditing(emptyTarget)}>接続先を追加</button>
      {!list.loading && list.data.length === 0 && (
        <div className="portal-empty">
          <h2>最初の接続先を登録しましょう</h2>
          <p>
            接続先を登録した後、SSH
            アカウントを追加し、ユーザーに接続権限を付与します。
          </p>
        </div>
      )}
      {list.data.map((t) => (
        <article className="portal-card" key={t.id}>
          <div className="portal-row">
            <h2>
              {t.name}{" "}
              <small>
                {t.environment} · {t.enabled ? "有効" : "無効"}
              </small>
            </h2>
            <button onClick={() => setEditing(t)}>接続先を編集</button>
          </div>
          <p>
            {t.host}:{t.port}
            {t.jump_account_id &&
              ` · 踏み台: ${all.accounts.find((a) => a.id === t.jump_account_id)?.ssh_username ?? t.jump_account_id}`}
          </p>
          <div className="portal-table-wrap">
            <table>
              <thead>
                <tr>
                  <th>SSH ユーザー</th>
                  <th>認証方式</th>
                  <th>共有</th>
                  <th>録画</th>
                  <th>状態</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {all.accounts
                  .filter((a) => a.target_id === t.id)
                  .map((a) => (
                    <tr key={a.id}>
                      <td>{a.ssh_username}</td>
                      <td>{a.auth_type}</td>
                      <td>{a.sharing_enabled ? "許可" : "不可"}</td>
                      <td>{a.recording_enabled ? "有効" : "無効"}</td>
                      <td>{a.enabled ? "有効" : "無効"}</td>
                      <td>
                        <button onClick={() => setAccount(a)}>編集</button>
                      </td>
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
          <button
            onClick={() => setAccount({ ...emptyAccount, target_id: t.id })}
          >
            SSH アカウントを追加
          </button>
        </article>
      ))}
      {editing && (
        <TargetEditor
          key={editing.id}
          value={editing}
          accounts={all.accounts}
          targets={list.data}
          onClose={() => setEditing(null)}
          onSaved={() => {
            list.refresh();
            setEditing(null);
          }}
        />
      )}
      {account && (
        <AccountEditor
          key={account.id}
          value={account}
          onClose={() => setAccount(null)}
          onSaved={() => {
            list.refresh();
            setAccount(null);
          }}
        />
      )}
    </section>
  );
}

function TargetEditor({
  value,
  accounts,
  targets,
  onClose,
  onSaved,
}: {
  value: Target;
  accounts: Account[];
  targets: Target[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [t, setTarget] = useState(value);
  const action = useAction();
  return (
    <Dialog title={t.id ? "接続先を編集" : "接続先を追加"} onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void action.run(async () => {
            await mutate(
              t.id ? `/api/admin/targets/${t.id}` : "/api/admin/targets",
              t,
              t.id ? "PATCH" : "POST",
            );
            onSaved();
          });
        }}
      >
        <Field label="接続先名">
          <input
            required
            value={t.name}
            onChange={(e) => setTarget({ ...t, name: e.target.value })}
          />
        </Field>
        <Field label="ホスト名または IP">
          <input
            required
            value={t.host}
            onChange={(e) => setTarget({ ...t, host: e.target.value })}
          />
        </Field>
        <Field label="SSH ポート">
          <input
            type="number"
            min={1}
            max={65535}
            required
            value={t.port}
            onChange={(e) => setTarget({ ...t, port: Number(e.target.value) })}
          />
        </Field>
        <Field label="環境">
          <input
            value={t.environment}
            onChange={(e) => setTarget({ ...t, environment: e.target.value })}
            placeholder="production / staging / development"
          />
        </Field>
        <Field label="踏み台アカウント">
          <select
            value={t.jump_account_id ?? ""}
            onChange={(e) =>
              setTarget({ ...t, jump_account_id: e.target.value })
            }
          >
            <option value="">踏み台なし</option>
            {accounts
              .filter(
                (a) =>
                  a.target_id !== t.id &&
                  !targets.find((target) => target.id === a.target_id)
                    ?.jump_account_id,
              )
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.ssh_username}@
                  {targets.find((target) => target.id === a.target_id)?.name}
                </option>
              ))}
          </select>
        </Field>
        <Toggle
          label="有効"
          checked={t.enabled}
          onChange={(enabled) => setTarget({ ...t, enabled })}
        />
        <Feedback action={action} />
        <button disabled={action.busy}>保存</button>
      </form>
    </Dialog>
  );
}

function AccountEditor({
  value,
  onClose,
  onSaved,
}: {
  value: Account;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [a, setAccount] = useState(value);
  const action = useAction();
  const isPubkey = a.auth_type === "pubkey";
  return (
    <Dialog title="SSH アカウントを設定" onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void action.run(async () => {
            const payload: Account = isPubkey
              ? { ...a, sharing_enabled: false, recording_enabled: false }
              : a;
            await mutate(
              `/api/admin/targets/${a.target_id}/accounts${a.id ? `/${a.id}` : ""}`,
              payload,
              a.id ? "PATCH" : "POST",
            );
            onSaved();
          });
        }}
      >
        <Field label="SSH ユーザー名">
          <input
            required
            value={a.ssh_username}
            onChange={(e) => setAccount({ ...a, ssh_username: e.target.value })}
          />
        </Field>
        <Field label="SSH 認証方式">
          <select
            value={a.auth_type}
            onChange={(e) => {
              const auth_type = e.target.value as Account["auth_type"];
              setAccount({
                ...a,
                auth_type,
                ...(auth_type === "pubkey"
                  ? { sharing_enabled: false, recording_enabled: false }
                  : {}),
              });
            }}
          >
            <option value="vault">Vault 証明書</option>
            <option value="pubkey">SSH 公開鍵（踏み台専用）</option>
          </select>
        </Field>
        {isPubkey ? (
          <p>
            公開鍵アカウントは他ターゲットの踏み台としてのみ使用できます（直接接続・権限付与はできません）。
          </p>
        ) : (
          <p>接続先は Vault 証明書で認証します。</p>
        )}
        <Toggle
          label="有効"
          checked={a.enabled}
          onChange={(enabled) => setAccount({ ...a, enabled })}
        />
        <Toggle
          label="読み取り専用共有を許可"
          checked={isPubkey ? false : a.sharing_enabled}
          disabled={isPubkey}
          onChange={(sharing_enabled) => setAccount({ ...a, sharing_enabled })}
        />
        <Toggle
          label="端末を録画（サーバーの録画設定が有効な場合）"
          checked={isPubkey ? false : a.recording_enabled}
          disabled={isPubkey}
          onChange={(recording_enabled) =>
            setAccount({ ...a, recording_enabled })
          }
        />
        <Feedback action={action} />
        <button disabled={action.busy}>保存</button>
      </form>
    </Dialog>
  );
}
