package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// AgentListRow adds display fields to a live agent without loading role prompts or permissions.
type AgentListRow struct {
	Agent
	PoolName, PoolNode, PoolState string
	RoleName, RoleModel           string
	AssignmentState               string
}

// AgentListRows lists live agents in caller-supplied swarm order, then by UID.
// The caller must pass only distinct swarms it is authorized to show.
func (s *Store) AgentListRows(ctx context.Context, swarmIDs []string) ([]AgentListRow, error) {
	if len(swarmIDs) == 0 {
		return nil, nil
	}
	ids, err := json.Marshal(swarmIDs)
	if err != nil {
		return nil, err
	}
	// Сначала разрешённые рои, затем поиск по индексу живых агентов каждого роя.
	rows, err := s.conn(ctx).QueryContext(ctx, `
		WITH live AS (SELECT `+agentCols+` FROM agents WHERE phase <> 'deleted')
		SELECT a.*, p.name, p.source, p.state, COALESCE(r.name,'Unavailable'), COALESCE(r.model,''), COALESCE(t.state,'')
		FROM json_each(?) scope CROSS JOIN live a ON a.swarm_id = scope.value
		LEFT JOIN managed_pools p ON p.uid = a.pool_uid
		LEFT JOIN agent_roles r ON r.id = a.role
		LEFT JOIN assignments t ON t.agent_uid=a.uid AND t.state IN ('assigned','working','blocked')
 ORDER BY scope.key, a.uid`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentListRow
	for rows.Next() {
		var row AgentListRow
		var source string
		row.Agent, err = scanAgent(rows, &row.PoolName, &source, &row.PoolState, &row.RoleName, &row.RoleModel, &row.AssignmentState)
		if err != nil {
			return nil, err
		}
		var snapshot SourceSnapshot
		if err := json.Unmarshal([]byte(source), &snapshot); err != nil {
			return nil, err
		}
		row.PoolNode = snapshot.Node
		out = append(out, row)
	}
	return out, rows.Err()
}

// AgentRoleName returns the display name for a role ID, or the default role for an empty ID.
func (s *Store) AgentRoleName(ctx context.Context, id string) (string, error) {
	var name string
	err := s.conn(ctx).QueryRowContext(ctx, `SELECT name FROM agent_roles WHERE id=COALESCE(NULLIF(?,''),(SELECT id FROM agent_roles WHERE is_default=1))`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}
