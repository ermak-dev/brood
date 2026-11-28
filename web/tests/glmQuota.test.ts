// FEATURE: GLM gateway keys share the plugin quota workbench.
// SPEC: Public per-key identities, plugin tariffs and both timeline windows.
import { expect, spyOn, test } from 'bun:test';
import i18n from '@/i18n';
import { glmQuotaFile } from '@/services/brood/glmQuota';
import { fetchPluginQuota } from '@/features/quota/providers/plugin/data';
import { buildTimelineLane } from '@/features/quota/quotaTimelineModel';
import { buildTabCounts, classifyQuotaFiles, filterEntriesBySearch } from '@/features/quota/logic';
import { getQuotaCacheKey } from '@/utils/quota/identity';

const first = { id: 'key/a', provider: 'zai', keyIndex: 0 };

test('counts and searches GLM alongside Codex and keeps individual key identities', () => {
  const a = glmQuotaFile(first);
  const b = glmQuotaFile({ ...first, id: 'key/b', keyIndex: 1 });
  const entries = classifyQuotaFiles([{ name: 'codex.json', type: 'codex' }, a, b]);
  expect(buildTabCounts(entries)).toMatchObject({ all: 3, plugin: 2, codex: 1 });
  expect(filterEntriesBySearch(entries, 'zai #2').map((entry) => entry.file)).toEqual([b]);
  expect(getQuotaCacheKey(a)).not.toBe(getQuotaCacheKey(b));
});

test('one encoded key read supplies the tariff and the 5h and weekly timeline lanes', async () => {
  const resetTime = '2027-01-10T12:00:00Z';
  const fetch = spyOn(globalThis, 'fetch').mockResolvedValue(
    Response.json({
      subscription: { plan: 'Max' },
      groups: [
        {
          displayName: 'GLM',
          buckets: [
            { window: '5h', remainingFraction: 0.4, resetTime },
            { window: 'weekly', remainingFraction: 0, resetTime },
          ],
        },
      ],
    })
  );
  try {
    const data = await fetchPluginQuota(glmQuotaFile(first), i18n.t);
    expect(fetch.mock.calls.map(([url, init]) => [url, init?.method])).toEqual([
      ['/api/admin/glm-quota/key%2Fa', 'GET'],
    ]);
    expect(data.subscription?.plan).toBe('Max');
    for (const [periodHours, remaining] of [
      [5, 40],
      [168, 0],
    ]) {
      expect(
        buildTimelineLane({
          name: 'key/a',
          displayName: 'GLM',
          provider: 'plugin',
          quota: { status: 'success', ...data },
          maxPeriodHours: periodHours,
        })
      ).toMatchObject({ periodHours, remaining, anchorMs: Date.parse(resetTime) });
    }
  } finally {
    fetch.mockRestore();
  }
});
