import { useTranslation } from 'react-i18next';
import type { ResetDisplay } from '@/utils/quota';
import { QuotaMeter, type QuotaMeterProps } from './QuotaMeter';
import { QuotaResetLabel } from './QuotaResetLabel';

export function QuotaWindowRow({
  label,
  reset,
  soon,
  ...meter
}: QuotaMeterProps & {
  label: string;
  reset: ResetDisplay | null;
  soon: boolean;
}) {
  const { t } = useTranslation();
  const { classes, percent } = meter;
  return (
    <div
      className={classes.quotaRow}
      title={soon ? t('quota_management.soonest_row_hint') : undefined}
    >
      <div className={classes.quotaRowHeader}>
        <span className={classes.quotaModel}>{label}</span>
        <div className={classes.quotaMeta}>
          <span className={classes.quotaPercent}>
            {percent === null ? '--' : `${Math.round(percent)}%`}
          </span>
          {reset && <QuotaResetLabel display={reset} classes={classes} soon={soon} />}
        </div>
      </div>
      <QuotaMeter {...meter} />
    </div>
  );
}
