import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { providersApi } from '@/services/api';
import { getErrorMessage } from '@/utils/helpers';
import { useAuthStore, useConfigStore } from '@/stores';
import {
  stripDisableAllModelsRule,
  withDisableAllModelsRule,
  withoutDisableAllModelsRule,
} from '@/components/providers/utils';
import type {
  Config,
  GeminiKeyConfig,
  ModelAlias,
  OpenAIProviderConfig,
  ProviderKeyConfig,
} from '@/types';
import {
  apiKeyFunToResource,
  claudeToResource,
  codexToResource,
  fennoAIToResource,
  geminiToResource,
  interactionsToResource,
  metaToResource,
  openaiToResource,
  qiniuCloudToResource,
  kimiToResource,
  vertexToResource,
  xaiToResource,
} from './adapters';
import { PROVIDER_BRAND_ORDER, PROVIDER_DESCRIPTORS } from './descriptors';
import { buildRuntimePolicy } from './runtimePolicy';
import { buildModelOptions } from './modelOptions';
import { pickProviderBehavior } from './providerBehavior';
import type {
  ProviderBrand,
  KeyBrand,
  ProviderEntryFormInput,
  ProviderGroup,
  ProviderResource,
  ProviderSnapshot,
  SponsorKeyEntryInput,
  SponsorProviderBrand,
  SponsorProviderRaw,
} from './types';
import {
  buildApiKeyFunRaw,
  isApiKeyFunClaudeProvider,
  isApiKeyFunCodexProvider,
  isApiKeyFunOpenAIProvider,
} from './sponsor';
import { buildFennoAIRaw, isFennoAIClaudeProvider, isFennoAICodexProvider } from './fennoAI';
import {
  buildQiniuCloudRaw,
  isQiniuCloudClaudeProvider,
  isQiniuCloudCodexProvider,
  isQiniuCloudGeminiProvider,
  isQiniuCloudOpenAIProvider,
} from './qiniuCloud';
import {
  buildKimiRaw,
  isKimiClaudeProvider,
  isKimiCodexProvider,
  isKimiOpenAIProvider,
} from './kimi';
import {
  isMultiProtocolSponsorBrand,
  isSponsorResource,
  getSponsorProviderDefinition,
  sponsorProtocolUrl,
  type SponsorProtocolUrls,
} from './sponsorDefinitions';
import { runSponsorMutationWithRecovery } from './sponsorMutationRecovery';

export interface UseProviderWorkbenchResult {
  connected: boolean;
  isPending: boolean;
  isFetching: boolean;
  isError: boolean;
  errorMessage: string | null;
  snapshot: ProviderSnapshot | null;
  refetch: () => Promise<void>;

  createProvider: (brand: ProviderBrand, input: ProviderEntryFormInput) => Promise<void>;
  updateProvider: (resource: ProviderResource, input: ProviderEntryFormInput) => Promise<void>;
  deleteProvider: (resource: ProviderResource) => Promise<void>;
  toggleDisabled: (resource: ProviderResource, disabled: boolean) => Promise<void>;
  mutating: boolean;
  refreshSnapshot: () => void;
}

/* -------------------------------------------------------------------------- */
/* form -> backend config 转换                                                 */
/* -------------------------------------------------------------------------- */

const parseTextList = (text: string): string[] =>
  text
    .split(/[\n,]+/)
    .map((item) => item.trim())
    .filter(Boolean);

const headersFromEntries = (
  entries: Array<{ key: string; value: string }>
): Record<string, string> => {
  const out: Record<string, string> = {};
  entries.forEach((entry) => {
    const key = entry.key.trim();
    if (!key) return;
    out[key] = entry.value;
  });
  return out;
};

/**
 * `'*'` 是「该 provider 已停用」的编码，其唯一所有者是 `form.disabled`：
 * 载入时 `stripDisableAllModelsRule` 把它剥进该 flag，保存时仅凭该 flag 重新追加。
 * 因此这里必须过滤掉用户在文本里手打的 `'*'`——排除模型的编辑面永远不该能开关停用。
 * 导出仅为让 tests/providerExcludedModelsDisableRule.test.ts 钉住这个不变量。
 */
export const buildExcludedModels = (
  textValue: string,
  disabled: boolean,
  brand: ProviderBrand
): string[] | undefined => {
  const list = parseTextList(textValue);
  const filtered = list.filter((v) => v !== '*');
  if (brand === 'openaiCompatibility') {
    return filtered.length ? filtered : undefined;
  }
  if (disabled) {
    return withDisableAllModelsRule(filtered);
  }
  return filtered.length ? filtered : undefined;
};

const buildModelAliases = (
  models: ProviderEntryFormInput['models'] | undefined,
  includeImage = false
): ModelAlias[] =>
  (models ?? [])
    .map((m) => {
      const entry: ModelAlias = {
        sourceIndex: m.sourceIndex ?? null,
        name: m.name.trim(),
        alias: m.alias?.trim() || undefined,
        priority: m.priority,
        ...buildModelOptions(m),
      };
      if (includeImage) {
        entry.image = m.image === true;
      }
      return entry;
    })
    .filter((m) => m.name);

const buildProviderKeyConfig = (
  brand: KeyBrand,
  input: ProviderEntryFormInput,
  existing?: ProviderKeyConfig | GeminiKeyConfig | null
): ProviderKeyConfig | GeminiKeyConfig => {
  const headers = headersFromEntries(input.headers);
  const models = buildModelAliases(input.models);
  const excluded = buildExcludedModels(input.excludedModelsText, input.disabled, brand);
  const apiKeyChanged = input.apiKey.trim().length > 0;
  const next: ProviderKeyConfig = {
    source: existing?.source,
    apiKey: apiKeyChanged ? input.apiKey.trim() : (existing?.apiKey ?? ''),
    priority: input.priority,
    weight: input.weight,
    prefix: input.prefix.trim() || undefined,
    baseUrl: input.baseUrl.trim() || undefined,
    proxyUrl: input.proxyUrl.trim() || undefined,
    models: models.length ? models : undefined,
    headers: Object.keys(headers).length ? headers : undefined,
    excludedModels: excluded,
    disableCooling: input.disableCooling,
    ...(input.runtimePolicy
      ? buildRuntimePolicy(
          input.runtimePolicy,
          PROVIDER_DESCRIPTORS[brand].supportsRequestScopedErrors
        )
      : {}),
    authIndex: existing?.authIndex,
    ...pickProviderBehavior(input, brand),
  };
  if ((brand === 'codex' || brand === 'xai') && input.websockets !== undefined) {
    next.websockets = input.websockets;
  }
  if (brand === 'claude' && input.cloak) {
    next.cloak = {
      mode: input.cloak.mode.trim() || undefined,
      strictMode: input.cloak.strictMode,
      sensitiveWords: parseTextList(input.cloak.sensitiveWordsText),
      cacheUserId: input.cloak.cacheUserId === true,
    };
  }
  if (brand === 'claude') {
    next.fingerprintProfile = input.fingerprintProfile?.trim() || undefined;
  }
  return next;
};

const buildOpenAIConfig = (
  input: ProviderEntryFormInput,
  existing?: OpenAIProviderConfig | null
): OpenAIProviderConfig => {
  const headers = headersFromEntries(input.headers);
  const models = buildModelAliases(input.models, true);
  const apiKeyEntries =
    input.apiKeyEntries
      ?.map((entry, index) => {
        const fallbackApiKey =
          entry.existingApiKey?.trim() || existing?.apiKeyEntries?.[index]?.apiKey?.trim() || '';
        return {
          apiKey: entry.apiKey.trim() || fallbackApiKey,
          sourceIndex: entry.sourceIndex,
          proxyUrl: entry.proxyUrl.trim() || undefined,
          weight: entry.weight,
          authIndex: entry.authIndex?.trim() || undefined,
        };
      })
      .filter((entry) => entry.apiKey) ?? [];

  return {
    ...(existing ?? {}),
    name: input.name.trim(),
    baseUrl: input.baseUrl.trim(),
    prefix: input.prefix.trim() || undefined,
    apiKeyEntries,
    disabled: input.disabled,
    ...pickProviderBehavior(input, 'openaiCompatibility'),
    disableCooling: input.disableCooling,
    ...(input.runtimePolicy ? buildRuntimePolicy(input.runtimePolicy) : {}),
    headers: Object.keys(headers).length ? headers : undefined,
    models: models.length ? models : undefined,
    priority: input.priority,
  };
};

const sponsorEntryApiKey = (entry: SponsorKeyEntryInput): string =>
  entry.apiKey.trim() || entry.existingApiKey?.trim() || '';

const buildSponsorOpenAIConfig = (
  entry: SponsorKeyEntryInput,
  providerName: string,
  getProtocolUrls: (value: string | undefined | null) => SponsorProtocolUrls,
  existing?: OpenAIProviderConfig
): OpenAIProviderConfig => {
  const urls = getProtocolUrls(entry.baseUrl);
  const models = buildModelAliases(entry.models, true);
  const apiKey = sponsorEntryApiKey(entry);
  const firstExistingEntry = existing?.apiKeyEntries?.[0];
  const apiKeyEntries = apiKey
    ? [
        {
          ...(firstExistingEntry ?? {}),
          apiKey,
          proxyUrl: entry.proxyUrl.trim() || undefined,
          weight: entry.weight,
        },
      ]
    : [];

  return {
    ...(existing ?? {}),
    name: providerName,
    baseUrl: urls.openai,
    ...pickProviderBehavior(entry, 'openaiCompatibility'),
    prefix: entry.prefix.trim() || undefined,
    disabled: entry.disabled,
    disableCooling: entry.disableCooling,
    ...(entry.runtimePolicy ? buildRuntimePolicy(entry.runtimePolicy) : {}),
    priority: entry.priority,
    apiKeyEntries,
    models: models.length ? models : undefined,
  };
};

const buildSponsorProviderKeyConfig = (
  entry: SponsorKeyEntryInput,
  protocol: 'claude' | 'codex' | 'gemini',
  getProtocolUrls: (value: string | undefined | null) => SponsorProtocolUrls,
  existing?: ProviderKeyConfig
): ProviderKeyConfig => {
  const urls = getProtocolUrls(entry.baseUrl);
  const models = buildModelAliases(entry.models);
  const apiKey = sponsorEntryApiKey(entry);
  const excluded = entry.disabled
    ? withDisableAllModelsRule(stripDisableAllModelsRule(existing?.excludedModels))
    : withoutDisableAllModelsRule(existing?.excludedModels);

  return {
    ...(existing ?? {}),
    apiKey,
    baseUrl: sponsorProtocolUrl(urls, protocol),
    ...pickProviderBehavior(entry, protocol),
    proxyUrl: entry.proxyUrl.trim() || undefined,
    prefix: entry.prefix.trim() || undefined,
    priority: entry.priority,
    weight: entry.weight,
    disableCooling: entry.disableCooling,
    ...(entry.runtimePolicy ? buildRuntimePolicy(entry.runtimePolicy) : {}),
    excludedModels: excluded,
    models: models.length ? models : undefined,
  };
};

const normalizeSponsorKeyEntries = (
  entries: SponsorKeyEntryInput[] | undefined
): SponsorKeyEntryInput[] => (entries ?? []).filter((entry) => sponsorEntryApiKey(entry));

const sponsorKeyFamilies = ['gemini', 'codex', 'claude'] as const;

const toggleSponsorConfig = async (raw: SponsorProviderRaw, disabled: boolean) => {
  for (const family of sponsorKeyFamilies) {
    for (const { config } of raw[family]) {
      const excludedModels = disabled
        ? withDisableAllModelsRule(config.excludedModels)
        : withoutDisableAllModelsRule(config.excludedModels);
      await providersApi.updateKey(family, config.apiKey, config.baseUrl, {
        ...config,
        excludedModels,
      });
    }
  }
  for (const item of raw.openai) {
    await providersApi.updateOpenAIProviderDisabled(item.index, disabled, item.config.source);
  }
};

export const buildProviderGroups = (config: Config): ProviderGroup[] =>
  PROVIDER_BRAND_ORDER.reduce<ProviderGroup[]>((groups, brand) => {
    let resources: ProviderResource[];
    switch (brand) {
      case 'gemini':
        resources = (config.geminiApiKeys ?? []).reduce<ProviderResource[]>((out, item, index) => {
          if (!isQiniuCloudGeminiProvider(item)) {
            out.push(geminiToResource(item, index));
          }
          return out;
        }, []);
        break;
      case 'interactions':
        resources = (config.interactionsApiKeys ?? []).map((item, index) =>
          interactionsToResource(item, index)
        );
        break;
      case 'codex':
        resources = (config.codexApiKeys ?? []).reduce<ProviderResource[]>((out, item, index) => {
          if (
            !isApiKeyFunCodexProvider(item) &&
            !isFennoAICodexProvider(item) &&
            !isQiniuCloudCodexProvider(item) &&
            !isKimiCodexProvider(item)
          ) {
            out.push(codexToResource(item, index));
          }
          return out;
        }, []);
        break;
      case 'meta':
        resources = (config.metaApiKeys ?? []).map((item, index) => metaToResource(item, index));
        break;
      case 'xai':
        resources = (config.xaiApiKeys ?? []).map((item, index) => xaiToResource(item, index));
        break;
      case 'claude':
        resources = (config.claudeApiKeys ?? []).reduce<ProviderResource[]>((out, item, index) => {
          if (
            !isApiKeyFunClaudeProvider(item) &&
            !isFennoAIClaudeProvider(item) &&
            !isQiniuCloudClaudeProvider(item) &&
            !isKimiClaudeProvider(item)
          ) {
            out.push(claudeToResource(item, index));
          }
          return out;
        }, []);
        break;
      case 'vertex':
        resources = (config.vertexApiKeys ?? []).map((item, index) =>
          vertexToResource(item, index)
        );
        break;
      case 'openaiCompatibility':
        resources = (config.openaiCompatibility ?? []).reduce<ProviderResource[]>(
          (out, item, index) => {
            if (
              !isApiKeyFunOpenAIProvider(item) &&
              !isQiniuCloudOpenAIProvider(item) &&
              !isKimiOpenAIProvider(item)
            ) {
              out.push(openaiToResource(item, index));
            }
            return out;
          },
          []
        );
        break;
      case 'apikeyFun': {
        const sponsorResource = apiKeyFunToResource(buildApiKeyFunRaw(config));
        resources = sponsorResource ? [sponsorResource] : [];
        break;
      }
      case 'fennoAI': {
        const sponsorResource = fennoAIToResource(buildFennoAIRaw(config));
        resources = sponsorResource ? [sponsorResource] : [];
        break;
      }
      case 'qiniuCloud': {
        const sponsorResource = qiniuCloudToResource(buildQiniuCloudRaw(config));
        resources = sponsorResource ? [sponsorResource] : [];
        break;
      }
      case 'kimi': {
        const sponsorResource = kimiToResource(buildKimiRaw(config));
        resources = sponsorResource ? [sponsorResource] : [];
        break;
      }
      default:
        return groups;
    }
    groups.push({
      id: brand,
      resources,
    });
    return groups;
  }, []);

/* -------------------------------------------------------------------------- */
/* hook                                                                       */
/* -------------------------------------------------------------------------- */

export function useProviderWorkbench(): UseProviderWorkbenchResult {
  const connectionStatus = useAuthStore((s) => s.connectionStatus);
  const sessionRevision = useAuthStore((s) => s.sessionRevision);
  const config = useConfigStore((s) => s.config);
  const fetchConfig = useConfigStore((s) => s.fetchConfig);
  const updateConfigValue = useConfigStore((s) => s.updateConfigValue);
  const isCacheValid = useConfigStore((s) => s.isCacheValid);

  const [isPending, setIsPending] = useState<boolean>(() => !isCacheValid());
  const [isFetching, setIsFetching] = useState<boolean>(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [mutating, setMutating] = useState<boolean>(false);
  const [fetchedAt, setFetchedAt] = useState<string>(() => new Date().toISOString());

  const fetchedSession = useRef<number | null>(null);

  const connected = connectionStatus === 'connected';

  const refetch = useCallback(async () => {
    const current = () => useAuthStore.getState().sessionRevision === sessionRevision;
    if (!current()) return;
    setIsFetching(true);
    setErrorMessage(null);
    try {
      const [configResult, vertexResult, openaiResult] = await Promise.allSettled([
        fetchConfig(true),
        providersApi.getVertexConfigs(),
        providersApi.getOpenAIProviders(),
      ]);
      if (!current()) return;
      if (configResult.status !== 'fulfilled') {
        throw configResult.reason;
      }
      if (vertexResult.status === 'fulfilled') {
        updateConfigValue('vertex-api-key', vertexResult.value || []);
      }
      if (openaiResult.status === 'fulfilled') {
        updateConfigValue('openai-compatibility', openaiResult.value || []);
      }
      setFetchedAt(new Date().toISOString());
    } catch (err) {
      if (current()) setErrorMessage(getErrorMessage(err) || 'Failed to load providers');
    } finally {
      if (current()) {
        setIsPending(false);
        setIsFetching(false);
      }
    }
  }, [fetchConfig, updateConfigValue, sessionRevision]);

  const refreshSnapshot = useCallback(() => {
    setFetchedAt(new Date().toISOString());
  }, []);

  useEffect(() => {
    if (fetchedSession.current === sessionRevision) return;
    if (!connected) return;
    fetchedSession.current = sessionRevision;
    refetch().catch(() => {});
  }, [connected, refetch, sessionRevision]);

  /* ------------------- snapshot 计算 ------------------- */

  const snapshot = useMemo<ProviderSnapshot | null>(() => {
    if (!config) return null;
    return {
      fetchedAt,
      groups: buildProviderGroups(config),
    };
  }, [config, fetchedAt]);

  /* ------------------- mutations ------------------- */

  const persistSponsorConfig = useCallback(
    async (brand: SponsorProviderBrand, input: ProviderEntryFormInput) => {
      const definition = getSponsorProviderDefinition(brand);
      const raw =
        brand === 'apikeyFun'
          ? buildApiKeyFunRaw(config)
          : brand === 'fennoAI'
            ? buildFennoAIRaw(config)
            : brand === 'qiniuCloud'
              ? buildQiniuCloudRaw(config)
              : buildKimiRaw(config);
      const entries = normalizeSponsorKeyEntries(input.sponsorKeyEntries);
      const openaiEntry = entries.find((entry) => entry.protocol === 'openai');
      for (const family of sponsorKeyFamilies) {
        if (family === 'gemini' && !definition.protocols.includes(family)) continue;
        const entry = entries.find((candidate) => candidate.protocol === family);
        if (!entry) {
          for (const { config } of raw[family]) {
            await providersApi.deleteKey(family, config.apiKey, config.baseUrl, config.source);
          }
          continue;
        }
        const current = raw[family][0]?.config;
        const next = buildSponsorProviderKeyConfig(
          entry,
          family,
          definition.getProtocolUrls,
          current
        );
        if (current) {
          await providersApi.updateKey(family, current.apiKey, current.baseUrl, {
            ...next,
            source: current.source,
          });
        } else {
          await providersApi.createKey(family, next);
        }
      }

      const currentOpenAI = raw.openai[0];
      if (openaiEntry) {
        const next = buildSponsorOpenAIConfig(
          openaiEntry,
          definition.providerName,
          definition.getProtocolUrls,
          currentOpenAI?.config
        );
        if (currentOpenAI) {
          await providersApi.updateOpenAIProvider(
            currentOpenAI.config.name,
            currentOpenAI.index,
            next
          );
        } else {
          await providersApi.createOpenAIProvider(next);
        }
      } else if (currentOpenAI) {
        await providersApi.deleteOpenAIProvider(currentOpenAI.index, currentOpenAI.config.source);
      }
    },
    [config]
  );

  const createProvider = useCallback(
    async (brand: ProviderBrand, input: ProviderEntryFormInput) => {
      setMutating(true);
      try {
        if (brand === 'openaiCompatibility') {
          await providersApi.createOpenAIProvider(buildOpenAIConfig(input));
        } else if (isMultiProtocolSponsorBrand(brand)) {
          await runSponsorMutationWithRecovery(() => persistSponsorConfig(brand, input), refetch);
        } else {
          await providersApi.createKey(brand, buildProviderKeyConfig(brand, input));
        }
        await refetch();
      } finally {
        setMutating(false);
      }
    },
    [persistSponsorConfig, refetch]
  );

  const updateProvider = useCallback(
    async (resource: ProviderResource, input: ProviderEntryFormInput) => {
      setMutating(true);
      try {
        if (resource.brand === 'openaiCompatibility') {
          const { selector, raw } = resource;
          await providersApi.updateOpenAIProvider(
            selector.name,
            selector.index,
            buildOpenAIConfig(input, raw)
          );
        } else if (isSponsorResource(resource)) {
          await runSponsorMutationWithRecovery(
            () => persistSponsorConfig(resource.brand, input),
            refetch
          );
        } else if (resource.brand === resource.selector.brand) {
          const { brand, selector, raw } = resource;
          await providersApi.updateKey(
            brand,
            selector.apiKey,
            selector.baseUrl,
            buildProviderKeyConfig(brand, input, raw)
          );
        }
        await refetch();
      } finally {
        setMutating(false);
      }
    },
    [persistSponsorConfig, refetch]
  );

  const deleteProvider = useCallback(
    async (resource: ProviderResource) => {
      setMutating(true);
      try {
        if (resource.brand === 'openaiCompatibility') {
          const { selector: sel, raw } = resource;
          await providersApi.deleteOpenAIProvider(sel.index, raw.source);
          const next = (config?.openaiCompatibility ?? []).filter(
            (item, index) => (item.sourceIndex ?? index) !== sel.index
          );
          updateConfigValue('openai-compatibility', next);
        } else if (isSponsorResource(resource)) {
          await runSponsorMutationWithRecovery(async () => {
            const raw = resource.raw;
            for (const family of sponsorKeyFamilies) {
              for (const { config } of raw[family]) {
                await providersApi.deleteKey(family, config.apiKey, config.baseUrl, config.source);
              }
            }
            const openAIIndices = raw.openai
              .map((item) => item.index)
              .sort((left, right) => right - left);
            for (const index of openAIIndices) {
              await providersApi.deleteOpenAIProvider(
                index,
                raw.openai.find((item) => item.index === index)?.config.source
              );
            }
          }, refetch);
        } else {
          const { selector: sel, raw } = resource;
          await providersApi.deleteKey(sel.brand, sel.apiKey, sel.baseUrl, raw.source);
          const next = (config?.[`${sel.brand}ApiKeys`] ?? []).filter((_, i) => i !== sel.index);
          updateConfigValue(`${sel.brand}-api-key`, next);
        }
        await refetch();
      } finally {
        setMutating(false);
      }
    },
    [config, refetch, updateConfigValue]
  );

  const toggleDisabled = useCallback(
    async (resource: ProviderResource, disabled: boolean) => {
      setMutating(true);
      try {
        if (resource.brand === 'openaiCompatibility') {
          await providersApi.updateOpenAIProviderDisabled(
            resource.selector.index,
            disabled,
            resource.raw.source
          );
        } else if (isSponsorResource(resource)) {
          await runSponsorMutationWithRecovery(
            () => toggleSponsorConfig(resource.raw, disabled),
            refetch
          );
        } else if (resource.brand === resource.selector.brand) {
          const { brand, selector, raw } = resource;
          const excludedModels = disabled
            ? withDisableAllModelsRule(raw.excludedModels)
            : withoutDisableAllModelsRule(raw.excludedModels);
          await providersApi.updateKey(brand, selector.apiKey, selector.baseUrl, {
            ...raw,
            excludedModels,
          });
        }
        await refetch();
      } finally {
        setMutating(false);
      }
    },
    [refetch]
  );

  return {
    connected,
    isPending,
    isFetching,
    isError: Boolean(errorMessage),
    errorMessage,
    snapshot,
    refetch,
    createProvider,
    updateProvider,
    deleteProvider,
    toggleDisabled,
    mutating,
    refreshSnapshot,
  };
}
