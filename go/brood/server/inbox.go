package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

// Запись во входящие — результат send. Telegram лишь уведомляет того же владельца.
func (m *provider) sendToInbox(ctx context.Context, from store.Agent, body, version string) relay.SwarmResponse {
	if err := m.authorizeGuestPermission(ctx, from, "send:operator"); err != nil {
		return relay.SwarmResponse{Text: err.Error()}
	}
	if strings.TrimSpace(body) == "" || strings.ContainsRune(body, 0) {
		return relay.SwarmResponse{Text: "nothing sent; supply a nonblank message without null characters"}
	}
	owner, err := m.server.store.SaveInbox(ctx, from, body, version)
	if errors.Is(err, store.ErrNotFound) {
		return relay.SwarmResponse{Text: "nothing sent; check the current agent, active swarm, owner and artifact version"}
	}
	if err != nil {
		return relay.SwarmResponse{Text: "inbox delivery unconfirmed; check with the owner before resending", Outcome: "unconfirmed"}
	}
	text := "delivered to the operator's inbox"
	if c := m.server.telegramChannel; c != nil && c.sendToOwner(ctx, from, body, version, nil, owner) == nil {
		text += "; Telegram notified"
	}
	return relay.SwarmResponse{OK: true, Text: text, Outcome: "completed"}
}

type inboxItem struct {
	store.InboxMessage
	ArtifactURL string `json:"artifact_url,omitempty"`
}

func (s *Server) inboxItem(m store.InboxMessage) inboxItem {
	item := inboxItem{InboxMessage: m}
	if m.ArtifactVersionID != "" {
		item.ArtifactURL = s.artifactURL(m.SwarmID, m.ArtifactVersionID)
	}
	return item
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	if r.PathValue("id") == "" {
		var before int64
		if cursor := r.URL.Query().Get("before"); cursor != "" {
			var err error
			before, err = strconv.ParseInt(cursor, 10, 64)
			if err != nil || before <= 0 {
				writeDetail(w, 400, "use a positive inbox message number for before")
				return
			}
		}
		rows, err := s.store.ListInbox(ctx, user.ID, before)
		if err != nil {
			apiError(w, r, err)
			return
		}
		items := make([]inboxItem, 0, len(rows))
		for _, m := range rows {
			items = append(items, s.inboxItem(m))
		}
		writeJSON(w, 200, items)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeDetail(w, 404, "inbox message not found")
		return
	}
	get := s.store.GetInbox
	if strings.HasSuffix(r.URL.Path, "/read") {
		get = s.store.ReadInbox
	}
	m, err := get(ctx, user.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeDetail(w, 404, "inbox message not found")
		return
	}
	if err != nil {
		apiError(w, r, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/reply") {
		s.replyInbox(w, r, user, m)
		return
	}
	writeJSON(w, 200, s.inboxItem(m))
}

func (s *Server) replyInbox(w http.ResponseWriter, r *http.Request, user store.User, m store.InboxMessage) {
	var args struct {
		Message string `json:"message"`
	}
	if !decodeAccessBody(w, r, &args) {
		return
	}
	if strings.TrimSpace(args.Message) == "" || strings.ContainsRune(args.Message, 0) {
		writeDetail(w, 400, "nothing sent; supply a nonblank reply without null characters")
		return
	}
	if m.ArtifactVersionID != "" {
		args.Message += "\n\n[brood] This operator reply is about artifact version " + s.artifactURL(m.SwarmID, m.ArtifactVersionID)
	}
	ctx, cancel := context.WithTimeout(r.Context(), command.CallTimeout(0))
	defer cancel()
	resolve := func(ctx context.Context) (store.Agent, error) {
		a, err := s.store.GetAgent(ctx, m.AgentUID)
		if err != nil || a.SwarmID != m.SwarmID || a.Incarnation != m.Generation || a.Phase != "running" || a.Desired != "running" {
			return store.Agent{}, app.ErrNotFound
		}
		return a, nil
	}
	authorize := func(ctx context.Context) error {
		sw, err := s.store.GetSwarm(ctx, m.SwarmID)
		if err != nil || sw.State != "active" || sw.OwnerID != user.ID {
			return app.ErrNotAllowed
		}
		allowed, err := s.app.Can(ctx, user.ID, app.ActionManageSwarm, app.SwarmRes(m.SwarmID))
		if err != nil || !allowed {
			return app.ErrNotAllowed
		}
		_, err = resolve(ctx)
		return err
	}
	msg := relay.MessageRequest{From: "operator:" + user.Username, Body: operatorMessageBody(args.Message)}
	result, sent, err := s.deliverToActor(ctx, m.SwarmID, resolve, msg, authorize)
	switch {
	case !sent:
		writeDetail(w, 409, "reply not sent; check that you still own the swarm and the original agent generation is online")
	case err != nil || result.Outcome == command.DeliveryUnknown:
		writeDetail(w, 502, "reply delivery unconfirmed; check the agent before resending")
	default:
		writeJSON(w, 200, map[string]string{"outcome": result.Outcome})
	}
}
