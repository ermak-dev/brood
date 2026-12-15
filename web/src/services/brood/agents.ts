/**
 * brood: agents of the swarms the caller may see
 * (go/brood/server/api_actors.go, api_lists.go, agent_json.go).
 */
import { BroodApiError, request } from './http';

export type AgentAction = 'start' | 'stop' | 'reset';

type Action = AgentAction | 'delete' | 'terminal';
type BlockedActions = Partial<Record<Action, string>>;

export interface AgentOperation {
  at: string;
  operation: string;
  stage: string;
  phase: string;
  unsent: boolean;
  submitted: boolean;
  error: string;
  errorCode: string;
}

export interface Agent {
  operation: string;
  stage: string;
  blockedActions?: BlockedActions;
  name: string;
  swarmId: string;
  swarmName: string;
  projectId: string;
  projectName: string;
  role: string;
  /** provisioning, running, stopping, stopped, error or deleting. */
  phase: string;
  /** The server's diagnostic in English and its stable code; both empty when fine. */
  error: string;
  errorCode: string;
  pool: string;
  /** The Proxmox node of the pool. */
  node: string;
  ctid: number | null;
  /** The template profile of the container. */
  profile: string;
  /** The repository cloned into the workspace; '' when none. */
  origin: string;
  noSecrets: boolean;
  /** What the pool gives the agent; 0 when unknown. */
  cpuMillicores: number;
  memoryBytes: number;
  diskBytes: number;
  /** RFC 3339. */
  createdAt: string;
  /** The verdict on a running agent: free, busy, idle, needs_action, waiting,
   * error, offline or unknown; '' for an agent that is not running. Only
   * `free` means the agent can take new work. */
  activity: string;
  /** The server's explanation of the verdict in English; '' when none. */
  activityDetail: string;
  /** The branch of the clone; '' when unknown or there is no clone. */
  branch: string;
  /** Changed and untracked paths, and commits no remote branch has; null
   * when the clone was not measured. */
  uncommitted: number | null;
  unpushed: number | null;
  /** The model of the session; '' when unknown. */
  model: string;
}

export interface NewAgent {
  name: string;
  /** A pool from `profiles`. */
  pool: string;
  roleId: string;
  model?: string;
  origin: string;
  noSecrets: boolean;
}

interface WireAgent {
  operation: string;
  stage: string;
  blockedActions?: BlockedActions;
  name: string;
  swarm: string;
  swarmName: string;
  projectId: string;
  projectName: string;
  role: string;
  phase: string;
  error: string;
  errorCode: string;
  pool: string;
  node: string;
  ctid: number;
  profile: string;
  origin: string;
  noSecrets: boolean;
  cpuMillicores: number;
  memoryBytes: number;
  diskBytes: number;
  createdAt: string;
  work?: {
    activity: string;
    detail?: string;
    branch?: string;
    uncommitted?: number;
    unpushed?: number;
    model?: string;
  };
}

const fromWire = ({ swarm, ctid, work, ...wire }: WireAgent): Agent => ({
  ...wire,
  swarmId: swarm,
  ctid: ctid || null,
  activity: work?.activity ?? '',
  activityDetail: work?.detail ?? '',
  branch: work?.branch ?? '',
  uncommitted: work?.uncommitted ?? null,
  unpushed: work?.unpushed ?? null,
  model: work?.model ?? '',
});

const segment = encodeURIComponent;
const swarmPath = (swarm: string) => `/api/swarms/${segment(swarm)}`;
const agentPath = (swarm: string, name: string) => `${swarmPath(swarm)}/agents/${segment(name)}`;

export const agentsApi = {
  operations: (swarm: string, name: string, signal?: AbortSignal) =>
    request<AgentOperation[]>('GET', `${agentPath(swarm, name)}/operations`, undefined, signal),
  list: async (signal?: AbortSignal) =>
    (await request<WireAgent[]>('GET', '/api/agents', undefined, signal)).map(fromWire),
  /** Names of the pools an agent of the swarm can be created in. */
  profiles: (swarm: string) => request<string[]>('GET', `${swarmPath(swarm)}/profiles`),
  models: (swarm: string) => request<string[]>('GET', `${swarmPath(swarm)}/models`),
  create: (swarm: string, { name, pool, roleId, model, origin, noSecrets }: NewAgent) =>
    request<unknown>('POST', `${swarmPath(swarm)}/agents`, {
      name,
      pool,
      roleId,
      ...(model ? { model } : {}),
      ...(origin ? { origin } : {}),
      ...(noSecrets ? { noSecrets } : {}),
    }),
  act: (swarm: string, name: string, action: AgentAction) =>
    request<unknown>('POST', agentPath(swarm, name), { action }),
  fresh: async (swarm: string, name: string, unknownOutcome: string) => {
    let message = unknownOutcome;
    try {
      const result = await request<{ outcome: string }>('POST', '/api/commands/fresh', {
        swarm_id: swarm,
        arguments: { name },
      });
      if (result?.outcome === 'completed') return;
    } catch (error) {
      if (error instanceof BroodApiError) {
        const reason = (error.body as { reason?: unknown } | null)?.reason;
        if (typeof reason === 'string' && reason) message = reason;
      }
    }
    throw new Error(message);
  },
  remove: (swarm: string, name: string) => request<void>('DELETE', agentPath(swarm, name)),
  /** A GET here issues a short-lived terminal ticket and redirects to the terminal. */
  terminal: (swarm: string, name: string) =>
    `${swarmPath(swarm)}/proxy/agents/${segment(name)}/?mode=rw`,
  /** The same session as a read-only snapshot: nothing typed reaches the agent. */
  view: (swarm: string, name: string) =>
    `${swarmPath(swarm)}/proxy/agents/${segment(name)}/?mode=ro`,
};

/** State hints are advisory; the server checks permission at execution. */
export function actionBlock(
  row: Pick<Agent, 'phase' | 'blockedActions'> & { requested?: boolean },
  action: Action
): string | undefined {
  if (row.requested) return 'in_progress';
  if (row.blockedActions) return row.blockedActions[action];
  // Старый сервер отдаёт только фазу.
  const { phase } = row;
  if (action === 'terminal') return phase === 'running' ? undefined : 'terminal_not_running';
  if (action === 'start')
    return phase === 'stopped' || phase === 'error' ? undefined : 'not_startable';
  if (action === 'stop')
    return phase === 'running' || phase === 'provisioning' ? undefined : 'not_stoppable';
  return phase === 'deleting' ? 'is_deleting' : undefined;
}
