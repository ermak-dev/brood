import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { apiClient, authFilesApi } from '@/services/api';
import { useNotificationStore } from '@/stores';
import type { AuthFileItem } from '@/types';
import { getAuthFileRefreshKey } from '@/features/authFiles/manualRefresh';
import type { FileActions } from './useAuthFilesData';
import { usePendingKeys } from './usePendingKeys';

export function useAuthFilesStatus({
  files,
  setFiles,
  invalidateInFlightLoads,
  deselectAll,
}: FileActions) {
  const { t } = useTranslation();
  const { showNotification } = useNotificationStore();
  const { active: statusUpdating, reserve } = usePendingKeys();
  const { active: batch, reserve: reserveBatch } = usePendingKeys();

  const changeStatus = useCallback(
    async (items: AuthFileItem[], enabled: boolean, mode: 'single' | 'batch') => {
      const targets = new Map(items.map((item) => [getAuthFileRefreshKey(item), item]));
      if (!targets.size) return;
      const keys = [...targets.keys()];
      const releaseBatch = mode === 'batch' ? reserveBatch(['status']) : undefined;
      if (mode === 'batch' && !releaseBatch) return;
      const release = reserve(keys);
      if (!release) {
        releaseBatch?.();
        return;
      }
      const revision = apiClient.getConnectionRevision();
      const apply = (values: Map<string, boolean>) => {
        invalidateInFlightLoads();
        setFiles((prev) =>
          revision !== apiClient.getConnectionRevision()
            ? prev
            : prev.map((file) => {
                const disabled = values.get(getAuthFileRefreshKey(file));
                return disabled === undefined ? file : { ...file, disabled };
              })
        );
      };
      try {
        apply(new Map(keys.map((key) => [key, !enabled])));
        const entries = [...targets.values()];
        const results = await Promise.allSettled(
          entries.map(async (file) =>
            authFilesApi.setStatus(
              file.name,
              !enabled,
              String(file.authIndex ?? '').trim() || undefined
            )
          )
        );
        if (revision !== apiClient.getConnectionRevision()) return;
        apply(
          new Map(
            results.map((result, index) => [
              keys[index],
              result.status === 'fulfilled'
                ? result.value.disabled
                : entries[index].disabled === true,
            ])
          )
        );
        if (mode === 'single') {
          const result = results[0];
          if (result.status === 'rejected') {
            const detail = result.reason instanceof Error ? result.reason.message : '';
            showNotification(`${t('notification.update_failed')}: ${detail}`, 'error');
          } else {
            showNotification(
              t(
                enabled
                  ? 'auth_files.status_enabled_success'
                  : 'auth_files.status_disabled_success',
                { name: entries[0].name }
              ),
              'success'
            );
          }
          return;
        }
        const failed = results.filter((result) => result.status === 'rejected').length;
        const success = results.length - failed;
        if (failed)
          showNotification(t('auth_files.batch_status_partial', { success, failed }), 'warning');
        else showNotification(t('auth_files.batch_status_success', { count: success }), 'success');
        deselectAll();
      } finally {
        release();
        releaseBatch?.();
      }
    },
    [reserve, reserveBatch, invalidateInFlightLoads, setFiles, showNotification, t, deselectAll]
  );

  const handleStatusToggle = useCallback(
    (item: AuthFileItem, enabled: boolean) => changeStatus([item], enabled, 'single'),
    [changeStatus]
  );
  const batchSetStatus = useCallback(
    (names: string[], enabled: boolean) => {
      const selected = new Set(names);
      return changeStatus(
        files.filter((file) => selected.has(file.name)),
        enabled,
        'batch'
      );
    },
    [files, changeStatus]
  );
  return {
    statusUpdating,
    batchStatusUpdating: !!batch.status,
    handleStatusToggle,
    batchSetStatus,
  };
}
