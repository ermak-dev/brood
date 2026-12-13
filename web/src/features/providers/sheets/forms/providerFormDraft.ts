import type { TFunction } from 'i18next';
import { MAX_CREDENTIAL_WEIGHT } from '@/utils/credentialWeight';
import type { ModelEntryInput } from '../../types';

export const emptyModel = (): ModelEntryInput => ({ name: '', alias: '' });

export function validateWeights(weights: (number | undefined)[], t: TFunction): string | null {
  if (weights.some((weight) => weight !== undefined && !Number.isSafeInteger(weight))) {
    return t('providersPage.form.validation.weightInteger');
  }
  if (weights.some((weight) => weight !== undefined && weight > MAX_CREDENTIAL_WEIGHT)) {
    return t('providersPage.form.validation.weightMax', { max: MAX_CREDENTIAL_WEIGHT });
  }
  return null;
}
