import { useTranslation } from 'react-i18next';
import { Select, type SelectOption } from '@/components/ui/Select';
import type { PayloadModelEntry } from '@/types/visualConfig';
import { ExpandableInput } from './ExpandableInput';

export function PayloadModelFields({
  model,
  protocolOptions,
  disabled,
  protocolFirst,
  onChange,
}: {
  model: PayloadModelEntry;
  protocolOptions: SelectOption[];
  disabled?: boolean;
  protocolFirst?: boolean;
  onChange: (patch: Partial<PayloadModelEntry>) => void;
}) {
  const { t } = useTranslation();
  const label = t('config_management.visual.payload_rules.model_name');
  const name = (
    <ExpandableInput
      placeholder={label}
      ariaLabel={label}
      value={model.name}
      onChange={(name) => onChange({ name })}
      disabled={disabled}
    />
  );
  const protocol = (
    <Select
      value={model.protocol ?? ''}
      options={protocolOptions}
      disabled={disabled}
      ariaLabel={t('config_management.visual.payload_rules.provider_type')}
      onChange={(value) =>
        onChange({ protocol: (value || undefined) as PayloadModelEntry['protocol'] })
      }
    />
  );
  return protocolFirst ? (
    <>
      {protocol}
      {name}
    </>
  ) : (
    <>
      {name}
      {protocol}
    </>
  );
}
