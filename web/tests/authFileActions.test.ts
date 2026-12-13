import { act } from 'react';
import { mountAuthHook, cleanupAuthHook } from './helpers/authFilesHook';
import { useAuthFilesOauth } from '@/features/authFiles/hooks/useAuthFilesOauth';
import { useAuthFilesData } from '@/features/authFiles/hooks/useAuthFilesData';
import { authFilesApi } from '@/services/api';
import { afterEach, spyOn, expect, test } from 'bun:test';
import { planAliasChange } from '@/features/authFiles/hooks/aliasChange';
import { updateSelection } from '@/features/authFiles/hooks/useAuthFilesSelection';
import { deletionScope } from '@/features/authFiles/hooks/useAuthFilesOperations';

const mapping = { name: 'model', alias: ' Old ', fork: true, forceMapping: true };
const other = { name: 'second', alias: 'other' };
const aliases = { a: [mapping, other], b: [other], c: [mapping] };

test('alias rename permits case changes, preserves flags and skips unrelated providers', () => {
  const renamed = { ...mapping, alias: 'OLD' };
  expect(planAliasChange(aliases, ' old ', ' OLD ')).toEqual([
    ['a', [renamed, other]],
    ['c', [renamed]],
  ]);
  expect(mapping.alias).toBe(' Old ');
  expect(planAliasChange(aliases, 'old', ' ')).toEqual([]);
  expect(planAliasChange(aliases, 'old', ' old ')).toEqual([]);
  expect(planAliasChange(aliases, 'missing', null)).toEqual([]);
});

test('alias removal only clears a provider when its last mapping disappears', () => {
  expect(planAliasChange(aliases, ' OLD ', null)).toEqual([
    ['a', [other]],
    ['c', []],
  ]);
});

test('selection changes keep hidden names and toggle each visible name only once', () => {
  const before = new Set(['hidden', 'a']);
  expect(updateSelection(before, ['a', 'b', 'b'], 'toggle')).toEqual(new Set(['hidden', 'b']));
  expect(updateSelection(before, ['a', 'b'], 'add')).toEqual(new Set(['hidden', 'a', 'b']));
  expect(updateSelection(before, ['missing'], 'remove')).toBe(before);
  expect(before).toEqual(new Set(['hidden', 'a']));
});

test('deletion messages follow status, problem and provider filter priority', () => {
  const base = { filter: 'all', enabledOnly: false, disabledOnly: false, problemOnly: false };
  expect(deletionScope(base)).toBe('all');
  expect(deletionScope({ ...base, filter: 'meta' })).toBe('filtered');
  expect(deletionScope({ ...base, problemOnly: true })).toBe('problem');
  const problem = { ...base, problemOnly: true, filter: 'meta' };
  expect(deletionScope(problem)).toBe('problem_filtered');
  expect(deletionScope({ ...problem, disabledOnly: true })).toBe('filtered_result');
  expect(deletionScope({ ...problem, enabledOnly: true })).toBe('filtered_result');
});

afterEach(cleanupAuthHook);
for (const action of ['rename', 'delete']) {
  test(`${action} waits for every provider and refreshes once after partial failure`, async () => {
    const load = spyOn(authFilesApi, 'getOauthModelAlias').mockResolvedValue(aliases);
    const save = spyOn(authFilesApi, 'saveOauthModelAlias').mockRejectedValueOnce(
      new Error('offline')
    );
    const remove = spyOn(authFilesApi, 'deleteOauthModelAlias');
    const last = Promise.withResolvers<void>();
    save.mockImplementation(() => last.promise);
    remove.mockImplementation(() => last.promise);
    const h = mountAuthHook(() => useAuthFilesOauth({ viewMode: 'list', files: [] }));
    await act(() => h.current.loadModelAlias());
    await act(async () => {
      let pending;
      if (action === 'delete') {
        h.current.handleDeleteAlias('old');
        expect(save).not.toHaveBeenCalled();
        expect(remove).not.toHaveBeenCalled();
        pending = h.confirm();
        expect(remove).toHaveBeenCalledWith('c');
      } else {
        pending = h.current.handleRenameAlias('old', 'new');
        expect(save).toHaveBeenCalledTimes(2);
      }
      await Promise.resolve();
      expect(load).toHaveBeenCalledTimes(1);
      last.resolve();
      await pending;
    });
    expect(load).toHaveBeenCalledTimes(2);
    expect(h.notify).toHaveBeenCalledWith(expect.stringContaining('offline'), 'error');
  });
}

test('partial delete prunes only deleted names and supersedes older polls', async () => {
  const files = [{ name: 'a' }, { name: 'b' }, { name: 'runtime', runtimeOnly: true }];
  const poll = Promise.withResolvers<{ files: typeof files }>();
  spyOn(authFilesApi, 'list')
    .mockResolvedValueOnce({ files })
    .mockImplementation(() => poll.promise);
  spyOn(authFilesApi, 'deleteFiles').mockResolvedValue({
    status: 'partial',
    deleted: 1,
    files: ['a'],
    failed: [{ name: 'b', error: 'offline' }],
  });
  const h = mountAuthHook(useAuthFilesData);
  await act(() => h.current.loadFiles());
  act(() => h.current.selectAllVisible(files));
  expect(h.current.selectedFiles).toEqual(new Set(['a', 'b']));
  await act(async () => {
    const stale = h.current.loadFiles({ background: true });
    h.current.batchDelete(['a', 'b']);
    await h.confirm();
    poll.resolve({ files });
    await stale;
  });
  expect(h.current.files).toEqual(files.slice(1));
  expect(h.current.selectedFiles).toEqual(new Set(['b']));
  expect(h.current.refreshing).toBe(false);
});

test('bulk alias operations cannot use mappings from another connection', async () => {
  spyOn(authFilesApi, 'getOauthModelAlias').mockResolvedValue(aliases);
  const save = spyOn(authFilesApi, 'saveOauthModelAlias').mockResolvedValue(undefined);
  const remove = spyOn(authFilesApi, 'deleteOauthModelAlias').mockResolvedValue(undefined);
  const h = mountAuthHook(() => useAuthFilesOauth({ viewMode: 'list', files: [] }));
  await act(() => h.current.loadModelAlias());
  await act(async () => {
    h.current.handleDeleteAlias('old');
    h.switchConnection();
    await h.confirm();
    await h.current.handleRenameAlias('old', 'new');
  });
  expect(save).not.toHaveBeenCalled();
  expect(remove).not.toHaveBeenCalled();
});

test('filtered deletion intersects provider and status, skips runtime files and resets only active filters', async () => {
  const files = [
    { name: 'a', type: 'codex', disabled: true },
    { name: 'b', type: 'codex' },
    { name: 'c', type: 'meta', disabled: true },
    { name: 'd', type: 'codex', disabled: true, runtimeOnly: true },
  ];
  spyOn(authFilesApi, 'list').mockResolvedValue({ files });
  const remove = spyOn(authFilesApi, 'deleteFiles').mockResolvedValue({
    status: 'ok',
    deleted: 1,
    files: ['a'],
    failed: [],
  });
  const h = mountAuthHook(useAuthFilesData);
  await act(() => h.current.loadFiles());
  const reset: string[] = [];
  await act(async () => {
    h.current.handleDeleteAll({
      filter: 'codex',
      disabledOnly: true,
      enabledOnly: false,
      problemOnly: false,
      onResetFilterToAll: () => reset.push('type'),
      onResetDisabledOnly: () => reset.push('disabled'),
      onResetEnabledOnly: () => reset.push('enabled'),
      onResetProblemOnly: () => reset.push('problem'),
    });
    expect(remove).not.toHaveBeenCalled();
    await h.confirm();
  });
  expect(remove).toHaveBeenCalledWith(['a']);
  expect(h.current.files).toEqual(files.slice(1));
  expect(reset).toEqual(['type', 'disabled']);
});
