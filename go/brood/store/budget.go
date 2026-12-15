package store

import (
	"context"
	"database/sql"
	"errors"
)

// Снимок имён переживает удаление роя или его владельца. Счётчик привязан
// к UID, не к имени и не к перезапускаемой сессии агента.
const budgetSchema = `CREATE TABLE project_budgets (
 project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 token_limit INTEGER CHECK(token_limit >= 0)
);
CREATE TABLE gateway_usage (
 project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 swarm_id TEXT NOT NULL,
 swarm_name TEXT NOT NULL,
 agent_uid TEXT NOT NULL UNIQUE,
 agent_name TEXT NOT NULL,
 requests INTEGER NOT NULL DEFAULT 1,
 unavailable INTEGER NOT NULL DEFAULT 1 CHECK(unavailable >= 0),
 input_tokens INTEGER NOT NULL DEFAULT 0,
 output_tokens INTEGER NOT NULL DEFAULT 0,
 cache_read INTEGER NOT NULL DEFAULT 0,
 cache_write INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(project_id, swarm_id, agent_uid)
)`

// ErrBudgetExceeded prohibits new work, never continuation of existing work.
var ErrBudgetExceeded = errors.New("the project token budget is exhausted; no new work was admitted. Ask an administrator to raise the budget")

type GatewayTokens struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_tokens"`
	CacheWrite int64 `json:"cache_write_tokens"`
}

// Total counts each token once, including separate cache buckets.
func (t GatewayTokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

type GatewayUsage struct {
	GatewayTokens
	Tokens      int64  `json:"tokens"`
	Requests    int64  `json:"requests"`
	Unavailable int64  `json:"unavailable"`
	Swarm       string `json:"swarm,omitempty"`
	Agent       string `json:"agent,omitempty"`
}

type BudgetReport struct {
	GatewayUsage
	Project string         `json:"project"`
	Limit   *int64         `json:"limit,string"`
	Status  string         `json:"status"`
	Swarms  []GatewayUsage `json:"swarms"`
	Agents  []GatewayUsage `json:"agents"`
}

// BeginGatewayRequest records an attempt before forwarding it. A disconnect,
// crash or missing provider report leaves an explicit gap, not a zero charge.
func (s *Store) BeginGatewayRequest(ctx context.Context, uid string, generation int64) error {
	result, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO gateway_usage(project_id,swarm_id,swarm_name,agent_uid,agent_name)
 SELECT sw.project_id,sw.id,sw.name,a.uid,a.name FROM agents a JOIN swarms sw ON sw.id=a.swarm_id
 WHERE a.uid=? AND a.incarnation=? AND a.phase!='deleted' AND sw.state='active'
 ON CONFLICT(agent_uid) DO UPDATE SET requests=requests+1, unavailable=unavailable+1`, uid, generation)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordGatewayTokens completes one attempt using only backend counters.
func (s *Store) RecordGatewayTokens(ctx context.Context, uid string, t GatewayTokens) error {
	result, err := s.conn(ctx).ExecContext(ctx, `UPDATE gateway_usage SET unavailable=unavailable-1,
 input_tokens=input_tokens+?, output_tokens=output_tokens+?, cache_read=cache_read+?, cache_write=cache_write+?
 WHERE agent_uid=? AND unavailable>0`, t.Input, t.Output, t.CacheRead, t.CacheWrite, uid)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetProjectBudget sets a lifetime token limit. Nil removes the limit.
func (s *Store) SetProjectBudget(ctx context.Context, projectID string, limit *int64) error {
	result, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO project_budgets SELECT id,? FROM projects WHERE id=?
 ON CONFLICT(project_id) DO UPDATE SET token_limit=excluded.token_limit`, limit, projectID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CheckProjectBudget must run in the same WithTx context as new work admission.
func (s *Store) CheckProjectBudget(ctx context.Context, projectID string) error {
	status, err := s.ProjectBudgetStatus(ctx, projectID)
	if err == nil && status == "exhausted" {
		return ErrBudgetExceeded
	}
	return err
}

// ProjectBudgetStatus reports admission pressure without exposing other swarms' usage.
func (s *Store) ProjectBudgetStatus(ctx context.Context, projectID string) (string, error) {
	var limit *int64
	var tokens int64
	err := s.conn(ctx).QueryRowContext(ctx, `SELECT b.token_limit,CASE WHEN b.token_limit IS NULL THEN 0 ELSE
 (SELECT coalesce(sum(input_tokens+output_tokens+cache_read+cache_write),0) FROM gateway_usage WHERE project_id=p.id) END
 FROM projects p LEFT JOIN project_budgets b ON b.project_id=p.id WHERE p.id=?`, projectID).Scan(&limit, &tokens)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return budgetStatus(limit, tokens), nil
}

func budgetStatus(limit *int64, tokens int64) string {
	switch {
	case limit == nil:
		return "unlimited"
	case tokens >= *limit:
		return "exhausted"
	case tokens >= *limit-*limit/5:
		return "warning"
	default:
		return "ok"
	}
}

func (u *GatewayUsage) add(v GatewayUsage) {
	u.Input += v.Input
	u.Output += v.Output
	u.CacheRead += v.CacheRead
	u.CacheWrite += v.CacheWrite
	u.Tokens += v.Tokens
	u.Requests += v.Requests
	u.Unavailable += v.Unavailable
}

// ProjectBudget returns a consistent snapshot grouped by durable identities.
func (s *Store) ProjectBudget(ctx context.Context, projectID string) (BudgetReport, error) {
	report := BudgetReport{Swarms: []GatewayUsage{}, Agents: []GatewayUsage{}}
	err := s.WithTx(ctx, func(ctx context.Context) error {
		db := s.conn(ctx)
		err := db.QueryRowContext(ctx, `SELECT p.name,b.token_limit FROM projects p LEFT JOIN project_budgets b ON b.project_id=p.id WHERE p.id=?`, projectID).Scan(&report.Project, &report.Limit)
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		rows, err := db.QueryContext(ctx, `SELECT swarm_id,swarm_name,agent_name,requests,unavailable,input_tokens,output_tokens,cache_read,cache_write
 FROM gateway_usage WHERE project_id=? ORDER BY swarm_name,swarm_id,agent_name,agent_uid`, projectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		var last string
		for rows.Next() {
			var id string
			var u GatewayUsage
			if err := rows.Scan(&id, &u.Swarm, &u.Agent, &u.Requests, &u.Unavailable, &u.Input, &u.Output, &u.CacheRead, &u.CacheWrite); err != nil {
				return err
			}
			u.Swarm = report.Project + "/" + u.Swarm
			u.Tokens = u.Total()
			if len(report.Swarms) == 0 || id != last {
				report.Swarms = append(report.Swarms, GatewayUsage{Swarm: u.Swarm})
				last = id
			}
			report.Swarms[len(report.Swarms)-1].add(u)
			report.GatewayUsage.add(u)
			report.Agents = append(report.Agents, u)
		}
		return rows.Err()
	})
	report.Status = budgetStatus(report.Limit, report.Tokens)
	return report, err
}
