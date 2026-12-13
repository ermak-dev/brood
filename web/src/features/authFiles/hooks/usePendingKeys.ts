import { useCallback, useRef, useState } from 'react';
import { apiClient } from '@/services/api';

// Бронь нужна до следующего рендера. Завершение старого запроса не снимает новую бронь.
export function usePendingKeys() {
  const pending = useRef({ revision: -1, keys: new Set<string>() });
  const [active, setActive] = useState<Record<string, boolean>>({});
  const busy = useCallback((key?: string) => {
    const { revision, keys } = pending.current;
    return (
      revision === apiClient.getConnectionRevision() &&
      (key === undefined ? keys.size > 0 : keys.has(key))
    );
  }, []);
  const reserve = useCallback((names: string[]) => {
    const revision = apiClient.getConnectionRevision();
    if (pending.current.revision !== revision) pending.current = { revision, keys: new Set() };
    const { keys } = pending.current;
    if (names.some((name) => keys.has(name))) return;
    const publish = () => setActive(Object.fromEntries([...keys].map((key) => [key, true])));
    names.forEach((name) => keys.add(name));
    publish();
    return () => {
      if (keys !== pending.current.keys) return;
      names.forEach((name) => keys.delete(name));
      publish();
    };
  }, []);
  return { active, busy, reserve };
}
