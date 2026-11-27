import { render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Logs } from "./Logs";
import { apiFetch } from "../api/fetch";

vi.mock("../api/fetch", () => ({
  apiFetch: vi.fn(),
}));

describe("Logs", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("renders source column and formats CLI certificate issuance rows", async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      items: [
        {
          id: "log-cli",
          owner_user_id: "alice",
          host: "10.0.1.5",
          port: 22,
          user: "ubuntu",
          connected_at: 1700000000,
          disconnected_at: 1700000000,
          termination_reason: "cli_cert_issued",
          has_recording: false,
          source: "cli",
        },
        {
          id: "log-web",
          owner_user_id: "alice",
          host: "10.0.1.6",
          port: 22,
          user: "ec2-user",
          connected_at: 1700000100,
          disconnected_at: 1700000200,
          termination_reason: "client_closed",
          has_recording: false,
          source: "web",
        },
      ],
      next_cursor: "",
    });

    render(<Logs admin={false} />);

    await waitFor(() => {
      expect(screen.getByText("ubuntu@10.0.1.5:22")).toBeInTheDocument();
    });

    expect(screen.getByText("経路")).toBeInTheDocument();
    expect(screen.getByText("CLI")).toBeInTheDocument();
    expect(screen.getByText("Web")).toBeInTheDocument();
    expect(screen.getByText("証明書発行 (CLI)")).toBeInTheDocument();
    expect(screen.getByText("—")).toBeInTheDocument();
    expect(screen.getByText("client_closed")).toBeInTheDocument();
  });
});
