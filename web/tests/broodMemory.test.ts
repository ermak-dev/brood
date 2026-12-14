// FEATURE: История памяти и проверки версии.
// SPEC: Сервер получает только выбранный рой, версию и данные пользователя.
import { expect, spyOn, test } from 'bun:test';
import { visiblePath } from '@/features/brood/routes';
import { ROLE_PERMISSIONS } from '@/services/brood/roles';

test('members can open memory and roles expose separate read and write grants', () => {
  expect(visiblePath('/memory', false)).toBe(true);
  for (const action of ['list', 'get', 'put', 'check']) {
    expect(ROLE_PERMISSIONS).toContain(`memory_${action}`);
  }
});

test('memory writes target the inspected revision, never an implicit latest', async () => {
  const { memoryApi } = await import('@/services/brood/memory');
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: { cookie: 'csrf=test' },
  });
  const fetch = spyOn(globalThis, 'fetch');
  try {
    const entry = {
      name: 'goal',
      version: 3,
      author: 'alice',
      created_at: '2026-01-01T00:00:00Z',
      archived: false,
    };
    const draft = { ...entry, body: 'Original', checks: [] };
    const check = { outcome: 'unverified', method: 'Review', evidence: 'Missing source' } as const;
    for (const data of [[entry], draft, { ...draft, archived: true, version: 4 }, check]) {
      fetch.mockResolvedValueOnce(Response.json({ data }));
    }
    expect(await memoryApi.list('first')).toEqual([entry]);
    expect(await memoryApi.get('first', entry.name, 3)).toEqual(draft);
    await memoryApi.put('first', entry.name, draft.body, 3, true);
    await memoryApi.check('first', draft, check);
    fetch.mockResolvedValueOnce(Response.json({ detail: 'stale version' }, { status: 409 }));
    await expect(memoryApi.put('first', entry.name, 'Update', 3)).rejects.toThrow('stale version');
    expect(
      fetch.mock.calls.map(([url, init]) => [url, init?.method, JSON.parse(String(init?.body))])
    ).toEqual([
      ['/api/commands/memory_list', 'POST', { swarm_id: 'first', arguments: {} }],
      [
        '/api/commands/memory_get',
        'POST',
        { swarm_id: 'first', arguments: { name: 'goal', version: 3 } },
      ],
      [
        '/api/commands/memory_put',
        'POST',
        {
          swarm_id: 'first',
          arguments: { name: 'goal', body: 'Original', base: 3, archived: true },
        },
      ],
      [
        '/api/commands/memory_check',
        'POST',
        { swarm_id: 'first', arguments: { name: 'goal', version: 3, ...check } },
      ],
      [
        '/api/commands/memory_put',
        'POST',
        {
          swarm_id: 'first',
          arguments: { name: 'goal', body: 'Update', base: 3, archived: false },
        },
      ],
    ]);
  } finally {
    fetch.mockRestore();
    if (original) Object.defineProperty(globalThis, 'document', original);
    else Reflect.deleteProperty(globalThis, 'document');
  }
});
