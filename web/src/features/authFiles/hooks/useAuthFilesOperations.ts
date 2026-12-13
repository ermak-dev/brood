import { useCallback, useRef, useState, type ChangeEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { apiClient, authFilesApi } from '@/services/api';
import { useNotificationStore } from '@/stores';
import type { FileActions } from './useAuthFilesData';
import { formatFileSize } from '@/utils/format';
import { MAX_AUTH_FILE_SIZE } from '@/utils/constants';
import { downloadBlob } from '@/utils/download';
import {
  getTypeLabel,
  isProblemAuthFile,
  isRuntimeOnlyAuthFile,
  normalizeProviderKey,
} from '@/features/authFiles/constants';

type DeleteAllOptions = {
  filter: string;
  problemOnly: boolean;
  disabledOnly: boolean;
  enabledOnly: boolean;
  onResetFilterToAll: () => void;
  onResetProblemOnly: () => void;
  onResetDisabledOnly: () => void;
  onResetEnabledOnly: () => void;
};

export function deletionScope({
  filter,
  problemOnly,
  disabledOnly,
  enabledOnly,
}: Pick<DeleteAllOptions, 'filter' | 'problemOnly' | 'disabledOnly' | 'enabledOnly'>) {
  if (disabledOnly || enabledOnly) return 'filtered_result';
  if (problemOnly) return filter === 'all' ? 'problem' : 'problem_filtered';
  return filter === 'all' ? 'all' : 'filtered';
}

export function useAuthFilesOperations({
  files,
  setFiles,
  loadFiles,
  invalidateInFlightLoads,
  filesChanged,
  deselect,
  deselectAll,
}: FileActions) {
  const { t } = useTranslation();
  const { showNotification, showConfirmation } = useNotificationStore();
  const [uploading, setUploading] = useState(false);
  const [deleting, setDeleting] = useState<string | null>(null);
  const [deletingAll, setDeletingAll] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const uploadPendingRef = useRef(false);
  const handleUploadClick = useCallback(() => {
    if (uploadPendingRef.current) return;
    fileInputRef.current?.click();
  }, []);

  const handleFileChange = useCallback(
    async (event: ChangeEvent<HTMLInputElement>) => {
      const fileList = event.target.files;
      if (!fileList || fileList.length === 0) return;

      const filesToUpload = Array.from(fileList);
      const validFiles: File[] = [];
      const invalidFiles: string[] = [];
      const oversizedFiles: string[] = [];

      filesToUpload.forEach((file) => {
        if (!file.name.endsWith('.json')) {
          invalidFiles.push(file.name);
          return;
        }
        if (file.size > MAX_AUTH_FILE_SIZE) {
          oversizedFiles.push(file.name);
          return;
        }
        validFiles.push(file);
      });

      if (invalidFiles.length > 0) {
        showNotification(t('auth_files.upload_error_json'), 'error');
      }
      if (oversizedFiles.length > 0) {
        showNotification(
          t('auth_files.upload_error_size', { maxSize: formatFileSize(MAX_AUTH_FILE_SIZE) }),
          'error'
        );
      }

      if (validFiles.length === 0 || uploadPendingRef.current) {
        event.target.value = '';
        return;
      }

      const revision = apiClient.getConnectionRevision();
      uploadPendingRef.current = true;
      setUploading(true);
      try {
        const result = await authFilesApi.uploadFiles(validFiles);
        if (revision !== apiClient.getConnectionRevision()) return;
        const successCount = result.uploaded;

        if (successCount > 0) {
          const suffix = validFiles.length > 1 ? ` (${successCount}/${validFiles.length})` : '';
          showNotification(
            `${t('auth_files.upload_success')}${suffix}`,
            result.failed.length ? 'warning' : 'success'
          );
          filesChanged(result.files.length > 0 ? result.files : undefined);
          await loadFiles({ background: true });
        }

        if (revision === apiClient.getConnectionRevision() && result.failed.length > 0) {
          const details = result.failed.map((item) => `${item.name}: ${item.error}`).join('; ');
          showNotification(`${t('notification.upload_failed')}: ${details}`, 'error');
        }
      } catch (err: unknown) {
        if (revision !== apiClient.getConnectionRevision()) return;
        const errorMessage = err instanceof Error ? err.message : 'Unknown error';
        showNotification(`${t('notification.upload_failed')}: ${errorMessage}`, 'error');
      } finally {
        uploadPendingRef.current = false;
        setUploading(false);
        event.target.value = '';
      }
    },
    [filesChanged, loadFiles, showNotification, t]
  );

  const confirmDelete = useCallback(
    (
      title: string,
      message: string,
      names: string[],
      mode: 'single' | 'batch' | DeleteAllOptions
    ) => {
      const revision = apiClient.getConnectionRevision();
      const current = () => revision === apiClient.getConnectionRevision();
      showConfirmation({
        title,
        message,
        variant: 'danger',
        confirmText: t('common.confirm'),
        onConfirm: async () => {
          if (!current()) return;
          const single = mode === 'single';
          const filters = typeof mode === 'object' ? mode : undefined;
          const scope = filters && deletionScope(filters);
          const type =
            filters && filters.filter !== 'all'
              ? getTypeLabel(t, filters.filter)
              : t('auth_files.filter_all');
          if (single) setDeleting(names[0]);
          if (filters) setDeletingAll(true);
          try {
            if (scope === 'all') {
              await authFilesApi.deleteAll();
              if (!current()) return;
              invalidateInFlightLoads();
              setFiles((prev) => prev.filter(isRuntimeOnlyAuthFile));
              deselectAll();
              filesChanged();
              showNotification(t('auth_files.delete_all_success'), 'success');
              return;
            }
            if (!names.length)
              return showNotification(t(`auth_files.delete_${scope}_none`, { type }), 'info');
            const result = await authFilesApi.deleteFiles(names);
            if (!current()) return;
            const success = result.deleted;
            const failed = result.failed.length;
            const deleted = new Set(
              (single && !result.files.length && !failed ? names : result.files)
                .map((name) => name.trim())
                .filter(Boolean)
            );
            if (deleted.size) {
              invalidateInFlightLoads();
              setFiles((prev) => prev.filter((file) => !deleted.has(file.name)));
              deselect([...deleted]);
              filesChanged([...deleted]);
            }
            if (failed)
              showNotification(
                t(`auth_files.delete_${scope ?? 'filtered'}_partial`, { type, success, failed }),
                'warning'
              );
            else if (scope)
              showNotification(
                t(`auth_files.delete_${scope}_success`, { type, count: success }),
                'success'
              );
            else if (single) showNotification(t('auth_files.delete_success'), 'success');
            else showNotification(`${t('auth_files.delete_all_success')} (${success})`, 'success');
            if (filters) {
              if (filters.filter !== 'all') filters.onResetFilterToAll();
              if (filters.problemOnly) filters.onResetProblemOnly();
              if (filters.disabledOnly) filters.onResetDisabledOnly();
              if (filters.enabledOnly) filters.onResetEnabledOnly();
            }
          } catch (err) {
            if (current())
              showNotification(
                `${t('notification.delete_failed')}: ${err instanceof Error ? err.message : ''}`,
                'error'
              );
          } finally {
            if (single) setDeleting(null);
            if (filters) setDeletingAll(false);
          }
        },
      });
    },
    [
      setFiles,
      filesChanged,
      invalidateInFlightLoads,
      deselect,
      deselectAll,
      showConfirmation,
      showNotification,
      t,
    ]
  );

  const handleDelete = useCallback(
    (name: string) =>
      confirmDelete(
        t('auth_files.delete_title', { defaultValue: 'Delete File' }),
        `${t('auth_files.delete_confirm')} "${name}" ?`,
        [name],
        'single'
      ),
    [confirmDelete, t]
  );
  const handleDeleteAll = useCallback(
    (options: DeleteAllOptions) => {
      const { filter, problemOnly, disabledOnly, enabledOnly } = options;
      const scope = deletionScope(options);
      const names =
        scope === 'all'
          ? []
          : files
              .filter((file) => {
                if (isRuntimeOnlyAuthFile(file)) return false;
                if (
                  filter !== 'all' &&
                  normalizeProviderKey(String(file.type ?? file.provider ?? '')) !== filter
                )
                  return false;
                if (problemOnly && !isProblemAuthFile(file)) return false;
                if (disabledOnly && file.disabled !== true) return false;
                if (enabledOnly && file.disabled === true) return false;
                return true;
              })
              .map((file) => file.name);
      confirmDelete(
        t('auth_files.delete_all_title', { defaultValue: 'Delete All Files' }),
        t(`auth_files.delete_${scope}_confirm`, { type: getTypeLabel(t, filter) }),
        names,
        options
      );
    },
    [confirmDelete, files, t]
  );
  const batchDelete = useCallback(
    (names: string[]) => {
      const unique = [...new Set(names)];
      if (unique.length)
        confirmDelete(
          t('auth_files.batch_delete_title'),
          t('auth_files.batch_delete_confirm', { count: unique.length }),
          unique,
          'batch'
        );
    },
    [confirmDelete, t]
  );

  const download = useCallback(
    async (target: string | string[]) => {
      const revision = apiClient.getConnectionRevision();
      const names = new Set(typeof target === 'string' ? [target] : target);
      if (!names.size) return;
      let failed = 0;
      for (const name of names) {
        try {
          const blob = await authFilesApi.download(name);
          if (revision !== apiClient.getConnectionRevision()) return;
          downloadBlob({ filename: name, blob });
        } catch (err) {
          if (revision !== apiClient.getConnectionRevision()) return;
          if (typeof target === 'string') {
            showNotification(
              `${t('notification.download_failed')}: ${err instanceof Error ? err.message : ''}`,
              'error'
            );
            return;
          }
          failed++;
        }
      }
      if (typeof target === 'string')
        return showNotification(t('auth_files.download_success'), 'success');
      if (failed)
        showNotification(
          t('auth_files.batch_download_partial', { success: names.size - failed, failed }),
          'warning'
        );
      else
        showNotification(t('auth_files.batch_download_success', { count: names.size }), 'success');
      deselectAll();
    },
    [deselectAll, showNotification, t]
  );

  return {
    uploading,
    deleting,
    deletingAll,
    fileInputRef,
    handleUploadClick,
    handleFileChange,
    handleDelete,
    handleDeleteAll,
    batchDelete,
    handleDownload: download,
    batchDownload: download,
  };
}
