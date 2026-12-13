import type { ComponentType } from 'react';
import {
  IconCode,
  IconKey,
  IconNetwork,
  IconSatellite,
  IconScrollText,
  IconShield,
  IconSlidersHorizontal,
  type IconProps,
} from '@/components/ui/icons';
import type { VisualConfigFieldPath } from '@/types/visualConfig';
import { CONFIG_FIELD_SEARCH_INDEX, type VisualSectionId } from './searchIndex';

/** 编辑模式：可视化表单 or YAML 源码。 */
export type ConfigEditorMode = 'visual' | 'source';

/** 顶部 tabs：'common'（常用，原简单模式的继任者）+ 6 个正典分区。 */
export type ConfigTabId = 'common' | VisualSectionId;

export const CONFIG_SECTION_IDS = [
  'connectivity',
  'network',
  'logging',
  'streaming',
  'advanced',
  'payload',
] as const satisfies readonly VisualSectionId[];

export const CONFIG_TAB_IDS: readonly ConfigTabId[] = ['common', ...CONFIG_SECTION_IDS];

/** 分区序号（01–06）。常用 tab 是别名视图，不占序号。 */
export const SECTION_INDEX_LABELS: Record<VisualSectionId, string> = {
  connectivity: '01',
  network: '02',
  logging: '03',
  streaming: '04',
  advanced: '05',
  payload: '06',
};

export const CONFIG_TAB_ICONS: Record<ConfigTabId, ComponentType<IconProps>> = {
  common: IconSlidersHorizontal,
  connectivity: IconKey,
  network: IconNetwork,
  logging: IconScrollText,
  streaming: IconSatellite,
  advanced: IconShield,
  payload: IconCode,
};

/** 常用 tab 的 6 个字段（原简单模式），渲染源与正典分区共享（fields/sharedFields.tsx）。 */
export const COMMON_FIELD_IDS = [
  'host',
  'port',
  'apiKeys',
  'proxyUrl',
  'debug',
  'loggingToFile',
] as const;

/**
 * 每个分区承载的校验字段路径（tab 错误徽章的分桶依据）。
 * payload 的校验不走字段路径，由 hasPayloadValidationErrors 旗标补记。
 */
export const SECTION_VALIDATION_FIELDS: Record<VisualSectionId, readonly VisualConfigFieldPath[]> =
  {
    connectivity: ['port', 'trustedProxies', 'discoveryServiceType'],
    network: [
      'requestRetry',
      'maxRetryCredentials',
      'maxRetryInterval',
      'authAutoRefreshWorkers',
      'transientErrorCooldownSeconds',
      'videoResultAuthCacheTTL',
    ],
    logging: ['errorLogsMaxFiles', 'logsMaxTotalSizeMb', 'redisUsageQueueRetentionSeconds'],
    streaming: [
      'streaming.keepaliveSeconds',
      'streaming.bootstrapRetries',
      'streaming.nonstreamKeepaliveInterval',
    ],
    advanced: [
      'claudeHeaderTimezone',
      'codexStreamBootstrapTimeout',
      'antigravityConnectionPoolIdleTimeout',
      'antigravityConnectionPoolMaxIdleConnsPerHost',
      'codexLiveMediaRelayMaxSessions',
      'codexLiveMediaRelayPublicIP',
      'codexLiveMediaRelayUDPPortMin',
      'codexLiveMediaRelayUDPPortMax',
      'codexLiveMediaRelayICEServers',
    ],
    payload: [],
  };

const valueAliases: Partial<Record<string, string>> = {
  apiKeys: 'apiKeysText',
  streamingKeepaliveSeconds: 'streaming.keepaliveSeconds',
  streamingBootstrapRetries: 'streaming.bootstrapRetries',
  streamingNonstreamKeepalive: 'streaming.nonstreamKeepaliveInterval',
};

export const FIELD_VALUE_KEYS: Record<string, readonly string[]> = Object.fromEntries(
  CONFIG_FIELD_SEARCH_INDEX.map(({ fieldId }) => [fieldId, [valueAliases[fieldId] ?? fieldId]])
);

/** tab / tabpanel 的 DOM id：单点定义，ConfigTabs 与页面侧面板用同一函数生成 aria 关联。 */
export const configTabDomId = (id: ConfigTabId) => `config-tab-${id}`;
export const configPanelDomId = (id: ConfigTabId) => `config-panel-${id}`;

/** localStorage 键：mode 沿用旧键（'visual' | 'source' 值域不变）；section 为新键。 */
export const CONFIG_MODE_STORAGE_KEY = 'config-management:tab';
export const CONFIG_SECTION_STORAGE_KEY = 'config-management:section';
/** 旧「简单/完整」双模式的持久化键，模式轴已删除；挂载时清理。 */
export const LEGACY_EDITOR_MODE_STORAGE_KEY = 'config-management:editor-mode';
