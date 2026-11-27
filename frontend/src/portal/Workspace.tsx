import { useEffect, useRef, useState } from "react";
import { apiFetch, mutate } from "../api/fetch";
import type {
  Destination,
  Log,
  Session,
  SharedSession,
  SessionTab,
} from "../portalTypes";
import { TerminalPool } from "../components/TerminalPool";
import { TabBar } from "../components/TabBar";
import { Dialog, ErrorMessage, useData } from "./common";
import { ConnectDialog } from "./ConnectDialog";
import { DestinationsView } from "./DestinationsView";
import { UserSessionsView } from "./UserSessionsView";

interface StoredWorkspace {
  ids: { id: string; share?: string }[];
  active: string | null;
}
function readWorkspace(uid: string): StoredWorkspace {
  const empty: StoredWorkspace = {
    ids: [],
    active: null,
  };
  try {
    const data = JSON.parse(
      localStorage.getItem(`conduit:workspace:${uid}`) ?? "null",
    ) as StoredWorkspace | null;
    if (!data || !Array.isArray(data.ids)) return empty;
    return {
      ids: data.ids
        .slice(0, 32)
        .filter(
          (x) =>
            x &&
            typeof x.id === "string" &&
            (!x.share || typeof x.share === "string"),
        ),
      active: typeof data.active === "string" ? data.active : null,
    };
  } catch {
    return empty;
  }
}
function tab(s: Session, target?: Destination, share?: string): SessionTab {
  return {
    id: share ? `shared:${share}` : s.id,
    sessionToken: s.id,
    host: s.host,
    port: s.port,
    user: s.user,
    expiresAt: s.expires_at,
    shareToken: share,
    viewerCount: s.viewer_count,
    environment: target?.target.environment,
    recording: s.recording_enabled,
  };
}

export function Workspace({
  uid,
  page,
  navigate,
  sharedId,
  suspended = false,
}: {
  uid: string;
  page: string;
  navigate: (path: string) => void;
  sharedId?: string;
  suspended?: boolean;
}) {
  const destinations = useData<Destination[]>("/api/app/targets", []);
  const sessions = useData<Session[]>("/api/app/sessions", []);
  const recent = useData<{ items: Log[] }>("/api/app/logs", { items: [] });
  const [stored] = useState(() => readWorkspace(uid));
  const [tabs, setTabs] = useState<SessionTab[]>([]);
  const tabsRef = useRef<SessionTab[]>(tabs);
  tabsRef.current = tabs;
  const [active, setActive] = useState<string | null>(null);
  const [restored, setRestored] = useState(false);
  const [error, setError] = useState("");
  const [connecting, setConnecting] = useState<Destination | null>(null);
  const [connectingId, setConnectingId] = useState<string | null>(null);
  const connectRequestRef = useRef<AbortController | null>(null);
  const [ending, setEnding] = useState<Session | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(
    () => () => {
      connectRequestRef.current?.abort();
    },
    [],
  );
  const wasSuspended = useRef(suspended);
  useEffect(() => {
    if (suspended) {
      wasSuspended.current = true;
      return;
    }
    if (wasSuspended.current) {
      wasSuspended.current = false;
      sessions.refresh();
      destinations.refresh();
    }
    const interval = setInterval(sessions.refresh, 10000);
    return () => clearInterval(interval);
  }, [suspended]); // GET polling never extends login inactivity.
  useEffect(() => {
    if (
      sessions.loading ||
      destinations.loading ||
      sessions.error ||
      destinations.error ||
      restored
    )
      return;
    let disposed = false;
    void Promise.all(
      stored.ids.map(async (item) => {
        if (!item.share) {
          const s = sessions.data.find((s) => s.id === item.id);
          return s
            ? tab(
                s,
                destinations.data.find(
                  (d) => d.account.id === s.target_account_id,
                ),
              )
            : null;
        }
        try {
          const v = await apiFetch<SharedSession>(
            `/api/app/shared/${encodeURIComponent(item.share)}`,
          );
          return {
            ...tab(v.session, undefined, item.share),
            shareCreator: v.creator_name,
            shareExpiresAt: v.share.expires_at,
          };
        } catch {
          return null;
        }
      }),
    ).then((values) => {
      if (disposed) return;
      const valid = values.filter((v): v is SessionTab => v !== null);
      tabsRef.current = valid;
      setTabs(valid);
      setActive(
        valid.some((t) => t.id === stored.active)
          ? stored.active
          : (valid[0]?.id ?? null),
      );
      setRestored(true);
    });
    return () => {
      disposed = true;
    };
  }, [
    sessions.loading,
    destinations.loading,
    sessions.error,
    destinations.error,
    restored,
    stored,
    sessions.data,
    destinations.data,
  ]);
  useEffect(() => {
    if (!restored) return;
    const saved: StoredWorkspace = {
      ids: tabs.map((t) => ({ id: t.id, share: t.shareToken })),
      active,
    };
    try {
      localStorage.setItem(`conduit:workspace:${uid}`, JSON.stringify(saved));
    } catch {
      /* storage may be disabled */
    }
  }, [uid, restored, tabs, active]);
  const openTab = (value: SessionTab) => {
    setTabs((prev) => {
      const next = prev.some((t) => t.id === value.id)
        ? prev
        : [...prev, value];
      tabsRef.current = next;
      return next;
    });
    setActive(value.id);
    navigate("/app/workspace");
  };
  const openSession = (s: Session) => {
    openTab(
      tab(
        s,
        destinations.data.find((d) => d.account.id === s.target_account_id),
      ),
    );
  };
  useEffect(() => {
    if (!sharedId || !restored) return;
    const controller = new AbortController();
    apiFetch<SharedSession>(`/api/app/shared/${encodeURIComponent(sharedId)}`, {
      signal: controller.signal,
    })
      .then((v) => {
        const value = {
          ...tab(v.session, undefined, sharedId),
          shareCreator: v.creator_name,
          shareExpiresAt: v.share.expires_at,
        };
        setTabs((prev) => {
          const next = prev.some((t) => t.id === value.id)
            ? prev
            : [...prev, value];
          tabsRef.current = next;
          return next;
        });
        setActive(value.id);
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError((e as Error).message);
      });
    return () => controller.abort();
  }, [sharedId, restored]);
  useEffect(() => {
    setTabs((prev) => {
      const next = prev.map((t) => {
        const s = sessions.data.find((s) => s.id === t.sessionToken);
        return s
          ? { ...t, expiresAt: s.expires_at, viewerCount: s.viewer_count }
          : t;
      });
      tabsRef.current = next;
      return next;
    });
  }, [sessions.data]);
  const selectTab = (id: string) => {
    setActive(id);
  };
  const closeTab = (id: string) => {
    const remaining = tabsRef.current.filter((t) => t.id !== id);
    tabsRef.current = remaining;
    setTabs(remaining);
    setActive((current) =>
      current === id ? (remaining[0]?.id ?? null) : current,
    );
    sessions.refresh();
  };
  const handleConnect = (d: Destination) => {
    const needsDialog =
      d.jump_account?.auth_type === "pubkey" ||
      /prod|本番/i.test(d.target.environment);
    if (needsDialog) {
      setError("");
      setConnecting(d);
      return;
    }
    if (connectingId) return;
    setError("");
    setConnectingId(d.account.id);
    const request = new AbortController();
    connectRequestRef.current = request;
    void apiFetch<Session>("/api/app/sessions", {
      method: "POST",
      body: JSON.stringify({ target_account_id: d.account.id }),
      signal: request.signal,
    })
      .then((s) => {
        if (request.signal.aborted) return;
        sessions.refresh();
        recent.refresh();
        openTab(tab(s, d));
      })
      .catch((e) => {
        if (!request.signal.aborted) setError((e as Error).message);
      })
      .finally(() => {
        if (!request.signal.aborted) setConnectingId(null);
      });
  };
  const terminalVisible = page === "workspace" || !!sharedId;
  return (
    <>
      <div
        className="portal-workspace"
        style={{ display: terminalVisible ? "flex" : "none" }}
      >
        <TabBar
          tabs={tabs}
          activeId={active}
          onSelect={selectTab}
          onClose={closeTab}
          onNew={() => navigate("/app")}
          onReorder={(from, to) =>
            setTabs((prev) => {
              const values = [...prev];
              const a = values.findIndex((t) => t.id === from),
                b = values.findIndex((t) => t.id === to);
              if (a < 0 || b < 0) return prev;
              values.splice(b, 0, ...values.splice(a, 1));
              tabsRef.current = values;
              return values;
            })
          }
        />
        {tabs.length === 0 && (
          <div className="portal-empty">
            <h2>端末を開きましょう</h2>
            <button onClick={() => navigate("/app")}>接続先を選ぶ</button>
          </div>
        )}
        <ErrorMessage message={error} />
        <TerminalPool
          tabs={tabs}
          visible={terminalVisible && !suspended}
          activeTabId={active}
          onCloseTab={closeTab}
        />
      </div>
      {page === "home" && !sharedId && (
        <DestinationsView
          destinations={destinations.data}
          loading={destinations.loading}
          error={error || destinations.error}
          recentLogs={recent.data.items}
          sessions={sessions.data}
          connectingAccountId={connectingId}
          onConnect={handleConnect}
          onOpenSession={openSession}
        />
      )}
      {page === "sessions" && (
        <UserSessionsView
          sessions={sessions.data}
          error={sessions.error || error}
          onRefresh={sessions.refresh}
          onOpenSession={openSession}
          onEndSession={setEnding}
        />
      )}
      {connecting && (
        <ConnectDialog
          destination={connecting}
          onClose={() => setConnecting(null)}
          onConnected={(s) => {
            setConnecting(null);
            sessions.refresh();
            recent.refresh();
            openTab(tab(s, connecting));
          }}
        />
      )}
      {ending && (
        <Dialog title="SSH セッションを終了" onClose={() => setEnding(null)}>
          <p>
            {ending.user}@{ending.host} の実行中プロセスを終了します。
          </p>
          <ErrorMessage message={error} />
          <button
            disabled={busy}
            onClick={() => {
              setBusy(true);
              void mutate(`/api/app/sessions/${ending.id}`, {}, "DELETE")
                .then(() => {
                  sessions.refresh();
                  setEnding(null);
                })
                .catch((e) => setError((e as Error).message))
                .finally(() => setBusy(false));
            }}
          >
            終了する
          </button>
        </Dialog>
      )}
    </>
  );
}
