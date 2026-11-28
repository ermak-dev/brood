import type { AuthFileItem } from '@/types';
import { request } from './http';

interface GlmQuotaAccount {
  id: string;
  provider: string;
  keyIndex: number;
}

const path = '/api/admin/glm-quota';
const accountId = Symbol('glmQuotaAccountId');
type GlmFile = AuthFileItem & { [accountId]?: string };

export const glmQuotaFile = (account: GlmQuotaAccount): GlmFile => ({
  name: `GLM ${account.provider} #${account.keyIndex + 1}`,
  supportsQuota: true,
  quotaProvider: 'glm',
  [accountId]: account.id,
});

export const glmQuotaId = (file: GlmFile) => file[accountId];
export const listGlmQuota = async () =>
  (await request<{ accounts: GlmQuotaAccount[] }>('GET', path)).accounts.map(glmQuotaFile);
export const readGlmQuota = <T>(id: string) =>
  request<T>('GET', `${path}/${encodeURIComponent(id)}`);
