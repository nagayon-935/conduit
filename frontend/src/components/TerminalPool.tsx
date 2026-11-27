import { Terminal } from "./Terminal";
import type { SessionTab } from "../types";

interface TerminalPoolProps {
  tabs: SessionTab[];
  visible?: boolean;
  activeTabId: string | null;
  onCloseTab: (id: string) => void;
}

/**
 * Renders every session terminal once, kept mounted at a stable position in
 * the React tree so switching tabs never remounts (and therefore never clears)
 * a terminal.
 */
export function TerminalPool({
  tabs,
  visible = true,
  activeTabId,
  onCloseTab,
}: TerminalPoolProps) {
  return (
    <div
      style={{
        flex: 1,
        position: "relative",
        minHeight: 0,
        overflow: "hidden",
      }}
    >
      {tabs.map((tab) => {
        const isActive = tab.id === activeTabId;
        return (
          <div
            key={tab.id}
            style={{
              position: "absolute",
              top: 0,
              bottom: 0,
              left: 0,
              right: 0,
              display: isActive ? "flex" : "none",
              flexDirection: "column",
              overflow: "hidden",
            }}
          >
            <Terminal
              sessionToken={tab.sessionToken}
              host={tab.host}
              port={tab.port}
              user={tab.user}
              expiresAt={tab.expiresAt}
              onDisconnect={() => onCloseTab(tab.id)}
              shareToken={tab.shareToken}
              shareCreator={tab.shareCreator}
              shareExpiresAt={tab.shareExpiresAt}
              viewerCount={tab.viewerCount}
              active={visible && isActive}
              recording={tab.recording}
              environment={tab.environment}
            />
          </div>
        );
      })}
    </div>
  );
}
