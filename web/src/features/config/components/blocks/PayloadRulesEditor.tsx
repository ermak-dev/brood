import { PayloadRuleList } from './PayloadRuleList';
import { PayloadEntries } from './PayloadEntries';
import { memo, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { Select } from '@/components/ui/Select';
import type { PayloadHeaderEntry, PayloadModelEntry, PayloadRule } from '@/types/visualConfig';
import { makeClientId } from '@/types/visualConfig';
import { FieldShell } from '../fields/FieldPrimitives';
import { ExpandableInput } from './ExpandableInput';
import { StringListEditor } from './StringListEditor';
import { PayloadModelFields } from './PayloadModelFields';
import styles from './Blocks.module.scss';

function hasPayloadModelAdvancedSettings(model: PayloadModelEntry) {
  return Boolean(
    model.fromProtocol ||
    (model.headers?.length ?? 0) > 0 ||
    (model.match?.length ?? 0) > 0 ||
    (model.notMatch?.length ?? 0) > 0 ||
    (model.exist?.length ?? 0) > 0 ||
    (model.notExist?.length ?? 0) > 0
  );
}

export const PayloadRulesEditor = memo(function PayloadRulesEditor({
  value,
  disabled,
  protocolFirst = false,
  rawJsonValues = false,
  onChange,
}: {
  value: PayloadRule[];
  disabled?: boolean;
  protocolFirst?: boolean;
  rawJsonValues?: boolean;
  onChange: (next: PayloadRule[]) => void;
}) {
  const { t } = useTranslation();
  const fromProtocolOptions = useMemo(
    () =>
      ['', 'openai', 'responses', 'gemini', 'claude'].map((value) => ({
        value,
        label: t(`config_management.visual.payload_rules.provider_${value || 'default'}`),
      })),
    [t]
  );
  const [modelAdvancedOverrides, setModelAdvancedOverrides] = useState<Record<string, boolean>>({});

  const toggleModelAdvanced = (modelId: string, defaultExpanded: boolean) => {
    setModelAdvancedOverrides((current) => ({
      ...current,
      [modelId]: !(current[modelId] ?? defaultExpanded),
    }));
  };

  return (
    <PayloadRuleList
      rules={value}
      onChange={onChange}
      disabled={disabled}
      renderModel={(model, protocolOptions, updateModel, removeModel) => {
        const headers = model.headers ?? [];
        const updateHeader = (index: number, patch: Partial<PayloadHeaderEntry>) =>
          updateModel({ headers: headers.map((h, i) => (i === index ? { ...h, ...patch } : h)) });
        const hasAdvancedSettings = hasPayloadModelAdvancedSettings(model);
        const advancedExpanded = modelAdvancedOverrides[model.id] ?? hasAdvancedSettings;

        return (
          <div key={model.id} className={styles.payloadModelGroup}>
            <div
              className={[
                styles.payloadRuleModelRow,
                protocolFirst ? styles.payloadRuleModelRowProtocolFirst : '',
              ]
                .filter(Boolean)
                .join(' ')}
            >
              <PayloadModelFields
                model={model}
                protocolOptions={protocolOptions}
                disabled={disabled}
                protocolFirst={protocolFirst}
                onChange={updateModel}
              />
              <Button
                variant="secondary"
                size="sm"
                className={styles.payloadRowActionButton}
                onClick={() => toggleModelAdvanced(model.id, hasAdvancedSettings)}
                disabled={disabled}
              >
                {advancedExpanded
                  ? t('config_management.visual.payload_rules.hide_advanced')
                  : t('config_management.visual.payload_rules.advanced')}
              </Button>
              <Button
                variant="ghost"
                size="sm"
                className={styles.payloadRowActionButton}
                onClick={removeModel}
                disabled={disabled}
              >
                {t('config_management.visual.common.delete')}
              </Button>
            </div>

            {advancedExpanded ? (
              <div className={styles.payloadModelAdvanced}>
                <div className={styles.payloadAdvancedGrid}>
                  <FieldShell label={t('config_management.visual.payload_rules.from_protocol')}>
                    <Select
                      value={model.fromProtocol ?? ''}
                      options={fromProtocolOptions}
                      disabled={disabled}
                      ariaLabel={t('config_management.visual.payload_rules.from_protocol')}
                      onChange={(nextValue) =>
                        updateModel({
                          fromProtocol: (nextValue ||
                            undefined) as PayloadModelEntry['fromProtocol'],
                        })
                      }
                    />
                  </FieldShell>
                </div>

                <div className={styles.blockStack}>
                  <div className={styles.blockLabel}>
                    {t('config_management.visual.payload_rules.headers')}
                  </div>
                  {headers.map((header, headerIndex) => (
                    <div key={header.id} className={styles.payloadHeaderRow}>
                      <ExpandableInput
                        placeholder={t('config_management.visual.payload_rules.header_name')}
                        ariaLabel={t('config_management.visual.payload_rules.header_name')}
                        value={header.name}
                        onChange={(nextValue) =>
                          updateHeader(headerIndex, {
                            name: nextValue,
                          })
                        }
                        disabled={disabled}
                      />
                      <ExpandableInput
                        placeholder={t('config_management.visual.payload_rules.header_value')}
                        ariaLabel={t('config_management.visual.payload_rules.header_value')}
                        value={header.value}
                        onChange={(nextValue) =>
                          updateHeader(headerIndex, {
                            value: nextValue,
                          })
                        }
                        disabled={disabled}
                      />
                      <Button
                        variant="ghost"
                        size="sm"
                        className={styles.payloadRowActionButton}
                        onClick={() =>
                          updateModel({ headers: headers.filter((_, i) => i !== headerIndex) })
                        }
                        disabled={disabled}
                      >
                        {t('config_management.visual.common.delete')}
                      </Button>
                    </div>
                  ))}
                  <div className={styles.actionRow}>
                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() =>
                        updateModel({
                          headers: [...headers, { id: makeClientId(), name: '', value: '' }],
                        })
                      }
                      disabled={disabled}
                    >
                      {t('config_management.visual.payload_rules.add_header')}
                    </Button>
                  </div>
                </div>

                {(['match', 'notMatch'] as const).map((key) => (
                  <PayloadEntries
                    key={key}
                    mode={key}
                    entries={model[key] ?? []}
                    disabled={disabled}
                    onChange={(entries) => updateModel({ [key]: entries })}
                  />
                ))}
                <div className={styles.payloadAdvancedGrid}>
                  {(['exist', 'notExist'] as const).map((key) => (
                    <div key={key} className={styles.blockStack}>
                      <div className={styles.blockLabel}>
                        {t(`config_management.visual.payload_rules.${key}`)}
                      </div>
                      <StringListEditor
                        value={model[key] ?? []}
                        disabled={disabled}
                        placeholder={t('config_management.visual.payload_rules.condition_path')}
                        inputAriaLabel={t('config_management.visual.payload_rules.condition_path')}
                        onChange={(paths) => updateModel({ [key]: paths })}
                      />
                    </div>
                  ))}
                </div>
              </div>
            ) : null}
          </div>
        );
      }}
      renderParams={(params, update) => (
        <PayloadEntries
          mode={rawJsonValues ? 'raw' : 'params'}
          entries={params}
          disabled={disabled}
          onChange={update}
        />
      )}
    />
  );
});
