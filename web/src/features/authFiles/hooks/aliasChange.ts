import type { OAuthModelAliasEntry } from '@/types';

export function planAliasChange(
  aliases: Record<string, OAuthModelAliasEntry[]>,
  source: string,
  replacement: string | null
) {
  const old = source.trim();
  const next = replacement === null ? null : replacement.trim();
  const changes: [string, OAuthModelAliasEntry[]][] = [];
  if (!old || next === '' || next === old) return changes;
  const key = old.toLowerCase();
  const matches = (entry: OAuthModelAliasEntry) => (entry.alias ?? '').trim().toLowerCase() === key;
  for (const [provider, entries] of Object.entries(aliases)) {
    if (!entries.some(matches)) continue;
    const updated =
      next === null
        ? entries.filter((entry) => !matches(entry))
        : entries.map((entry) => (matches(entry) ? { ...entry, alias: next } : entry));
    changes.push([provider, updated]);
  }
  return changes;
}
