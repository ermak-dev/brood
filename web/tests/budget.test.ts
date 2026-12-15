import { expect, test } from 'bun:test';
import { accessApi } from '../src/services/brood/access';

// FEATURE: бюджет проекта в панели администратора.
// SPEC: явное снятие лимита отличается от запрета новых агентов.
// IMPLEMENTATION: API передаёт ноль строкой и отсутствие лимита как null.
// RESULT: IMPLEMENTED
// STATUS: DONE
test('budget preserves zero and unlimited', async () => {
  const doc = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: { cookie: 'csrf=test' },
  });
  const original = globalThis.fetch;
  const calls: unknown[] = [];
  globalThis.fetch = (async (url, init) => {
    calls.push([String(url), init?.method, init?.body]);
    return new Response('{}', { status: 200 });
  }) as typeof fetch;
  try {
    await accessApi.budget('a/b');
    await accessApi.setBudget('a/b', '0');
    await accessApi.setBudget('a/b', null);
    expect(calls).toEqual([
      ['/api/projects/a%2Fb/budget', 'GET', undefined],
      ['/api/projects/a%2Fb/budget', 'PUT', '{"limit":"0"}'],
      ['/api/projects/a%2Fb/budget', 'PUT', '{"limit":null}'],
    ]);
  } finally {
    globalThis.fetch = original;
    if (doc) Object.defineProperty(globalThis, 'document', doc);
    else Reflect.deleteProperty(globalThis, 'document');
  }
});
