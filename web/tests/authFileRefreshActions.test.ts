import { afterEach, describe, expect, spyOn, test } from 'bun:test';
import { act } from 'react';
import { authFilesApi } from '@/services/api';
import { useAuthFilesData } from '@/features/authFiles/hooks/useAuthFilesData';
import { cleanupAuthHook, mountAuthHook } from './helpers/authFilesHook';

afterEach(cleanupAuthHook);
import { mock } from 'bun:test';
import type { AuthFileRefreshResult } from '@/services/api/authFiles';

const item = { name: 'one.json', authIndex: 'two', type: 'codex' };
const results = [{ id: 'one.json', success: false, error: 'fixture' }];
function harness() {
  const all = Promise.withResolvers<AuthFileRefreshResult[]>();
  const single = Promise.withResolvers<void>();
  const requestAll = spyOn(authFilesApi, 'requestAllManualRefresh').mockImplementation(
    () => all.promise
  );
  const requestSingle = spyOn(authFilesApi, 'requestManualRefresh').mockImplementation(
    () => single.promise
  );
  const load = spyOn(authFilesApi, 'list').mockResolvedValue({ files: [item] });
  const mutated = mock(() => {});
  const h = mountAuthHook(() => useAuthFilesData({ onFilesMutated: mutated }));
  return { h, all, single, requestAll, requestSingle, load, mutated };
}

describe('credential refresh action lifecycle', () => {
  test('requires confirmation, prevents overlap, and exposes individual results', async () => {
    const { h, all, requestAll, requestSingle, load, mutated } = harness();
    await act(async () => {
      h.current.handleRefreshAllCredentials();
      expect(requestAll).not.toHaveBeenCalled();
      const pending = h.confirm();
      await h.confirm();
      await h.current.handleManualRefresh(item);
      expect(requestAll).toHaveBeenCalledTimes(1);
      expect(requestSingle).not.toHaveBeenCalled();
      all.resolve(results);
      await pending;
    });
    expect(h.current.refreshResults).toEqual(results);
    expect(load).toHaveBeenCalledTimes(1);
    expect(mutated).toHaveBeenCalledTimes(1);
  });

  test('a failed all-refresh still reloads potentially changed backend state', async () => {
    const { h, all, load } = harness();
    await act(async () => {
      h.current.handleRefreshAllCredentials();
      const pending = h.confirm();
      all.reject(new Error('timeout'));
      await pending;
    });
    expect(h.current.refreshResults).toBeNull();
    expect(h.notify).toHaveBeenCalledTimes(1);
    expect(load).toHaveBeenCalledTimes(1);
  });

  test('a confirmation from an old connection cannot send a request', async () => {
    const { h, requestAll } = harness();
    await act(async () => {
      h.current.handleRefreshAllCredentials();
      h.switchConnection();
      await h.confirm();
    });
    expect(requestAll).not.toHaveBeenCalled();
  });

  for (const batch of [true, false]) {
    test(`stale ${batch ? 'all' : 'single'} refresh cannot publish results or invalidate new caches`, async () => {
      const { h, all, single, load, mutated } = harness();
      await act(async () => {
        if (batch) h.current.handleRefreshAllCredentials();
        const pending = batch ? h.confirm() : h.current.handleManualRefresh(item);
        h.switchConnection();
        if (batch) all.resolve(results);
        else single.resolve();
        await pending;
      });
      expect(h.current.refreshResults).toBeNull();
      expect(h.notify).not.toHaveBeenCalled();
      expect(load).not.toHaveBeenCalled();
      expect(mutated).not.toHaveBeenCalled();
    });
  }

  test('single refresh forwards the selected identity and blocks a duplicate', async () => {
    const { h, single, requestSingle, load } = harness();
    await act(async () => {
      const pending = h.current.handleManualRefresh(item);
      await h.current.handleManualRefresh(item);
      h.current.handleRefreshAllCredentials();
      expect(h.confirm()).toBeUndefined();
      expect(requestSingle.mock.calls).toEqual([['one.json', 'two']]);
      single.resolve();
      await pending;
    });
    expect(load).toHaveBeenCalledTimes(1);
    expect(h.current.manualRefreshing).toEqual({});
  });
});
