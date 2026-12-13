import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { apiClient, authFilesApi } from '@/services/api';
import { useNotificationStore } from '@/stores';
import type { AuthFileItem } from '@/types';
import type { FileActions } from './useAuthFilesData';
import type { AuthFileRefreshResult } from '@/services/api/authFiles';
import { getAuthFileRefreshKey } from '@/features/authFiles/manualRefresh';
import {
  isRuntimeOnlyAuthFile,
  supportsAuthFileManualRefresh,
} from '@/features/authFiles/constants';
import { usePendingKeys } from './usePendingKeys';

export function useAuthFilesRefresh({
  setFiles,
  invalidateInFlightLoads,
  filesChanged,
  loadFiles,
}: FileActions) {
  const { t } = useTranslation();
  const { showNotification, showConfirmation } = useNotificationStore();
  const [refreshResults, setRefreshResults] = useState<AuthFileRefreshResult[] | null>(null);
  const closeRefreshResults = useCallback(() => setRefreshResults(null), []);
  const { active: manualRefreshing, busy: manualBusy, reserve: reserveManual } = usePendingKeys();
  const { active: refreshing, busy: allBusy, reserve: reserveAll } = usePendingKeys();
  const {
    active: cooldownResetting,
    busy: cooldownBusy,
    reserve: reserveCooldown,
  } = usePendingKeys();
  const handleManualRefresh = useCallback(
    async (item: AuthFileItem) => {
      const name = item.name.trim();
      const provider = item.type ?? item.provider;
      const key = getAuthFileRefreshKey(item);
      const connectionRevision = apiClient.getConnectionRevision();
      if (
        !name ||
        item.disabled === true ||
        isRuntimeOnlyAuthFile(item) ||
        !supportsAuthFileManualRefresh(provider) ||
        allBusy()
      ) {
        return;
      }

      const release = reserveManual([key]);
      if (!release) return;
      try {
        await authFilesApi.requestManualRefresh(
          name,
          String(item.authIndex ?? '').trim() || undefined
        );
        if (connectionRevision !== apiClient.getConnectionRevision()) return;
        invalidateInFlightLoads();
        showNotification(t('auth_files.manual_refresh_requested', { name }), 'info');
        filesChanged([name]);
        await loadFiles({ background: true });
      } catch (err: unknown) {
        if (connectionRevision !== apiClient.getConnectionRevision()) return;
        const message = err instanceof Error ? err.message : t('notification.update_failed');
        showNotification(t('auth_files.manual_refresh_failed', { name, message }), 'error');
      } finally {
        release();
      }
    },
    [invalidateInFlightLoads, loadFiles, showNotification, t, filesChanged, allBusy, reserveManual]
  );

  const handleRefreshAllCredentials = useCallback(() => {
    if (allBusy() || manualBusy()) return;
    const connectionRevision = apiClient.getConnectionRevision();
    showConfirmation({
      title: t('auth_files.refresh_all_button'),
      message: t('auth_files.refresh_all_confirm'),
      confirmText: t('auth_files.refresh_all_button'),
      onConfirm: async () => {
        if (connectionRevision !== apiClient.getConnectionRevision() || manualBusy()) return;
        const release = reserveAll(['all']);
        if (!release) return;
        setRefreshResults(null);
        try {
          const results = await authFilesApi.requestAllManualRefresh();
          if (connectionRevision !== apiClient.getConnectionRevision()) return;
          setRefreshResults(results);
        } catch (err: unknown) {
          if (connectionRevision !== apiClient.getConnectionRevision()) return;
          const message = err instanceof Error ? err.message : t('notification.update_failed');
          showNotification(t('auth_files.refresh_all_failed', { message }), 'error');
        } finally {
          release();
          if (connectionRevision === apiClient.getConnectionRevision()) {
            // Даже после таймаута часть файлов могла обновиться.
            invalidateInFlightLoads();
            filesChanged();
            await loadFiles({ background: true });
          }
        }
      },
    });
  }, [
    invalidateInFlightLoads,
    loadFiles,
    showConfirmation,
    showNotification,
    t,
    filesChanged,
    allBusy,
    manualBusy,
    reserveAll,
  ]);

  const handleCooldownReset = useCallback(
    (item: AuthFileItem) => {
      const authIndex = String(item.authIndex ?? '').trim();
      if (!authIndex || !item.cooldownSnapshot?.records?.length || cooldownBusy(authIndex)) {
        return;
      }

      const connectionRevision = apiClient.getConnectionRevision();
      showConfirmation({
        title: t('auth_files.cooldown_reset_title'),
        message: t('auth_files.cooldown_reset_confirm', { name: item.name }),
        confirmText: t('auth_files.cooldown_reset_button'),
        variant: 'primary',
        onConfirm: async () => {
          if (connectionRevision !== apiClient.getConnectionRevision()) {
            return;
          }
          const release = reserveCooldown([authIndex]);
          if (!release) return;
          try {
            await authFilesApi.resetCooldown(authIndex);
            if (connectionRevision !== apiClient.getConnectionRevision()) return;
            invalidateInFlightLoads();
            setFiles((prev) =>
              prev.map((file) =>
                String(file.authIndex ?? '').trim() === authIndex && file.cooldownSnapshot
                  ? {
                      ...file,
                      cooldownSnapshot: {
                        ...file.cooldownSnapshot,
                        receivedAtMs: Date.now(),
                        records: [],
                      },
                    }
                  : file
              )
            );
            showNotification(
              t('auth_files.cooldown_reset_success', { name: item.name }),
              'success'
            );
            await loadFiles({ background: true });
          } catch (err: unknown) {
            if (connectionRevision !== apiClient.getConnectionRevision()) return;
            const message = err instanceof Error ? err.message : t('notification.update_failed');
            showNotification(
              t('auth_files.cooldown_reset_failed', { name: item.name, message }),
              'error'
            );
          } finally {
            release();
          }
        },
      });
    },
    [
      invalidateInFlightLoads,
      loadFiles,
      showConfirmation,
      showNotification,
      t,
      cooldownBusy,
      reserveCooldown,
      setFiles,
    ]
  );

  return {
    manualRefreshing,
    refreshingAllCredentials: !!refreshing.all,
    refreshResults,
    closeRefreshResults,
    handleRefreshAllCredentials,
    cooldownResetting,
    handleManualRefresh,
    handleCooldownReset,
  };
}
