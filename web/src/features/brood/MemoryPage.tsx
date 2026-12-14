import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Navigate, useSearchParams } from 'react-router-dom';
import { Button } from '@/components/ui/Button';
import { IconBookOpen } from '@/components/ui/icons';
import { Select } from '@/components/ui/Select';
import { accessApi } from '@/services/brood/access';
import { memoryApi, type MemoryEntry, type Revision } from '@/services/brood/memory';
import { useResource } from './hooks';
import { CheckForm, EntryForm } from './MemoryForms';
import { ConfirmDialog, Field, type Confirmation } from './table/dialogs';
import { PanelSection } from './table/EntityPanel';
import { RelativeTime, Truncate } from './table/format';
import { useDialog } from './table/formState';
import { TablePage, type Column } from './table/TablePage';
import { StatusBadge } from './ui';
import styles from './table/table.module.scss';
import memory from './MemoryPage.module.scss';

const SORT = { column: 'updated', desc: true };
const state = (entry: MemoryEntry) => (entry.archived ? 'archived' : 'active');

function History({
  swarm,
  entry,
  refresh,
}: {
  swarm: string;
  entry: MemoryEntry;
  refresh: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const form = useDialog<{ action: 'edit' | 'check'; revision: Revision }>();
  const [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  const [selected, setSelected] = useState<number>();
  const version = selected ?? entry.version;
  const { name } = entry;
  const load = useCallback(() => memoryApi.get(swarm, name, version), [swarm, name, version]);
  const { data, error, loading, refresh: reload } = useResource(load);
  const archive = t(entry.archived ? 'brood.memory.restore' : 'brood.memory.archive');
  const latest = version === entry.version;
  const updated = () => {
    setSelected(undefined);
    return refresh();
  };
  return (
    <>
      <Field label={t('brood.memory.version')} hint={t('brood.memory.version_hint')}>
        {(id) => (
          <Select
            id={id}
            value={String(version)}
            options={Array.from({ length: entry.version }, (_, i) => ({
              value: String(entry.version - i),
              label: i
                ? String(entry.version - i)
                : t('brood.memory.latest', { version: entry.version }),
            }))}
            onChange={(value) =>
              setSelected(Number(value) === entry.version ? undefined : Number(value))
            }
          />
        )}
      </Field>
      {loading && <span role="status">{t('common.loading')}</span>}
      {error && (
        <div role="alert" className={styles.failure}>
          {error}{' '}
          <Button size="sm" variant="secondary" onClick={reload}>
            {t('brood.table.retry')}
          </Button>
        </div>
      )}
      {data && (
        <>
          <div className={styles.panelGroup}>
            <div className={styles.statusLine}>
              <strong>{data.author}</strong>
              <RelativeTime value={data.created_at} />
              {data.archived && (
                <StatusBadge tone="neutral">{t('brood.memory.archived')}</StatusBadge>
              )}
            </div>
            <p className={memory.text}>{data.body}</p>
            {latest && (
              <div className={styles.fieldTools}>
                {!data.archived && (
                  <Button size="sm" onClick={() => form.show({ action: 'edit', revision: data })}>
                    {t('common.edit')}
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() =>
                    setConfirmation({
                      title: archive,
                      message: t('brood.memory.archive_hint', { name }),
                      confirmLabel: archive,
                      action: async () => {
                        await memoryApi.put(swarm, name, data.body, data.version, !data.archived);
                        await updated();
                      },
                    })
                  }
                >
                  {archive}
                </Button>
              </div>
            )}
          </div>
          <PanelSection title={t('brood.memory.checks', { version })}>
            <p className={styles.fieldHint}>{t('brood.memory.checks_hint')}</p>
            {!data.checks?.length && (
              <span className={styles.muted}>{t('brood.memory.no_checks')}</span>
            )}
            {data.checks?.map((item, index) => (
              <article key={index} className={memory.report}>
                <div className={styles.statusLine}>
                  <StatusBadge tone={item.outcome === 'contradicted' ? 'problem' : 'neutral'}>
                    {t(`brood.memory.${item.outcome}`)}
                  </StatusBadge>
                  <span>{t(`brood.memory.${item.source}`, { name: item.author })}</span>
                  <RelativeTime value={item.created_at} />
                </div>
                <strong>{item.method}</strong>
                <p className={memory.text}>{item.evidence}</p>
              </article>
            ))}
            <div className={styles.fieldTools}>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => form.show({ action: 'check', revision: data })}
              >
                {t('brood.memory.check')}
              </Button>
            </div>
          </PanelSection>
        </>
      )}
      {form.mount((dialog, { action, revision }) =>
        action === 'edit' ? (
          <EntryForm {...dialog} swarm={swarm} revision={revision} after={updated} />
        ) : (
          <CheckForm {...dialog} swarm={swarm} revision={revision} after={reload} />
        )
      )}
      <ConfirmDialog request={confirmation} close={() => setConfirmation(null)} />
    </>
  );
}

export function MemoryPage() {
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
  const load = useCallback(async () => (swarm ? memoryApi.list(swarm) : []), [swarm]);
  const entries = useResource(load);
  if (!params.has('swarm') && options.length === 1) {
    const next = new URLSearchParams(params);
    next.set('swarm', options[0].value);
    return <Navigate to={{ search: next.toString() }} replace />;
  }
  const columns: Column<MemoryEntry>[] = [
    {
      id: 'name',
      header: t('brood.name'),
      primary: true,
      cell: (row) => <Truncate text={row.name} />,
      text: (row) => row.name,
      sort: (row) => row.name,
    },
    {
      id: 'version',
      header: t('brood.memory.version'),
      numeric: true,
      cell: (row) => row.version,
      sort: (row) => row.version,
    },
    {
      id: 'author',
      header: t('brood.memory.author'),
      cell: (row) => row.author,
      text: (row) => row.author,
      sort: (row) => row.author,
    },
    {
      id: 'updated',
      header: t('brood.memory.updated'),
      cell: (row) => <RelativeTime value={row.created_at} />,
      sort: (row) => Date.parse(row.created_at),
    },
    {
      id: 'state',
      header: t('common.status'),
      cell: (row) => t(`brood.memory.${state(row)}`),
      sort: state,
    },
  ];
  return (
    <TablePage
      key={swarm}
      title={t('nav.memory')}
      icon={IconBookOpen}
      description={t('brood.memory.description')}
      scope={
        <div className={styles.filters}>
          <label htmlFor="memory-swarm">{t('brood.agents.swarm')}</label>
          <Select
            id="memory-swarm"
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
        selected
          ? {
              label: t('brood.memory.create'),
              sheet: (dialog) => <EntryForm {...dialog} swarm={swarm} after={entries.refresh} />,
            }
          : undefined
      }
      resource={swarms.loading || swarms.error ? { ...swarms, data: null } : entries}
      rowKey={(row) => row.name}
      rowName={(row) => row.name}
      columns={columns}
      filters={[
        {
          param: 'state',
          label: t('common.status'),
          all: t('brood.agents.all_states'),
          value: state,
          options: ['active', 'archived'].map((value) => ({
            value,
            label: t(`brood.memory.${value}`),
          })),
        },
      ]}
      defaultSort={SORT}
      empty={
        swarm
          ? t('brood.memory.empty')
          : t(options.length ? 'brood.agents.choose_swarm' : 'brood.agents.no_swarms')
      }
      panel={(row) => ({
        icon: IconBookOpen,
        title: row.name,
        status: selected?.label,
        groups: [],
        details: <History key={row.name} swarm={swarm} entry={row} refresh={entries.refresh} />,
      })}
    />
  );
}
