import { FloatingActionBar } from '@/components/ui/FloatingActionBar';
import { useTranslation } from 'react-i18next';
import { LoadingSpinner } from '@/components/ui/LoadingSpinner';
import { IconCheck } from '@/components/ui/icons';
import type { ConfigStatusTone } from '../uiState';
import styles from './FloatingSaveBar.module.scss';

export type FloatingSaveBarProps = {
  /** 有未保存修改时可见（与未保存离开守卫的 block 条件一致）。 */
  visible: boolean;
  statusText: string;
  statusTone: ConfigStatusTone;
  saving: boolean;
  saveDisabled: boolean;
  discardDisabled: boolean;
  onSave: () => void;
  onDiscard: () => void;
};

export function FloatingSaveBar(props: FloatingSaveBarProps) {
  const {
    visible,
    statusText,
    statusTone,
    saving,
    saveDisabled,
    discardDisabled,
    onSave,
    onDiscard,
  } = props;
  const { t } = useTranslation();

  const toneClass: Record<ConfigStatusTone, string> = {
    error: styles.statusError,
    warning: styles.statusWarning,
    busy: styles.statusBusy,
    muted: styles.statusMuted,
    ok: styles.statusOk,
  };

  return (
    <FloatingActionBar
      visible={visible}
      width={720}
      heightVariable="--config-action-bar-height"
      role="group"
      label={t('config_management.status_dirty')}
    >
      <span className={`${styles.status} ${toneClass[statusTone]}`} aria-live="polite">
        {statusText}
      </span>
      <div className={styles.actionsGroup}>
        <button
          type="button"
          className={styles.ghostAction}
          onClick={onDiscard}
          disabled={discardDisabled}
        >
          {t('config_management.actions.discard')}
        </button>
        <button type="button" className={styles.savePill} onClick={onSave} disabled={saveDisabled}>
          {saving ? <LoadingSpinner size={14} /> : <IconCheck size={15} />}
          {t('config_management.actions.save')}
        </button>
      </div>
    </FloatingActionBar>
  );
}
