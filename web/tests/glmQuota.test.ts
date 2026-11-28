// FEATURE: Квоты GLM для настроенных ключей.
// SPEC: Остаток и сброс по окнам, отдельная ошибка ключа, без вымышленных аккаунтов.
import { beforeAll, expect, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import i18n from '@/i18n';
import { GlmQuotaCards } from '@/features/quota/components/GlmQuotaCards';

beforeAll(() => i18n.changeLanguage('en'));

test('shows remaining quota and reset alongside an independent failed key', () => {
  const resetTime = '2027-01-10T12:00:00Z';
  const html = renderToStaticMarkup(
    createElement(GlmQuotaCards, {
      accounts: [
        {
          provider: 'zai',
          keyIndex: 0,
          buckets: [
            { window: '5h', remainingFraction: 0.375, resetTime },
            { window: 'weekly', remainingFraction: 0 },
          ],
        },
        { provider: 'zai', keyIndex: 1, buckets: [], error: 'Key rejected' },
      ],
    })
  );
  for (const text of [
    'zai #1',
    'zai #2',
    '5h',
    'weekly',
    '37.5% remaining',
    '0% remaining',
    resetTime,
    'Key rejected',
  ]) {
    expect(html).toContain(text);
  }
  expect(html.match(/<time\b/g)).toHaveLength(1);
});

test('renders no cards for an empty configuration', () => {
  expect(renderToStaticMarkup(createElement(GlmQuotaCards, { accounts: [] }))).toBe('');
});
