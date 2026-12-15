package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/store"
)

type actorCommandArguments struct {
	Name      string `json:"name"`
	Confirm   bool   `json:"confirm"`
	Origin    string `json:"origin"`
	NoSecrets bool   `json:"no_secrets"`
	Role      string `json:"role"`
	Model     string `json:"model"`
}

func parseActorCommand(inv command.Invocation) (actorCommandArguments, error) {
	var args actorCommandArguments
	parsed, err := command.ParseTool(inv.Name, inv.Arguments)
	if err != nil {
		return args, err
	}
	if err = json.Unmarshal(parsed.Arguments, &args); err != nil {
		return args, err
	}
	if len(args.Name) > 63 || !agentNamePattern.MatchString(args.Name) {
		return args, command.Refuse(nil, "an agent name is lowercase letters, digits and dashes, at most 63 characters; nothing changed")
	}
	switch inv.Name {
	case "rm":
		if !args.Confirm {
			return args, command.Refuse(nil, "rm deletes the agent with its container and workspace; nothing changed, repeat with confirm=true")
		}
	case "reset":
		if !args.Confirm {
			return args, command.Refuse(nil, "reset destroys the agent's container and workspace; nothing changed, repeat with confirm=true")
		}
	}
	return args, nil
}

// authorizeCommandActor resolves the current relay identity and its swarm.
// Only UID, generation and binding from the supplied snapshot are used as identity;
// role and delegation always come from the durable row.
func (m *provider) authorizeCommandActor(ctx context.Context, original store.Agent) (store.Agent, app.Swarm, error) {
	a, swarm, err := m.authorizeCommandActorDurable(ctx, original)
	if err != nil {
		return store.Agent{}, app.Swarm{}, err
	}
	return a, swarm, nil
}

func (m *provider) authorizeCommandActorDurable(ctx context.Context, original store.Agent) (store.Agent, app.Swarm, error) {
	a, err := m.server.store.GetAgent(ctx, original.UID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Agent{}, app.Swarm{}, app.ErrNotAllowed
		}
		return store.Agent{}, app.Swarm{}, err
	}
	if a.Incarnation != original.Incarnation || a.SwarmID != original.SwarmID || a.Phase != "running" || a.Desired != "running" || a.Operation != "start" || a.Stage != "done" {
		return store.Agent{}, app.Swarm{}, app.ErrNotAllowed
	}
	sw, err := m.server.store.GetSwarm(ctx, a.SwarmID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.Agent{}, app.Swarm{}, app.ErrNotAllowed
		}
		return store.Agent{}, app.Swarm{}, err
	}
	if sw.State != "active" {
		return store.Agent{}, app.Swarm{}, app.ErrNotAllowed
	}
	return a, app.SwarmOf(sw), nil
}

// authorizeCommandTarget is shared with session command adapters. An agent may
// read only itself. Peer targeting requires a role with the permission, and a
// mutation additionally refuses the destructive actions on the caller itself
// (masterOwns). Callers must retain the returned UID/generation and recheck
// before side effects.
func (m *provider) authorizeCommandTarget(ctx context.Context, original store.Agent, name, tool string, mutate bool) (store.Agent, error) {
	from, _, err := m.authorizeCommandActor(ctx, original)
	if err != nil {
		return store.Agent{}, err
	}
	permission := tool
	if tool == "tail" {
		permission = "tail:self"
		if name != from.Name {
			permission = "tail:swarm"
		}
	}
	if err := m.authorizeGuestPermission(ctx, from, permission); err != nil {
		return store.Agent{}, err
	}
	target, err := m.server.store.LookupAgent(ctx, from.SwarmID, name)
	if err != nil {
		return store.Agent{}, err
	}
	if from.NoSecrets && !target.NoSecrets {
		return store.Agent{}, command.Refuse(app.ErrNotAllowed, "Agents without project secrets cannot access or manage agents with project secrets. Nothing changed; ask the operator.")
	}
	if target.Phase == "deleted" {
		return store.Agent{}, app.ErrNotAllowed
	}
	if mutate {
		if err := m.masterOwns(ctx, from, target, tool); err != nil {
			return store.Agent{}, err
		}
	}
	return target, nil
}

// masterOwns is the single check behind every guest command that changes an
// agent: lifecycle, workspace and session control (#152). The role decides
// who may act; the swarm decides on whom: an agent with the permission acts on
// any agent of its own swarm, itself included for restart. Its refusal is of
// class app.ErrNotAllowed, and its text names the action it refuses.
func (m *provider) masterOwns(ctx context.Context, from, target store.Agent, tool string) error {
	if reason := ownershipRefusal(from, target, tool); reason != "" {
		return command.Refuse(app.ErrNotAllowed, reason)
	}
	return nil
}

// ownershipRefusal returns why agent from may not run tool on target, or ""
// when the swarm allows it. A master may restart itself: the new session
// continues the dialog (#340). It may not stop, reset or delete itself: the
// agent that lost its session can neither report nor come back, and the
// swarm is left without a coordinator until the operator steps in.
func ownershipRefusal(from, target store.Agent, tool string) string {
	if target.UID != from.UID {
		return ""
	}
	switch tool {
	case "fresh":
		return fmt.Sprintf("agent %q cannot start fresh itself; ask the operator to start a new conversation; nothing changed", from.Name)
	case "stop", "reset", "rm":
		return fmt.Sprintf("agent %q does not %s itself; the operator does; nothing changed", from.Name, tool)
	}
	return ""
}

// executeLifecycleCommand executes add, rm, start, stop and reset of a master.
// Acceptance refers to a durable reservation or operation, never guest readiness.
func (m *provider) executeLifecycleCommand(ctx context.Context, original store.Agent, inv command.Invocation) (command.Result, error) {
	args, err := parseActorCommand(inv)
	if err != nil {
		return command.Result{}, err
	}
	from, sw, err := m.authorizeCommandActor(ctx, original)
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	if err = m.authorizeGuestPermission(ctx, from, inv.Name); err != nil {
		return command.Result{}, actorCommandError(err)
	}
	if inv.Name == "add" {
		pool, err := m.server.store.GetPool(ctx, from.PoolUID)
		if err != nil {
			return command.Result{}, command.Refuse(nil, "The agent was not created: the pool of this master is no longer available. Ask the operator.")
		}
		a, err := m.server.createAgent(ctx, from.DelegatorID, sw, pool, agentInput{Name: args.Name, RoleID: args.Role, Model: args.Model, Origin: args.Origin, NoSecrets: args.NoSecrets}, &from)
		if err != nil && a.UID == "" {
			return command.Result{}, command.Refuse(nil, addRefusal(err))
		}
		return actorCommandResult(a), nil
	}
	target, err := m.authorizeCommandTarget(ctx, from, args.Name, inv.Name, true)
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	return m.server.applyActorCommand(ctx, from.DelegatorID, sw, target, lifecycleAction(inv.Name), &from)
}

// executeActorCommand executes a lifecycle command of a human. Add creates the
// agent in the pool of the swarm's master: the command names no pool.
func (s *Server) executeActorCommand(ctx context.Context, userID, swarmID string, inv command.Invocation) (command.Result, error) {
	args, err := parseActorCommand(inv)
	if err != nil {
		return command.Result{}, err
	}
	allowed, err := s.app.Can(ctx, userID, app.ActionManageSwarm, app.SwarmRes(swarmID))
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	if !allowed {
		return command.Result{}, app.ErrNotAllowed
	}
	sw, err := s.store.GetSwarm(ctx, swarmID)
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	if inv.Name == "add" {
		return command.Result{}, command.Refuse(nil, "The agent was not created: this command does not choose a pool. Create the agent in the panel, or let the master of the swarm add it.")
	}
	a, err := s.store.LookupAgent(ctx, swarmID, args.Name)
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	return s.applyActorCommand(ctx, userID, app.SwarmOf(sw), a, lifecycleAction(inv.Name), nil)
}

// lifecycleAction maps a catalog command to the lifecycle operation it starts.
func lifecycleAction(name string) string {
	if name == "rm" {
		return "delete"
	}
	return name
}

func (s *Server) applyActorCommand(ctx context.Context, userID string, sw app.Swarm, a store.Agent, action string, parent *store.Agent) (command.Result, error) {
	if s.provider == nil {
		return command.Result{}, command.Refuse(nil, "Proxmox pools are not configured on this server; nothing changed")
	}
	pool, err := s.store.GetPool(ctx, a.PoolUID)
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	op := &workloadOperation{server: s, context: ctx, userID: userID, swarm: sw, pool: pool, name: a.Name, action: action, actor: a, parent: parent}
	err = s.admitWorkload(ctx, userID, sw.ID, op)
	if err != nil && op.saved.UID == "" {
		if op.intent.UID != "" {
			result := actorCommandResult(op.intent)
			result.Outcome = "unknown"
			result.Text = "The command may have been accepted, but Proxmox did not confirm it. Check the agent with agents before retrying."
			return result, errors.New(result.Text)
		}
		return command.Result{}, actorCommandError(err)
	}
	return actorCommandResult(op.saved), nil
}

// actorCommandError делает ошибку жизненного цикла отказом команды
// (command.Refusal). Причину называют только сознательные отказы; любая
// другая ошибка, в том числе сбой хранилища или провайдера, становится общим
// отказом без её текста.
func actorCommandError(err error) error {
	var refusal *command.Refusal
	var held *store.OperationConflictError
	var waiting *waitingRefusal
	switch {
	case errors.As(err, &refusal):
		// Владение (#152) и отказы, уже ставшие отказом команды.
		return err
	case errors.As(err, &waiting):
		// Ожидание называет себя и последний сбой фразой диагностики
		// агента, без текста ошибки провайдера.
		return command.Refuse(app.ErrConflict, waiting.Error())
	case errors.As(err, &held):
		return command.Refusef(app.ErrConflict, "nothing changed: %s; check the agent and retry", held.Reason)
	case errors.Is(err, store.ErrRevisionConflict):
		// Проход reconcile или другая команда изменили агента между чтением
		// и записью намерения: повтор прочитает новое состояние.
		return command.Refusef(app.ErrConflict, "the agent changed while the command was checked; nothing changed, retry the command")
	case errors.Is(err, app.ErrNotAllowed):
		return command.Refusef(app.ErrNotAllowed, "you are not allowed to manage agents of this swarm; nothing changed")
	case errors.Is(err, store.ErrNotFound), errors.Is(err, app.ErrNotFound):
		return command.Refusef(app.ErrNotFound, "there is no such agent in this swarm; list the agents with agents")
	default:
		return command.Refusef(app.ErrConflict, "the command was not accepted: the server or Proxmox is unavailable; check the agent with agents and retry")
	}
}

func actorCommandResult(a store.Agent) command.Result {
	data, _ := json.Marshal(struct {
		Name       string `json:"name"`
		Generation int64  `json:"generation"`
		State      string `json:"state"`
		Desired    string `json:"desired"`
	}{a.Name, a.Incarnation, a.Phase, a.Desired})
	return command.Result{Outcome: "accepted", Text: fmt.Sprintf("Accepted for agent %q; it is carried out in the background, so the agent is not ready yet. Current state: %s. Check with agents.", a.Name, a.Phase), Data: data}
}
