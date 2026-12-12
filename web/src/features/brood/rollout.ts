import type { TFunction } from 'i18next';
import type { ProjectImage } from '@/services/brood/access';

export function rolloutLabel(report: ProjectImage['rollout'], t: TFunction): string {
  if (!report?.state) return '';
  const { state, requested, skipped, unconfirmed } = report;
  const label = t(`brood.projects.rollout.${state}`, { defaultValue: state });
  if (state === 'disabled' || state === 'failed') return label;
  return t('brood.projects.rollout.summary', { label, requested, skipped, unconfirmed });
}
