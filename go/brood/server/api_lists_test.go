package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/store"
)

// SQLite вызывает авторизатор при подготовке каждого SELECT, включая
// подзапросы. Хук драйвера глобальный, счётчик привязан к временной базе
// теста. Бенчмарк работает без авторизатора.
var listCounters sync.Map

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		file, _, _ := strings.Cut(dsn, "?")
		value, ok := listCounters.Load(file)
		if !ok {
			return nil
		}
		count := value.(*atomic.Int64)
		return conn.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(func(action sqlite.AuthorizerActionCode, _, _, _, _ string) sqlite.AuthorizerReturnCode {
			if action == sqlite.AuthSelect {
				count.Add(1)
			}
			return sqlite.AuthorizerOK
		})
	})
}

const agentsPerSwarm = 5

func listFixture(t testing.TB, n int, count *atomic.Int64, viewer string) func(string) *httptest.ResponseRecorder {
	t.Helper()
	get := agentFixture(t, n, count, viewer)
	return func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := get(path)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
}

func agentFixture(t testing.TB, n int, count *atomic.Int64, viewer string) func(string) *httptest.ResponseRecorder {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "lists.db")
	if count != nil {
		key := "file:" + url.PathEscape(path)
		listCounters.Store(key, count)
		t.Cleanup(func() { listCounters.Delete(key) })
	}
	st, err := store.Open(ctx, path)
	must(err)
	t.Cleanup(func() { st.Close() })
	must(st.CreateUser(ctx, store.User{ID: "admin", Username: "admin", IsAdmin: true}))
	must(st.CreateProject(ctx, store.Project{ID: "project", Name: "project"}))
	pool, err := st.CreatePool(ctx, store.Pool{
		UID: "pool", Name: "pool", Connection: "test", State: "enabled", MaxActors: int64(n),
		Source:    store.SourceSnapshot{ClusterIdentity: "test", Endpoint: "https://test.invalid", Node: "node", ResourcePool: "rp", Storage: "disk", Network: "net"},
		Template:  store.TemplateSnapshot{Profile: "test", URI: "local:base", Digest: "sha256:" + strings.Repeat("a", 64)},
		Resources: store.Resources{CPUMillicores: int64(n), MemoryBytes: int64(n), DiskBytes: int64(n)},
	})
	must(err)
	for i := range n {
		swarm := fmt.Sprintf("swarm%d", i/agentsPerSwarm)
		if i%agentsPerSwarm == 0 {
			owner := fmt.Sprintf("owner%d", i/agentsPerSwarm)
			must(st.CreateUser(ctx, store.User{ID: owner, Username: owner}))
			must(st.AddMember(ctx, "project", owner))
			must(st.CreateSwarm(ctx, store.Swarm{ID: swarm, Name: swarm, ProjectID: "project", OwnerID: owner}))
		}
		id := fmt.Sprintf("agent%d", i)
		a, err := st.ReserveAgent(ctx, store.Agent{
			UID: id, Name: id, CTID: 100 + i, SwarmID: swarm, PoolUID: pool.UID, OwnerNonce: id, OperationID: id,
			Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1},
		})
		must(err)
		_, err = st.ConfirmAgentStage(ctx, id, a.Revision, a.OperationID, "create", "stopped")
		must(err)
	}
	token, _, err := auth.NewSessions(st, time.Hour).Start(ctx, viewer, time.Now())
	must(err)
	s := &Server{store: st, mux: http.NewServeMux()}
	s.provider = &provider{server: s}
	s.app = app.NewService(st)
	s.mountAgentAPI()
	s.mountLists()
	handler := auth.NewService(st, auth.Config{}, time.Now).Middleware(s.mux)
	return func(path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
}

func TestListQueryCount(t *testing.T) {
	baseline := map[string]int64{}
	for _, n := range []int{10, 100, 500} {
		var count atomic.Int64
		get := listFixture(t, n, &count, "admin")
		for _, path := range []string{"/api/agents", "/api/swarms"} {
			count.Store(0)
			w := get(path)
			got := count.Load()
			var rows []json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}
			want := n
			if path == "/api/swarms" {
				want /= agentsPerSwarm
			}
			if len(rows) != want || got == 0 {
				t.Fatalf("GET %s: %d rows, want %d; %d SELECTs", path, len(rows), want, got)
			}
			t.Logf("GET %s with %d agents: %d SELECTs", path, n, got)
			if first, ok := baseline[path]; !ok {
				baseline[path] = got
			} else if got != first {
				t.Errorf("GET %s with %d agents: %d SELECTs, want %d as with 10 agents", path, n, got, first)
			}
		}
	}
}

func BenchmarkListAPI(b *testing.B) {
	for _, n := range []int{10, 100, 500} {
		for _, path := range []string{"/api/agents", "/api/swarms"} {
			b.Run(fmt.Sprintf("%s/%d", path, n), func(b *testing.B) {
				get := listFixture(b, n, nil, "admin")
				for b.Loop() {
					get(path)
				}
			})
		}
	}
}

func TestFlatListsRespectSwarmOwnership(t *testing.T) {
	get := listFixture(t, 10, nil, "owner1")
	var swarms []swarmListJSON
	if err := json.Unmarshal(get("/api/swarms").Body.Bytes(), &swarms); err != nil {
		t.Fatal(err)
	}
	if len(swarms) != 1 || swarms[0].ID != "swarm1" || swarms[0].OwnerUsername != "owner1" || swarms[0].AgentCount != 5 || !strings.HasPrefix(swarms[0].SSHPublicKey, "ssh-ed25519 ") {
		t.Fatalf("unexpected public swarm list: %+v", swarms)
	}
	var agents []agentJSON
	if err := json.Unmarshal(get("/api/agents").Body.Bytes(), &agents); err != nil {
		t.Fatal(err)
	}
	if len(agents) != 5 {
		t.Fatalf("owner saw %d agents", len(agents))
	}
	for i, a := range agents {
		if a.Swarm != "swarm1" || a.Name != fmt.Sprintf("agent%d", i+5) || a.ProjectName != "project" || a.Pool != "pool" || a.Node != "node" || a.Role != "Агент" || a.Phase != "stopped" || a.BlockedActions["terminal"] != "terminal_not_running" || a.Work != nil {
			t.Fatalf("unexpected agent: %+v", a)
		}
	}
}

// FEATURE: журнал доступен только владельцу и администратору.
// SPEC: порядок от текущего этапа, без внутренних ключей и ответов провайдера.
func TestAgentOperations(t *testing.T) {
	const path = "/api/swarms/swarm0/agents/agent0/operations"
	for _, viewer := range []string{"admin", "owner0", "owner1"} {
		get := agentFixture(t, 10, nil, viewer)
		w := get(path)
		if viewer == "owner1" {
			if w.Code != 404 {
				t.Fatal(w.Code, w.Body)
			}
			continue
		}
		var events []map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &events) != nil || len(events) != 2 {
			t.Fatal(w.Code, w.Body)
		}
		if events[0]["stage"] != "done" || events[0]["phase"] != "stopped" || events[1]["stage"] != "create" {
			t.Fatal(events)
		}
		if strings.Contains(w.Body.String(), "agent0") || strings.Contains(w.Body.String(), "upid") {
			t.Fatal(w.Body)
		}
		if !strings.Contains(get("/api/agents").Body.String(), `"stage":"done"`) {
			t.Fatal("missing current stage")
		}
	}
}
