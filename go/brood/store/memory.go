package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const memorySchema = `CREATE TABLE swarm_memory (
 swarm_id TEXT NOT NULL REFERENCES swarms(id) ON DELETE CASCADE,
 name TEXT NOT NULL, version INTEGER NOT NULL CHECK(version > 0),
 author TEXT NOT NULL, created_at TEXT NOT NULL, archived INTEGER NOT NULL,
 body TEXT NOT NULL, PRIMARY KEY(swarm_id,name,version)
);
CREATE TABLE swarm_checks (
 swarm_id TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL,
 author TEXT NOT NULL, created_at TEXT NOT NULL, source TEXT NOT NULL,
 method TEXT NOT NULL, outcome TEXT NOT NULL, evidence TEXT NOT NULL,
 FOREIGN KEY(swarm_id,name,version) REFERENCES swarm_memory(swarm_id,name,version) ON DELETE CASCADE
)`

var (
	ErrMemoryConflict = errors.New("memory changed; nothing saved, read the latest version before editing")
	ErrMemoryInput    = errors.New("use nonblank text and a single-line name without surrounding spaces; limits in bytes: name 96, body 8192, method 256, evidence 1024; nothing saved")
	ErrMemoryLimit    = errors.New("memory limit reached (64 names, 1024 revisions per swarm, 8 checks per revision); nothing saved, choose another revision or swarm")
)

type MemoryHead struct {
	Name      string `json:"name"`
	Version   int    `json:"version"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	Archived  bool   `json:"archived"`
}

type MemoryEntry struct {
	MemoryHead
	Body   string        `json:"body"`
	Checks []MemoryCheck `json:"checks"`
}

type MemoryCheck struct {
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	Source    string `json:"source"`
	Method    string `json:"method"`
	Outcome   string `json:"outcome"`
	Evidence  string `json:"evidence"`
}

func validMemoryText(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

const activeMemory = ` FROM swarm_memory m JOIN swarms s ON m.swarm_id=s.id WHERE s.state='active' AND m.swarm_id=? `

func (s *Store) ListMemory(ctx context.Context, swarm string) ([]MemoryHead, error) {
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT m.name,m.version,m.author,m.created_at,m.archived`+activeMemory+`AND m.version=(SELECT max(version) FROM swarm_memory WHERE swarm_id=m.swarm_id AND name=m.name) ORDER BY m.name`, swarm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MemoryHead{}
	for rows.Next() {
		var h MemoryHead
		if err = rows.Scan(&h.Name, &h.Version, &h.Author, &h.CreatedAt, &h.Archived); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// PutMemory appends only if the supplied version is still current (zero creates).
func (s *Store) PutMemory(ctx context.Context, swarm string, e MemoryEntry) (MemoryEntry, error) {
	if !validMemoryText(e.Name, 96) || strings.TrimSpace(e.Name) != e.Name || strings.ContainsFunc(e.Name, unicode.IsControl) || !validMemoryText(e.Body, 8192) {
		return MemoryEntry{}, ErrMemoryInput
	}
	e.Checks = []MemoryCheck{}
	err := s.WithTx(ctx, func(ctx context.Context) error {
		db := s.conn(ctx)
		var count, names, current int
		err := db.QueryRowContext(ctx, `SELECT count(m.version),count(DISTINCT m.name),coalesce(max(CASE WHEN m.name=? THEN m.version END),0) FROM swarms s LEFT JOIN swarm_memory m ON s.id=m.swarm_id WHERE s.id=? AND s.state='active' GROUP BY s.id`, e.Name, swarm).Scan(&count, &names, &current)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current != e.Version {
			return ErrMemoryConflict
		}
		if count >= 1024 || current == 0 && names >= 64 {
			return ErrMemoryLimit
		}
		e.Version++
		e.CreatedAt = nowRFC3339()
		_, err = db.ExecContext(ctx, `INSERT INTO swarm_memory(swarm_id,name,version,author,created_at,archived,body) VALUES(?,?,?,?,?,?,?)`, swarm, e.Name, e.Version, e.Author, e.CreatedAt, e.Archived, e.Body)
		return err
	})
	return e, err
}

// GetMemory reads an immutable revision and its own checks. Zero selects the latest revision.
func (s *Store) GetMemory(ctx context.Context, swarm, name string, version int) (MemoryEntry, error) {
	e := MemoryEntry{Checks: []MemoryCheck{}}
	db := s.conn(ctx)
	err := db.QueryRowContext(ctx, `SELECT m.name,m.version,m.author,m.created_at,m.archived,m.body`+activeMemory+`AND m.name=? AND (?=0 OR m.version=?) ORDER BY m.version DESC LIMIT 1`, swarm, name, version, version).Scan(&e.Name, &e.Version, &e.Author, &e.CreatedAt, &e.Archived, &e.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return MemoryEntry{}, ErrNotFound
	}
	if err != nil {
		return MemoryEntry{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT author,created_at,source,method,outcome,evidence FROM swarm_checks WHERE swarm_id=? AND name=? AND version=? ORDER BY rowid`, swarm, name, e.Version)
	if err != nil {
		return MemoryEntry{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var c MemoryCheck
		if err = rows.Scan(&c.Author, &c.CreatedAt, &c.Source, &c.Method, &c.Outcome, &c.Evidence); err != nil {
			return MemoryEntry{}, err
		}
		e.Checks = append(e.Checks, c)
	}
	return e, rows.Err()
}

func (s *Store) CheckMemory(ctx context.Context, swarm, name string, version int, c MemoryCheck) (MemoryCheck, error) {
	if !validMemoryText(c.Method, 256) || !validMemoryText(c.Evidence, 1024) {
		return MemoryCheck{}, ErrMemoryInput
	}
	err := s.WithTx(ctx, func(ctx context.Context) error {
		db := s.conn(ctx)
		var count int
		err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM swarm_checks WHERE swarm_id=m.swarm_id AND name=m.name AND version=m.version)`+activeMemory+`AND m.name=? AND m.version=?`, swarm, name, version).Scan(&count)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if count >= 8 {
			return ErrMemoryLimit
		}
		c.CreatedAt = nowRFC3339()
		_, err = db.ExecContext(ctx, `INSERT INTO swarm_checks(swarm_id,name,version,author,created_at,source,method,outcome,evidence) VALUES(?,?,?,?,?,?,?,?,?)`, swarm, name, version, c.Author, c.CreatedAt, c.Source, c.Method, c.Outcome, c.Evidence)
		return err
	})
	return c, err
}
