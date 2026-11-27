import { useEffect, useRef, useState } from "react";
import { apiFetch } from "../api/fetch";
import type { Destination, Session } from "../portalTypes";
import { Dialog, ErrorMessage, Field, Toggle } from "./common";

interface JumpCredentials {
  private_key: string;
  passphrase: string;
}

function JumpCredentialFields({
  value,
  onChange,
  label,
}: {
  value: JumpCredentials;
  onChange: (value: JumpCredentials) => void;
  label: string;
}) {
  return (
    <fieldset>
      <legend>{label}</legend>
      <Field label="SSH 秘密鍵（PEM / OpenSSH）">
        <textarea
          required
          rows={6}
          value={value.private_key}
          onChange={(e) => onChange({ ...value, private_key: e.target.value })}
        />
      </Field>
      <Field label="鍵ファイルを選択">
        <input
          type="file"
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file && file.size <= 512000)
              void file
                .text()
                .then((private_key) => onChange({ ...value, private_key }))
                .catch(() => {});
            e.target.value = "";
          }}
        />
      </Field>
      <Field label="鍵のパスフレーズ（暗号化されている場合）">
        <input
          type="password"
          autoComplete="off"
          value={value.passphrase}
          onChange={(e) => onChange({ ...value, passphrase: e.target.value })}
        />
      </Field>
    </fieldset>
  );
}

export function ConnectDialog({
  destination,
  onClose,
  onConnected,
}: {
  destination: Destination;
  onClose: () => void;
  onConnected: (session: Session) => void;
}) {
  const emptyJump: JumpCredentials = { private_key: "", passphrase: "" };
  const [jump, setJump] = useState<JumpCredentials>(emptyJump);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const controller = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      controller.current?.abort();
    },
    [],
  );
  const needsJumpKey = destination.jump_account?.auth_type === "pubkey";
  const production = /prod|本番/i.test(destination.target.environment);

  async function connect() {
    setBusy(true);
    setError("");
    const request = new AbortController();
    controller.current = request;
    try {
      const payload: {
        target_account_id: string;
        jump_credentials?: JumpCredentials;
      } = {
        target_account_id: destination.account.id,
      };
      if (needsJumpKey) {
        payload.jump_credentials = jump;
      }
      const s = await apiFetch<Session>("/api/app/sessions", {
        method: "POST",
        body: JSON.stringify(payload),
        signal: request.signal,
      });
      setJump(emptyJump);
      onConnected(s);
    } catch (e) {
      if (!request.signal.aborted) setError((e as Error).message);
    } finally {
      if (!request.signal.aborted) setBusy(false);
    }
  }

  return (
    <Dialog title={`${destination.target.name} に接続`} onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void connect();
        }}
      >
        <p>
          <strong>{destination.target.environment}</strong> ·{" "}
          {destination.account.ssh_username}@{destination.target.host}:
          {destination.target.port}
        </p>
        {destination.account.recording_enabled && (
          <p>サーバーの録画設定が有効な場合、端末の出力を記録します。</p>
        )}
        <p>接続先は Vault の証明書で認証します。</p>
        {needsJumpKey && (
          <>
            <JumpCredentialFields
              value={jump}
              onChange={setJump}
              label={`踏み台 ${destination.jump_target?.name ?? ""} の認証`}
            />
            <p>
              入力した踏み台の SSH 秘密鍵は、この接続だけに使用します。
            </p>
          </>
        )}
        {production && (
          <Toggle
            label="本番環境への接続先を確認しました"
            checked={confirmed}
            onChange={setConfirmed}
          />
        )}
        <ErrorMessage message={error} />
        <button disabled={busy || (production && !confirmed)}>
          {busy ? "接続中…" : "SSH 接続を開始"}
        </button>
      </form>
    </Dialog>
  );
}
