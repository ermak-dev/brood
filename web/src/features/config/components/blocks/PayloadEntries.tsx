import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { Select } from '@/components/ui/Select';
import {
  getPayloadParamValidationError,
  VISUAL_CONFIG_PAYLOAD_VALUE_TYPE_OPTIONS,
} from '@/hooks/useVisualConfig';
import {
  makeClientId,
  type PayloadParamEntry,
  type PayloadParamValueType,
} from '@/types/visualConfig';
import { ExpandableInput } from './ExpandableInput';
import { getValidationMessage } from './shared';
import styles from './Blocks.module.scss';

export function PayloadEntries({
  mode,
  entries,
  disabled,
  onChange,
}: {
  mode: 'match' | 'notMatch' | 'params' | 'raw';
  entries: PayloadParamEntry[];
  disabled?: boolean;
  onChange: (entries: PayloadParamEntry[]) => void;
}) {
  const { t } = useTranslation();
  const raw = mode === 'raw';
  const condition = mode === 'match' || mode === 'notMatch';
  const label = (name: string) => t(`config_management.visual.payload_rules.${name}`);
  const pathLabel = label(condition ? 'condition_path' : 'json_path');
  const valueLabel = label(condition ? 'condition_value' : 'param_value');
  const types = VISUAL_CONFIG_PAYLOAD_VALUE_TYPE_OPTIONS.map((option) => ({
    value: option.value,
    label: t(option.labelKey, { defaultValue: option.defaultLabel }),
  }));
  const booleans = ['true', 'false'].map((value) => ({ value, label: label(`boolean_${value}`) }));
  const add = () =>
    onChange([
      ...entries,
      { id: makeClientId(), path: '', valueType: raw ? 'json' : 'string', value: '' },
    ]);
  return (
    <div className={styles.blockStack}>
      <div className={styles.blockLabel}>{label(raw ? 'params' : mode)}</div>
      {entries.map((entry, index) => {
        const update = (patch: Partial<PayloadParamEntry>) =>
          onChange(entries.map((e, i) => (i === index ? { ...e, ...patch } : e)));
        const valueType = raw ? 'json' : entry.valueType;
        const error = getValidationMessage(
          t,
          getPayloadParamValidationError({ ...entry, valueType })
        );
        const placeholder = label(raw ? 'value_raw_json' : `value_${valueType}`);
        const setType = (next: string) => {
          let value = entry.value;
          if (next === 'boolean') value = 'true';
          if (next === 'json' && !value.trim()) value = '{}';
          update({ valueType: next as PayloadParamValueType, value });
        };
        const renderValue = () => {
          if (valueType === 'json')
            return (
              <textarea
                className={`input ${styles.payloadJsonInput}`}
                placeholder={placeholder}
                aria-label={valueLabel}
                value={entry.value}
                disabled={disabled}
                onChange={(e) => update({ value: e.target.value, valueType })}
              />
            );
          if (valueType === 'boolean') {
            const lower = entry.value.toLowerCase();
            return (
              <Select
                value={lower === 'true' || lower === 'false' ? lower : ''}
                options={booleans}
                placeholder={placeholder}
                ariaLabel={valueLabel}
                disabled={disabled}
                onChange={(value) => update({ value })}
              />
            );
          }
          return (
            <ExpandableInput
              placeholder={placeholder}
              ariaLabel={valueLabel}
              value={entry.value}
              disabled={disabled}
              onChange={(value) => update({ value })}
            />
          );
        };
        return (
          <div key={entry.id} className={styles.payloadRuleParamGroup}>
            <div
              className={[styles.payloadRuleParamRow, raw ? styles.payloadRuleRawParamRow : '']
                .filter(Boolean)
                .join(' ')}
            >
              <ExpandableInput
                placeholder={pathLabel}
                ariaLabel={pathLabel}
                value={entry.path}
                onChange={(path) => update({ path })}
                disabled={disabled}
              />
              {!raw && (
                <Select
                  value={valueType}
                  options={types}
                  disabled={disabled}
                  ariaLabel={label('param_type')}
                  onChange={setType}
                />
              )}
              {renderValue()}
              <Button
                variant="ghost"
                size="sm"
                className={styles.payloadRowActionButton}
                onClick={() => onChange(entries.filter((_, i) => i !== index))}
                disabled={disabled}
              >
                {t('config_management.visual.common.delete')}
              </Button>
            </div>
            {error && <div className={`error-box ${styles.payloadParamError}`}>{error}</div>}
          </div>
        );
      })}
      <div className={styles.actionRow}>
        <Button variant="secondary" size="sm" onClick={add} disabled={disabled}>
          {label(condition ? 'add_condition' : 'add_param')}
        </Button>
      </div>
    </div>
  );
}
