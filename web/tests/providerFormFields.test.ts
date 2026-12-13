import { expect, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import i18n from '@/i18n';
import { providerKeyToResource } from '@/features/providers/adapters';
import { BaseProviderForm } from '@/features/providers/sheets/forms/BaseProviderForm';
import { SponsorProviderForm } from '@/features/providers/sheets/forms/SponsorProviderForm';
import { MAX_CREDENTIAL_WEIGHT } from '@/utils/credentialWeight';
import { validateWeights } from '@/features/providers/sheets/forms/providerFormDraft';

test('weight validation checks all entries for integers before reporting the upper bound', () => {
  const max = MAX_CREDENTIAL_WEIGHT;
  expect(validateWeights([undefined, 0, max], i18n.t)).toBeNull();
  expect(validateWeights([max + 1, 0.5], i18n.t)).toBe(
    i18n.t('providersPage.form.validation.weightInteger')
  );
  expect(validateWeights([undefined, max + 1], i18n.t)).toBe(
    i18n.t('providersPage.form.validation.weightMax', { max })
  );
});

const props = {
  formId: 'provider',
  mode: 'create' as const,
  resource: null,
  mutating: true,
  onSubmit: async () => {},
};

test('single and grouped keys render blank, labeled, autofill-resistant and locked while saving', () => {
  const resource = providerKeyToResource('codex', { apiKey: 'saved-fixture', weight: 0 }, 0);
  const edit = renderToStaticMarkup(
    createElement(BaseProviderForm, { ...props, mode: 'edit', resource, brand: 'codex' })
  );
  const create = renderToStaticMarkup(
    createElement(SponsorProviderForm, { ...props, brand: 'apikeyFun' })
  );
  expect(edit).not.toContain('saved-fixture');
  expect(edit).toContain(i18n.t('providersPage.form.apiKeyEditPlaceholder'));
  expect(create).toContain(i18n.t('providersPage.form.apiKeyCreatePlaceholder'));
  expect(create).toContain(i18n.t('providersPage.sponsor.apiKeyHint'));
  for (const html of [edit, create]) {
    const password = html.match(/<input[^>]*type="password"[^>]*>/)?.[0] ?? '';
    const weight = html.match(/<input[^>]*-weight"[^>]*>/)?.[0] ?? '';
    for (const field of [password, weight]) {
      expect(field).toContain('disabled=""');
      expect(html).toContain(`for="${field.match(/id="([^"]+)"/)?.[1]}"`);
    }
    expect(password).toContain('value=""');
    expect(password).toContain('autoComplete="new-password"');
    for (const attr of ['data-1p-ignore', 'data-lpignore', 'data-bwignore']) {
      expect(password).toContain(`${attr}="true"`);
    }
    expect(html).toContain(`aria-label="${i18n.t('providersPage.form.showApiKey')}"`);
    expect(weight).toContain(`max="${MAX_CREDENTIAL_WEIGHT}"`);
    expect(weight).toContain('step="1"');
    expect(weight).toContain(html === edit ? 'value="0"' : 'value=""');
  }
});

test('model discovery stays capability-gated for base providers and available per sponsor key', () => {
  const discover = i18n.t('providersPage.discovery.openButton');
  const vertex = renderToStaticMarkup(
    createElement(BaseProviderForm, { ...props, brand: 'vertex' })
  );
  expect(vertex).toContain(i18n.t('providersPage.form.modelsSection'));
  expect(vertex).not.toContain(discover);
  for (const html of [
    renderToStaticMarkup(createElement(BaseProviderForm, { ...props, brand: 'codex' })),
    renderToStaticMarkup(createElement(SponsorProviderForm, { ...props, brand: 'kimi' })),
  ]) {
    expect(html).toContain(discover);
  }
});
