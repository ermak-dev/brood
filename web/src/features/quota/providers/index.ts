import type { ComponentType } from 'react';
import { useQuotaStore } from '@/stores';
import type { QuotaBodyProps } from '../types';
import type { QuotaProviderData, QuotaProviderType } from './types';
import { ANTIGRAVITY_CONFIG } from './antigravity/data';
import { AntigravityQuotaBody } from './antigravity/AntigravityQuotaBody';
import { CLAUDE_CONFIG } from './claude/data';
import { ClaudeQuotaBody } from './claude/ClaudeQuotaBody';
import { DEVIN_CONFIG } from './devin/data';
import { DevinQuotaBody } from './devin/DevinQuotaBody';
import { CODEX_CONFIG } from './codex/data';
import { CodexQuotaBody } from './codex/CodexQuotaBody';
import { META_CONFIG } from './meta/data';
import { MetaQuotaBody } from './meta/MetaQuotaBody';
import { KIMI_CONFIG } from './kimi/data';
import { KimiQuotaBody } from './kimi/KimiQuotaBody';
import { PLUGIN_CONFIG } from './plugin/data';
import { PluginQuotaBody } from './plugin/PluginQuotaBody';
import { XAI_CONFIG } from './xai/data';
import { XaiQuotaBody } from './xai/XaiQuotaBody';

/** 所有 provider 额度状态的公共骨架（各 *QuotaState 的结构子集）。 */
export interface QuotaCardState {
  status: 'idle' | 'loading' | 'success' | 'error';
  error?: string;
  errorStatus?: number;
}

export interface QuotaAdapter extends QuotaProviderData<QuotaCardState, unknown> {
  Body: ComponentType<QuotaBodyProps<QuotaCardState>>;
}

// Типы данных и компонента сверяем до стирания параметров в общем реестре.
function quotaAdapter<TState extends QuotaCardState, TData>(
  config: QuotaProviderData<TState, TData>,
  Body: ComponentType<QuotaBodyProps<NoInfer<TState>>>
): QuotaAdapter {
  return { ...config, Body } as unknown as QuotaAdapter;
}

export const QUOTA_ADAPTERS: Record<QuotaProviderType, QuotaAdapter> = {
  antigravity: quotaAdapter(ANTIGRAVITY_CONFIG, AntigravityQuotaBody),
  claude: quotaAdapter(CLAUDE_CONFIG, ClaudeQuotaBody),
  codex: quotaAdapter(CODEX_CONFIG, CodexQuotaBody),
  devin: quotaAdapter(DEVIN_CONFIG, DevinQuotaBody),
  kimi: quotaAdapter(KIMI_CONFIG, KimiQuotaBody),
  meta: quotaAdapter(META_CONFIG, MetaQuotaBody),
  plugin: quotaAdapter(PLUGIN_CONFIG, PluginQuotaBody),
  xai: quotaAdapter(XAI_CONFIG, XaiQuotaBody),
};

export const getQuotaSetter = (adapter: QuotaAdapter) =>
  adapter.storeSetter(useQuotaStore.getState());

export const getQuotaMap = (adapter: QuotaAdapter) =>
  adapter.storeSelector(useQuotaStore.getState());
