import { useMemo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import { makeClientId, type PayloadModelEntry, type PayloadRule } from '@/types/visualConfig';
import { buildProtocolOptions } from './shared';
import styles from './Blocks.module.scss';

export function PayloadRuleList<P>({
  rules,
  disabled,
  onChange,
  renderModel,
  renderParams,
}: {
  rules: PayloadRule<P>[];
  disabled?: boolean;
  onChange: (rules: PayloadRule<P>[]) => void;
  renderModel: (
    model: PayloadModelEntry,
    options: ReturnType<typeof buildProtocolOptions>,
    update: (patch: Partial<PayloadModelEntry>) => void,
    remove: () => void
  ) => ReactNode;
  renderParams: (params: P[], update: (params: P[]) => void) => ReactNode;
}) {
  const { t } = useTranslation();
  const options = useMemo(() => buildProtocolOptions(t, rules), [t, rules]);
  const addRule = () => onChange([...rules, { id: makeClientId(), models: [], params: [] }]);
  return (
    <div className={styles.blockStack}>
      {rules.map((rule, index) => {
        const update = (patch: Partial<PayloadRule<P>>) =>
          onChange(rules.map((item, i) => (i === index ? { ...item, ...patch } : item)));
        const addModel = () =>
          update({
            models: [...rule.models, { id: makeClientId(), name: '', protocol: undefined }],
          });
        return (
          <div key={rule.id} className={styles.ruleCard}>
            <div className={styles.ruleCardHeader}>
              <div className={styles.ruleCardTitle}>
                {t('config_management.visual.payload_rules.rule')} {index + 1}
              </div>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => onChange(rules.filter((_, i) => i !== index))}
                disabled={disabled}
              >
                {t('config_management.visual.common.delete')}
              </Button>
            </div>
            <div className={styles.blockStack}>
              <div className={styles.blockLabel}>
                {t('config_management.visual.payload_rules.models')}
              </div>
              {rule.models.map((model, j) =>
                renderModel(
                  model,
                  options,
                  (patch) =>
                    update({
                      models: rule.models.map((m, i) => (i === j ? { ...m, ...patch } : m)),
                    }),
                  () => update({ models: rule.models.filter((_, i) => i !== j) })
                )
              )}
              <div className={styles.actionRow}>
                <Button variant="secondary" size="sm" onClick={addModel} disabled={disabled}>
                  {t('config_management.visual.payload_rules.add_model')}
                </Button>
              </div>
            </div>
            {renderParams(rule.params, (params) => update({ params }))}
          </div>
        );
      })}
      {rules.length === 0 && (
        <div className={styles.emptyState}>
          {t('config_management.visual.payload_rules.no_rules')}
        </div>
      )}
      <div className={styles.actionRow}>
        <Button variant="secondary" size="sm" onClick={addRule} disabled={disabled}>
          {t('config_management.visual.payload_rules.add_rule')}
        </Button>
      </div>
    </div>
  );
}
