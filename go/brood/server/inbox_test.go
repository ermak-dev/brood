package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

// FEATURE: личные входящие владельца роя без Telegram.
// SPEC: ответ только исходному поколению агента и по исходной версии.
// IMPLEMENTATION: Маршруты с сессией владельца, проверка версии и адреса перед доставкой.
// RESULT: IMPLEMENTED — проверены изоляция, передача роя и смена поколения.
// STATUS: DONE
func TestOwnerInbox(t *testing.T) {
	ctx := t.Context()
	s, pve, pool, _, restart, _ := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	role, err := s.store.BuiltInMasterRoleID(ctx)
	must(err)
	op := workloadOperation{server: s, context: ctx, userID: "owner", swarm: app.Swarm{ID: "swarm", ProjectID: "project"}, pool: pool, name: "alice", role: role, action: "create"}
	must(op.Apply())
	a, err := s.store.LookupAgent(ctx, "swarm", "alice")
	must(err)
	a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
	must(err)
	a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "start", "start")
	must(err)
	a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, "start", "start", "running")
	must(err)
	must(s.store.CreateUser(ctx, store.User{ID: "admin", Username: "admin", IsAdmin: true}))
	must(s.store.AddMember(ctx, "project", "admin"))
	s.mux = http.NewServeMux()
	s.auth = auth.NewService(s.store, auth.Config{}, time.Now)
	s.mount()
	handler := s.auth.Middleware(s.mux)
	call := func(user, path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/inbox"+path, strings.NewReader(body))
		if user != "" {
			token, csrf, err := auth.NewSessions(s.store, time.Hour).Start(ctx, user, time.Now())
			must(err)
			r.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
			r.Header.Set(auth.HeaderCSRF, csrf)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %.200s", user, path, w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	call("", "", "", 401)
	if got := call("owner", "", "", 200); got != "[]" {
		t.Fatal(got)
	}
	send := func(text, version string) relay.SwarmResponse {
		data := map[string]string{"to": "operator", "message": text}
		if version != "" {
			data["artifact_version_id"] = version
		}
		args, _ := json.Marshal(data)
		return s.provider.handleSwarmRequest(ctx, a.UID, a.Incarnation, relay.SwarmRequest{Tool: "send", Arguments: args})
	}
	must(s.store.CreateSwarm(ctx, store.Swarm{ID: "other", Name: "other", ProjectID: "project", OwnerID: "owner"}))
	foreign, err := s.store.PublishArtifact(ctx, "other", "draft", "text/plain", []byte("foreign"))
	must(err)
	if send("check", foreign.ID).OK || send(" ", "").OK || send("check", "missing").OK {
		t.Fatal("accepted invalid message")
	}
	if res := send("first", ""); !res.OK || !strings.Contains(res.Text, "inbox") {
		t.Fatal(res)
	}
	v, err := s.store.PublishArtifact(ctx, "swarm", "draft", "text/plain", []byte("old"))
	must(err)
	if res := send("approve?", v.ID); !res.OK {
		t.Fatal(res)
	}
	_, err = s.store.PublishArtifact(ctx, "swarm", "draft", "text/plain", []byte("new"))
	must(err)
	restart()
	var list []struct {
		ID                             int64
		Project, Swarm, Agent, Message string
		Read                           bool
		Version                        string `json:"artifact_version_id"`
	}
	must(json.Unmarshal([]byte(call("owner", "", "", 200)), &list))
	if len(list) != 2 || list[0].ID <= 0 || list[0].Read || list[0].Version != v.ID || list[0].Agent != "alice" || list[0].Project != "project" || list[0].Swarm != "swarm" || list[0].Message != "approve?" || list[1].Message != "first" {
		t.Fatal(list)
	}
	path := fmt.Sprintf("/%d", list[0].ID)
	if got := call("owner", fmt.Sprintf("?before=%d", list[0].ID), "", 200); strings.Contains(got, "approve?") || !strings.Contains(got, "first") {
		t.Fatal(got)
	}
	if got := call("admin", "", "", 200); got != "[]" {
		t.Fatal(got)
	}
	call("admin", path, "", 404)
	call("admin", path+"/read", "{}", 404)
	call("admin", path+"/reply", `{"message":"no"}`, 404)
	if got := call("owner", path, "", 200); !strings.Contains(got, `"read":false`) || !strings.Contains(got, artifactPath("swarm", v.ID)) {
		t.Fatal(got)
	}
	for range 2 {
		if got := call("owner", path+"/read", "{}", 200); !strings.Contains(got, `"read":true`) {
			t.Fatal(got)
		}
	}
	call("owner", path+"/reply", `{"message":"approved","agent":"someone"}`, 400)
	calls := 0
	s.provider.deliverMessage = func(_ context.Context, uid string, gen int64, m relay.MessageRequest) (relay.MessageResponse, error) {
		calls++
		if uid != a.UID || gen != a.Incarnation || m.From != "operator:owner" || !strings.Contains(m.Body, "approved") || !strings.Contains(m.Body, artifactPath("swarm", v.ID)) {
			t.Fatal(uid, gen, m)
		}
		switch calls {
		case 2:
			return relay.MessageResponse{Queued: true}, nil
		case 3:
			return relay.MessageResponse{}, context.DeadlineExceeded
		}
		return relay.MessageResponse{OK: true}, nil
	}
	call("owner", path+"/reply", `{"message":" "}`, 400)
	if got := call("owner", path+"/reply", `{"message":"approved"}`, 200); !strings.Contains(got, `"outcome":"delivered"`) {
		t.Fatal(got)
	}
	if got := call("owner", path+"/reply", `{"message":"approved"}`, 200); !strings.Contains(got, `"outcome":"queued"`) {
		t.Fatal(got)
	}
	call("owner", path+"/reply", `{"message":"approved"}`, 502)
	reset, err := s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "reset", "reset")
	must(err)
	reset, err = s.store.ConfirmAgentStage(ctx, a.UID, reset.Revision, "reset", "stop", "stopped")
	must(err)
	reset, err = s.store.ConfirmAgentReset(ctx, a.UID, reset.Revision, "reset", "fresh")
	must(err)
	_, err = s.store.ConfirmAgentStage(ctx, a.UID, reset.Revision, "reset", "create", "running")
	must(err)
	if send("stale", "").OK {
		t.Fatal("accepted old sender")
	}
	call("owner", path+"/reply", `{"message":"approved"}`, 409)
	if calls != 3 {
		t.Fatal(calls)
	}
	must(s.store.SetSwarmOwner(ctx, "swarm", "admin"))
	call("owner", path, "", 404)
	call("admin", path, "", 404)
}
