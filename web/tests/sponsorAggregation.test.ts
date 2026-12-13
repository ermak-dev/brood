import { buildProviderGroups } from '@/features/providers/useProviderWorkbench';
import { APIKEY_FUN_OPENAI_BASE_URL } from '@/features/providers/sponsor';
import { FENNO_AI_BASE_URL_OPTIONS } from '@/features/providers/fennoAI';
import { describe, expect, test } from 'bun:test';
import { getSponsorAggregationConflict } from '../src/features/providers/sponsorDefinitions';
import type { SponsorProviderRaw } from '../src/features/providers/types';

const emptyRaw = (): SponsorProviderRaw => ({
  openai: [],
  claude: [],
  codex: [],
  gemini: [],
});

describe('sponsor aggregation safety', () => {
  test('detects multiple configs for one protocol', () => {
    const raw = emptyRaw();
    raw.codex = [
      { index: 0, config: { apiKey: 'first' } },
      { index: 1, config: { apiKey: 'second' } },
    ];

    expect(getSponsorAggregationConflict(raw)).toBe('multiple-configs');
  });

  test('detects multiple OpenAI API keys in one config', () => {
    const raw = emptyRaw();
    raw.openai = [
      {
        index: 0,
        config: {
          name: 'Sponsor',
          baseUrl: 'https://example.com/v1',
          apiKeyEntries: [{ apiKey: 'first' }, { apiKey: 'second' }],
        },
      },
    ];

    expect(getSponsorAggregationConflict(raw)).toBe('multiple-openai-keys');
  });

  test('allows the supported one-config-per-protocol shape', () => {
    const raw = emptyRaw();
    raw.codex = [{ index: 0, config: { apiKey: 'codex' } }];
    raw.openai = [
      {
        index: 0,
        config: {
          name: 'Sponsor',
          baseUrl: 'https://example.com/v1',
          apiKeyEntries: [{ apiKey: 'openai' }],
        },
      },
    ];

    expect(getSponsorAggregationConflict(raw)).toBeNull();
  });
});

test('overlapping sponsor matches keep each target and preserve generic row indexes', () => {
  const option = FENNO_AI_BASE_URL_OPTIONS[0];
  const previous = option.codexBaseUrl;
  try {
    Object.assign(option, { codexBaseUrl: APIKEY_FUN_OPENAI_BASE_URL });
    const shared = { apiKey: 'fixture', baseUrl: APIKEY_FUN_OPENAI_BASE_URL };
    const groups = buildProviderGroups({
      codexApiKeys: [shared, { apiKey: 'generic' }],
      xaiApiKeys: [shared],
    });
    const rows = (id: string) => groups.find((group) => group.id === id)!.resources;
    expect(rows('codex').map((row) => row.originalIndex)).toEqual([1]);
    expect(rows('xai').map((row) => row.originalIndex)).toEqual([0]);
    for (const id of ['apikeyFun', 'fennoAI']) {
      expect(rows(id)).toHaveLength(1);
      expect(rows(id)[0].selector).toMatchObject({ codexIndices: [0] });
    }
  } finally {
    Object.assign(option, { codexBaseUrl: previous });
  }
});
