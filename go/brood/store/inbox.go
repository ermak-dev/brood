package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const inboxSchema = `CREATE TABLE owner_inbox (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 owner_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 swarm_id TEXT NOT NULL REFERENCES swarms(id) ON DELETE CASCADE,
 agent_uid TEXT NOT NULL, agent_name TEXT NOT NULL, generation INTEGER NOT NULL,
 message TEXT NOT NULL, artifact_version_id TEXT REFERENCES swarm_artifact_versions(id),
 created_at TEXT NOT NULL, is_read INTEGER NOT NULL DEFAULT 0 CHECK(is_read IN (0,1))
)`

const inboxIndex = `CREATE INDEX inbox_by_owner ON owner_inbox(owner_id,id)`

func inboxDDL() string { return inboxSchema + ";" + inboxIndex }

func verifyInbox(ctx context.Context, tx *sql.Tx) error {
	if err := checkSchema(ctx, tx, inboxSchema); err != nil {
		return err
	}
	return checkObject(ctx, tx, "index", "inbox_by_owner", inboxIndex)
}

type InboxMessage struct {
	ID                int64  `json:"id"`
	Project           string `json:"project"`
	Swarm             string `json:"swarm"`
	SwarmID           string `json:"swarm_id"`
	Agent             string `json:"agent"`
	AgentUID          string `json:"-"`
	Generation        int64  `json:"generation"`
	Message           string `json:"message"`
	CreatedAt         string `json:"created_at"`
	Read              bool   `json:"read"`
	ArtifactVersionID string `json:"artifact_version_id,omitempty"`
}

// SaveInbox binds the message to the current owner and sender in one write.
func (s *Store) SaveInbox(ctx context.Context, a Agent, body, version string) (string, error) {
	if strings.TrimSpace(body) == "" || strings.ContainsRune(body, 0) {
		return "", errors.New("empty or invalid message")
	}
	var owner string
	err := s.conn(ctx).QueryRowContext(ctx, `INSERT INTO owner_inbox(owner_id,swarm_id,agent_uid,agent_name,generation,message,artifact_version_id,created_at)
 SELECT s.owner_id,s.id,a.uid,a.name,a.incarnation,?,NULLIF(?,''),?
 FROM agents a JOIN swarms s ON s.id=a.swarm_id JOIN users u ON u.id=s.owner_id
 WHERE a.uid=? AND a.incarnation=? AND a.swarm_id=? AND a.phase='running' AND s.state='active' AND u.disabled=0
 AND (?='' OR EXISTS(SELECT 1 FROM swarm_artifact_versions WHERE id=? AND swarm_id=s.id))
 RETURNING owner_id`, body, version, nowRFC3339(), a.UID, a.Incarnation, a.SwarmID, version, version).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return owner, err
}

// После передачи роя ни прежний, ни новый владелец не получает доступ к чужой переписке.
const inboxFields = `SELECT i.id,p.name,s.name,s.id,i.agent_name,i.agent_uid,i.generation,i.created_at,i.is_read,coalesce(i.artifact_version_id,''),`
const inboxScope = ` FROM owner_inbox i JOIN swarms s ON s.id=i.swarm_id JOIN projects p ON p.id=s.project_id
 WHERE i.owner_id=? AND s.owner_id=i.owner_id AND s.state='active'`

func scanInbox(row interface{ Scan(...any) error }) (InboxMessage, error) {
	var m InboxMessage
	err := row.Scan(&m.ID, &m.Project, &m.Swarm, &m.SwarmID, &m.Agent, &m.AgentUID, &m.Generation, &m.CreatedAt, &m.Read, &m.ArtifactVersionID, &m.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// ListInbox returns up to 50 previews, newest first. Zero starts the first page.
func (s *Store) ListInbox(ctx context.Context, owner string, before int64) ([]InboxMessage, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, inboxFields+`substr(i.message,1,240)`+inboxScope+` AND (?=0 OR i.id<?) ORDER BY i.id DESC LIMIT 50`, owner, before, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxMessage{}
	for rows.Next() {
		m, err := scanInbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetInbox(ctx context.Context, owner string, id int64) (InboxMessage, error) {
	return scanInbox(s.conn(ctx).QueryRowContext(ctx, inboxFields+`i.message`+inboxScope+` AND i.id=?`, owner, id))
}

func (s *Store) ReadInbox(ctx context.Context, owner string, id int64) (InboxMessage, error) {
	var m InboxMessage
	err := s.WithTx(ctx, func(ctx context.Context) error {
		var err error
		m, err = s.GetInbox(ctx, owner, id)
		if err != nil || m.Read {
			return err
		}
		_, err = s.conn(ctx).ExecContext(ctx, `UPDATE owner_inbox SET is_read=1 WHERE id=? AND owner_id=?`, id, owner)
		m.Read = true
		return err
	})
	return m, err
}
