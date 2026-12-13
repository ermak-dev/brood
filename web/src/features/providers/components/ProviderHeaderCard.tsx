import { useTranslation } from 'react-i18next';
import { IconLoader2, IconPlus, IconRefreshCw } from '@/components/ui/icons';
import { PageHeader } from '@/components/ui/PageHeader';
import styles from '@/components/ui/PageHeader.module.scss';

interface ProviderHeaderCardProps {
  totalActive: number;
  totalResources: number;
  providerFamilies: number;
  updatedAtLabel: string;
  isFetching?: boolean;
  isNewDisabled?: boolean;
  onRefresh: () => void;
  onNew: () => void;
}

export function ProviderHeaderCard({
  totalActive,
  totalResources,
  providerFamilies,
  updatedAtLabel,
  isFetching = false,
  isNewDisabled = false,
  onRefresh,
  onNew,
}: ProviderHeaderCardProps) {
  const { t } = useTranslation();

  return (
    <PageHeader
      title={t('providersPage.header.title')}
      meta={[
        t('providersPage.header.activeResources', { active: totalActive, total: totalResources }),
        t('providersPage.header.providerFamilies', { count: providerFamilies }),
        t('providersPage.header.updatedAt', { time: updatedAtLabel }),
      ]}
      actions={
        <>
          <button
            type="button"
            className={styles.ghostAction}
            onClick={onRefresh}
            disabled={isFetching}
          >
            {isFetching ? (
              <IconLoader2 className={styles.spinning} size={16} />
            ) : (
              <IconRefreshCw size={16} />
            )}
            {t(isFetching ? 'providersPage.actions.syncing' : 'providersPage.actions.refresh')}
          </button>
          <button
            type="button"
            className={styles.primaryAction}
            onClick={onNew}
            disabled={isNewDisabled}
          >
            <IconPlus size={16} />
            {t('providersPage.actions.new')}
          </button>
        </>
      }
    />
  );
}
