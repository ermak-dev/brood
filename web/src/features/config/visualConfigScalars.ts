import type { VisualConfigValues } from '@/types/visualConfig';

type KeysOfType<T> = {
  [K in keyof VisualConfigValues]: VisualConfigValues[K] extends T ? K : never;
}[keyof VisualConfigValues];

type ScalarField =
  | [KeysOfType<boolean>, string, 'boolean']
  | [KeysOfType<string>, string, 'string' | 'integer']
  | ['wsAuth', string, 'wsAuth']
  | ['antigravitySignatureCacheEnabled', string, 'signatureCache']
  | ['apiKeysText', string, 'apiKeys']
  | ['routingStrategy', string, 'strategy']
  | ['disableImageGeneration', string, 'imageMode'];

export type ScalarSection = {
  path: string[];
  // Только эти секции заменяют скаляр картой и удаляют пустую карту после записи.
  manageMap?: boolean;
  fields: ScalarField[];
};

// Порядок вставки новых ключей в документ сохраняем и относительно списков.
export const CONNECTION_SECTIONS = [
  {
    path: ['server'],
    fields: [
      ['host', 'host', 'string'],
      ['port', 'port', 'integer'],
    ],
  },
  {
    path: ['server', 'tls'],
    manageMap: true,
    fields: [
      ['tlsEnable', 'enable', 'boolean'],
      ['tlsCert', 'cert', 'string'],
      ['tlsKey', 'key', 'string'],
    ],
  },
  {
    path: ['management'],
    manageMap: true,
    fields: [
      ['rmAllowRemote', 'allow-remote', 'boolean'],
      ['rmSecretKey', 'secret-key', 'string'],
      ['rmDisableControlPanel', 'disable-control-panel', 'boolean'],
      ['rmDisableAutoUpdatePanel', 'disable-auto-update-panel', 'boolean'],
      ['rmPanelRepo', 'panel-github-repository', 'string'],
    ],
  },
  { path: ['oauth'], fields: [['authDir', 'auth-dir', 'string']] },
  { path: ['access'], fields: [['apiKeysText', 'api-keys', 'apiKeys']] },
  { path: ['plugins'], manageMap: true, fields: [['pluginsEnabled', 'enabled', 'boolean']] },
] satisfies ScalarSection[];

export const REQUEST_SECTIONS = [
  { path: ['observability', 'logs'], fields: [['debug', 'debug', 'boolean']] },
  { path: ['server'], fields: [['commercialMode', 'commercial-mode', 'boolean']] },
  {
    path: ['observability', 'logs'],
    fields: [
      ['loggingToFile', 'logging-to-file', 'boolean'],
      ['logsMaxTotalSizeMb', 'logs-max-total-size-mb', 'integer'],
      ['errorLogsMaxFiles', 'error-logs-max-files', 'integer'],
    ],
  },
  {
    path: ['observability', 'usage'],
    fields: [
      ['usageStatisticsEnabled', 'usage-statistics-enabled', 'boolean'],
      ['redisUsageQueueRetentionSeconds', 'redis-usage-queue-retention-seconds', 'integer'],
    ],
  },
  { path: ['requests'], fields: [['proxyUrl', 'proxy-url', 'string']] },
  { path: ['routing'], fields: [['forceModelPrefix', 'force-model-prefix', 'boolean']] },
  { path: ['requests'], fields: [['passthroughHeaders', 'passthrough-headers', 'boolean']] },
  {
    path: ['routing', 'retry'],
    fields: [
      ['requestRetry', 'request-retry', 'integer'],
      ['maxRetryCredentials', 'max-retry-credentials', 'integer'],
      ['maxRetryInterval', 'max-retry-interval', 'integer'],
    ],
  },
  { path: ['routing', 'cooldown'], fields: [['disableCooling', 'disable-cooling', 'boolean']] },
  {
    path: ['multimedia'],
    fields: [
      ['disableImageGeneration', 'disable-image-generation', 'imageMode'],
      ['gptImage2BaseModel', 'gpt-image-2-base-model', 'string'],
    ],
  },
  { path: ['oauth'], fields: [['authAutoRefreshWorkers', 'auth-auto-refresh-workers', 'integer']] },
  { path: ['oauth', 'providers', 'aistudio'], fields: [['wsAuth', 'ws-auth', 'wsAuth']] },
] satisfies ScalarSection[];

export const PROVIDER_SECTIONS = [
  {
    path: ['oauth', 'providers', 'antigravity'],
    fields: [
      ['antigravitySignatureCacheEnabled', 'signature-cache-enabled', 'signatureCache'],
      ['antigravitySignatureBypassStrict', 'signature-bypass-strict', 'boolean'],
    ],
  },
  {
    path: ['upstream', 'claude', 'header-defaults'],
    manageMap: true,
    fields: [
      ['claudeHeaderUserAgent', 'user-agent', 'string'],
      ['claudeHeaderPackageVersion', 'package-version', 'string'],
      ['claudeHeaderRuntimeVersion', 'runtime-version', 'string'],
      ['claudeHeaderOs', 'os', 'string'],
      ['claudeHeaderArch', 'arch', 'string'],
      ['claudeHeaderTimeout', 'timeout', 'string'],
      ['claudeHeaderStabilizeDeviceProfile', 'stabilize-device-profile', 'boolean'],
    ],
  },
  {
    path: ['oauth', 'providers', 'codex', 'header-defaults'],
    manageMap: true,
    fields: [
      ['codexHeaderUserAgent', 'user-agent', 'string'],
      ['codexHeaderBetaFeatures', 'beta-features', 'string'],
    ],
  },
  {
    path: ['oauth', 'providers', 'antigravity'],
    manageMap: true,
    fields: [['quotaAntigravityCredits', 'antigravity-credits', 'boolean']],
  },
  {
    path: ['routing'],
    manageMap: true,
    fields: [
      ['routingStrategy', 'strategy', 'strategy'],
      ['routingSessionAffinity', 'session-affinity', 'boolean'],
      ['routingSessionAffinityTTL', 'session-affinity-ttl', 'string'],
    ],
  },
] satisfies ScalarSection[];

export const SCALAR_SECTIONS = [...CONNECTION_SECTIONS, ...REQUEST_SECTIONS, ...PROVIDER_SECTIONS];
export type ScalarValues = Pick<
  VisualConfigValues,
  (typeof SCALAR_SECTIONS)[number]['fields'][number][0]
>;
