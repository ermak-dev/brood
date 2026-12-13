import { PayloadRuleList } from './PayloadRuleList';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/Button';
import type { PayloadFilterRule } from '@/types/visualConfig';
import { StringListEditor } from './StringListEditor';
import { PayloadModelFields } from './PayloadModelFields';
import styles from './Blocks.module.scss';

export const PayloadFilterRulesEditor = memo(function PayloadFilterRulesEditor({
  value,
  disabled,
  onChange,
}: {
  value: PayloadFilterRule[];
  disabled?: boolean;
  onChange: (next: PayloadFilterRule[]) => void;
}) {
  const { t } = useTranslation();
  return (
    <PayloadRuleList
      rules={value}
      onChange={onChange}
      disabled={disabled}
      renderModel={(model, protocolOptions, updateModel, removeModel) => (
        <div key={model.id} className={styles.payloadFilterModelRow}>
          <PayloadModelFields
            model={model}
            protocolOptions={protocolOptions}
            disabled={disabled}
            onChange={updateModel}
          />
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
      )}
      renderParams={(params, update) => (
        <div className={styles.blockStack}>
          <div className={styles.blockLabel}>
            {t('config_management.visual.payload_rules.remove_params')}
          </div>
          <StringListEditor
            value={params}
            disabled={disabled}
            placeholder={t('config_management.visual.payload_rules.json_path_filter')}
            inputAriaLabel={t('config_management.visual.payload_rules.json_path_filter')}
            onChange={update}
          />
        </div>
      )}
    />
  );
});
