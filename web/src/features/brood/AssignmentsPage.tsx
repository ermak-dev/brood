import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useSearchParams } from 'react-router-dom';
import { IconCheckCircle2, IconX } from '@/components/ui/icons';
import { Select } from '@/components/ui/Select';
import { accessApi } from '@/services/brood/access';
import { assignmentsApi, states, type Assignment } from '@/services/brood/assignments';
import { AssignmentForm } from './AssignmentForm';
import { active, assignmentName } from './assignments';
import { useResource } from './hooks';
import { PanelSection } from './table/EntityPanel';
import { RelativeTime, Truncate } from './table/format';
import { TablePage } from './table/TablePage';
import { StatusBadge } from './ui';
import memory from './MemoryPage.module.scss';
import styles from './table/table.module.scss';

export function AssignmentsPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const swarms = useResource(accessApi.swarms);
  const options = (swarms.data ?? []).map(({ id, name, project_name }) => ({
    value: id,
    label: `${project_name}/${name}`,
  }));
  const requested = params.get('swarm') ?? '';
  const selected = options.find((option) => option.value === requested);
  const swarm = selected ? requested : '';
  const load = useCallback(async () => (swarm ? assignmentsApi.list(swarm) : []), [swarm]);
  const history = useResource(load);
  if (!params.has('swarm') && options.length === 1) {
    const next = new URLSearchParams(params);
    next.set('swarm', options[0].value);
    return <Navigate to={{ search: next.toString() }} replace />;
  }
  const badge = (row: Assignment) => (
    <StatusBadge
      tone={row.state === 'blocked' ? 'attention' : active(row) ? 'progress' : 'neutral'}
    >
      {t(`brood.assignments.${row.state}`)}
    </StatusBadge>
  );
  return (
    <TablePage<Assignment>
      key={swarm}
      title={t('nav.assignments')}
      icon={IconCheckCircle2}
      description={t('brood.assignments.description')}
      scope={
        <div className={styles.filters}>
          <label htmlFor="assignment-swarm">{t('brood.agents.swarm')}</label>
          <Select
            id="assignment-swarm"
            className={styles.filterSelect}
            value={swarm}
            options={options}
            disabled={!options.length}
            placeholder={t('brood.agents.choose_swarm')}
            onChange={(value) => setParams({ swarm: value }, { replace: true })}
          />
        </div>
      }
      create={
        selected && history.data
          ? {
              label: t('brood.assignments.create'),
              sheet: (dialog) => (
                <AssignmentForm
                  {...dialog}
                  swarm={swarm}
                  label={selected.label}
                  rows={history.data ?? []}
                  after={history.refresh}
                />
              ),
            }
          : undefined
      }
      resource={swarms.loading || swarms.error ? { ...swarms, data: null } : history}
      rowKey={(row) => String(row.number)}
      rowName={assignmentName}
      columns={[
        {
          id: 'subject',
          header: t('brood.assignments.subject'),
          primary: true,
          cell: (row) => <Truncate text={assignmentName(row)} />,
          text: (row) => `${assignmentName(row)} ${row.body} ${row.result}`,
          sort: (row) => row.number,
        },
        {
          id: 'assignee',
          header: t('brood.assignments.assignee'),
          cell: (row) => row.assignee,
          text: (row) => row.assignee,
          sort: (row) => row.assignee,
        },
        {
          id: 'author',
          header: t('brood.memory.author'),
          cell: (row) => row.author,
          text: (row) => row.author,
          sort: (row) => row.author,
        },
        { id: 'state', header: t('common.status'), cell: badge, sort: (row) => row.state },
        {
          id: 'updated',
          header: t('brood.memory.updated'),
          cell: (row) => <RelativeTime value={row.updated_at} />,
          sort: (row) => Date.parse(row.updated_at),
        },
      ]}
      filters={[
        {
          param: 'state',
          label: t('common.status'),
          all: t('brood.agents.all_states'),
          value: (row) => row.state,
          options: states.map((value) => ({ value, label: t(`brood.assignments.${value}`) })),
        },
      ]}
      defaultSort={{ column: 'subject', desc: true }}
      empty={
        swarm
          ? t('brood.assignments.empty')
          : t(options.length ? 'brood.agents.choose_swarm' : 'brood.agents.no_swarms')
      }
      panel={(row) => {
        const parent = history.data?.find((item) => item.number === row.parent);
        return {
          icon: IconCheckCircle2,
          title: assignmentName(row),
          badge: badge(row),
          status: (
            <div className={styles.statusLine}>
              {selected?.label}
              <span>
                {row.author} → {row.assignee}
              </span>
              <RelativeTime value={row.created_at} />
            </div>
          ),
          groups: active(row)
            ? [
                {
                  id: 'cancel',
                  danger: true,
                  label: t('brood.panel.danger'),
                  actions: [
                    {
                      id: 'cancel',
                      label: t('brood.assignments.cancel'),
                      description: t('brood.assignments.cancel_hint'),
                      icon: IconX,
                      tone: 'danger',
                      confirm: t('brood.assignments.confirm', { name: assignmentName(row) }),
                      run: () => assignmentsApi.cancel(swarm, row.number),
                    },
                  ],
                },
              ]
            : [],
          details: (
            <>
              {parent && (
                <PanelSection title={t('brood.assignments.parent')}>
                  <Link to={`?${new URLSearchParams({ swarm, open: String(parent.number) })}`}>
                    {assignmentName(parent)}
                  </Link>
                </PanelSection>
              )}
              {row.body && (
                <PanelSection title={t('brood.assignments.body')}>
                  <p className={memory.text}>{row.body}</p>
                </PanelSection>
              )}
              <PanelSection title={t('brood.memory.updated')}>
                <RelativeTime value={row.updated_at} />
              </PanelSection>
              {row.result && (
                <PanelSection
                  title={t(
                    row.state === 'blocked'
                      ? 'brood.assignments.reason'
                      : 'brood.assignments.result'
                  )}
                >
                  <p className={memory.text}>{row.result}</p>
                </PanelSection>
              )}
              {row.artifact_version_id && (
                <PanelSection title={t('brood.assignments.version')}>
                  <a
                    href={`/artifacts/${encodeURIComponent(swarm)}/${encodeURIComponent(row.artifact_version_id)}`}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    {t('brood.inbox.version')}
                  </a>
                </PanelSection>
              )}
            </>
          ),
        };
      }}
    />
  );
}
