import { useCallback, useEffect, useState } from 'react';
import { isRuntimeOnlyAuthFile } from '@/features/authFiles/constants';
import type { AuthFileItem } from '@/types';

export function updateSelection(
  previous: Set<string>,
  names: string[],
  action: 'add' | 'toggle' | 'remove'
) {
  if (!names.length) return previous;
  const next = new Set(previous);
  for (const name of new Set(names)) {
    if (action === 'remove' || (action === 'toggle' && previous.has(name))) next.delete(name);
    else next.add(name);
  }
  return action !== 'toggle' && next.size === previous.size ? previous : next;
}

function selectableNames(files: AuthFileItem[]) {
  return files.filter((file) => !isRuntimeOnlyAuthFile(file)).map((file) => file.name);
}

export function useAuthFilesSelection(files: AuthFileItem[]) {
  const [selectedFiles, setSelectedFiles] = useState(() => new Set<string>());
  const toggleSelect = useCallback(
    (name: string) => setSelectedFiles((prev) => updateSelection(prev, [name], 'toggle')),
    []
  );
  const selectAllVisible = useCallback(
    (visible: AuthFileItem[]) =>
      setSelectedFiles((prev) => updateSelection(prev, selectableNames(visible), 'add')),
    []
  );
  const invertVisibleSelection = useCallback(
    (visible: AuthFileItem[]) =>
      setSelectedFiles((prev) => updateSelection(prev, selectableNames(visible), 'toggle')),
    []
  );
  const deselectAll = useCallback(() => setSelectedFiles(new Set()), []);
  const deselect = useCallback(
    (names: string[]) => setSelectedFiles((prev) => updateSelection(prev, names, 'remove')),
    []
  );

  useEffect(() => {
    if (!selectedFiles.size) return;
    const existing = new Set(files.map((file) => file.name));
    const missing = [...selectedFiles].filter((name) => !existing.has(name));
    if (missing.length) deselect(missing);
  }, [files, selectedFiles, deselect]);

  return {
    selectedFiles,
    selectionCount: selectedFiles.size,
    toggleSelect,
    selectAllVisible,
    invertVisibleSelection,
    deselectAll,
    deselect,
  };
}
