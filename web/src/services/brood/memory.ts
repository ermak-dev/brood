import { request } from './http';

export interface MemoryEntry {
  name: string;
  version: number;
  author: string;
  created_at: string;
  archived: boolean;
}

export const outcomes = ['unverified', 'verified', 'contradicted'] as const;

export interface CheckInput {
  method: string;
  outcome: (typeof outcomes)[number];
  evidence: string;
}

interface Check extends CheckInput {
  author: string;
  created_at: string;
  source: 'agent' | 'operator';
}

export interface Revision extends MemoryEntry {
  body: string;
  checks: Check[];
}

async function command<T>(swarm: string, action: string, args: object): Promise<T> {
  const result = await request<{ data: T }>('POST', `/api/commands/memory_${action}`, {
    swarm_id: swarm,
    arguments: args,
  });
  return result.data;
}

export const memoryApi = {
  list: async (swarm: string) => (await command<MemoryEntry[]>(swarm, 'list', {})) ?? [],
  get: (swarm: string, name: string, version: number) =>
    command<Revision>(swarm, 'get', { name, version }),
  put: (swarm: string, name: string, body: string, base: number, archived = false) =>
    command<Revision>(swarm, 'put', { name, body, base, archived }),
  check: (swarm: string, { name, version }: MemoryEntry, input: CheckInput) =>
    command<Check>(swarm, 'check', { name, version, ...input }),
};
