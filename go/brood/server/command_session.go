package server

import (
	"context"
	"encoding/json"
	"fmt"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/store"
)

func (m *provider) sessions() guestSessions {
	hub, _ := m.hub.(sessionRelay)
	return guestSessions{store: m.server.store, hub: hub, effects: &m.effects}
}

// readonlyTerminalOperation is the guest's read-only screen snapshot protocol
// behind the read-only terminal page (serveReadonlyAgentView). It is not a
// catalog command.
const readonlyTerminalOperation = "session_terminal"

func sessionCommandTarget(inv command.Invocation, fallback string) (string, bool, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(inv.Arguments, &args); err != nil {
		return "", false, err
	}
	if args.Name == "" {
		args.Name = fallback
	}
	if args.Name == "" {
		return "", false, command.Refuse(nil, "name the agent")
	}
	return args.Name, inv.Name == "slash" || command.ReplacesSession(inv.Name), nil
}

// В базе оба способа запуска занимают одну и ту же бронь restart.
// Для проверки права и отправки гостю остаётся исходная команда.
func sessionReservation(name string) string {
	if command.ReplacesSession(name) {
		return "restart"
	}
	return name
}

func (m *provider) executeGuestSessionCommand(ctx context.Context, from store.Agent, inv command.Invocation) (command.Result, error) {
	name, mutate, err := sessionCommandTarget(inv, from.Name)
	if err != nil {
		return command.Result{}, err
	}
	target, err := m.authorizeCommandTarget(ctx, from, name, inv.Name, mutate)
	if err != nil {
		return command.Result{}, actorCommandError(err)
	}
	before := func() error {
		fresh, err := m.authorizeCommandTarget(ctx, from, name, inv.Name, mutate)
		if err != nil || fresh.UID != target.UID || fresh.Incarnation != target.Incarnation {
			return actorCommandError(app.ErrNotAllowed)
		}
		return ctx.Err()
	}
	caller := fmt.Sprintf("actor:%s:%d", from.UID, from.Incarnation)
	var reserve func(context.Context) (store.ActorOperation, error)
	if mutate {
		reserve = func(ctx context.Context) (store.ActorOperation, error) {
			return m.server.store.AcquireActorSessionOperation(ctx, target, store.NewID(), caller, sessionReservation(inv.Name), func(ctx context.Context) error {
				current, _, err := m.authorizeCommandActorDurable(ctx, from)
				if err != nil {
					return err
				}
				if err := m.authorizeGuestPermission(ctx, current, inv.Name); err != nil {
					return err
				}
				return m.masterOwns(ctx, current, target, inv.Name)
			})
		}
	}
	result, err := m.sessions().call(ctx, target, caller, inv, before, reserve)
	fresh, authErr := m.authorizeCommandTarget(ctx, from, name, inv.Name, mutate)
	if authErr != nil || fresh.UID != target.UID || fresh.Incarnation != target.Incarnation {
		return command.Result{}, actorCommandError(app.ErrNotAllowed)
	}
	return result, err
}

type commandSessionAuthorityKey struct{}

func commandSessionValid(ctx context.Context) bool {
	if valid, ok := ctx.Value(commandSessionAuthorityKey{}).(func(context.Context) bool); ok {
		return valid(ctx)
	}
	return true
}

func (s *Server) operatorSessionAuthority(ctx context.Context, userID, swarmID string, target store.Agent) error {
	sw, err := s.store.GetSwarm(ctx, swarmID)
	if err != nil || sw.State != "active" {
		return app.ErrNotAllowed
	}
	allowed, err := s.app.Can(ctx, userID, app.ActionManageSwarm, app.SwarmRes(swarmID))
	if err != nil || !allowed {
		return app.ErrNotAllowed
	}
	if current, err := s.store.GetAgent(ctx, target.UID); err != nil || current.Incarnation != target.Incarnation || current.Desired != "running" {
		return app.ErrNotAllowed
	}
	if !commandSessionValid(ctx) {
		return app.ErrNotAllowed
	}
	return ctx.Err()
}

// executeOperatorSessionCommand executes tail, slash, restart and fresh of a human,
// and the read-only terminal snapshot of the panel.
func (s *Server) executeOperatorSessionCommand(ctx context.Context, userID, swarmID, caller string, inv command.Invocation) (command.Result, error) {
	allowed, err := s.app.Can(ctx, userID, app.ActionManageSwarm, app.SwarmRes(swarmID))
	if err != nil {
		return command.Result{}, err
	}
	if !allowed {
		return command.Result{}, actorCommandError(app.ErrNotAllowed)
	}
	name, mutate, err := sessionCommandTarget(inv, "")
	if err != nil {
		return command.Result{}, err
	}
	if _, err := s.store.GetSwarm(ctx, swarmID); err != nil {
		return command.Result{}, err
	}
	target, err := s.store.LookupAgent(ctx, swarmID, name)
	if err != nil {
		return command.Result{}, actorCommandError(app.ErrNotFound)
	}
	return s.executeOperatorSessionTarget(ctx, userID, caller, inv, target, mutate)
}

func (s *Server) executeOperatorSessionTarget(ctx context.Context, userID, caller string, inv command.Invocation, target store.Agent, mutate bool) (command.Result, error) {
	swarmID := target.SwarmID
	owner := s.authorizeSwarmOwnerIntent(ctx, userID, swarmID) == nil
	before := func() error {
		if err := s.operatorSessionAuthority(ctx, userID, swarmID, target); err != nil {
			return actorCommandError(err)
		}
		return ctx.Err()
	}
	var reserve func(context.Context) (store.ActorOperation, error)
	if mutate {
		reserve = func(ctx context.Context) (store.ActorOperation, error) {
			return s.store.AcquireActorSessionOperation(ctx, target, store.NewID(), caller, sessionReservation(inv.Name), func(ctx context.Context) error {
				return s.authorizeSwarmManagerIntent(ctx, userID, swarmID)
			})
		}
	}
	if mutate && owner {
		reserve = func(ctx context.Context) (store.ActorOperation, error) {
			release, err := s.provider.effects.acquire(ctx, target.UID)
			if err != nil {
				return store.ActorOperation{}, err
			}
			defer release()
			return s.store.AcquireOwnerActorOperation(ctx, target, store.NewID(), caller, sessionReservation(inv.Name), func(ctx context.Context) error {
				return s.authorizeSwarmOwnerIntent(ctx, userID, swarmID)
			})
		}
	}
	result, err := s.provider.sessions().call(ctx, target, caller, inv, before, reserve)
	if authErr := before(); authErr != nil {
		return command.Result{}, authErr
	}
	return result, err
}
