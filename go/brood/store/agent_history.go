package store

import (
	"context"
	"database/sql"
)

// История меняется в той же транзакции, что и агент, независимо от того,
// кто сменил этап: команда, сверка с пулом или восстановление после сбоя.
// Для задачи провайдера сохраняем только факт привязки, не сам ключ.
const historyTable = `CREATE TABLE agent_history (
 agent_uid TEXT NOT NULL REFERENCES agents(uid) ON DELETE CASCADE,
 seq INTEGER PRIMARY KEY,
 at TEXT NOT NULL,
 operation TEXT NOT NULL,
 stage TEXT NOT NULL,
 phase TEXT NOT NULL,
 unsent INTEGER NOT NULL,
 submitted INTEGER NOT NULL,
 error_code TEXT NOT NULL,
 error TEXT NOT NULL
)`
const historyIndex = `CREATE INDEX agent_history_recent ON agent_history(agent_uid, seq)`
const historyInsert = ` BEGIN
 INSERT INTO agent_history VALUES(NEW.uid,NULL,NEW.updated_at,NEW.operation,NEW.stage,NEW.phase,NEW.unsent,NEW.upid<>'',NEW.error_code,NEW.error);
END`
const historyCreate = `CREATE TRIGGER agent_history_create AFTER INSERT ON agents` + historyInsert
const historyChange = `CREATE TRIGGER agent_history_change AFTER UPDATE ON agents
 WHEN OLD.operation_id<>NEW.operation_id OR OLD.operation<>NEW.operation OR OLD.stage<>NEW.stage
 OR OLD.phase<>NEW.phase OR OLD.unsent<>NEW.unsent OR OLD.upid<>NEW.upid
 OR OLD.error_code<>NEW.error_code OR OLD.error<>NEW.error` + historyInsert
const historySchema = historyTable + ";" + historyIndex + ";" + historyCreate + ";" + historyChange

func verifyHistory(ctx context.Context, tx *sql.Tx) error {
	if err := checkSchema(ctx, tx, historyTable); err != nil {
		return err
	}
	if err := checkObject(ctx, tx, "index", "agent_history_recent", historyIndex); err != nil {
		return err
	}
	if err := checkObject(ctx, tx, "trigger", "agent_history_create", historyCreate); err != nil {
		return err
	}
	return checkObject(ctx, tx, "trigger", "agent_history_change", historyChange)
}

// AgentOperation is one public lifecycle transition, not a session reservation.
type AgentOperation struct {
	At        string `json:"at"`
	Operation string `json:"operation"`
	Stage     string `json:"stage"`
	Phase     string `json:"phase"`
	Unsent    bool   `json:"unsent"`
	Submitted bool   `json:"submitted"`
	ErrorCode string `json:"errorCode"`
	Error     string `json:"error"`
}

// AgentOperations returns up to 100 recent transitions, newest first. A reused
// name selects only the live agent, otherwise the most recently deleted one.
func (s *Store) AgentOperations(ctx context.Context, swarm, name string) ([]AgentOperation, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT at,operation,stage,phase,unsent,submitted,error_code,error FROM agent_history
 WHERE agent_uid=(SELECT uid FROM agents WHERE swarm_id=? AND name=? ORDER BY phase='deleted',created_at DESC,rowid DESC LIMIT 1)
 ORDER BY seq DESC LIMIT 100`, swarm, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []AgentOperation
	for rows.Next() {
		var e AgentOperation
		if err := rows.Scan(&e.At, &e.Operation, &e.Stage, &e.Phase, &e.Unsent, &e.Submitted, &e.ErrorCode, &e.Error); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, ErrNotFound
	}
	return events, nil
}
