import { request } from './http';

export const states = ['assigned', 'working', 'blocked', 'done', 'cancelled'] as const;

export interface Assignment {
  number: number;
  parent?: number;
  author: string;
  assignee: string;
  subject: string;
  body: string;
  state: (typeof states)[number];
  result: string;
  artifact_version_id?: string;
  created_at: string;
  updated_at: string;
}

interface NewAssignment {
  to: string;
  subject: string;
  body?: string;
  parent?: number;
}

async function command<T>(swarm: string, tool: string, args: object, signal?: AbortSignal) {
  const result = await request<{ text: string; data: T; outcome: string }>(
    'POST',
    `/api/commands/${tool}`,
    { swarm_id: swarm, arguments: args },
    signal
  );
  if (result.outcome !== 'completed') throw new Error(result.text);
  return result;
}

export const assignmentsApi = {
  async list(swarm: string, active = false, signal?: AbortSignal) {
    const rows: Assignment[] = [];
    for (;;) {
      const before = rows[rows.length - 1]?.number;
      const { data } = await command<Assignment[]>(
        swarm,
        'assignments',
        { active: active || undefined, before },
        signal
      );
      if (!data.length) return rows;
      rows.push(...data);
    }
  },
  assign: (swarm: string, input: NewAssignment) => command<Assignment>(swarm, 'assign', input),
  cancel: (swarm: string, number: number) => command<Assignment>(swarm, 'cancel', { number }),
};
