package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// NULL сохраняет решение оператора удалить роль: следующая выкладка её не воскрешает.
const roleFixtureSchema = `CREATE TABLE role_fixtures (
    fixture_key TEXT PRIMARY KEY NOT NULL,
    role_id TEXT UNIQUE REFERENCES agent_roles(id) ON DELETE SET NULL,
    baseline TEXT NOT NULL
)`

// До версии 114 только у мастера была метка происхождения. Обычную роль
// нельзя распознать лишь по имени: администратор мог создать свою тёзку.
func migrateRoleFixtures113(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, roleFixtureSchema); err != nil {
		return err
	}
	old, err := readRoleFixtures("migration113")
	if err != nil {
		return err
	}
	// База могла пережить несколько релизов без обновления текста. Суммы
	// относятся только к опубликованным промптам до появления role_fixtures.
	published := map[string][]string{
		"agent":  {"ec0403cad84d8effab0da4fd7d1cb66c128b1f45a0932f10c3e18cdb29376c2f", "e16c3f38adac8333cd519a28286d020471328444aed80624a3fa98421374e841"},
		"master": {"714854d4991a4c1ba9b65d531eb34261aea4acab726d85a6da6e5526620dafd4", "bd109b4946d41771a4dfdc02a361537ee7e02f499aa1f047a444bcf1a1c2505d", "7022caaed76a24144a843bea9e65d61d98c7bbe2666d665430ddaaadc03bde87", "0b68e2d5bbb71bbf36767f350c50b5062d7fb812c1a56e62c9bf9eb0f4bbaedf"},
	}
	for key, r := range old {
		var id sql.NullString
		var prompt string
		if r.BuiltinMaster {
			err = tx.QueryRowContext(ctx, `SELECT id,prompt FROM agent_roles WHERE is_builtin_master=1`).Scan(&id, &prompt)
		} else {
			err = tx.QueryRowContext(ctx, `SELECT id,prompt FROM agent_roles WHERE is_builtin_master=0 AND name=?`, r.Name).Scan(&id, &prompt)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if slices.Contains(published[key], fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))) {
			r.Prompt = prompt
		} else if !r.BuiltinMaster && prompt != r.Prompt {
			id = sql.NullString{}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO role_fixtures VALUES(?,?,?)`, key, id, encodeJSON(r)); err != nil {
			return err
		}
	}
	return nil
}

func syncRoleFixtures(ctx context.Context, tx *sql.Tx) error {
	fixtures, err := readRoleFixtures("roles")
	if err != nil {
		return err
	}
	return applyRoleFixtures(ctx, tx, fixtures)
}

func applyRoleFixtures(ctx context.Context, tx *sql.Tx, fixtures map[string]starterRole) error {
	// Сначала освобождаем прежнюю роль по умолчанию, затем назначаем новую.
	keys := slices.Sorted(maps.Keys(fixtures))
	slices.SortStableFunc(keys, func(a, b string) int {
		if fixtures[a].Default == fixtures[b].Default {
			return 0
		}
		if fixtures[a].Default {
			return 1
		}
		return -1
	})
	for _, key := range keys {
		if err := applyRoleFixture(ctx, tx, key, fixtures[key]); err != nil {
			return fmt.Errorf("role %q: %w", fixtures[key].Name, err)
		}
	}
	return nil
}

// ResolveAgentRole сравнивает имена без учёта регистра, в том числе кириллицу.
func roleNameTaken(ctx context.Context, tx *sql.Tx, name string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM agent_roles`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var existing string
		if err := rows.Scan(&existing); err != nil {
			return false, err
		}
		if strings.EqualFold(name, existing) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func applyRoleFixture(ctx context.Context, tx *sql.Tx, key string, next starterRole) error {
	var id sql.NullString
	var baseline string
	err := tx.QueryRowContext(ctx, `SELECT role_id,baseline FROM role_fixtures WHERE fixture_key=?`, key).Scan(&id, &baseline)
	fresh := errors.Is(err, sql.ErrNoRows)
	if err != nil && !fresh {
		return err
	}
	snapshot := encodeJSON(next)
	if !fresh && (!id.Valid || snapshot == baseline) {
		return nil
	}
	role := next
	if fresh {
		taken, err := roleNameTaken(ctx, tx, next.Name)
		if err != nil {
			return err
		}
		if taken {
			// Одноимённая роль администратора не становится встроенной даже после её удаления.
			_, err = tx.ExecContext(ctx, `INSERT INTO role_fixtures VALUES(?,NULL,?)`, key, snapshot)
			return err
		}
		id = sql.NullString{String: NewID(), Valid: true}
	} else {
		var old starterRole
		if err := json.Unmarshal([]byte(baseline), &old); err != nil {
			return fmt.Errorf("cannot read previous role definition: %w", err)
		}
		live, err := scanAgentRole(tx.QueryRowContext(ctx, `SELECT `+agentRoleCols+` FROM agent_roles WHERE id=?`, id), false)
		if err != nil {
			return err
		}
		if live.Name != old.Name {
			role.Name = live.Name
		}
		if live.Prompt != old.Prompt {
			role.Prompt = live.Prompt
		}
		if live.Model != old.Model {
			role.Model = live.Model
		}
		if !slices.Equal(live.Permissions, old.Permissions) {
			role.Permissions = live.Permissions
		}
		if live.Default != old.Default {
			role.Default = live.Default
		}
	}
	if role.Default {
		var other bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_roles WHERE is_default=1 AND id<>?)`, id).Scan(&other); err != nil {
			return err
		}
		role.Default = !other
	}
	if err := (AgentRole{Name: role.Name, Model: role.Model, Permissions: role.Permissions, Default: role.Default}).validate(); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agent_roles(id,name,prompt,model,permissions,is_default,is_builtin_master) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,prompt=excluded.prompt,model=excluded.model,permissions=excluded.permissions,is_default=excluded.is_default,is_builtin_master=excluded.is_builtin_master`, id, role.Name, role.Prompt, role.Model, encodeJSON(role.Permissions), role.Default, role.BuiltinMaster)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO role_fixtures VALUES(?,?,?) ON CONFLICT(fixture_key) DO UPDATE SET baseline=excluded.baseline`, key, id, snapshot)
	return err
}
