import { useTranslation } from 'react-i18next';
import { IconEye, IconEyeOff } from '@/components/ui/icons';
import { MAX_CREDENTIAL_WEIGHT } from '@/utils/credentialWeight';
import styles from './sharedForm.module.scss';

interface ApiKeyFieldProps {
  id: string;
  mode: 'create' | 'edit';
  value: string;
  visible: boolean;
  disabled: boolean;
  hint?: string;
  onChange: (value: string) => void;
  onToggle: () => void;
}

export function ApiKeyField({
  id,
  mode,
  value,
  visible,
  disabled,
  hint,
  onChange,
  onToggle,
}: ApiKeyFieldProps) {
  const { t } = useTranslation();
  const toggleLabel = visible
    ? t('providersPage.form.hideApiKey')
    : t('providersPage.form.showApiKey');
  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={id}>
        {t('providersPage.form.apiKey')}
      </label>
      <div className={styles.passwordField}>
        <input
          id={id}
          className={styles.passwordInput}
          type={visible ? 'text' : 'password'}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          autoComplete="new-password"
          data-1p-ignore="true"
          data-lpignore="true"
          data-bwignore="true"
          placeholder={
            mode === 'edit'
              ? t('providersPage.form.apiKeyEditPlaceholder')
              : t('providersPage.form.apiKeyCreatePlaceholder')
          }
          disabled={disabled}
        />
        <button
          type="button"
          className={styles.passwordToggle}
          onClick={onToggle}
          disabled={disabled}
          aria-label={toggleLabel}
          title={toggleLabel}
        >
          {visible ? <IconEyeOff size={16} /> : <IconEye size={16} />}
        </button>
      </div>
      {hint ? <span className={styles.labelHint}>{hint}</span> : null}
    </div>
  );
}

interface WeightFieldProps {
  id: string;
  value: number | undefined;
  disabled: boolean;
  onChange: (value: number | undefined) => void;
}

export function WeightField({ id, value, disabled, onChange }: WeightFieldProps) {
  const { t } = useTranslation();
  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={id}>
        {t('providersPage.form.weight')}
      </label>
      <input
        id={id}
        type="number"
        step="1"
        max={MAX_CREDENTIAL_WEIGHT}
        className={styles.input}
        value={value ?? ''}
        placeholder="1"
        onChange={(event) =>
          onChange(event.target.value === '' ? undefined : Number(event.target.value))
        }
        disabled={disabled}
      />
      <span className={styles.labelHint}>{t('providersPage.form.weightHint')}</span>
    </div>
  );
}
