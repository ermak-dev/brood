import { request } from './http';

export interface GlmQuotaAccount {
  provider: string;
  keyIndex: number;
  buckets: { window: string; remainingFraction: number; resetTime?: string }[];
  error?: string;
}

export const listGlmQuota = () =>
  request<{ accounts: GlmQuotaAccount[] }>('GET', '/api/admin/glm-quota');
