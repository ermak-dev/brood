//go:build linux

package guest

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// BUG: смена модели после ответа оставляет агента ждать подтверждения.
// HYPOTHESIS: при тёплом кэше нужен явный ответ PreModelSwitch.
// SOLUTION: отдельный ответ только для PreModelSwitch управляемой сессии.
// RESULT: команда возвращает allow и не применяется к остальным событиям.
// STATUS: FIXED
func TestUnattendedModelSwitch(t *testing.T) {
	var settings struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(sessionHookSettings()), &settings); err != nil {
		t.Fatal(err)
	}
	rules := settings.Hooks["PreModelSwitch"]
	if len(rules) != 1 || rules[0].Matcher != "" || len(rules[0].Hooks) != 1 {
		t.Fatalf("expected one PreModelSwitch hook for all models, got %v", rules)
	}
	hook := rules[0].Hooks[0]
	if hook.Type != "command" {
		t.Fatal(hook.Type)
	}
	for event, groups := range settings.Hooks {
		if event == "PreModelSwitch" {
			continue
		}
		for _, group := range groups {
			for _, other := range group.Hooks {
				if other.Command == hook.Command {
					t.Fatalf("model approval also applies to %s", event)
				}
			}
		}
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", hook.Command)
	cmd.Stdin = strings.NewReader(`{"hook_event_name":"PreModelSwitch","to_model":"glm-5.3"}`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		HookSpecificOutput struct{ HookEventName, PermissionDecision string }
	}
	if json.Unmarshal(out, &response) != nil || response.HookSpecificOutput.HookEventName != "PreModelSwitch" || response.HookSpecificOutput.PermissionDecision != "allow" {
		t.Fatalf("unexpected model switch response: %s", out)
	}
}
