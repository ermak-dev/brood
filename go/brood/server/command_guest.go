package server

import (
	"context"
	"encoding/json"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

// При ошибке исход важен: запись могла остаться неподтверждённой.
func commandSwarmResponse(result command.Result, err error) relay.SwarmResponse {
	if err != nil {
		return relay.SwarmResponse{Text: err.Error(), Outcome: result.Outcome}
	}
	ok := true
	switch result.Outcome {
	case "unconfirmed", "unknown", "failed", "refused", "unsupported", command.DeliveryQueued, command.DeliveryRejected:
		ok = false
	}
	if result.Text == "" {
		result.Text = "(empty)"
	}
	return relay.SwarmResponse{OK: ok, Text: result.Text, Data: result.Data, Outcome: result.Outcome}
}

// handleActorCommand executes a catalog command called by an agent. from is
// the calling agent as the relay authenticated it.
func (m *provider) handleActorCommand(ctx context.Context, from store.Agent, inv command.Invocation) relay.SwarmResponse {
	if inv.Name == "agents" || inv.Name == "diagnose" || inv.Name == "artifact_publish" || inv.Name == "artifact_get" {
		if err := m.authorizeGuestPermission(ctx, from, inv.Name); err != nil {
			return relay.SwarmResponse{Text: err.Error()}
		}
	}
	switch inv.Name {
	case "diagnose":
		data, _ := json.Marshal(map[string]any{"mode": "agent", "self": from.Name, "role": m.server.agentRoleName(ctx, from.Role), "generation": from.Incarnation, "swarm_id": from.SwarmID, "relay": "connected"})
		return relay.SwarmResponse{OK: true, Text: string(data), Data: data, Outcome: "completed"}
	case "tail", "slash", "restart", "fresh":
		return commandSwarmResponse(m.executeGuestSessionCommand(ctx, from, inv))
	case "agents":
		return commandSwarmResponse(m.server.agentRoster(ctx, from.SwarmID, from.Name))
	case "add", "stop", "start":
		return commandSwarmResponse(m.executeLifecycleCommand(ctx, from, inv))
	case "memory_list", "memory_get", "memory_put", "memory_check":
		if err := m.authorizeGuestPermission(ctx, from, inv.Name); err != nil {
			return relay.SwarmResponse{Text: err.Error()}
		}
		return commandSwarmResponse(m.server.executeMemory(ctx, from.SwarmID, "agent", from.Name, inv))
	case "artifact_publish", "artifact_get":
		return commandSwarmResponse(m.server.executeArtifactCommand(ctx, from.SwarmID, inv))
	case "send":
		var args sendArgs
		if json.Unmarshal(inv.Arguments, &args) != nil || args.File != nil || args.Photo != nil {
			return relay.SwarmResponse{Outcome: command.DeliveryRejected, Text: "invalid send request; use the current guest client for attachments; nothing was sent"}
		}
		permission := "send:agents"
		if args.To == telegramOperator {
			permission = "send:operator"
		}
		if err := m.authorizeGuestPermission(ctx, from, permission); err != nil {
			return relay.SwarmResponse{Outcome: command.DeliveryRejected, Text: err.Error()}
		}
		if args.ArtifactVersionID != "" {
			if args.To != telegramOperator {
				return relay.SwarmResponse{Outcome: command.DeliveryRejected, Text: "artifact_version_id is only for operator notifications; pass the version ID in the assignment to an agent"}
			}
			if err := m.server.telegramChannel.sendToOwner(ctx, from, args.Message, args.ArtifactVersionID, nil); err != nil {
				return relay.SwarmResponse{Text: err.Error()}
			}
			return relay.SwarmResponse{OK: true, Text: "artifact notice delivered to the operator; waiting for a reply is separate"}
		}
		return m.sendFromAgent(ctx, from, args.To, args.Message, args.WaitSeconds)
	}
	return relay.SwarmResponse{Text: "unknown command"}
}
