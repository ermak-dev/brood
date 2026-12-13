import { expect, test } from 'bun:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import i18n from '@/i18n';
import { PayloadRulesEditor } from '@/features/config/components/blocks/PayloadRulesEditor';
import { PayloadFilterRulesEditor } from '@/features/config/components/blocks/PayloadFilterRulesEditor';

const onChange = () => {};
const label = (name: string) => i18n.t(`config_management.visual.payload_rules.${name}`);
const param = { id: 'p', path: 'body.a', valueType: 'boolean' as const, value: 'false' };
const model = {
  id: 'm',
  name: 'custom-model',
  match: [param],
  notMatch: [{ ...param, id: 'q', valueType: 'json' as const, value: '{bad' }],
};

test('raw assignments stay JSON while advanced conditions keep their own types and errors', () => {
  for (const rawJsonValues of [true, false]) {
    const html = renderToStaticMarkup(
      createElement(PayloadRulesEditor, {
        value: [{ id: 'r', models: [model], params: [param] }],
        rawJsonValues,
        onChange,
      })
    );
    expect(html.split(`aria-label="${label('param_type')}"`).length - 1).toBe(
      rawJsonValues ? 2 : 3
    );
    expect(html.split('<textarea').length - 1).toBe(rawJsonValues ? 2 : 1);
    expect(html).toContain(label('condition_value'));
    expect(html).toContain(label('param_value'));
    expect(html).toContain('error-box');
    expect(html.includes(label('value_raw_json').replaceAll('"', '&quot;'))).toBe(rawJsonValues);
  }
});

test('filter rules keep path-only parameters and do not render advanced assignment controls', () => {
  const html = renderToStaticMarkup(
    createElement(PayloadFilterRulesEditor, {
      value: [{ id: 'f', models: [model], params: ['body.remove'] }],
      onChange,
    })
  );
  expect(html).toContain('body.remove');
  expect(html).toContain('custom-model');
  expect(html).not.toContain(label('condition_value'));
  expect(html).not.toContain(label('param_type'));
});
