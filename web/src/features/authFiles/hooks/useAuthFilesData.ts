import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type Dispatch,
  type SetStateAction,
} from 'react';
import { useAuthFilesOperations } from './useAuthFilesOperations';
import { useAuthFilesRefresh } from './useAuthFilesRefresh';
import { useAuthFilesSelection } from './useAuthFilesSelection';
import { useAuthFilesStatus } from './useAuthFilesStatus';
import { useTranslation } from 'react-i18next';
import { apiClient, authFilesApi } from '@/services/api';
import { notifyAuthFilesChanged } from '@/features/authFiles/authFilesEvents';
import type { AuthFileItem } from '@/types';

export type LoadFilesOptions = {
  /** Фоновый запрос оставляет список на экране. */
  background?: boolean;
};

export type UseAuthFilesDataOptions = {
  /** Сбрасывает производные кеши после изменения файлов. */
  onFilesMutated?: (names?: string[]) => void;
};

export type FileActions = {
  files: AuthFileItem[];
  setFiles: Dispatch<SetStateAction<AuthFileItem[]>>;
  invalidateInFlightLoads: () => void;
  filesChanged: (names?: string[]) => void;
  loadFiles: (options?: LoadFilesOptions) => Promise<void>;
  deselect: (names: string[]) => void;
  deselectAll: () => void;
};

export type UseAuthFilesDataResult = ReturnType<typeof useAuthFilesData>;

export function useAuthFilesData(options?: UseAuthFilesDataOptions) {
  const { t } = useTranslation();
  const onFilesMutated = options?.onFilesMutated;

  const [files, setFiles] = useState<AuthFileItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState('');
  /** Старый ответ опроса не должен возвращать удалённые файлы. */
  const loadRequestIdRef = useRef(0);
  const invalidateInFlightLoads = useCallback(() => {
    loadRequestIdRef.current += 1;
    setLoading(false);
    setRefreshing(false);
  }, []);
  const onFilesMutatedRef = useRef(onFilesMutated);
  useEffect(() => {
    onFilesMutatedRef.current = onFilesMutated;
  }, [onFilesMutated]);
  const filesChanged = useCallback((names?: string[]) => {
    onFilesMutatedRef.current?.(names);
    notifyAuthFilesChanged();
  }, []);
  const loadFiles = useCallback(
    async (options?: LoadFilesOptions) => {
      const background = options?.background === true;
      const requestId = ++loadRequestIdRef.current;
      const connectionRevision = apiClient.getConnectionRevision();
      const isCurrentRequest = () =>
        requestId === loadRequestIdRef.current &&
        connectionRevision === apiClient.getConnectionRevision();

      if (background) {
        setRefreshing(true);
      } else {
        setLoading(true);
        setError('');
      }

      try {
        const data = await authFilesApi.list();
        if (!isCurrentRequest()) return;
        setFiles(data?.files || []);
        setError('');
      } catch (err: unknown) {
        if (!isCurrentRequest()) return;
        const errorMessage = err instanceof Error ? err.message : t('notification.refresh_failed');
        setError(errorMessage);
      } finally {
        if (isCurrentRequest()) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [t]
  );

  const { deselect, ...selection } = useAuthFilesSelection(files);
  const actions = {
    files,
    setFiles,
    invalidateInFlightLoads,
    loadFiles,
    filesChanged,
    deselect,
    deselectAll: selection.deselectAll,
  };
  const refresh = useAuthFilesRefresh(actions);
  const operations = useAuthFilesOperations(actions);
  const status = useAuthFilesStatus(actions);
  return {
    files,
    loading,
    refreshing,
    error,
    loadFiles,
    ...selection,
    ...refresh,
    ...operations,
    ...status,
  };
}
