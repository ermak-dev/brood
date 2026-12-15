import { request } from './http';

export interface InboxMessage {
  id: number;
  project: string;
  swarm: string;
  swarm_id: string;
  agent: string;
  generation: number;
  message: string;
  created_at: string;
  read: boolean;
  artifact_version_id?: string;
  artifact_url?: string;
}

export const inboxApi = {
  async list(signal?: AbortSignal) {
    const rows: InboxMessage[] = [];
    let url = '/api/inbox';
    for (;;) {
      const page = await request<InboxMessage[]>('GET', url, undefined, signal);
      rows.push(...page);
      if (page.length < 50) return rows;
      url = `/api/inbox?before=${page[page.length - 1].id}`;
    }
  },
  get: (id: number) => request<InboxMessage>('GET', `/api/inbox/${id}`),
  read: (id: number) => request<InboxMessage>('POST', `/api/inbox/${id}/read`),
  async reply(id: number, message: string) {
    const { outcome } = await request<{ outcome: string }>('POST', `/api/inbox/${id}/reply`, {
      message,
    });
    if (outcome === 'delivered' || outcome === 'queued' || outcome === 'completed') return outcome;
    throw new Error('Reply delivery unconfirmed; check the agent before resending.');
  },
};
