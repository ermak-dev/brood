package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"brood.dev/go/brood/actormodel"
	"brood.dev/go/brood/app"
	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/store"
)

// FEATURE: Начальная модель отдельного агента.
// SPEC: Человек и мастер выбирают модель из каталога, не меняя роль. Без выбора каталог не нужен.
// IMPLEMENTATION: Проверяем заголовок гостя, выдачу списка и повтор команды после перезапуска.
// RESULT: IMPLEMENTED
// STATUS: DONE
func TestAgentModel(t *testing.T) {
	ctx := t.Context()
	s, pve, pool, _, restart, _ := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	sw, err := s.store.GetSwarm(ctx, "swarm")
	must(err)
	role, err := s.store.ResolveAgentRole(ctx, "Мастер")
	must(err)
	offline := false
	s.roleModelCatalog = func(context.Context) ([]string, error) {
		if offline {
			return nil, errors.New("offline")
		}
		return []string{"first", "second"}, nil
	}
	create := func(name, model string, want int) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(fmt.Sprintf(`{"name":%q,"pool":"pool","roleId":%q,"model":%q}`, name, role.ID, model)))
		w := httptest.NewRecorder()
		input, ok := readAgentInput(w, r)
		if !ok {
			t.Fatal(w.Body)
		}
		s.handleCreateAgent(w, r, "owner", app.SwarmOf(sw), input, pool)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	start := func(name, want string) store.Agent {
		t.Helper()
		a, err := s.store.LookupAgent(ctx, "swarm", name)
		must(err)
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
		must(err)
		a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "start", "start")
		must(err)
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running")
		must(err)
		restart()
		r := httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s%s/%d", guestRolePromptPrefix, a.UID, a.Incarnation), nil)
		r.Header.Set("Authorization", "Bearer "+guestToken(s.provider.registry.relaySecret, a.UID, a.Incarnation))
		w := httptest.NewRecorder()
		s.serveGuestRolePrompt(w, r)
		if w.Code != 200 || w.Header().Get(actormodel.RoleModelHeader) != want || w.Body.String() != role.Prompt {
			t.Fatalf("%s: %d %q", name, w.Code, w.Header().Get(actormodel.RoleModelHeader))
		}
		return a
	}
	create("bad", "not listed", 400)
	create("bad", "absent", 400)
	offline = true
	create("bad", "first", 503)
	if pve.clones != 0 {
		t.Fatal("invalid model reached Proxmox")
	}
	create("usual", "", 201)
	start("usual", role.Model)
	offline = false
	create("lead", "first", 201)
	parent := start("lead", "first")
	add := func(model string) error {
		inv, err := command.ParseCLI([]string{"add", "child", "--role", role.Name, "--model", model})
		must(err)
		_, err = s.provider.executeLifecycleCommand(ctx, parent, inv)
		return err
	}
	if add("absent") == nil {
		t.Fatal("master bypassed model catalog")
	}
	must(add("second"))
	offline = true
	must(add("second"))
	if add("first") == nil {
		t.Fatal("retry changed model")
	}
	child := start("child", "second")
	rows, err := s.store.AgentListRows(ctx, []string{sw.ID})
	must(err)
	works := (&provider{hub: noModelHub{}}).agentWorks(ctx, rows, true)
	if works[child.UID].Model != "second" || works[parent.UID].Model != "first" {
		t.Fatal(works)
	}
	current, err := s.store.GetAgentRole(ctx, role.ID)
	must(err)
	if current.Model != role.Model {
		t.Fatal("agent creation changed role")
	}
}

func TestSwarmModelCatalogAccess(t *testing.T) {
	ctx := t.Context()
	s, _, _, _, _, _ := cloneSetup(t)
	if err := s.store.CreateUser(ctx, store.User{ID: "member", Username: "member"}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.AddMember(ctx, "project", "member"); err != nil {
		t.Fatal(err)
	}
	s.mux = http.NewServeMux()
	s.mountAgentAPI()
	s.mountAgentRoles()
	calls := 0
	s.roleModelCatalog = func(context.Context) ([]string, error) { calls++; return []string{"chosen"}, nil }
	handler := auth.NewService(s.store, auth.Config{}, time.Now).Middleware(s.mux)
	for _, tc := range []struct {
		user, path string
		want       int
	}{
		{"member", "/api/swarms/swarm/models", 404},
		{"owner", "/api/roles/models", 403},
		{"owner", "/api/swarms/swarm/models", 200},
	} {
		token, _, err := auth.NewSessions(s.store, time.Hour).Start(ctx, tc.user, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequestWithContext(ctx, "GET", tc.path, nil)
		r.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want || tc.want == 200 && strings.TrimSpace(w.Body.String()) != `["chosen"]` {
			t.Fatal(tc, w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatal("unauthorized catalog fetch", calls)
	}
}
