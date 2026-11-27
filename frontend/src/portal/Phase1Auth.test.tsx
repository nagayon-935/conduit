import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apiFetch, mutate } from "../api/fetch";
import type { Destination, Session } from "../portalTypes";
import { Workspace } from "./Workspace";
import { TargetsPage } from "./admin/TargetsPage";
import { GrantsPage } from "./admin/GrantsPage";

vi.mock("../api/fetch", () => ({ apiFetch: vi.fn(), mutate: vi.fn() }));
vi.mock("../components/TerminalPool", () => ({
  TerminalPool: () => <div data-testid="terminal-pool" />,
}));

const baseSession: Session = {
  id: "sess-1",
  owner_user_id: "alice",
  target_account_id: "acct-dev",
  host: "10.0.0.10",
  port: 22,
  user: "ubuntu",
  state: "connected",
  created_at: "2026-01-01T00:00:00Z",
  expires_at: "2099-01-01T00:00:00Z",
  ws_count: 1,
  viewer_count: 0,
  recording_enabled: false,
};

const devVaultDest: Destination = {
  target: {
    id: "t-dev",
    name: "Dev Server",
    host: "10.0.0.10",
    port: 22,
    environment: "development",
    enabled: true,
  },
  account: {
    id: "acct-dev",
    target_id: "t-dev",
    ssh_username: "ubuntu",
    auth_type: "vault",
    enabled: true,
    sharing_enabled: false,
    recording_enabled: false,
  },
};

const prodVaultDest: Destination = {
  target: {
    id: "t-prod",
    name: "Prod Server",
    host: "10.0.1.10",
    port: 22,
    environment: "production",
    enabled: true,
  },
  account: {
    id: "acct-prod",
    target_id: "t-prod",
    ssh_username: "ops",
    auth_type: "vault",
    enabled: true,
    sharing_enabled: false,
    recording_enabled: true,
  },
};

const pubkeyJumpDest: Destination = {
  target: {
    id: "t-jump",
    name: "Private Server",
    host: "10.0.2.10",
    port: 22,
    environment: "staging",
    enabled: true,
    jump_account_id: "acct-bastion",
  },
  account: {
    id: "acct-priv",
    target_id: "t-jump",
    ssh_username: "deploy",
    auth_type: "vault",
    enabled: true,
    sharing_enabled: false,
    recording_enabled: false,
  },
  jump_account: {
    id: "acct-bastion",
    target_id: "t-bastion",
    ssh_username: "bastion",
    auth_type: "pubkey",
    enabled: true,
    sharing_enabled: false,
    recording_enabled: false,
  },
  jump_target: {
    id: "t-bastion",
    name: "Bastion",
    host: "10.0.2.1",
    port: 22,
    environment: "staging",
    enabled: true,
  },
};

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  localStorage.clear();
  vi.clearAllMocks();
});

describe("Phase 1 authentication UI", () => {
  it("connects in one click without dialog for non-prod vault targets", async () => {
    const navigate = vi.fn();
    vi.mocked(apiFetch).mockImplementation(async (path, init) => {
      if (path === "/api/app/targets") return [devVaultDest];
      if (path === "/api/app/sessions" && init?.method === "POST") {
        return baseSession;
      }
      if (path === "/api/app/sessions") return [];
      if (path === "/api/app/logs") return { items: [] };
      throw new Error(`unexpected apiFetch: ${path}`);
    });

    render(<Workspace uid="alice" page="home" navigate={navigate} />);
    const connectBtn = await screen.findByRole("button", { name: "接続" });
    fireEvent.click(connectBtn);

    await waitFor(() => {
      expect(apiFetch).toHaveBeenCalledWith(
        "/api/app/sessions",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ target_account_id: "acct-dev" }),
        }),
      );
    });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(navigate).toHaveBeenCalledWith("/app/workspace");
  });

  it("opens lightweight confirmation dialog for production targets without credentials input", async () => {
    const navigate = vi.fn();
    vi.mocked(apiFetch).mockImplementation(async (path, init) => {
      if (path === "/api/app/targets") return [prodVaultDest];
      if (path === "/api/app/sessions" && init?.method === "POST") {
        return { ...baseSession, target_account_id: "acct-prod" };
      }
      if (path === "/api/app/sessions") return [];
      if (path === "/api/app/logs") return { items: [] };
      throw new Error(`unexpected apiFetch: ${path}`);
    });

    render(<Workspace uid="alice" page="home" navigate={navigate} />);
    fireEvent.click(await screen.findByRole("button", { name: "接続" }));

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.queryByLabelText("SSH パスワード")).not.toBeInTheDocument();
    expect(
      screen.queryByLabelText("SSH 秘密鍵（PEM / OpenSSH）"),
    ).not.toBeInTheDocument();

    const startBtn = screen.getByRole("button", { name: "SSH 接続を開始" });
    expect(startBtn).toBeDisabled();
    fireEvent.click(screen.getByLabelText("本番環境への接続先を確認しました"));
    expect(startBtn).toBeEnabled();
    fireEvent.click(startBtn);

    await waitFor(() => {
      expect(apiFetch).toHaveBeenCalledWith(
        "/api/app/sessions",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ target_account_id: "acct-prod" }),
        }),
      );
    });
  });

  it("opens dialog with jump_credentials only when jump is pubkey", async () => {
    const navigate = vi.fn();
    vi.mocked(apiFetch).mockImplementation(async (path, init) => {
      if (path === "/api/app/targets") return [pubkeyJumpDest];
      if (path === "/api/app/sessions" && init?.method === "POST") {
        return { ...baseSession, target_account_id: "acct-priv" };
      }
      if (path === "/api/app/sessions") return [];
      if (path === "/api/app/logs") return { items: [] };
      throw new Error(`unexpected apiFetch: ${path}`);
    });

    render(<Workspace uid="alice" page="home" navigate={navigate} />);
    fireEvent.click(await screen.findByRole("button", { name: "接続" }));

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText(/踏み台 Bastion の認証/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("SSH 秘密鍵（PEM / OpenSSH）"), {
      target: { value: "PRIVATE-KEY-PEM" },
    });
    fireEvent.change(
      screen.getByLabelText("鍵のパスフレーズ（暗号化されている場合）"),
      {
        target: { value: "pass123" },
      },
    );
    fireEvent.click(screen.getByRole("button", { name: "SSH 接続を開始" }));

    await waitFor(() => {
      expect(apiFetch).toHaveBeenCalledWith(
        "/api/app/sessions",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            target_account_id: "acct-priv",
            jump_credentials: {
              private_key: "PRIVATE-KEY-PEM",
              passphrase: "pass123",
            },
          }),
        }),
      );
    });
  });

  it("restricts AccountEditor to vault/pubkey and disables sharing/recording for pubkey", async () => {
    vi.mocked(apiFetch).mockImplementation(async (path) => {
      if (path === "/api/admin/targets") return [devVaultDest.target];
      if (path === "/api/admin/targets/t-dev/accounts")
        return [devVaultDest.account];
      return [];
    });
    vi.mocked(mutate).mockResolvedValue({});

    render(<TargetsPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "SSH アカウントを追加" }),
    );

    const authSelect = await screen.findByLabelText("SSH 認証方式");
    const optionValues = Array.from(authSelect.querySelectorAll("option")).map(
      (o) => (o as HTMLOptionElement).value,
    );
    expect(optionValues).toEqual(["vault", "pubkey"]);

    fireEvent.change(authSelect, { target: { value: "pubkey" } });
    expect(
      screen.getByText(/公開鍵アカウントは他ターゲットの踏み台としてのみ使用/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("読み取り専用共有を許可")).toBeDisabled();
    expect(
      screen.getByLabelText("端末を録画（サーバーの録画設定が有効な場合）"),
    ).toBeDisabled();
  });

  it("excludes pubkey accounts from GrantsPage account dropdown", async () => {
    vi.mocked(apiFetch).mockImplementation(async (path) => {
      if (path === "/api/admin/users")
        return [
          {
            id: "alice",
            login: "alice",
            display_name: "Alice",
            role: "user",
            enabled: true,
            must_change_password: false,
          },
        ];
      if (path === "/api/admin/targets") return [devVaultDest.target];
      if (path === "/api/admin/targets/t-dev/accounts")
        return [
          devVaultDest.account,
          { ...pubkeyJumpDest.jump_account!, target_id: "t-dev" },
        ];
      if (path === "/api/admin/access-grants") return [];
      return [];
    });

    render(<GrantsPage />);
    const accountSelect = await screen.findByLabelText("SSH アカウント");
    await waitFor(() => {
      const options = Array.from(accountSelect.querySelectorAll("option")).map(
        (o) => o.textContent,
      );
      expect(options).toContain("ubuntu@Dev Server");
      expect(options).not.toContain("bastion@Dev Server");
    });
  });
});
