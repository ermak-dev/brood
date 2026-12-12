import { useTranslation } from 'react-i18next';
import type { ConfigSectionProps } from '../../types';
import type { ADDITION_FIELDS } from '../../visualConfigAdditions';
import { ToggleSetting } from './FieldPrimitives';

type ToggleId = Extract<(typeof ADDITION_FIELDS)[number], { kind: 'boolean' }>['key'];

export function AdditionToggle({
  fieldId,
  wide,
  values,
  disabled,
  onChange,
}: Pick<ConfigSectionProps, 'values' | 'disabled' | 'onChange'> & {
  fieldId: ToggleId;
  wide?: boolean;
}) {
  const { t } = useTranslation();
  const prefix = `config_management.visual.additions.${fieldId}`;
  return (
    <ToggleSetting
      fieldId={fieldId}
      wide={wide}
      label={t(`${prefix}.label`)}
      description={t(`${prefix}.hint`)}
      checked={values[fieldId]}
      disabled={disabled}
      onChange={(value) => onChange({ [fieldId]: value })}
    />
  );
}
