import { expect, test } from 'bun:test';
import { agentsApi } from '../src/services/brood/agents';

// FEATURE: Независимый выбор модели и доступа к секретам при создании агента.
// SPEC: Отправляем запрет явно и сохраняем прежний запрос по умолчанию.
// IMPLEMENTATION: Форма передаёт только явно заданные модель и запрет секретов.
// RESULT: IMPLEMENTED
// STATUS: DONE
test('agent creation sends model and secret policy independently', async () => {
  const original = globalThis.fetch;
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'document');
  const bodies: unknown[] = [];
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: { cookie: 'csrf=x' },
  });
  globalThis.fetch = (async (_url, init) => {
    bodies.push(JSON.parse(String(init?.body)));
    return Response.json({});
  }) as typeof fetch;
  try {
    const fields = { name: 'review', pool: 'one', roleId: 'reader' };
    await agentsApi.create('team', { ...fields, origin: '', noSecrets: true });
    await agentsApi.create('team', { ...fields, origin: '', noSecrets: false });
    await agentsApi.create('team', { ...fields, origin: '', noSecrets: false, model: '' });
    await agentsApi.create('team', { ...fields, origin: '', noSecrets: true, model: 'chosen' });
    expect(bodies).toEqual([
      { ...fields, noSecrets: true },
      fields,
      fields,
      { ...fields, noSecrets: true, model: 'chosen' },
    ]);
  } finally {
    globalThis.fetch = original;
    if (previous) Object.defineProperty(globalThis, 'document', previous);
    else Reflect.deleteProperty(globalThis, 'document');
  }
});
