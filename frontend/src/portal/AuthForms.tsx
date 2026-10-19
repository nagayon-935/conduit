import { useState, type FormEvent } from "react";
import { mutate } from "../api/fetch";
import type { Identity } from "../portalTypes";
import { ErrorMessage, Field } from "./common";

export function Login({
  onLoggedIn,
  expired = false,
}: {
  onLoggedIn: (value: Identity) => void;
  expired?: boolean;
}) {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const value = await mutate<Identity>("/api/auth/login", {
        login,
        password,
      });
      setPassword("");
      onLoggedIn(value);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="portal-login">
      <div className="portal-login-brand">
        Conduit<span>Browser SSH workspace</span>
      </div>
      <h1>{expired ? "ログインし直してください" : "ログイン"}</h1>
      <p>
        {expired
          ? "端末の出力はこの画面に保持しています。保持中の SSH セッションには再接続できます。"
          : "Conduit アカウントでログインすると、許可された接続先を利用できます。"}
      </p>
      <form onSubmit={(e) => void submit(e)}>
        <Field label="ログイン名">
          <input
            autoFocus
            required
            autoComplete="username"
            value={login}
            onChange={(e) => setLogin(e.target.value)}
          />
        </Field>
        <Field label="パスワード">
          <input
            type="password"
            required
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <ErrorMessage message={error} />
        <button disabled={busy}>{busy ? "ログイン中…" : "ログイン"}</button>
      </form>
      <p className="portal-muted">
        アカウントがない場合は管理者にお問い合わせください。
      </p>
    </main>
  );
}

export function Password({
  onSaved,
  forced = false,
}: {
  onSaved: (value: Identity) => void;
  forced?: boolean;
}) {
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <section>
      <h1>
        {forced ? "最初にパスワードを変更してください" : "パスワードを変更"}
      </h1>
      <p>
        12
        文字以上で設定してください。変更すると、他のログインと共有は取り消されます。
      </p>
      <form
        className="portal-card"
        onSubmit={(e) => {
          e.preventDefault();
          if (password !== confirm) {
            setError("新しいパスワードが一致しません");
            return;
          }
          setBusy(true);
          void mutate<Identity>("/api/auth/password", {
            current_password: current,
            password,
          })
            .then((value) => {
              setPassword("");
              setCurrent("");
              setConfirm("");
              onSaved(value);
            })
            .catch((e) => setError((e as Error).message))
            .finally(() => setBusy(false));
        }}
      >
        <Field label="現在のパスワード">
          <input
            type="password"
            required
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
          />
        </Field>
        <Field label="新しいパスワード">
          <input
            type="password"
            required
            minLength={12}
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Field label="新しいパスワード（確認）">
          <input
            type="password"
            required
            minLength={12}
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </Field>
        <ErrorMessage message={error} />
        <button disabled={busy}>パスワードを変更</button>
      </form>
    </section>
  );
}
