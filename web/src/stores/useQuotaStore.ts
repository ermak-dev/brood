/**
 * Quota cache that survives route switches.
 */

import { create } from 'zustand';
import { getQuotaCacheFileName } from '@/utils/quota/identity';
import type {
  AntigravityQuotaState,
  ClaudeQuotaState,
  CodexQuotaState,
  DevinQuotaState,
  KimiQuotaState,
  MetaQuotaState,
  PluginQuotaState,
  XaiQuotaState,
} from '@/types';

interface QuotaCaches {
  antigravityQuota: Record<string, AntigravityQuotaState>;
  claudeQuota: Record<string, ClaudeQuotaState>;
  codexQuota: Record<string, CodexQuotaState>;
  devinQuota: Record<string, DevinQuotaState>;
  kimiQuota: Record<string, KimiQuotaState>;
  metaQuota: Record<string, MetaQuotaState>;
  pluginQuota: Record<string, PluginQuotaState>;
  xaiQuota: Record<string, XaiQuotaState>;
}

export type QuotaSetter<T> = (updater: T | ((prev: T) => T)) => void;

export type QuotaStore = QuotaCaches & {
  [K in keyof QuotaCaches as `set${Capitalize<K>}`]: QuotaSetter<QuotaCaches[K]>;
} & {
  cacheGeneration: number;
  fileGenerations: Record<string, number>;
  clearQuotaCache: (names?: string[]) => void;
};

const emptyCaches = (): QuotaCaches => ({
  antigravityQuota: {},
  claudeQuota: {},
  codexQuota: {},
  devinQuota: {},
  kimiQuota: {},
  metaQuota: {},
  pluginQuota: {},
  xaiQuota: {},
});

export const hasClaudeUsageData = (quota?: ClaudeQuotaState): boolean =>
  Boolean(
    quota?.observedAt || quota?.windows?.length || quota?.extraUsage || quota?.dollarWindows?.length
  );

function retainClaudeUsage(prev: QuotaCaches['claudeQuota'], next: QuotaCaches['claudeQuota']) {
  let retained = next;
  for (const [key, quota] of Object.entries(next)) {
    const previous = prev[key];
    if (
      previous &&
      quota !== previous &&
      (quota.status === 'loading' || quota.status === 'error') &&
      !quota.observedAt &&
      hasClaudeUsageData(previous)
    ) {
      if (retained === next) retained = { ...next };
      retained[key] = {
        ...quota,
        windows: previous.windows,
        extraUsage: previous.extraUsage,
        dollarWindows: previous.dollarWindows,
        observedAt: previous.observedAt,
        planType: previous.planType,
        stale: quota.status === 'error' || previous.stale,
      };
    }
  }
  return retained;
}

export const useQuotaStore = create<QuotaStore>((set) => {
  function quotaSetter<K extends keyof QuotaCaches>(
    key: K,
    reconcile?: (prev: QuotaCaches[K], next: QuotaCaches[K]) => QuotaCaches[K]
  ): QuotaSetter<QuotaCaches[K]> {
    return (updater) =>
      set((state) => {
        const prev = state[key];
        const next = typeof updater === 'function' ? updater(prev) : updater;
        return { [key]: reconcile ? reconcile(prev, next) : next };
      });
  }

  return {
    cacheGeneration: 0,
    fileGenerations: {},
    ...emptyCaches(),
    setAntigravityQuota: quotaSetter('antigravityQuota'),
    setClaudeQuota: quotaSetter('claudeQuota', retainClaudeUsage),
    setCodexQuota: quotaSetter('codexQuota'),
    setDevinQuota: quotaSetter('devinQuota'),
    setKimiQuota: quotaSetter('kimiQuota'),
    setMetaQuota: quotaSetter('metaQuota'),
    setPluginQuota: quotaSetter('pluginQuota'),
    setXaiQuota: quotaSetter('xaiQuota'),
    clearQuotaCache: (names) =>
      set((state) => {
        if (names) {
          if (names.length === 0) return state;
          const fileGenerations = { ...state.fileGenerations };
          names.forEach((name) => {
            fileGenerations[name] = (fileGenerations[name] ?? 0) + 1;
          });
          const invalidatedNames = new Set(names);
          const omitNames = <T>(cache: Record<string, T>): Record<string, T> => {
            const keysToDelete = Object.keys(cache).filter((key) =>
              invalidatedNames.has(getQuotaCacheFileName(key))
            );
            if (keysToDelete.length === 0) return cache;
            const next = { ...cache };
            keysToDelete.forEach((key) => delete next[key]);
            return next;
          };
          return {
            fileGenerations,
            antigravityQuota: omitNames(state.antigravityQuota),
            claudeQuota: omitNames(state.claudeQuota),
            codexQuota: omitNames(state.codexQuota),
            devinQuota: omitNames(state.devinQuota),
            kimiQuota: omitNames(state.kimiQuota),
            metaQuota: omitNames(state.metaQuota),
            pluginQuota: omitNames(state.pluginQuota),
            xaiQuota: omitNames(state.xaiQuota),
          };
        }
        return {
          cacheGeneration: state.cacheGeneration + 1,
          fileGenerations: {},
          ...emptyCaches(),
        };
      }),
  };
});

export const captureQuotaCacheGeneration = (name?: string) => {
  const { cacheGeneration, fileGenerations } = useQuotaStore.getState();
  return { cacheGeneration, fileGenerations, name };
};

export const commitIfQuotaCacheCurrent = (
  generation: ReturnType<typeof captureQuotaCacheGeneration>,
  commit: () => void,
  name: string | undefined = generation.name
): boolean => {
  const current = useQuotaStore.getState();
  if (current.cacheGeneration !== generation.cacheGeneration) return false;
  // File-scoped requests survive mutations to unrelated credentials.
  if (name !== undefined) {
    if ((current.fileGenerations[name] ?? 0) !== (generation.fileGenerations[name] ?? 0)) {
      return false;
    }
  } else if (current.fileGenerations !== generation.fileGenerations) {
    return false;
  }
  commit();
  return true;
};
