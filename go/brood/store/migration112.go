package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed testdata/release112.sql
var release112Schema string

// Снятие CHECK не меняет формат строк. Пересоздание agents через DROP
// затронуло бы таблицы с ON DELETE CASCADE. Меняем только проверенный DDL
// по процедуре SQLite для изменений схемы без изменения записей.
func migrateAgents112(ctx context.Context, tx *sql.Tx) error {
	const oldCheck = ",\n    CHECK (parent_uid = '' OR delegator_id = '')"
	var old string
	if err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE type='table' AND name='agents'`).Scan(&old); err != nil {
		return fmt.Errorf("inspect schema 112 agents: %w", err)
	}
	target := strings.Replace(old, oldCheck, "", 1)
	_, ddl, ok := strings.Cut(release112Schema, "CREATE TABLE agents (")
	if !ok {
		return fmt.Errorf("missing release 112 agents schema")
	}
	ddl, _, _ = strings.Cut(ddl, ";")
	if target == old || old != "CREATE TABLE agents ("+ddl {
		return fmt.Errorf("%w: agents differs from release 112; database unchanged", errIncompatibleSchema)
	}
	var cookie int64
	if err := tx.QueryRowContext(ctx, `PRAGMA schema_version`).Scan(&cookie); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA writable_schema=ON`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sqlite_schema SET sql=? WHERE type='table' AND name='agents'`, target); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA schema_version=%d`, cookie+1)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA writable_schema=RESET`); err != nil {
		return err
	}
	var integrity string
	if err := tx.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		return fmt.Errorf("schema 112 migration failed integrity check; database unchanged")
	}
	var broken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`).Scan(&broken); err != nil || broken {
		return fmt.Errorf("schema 112 migration failed foreign key check; database unchanged")
	}
	_, err := tx.ExecContext(ctx, `PRAGMA user_version=113`)
	return err
}
