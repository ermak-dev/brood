// Агент в HTTP API: тело создания и объект, который возвращают
// /api/agents и /api/swarms/{id}/agents.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/store"
)

// agentInput is the body that creates an agent. The pool sets everything
// else; the client does not override it. An empty RoleID takes the default
// role, an empty Origin the repository of the project.
type agentInput struct {
	Name      string `json:"name"`
	Pool      string `json:"pool"`
	RoleID    string `json:"roleId"`
	Model     string `json:"model"`
	Origin    string `json:"origin"`
	NoSecrets bool   `json:"noSecrets"`
}

// readAgentInput разбирает тело создания агента; брак — 400, ответ записан.
func readAgentInput(w http.ResponseWriter, r *http.Request) (agentInput, bool) {
	var input agentInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxResourceBody))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)
	if err == nil && decoder.Decode(&struct{}{}) != io.EOF {
		err = errors.New("trailing data")
	}
	var typed *json.UnmarshalTypeError
	switch {
	case err == nil:
		return input, true
	case errors.As(err, &typed) && typed.Field == "noSecrets":
		writeDetail(w, http.StatusBadRequest, "noSecrets must be a boolean; no agent was created")
	case errors.As(err, &typed) && typed.Field != "":
		writeDetail(w, http.StatusBadRequest, typed.Field+" must be a string; no agent was created")
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		field := strings.TrimPrefix(err.Error(), "json: unknown field ")
		writeDetail(w, http.StatusBadRequest, "unknown agent field "+field+"; no agent was created. An agent takes name, pool, roleId, model, origin and noSecrets")
	default:
		writeDetail(w, http.StatusBadRequest, "malformed request body; no agent was created")
	}
	return agentInput{}, false
}

// agentJSON is an agent as the HTTP API shows it. Phase is the state of the
// container as a person sees it; Desired is the state the server drives it
// to. Work is set for a running agent only.
type agentJSON struct {
	BlockedActions map[string]string `json:"blockedActions"`

	Name          string     `json:"name"`
	UID           string     `json:"uid"`
	Swarm         string     `json:"swarm"`
	SwarmName     string     `json:"swarmName"`
	ProjectID     string     `json:"projectId"`
	ProjectName   string     `json:"projectName"`
	Role          string     `json:"role"`
	Operation     string     `json:"operation"`
	Stage         string     `json:"stage"`
	Phase         string     `json:"phase"`
	Desired       string     `json:"desired"`
	Generation    int64      `json:"generation"`
	Error         string     `json:"error"`
	ErrorCode     string     `json:"errorCode"`
	Pool          string     `json:"pool"`
	Node          string     `json:"node"`
	CTID          int        `json:"ctid"`
	Profile       string     `json:"profile"`
	Origin        string     `json:"origin"`
	NoSecrets     bool       `json:"noSecrets"`
	CPUMillicores int64      `json:"cpuMillicores"`
	MemoryBytes   int64      `json:"memoryBytes"`
	DiskBytes     int64      `json:"diskBytes"`
	CreatedAt     string     `json:"createdAt"`
	Work          *agentWork `json:"work,omitempty"`
}

// agentPhase — фаза агента, какой её видит человек. Stop, ещё не
// запрошенный у PVE (#275), — та же остановка, что stopping или deleting:
// CT работает лишь до запроса. Незапрошенный Delete (#277) — то же
// удаление, что запрошенный. Хранимая phase остаётся наблюдением CT.
func agentPhase(a store.Agent) string {
	switch unsubmittedStage(a) {
	case submitStop:
		return stopPhase(a)
	case submitDelete:
		return deletePhase(a)
	}
	return a.Phase
}

// toAgentJSON строит объект агента; project — имя проекта роя.
func toAgentJSON(sw app.Swarm, project, role string, a store.Agent, p store.Pool) agentJSON {
	return agentJSON{
		BlockedActions: blockedActions(a, p),
		Name:           a.Name, UID: a.UID, Swarm: sw.ID, SwarmName: sw.Name, ProjectID: sw.ProjectID, ProjectName: project,
		Operation: a.Operation, Stage: a.Stage, Role: role, Phase: agentPhase(a), Desired: a.Desired, Generation: a.Incarnation,
		Error: a.Error, ErrorCode: a.ErrorCode,
		Pool: p.Name, Node: p.Source.Node, CTID: a.CTID, Profile: a.Template.Profile, Origin: a.Origin, NoSecrets: a.NoSecrets,
		CPUMillicores: a.Resources.CPUMillicores, MemoryBytes: a.Resources.MemoryBytes, DiskBytes: a.Resources.DiskBytes,
		CreatedAt: a.CreatedAt,
	}
}

// projectName — имя проекта роя; пусто, если проект не прочитан.
func (s *Server) projectName(ctx context.Context, sw app.Swarm) string {
	project, err := s.store.GetProject(ctx, sw.ProjectID)
	if err != nil {
		return ""
	}
	return project.Name
}

// writeAgent отвечает одним агентом роя.
func (s *Server) writeAgent(w http.ResponseWriter, r *http.Request, status int, sw app.Swarm, a store.Agent, p store.Pool) {
	writeJSON(w, status, toAgentJSON(sw, s.projectName(r.Context(), sw), s.agentRoleName(r.Context(), a.Role), a, p))
}

// agentsJSON обходит только разрешённые рои. На весь список один лимит опроса.
func (s *Server) agentsJSON(ctx context.Context, swarms []app.Swarm, projects map[string]string) ([]agentJSON, error) {
	rows, err := s.store.AgentListRows(ctx, swarmIDs(swarms))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]app.Swarm, len(swarms))
	for _, sw := range swarms {
		byID[sw.ID] = sw
	}
	works := s.provider.agentWorks(ctx, rows, false)
	out := make([]agentJSON, 0, len(rows))
	for _, a := range rows {
		sw := byID[a.SwarmID]
		pool := store.Pool{Name: a.PoolName, State: a.PoolState, Source: store.SourceSnapshot{Node: a.PoolNode}}
		row := toAgentJSON(sw, projects[sw.ProjectID], a.RoleName, a.Agent, pool)
		if work, ok := works[a.UID]; ok {
			row.Work = &work
		}
		out = append(out, row)
	}
	return out, nil
}
