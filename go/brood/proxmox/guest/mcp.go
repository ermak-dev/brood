//go:build linux

package guest

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/mcp"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/swarmclient"
)

// ServeMCP is the supervisor entry point of the catalog-backed MCP lifecycle. Attachments use the local authenticated gateway.
func ServeMCP(ctx context.Context, input io.Reader, output io.Writer, call relay.SwarmCaller) error {
	return mcp.Serve(ctx, input, output, relayExecutor{call: call}, mcp.GuestSpecs())
}

type relayExecutor struct{ call relay.SwarmCaller }

func (e relayExecutor) ListGuestTools(ctx context.Context) ([]string, error) {
	if e.call == nil {
		return nil, errors.New("swarm broker unavailable")
	}
	result := e.call(ctx, relay.SwarmRequest{Tool: command.GuestToolList, Arguments: json.RawMessage(`{}`)})
	if !result.OK {
		return nil, errors.New(result.Text)
	}
	var tools []string
	err := json.Unmarshal(result.Data, &tools)
	return tools, err
}

func (e relayExecutor) Execute(ctx context.Context, invocation command.Invocation) (command.Result, error) {
	if result, handled, err := (swarmclient.Client{}).SendAttachment(ctx, invocation); handled {
		return result, err
	}
	request, err := swarmclient.NewRequest(invocation)
	if err != nil {
		return command.Result{}, err
	}
	if e.call == nil {
		return command.Result{}, errors.New("swarm broker unavailable")
	}
	wireRequest, _ := json.Marshal(relay.SwarmRequest{Tool: request.Tool, Arguments: request.Arguments})
	validated, valid := relay.DecodeSwarmRequest(wireRequest)
	if !valid {
		return command.Result{}, mcp.ErrInvalidArguments
	}
	result := e.call(ctx, validated)
	// Preserve optional result fields added by the transport without coupling
	// this executor to the supervisor implementation.
	wire, _ := json.Marshal(result)
	var converted command.Result
	_ = json.Unmarshal(wire, &converted)
	agentSend := command.AgentSend(request.Tool, request.Arguments)
	if agentSend && converted.Outcome == command.DeliveryQueued {
		// В протоколе v1 очередь передаётся с ok=false: это не отказ и не повод повторить.
		return converted, nil
	}
	if agentSend {
		converted.Outcome = command.GuestSendOutcome(result.OK, converted.Outcome)
	}
	if !result.OK || (agentSend && converted.DeliveryUnconfirmed()) {
		return converted, errors.New(result.Text)
	}
	return converted, nil
}
