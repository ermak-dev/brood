import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { IconRefreshCw } from '@/components/ui/icons';
import type { HeaderMetaSegment } from '../uiState';
import { PageHeader } from '@/components/ui/PageHeader';
import styles from '@/components/ui/PageHeader.module.scss';

export type ConfigHeaderProps = {
  /** ▍mono meta 行的段落序列（uiState.buildHeaderMeta 的产物）。 */
  meta: HeaderMetaSegment[];
  reloadDisabled: boolean;
  reloading: boolean;
  onReload: () => void;
  /** 移动端上移到头部动作行的 ModeSwitch 槽位（桌面端为 null，ModeSwitch 在 tabs 行右端）。 */
  extraActions?: ReactNode;
};

/**
 * 配置面板头部：标题领衔 + ▍mono 遥测 meta 行 + 重载 ghost。
 * 保存动作不在头部常驻 —— 由 FloatingSaveBar 在 dirty 时承载。
 */
export function ConfigHeader({
  meta,
  reloadDisabled,
  reloading,
  onReload,
  extraActions,
}: ConfigHeaderProps) {
  const { t } = useTranslation();
  const toneClass: Record<HeaderMetaSegment['tone'], string | undefined> = {
    muted: undefined,
    warning: styles.metaWarning,
    error: styles.metaProblem,
    ok: styles.metaGood,
  };

  return (
    <PageHeader
      title={t('config_management.title')}
      meta={meta.map((segment) => (
        <span key={segment.key} className={toneClass[segment.tone]}>
          {segment.count !== undefined
            ? t(segment.labelKey, { count: segment.count })
            : t(segment.labelKey)}
        </span>
      ))}
      actions={
        <>
          {extraActions}
          <button
            type="button"
            className={styles.ghostAction}
            onClick={onReload}
            disabled={reloadDisabled}
          >
            <IconRefreshCw size={14} className={reloading ? styles.spinning : undefined} />
            {t('config_management.reload')}
          </button>
        </>
      }
    />
  );
}
