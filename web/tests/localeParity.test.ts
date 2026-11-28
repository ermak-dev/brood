import { describe, expect, test } from 'bun:test';

const flattenLeaves = (value: unknown, prefix = ''): Record<string, string> => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return prefix ? { [prefix]: String(value ?? '') } : {};
  }

  return Object.entries(value).reduce<Record<string, string>>((leaves, [key, child]) => {
    const path = prefix ? `${prefix}.${key}` : key;
    return { ...leaves, ...flattenLeaves(child, path) };
  }, {});
};

const interpolationTokens = (value: string): string[] => value.match(/\{\{[^}]+\}\}/g) ?? [];

describe('locale parity', () => {
  test.each(['ko', 'vi'])('%s covers English messages and interpolation tokens', async (locale) => {
    const english = flattenLeaves(await Bun.file('src/i18n/locales/en.json').json());
    const translated = flattenLeaves(await Bun.file(`src/i18n/locales/${locale}.json`).json());
    const singular = new Intl.PluralRules(locale).select(1);
    for (const [key, value] of Object.entries(english)) {
      // Для языков без отдельной формы единственного числа i18next выбирает _other.
      const target =
        !(key in translated) && key.endsWith('_one') && `${key.slice(0, -4)}_other` in english
          ? `${key.slice(0, -4)}_${singular}`
          : key;
      expect(translated[target], target).toBeDefined();
      expect(interpolationTokens(translated[target]).sort(), target).toEqual(
        interpolationTokens(value).sort()
      );
    }
  });
});
