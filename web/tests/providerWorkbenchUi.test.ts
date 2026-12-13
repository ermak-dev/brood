import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import {
  buildProviderGroups,
  useProviderWorkbench,
} from '@/features/providers/useProviderWorkbench';
import { apiClient } from '@/services/api/client';
import { useConfigStore } from '@/stores/useConfigStore';
import { describe, expect, test } from 'bun:test';
import { readFileSync } from 'node:fs';
import { providersApi } from '../src/services/api/providers';

describe('provider workbench editing surface', () => {
  test('keeps normal credential editing without a raw group JSON editor', () => {
    const source = readFileSync(
      new URL('../src/features/providers/ProvidersWorkbenchPage.tsx', import.meta.url),
      'utf8'
    );
    expect(source).not.toContain('ProviderGroupsEditor');
    expect(source).toContain('<ProviderSheet');
    expect(providersApi).not.toHaveProperty('replaceGroups');
    expect(providersApi.updateKey).toBeFunction();
  });

  test('omits the group explanation from provider forms and locales', () => {
    const source = readFileSync(
      new URL('../src/features/providers/sheets/ProviderSheet.tsx', import.meta.url),
      'utf8'
    );
    expect(source).not.toContain('providersPage.groups.rowHint');
    for (const locale of ['en', 'zh-CN', 'zh-TW', 'ru']) {
      const messages = JSON.parse(
        readFileSync(new URL(`../src/i18n/locales/${locale}.json`, import.meta.url), 'utf8')
      );
      expect(messages.providersPage.groups).toBeUndefined();
    }
  });
});

function workbench() {
  let result!: ReturnType<typeof useProviderWorkbench>;
  function Probe() {
    result = useProviderWorkbench();
    return null;
  }
  renderToStaticMarkup(createElement(Probe));
  return result;
}

test('one workbench refresh publishes all families from one cacheable document', async () => {
  const original = apiClient.get;
  const paths: string[] = [];
  const raw = {
    'api-keys': {
      vertex: [{ keys: [{ 'api-key': 'vertex-fixture' }] }],
      'openai-compatibility': [{ name: 'fixture', 'base-url': 'https://example.test', keys: [] }],
    },
  };
  const store = useConfigStore.getState();
  store.clearCache();
  try {
    apiClient.get = (async (path: string) => {
      paths.push(path);
      return raw;
    }) as typeof apiClient.get;
    await workbench().refetch();
    expect(paths).toEqual(['/config']);
    expect(store.isCacheValid()).toBe(true);
    const config = useConfigStore.getState().config;
    expect(config?.raw).toBe(raw);
    expect(config?.vertexApiKeys?.[0].apiKey).toBe('vertex-fixture');
    expect(config?.openaiCompatibility?.[0].name).toBe('fixture');
  } finally {
    apiClient.get = original;
    store.clearCache();
  }
});

test('post-write refresh does not join an older workbench read', async () => {
  const store = useConfigStore.getState();
  const originalGet = apiClient.get;
  const originalUpdate = providersApi.updateKey;
  const pending = Promise.withResolvers<unknown>();
  const latest = {
    'api-keys': { codex: [{ keys: [{ 'api-key': 'fixture', 'excluded-models': ['*'] }] }] },
  };
  let reads = 0;
  store.clearCache();
  try {
    apiClient.get = (async () =>
      ++reads === 1 ? pending.promise : latest) as typeof apiClient.get;
    providersApi.updateKey = async () => {};
    const { refetch, toggleDisabled } = workbench();
    const old = refetch();
    const row = buildProviderGroups({ codexApiKeys: [{ apiKey: 'fixture' }] }).find(
      (group) => group.id === 'codex'
    )!.resources[0];
    const write = toggleDisabled(row, true);
    await Promise.resolve();
    pending.resolve({});
    await Promise.all([old, write]);
    expect(reads).toBe(2);
    expect(useConfigStore.getState().config?.raw).toBe(latest);
  } finally {
    apiClient.get = originalGet;
    providersApi.updateKey = originalUpdate;
    store.clearCache();
  }
});
