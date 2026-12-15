package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"brood.dev/go/brood/actormodel"
	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

func (s *Server) mountAgentRoles() {
	s.mux.HandleFunc("GET /api/roles/models", s.handleRoleModels)
	for _, pattern := range []string{"GET /api/roles", "POST /api/roles", "PUT /api/roles/{roleID}", "DELETE /api/roles/{roleID}"} {
		s.mux.HandleFunc(pattern, s.handleAgentRoles)
	}
}

func (s *Server) handleAgentRoles(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodGet {
		roles, err := s.store.ListAgentRoles(ctx)
		if err != nil {
			apiError(w, r, err)
			return
		}
		for i := range roles {
			// Старые установки могут хранить права, которые теперь есть только у человека.
			roles[i].Permissions = slices.DeleteFunc(roles[i].Permissions, func(p string) bool { return p == "rm" || p == "reset" })
			if !user.IsAdmin {
				roles[i].Agents, roles[i].Prompt = []string{}, ""
			}
		}
		writeJSON(w, 200, roles)
		return
	}
	if !s.freshAdmin(ctx, user.ID) {
		writeDetail(w, 403, "Only an administrator can edit agent roles; nothing changed")
		return
	}
	role := store.AgentRole{ID: r.PathValue("roleID")}
	if r.Method != http.MethodDelete {
		var input struct {
			Name        string   `json:"name"`
			Prompt      string   `json:"prompt"`
			Model       string   `json:"model"`
			Permissions []string `json:"permissions"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			writeDetail(w, 400, "Expected role settings: name, prompt, model, and permissions; nothing changed")
			return
		}
		role.Name, role.Prompt, role.Permissions = strings.TrimSpace(input.Name), input.Prompt, input.Permissions
		if role.Name == "" || len(role.Name) > 120 || len(role.Prompt) > 24<<10 {
			writeDetail(w, 400, "Choose a name of 1 to 120 bytes and a prompt of at most 24 KiB; nothing changed")
			return
		}
		role.Model = strings.TrimSpace(input.Model)
		if !s.validateRoleModel(w, r, role) {
			return
		}
		seen := map[string]bool{}
		for _, permission := range role.Permissions {
			key, _, scoped := strings.Cut(permission, ":")
			spec, exists := command.Lookup(key)
			valid := exists && spec.Guest && assignmentPermission(key) == "" && ((key == "send" || key == "tail") == scoped)
			if scoped {
				valid = valid && slices.Contains([]string{"send:agents", "send:operator", "tail:self", "tail:swarm"}, permission)
			}
			if !valid || seen[permission] {
				writeDetail(w, 400, "Choose only known, distinct role permissions; nothing changed")
				return
			}
			seen[permission] = true
		}
		if seen["tail:self"] && seen["tail:swarm"] {
			writeDetail(w, 400, "Choose one terminal access scope; nothing changed")
			return
		}
	}
	s.saveAgentRole(ctx, w, r, user.ID, role)
}

func (s *Server) validateRoleModel(w http.ResponseWriter, r *http.Request, role store.AgentRole) bool {
	if role.Model == "" {
		return true
	}
	if !actormodel.ValidName(role.Model) {
		writeDetail(w, 400, "Choose a valid model ID; nothing changed")
		return false
	}
	if r.Method == http.MethodPut {
		current, err := s.store.GetAgentRole(r.Context(), role.ID)
		if errors.Is(err, store.ErrNotFound) {
			writeDetail(w, 404, "Role not found; nothing changed")
			return false
		}
		if err != nil {
			apiError(w, r, err)
			return false
		}
		if current.Model == role.Model {
			return true
		}
	}
	models, err := s.roleModelCatalog(r.Context())
	if err != nil {
		writeDetail(w, 503, "Agent models are unavailable; check the model gateway and retry. Nothing changed")
		return false
	}
	if !slices.Contains(models, role.Model) {
		writeDetail(w, 400, "The selected model is not listed by the agent model gateway; refresh the list and choose another model. Nothing changed")
		return false
	}
	return true
}

func (s *Server) saveAgentRole(ctx context.Context, w http.ResponseWriter, r *http.Request, userID string, role store.AgentRole) {
	if s.provider != nil {
		s.provider.admission.Lock()
		defer s.provider.admission.Unlock()
	}
	if !s.freshAdmin(ctx, userID) {
		writeDetail(w, 403, "Administrator access changed; nothing changed")
		return
	}
	var err error
	switch r.Method {
	case http.MethodPost:
		role, err = s.store.CreateAgentRole(ctx, role)
	case http.MethodPut:
		var current store.AgentRole
		current, err = s.store.GetAgentRole(ctx, role.ID)
		if err == nil {
			role.Default = current.Default
			err = s.store.UpdateAgentRole(ctx, role)
		}
	case http.MethodDelete:
		err = s.store.DeleteAgentRole(ctx, role.ID)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeDetail(w, 404, "Role not found; nothing changed")
	case store.IsUniqueViolation(err):
		writeDetail(w, 409, "Choose a different role name; nothing changed")
	case errors.Is(err, store.ErrInvalidAgentRole):
		writeDetail(w, 400, err.Error()+"; nothing changed")
	case errors.Is(err, store.ErrAgentRoleDefault), errors.Is(err, store.ErrAgentRoleInUse):
		writeDetail(w, 409, err.Error()+"; nothing changed")
	case err != nil:
		apiError(w, r, err)
	case r.Method == http.MethodDelete:
		w.WriteHeader(204)
	default:
		updated, err := s.store.GetAgentRole(ctx, role.ID)
		if err != nil {
			apiError(w, r, err)
			return
		}
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		writeJSON(w, status, updated)
	}
}

func (m *provider) authorizeGuestPermission(ctx context.Context, from store.Agent, permission string) error {
	role, err := m.server.store.GetAgentRole(ctx, from.Role)
	if err != nil || (!slices.Contains(role.Permissions, permission) && !(permission == "tail:self" && slices.Contains(role.Permissions, "tail:swarm"))) {
		return command.Refuse(app.ErrNotAllowed, "This agent role does not allow "+permission+"; nothing changed. Ask the operator to review the role.")
	}
	if store.ManagesAgentPermission(permission) {
		return m.authorizeMaster(ctx, from)
	}
	return nil
}

func (s *Server) agentRoleName(ctx context.Context, roleID string) string {
	name, err := s.store.AgentRoleName(ctx, roleID)
	if err != nil {
		return "Unavailable"
	}
	return name
}

func (m *provider) guestToolList(ctx context.Context, from store.Agent) relay.SwarmResponse {
	role, err := m.server.store.GetAgentRole(ctx, from.Role)
	if err != nil {
		return relay.SwarmResponse{Text: "Agent role unavailable; retry"}
	}
	// Инструменты управления показываются, когда агент может их применить:
	// делегатор активен и управляет роем. Сама проверка — authorizeMaster.
	manages := m.authorizeMaster(ctx, from) == nil
	tools := []string{}
	for _, spec := range command.Specs() {
		if !spec.Guest {
			continue
		}
		var enabled bool
		switch spec.ToolName {
		case "assign", "assignments", "accept", "block", "report":
			enabled = slices.Contains(role.Permissions, assignmentPermission(spec.ToolName)) && (spec.ToolName != "assign" || manages && slices.Contains(role.Permissions, "add"))
		case "send":
			enabled = slices.Contains(role.Permissions, "send:agents") || slices.Contains(role.Permissions, "send:operator")
		case "tail":
			enabled = slices.Contains(role.Permissions, "tail:self") || slices.Contains(role.Permissions, "tail:swarm")
		case "agents", "diagnose", "artifact_publish", "artifact_get", "memory_list", "memory_get", "memory_put", "memory_check":
			enabled = slices.Contains(role.Permissions, spec.ToolName)
		default:
			enabled = manages && store.ManagesAgentPermission(spec.ToolName) && slices.Contains(role.Permissions, spec.ToolName)
		}
		if enabled {
			tools = append(tools, spec.ToolName)
		}
	}
	data, _ := json.Marshal(tools)
	return relay.SwarmResponse{OK: true, Text: "Agent tools listed", Data: data, Outcome: "completed"}
}
