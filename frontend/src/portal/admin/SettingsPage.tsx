import { type FormEvent } from "react";
import { mutate } from "../../api/fetch";
import type { Policy } from "../../portalTypes";
import {
  ErrorMessage,
  Feedback,
  Field,
  Toggle,
  useAction,
  useData,
} from "../common";

const policyLabels = {
  reconnect_grace_minutes: "再接続の猶予（分）",
  ssh_idle_minutes: "SSH の入力がない場合の終了期限（分、0 は無効）",
  login_absolute_hours: "ログインの絶対期限（時間）",
  login_idle_minutes: "ログインの無操作期限（分）",
  share_ttl_minutes: "共有の有効期間（分）",
  recording_retention_days: "録画の保存期間（日）",
  log_retention_days: "接続履歴の保存期間（日）",
  audit_retention_days: "監査ログの保存期間（日）",
  recording_max_bytes: "終了済み録画の容量上限（bytes）",
};

export function SettingsPage() {
  const list = useData<Policy>("/api/admin/settings", {
    revision: 1,
    reconnect_grace_minutes: 15,
    ssh_idle_minutes: 30,
    login_absolute_hours: 8,
    login_idle_minutes: 60,
    recording_enabled: false,
    share_ttl_minutes: 60,
    recording_retention_days: 30,
    log_retention_days: 90,
    audit_retention_days: 180,
    recording_max_bytes: 10737418240,
  });
  const action = useAction();
  function submit(e: FormEvent) {
    e.preventDefault();
    void action.run(async () => {
      await mutate("/api/admin/settings", list.data, "PATCH");
      list.refresh();
    });
  }
  return (
    <section>
      <h1>運用設定</h1>
      <p>
        期限、録画、保存期間を設定します。録画中のファイルは削除しません。接続先ネットワーク、Vault、TLS、known_hosts
        はサーバー設定で管理します。
      </p>
      <ErrorMessage message={list.error} />
      <form className="portal-card" onSubmit={submit}>
        {(Object.keys(policyLabels) as (keyof typeof policyLabels)[]).map(
          (key) => (
            <Field key={key} label={policyLabels[key]}>
              <input
                type="number"
                required
                min={1}
                value={list.data[key]}
                onChange={(e) =>
                  list.setData({ ...list.data, [key]: Number(e.target.value) })
                }
              />
            </Field>
          ),
        )}
        <Toggle
          label="端末出力の録画を有効にする"
          checked={list.data.recording_enabled}
          onChange={(recording_enabled) =>
            list.setData({ ...list.data, recording_enabled })
          }
        />
        <p>
          録画の有効・無効を切り替えると、現在の SSH
          セッションを終了します。期限の変更は既存のログイン・SSH
          にも反映します。
        </p>
        <Feedback action={action} />
        <button disabled={action.busy || list.loading}>設定を保存</button>
      </form>
    </section>
  );
}
