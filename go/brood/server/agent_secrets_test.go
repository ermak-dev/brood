package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/projectsecret"
	"brood.dev/go/brood/store"
)

// FEATURE: Независимый от роли режим доставки секретов проекта.
// SPEC: Переменные и файлы получает только обычный агент. Дочерний агент не может повысить доступ.
// IMPLEMENTATION: Доставка по токену агента, управление соседями и наследование проверены на одной паре агентов.
// RESULT: IMPLEMENTED
// STATUS: DONE
func TestAgentSecretDelivery(t *testing.T) {
	ctx := t.Context()
	s, pve, pool, _, restart, _ := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.store.PutProjectSecretVars(ctx, "project", map[string]string{"KEY": "value"}))
	must(s.store.PutProjectSecretFiles(ctx, "project", []projectsecret.File{{Name: "private", Data: []byte("file")}}))
	role, err := s.store.ResolveAgentRole(ctx, "Мастер")
	must(err)
	sw, err := s.store.GetSwarm(ctx, "swarm")
	must(err)
	create := func(name, extra string) store.Agent {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(fmt.Sprintf(`{"name":%q,"pool":"pool","roleId":%q%s}`, name, role.ID, extra)))
		w := httptest.NewRecorder()
		input, ok := readAgentInput(w, r)
		if !ok {
			t.Fatal(w.Body)
		}
		s.handleCreateAgent(w, r, "owner", app.SwarmOf(sw), input, pool)
		if w.Code != 201 {
			t.Fatal(w.Code, w.Body)
		}
		var view struct {
			NoSecrets bool `json:"noSecrets"`
		}
		must(json.Unmarshal(w.Body.Bytes(), &view))
		if view.NoSecrets != (extra != "") {
			t.Fatal("wrong agent view", w.Body)
		}
		a, err := s.store.LookupAgent(ctx, "swarm", name)
		must(err)
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
		must(err)
		a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "start", "start")
		must(err)
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running")
		must(err)
		return a
	}
	normal := create("normal", "")
	limited := create("limited", `,"noSecrets":true`)
	restart()
	fetch := func(a store.Agent) projectsecret.Bundle {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s%s/%d", projectSecretRuntimePrefix, a.UID, a.Incarnation), nil)
		r.Header.Set("Authorization", "Bearer "+guestToken(s.provider.registry.relaySecret, a.UID, a.Incarnation))
		w := httptest.NewRecorder()
		s.serveGuestProjectSecrets(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		var bundle projectsecret.Bundle
		must(json.Unmarshal(w.Body.Bytes(), &bundle))
		must(projectsecret.ValidateBundle(bundle))
		return bundle
	}
	if b := fetch(normal); b.Vars["KEY"] != "value" || len(b.Files) != 1 || string(b.Files[0].Data) != "file" {
		t.Fatal("missing secrets")
	}
	if b := fetch(limited); len(b.Vars) != 0 || len(b.Files) != 0 || b.Revision != 0 {
		t.Fatal("secrets delivered to limited agent")
	}
	if _, err := s.provider.authorizeCommandTarget(ctx, limited, normal.Name, "tail", false); err == nil {
		t.Fatal("limited master can read a privileged terminal")
	}
	if _, err := s.provider.authorizeCommandTarget(ctx, limited, normal.Name, "slash", true); err == nil {
		t.Fatal("limited master can control a privileged terminal")
	}
	for _, tc := range []struct {
		parent     store.Agent
		name, flag string
	}{{normal, "reviewer", "--no-secrets"}, {limited, "child", "--no-secrets=false"}} {
		inv, err := command.ParseCLI([]string{"add", tc.name, tc.flag})
		must(err)
		_, err = s.provider.executeLifecycleCommand(ctx, tc.parent, inv)
		must(err)
		a, err := s.store.LookupAgent(ctx, "swarm", tc.name)
		must(err)
		if !a.NoSecrets {
			t.Fatal("unexpected secret access", tc.name)
		}
	}
	inv, err := command.ParseCLI([]string{"add", "reviewer"})
	must(err)
	if _, err = s.provider.executeLifecycleCommand(ctx, normal, inv); err == nil {
		t.Fatal("retry with different secret access was accepted")
	}
}
