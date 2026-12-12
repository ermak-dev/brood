import { expect, test } from 'bun:test';
import { createInstance } from 'i18next';
import { rolloutLabel } from '@/features/brood/rollout';
import en from '@/i18n/locales/en.json';

const i18n = createInstance();
await i18n.init({ lng: 'en', resources: { en: { translation: en } } });
const t = i18n.getFixedT('en');
const counts = { requested: 2, skipped: 3, unconfirmed: 1 };

test('legacy builds do not imply a rollout', () => {
  expect(rolloutLabel(undefined, t)).toBe('');
  expect(rolloutLabel({ state: '', ...counts }, t)).toBe('');
});

test('the report distinguishes requests from completed container changes', () => {
  const text = rolloutLabel({ state: 'partial', ...counts }, t);
  expect(text).toContain('2 requested');
  expect(text).toContain('3 skipped');
  expect(text).toContain('1 unconfirmed');
  expect(rolloutLabel({ state: 'disabled', ...counts }, t)).not.toContain('requested');
  expect(rolloutLabel({ state: 'interrupted', ...counts }, t)).toContain('interrupted');
});
