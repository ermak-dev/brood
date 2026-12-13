import { afterEach, describe, expect, spyOn, test } from 'bun:test';
import { readFileSync } from 'node:fs';
import ts from 'typescript';
import { act } from 'react';
import { authFilesApi } from '@/services/api';
import { useAuthFilesData } from '@/features/authFiles/hooks/useAuthFilesData';
import { cleanupAuthHook, mountAuthHook } from './helpers/authFilesHook';

afterEach(cleanupAuthHook);

const original = [
  { name: 'shared.json', authIndex: 'a', disabled: false },
  { name: 'shared.json', authIndex: 'b', disabled: true },
];
async function harness() {
  const requests: ReturnType<typeof Promise.withResolvers<{ disabled: boolean }>>[] = [];
  spyOn(authFilesApi, 'list').mockResolvedValue({ files: original });
  const status = spyOn(authFilesApi, 'setStatus').mockImplementation(() => {
    const request = Promise.withResolvers<{ disabled: boolean }>();
    requests.push(request);
    return request.promise;
  });
  const h = mountAuthHook(useAuthFilesData);
  await act(() => h.current.loadFiles());
  act(() => h.current.toggleSelect('shared.json'));
  return { h, status, requests };
}
describe('auth file status identity', () => {
  test('status API sends optional auth_index without changing name-only requests', () => {
    const apiSource = readFileSync('src/services/api/authFiles.ts', 'utf8');
    const expression = apiSource.slice(
      apiSource.indexOf('  setStatus:'),
      apiSource.indexOf('  patchFields:')
    );
    const js = ts.transpileModule(`return ({ ${expression} });`, {
      compilerOptions: { target: ts.ScriptTarget.ES2022 },
    }).outputText;
    const calls: unknown[][] = [];
    const api = new Function('apiClient', js)({ patch: (...args: unknown[]) => calls.push(args) });
    api.setStatus('shared.json', true, 'b');
    api.setStatus('ordinary.json', false);
    expect(calls).toEqual([
      ['/credentials/status', { name: 'shared.json', disabled: true, auth_index: 'b' }],
      ['/credentials/status', { name: 'ordinary.json', disabled: false }],
    ]);
  });

  test('single toggle isolates same-name identities and suppresses duplicate submissions', async () => {
    const { h, status, requests } = await harness();
    let pending!: Promise<void>;
    act(() => {
      pending = h.current.handleStatusToggle(original[0], false);
    });
    expect(h.current.files.map((f) => f.disabled)).toEqual([true, true]);
    await act(async () => {
      await h.current.handleStatusToggle(original[0], false);
      expect(status.mock.calls).toEqual([['shared.json', true, 'a']]);
      requests[0].reject(new Error('failed'));
      await pending;
    });
    expect(h.current.files).toEqual(original);
    expect(h.current.selectionCount).toBe(1);
  });

  test('batch processes every selected identity and independently rolls back failures', async () => {
    const { h, status, requests } = await harness();
    await act(async () => {
      const pending = h.current.batchSetStatus(['shared.json', 'shared.json'], true);
      await h.current.handleStatusToggle(original[1], false);
      await h.current.batchSetStatus(['shared.json'], true);
      expect(status.mock.calls).toEqual([
        ['shared.json', false, 'a'],
        ['shared.json', false, 'b'],
      ]);
      requests[0].resolve({ disabled: false });
      requests[1].reject(new Error('failed'));
      await pending;
    });
    expect(h.current.files).toEqual(original);
    expect(h.current.selectionCount).toBe(0);
    expect(h.current.statusUpdating).toEqual({});
    expect(h.current.batchStatusUpdating).toBe(false);
  });

  test('batch cannot overlap an in-flight single identity', async () => {
    const { h, requests } = await harness();
    await act(async () => {
      const pending = h.current.handleStatusToggle(original[0], false);
      await h.current.batchSetStatus(['shared.json'], true);
      expect(requests).toHaveLength(1);
      requests[0].resolve({ disabled: true });
      await pending;
    });
  });

  for (const batch of [false, true]) {
    test(`stale ${batch ? 'batch' : 'single'} completion cannot mutate a new connection`, async () => {
      const { h, requests } = await harness();
      await act(async () => {
        const pending = batch
          ? h.current.batchSetStatus(['shared.json'], false)
          : h.current.handleStatusToggle(original[0], false);
        h.switchConnection();
        await h.current.loadFiles();
        const fresh = h.current.handleStatusToggle(original[0], false);
        requests[0].reject(new Error('old connection'));
        if (batch) requests[1].resolve({ disabled: true });
        await pending;
        expect(h.notify).not.toHaveBeenCalled();
        await h.current.handleStatusToggle(original[0], false);
        expect(requests).toHaveLength(batch ? 3 : 2);
        requests.at(-1)!.resolve({ disabled: false });
        await fresh;
      });
      expect(h.current.selectionCount).toBe(1);
      expect(h.current.files).toEqual(original);
    });
  }
});
