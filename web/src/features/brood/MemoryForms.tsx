import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/components/ui/Input';
import { Select } from '@/components/ui/Select';
import { memoryApi, outcomes, type Revision } from '@/services/brood/memory';
import { Field, FormSheet } from './table/dialogs';
import { useForm } from './table/formState';
import styles from './table/table.module.scss';

interface FormProps {
  open: boolean;
  close: () => void;
  after: () => unknown;
  swarm: string;
}

function useTextLimit() {
  const { t } = useTranslation();
  return (value: string, limit: number) => {
    if (!value.trim()) return t('brood.form.required');
    if (new TextEncoder().encode(value).length > limit) return t('brood.memory.limit', { limit });
  };
}

function TextField({
  label,
  hint,
  field,
}: {
  label: string;
  hint: string;
  field: ReturnType<ReturnType<typeof useForm>['field']>;
}) {
  const { error, ...props } = field;
  return (
    <Field label={label} hint={hint} required error={error}>
      {(id) => (
        <textarea
          id={id}
          className={`form-input ${styles.textarea}`}
          aria-invalid={Boolean(error)}
          {...props}
        />
      )}
    </Field>
  );
}

export function EntryForm({ swarm, revision, ...dialog }: FormProps & { revision?: Revision }) {
  const { t } = useTranslation();
  const validate = useTextLimit();
  const form = useForm(
    { name: revision?.name ?? '', body: revision?.body ?? '' },
    ({ name, body }) => ({
      name: validate(name.trim(), 96),
      body: validate(body, 8192),
    })
  );
  const name = form.values.name.trim();
  return (
    <FormSheet
      {...dialog}
      title={
        revision
          ? t('brood.memory.subject', { name: revision.name, version: revision.version })
          : t('brood.memory.create')
      }
      submitLabel={t('common.save')}
      check={form.check}
      dirty={form.dirty}
      submit={() => memoryApi.put(swarm, name, form.values.body, revision?.version ?? 0)}
      success={t('brood.memory.saved', { name })}
    >
      {!revision && (
        <Input
          label={t('brood.name')}
          required
          autoComplete="off"
          hint={t('brood.memory.name_hint')}
          {...form.field('name')}
        />
      )}
      <TextField
        label={t('brood.memory.body')}
        hint={t('brood.memory.body_hint')}
        field={form.field('body')}
      />
    </FormSheet>
  );
}

export function CheckForm({ swarm, revision, ...dialog }: FormProps & { revision: Revision }) {
  const { t } = useTranslation();
  const validate = useTextLimit();
  const [outcome, setOutcome] = useState<(typeof outcomes)[number]>('unverified');
  const form = useForm({ method: '', evidence: '' }, ({ method, evidence }) => ({
    method: validate(method, 256),
    evidence: validate(evidence, 1024),
  }));
  return (
    <FormSheet
      {...dialog}
      title={t('brood.memory.check')}
      description={t('brood.memory.subject', { name: revision.name, version: revision.version })}
      submitLabel={t('brood.memory.check')}
      check={form.check}
      dirty={form.dirty || outcome !== 'unverified'}
      submit={() => memoryApi.check(swarm, revision, { ...form.values, outcome })}
      success={t('brood.memory.checked', { name: revision.name, version: revision.version })}
    >
      <Input
        label={t('brood.memory.method')}
        required
        autoComplete="off"
        hint={t('brood.memory.method_hint')}
        {...form.field('method')}
      />
      <Field label={t('brood.memory.outcome')} hint={t('brood.memory.checks_hint')}>
        {(id) => (
          <Select
            id={id}
            value={outcome}
            options={outcomes.map((value) => ({ value, label: t(`brood.memory.${value}`) }))}
            onChange={(value) =>
              setOutcome(outcomes.find((item) => item === value) ?? 'unverified')
            }
          />
        )}
      </Field>
      <TextField
        label={t('brood.memory.evidence')}
        hint={t('brood.memory.evidence_hint')}
        field={form.field('evidence')}
      />
    </FormSheet>
  );
}
