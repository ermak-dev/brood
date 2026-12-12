import { expect, test } from 'bun:test';
import { PROVIDER_BRAND_ORDER, PROVIDER_DESCRIPTORS } from '../src/features/providers/descriptors';

test('provider forms expose the supported controls for each brand', () => {
  expect(Object.keys(PROVIDER_DESCRIPTORS).sort()).toEqual([...PROVIDER_BRAND_ORDER].sort());
  for (const id of PROVIDER_BRAND_ORDER) {
    const simple = ['apikeyFun', 'fennoAI', 'qiniuCloud', 'kimi'].includes(id);
    const compatibility = id === 'openaiCompatibility';
    const websockets = id === 'codex' || id === 'xai';
    expect(PROVIDER_DESCRIPTORS[id]).toEqual({
      id,
      supportsRequestScopedErrors: id !== 'vertex',
      supportsName: compatibility,
      supportsApiKey: !compatibility,
      supportsDisabled: true,
      supportsBaseUrl: !simple,
      baseUrlRequired: websockets || compatibility,
      supportsProxyUrl: !compatibility,
      supportsPrefix: true,
      supportsModels: !simple,
      supportsHeaders: !simple,
      supportsExcludedModels: !simple && !compatibility,
      supportsPriority: true,
      supportsTestModel: !simple && id !== 'vertex',
      supportsWebsockets: websockets,
      supportsCloak: id === 'claude',
      supportsApiKeyEntries: compatibility,
      sheetSize: compatibility ? 'lg' : 'md',
    });
  }
});
