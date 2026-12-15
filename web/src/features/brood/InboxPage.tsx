import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { IconCheck, IconInbox } from '@/components/ui/icons';
import { accessApi } from '@/services/brood/access';
import { inboxApi, type InboxMessage } from '@/services/brood/inbox';
import { useResource } from './hooks';
import { Field, FormSheet } from './table/dialogs';
import { useDialog, useForm } from './table/formState';
import { RelativeTime, Truncate } from './table/format';
import { SummaryChip, TablePage } from './table/TablePage';
import { StatusBadge } from './ui';
import styles from './table/table.module.scss';
import memory from './MemoryPage.module.scss';

const scope = (row: InboxMessage) => `${row.project}/${row.swarm}`;
const state = (row: InboxMessage) => (row.read ? 'read' : 'unread');

function Reply({ data, ...dialog }: { data: InboxMessage; open: boolean; close: () => void }) {
  const { t } = useTranslation();
  const form = useForm({ message: '' }, ({ message }) => ({
    message: message.trim() ? undefined : t('brood.form.required'),
  }));
  const { error: validation, ...field } = form.field('message');
  return (
    <FormSheet
      {...dialog}
      title={t('brood.inbox.reply')}
      description={`${scope(data)} / ${data.agent}`}
      submitLabel={t('brood.inbox.reply')}
      dirty={form.dirty}
      check={form.check}
      submit={() => inboxApi.reply(data.id, form.values.message)}
      success={(outcome) =>
        t(outcome === 'queued' ? 'brood.inbox.queued' : 'brood.inbox.delivered')
      }
    >
      <Field
        label={t('brood.inbox.message')}
        hint={t('brood.inbox.reply_hint')}
        required
        error={validation}
      >
        {(input) => <textarea id={input} className={`form-input ${styles.textarea}`} {...field} />}
      </Field>
    </FormSheet>
  );
}

function Message({ id }: { id: number }) {
  const { t } = useTranslation();
  const load = useCallback(() => inboxApi.get(id), [id]);
  const { data, error, refresh } = useResource(load);
  const reply = useDialog();
  if (error)
    return (
      <div role="alert" className={styles.failure}>
        {error} <Button onClick={refresh}>{t('brood.table.retry')}</Button>
      </div>
    );
  if (!data) return <span role="status">{t('common.loading')}</span>;
  return (
    <div className={styles.panelGroup}>
      <p className={memory.text}>{data.message}</p>
      {data.artifact_url && (
        <a href={data.artifact_url} target="_blank" rel="noopener noreferrer">
          {t('brood.inbox.version')}
        </a>
      )}
      <div className={styles.fieldTools}>
        <Button onClick={() => reply.show(null)}>{t('brood.inbox.reply')}</Button>
      </div>
      {reply.mount((dialog) => (
        <Reply {...dialog} data={data} />
      ))}
    </div>
  );
}

export function InboxPage() {
  const { t } = useTranslation();
  const messages = useResource(inboxApi.list);
  const available = useResource(accessApi.swarms);
  const swarms = new Map(available.data?.map((row) => [row.id, `${row.project_name}/${row.name}`]));
  for (const row of messages.data ?? []) swarms.set(row.swarm_id, scope(row));
  const badge = (row: InboxMessage) => (
    <StatusBadge tone={row.read ? 'neutral' : 'attention'}>
      {t(`brood.inbox.${state(row)}`)}
    </StatusBadge>
  );
  return (
    <TablePage<InboxMessage>
      title={t('nav.inbox')}
      icon={IconInbox}
      description={t('brood.inbox.description')}
      resource={messages}
      rowKey={(row) => String(row.id)}
      rowName={(row) => `${scope(row)} / ${row.agent}`}
      columns={[
        {
          id: 'message',
          header: t('brood.inbox.message'),
          primary: true,
          cell: (row) => <Truncate text={row.message} />,
          text: (row) => row.message,
        },
        {
          id: 'agent',
          header: t('brood.inbox.agent'),
          cell: (row) => row.agent,
          text: (row) => row.agent,
          sort: (row) => row.agent,
        },
        { id: 'swarm', header: t('brood.agents.swarm'), cell: scope, text: scope, sort: scope },
        { id: 'state', header: t('common.status'), cell: badge, sort: state },
        {
          id: 'created',
          header: t('brood.swarms.created_at'),
          cell: (row) => <RelativeTime value={row.created_at} />,
          sort: (row) => row.id,
        },
      ]}
      defaultSort={{ column: 'created', desc: true }}
      empty={t('brood.inbox.empty')}
      filters={[
        {
          param: 'swarm',
          label: t('brood.agents.swarm'),
          all: t('brood.agents.all_swarms'),
          options: Array.from(swarms, ([value, label]) => ({ value, label })),
          value: (row) => row.swarm_id,
        },
        {
          param: 'state',
          label: t('common.status'),
          all: t('brood.agents.all_states'),
          facet: true,
          value: state,
          options: ['unread', 'read'].map((value) => ({ value, label: t(`brood.inbox.${value}`) })),
        },
      ]}
      summary={(rows) => (
        <SummaryChip
          param="state"
          value="unread"
          label={t('brood.inbox.unread')}
          icon={IconInbox}
          tone="attention"
          count={rows.filter((row) => !row.read).length}
        />
      )}
      panel={(row) => ({
        icon: IconInbox,
        title: row.agent,
        badge: badge(row),
        status: (
          <div className={styles.statusLine}>
            {scope(row)} <RelativeTime value={row.created_at} />
          </div>
        ),
        groups: row.read
          ? []
          : [
              {
                id: 'read',
                label: t('brood.panel.actions'),
                actions: [
                  {
                    id: 'read',
                    icon: IconCheck,
                    label: t('brood.inbox.mark'),
                    description: t('brood.inbox.mark_hint'),
                    run: () => inboxApi.read(row.id),
                  },
                ],
              },
            ],
        details: <Message key={row.id} id={row.id} />,
      })}
    />
  );
}
