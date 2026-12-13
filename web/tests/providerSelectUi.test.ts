import { expect, test } from 'bun:test';
import { readFileSync } from 'node:fs';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { Select } from '@/components/ui/Select';
import { ProviderCategoryList } from '@/features/providers/components/ProviderCategoryList';
import { providerKeyToResource } from '@/features/providers/adapters';
import '@/i18n';

test('Provider advanced editors consistently use the shared Select instead of native menus', () => {
  for (const file of [
    'RuntimePolicyEditor',
    'ProviderBehaviorEditor',
    'ModelAdvancedFields',
    'ErrorRulesEditor',
  ]) {
    const source = readFileSync(
      new URL(`../src/features/providers/sheets/forms/${file}.tsx`, import.meta.url),
      'utf8'
    );
    expect(source).toContain("import { Select } from '@/components/ui/Select'");
    expect(source).toContain('<Select');
    expect(source).not.toMatch(/<select[\s>]/);
    expect(source).not.toMatch(/<option[\s>]/);
  }
});

test('shared Select forwards validation, labels and disabled state to its trigger', () => {
  const markup = renderToStaticMarkup(
    createElement(Select, {
      id: 'rule-action',
      value: 'stop',
      options: [{ value: 'stop', label: 'Stop' }],
      onChange: () => {},
      ariaLabel: 'Action',
      ariaLabelledBy: 'action-label',
      ariaDescribedBy: 'action-error',
      ariaInvalid: true,
      disabled: true,
    })
  );
  expect(markup).not.toContain('<select');
  expect(markup).toContain('id="rule-action"');
  expect(markup).toContain('aria-haspopup="listbox"');
  expect(markup).toContain('aria-expanded="false"');
  expect(markup).toContain('aria-label="Action"');
  expect(markup).toContain('aria-labelledby="action-label"');
  expect(markup).toContain('aria-describedby="action-error"');
  expect(markup).toContain('aria-invalid="true"');
  expect(markup).toContain('disabled=""');
  expect(markup).toContain('>Stop</span>');
});

test('compact provider navigation shows the selected family and its active count', () => {
  const active = providerKeyToResource('codex', { apiKey: 'fixture' }, 0);
  const disabled = providerKeyToResource('codex', { apiKey: 'other', excludedModels: ['*'] }, 1);
  const render = (compact: boolean) =>
    renderToStaticMarkup(
      createElement(ProviderCategoryList, {
        compact,
        activeBrand: 'codex',
        onSelect: () => {},
        groups: [
          { id: 'gemini', resources: [] },
          { id: 'codex', resources: [active, disabled] },
        ],
      })
    );
  const compact = render(true);
  expect(compact).toContain('aria-haspopup="listbox"');
  expect(compact).toContain('Codex');
  expect(compact).toContain('1/2');
  expect(compact).not.toContain('<aside');
  const wide = render(false);
  expect(wide).toContain('aria-current="page"');
  expect(wide).toContain('Gemini');
  expect(wide).not.toContain('aria-haspopup="listbox"');
});
