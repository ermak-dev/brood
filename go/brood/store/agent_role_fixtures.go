package store

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed roles/*.md migration113/*.md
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

func readRoleFixtures(dir string) (map[string]starterRole, error) {
	paths, err := fs.Glob(starterRoleFiles, dir+"/*.md")
	if err != nil {
		return nil, err
	}
	out := map[string]starterRole{}
	var defaults, masters int
	for _, path := range paths {
		b, err := starterRoleFiles.ReadFile(path)
		if err != nil {
			return nil, err
		}
		r, err := parseStarterRole(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if r.Default {
			defaults++
		}
		if r.BuiltinMaster {
			masters++
		}
		out[strings.TrimSuffix(strings.TrimPrefix(path, dir+"/"), ".md")] = r
	}
	if defaults != 1 || masters != 1 {
		return nil, fmt.Errorf("designate one default role and one built-in master in %s/*.md", dir)
	}
	return out, nil
}
