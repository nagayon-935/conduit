import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { apiFetch, mutate } from "../api/fetch";
import type { Preferences } from "../portalTypes";
import { defaultThemeKey } from "../themes";

export interface TerminalPreferencesContextValue {
  theme: string;
  fontSize: number;
  font_size: number;
  favorites: string[];
  loading: boolean;
  error: string;
  save: (patch: Partial<Preferences>) => void;
  toggleFavorite: (id: string) => Promise<void>;
  refresh: () => void;
}

const defaultPreferences: Preferences = {
  theme: defaultThemeKey,
  font_size: 14,
  favorites: [],
};

export const TerminalPreferences =
  createContext<TerminalPreferencesContextValue>({
    theme: defaultPreferences.theme,
    fontSize: defaultPreferences.font_size,
    font_size: defaultPreferences.font_size,
    favorites: defaultPreferences.favorites,
    loading: false,
    error: "",
    save: () => {},
    toggleFavorite: async () => {},
    refresh: () => {},
  });

export function useTerminalPreferences(): TerminalPreferencesContextValue {
  return useContext(TerminalPreferences);
}

export function TerminalPreferencesProvider({
  children,
}: {
  children: ReactNode;
}) {
  const [preferences, setPreferences] =
    useState<Preferences>(defaultPreferences);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [version, setVersion] = useState(0);
  const latestRef = useRef<Preferences>(defaultPreferences);
  latestRef.current = preferences;
  const pending = useRef<Partial<Preferences>>({});
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const chain = useRef(Promise.resolve());
  const requests = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    requests.current = controller;
    setLoading(true);
    apiFetch<Preferences>("/api/app/preferences", { signal: controller.signal })
      .then((value) => {
        const merged = { ... value, ...pending.current };
        latestRef.current = merged;
        setPreferences(merged);
        setError("");
      })
      .catch((err) => {
        if (!controller.signal.aborted) {
          setError(
            err instanceof Error ? err.message : "設定を読み込めませんでした",
          );
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => {
      controller.abort();
      if (timer.current) clearTimeout(timer.current);
    };
  }, [version]);

  const flushPatch = useCallback((changes: Partial<Preferences>) => {
    chain.current = chain.current
      .then(async () => {
        const signal = requests.current?.signal;
        if (!signal || signal.aborted) return;
        const payload: Preferences = {
          ...latestRef.current,
          ...changes,
        };
        const saved = await mutate<Preferences>(
          "/api/app/preferences",
          payload,
          "PATCH",
          signal,
        );
        if (signal.aborted) return;
        const merged = { ...saved, ...pending.current };
        latestRef.current = merged;
        setPreferences(merged);
        setError("");
      })
      .catch((err) => {
        if (requests.current?.signal.aborted) return;
        const message = (err as Error).message;
        setError(message);
        window.dispatchEvent(
          new CustomEvent("conduit:notice", {
            detail: message,
          }),
        );
      });
    return chain.current;
  }, []);

  const save = useCallback(
    (patch: Partial<Preferences>) => {
      setPreferences((p) => {
        const next = { ...p, ...patch };
        latestRef.current = next;
        return next;
      });
      pending.current = { ...pending.current, ...patch };
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => {
        const changes = pending.current;
        pending.current = {};
        void flushPatch(changes);
      }, 300);
    },
    [flushPatch],
  );

  const toggleFavorite = useCallback(
    async (id: string) => {
      const current = latestRef.current.favorites;
      const favorites = current.includes(id)
        ? current.filter((value) => value !== id)
        : [...current, id];
      const next = { ...latestRef.current, favorites };
      latestRef.current = next;
      setPreferences(next);
      if (timer.current) {
        clearTimeout(timer.current);
        timer.current = null;
      }
      const changes = { ...pending.current, favorites };
      pending.current = {};
      await flushPatch(changes);
    },
    [flushPatch],
  );

  const refresh = useCallback(() => {
    setVersion((v) => v + 1);
  }, []);

  const value = useMemo<TerminalPreferencesContextValue>(
    () => ({
      theme: preferences.theme,
      fontSize: preferences.font_size,
      font_size: preferences.font_size,
      favorites: preferences.favorites,
      loading,
      error,
      save,
      toggleFavorite,
      refresh,
    }),
    [preferences, loading, error, save, toggleFavorite, refresh],
  );

  return (
    <TerminalPreferences.Provider value={value}>
      {children}
    </TerminalPreferences.Provider>
  );
}
