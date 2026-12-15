package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
)

const assignmentSchema = `CREATE TABLE assignments (
 swarm_id TEXT NOT NULL REFERENCES swarms(id) ON DELETE CASCADE,
 number INTEGER NOT NULL, parent INTEGER NOT NULL,
 author TEXT NOT NULL, assignee TEXT NOT NULL, agent_uid TEXT NOT NULL, generation INTEGER NOT NULL,
 subject TEXT NOT NULL, body TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('assigned','working','blocked','done','cancelled')),
 result TEXT NOT NULL, artifact TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 PRIMARY KEY(swarm_id,number)
)`
const assignmentIndex = `CREATE UNIQUE INDEX one_open_assignment ON assignments(agent_uid) WHERE state IN ('assigned','working','blocked')`

func assignmentDDL() string { return assignmentSchema + ";" + assignmentIndex }
func verifyAssignments(ctx context.Context, tx *sql.Tx) error {
	if err := checkSchema(ctx, tx, assignmentSchema); err != nil {
		return err
	}
	return checkObject(ctx, tx, "index", "one_open_assignment", assignmentIndex)
}

var ErrAssignmentConflict = errors.New("assignment unavailable or changed; nothing saved, check assignments, the agent and the artifact version")
var ErrAssignmentText = errors.New("nothing saved; use a one-line subject up to 160 bytes and text up to 4096 bytes")

type Assignment struct {
	Number     int    `json:"number"`
	Parent     int    `json:"parent,omitempty"`
	Author     string `json:"author"`
	Assignee   string `json:"assignee"`
	AgentUID   string `json:"-"`
	Generation int64  `json:"-"`
	Subject    string `json:"subject"`
	Body       string `json:"body"`
	State      string `json:"state"`
	Result     string `json:"result"`
	Artifact   string `json:"artifact_version_id,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

const assignmentColumns = `number,parent,author,assignee,agent_uid,generation,subject,body,state,result,artifact,created_at,updated_at`

func (a *Assignment) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&a.Number, &a.Parent, &a.Author, &a.Assignee, &a.AgentUID, &a.Generation, &a.Subject, &a.Body, &a.State, &a.Result, &a.Artifact, &a.CreatedAt, &a.UpdatedAt)
}

// Assignments returns a bounded page in reverse creation order. Zero starts at the latest.
func (s *Store) Assignments(ctx context.Context, swarm string, before int, active bool) ([]Assignment, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT `+assignmentColumns+` FROM assignments WHERE swarm_id=? AND (?=0 OR number<?) AND (NOT ? OR state IN ('assigned','working','blocked')) ORDER BY number DESC LIMIT 8`, swarm, before, before, active)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Assignment{}
	for rows.Next() {
		var a Assignment
		if err := a.scan(rows); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) Assign(ctx context.Context, swarm string, a Assignment) (Assignment, error) {
	if !validMemoryText(a.Subject, 160) || strings.ContainsFunc(a.Subject, unicode.IsControl) || a.Body != "" && !validMemoryText(a.Body, 4096) {
		return Assignment{}, ErrAssignmentText
	}
	err := s.WithTx(ctx, func(ctx context.Context) error {
		sw, err := s.GetSwarm(ctx, swarm)
		if err != nil {
			return err
		}
		if err := s.CheckProjectBudget(ctx, sw.ProjectID); err != nil {
			return err
		}
		db := s.conn(ctx)
		now := nowRFC3339()
		err = a.scan(db.QueryRowContext(ctx, `INSERT INTO assignments(swarm_id,`+assignmentColumns+`)
   SELECT s.id,(SELECT coalesce(max(number),0)+1 FROM assignments WHERE swarm_id=s.id),
          ?,?,a.name,a.uid,a.incarnation,?,?,'assigned','','',?,?
   FROM agents a JOIN swarms s ON a.swarm_id=s.id
   WHERE a.uid=? AND a.incarnation=? AND s.id=? AND s.state='active'
     AND a.phase='running' AND a.desired='running' AND a.stage='done'
     AND (?=0 OR EXISTS (SELECT 1 FROM assignments WHERE swarm_id=s.id
          AND number=? AND state IN ('working','assigned','blocked')))
   ON CONFLICT DO NOTHING RETURNING `+assignmentColumns,
			a.Parent, a.Author, a.Subject, a.Body, now, now, a.AgentUID, a.Generation, swarm, a.Parent, a.Parent))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAssignmentConflict
		}
		return err
	})
	return a, err
}

// UpdateAssignment binds reports to the original agent generation. Only the operator cancels.
func (s *Store) UpdateAssignment(ctx context.Context, swarm string, agent *Agent, n int, state, text, artifact string) (Assignment, error) {
	var a Assignment
	if (state == "done" || state == "blocked") && !validMemoryText(text, 4096) {
		return a, ErrAssignmentText
	}
	err := s.WithTx(ctx, func(ctx context.Context) error {
		db := s.conn(ctx)
		err := a.scan(db.QueryRowContext(ctx, `SELECT `+assignmentColumns+` FROM assignments WHERE swarm_id=? AND number=? AND state IN ('assigned','working','blocked')`, swarm, n))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAssignmentConflict
		}
		if err != nil {
			return err
		}
		if agent == nil && state != "cancelled" {
			return ErrAssignmentConflict
		}
		if agent != nil && (a.AgentUID != agent.UID || a.Generation != agent.Incarnation || agent.SwarmID != swarm) {
			return ErrAssignmentConflict
		}
		switch state {
		case "cancelled":
			if agent != nil {
				return ErrAssignmentConflict
			}
		case "working":
			if a.State == "working" {
				return ErrAssignmentConflict
			}
		case "blocked", "done":
		default:
			return ErrAssignmentConflict
		}
		if artifact != "" {
			if _, err := s.GetArtifact(ctx, swarm, artifact); err != nil {
				return err
			}
		}
		return a.scan(db.QueryRowContext(ctx, `UPDATE assignments SET state=?,result=?,artifact=?,updated_at=? WHERE swarm_id=? AND number=? RETURNING `+assignmentColumns, state, text, artifact, nowRFC3339(), swarm, n))
	})
	return a, err
}
