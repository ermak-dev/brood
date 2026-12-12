import { useCallback, useEffect, useRef, useState } from 'react';
import { useHeaderRefresh } from '@/hooks/useHeaderRefresh';
import { useVisibleInterval } from '@/hooks/useInterval';
import i18n from '@/i18n';
import { errorMessage } from '@/services/brood/http';
import { useAuthStore } from '@/stores';

export function useAdministrator(): boolean {
  return useAuthStore((state) => state.isSuperuser === true);
}

export interface Resource<T> {
  data: T | null;
  error: string;
  loading: boolean;
  refresh: () => Promise<void>;
}

const POLL_TIMEOUT_MS = 30_000;

/** Loads `load` on mount and whenever it changes, on the header refresh and,
 * with `pollMs`, on a timer while the tab is visible. A response that is not
 * the latest request is dropped; a failed poll keeps the data on screen. */
export function useResource<T>(
  load: (signal?: AbortSignal) => Promise<T>,
  pollMs: number | null = null
): Resource<T> {
  const [state, setState] = useState<{ data: T | null; error: string; source: unknown }>({
    data: null,
    error: '',
    source: null,
  });
  const pending = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    const timeout =
      pollMs === null
        ? undefined
        : setTimeout(() => {
            controller.abort(new Error(i18n.t('login.error_timeout')));
          }, POLL_TIMEOUT_MS);
    try {
      const data = await load(pollMs === null ? undefined : controller.signal);
      if (controller === pending.current) setState({ data, error: '', source: load });
    } catch (error) {
      if (controller !== pending.current) return;
      setState((prev) => ({
        data: prev.source === load ? prev.data : null,
        error: errorMessage(controller.signal.reason ?? error),
        source: load,
      }));
    } finally {
      clearTimeout(timeout);
      if (controller === pending.current) pending.current = null;
    }
  }, [load, pollMs]);
  useEffect(() => {
    void refresh();
    return () => {
      pending.current?.abort();
      pending.current = null;
    };
  }, [refresh]);
  useHeaderRefresh(refresh);
  useVisibleInterval(() => {
    if (!pending.current) void refresh();
  }, pollMs);
  const current = state.source === load;
  return {
    data: current ? state.data : null,
    error: current ? state.error : '',
    loading: !current,
    refresh,
  };
}
