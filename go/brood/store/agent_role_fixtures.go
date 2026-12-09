package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed roles/*.md
var starterRoleFiles embed.FS

type starterRole struct {
	Name          string   `yaml:"name"`
	Model         string   `yaml:"model"`
	Default       bool     `yaml:"default"`
	BuiltinMaster bool     `yaml:"builtin_master"`
	Permissions   []string `yaml:"permissions"`
	Prompt        string   `yaml:"-"`
}

func parseStarterRole(text string) (starterRole, error) {
	var role starterRole
	text, opened := strings.CutPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "---\n")
	header, body, closed := strings.Cut(text, "\n---\n")
	if !opened || !closed {
		return role, fmt.Errorf("enclose the YAML header between two --- lines")
	}
	decoder := yaml.NewDecoder(strings.NewReader(header))
	decoder.KnownFields(true)
	if err := decoder.Decode(&role); err != nil {
		return role, err
	}
	role.Prompt = strings.TrimSpace(body)
	if role.Prompt == "" {
		return role, fmt.Errorf("add a prompt below the YAML header")
	}
	return role, (AgentRole{Name: role.Name, Model: role.Model, Default: role.Default, Permissions: role.Permissions}).validate()
}

// seedAgentRoles выполняется в транзакции создания схемы.
func seedAgentRoles(ctx context.Context, tx *sql.Tx) error {
	paths, err := fs.Glob(starterRoleFiles, "roles/*.md")
	if err != nil {
		return err
	}
	var defaults, masters int
	for _, path := range paths {
		text, err := starterRoleFiles.ReadFile(path)
		if err != nil {
			return err
		}
		role, err := parseStarterRole(string(text))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if role.Default {
			defaults++
		}
		if role.BuiltinMaster {
			masters++
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_roles (id,name,prompt,model,permissions,is_default,is_builtin_master) VALUES (?,?,?,?,?,?,?)`, NewID(), role.Name, role.Prompt, role.Model, encodeJSON(role.Permissions), role.Default, role.BuiltinMaster); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if defaults != 1 || masters != 1 {
		return fmt.Errorf("designate one default role and one built-in master in roles/*.md")
	}
	return nil
}
