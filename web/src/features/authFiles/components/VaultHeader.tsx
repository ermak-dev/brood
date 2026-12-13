import { useTranslation } from 'react-i18next';
import { LoadingSpinner } from '@/components/ui/LoadingSpinner';
import { IconRefreshCw, IconUpload } from '@/components/ui/icons';
import { useRevealGroup } from '@/hooks/motion';
import { PageHeader } from '@/components/ui/PageHeader';
import styles from '@/components/ui/PageHeader.module.scss';

export type VaultHeaderProps = {
  totalCount: number;
  activeCount: number;
  problemCount: number;
  loading: boolean;
  refreshing: boolean;
  uploading: boolean;
  disableControls: boolean;
  onUpload: () => void;
  onRefresh: () => void;
  refreshingCredentials?: boolean;
  credentialRefreshDisabled?: boolean;
  onRefreshCredentials?: () => void;
};

/**
 * 凭证库头部：eyebrow（▍游标前缀）+ 标题 + mono 遥测 meta 行 + 动作区。
 * meta 行同时承载 VaultPulse 的文字等价信息（谱条本身 aria-hidden）。
 */
export function VaultHeader(props: VaultHeaderProps) {
  const {
    totalCount,
    activeCount,
    problemCount,
    loading,
    refreshing,
    uploading,
    disableControls,
    onUpload,
    onRefresh,
    refreshingCredentials = false,
    credentialRefreshDisabled = false,
    onRefreshCredentials,
  } = props;
  const { t } = useTranslation();
  const revealRef = useRevealGroup<HTMLElement>();

  return (
    <PageHeader
      ref={revealRef}
      title={t('auth_files.title')}
      meta={[
        t('auth_files.meta_total', { count: totalCount }),
        <span key="active" className={activeCount > 0 ? styles.metaGood : styles.metaMuted}>
          {t('auth_files.meta_active', { count: activeCount })}
        </span>,
        problemCount > 0 && (
          <span key="problem" className={styles.metaProblem}>
            {t('auth_files.meta_problem', { count: problemCount })}
          </span>
        ),
      ]}
      actions={
        <>
          {onRefreshCredentials && (
            <button
              type="button"
              className={styles.ghostAction}
              onClick={onRefreshCredentials}
              disabled={
                disableControls || loading || refreshingCredentials || credentialRefreshDisabled
              }
            >
              {refreshingCredentials ? <LoadingSpinner size={14} /> : <IconRefreshCw size={14} />}
              {t('auth_files.refresh_all_button')}
            </button>
          )}
          <button
            type="button"
            className={styles.ghostAction}
            onClick={onRefresh}
            disabled={loading || refreshing}
          >
            <IconRefreshCw size={14} className={refreshing ? styles.spinning : undefined} />
            {t('common.refresh')}
          </button>
          <button
            type="button"
            className={styles.primaryAction}
            onClick={onUpload}
            disabled={disableControls || uploading}
          >
            {uploading ? <LoadingSpinner size={14} /> : <IconUpload size={15} />}
            {t('auth_files.upload_button')}
          </button>
        </>
      }
    />
  );
}
