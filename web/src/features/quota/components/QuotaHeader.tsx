import { useTranslation } from 'react-i18next';
import { IconRefreshCw } from '@/components/ui/icons';
import { useCountUp } from '@/hooks/motion';
import { PageHeader } from '@/components/ui/PageHeader';
import styles from '@/components/ui/PageHeader.module.scss';

export type QuotaHeaderProps = {
  totalCount: number;
  loadedCount: number;
  attentionCount: number;
  refreshing: boolean;
  disableControls: boolean;
  onRefreshAll: () => void;
};

/**
 * 额度页头部：标题领衔 + ▍mono 遥测 meta 行 + 墨色药丸「刷新全部」。
 * 与凭证库头部同语汇（无 eyebrow —— ▍游标挂在 meta 行开头）。
 *
 * 入场：三处 `data-reveal` 交给页面壳的 useRevealGroup 统一编排
 * （标题 0ms → meta 70ms → 动作 140ms → tabs 210ms）。
 */
export function QuotaHeader(props: QuotaHeaderProps) {
  const { totalCount, loadedCount, attentionCount, refreshing, disableControls, onRefreshAll } =
    props;
  const { t } = useTranslation();
  // 批量结果陆续落地时，「已加载」是页面上唯一滚动的数字
  const displayLoadedCount = useCountUp(loadedCount);

  return (
    <PageHeader
      title={t('quota_management.title')}
      meta={[
        t('quota_management.meta_credentials', { count: totalCount }),
        <span key="loaded" className={loadedCount > 0 ? styles.metaGood : styles.metaMuted}>
          {t('quota_management.meta_loaded', { count: displayLoadedCount })}
        </span>,
        attentionCount > 0 && (
          <span key="attention" className={styles.metaProblem}>
            {t('quota_management.meta_attention', { count: attentionCount })}
          </span>
        ),
      ]}
      actions={
        <>
          <button
            type="button"
            className={styles.primaryAction}
            onClick={onRefreshAll}
            disabled={disableControls || refreshing}
          >
            <IconRefreshCw size={14} className={refreshing ? styles.spinning : undefined} />
            {t('quota_management.refresh_all_credentials')}
          </button>
        </>
      }
    />
  );
}
