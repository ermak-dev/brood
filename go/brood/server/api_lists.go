// Плоские списки панели: рои и агенты, которые видит вызывающий.
// Администратор видит все живые рои, пользователь — свои.
package server

import (
	"context"
	"net/http"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/store"
)

// swarmListJSON — строка плоского списка роёв.
type swarmListJSON struct {
	swarmJSON
	ProjectName string `json:"project_name"`
	AgentCount  int64  `json:"agentCount"`
}

func (s *Server) mountLists() {
	s.mux.HandleFunc("GET /api/swarms", s.handleSwarmList)
	s.mux.HandleFunc("GET /api/agents", s.handleAgentList)
}

// visibleSwarms — живые рои, доступные пользователю, и имена их проектов.
func (s *Server) visibleSwarms(ctx context.Context, user store.User) ([]app.Swarm, map[string]string, error) {
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return nil, nil, err
	}
	names := make(map[string]string, len(projects))
	for _, project := range projects {
		names[project.ID] = project.Name
	}
	rows, err := s.store.ListSwarms(ctx)
	if err != nil {
		return nil, nil, err
	}
	var out []app.Swarm
	for _, row := range rows {
		if row.State != string(app.StateDeleted) && (user.IsAdmin || row.OwnerID == user.ID) {
			out = append(out, app.SwarmOf(row))
		}
	}
	return out, names, nil
}

func swarmIDs(swarms []app.Swarm) []string {
	ids := make([]string, len(swarms))
	for i, sw := range swarms {
		ids[i] = sw.ID
	}
	return ids
}

func summarizedSwarm(sw app.Swarm, summary store.SwarmSummary) swarmJSON {
	row := toSwarmJSON(sw, summary.OwnerUsername)
	row.SSHPublicKey = summary.PublicKey
	return row
}

// handleSwarmList — GET /api/swarms.
func (s *Server) handleSwarmList(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(w, r)
	if !ok {
		return
	}
	swarms, projects, err := s.visibleSwarms(r.Context(), user)
	if err != nil {
		apiError(w, r, err)
		return
	}
	summaries, err := s.store.SwarmSummaries(r.Context(), swarmIDs(swarms))
	if err != nil {
		apiError(w, r, err)
		return
	}
	out := make([]swarmListJSON, 0, len(swarms))
	for _, sw := range swarms {
		summary, ok := summaries[sw.ID]
		if !ok {
			continue
		}
		out = append(out, swarmListJSON{swarmJSON: summarizedSwarm(sw, summary), ProjectName: projects[sw.ProjectID], AgentCount: summary.AgentCount})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAgentList — GET /api/agents: агенты всех доступных роёв.
func (s *Server) handleAgentList(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(w, r)
	if !ok {
		return
	}
	swarms, projects, err := s.visibleSwarms(r.Context(), user)
	if err != nil {
		apiError(w, r, err)
		return
	}
	agents, err := s.agentsJSON(r.Context(), swarms, projects)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, agents)
}
