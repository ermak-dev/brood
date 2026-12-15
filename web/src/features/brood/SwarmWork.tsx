import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { assignmentsApi } from '@/services/brood/assignments';
import { assignmentName } from './assignments';
import { useResource } from './hooks';
import { PanelSection } from './table/EntityPanel';
import styles from './table/table.module.scss';

export function SwarmWork({ swarm }: { swarm: string }) {
  const { t } = useTranslation();
  const load = useCallback(() => assignmentsApi.list(swarm, true), [swarm]);
  const { data, loading, error } = useResource(load);
  const query = new URLSearchParams({ swarm });
  return (
    <PanelSection title={t('brood.assignments.active')}>
      {loading && <span role="status">{t('common.loading')}</span>}
      {error && <span role="alert">{error}</span>}
      {data?.length === 0 && (
        <span className={styles.muted}>{t('brood.assignments.none_active')}</span>
      )}
      {data?.map((row) => (
        <div key={row.number} className={styles.statusLine}>
          <Link to={`/assignments?${query}&open=${row.number}`}>{assignmentName(row)}</Link>
          <span>
            {row.assignee} · {t(`brood.assignments.${row.state}`)}
          </span>
        </div>
      ))}
      <div className={styles.fieldTools}>
        <Link to={`/assignments?${query}`}>{t('nav.assignments')}</Link>
        <Link to={`/inbox?${query}`}>{t('nav.inbox')}</Link>
        <Link to={`/memory?${query}`}>{t('nav.memory')}</Link>
      </div>
    </PanelSection>
  );
}
