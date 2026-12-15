import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/components/ui/Input';
import { Select } from '@/components/ui/Select';
import { agentsApi } from '@/services/brood/agents';
import { assignmentsApi, type Assignment } from '@/services/brood/assignments';
import { active, assignmentName, availableAgents } from './assignments';
import { useResource } from './hooks';
import { Field, FormSheet } from './table/dialogs';
import { useForm } from './table/formState';
import styles from './table/table.module.scss';

export function AssignmentForm({
  swarm,
  rows,
  label,
  ...dialog
}: {
  swarm: string;
  rows: Assignment[];
  label: string;
  open: boolean;
  close: () => void;
  after: () => unknown;
}) {
  const { t } = useTranslation();
  const agents = useResource(agentsApi.list);
  const names = availableAgents(swarm, agents.data ?? [], rows);
  // Обновление списка не должно молча сменить исполнителя уже набранного поручения.
  const [initial, setInitial] = useState('');
  if (!initial && names.length) setInitial(names[0]);
  const parents = rows.filter(active);
  const limit = (text: string, limit: number) =>
    new TextEncoder().encode(text).length > limit ? t('brood.memory.limit', { limit }) : undefined;
  const required = t('brood.form.required');
  const form = useForm(
    { to: '', subject: '', body: '', parent: '' },
    ({ to, subject, body, parent }) => ({
      to: names.includes(to || initial) ? undefined : required,
      subject: subject.trim() ? limit(subject, 160) : required,
      body: limit(body, 4096),
      parent:
        parent && !parents.some((row) => String(row.number) === parent)
          ? t('brood.assignments.parent_hint')
          : undefined,
    })
  );
  const { subject, body, parent } = form.values;
  const to = form.values.to || initial;
  const { error, ...field } = form.field('body');
  return (
    <FormSheet
      {...dialog}
      title={t('brood.assignments.create')}
      description={label}
      submitLabel={t('brood.assignments.create')}
      dirty={form.dirty}
      check={form.check}
      submit={() =>
        assignmentsApi.assign(swarm, {
          to,
          subject,
          ...(body.trim() && { body }),
          ...(parent && { parent: Number(parent) }),
        })
      }
      success={(result) => result.text}
    >
      <Field
        label={t('brood.assignments.assignee')}
        required
        hint={t('brood.assignments.assignee_hint')}
        error={
          agents.error ||
          (!agents.loading && !names.length ? t('brood.assignments.no_agents') : form.error('to'))
        }
      >
        {(id) => (
          <Select
            id={id}
            value={to}
            disabled={!names.length}
            placeholder={agents.loading ? t('common.loading') : t('brood.assignments.no_agents')}
            options={names.map((value) => ({ value, label: value }))}
            onChange={(value) => form.set('to', value)}
          />
        )}
      </Field>
      <Input
        label={t('brood.assignments.subject')}
        required
        hint={t('brood.assignments.subject_hint')}
        {...form.field('subject')}
      />
      <Field
        label={t('brood.assignments.body')}
        hint={t('brood.assignments.body_hint')}
        error={error}
      >
        {(id) => (
          <textarea
            id={id}
            className={`form-input ${styles.textarea}`}
            aria-invalid={Boolean(error)}
            {...field}
          />
        )}
      </Field>
      <Field
        label={t('brood.assignments.parent')}
        hint={t('brood.assignments.parent_hint')}
        error={form.error('parent')}
      >
        {(id) => (
          <Select
            id={id}
            value={parent}
            options={[
              { value: '', label: t('brood.assignments.no_parent') },
              ...parents.map((row) => ({ value: String(row.number), label: assignmentName(row) })),
            ]}
            onChange={(value) => form.set('parent', value)}
          />
        )}
      </Field>
    </FormSheet>
  );
}
