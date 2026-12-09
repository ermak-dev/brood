package store

import (
	"slices"
	"strings"
	"testing"
)

func TestParseStarterRole(t *testing.T) {
	const header = "---\nname: Example\nmodel: glm-5.4\npermissions: [agents, 'tail:swarm']\ndefault: false\nbuiltin_master: true\n---\n"
	const prompt = "# Task\n\nInspect the result.\n\n---\n\nReport it."
	role, err := parseStarterRole(header + prompt + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if role.Name != "Example" || role.Model != "glm-5.4" || role.Default || !role.BuiltinMaster || !slices.Equal(role.Permissions, []string{"agents", "tail:swarm"}) || role.Prompt != prompt {
		t.Fatalf("unexpected role: %+v", role)
	}
	for name, text := range map[string]string{
		"missing header":     prompt,
		"missing separator":  strings.TrimSuffix(header, "---\n") + prompt,
		"unknown field":      strings.Replace(header, "permissions:", "permisions:", 1) + prompt,
		"unknown permission": strings.Replace(header, "tail:swarm", "tail:all", 1) + prompt,
		"managing default":   strings.Replace(header, "default: false", "default: true", 1) + prompt,
		"empty prompt":       header + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseStarterRole(text); err == nil {
				t.Fatal("accepted invalid role")
			}
		})
	}
}
