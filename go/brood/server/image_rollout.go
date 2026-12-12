package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/proxy"
	"brood.dev/go/brood/store"
)

func keepImageAgents(q url.Values) (bool, error) {
	values, ok := q["keep_agents"]
	if !ok {
		return false, nil
	}
	if len(values) == 1 {
		switch values[0] {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	}
	return false, errors.New("keep_agents must be true or false")
}

func rolloutProof(status relay.AgentStatus) error {
	if status.Session != relay.SessionIdle {
		return &imageRefusal{"the session is active or could not be verified idle"}
	}
	switch status.RolloutWorkspace {
	case "clean":
		return nil
	case "dirty":
		return &imageRefusal{"the workspace has unsaved files"}
	case "unpushed":
		return &imageRefusal{"the workspace has commits not on the remote"}
	default:
		return &imageRefusal{"the guest could not verify that the workspace can be discarded"}
	}
}

func (m *provider) checkRolloutWork(ctx context.Context, a store.Agent) error {
	// Открытие нового терминала на время проверки удерживает effects.
	active := false
	m.openTerminals.Range(func(k, _ any) bool {
		t := k.(*proxy.Target)
		active = t.UID == a.UID && t.Generation == a.Incarnation
		return !active
	})
	if active {
		return &imageRefusal{"a writable terminal is open"}
	}
	hub, ok := m.hub.(sessionRelay)
	if !ok || !m.hub.Connected(a.UID, a.Incarnation) {
		return &imageRefusal{"the guest is not connected; its workspace cannot be verified"}
	}
	ctx, cancel := context.WithTimeout(ctx, agentWorkTimeout)
	defer cancel()
	reply, err := hub.CallSession(ctx, a.UID, a.Incarnation, relay.SessionRequest{Operation: relay.StatusOperation, Arguments: json.RawMessage(`{"rollout":true}`), Caller: "rollout"})
	var status relay.AgentStatus
	if err != nil || !reply.OK || json.Unmarshal([]byte(reply.Text), &status) != nil {
		return &imageRefusal{"the guest did not provide a rollout safety check"}
	}
	return rolloutProof(status)
}

func (s *Server) rolloutAfterBuild(userID string, image store.ProjectImage, keepAgents bool) func(context.Context, *imageLog) {
	if keepAgents {
		return nil
	}
	return func(ctx context.Context, log *imageLog) { s.rolloutImage(ctx, userID, image.ID, image.PoolUID, log) }
}

func (s *Server) rolloutImage(ctx context.Context, userID, imageID, poolUID string, buildLog *imageLog) {
	report := store.ImageRollout{State: "running"}
	save := func() bool {
		durable, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		if err := s.store.SaveImageRollout(durable, imageID, report, buildLog.text()); err != nil {
			requestLogger(ctx).Error("could not save image rollout", "image", imageID, "err", err)
			return false
		}
		return true
	}
	defer func() {
		if ctx.Err() != nil || report.State == "running" {
			report.State = "interrupted"
		}
		save()
	}()
	agents, err := s.store.ImageRolloutCandidates(ctx, imageID)
	if err != nil {
		report.State = "failed"
		buildLog.printf("== rollout not started: could not list agents\n")
		return
	}
	pool, err := s.store.GetPool(ctx, poolUID)
	if err != nil {
		report.State = "failed"
		buildLog.printf("== rollout not started: the pool is unavailable\n")
		return
	}
	for _, a := range agents {
		if ctx.Err() != nil {
			return
		}
		sw, err := s.app.GetSwarm(ctx, userID, a.SwarmID)
		if err != nil {
			report.Skipped++
			buildLog.printf("== rollout skipped: swarm unavailable to the build requester\n")
			if !save() {
				return
			}
			continue
		}
		op := &workloadOperation{server: s, context: ctx, userID: userID, swarm: sw, pool: pool, actor: a, name: a.Name, action: "reset", rolloutImage: imageID}
		err = s.admitWorkload(ctx, userID, sw.ID, op)
		if err == nil {
			if detail := op.saved.Error; detail != "" {
				report.Unconfirmed++
				buildLog.printf("== %s/%s: reset requested; check the agent: %s\n", sw.Name, a.Name, detail)
			} else {
				report.Requested++
				buildLog.printf("== %s/%s: reset requested\n", sw.Name, a.Name)
			}
			if !save() {
				return
			}
			continue
		}
		var refusal *imageRefusal
		var held *store.OperationConflictError
		var api *app.APIError
		reason := providerError(err)
		switch {
		case errors.As(err, &refusal):
			reason = refusal.detail
		case errors.As(err, &held):
			reason = held.Reason
		case errors.As(err, &api):
			reason = api.Detail
		case errors.Is(err, app.ErrNotAllowed):
			reason = "the build requester no longer has access"
		case errors.Is(err, store.ErrRevisionConflict):
			reason = "the agent or current image changed"
		case errors.Is(err, store.ErrPoolUnavailable):
			reason = "the pool is unavailable"
		}
		outcome := "skipped"
		if op.intent.UID != "" {
			outcome = "reset requested; check the agent"
			report.Unconfirmed++
		} else {
			report.Skipped++
		}
		buildLog.printf("== %s/%s: %s: %s\n", sw.Name, a.Name, outcome, reason)
		if !save() {
			return
		}
	}
	report.State = "completed"
	if report.Skipped > 0 || report.Unconfirmed > 0 {
		report.State = "partial"
	}
}
