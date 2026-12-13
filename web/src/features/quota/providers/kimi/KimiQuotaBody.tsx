/**
 * Kimi 额度渲染体：用量行水位条。
 */

import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { KimiQuotaState } from '@/types';
import { buildResetDisplay, formatKimiResetHint } from '@/utils/quota';
import { useNow } from '@/hooks/useNow';
import { QuotaWindowRow } from '../../components/QuotaWindowRow';
import { collectQuotaRowInstants, pickUrgentRowId } from '../../resetSchedule';
import type { QuotaBodyProps } from '../../types';

export function KimiQuotaBody({ quota, classes }: QuotaBodyProps<KimiQuotaState>) {
  const { t, i18n } = useTranslation();
  // Ahead of the early return below — hooks cannot be conditional.
  const now = useNow();
  const soonestRowId = useMemo(
    () => pickUrgentRowId(collectQuotaRowInstants('kimi', quota), now),
    [quota, now]
  );
  const rows = quota.rows ?? [];

  if (rows.length === 0) {
    return <div className={classes.quotaMessage}>{t('kimi_quota.empty_data')}</div>;
  }

  return (
    <>
      {rows.map((row, index) => {
        const limit = row.limit;
        const used = row.used;
        const remaining =
          limit > 0
            ? Math.max(0, Math.min(100, Math.round(((limit - used) / limit) * 100)))
            : used > 0
              ? 0
              : null;
        const rowLabel = row.labelKey
          ? t(row.labelKey, (row.labelParams ?? {}) as Record<string, string | number>)
          : (row.label ?? '');
        const resetDisplay = buildResetDisplay(
          row.resetAtMs == null ? formatKimiResetHint(t, row.resetHint) : null,
          row.resetAtMs,
          now,
          i18n.resolvedLanguage
        );
        return (
          <QuotaWindowRow
            key={row.id}
            label={rowLabel}
            reset={resetDisplay}
            soon={row.id === soonestRowId}
            percent={remaining}
            classes={classes}
            index={index}
          />
        );
      })}
    </>
  );
}
