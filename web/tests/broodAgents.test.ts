import { describe, expect, spyOn, test } from 'bun:test';
import { agentsOf, rememberQuery, visiblePath } from '@/features/brood/routes';
import { agentsApi, actionBlock } from '@/services/brood/agents';

describe('flat agent table', () => {
  test('opening another swarm keeps table preferences but drops the previous selection', () => {
    rememberQuery('/agents', '?swarm=old&open=alice&q=alice&sort=name&dir=asc&state=running');
    try {
      const url = new URL(agentsOf('new swarm', 'project'), 'https://panel.invalid');
      expect(url.pathname).toBe('/agents');
      expect(Object.fromEntries(url.searchParams)).toEqual({
        swarm: 'new swarm',
        project: 'project',
        sort: 'name',
        dir: 'asc',
        state: 'running',
      });
      expect(visiblePath(url.pathname, false)).toBe(true);
      expect(visiblePath('/pools', false)).toBe(false);
      expect(visiblePath('/pools', true)).toBe(true);
    } finally {
      rememberQuery('/agents', '');
    }
  });

  test('the flat list distinguishes a clean clone from one that has not been measured', async () => {
    const fetch = spyOn(globalThis, 'fetch').mockResolvedValue(
      Response.json([
        { name: 'alpha', swarm: 'first', ctid: 201, work: { activity: 'free', uncommitted: 0 } },
        { name: 'alpha', swarm: 'second', ctid: 0 },
      ])
    );
    try {
      const [ready, provisioning] = await agentsApi.list();
      expect(fetch).toHaveBeenCalledWith('/api/agents', expect.objectContaining({ method: 'GET' }));
      expect(ready).toMatchObject({
        swarmId: 'first',
        ctid: 201,
        activity: 'free',
        uncommitted: 0,
      });
      expect(provisioning).toMatchObject({ swarmId: 'second', ctid: null, uncommitted: null });
    } finally {
      fetch.mockRestore();
    }
  });
});

test('agent actions use the server snapshot and preserve old-server defaults', () => {
  const blockedActions = { delete: 'clone_unconfirmed', terminal: 'terminal_not_running' };
  expect(actionBlock({ phase: 'error', blockedActions }, 'delete')).toBe('clone_unconfirmed');
  expect(actionBlock({ phase: 'stopped', blockedActions }, 'stop')).toBeUndefined();
  expect(actionBlock({ phase: 'stopped', blockedActions, requested: true }, 'stop')).toBe(
    'in_progress'
  );
  expect(actionBlock({ phase: 'stopped' }, 'stop')).toBe('not_stoppable');
  expect(actionBlock({ phase: 'running' }, 'terminal')).toBeUndefined();
});

test('a fresh conversation uses the scoped command rather than a container reset', async () => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: { cookie: 'csrf=x' },
  });
  const fetch = spyOn(globalThis, 'fetch').mockResolvedValue(
    Response.json({ outcome: 'completed' })
  );
  try {
    await agentsApi.fresh('my-swarm', 'peer', 'check first');
    expect(fetch).toHaveBeenCalledWith(
      '/api/commands/fresh',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ swarm_id: 'my-swarm', arguments: { name: 'peer' } }),
      })
    );
    fetch.mockResolvedValue(Response.json({ outcome: 'accepted' }));
    await expect(agentsApi.fresh('my-swarm', 'peer', 'check first')).rejects.toThrow('check first');
    fetch.mockResolvedValue(
      Response.json({ detail: 'internal data', reason: 'check the terminal' }, { status: 409 })
    );
    await expect(agentsApi.fresh('my-swarm', 'peer', 'check first')).rejects.toThrow(
      'check the terminal'
    );
  } finally {
    fetch.mockRestore();
    if (original) Object.defineProperty(globalThis, 'document', original);
    else Reflect.deleteProperty(globalThis, 'document');
  }
});

// FEATURE: журнал этапов в панели агента.
// SPEC: запрос привязан к рою и имени, поддерживает отмену при смене агента.
test('loads lifecycle events newest first for the selected agent', async () => {
  const events = [{ operation: 'reset', stage: 'stop', phase: 'stopping' }];
  const fetch = spyOn(globalThis, 'fetch').mockResolvedValue(Response.json(events));
  const { signal } = new AbortController();
  try {
    expect(await agentsApi.operations('one two', 'a+b', signal)).toEqual(events);
    expect(fetch).toHaveBeenCalledWith(
      '/api/swarms/one%20two/agents/a%2Bb/operations',
      expect.objectContaining({ method: 'GET', signal })
    );
  } finally {
    fetch.mockRestore();
  }
});

test('all panel languages distinguish the operation from its current stage', async () => {
  for (const locale of ['ru', 'en', 'zh-CN', 'zh-TW', 'vi', 'ko']) {
    const { brood } = await Bun.file(`src/i18n/locales/${locale}.json`).json();
    const { operations, stages, history } = brood.agents;
    expect(history).toBeTruthy();
    for (const name of ['create', 'start', 'stop', 'delete', 'reset']) {
      expect(operations[name]).toBeTruthy();
      expect(stages[name === 'reset' ? 'done' : name]).toBeTruthy();
    }
    expect(operations.reset).not.toEqual(stages.stop);
  }
});
