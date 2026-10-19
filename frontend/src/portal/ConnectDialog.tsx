import { useEffect, useRef, useState } from "react";
import { apiFetch } from "../api/fetch";
import type { Destination, Session } from "../portalTypes";
import { Dialog, ErrorMessage, Field, Toggle } from "./common";

export function CredentialFields({
  auth,
  value,
  onChange,
  label,
}: {
  auth: string;
  value: { password: string; private_key: string; passphrase: string };
  onChange: (value: {
    password: string;
    private_key: string;
    passphrase: string;
  }) => void;
  label: string;
}) {
  return (
    <fieldset>
      <legend>{label}</legend>
      {auth === "vault" ? (
        <p>Vault の証明書で認証します。</p>
      ) : auth === "password" ? (
        <Field label="SSH パスワード">
          <input
            type="password"
            required
            autoComplete="off"
            value={value.password}
            onChange={(e) => onChange({ ...value, password: e.target.value })}
          />
        </Field>
      ) : (
        <>
          <Field label="SSH 秘密鍵（PEM / OpenSSH）">
            <textarea
              required
              rows={6}
              value={value.private_key}
              onChange={(e) =>
                onChange({ ...value, private_key: e.target.value })
              }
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
              onChange={(e) =>
                onChange({ ...value, passphrase: e.target.value })
              }
            />
          </Field>
        </>
      )}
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
  const empty = { password: "", private_key: "", passphrase: "" };
  const [credentials, setCredentials] = useState(empty);
  const [jump, setJump] = useState(empty);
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
  async function connect() {
    setBusy(true);
    setError("");
    const request = new AbortController();
    controller.current = request;
    try {
      const s = await apiFetch<Session>("/api/app/sessions", {
        method: "POST",
        body: JSON.stringify({
          target_account_id: destination.account.id,
          credentials,
          jump_credentials: jump,
        }),
        signal: request.signal,
      });
      setCredentials(empty);
      setJump(empty);
      onConnected(s);
    } catch (e) {
      if (!request.signal.aborted) setError((e as Error).message);
    } finally {
      if (!request.signal.aborted) setBusy(false);
    }
  }
  const production = /prod|本番/i.test(destination.target.environment);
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
        <CredentialFields
          auth={destination.account.auth_type}
          value={credentials}
          onChange={setCredentials}
          label="接続先の認証"
        />
        {destination.jump_account && (
          <CredentialFields
            auth={destination.jump_account.auth_type}
            value={jump}
            onChange={setJump}
            label={`踏み台 ${destination.jump_target?.name ?? ""} の認証`}
          />
        )}
        <p>入力した SSH 秘密鍵・パスワードは、この接続だけに使用します。</p>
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
