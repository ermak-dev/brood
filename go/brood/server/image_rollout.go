package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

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

func (b *imageBuild) rollout(ctx context.Context) {
	s := b.provider.server
	log := func(format string, args ...any) {
		b.log.printf(format, args...)
		_ = s.store.SetProjectImageLog(ctx, b.image.ID, b.log.text())
	}
	agents, err := s.store.ImageRolloutCandidates(ctx, b.image.ID)
	if err != nil {
		log("== rollout not started: could not list agents\n")
		return
	}
	pool, err := s.store.GetPool(ctx, b.image.PoolUID)
	if err != nil {
		log("== rollout not started: the pool is unavailable\n")
		return
	}
	for _, a := range agents {
		if ctx.Err() != nil {
			return
		}
		sw, err := s.app.GetSwarm(ctx, b.userID, a.SwarmID)
		if err != nil {
			log("== rollout skipped: swarm unavailable to the build requester\n")
			continue
		}
		op := &workloadOperation{server: s, context: ctx, userID: b.userID, swarm: sw, pool: pool, actor: a, name: a.Name, action: "reset", rolloutImage: b.image.ID}
		err = s.admitWorkload(ctx, b.userID, sw.ID, op)
		if err == nil {
			if detail := op.saved.Diagnostic(); detail != "" {
				log("== %s/%s: reset requested; check the agent: %s\n", sw.Name, a.Name, detail)
			} else {
				log("== %s/%s: reset requested\n", sw.Name, a.Name)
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
		}
		log("== %s/%s: %s: %s\n", sw.Name, a.Name, outcome, reason)
	}
}
