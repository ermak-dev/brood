import { useTranslation } from 'react-i18next';
import { Card } from '@/components/ui/Card';
import type { GlmQuotaAccount } from '@/services/brood/glmQuota';

const glmAccountLabel = (account: GlmQuotaAccount) =>
  `GLM · ${account.provider} #${account.keyIndex + 1}`;

export function GlmQuotaCards({ accounts }: { accounts: GlmQuotaAccount[] }) {
  const { t, i18n } = useTranslation();
  return accounts.map((account) => (
    <Card key={`${account.provider}:${account.keyIndex}`} title={glmAccountLabel(account)}>
      {account.error && <p role="alert">{account.error}</p>}
      {!account.error && !account.buckets.length && <p>{t('antigravity_quota.empty_models')}</p>}
      {account.buckets.map(({ window, remainingFraction, resetTime }) => (
        <div key={window}>
          <strong>{window}</strong>
          {' · '}
          {t('antigravity_quota.remaining_percent', {
            percent: (remainingFraction * 100).toLocaleString(i18n.language, {
              maximumFractionDigits: 2,
            }),
          })}
          {resetTime && Number.isFinite(Date.parse(resetTime)) && (
            <div>
              <time dateTime={resetTime}>
                {t('xai_quota.reset_at', {
                  time: new Date(resetTime).toLocaleString(i18n.language),
                })}
              </time>
            </div>
          )}
        </div>
      ))}
    </Card>
  ));
}
