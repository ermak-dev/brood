// FEATURE: Входящие и поручения владельца роя.
// SPEC: Полный текст и ответ по номеру сообщения, история и команды в выбранном рое.
// IMPLEMENTATION: Проверяем HTTP-запросы через общий клиент и выбор исполнителя.
// RESULT: IMPLEMENTED — проверены пагинация, адресация и исходы доставки.
// STATUS: DONE
import { expect, spyOn, test } from 'bun:test';
import { visiblePath } from '@/features/brood/routes';

test('members can open both tables', () => {
  expect(visiblePath('/inbox', false)).toBe(true);
  expect(visiblePath('/assignments', false)).toBe(true);
});

async function withResponses(responses: unknown[], run: () => Promise<void>) {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: { cookie: 'csrf=x' },
  });
  const fetch = spyOn(globalThis, 'fetch').mockRejectedValue(new Error('unexpected request'));
  try {
    for (const data of responses) fetch.mockResolvedValueOnce(Response.json(data));
    await run();
    return fetch.mock.calls.map(([url, init]) => [
      url,
      init?.method,
      init?.body && JSON.parse(String(init.body)),
    ]);
  } finally {
    fetch.mockRestore();
    if (original) Object.defineProperty(globalThis, 'document', original);
    else Reflect.deleteProperty(globalThis, 'document');
  }
}

test('inbox follows cursor, opens full version, marks read and never retries unknown replies', async () => {
  const { inboxApi } = await import('@/services/brood/inbox');
  const first = Array.from({ length: 50 }, (_, i) => ({ id: 51 - i }));
  const full = { id: 1, message: 'x'.repeat(300), artifact_url: '/version/a' };
  const outcomes = ['delivered', 'queued', 'completed', 'unconfirmed'];
  const calls = await withResponses(
    [
      first,
      [{ id: 1 }],
      full,
      { ...full, read: true },
      ...outcomes.map((outcome) => ({ outcome })),
    ],
    async () => {
      expect((await inboxApi.list()).at(-1)?.id).toBe(1);
      expect(await inboxApi.get(1)).toEqual(full);
      expect((await inboxApi.read(1)).read).toBe(true);
      for (const outcome of outcomes.slice(0, 3))
        expect(await inboxApi.reply(1, 'ok')).toBe(outcome);
      await expect(inboxApi.reply(1, 'ok')).rejects.toThrow();
    }
  );
  expect(calls).toEqual([
    ['/api/inbox', 'GET', undefined],
    ['/api/inbox?before=2', 'GET', undefined],
    ['/api/inbox/1', 'GET', undefined],
    ['/api/inbox/1/read', 'POST', undefined],
    ...outcomes.map(() => ['/api/inbox/1/reply', 'POST', { message: 'ok' }]),
  ]);
});

test('assignment history follows even short pages and preserves notification warnings', async () => {
  const { assignmentsApi } = await import('@/services/brood/assignments');
  const result = (data: unknown) => ({
    data,
    text: 'Notification not confirmed',
    outcome: 'completed',
  });
  const input = { to: 'writer', subject: 'Draft', parent: 4 };
  const calls = await withResponses(
    [
      result([{ number: 9 }]),
      result([{ number: 4 }]),
      result([]),
      result([]),
      result({ number: 10 }),
      result({ number: 10 }),
    ],
    async () => {
      expect(await assignmentsApi.list('s')).toEqual([{ number: 9 }, { number: 4 }]);
      expect(await assignmentsApi.list('s', true)).toEqual([]);
      expect((await assignmentsApi.assign('s', input)).text).toBe('Notification not confirmed');
      await assignmentsApi.cancel('s', 10);
    }
  );
  expect(calls).toEqual([
    ...[{}, { before: 9 }, { before: 4 }, { active: true }].map((args) => [
      '/api/commands/assignments',
      'POST',
      { swarm_id: 's', arguments: args },
    ]),
    ['/api/commands/assign', 'POST', { swarm_id: 's', arguments: input }],
    ['/api/commands/cancel', 'POST', { swarm_id: 's', arguments: { number: 10 } }],
  ]);
});

test('only running agents in scope without active work can be selected', async () => {
  const { availableAgents } = await import('@/features/brood/assignments');
  const agents = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i'].map((name) => ({
    name,
    swarmId: name === 'a' ? 'other' : 's',
    phase: name === 'b' ? 'stopped' : 'running',
    activity: name === 'h' ? 'busy' : name === 'i' ? 'unknown' : 'free',
  }));
  expect(
    availableAgents('s', agents, [
      { assignee: 'c', state: 'assigned' },
      { assignee: 'd', state: 'working' },
      { assignee: 'e', state: 'blocked' },
      { assignee: 'f', state: 'done' },
      { assignee: 'g', state: 'cancelled' },
    ])
  ).toEqual(['f', 'g']);
});
