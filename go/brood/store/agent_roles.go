package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"brood.dev/go/brood/actormodel"
)

const agentRoleSchema = `CREATE TABLE agent_roles (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL UNIQUE,
    prompt TEXT NOT NULL,
    model TEXT NOT NULL DEFAULT '',
    permissions TEXT NOT NULL,
    is_default INTEGER NOT NULL CHECK (is_default IN (0, 1)),
    is_builtin_master INTEGER NOT NULL DEFAULT 0 CHECK (is_builtin_master IN (0, 1))
)`

const agentRoleDefaultIndex = `CREATE UNIQUE INDEX agent_roles_default ON agent_roles(is_default) WHERE is_default = 1`

func verifyAgentRoleSchema(ctx context.Context, tx *sql.Tx) error {
	if err := checkSchema(ctx, tx, agentRoleSchema); err != nil {
		return err
	}
	return checkObject(ctx, tx, "index", "agent_roles_default", agentRoleDefaultIndex)
}

// BuiltInMasterRoleID returns the seeded master's role ID, or an empty ID if it was deleted.
func (s *Store) BuiltInMasterRoleID(ctx context.Context) (string, error) {
	var id string
	err := s.conn(ctx).QueryRowContext(ctx, `SELECT id FROM agent_roles WHERE is_builtin_master = 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// AgentRole is a global session prompt, model override, and set of permissions. Agents
// contains the names of non-deleted agents assigned to the role; it is read-only.
type AgentRole struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Prompt      string   `json:"prompt"`
	Model       string   `json:"model"`
	Permissions []string `json:"permissions"`
	Default     bool     `json:"default"`
	Agents      []string `json:"agents"`
}

var (
	ErrInvalidAgentRole = errors.New("invalid agent role")
	ErrAgentRoleDefault = errors.New("the default agent role must remain assigned")
	ErrAgentRoleInUse   = errors.New("agent role is in use")
)

// ManagesAgents reports whether the role lets an agent change other agents.
// Such a role is never the default: a new agent gets it only by an explicit
// choice of the operator or of the master that adds it.
func (r AgentRole) ManagesAgents() bool {
	return slices.ContainsFunc(r.Permissions, ManagesAgentPermission)
}

// ManagesAgentPermission identifies permissions requiring a swarm manager as delegator.
func ManagesAgentPermission(permission string) bool {
	switch permission {
	case "tail:swarm", "add", "start", "stop", "restart", "fresh", "slash", "reset", "rm":
		return true
	default:
		return false
	}
}

func (r AgentRole) validate() error {
	if r.Model != "" && !actormodel.ValidName(r.Model) {
		return fmt.Errorf("%w: choose a valid model ID", ErrInvalidAgentRole)
	}
	if r.Name == "" {
		return fmt.Errorf("%w: enter a name for the role", ErrInvalidAgentRole)
	}
	if r.Default && r.ManagesAgents() {
		return fmt.Errorf("%w: remove agent management permissions before making %q the default role", ErrInvalidAgentRole, r.Name)
	}
	seen := make(map[string]bool, len(r.Permissions))
	for _, permission := range r.Permissions {
		switch permission {
		case "agents", "diagnose", "send:agents", "send:operator", "tail:self", "artifact_publish", "artifact_get", "memory_list", "memory_get", "memory_put", "memory_check":
		default:
			if !ManagesAgentPermission(permission) {
				return fmt.Errorf("%w: remove unknown permission %q", ErrInvalidAgentRole, permission)
			}
		}
		if seen[permission] {
			return fmt.Errorf("%w: remove duplicate permission %q", ErrInvalidAgentRole, permission)
		}
		seen[permission] = true
	}
	if seen["tail:self"] && seen["tail:swarm"] {
		return fmt.Errorf("%w: choose one terminal access scope", ErrInvalidAgentRole)
	}
	return nil
}

const agentRoleCols = `id,name,prompt,model,permissions,is_default`
const agentRoleAgents = `(SELECT json_group_array(name ORDER BY name,uid) FROM agents WHERE live_role_id=agent_roles.id)`

func scanAgentRole(row interface{ Scan(...any) error }, includeAgents bool) (AgentRole, error) {
	var role AgentRole
	var permissions, agents string
	fields := []any{&role.ID, &role.Name, &role.Prompt, &role.Model, &permissions, &role.Default}
	if includeAgents {
		fields = append(fields, &agents)
	}
	if err := row.Scan(fields...); err != nil {
		return AgentRole{}, err
	}
	if err := json.Unmarshal([]byte(permissions), &role.Permissions); err != nil {
		return AgentRole{}, err
	}
	if includeAgents {
		if err := json.Unmarshal([]byte(agents), &role.Agents); err != nil {
			return AgentRole{}, err
		}
	}
	return role, nil
}

// GetAgentRole returns a global role. An empty roleID selects the default.
func (s *Store) GetAgentRole(ctx context.Context, roleID string) (AgentRole, error) {
	return s.getAgentRole(ctx, roleID, true)
}

// ResolveAgentRole finds a role by ID, then by name in any letter case:
// agents see role names in the roster and name the role they add. An empty
// selector is the default role.
func (s *Store) ResolveAgentRole(ctx context.Context, selector string) (AgentRole, error) {
	if role, err := s.getAgentRole(ctx, selector, false); err == nil || !errors.Is(err, ErrNotFound) {
		return role, err
	}
	// SQLite NOCASE сворачивает только ASCII, а имена ролей бывают русскими,
	// поэтому регистр сворачивается здесь, а не в запросе.
	roles, err := s.ListAgentRoles(ctx)
	if err != nil {
		return AgentRole{}, err
	}
	for _, role := range roles {
		if strings.EqualFold(role.Name, selector) {
			role.Agents = nil
			return role, nil
		}
	}
	return AgentRole{}, fmt.Errorf("%w: there is no role %q; list the roles in the panel", ErrNotFound, selector)
}

func (s *Store) getAgentRole(ctx context.Context, roleID string, includeAgents bool) (AgentRole, error) {
	cols := agentRoleCols
	if includeAgents {
		cols += "," + agentRoleAgents
	}
	query := `SELECT ` + cols + ` FROM agent_roles`
	var row *sql.Row
	if roleID == "" {
		row = s.conn(ctx).QueryRowContext(ctx, query+` WHERE is_default=1`)
	} else {
		row = s.conn(ctx).QueryRowContext(ctx, query+` WHERE id=?`, roleID)
	}
	role, err := scanAgentRole(row, includeAgents)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRole{}, fmt.Errorf("%w: choose an agent role from the list", ErrNotFound)
	}
	return role, err
}

// ListAgentRoles lists global roles by name.
func (s *Store) ListAgentRoles(ctx context.Context) ([]AgentRole, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT `+agentRoleCols+`,`+agentRoleAgents+` FROM agent_roles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []AgentRole{}
	for rows.Next() {
		role, err := scanAgentRole(rows, true)
		if err != nil {
			return nil, err
		}
		roles = append(roles, role)
	}
	return roles, rows.Err()
}

// CreateAgentRole inserts a role with a generated ID. A new default replaces the old one.
func (s *Store) CreateAgentRole(ctx context.Context, role AgentRole) (AgentRole, error) {
	role.Name = strings.TrimSpace(role.Name)
	if err := role.validate(); err != nil {
		return AgentRole{}, err
	}
	role.ID = NewID()
	role.Agents = []string{}
	role.Permissions = append([]string{}, role.Permissions...)
	err := s.WithTx(ctx, func(ctx context.Context) error {
		_, err := s.conn(ctx).ExecContext(ctx,
			`INSERT INTO agent_roles (id,name,prompt,model,permissions,is_default) VALUES (?,?,?,?,?,0)`,
			role.ID, role.Name, role.Prompt, role.Model, encodeJSON(role.Permissions))
		if err != nil {
			return wrapUnique(err, fmt.Sprintf("agent role %q", role.Name))
		}
		if role.Default {
			return s.setDefaultAgentRole(ctx, role.ID)
		}
		return nil
	})
	if err != nil {
		return AgentRole{}, err
	}
	return role, nil
}

// UpdateAgentRole replaces editable fields. A role that starts to manage
// agents applies to its live agents at once: the right comes from the role,
// and the role is the operator's decision.
func (s *Store) UpdateAgentRole(ctx context.Context, role AgentRole) error {
	if role.ID == "" {
		return fmt.Errorf("%w: select a role to update", ErrInvalidAgentRole)
	}
	role.Name = strings.TrimSpace(role.Name)
	if err := role.validate(); err != nil {
		return err
	}
	return s.WithTx(ctx, func(ctx context.Context) error {
		old, err := s.getAgentRole(ctx, role.ID, false)
		if err != nil {
			return err
		}
		if old.Default && !role.Default {
			return fmt.Errorf("%w; make another role the default first", ErrAgentRoleDefault)
		}
		_, err = s.conn(ctx).ExecContext(ctx, `UPDATE agent_roles SET name=?,prompt=?,model=?,permissions=? WHERE id=?`,
			role.Name, role.Prompt, role.Model, encodeJSON(append([]string{}, role.Permissions...)), role.ID)
		if err != nil {
			return wrapUnique(err, fmt.Sprintf("agent role %q", role.Name))
		}
		if role.Default && !old.Default {
			return s.setDefaultAgentRole(ctx, role.ID)
		}
		return nil
	})
}

// setDefaultAgentRole runs in the same write transaction as the role change.
func (s *Store) setDefaultAgentRole(ctx context.Context, roleID string) error {
	if _, err := s.conn(ctx).ExecContext(ctx, `UPDATE agent_roles SET is_default=0 WHERE is_default=1`); err != nil {
		return err
	}
	_, err := s.conn(ctx).ExecContext(ctx, `UPDATE agent_roles SET is_default=1 WHERE id=?`, roleID)
	return err
}

// DeleteAgentRole removes a non-default role with no live assignments. Agent
// tombstones retain their original role IDs without blocking deletion.
func (s *Store) DeleteAgentRole(ctx context.Context, roleID string) error {
	if roleID == "" {
		return fmt.Errorf("%w: select a role to delete", ErrInvalidAgentRole)
	}
	return s.WithTx(ctx, func(ctx context.Context) error {
		role, err := s.GetAgentRole(ctx, roleID)
		if err != nil {
			return err
		}
		if role.Default {
			return fmt.Errorf("%w; make another role the default before deleting %q", ErrAgentRoleDefault, role.Name)
		}
		if len(role.Agents) != 0 {
			return fmt.Errorf("%w: %q is assigned to %s; remove those agents first", ErrAgentRoleInUse, role.Name, strings.Join(role.Agents, ", "))
		}
		_, err = s.conn(ctx).ExecContext(ctx, `DELETE FROM agent_roles WHERE id=?`, roleID)
		return err
	})
}
