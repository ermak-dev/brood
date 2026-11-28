import { useCallback, useEffect, useRef, useState } from 'react';
import { listGlmQuota, type GlmQuotaAccount } from '@/services/brood/glmQuota';
import { errorMessage } from '@/services/brood/http';
import { useQuotaStore } from '@/stores';

export function useGlmQuota(enabled: boolean, generation: number) {
  const [result, setResult] = useState<{
    generation: number;
    accounts: GlmQuotaAccount[];
    error?: string;
  }>();
  const [loading, setLoading] = useState(false);
  const request = useRef(0);
  const refresh = useCallback(async () => {
    const id = ++request.current;
    if (!enabled) {
      setResult(undefined);
      setLoading(false);
      return;
    }
    const current = () =>
      id === request.current && generation === useQuotaStore.getState().cacheGeneration;
    setLoading(true);
    try {
      const { accounts } = await listGlmQuota();
      if (current()) setResult({ generation, accounts });
    } catch (err) {
      if (current()) setResult({ generation, accounts: [], error: errorMessage(err) });
    } finally {
      if (current()) setLoading(false);
    }
  }, [enabled, generation]);
  useEffect(() => {
    void refresh();
    return () => {
      request.current += 1;
    };
  }, [refresh]);
  return {
    result: enabled && result?.generation === generation ? result : undefined,
    loading,
    refresh,
  };
}
