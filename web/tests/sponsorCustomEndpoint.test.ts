import { classifySponsors } from '@/features/providers/sponsorDefinitions';
import { describe, expect, test } from 'bun:test';
import { openaiToResource } from '../src/features/providers/adapters';
import {
  QINIU_CLOUD_BASE_URL_OPTIONS,
  QINIU_CLOUD_PROVIDER_NAME,
} from '../src/features/providers/qiniuCloud';
import {
  APIKEY_FUN_OPENAI_BASE_URL,
  APIKEY_FUN_PROVIDER_NAME,
} from '../src/features/providers/sponsor';
import { normalizeConfigResponse } from '../src/services/api/transformers';

const openAIConfig = (name: string, baseUrl: string) => ({
  openaiCompatibility: [
    {
      name,
      baseUrl,
      apiKeyEntries: [{ apiKey: 'test-key' }],
    },
  ],
});

const customOpenAIConfig = (name: string) => openAIConfig(name, 'https://gateway.example.com/v1');

const mixedOpenAIConfig = (name: string, officialBaseUrl: string) => ({
  openaiCompatibility: [
    {
      name,
      baseUrl: officialBaseUrl,
      apiKeyEntries: [{ apiKey: 'official-key' }],
    },
    {
      name,
      baseUrl: 'https://gateway.example.com/v1',
      apiKeyEntries: [{ apiKey: 'custom-key' }],
    },
  ],
});

describe('sponsor custom endpoint isolation', () => {
  test('keeps APIKEY.FUN-named custom endpoints in the generic OpenAI group', () => {
    expect(
      classifySponsors(customOpenAIConfig(APIKEY_FUN_PROVIDER_NAME)).sponsors.apikeyFun.openai
    ).toEqual([]);
  });

  test('keeps Qiniu-named custom endpoints in the generic OpenAI group', () => {
    expect(
      classifySponsors(customOpenAIConfig(QINIU_CLOUD_PROVIDER_NAME)).sponsors.qiniuCloud.openai
    ).toEqual([]);
  });

  test('keeps same-name custom entries outside sponsor delete targets', () => {
    expect(
      classifySponsors(
        mixedOpenAIConfig(APIKEY_FUN_PROVIDER_NAME, APIKEY_FUN_OPENAI_BASE_URL)
      ).sponsors.apikeyFun.openai.map((item) => item.index)
    ).toEqual([0]);
    expect(
      classifySponsors(
        mixedOpenAIConfig(QINIU_CLOUD_PROVIDER_NAME, QINIU_CLOUD_BASE_URL_OPTIONS[0].openaiBaseUrl)
      ).sponsors.qiniuCloud.openai.map((item) => item.index)
    ).toEqual([0]);
  });

  test('keeps backend indexes when normalization filters an unnamed item', () => {
    const config = normalizeConfigResponse({
      'api-keys': {
        'openai-compatibility': [
          { 'base-url': 'https://invalid.example.com/v1', keys: [] },
          {
            name: APIKEY_FUN_PROVIDER_NAME,
            'base-url': APIKEY_FUN_OPENAI_BASE_URL,
            keys: [{ 'api-key': 'official-a' }],
          },
          {
            name: APIKEY_FUN_PROVIDER_NAME,
            'base-url': 'https://gateway.example.com/v1',
            keys: [{ 'api-key': 'custom-key' }],
          },
          {
            name: APIKEY_FUN_PROVIDER_NAME,
            'base-url': APIKEY_FUN_OPENAI_BASE_URL,
            keys: [{ 'api-key': 'official-b' }],
          },
        ],
      },
    });

    expect(config.openaiCompatibility?.map((item) => item.sourceIndex)).toEqual([1, 2, 3]);
    expect(classifySponsors(config).sponsors.apikeyFun.openai.map((item) => item.index)).toEqual([
      1, 3,
    ]);
    expect(openaiToResource(config.openaiCompatibility![1], 1).originalIndex).toBe(2);
  });

  test('still aggregates each sponsor official OpenAI endpoint', () => {
    expect(
      classifySponsors(openAIConfig('custom-name', APIKEY_FUN_OPENAI_BASE_URL)).sponsors.apikeyFun
        .openai.length
    ).toBe(1);
    expect(
      classifySponsors(openAIConfig('custom-name', QINIU_CLOUD_BASE_URL_OPTIONS[0].openaiBaseUrl))
        .sponsors.qiniuCloud.openai.length
    ).toBe(1);
  });
});
