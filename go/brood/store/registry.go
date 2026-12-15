package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// schemaModule — вклад модуля в общую схему: DDL создания (таблицы,
// индексы, триггеры) и проверка того, что база ему отвечает.
type schemaModule struct {
	id     string
	create func() string
	verify func(ctx context.Context, tx *sql.Tx) error
}

// schemaModules — единый список DDL базы. Порядок важен: внешние ключи
// требуют создания родительских таблиц раньше дочерних.
var schemaModules = []schemaModule{
	{id: "core", create: func() string { return currentSchema + ";" + liveSwarmNameIndex }, verify: verifyCoreSchema},
	{id: "inbox", create: inboxDDL, verify: verifyInbox},
	{id: "assignments", create: assignmentDDL, verify: verifyAssignments},
	{id: "gateway-usage", create: func() string { return budgetSchema }, verify: func(ctx context.Context, tx *sql.Tx) error { return checkSchema(ctx, tx, budgetSchema) }},
	{id: "memory", create: func() string { return memorySchema }, verify: func(ctx context.Context, tx *sql.Tx) error { return checkSchema(ctx, tx, memorySchema) }},
	{id: "project-capacity", create: func() string { return projectCapacitySchema }, verify: verifyProjectCapacitySchema},
	{id: "agent-roles", create: func() string { return agentRoleSchema + ";" + agentRoleDefaultIndex }, verify: verifyAgentRoleSchema},
	{id: "role-fixtures", create: func() string { return roleFixtureSchema }, verify: func(ctx context.Context, tx *sql.Tx) error { return checkSchema(ctx, tx, roleFixtureSchema) }},
	{id: "inventory", create: inventoryFullSchema, verify: verifyInventorySchema},
	{id: "agent-history", create: func() string { return historySchema }, verify: verifyHistory},
	{id: "actor-operations", create: func() string { return actorOperationSchema }, verify: verifyActorOperationSchema},
	{id: "project-secret", create: func() string { return projectSecretSchema }, verify: verifyProjectSecretSchema},
	{id: "origin", create: func() string { return projectRepositorySchema }, verify: verifyOriginSchema},
	{id: "telegram", create: telegramFullSchema, verify: verifyTelegramSchema},
	{id: "telegram-session-errors", create: func() string { return telegramSessionErrorsSchema }, verify: verifyTelegramSessionErrorsSchema},
	{id: "project-ownership", create: func() string { return projectOwnershipSchema }, verify: verifyProjectOwnershipSchema},
	{id: "project-images", create: func() string { return projectImageSchema }, verify: verifyProjectImageSchema},
}

// liveSwarmNameIndex: имя неудалённого роя уникально внутри проекта.
const liveSwarmNameIndex = `CREATE UNIQUE INDEX swarms_live_name ON swarms(project_id, name) WHERE state <> 'deleted'`

// prepareSchema проверяет целевую схему до фиксации миграции.
func prepareSchema(ctx context.Context, conn *sql.Conn, want int) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema initialization: %w", err)
	}
	defer tx.Rollback()
	var version, objects int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("inspect schema version: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'`).Scan(&objects); err != nil {
		return fmt.Errorf("inspect database schema: %w", err)
	}
	switch {
	case version == 0 && objects == 0:
		for _, module := range schemaModules {
			if _, err := tx.ExecContext(ctx, module.create()); err != nil {
				return fmt.Errorf("initialize database schema (%s): %w", module.id, err)
			}
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version=%d`, want)); err != nil {
			return fmt.Errorf("initialize schema version: %w", err)
		}
	case version == 112 && want == schemaVersion:
		if err := migrateAgents112(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case version == 113 && want == schemaVersion:
		if err := migrateRoleFixtures113(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `PRAGMA user_version=114`); err != nil {
			return err
		}
		fallthrough
	case version == 114 && want == schemaVersion:
		if err := migrateSubmission114(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case version == 115 && want == schemaVersion:
		if err := migrateDiagnostics115(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case version == 116 && want == schemaVersion:
		if err := migrateRollout116(ctx, tx); err != nil {
			return err
		}
		fallthrough
	case version == 117 && want == schemaVersion:
		if _, err := tx.ExecContext(ctx, memorySchema+`; ALTER TABLE agents ADD COLUMN no_secrets INTEGER NOT NULL DEFAULT 0 CHECK (no_secrets IN (0,1)); PRAGMA user_version=118`); err != nil {
			return fmt.Errorf("migrate swarm memory and secret delivery: %w", err)
		}
		fallthrough
	case version == 118 && want == schemaVersion:
		// Поколение старых ответов неизвестно: ноль не совпадёт с живым агентом.
		if _, err := tx.ExecContext(ctx, inboxDDL()+`; ALTER TABLE telegram_artifact_replies ADD COLUMN generation INTEGER NOT NULL DEFAULT 0; PRAGMA user_version=119`); err != nil {
			return fmt.Errorf("migrate owner inbox: %w", err)
		}
		fallthrough
	case version == 119 && want == schemaVersion:
		if _, err := tx.ExecContext(ctx, assignmentDDL()+`; PRAGMA user_version=120`); err != nil {
			return fmt.Errorf("migrate assignments: %w", err)
		}
		fallthrough
	case version == 120 && want == schemaVersion:
		if _, err := tx.ExecContext(ctx, `ALTER TABLE agents ADD COLUMN model TEXT NOT NULL DEFAULT ''; PRAGMA user_version=121`); err != nil {
			return fmt.Errorf("migrate agent model: %w", err)
		}
		fallthrough
	case version == 121 && want == schemaVersion:
		if _, err := tx.ExecContext(ctx, historySchema+`;
 INSERT INTO agent_history SELECT uid,NULL,updated_at,operation,stage,phase,unsent,upid<>'',error_code,error FROM agents;
 PRAGMA user_version=122`); err != nil {
			return fmt.Errorf("migrate agent history: %w", err)
		}
		fallthrough
	case version == 122 && want == schemaVersion:
		if _, err := tx.ExecContext(ctx, budgetSchema+`; PRAGMA user_version=123`); err != nil {
			return fmt.Errorf("migrate project budgets: %w", err)
		}
		fallthrough
	case version == want:
		for _, module := range schemaModules {
			if err := module.verify(ctx, tx); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%w: found version %d, want %d; database unchanged; use a release compatible with this schema",
			errIncompatibleSchema, version, want)
	}
	if err := syncRoleFixtures(ctx, tx); err != nil {
		return fmt.Errorf("synchronize starter roles: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema initialization: %w", err)
	}
	return nil
}

// inventoryFullSchema — инвентарь Proxmox и его ограничения уникальности.
func inventoryFullSchema() string {
	statements := []string{inventorySchema}
	for _, object := range inventoryConstraints {
		statements = append(statements, object.sql)
	}
	return strings.Join(statements, ";")
}

// verifyCoreSchema сверяет базовые таблицы и индекс имён роёв.
func verifyCoreSchema(ctx context.Context, tx *sql.Tx) error {
	if err := checkSchema(ctx, tx, currentSchema); err != nil {
		return err
	}
	return checkObject(ctx, tx, "index", "swarms_live_name", liveSwarmNameIndex)
}

// verifyProjectCapacitySchema сверяет лимиты проектов.
func verifyProjectCapacitySchema(ctx context.Context, tx *sql.Tx) error {
	return checkSchema(ctx, tx, projectCapacitySchema)
}

// verifyInventorySchema сверяет инвентарь и его ограничения уникальности.
func verifyInventorySchema(ctx context.Context, tx *sql.Tx) error {
	if err := checkSchema(ctx, tx, inventorySchema); err != nil {
		return err
	}
	for _, object := range inventoryConstraints {
		if err := checkObject(ctx, tx, object.kind, object.name, object.sql); err != nil {
			return err
		}
	}
	return nil
}

// verifyActorOperationSchema сверяет таблицу броней операций над агентами.
func verifyActorOperationSchema(ctx context.Context, tx *sql.Tx) error {
	return checkSchema(ctx, tx, actorOperationSchema)
}

// verifyProjectSecretSchema сверяет таблицы секретов проектов.
func verifyProjectSecretSchema(ctx context.Context, tx *sql.Tx) error {
	return checkSchema(ctx, tx, projectSecretSchema)
}

// verifyOriginSchema сверяет repository проектов.
func verifyOriginSchema(ctx context.Context, tx *sql.Tx) error {
	return checkSchema(ctx, tx, projectRepositorySchema)
}

// checkObject сверяет определение объекта sqlite_master заданного типа
// с ожидаемым; пробелы вне строковых литералов несущественны.
func checkObject(ctx context.Context, tx *sql.Tx, kind, name, expected string) error {
	var actual string
	err := tx.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = ? AND name = ?`, kind, name).Scan(&actual)
	if err == sql.ErrNoRows {
		return fmt.Errorf("%w: missing %s %s", errIncompatibleSchema, kind, name)
	}
	if err != nil {
		return fmt.Errorf("inspect %s %s: %w", kind, name, err)
	}
	if normalizeSchemaSQL(actual) != normalizeSchemaSQL(expected) {
		return fmt.Errorf("%w: %s %s differs from current schema", errIncompatibleSchema, kind, name)
	}
	return nil
}

func migrateRollout116(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE project_images ADD COLUMN rollout_state TEXT NOT NULL DEFAULT '' CHECK (rollout_state IN ('','running','disabled','completed','partial','failed','interrupted'));
ALTER TABLE project_images ADD COLUMN rollout_requested INTEGER NOT NULL DEFAULT 0 CHECK (rollout_requested >= 0);
ALTER TABLE project_images ADD COLUMN rollout_skipped INTEGER NOT NULL DEFAULT 0 CHECK (rollout_skipped >= 0);
ALTER TABLE project_images ADD COLUMN rollout_unconfirmed INTEGER NOT NULL DEFAULT 0 CHECK (rollout_unconfirmed >= 0);
PRAGMA user_version=117`); err != nil {
		return fmt.Errorf("migrate image rollout from schema 116: %w", err)
	}
	return nil
}
