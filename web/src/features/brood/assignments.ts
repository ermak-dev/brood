import type { Agent } from '@/services/brood/agents';
import type { Assignment } from '@/services/brood/assignments';

export const active = ({ state }: Pick<Assignment, 'state'>) =>
  state === 'assigned' || state === 'working' || state === 'blocked';

export const assignmentName = (row: Assignment) => `#${row.number} ${row.subject}`;

export function availableAgents(
  swarm: string,
  agents: Pick<Agent, 'swarmId' | 'name' | 'phase' | 'activity'>[],
  assignments: Pick<Assignment, 'assignee' | 'state'>[]
) {
  const busy = new Set(assignments.filter(active).map((row) => row.assignee));
  return agents
    .filter(
      (a) =>
        a.swarmId === swarm && a.phase === 'running' && a.activity === 'free' && !busy.has(a.name)
    )
    .map((a) => a.name);
}
