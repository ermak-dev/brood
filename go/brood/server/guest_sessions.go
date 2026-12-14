package server

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

type sessionRelay interface {
	Connected(string, int64) bool
	CallSession(context.Context, string, int64, relay.SessionRequest) (relay.SessionResponse, error)
}

type guestSessions struct {
	store   *store.Store
	hub     sessionRelay
	effects *keyedGates
}

const agentOffline = "the agent is not connected, so nothing was sent; check its state with agents"

// Бронь снимается и при потере ответа. В этом случае вызывающему нужно
// сообщить о неопределённом исходе, а не повторять команду.
func (m guestSessions) call(ctx context.Context, target store.Agent, caller string, inv command.Invocation, authorize func() error, reserve func(context.Context) (store.ActorOperation, error)) (result command.Result, err error) {
	if m.hub == nil {
		return result, command.Refuse(nil, agentOffline)
	}
	confirmed := true
	var held *store.ActorOperation
	defer func() {
		if held == nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		finishErr := m.store.FinishActorOperation(cleanup, *held, confirmed)
		if finishErr != nil || !confirmed {
			result.Outcome = "unconfirmed"
			err = command.Refusef(nil, "it is unknown whether %s of agent %q completed; look at the agent with tail before retrying", inv.Name, target.Name)
		}
	}()
	if reserve == nil && command.ReplacesSession(inv.Name) {
		op, acquireErr := m.store.AcquireActorOperation(ctx, target.UID, target.Incarnation, store.NewID(), caller, sessionReservation(inv.Name))
		if acquireErr != nil {
			return result, actorCommandError(acquireErr)
		}
		held = &op
	}
	if !m.hub.Connected(target.UID, target.Incarnation) {
		return result, command.Refuse(nil, agentOffline)
	}
	if authorize != nil {
		if err := authorize(); err != nil {
			return result, err
		}
	}
	if reserve != nil {
		op, acquireErr := reserve(ctx)
		if acquireErr != nil {
			return result, actorCommandError(acquireErr)
		}
		held = &op
	}
	if held != nil && !held.Owner {
		ctx = m.fenceSessionOpen(ctx, *held)
	}
	confirmed = false
	reply, rpcErr := m.hub.CallSession(ctx, target.UID, target.Incarnation, relay.SessionRequest{Operation: inv.Name, Arguments: inv.Arguments, Caller: caller})
	if rpcErr != nil {
		return command.Result{Outcome: "unconfirmed"}, command.Refusef(nil, "agent %q did not answer; it is unknown whether %s completed, look at the agent with tail before retrying", target.Name, inv.Name)
	}
	confirmed = reply.Outcome != "unknown" && reply.Outcome != "unconfirmed"
	if !reply.OK {
		if inv.Name == "fresh" && reply.Outcome == "unsupported" {
			return command.Result{Outcome: reply.Outcome}, command.Refuse(nil, "The agent does not support fresh; nothing changed. Update brood-guest before retrying")
		}
		return command.Result{Outcome: reply.Outcome}, errors.New(reply.Text)
	}
	result = command.Result{Text: reply.Text, Outcome: reply.Outcome}
	if json.Valid([]byte(reply.Text)) {
		result.Data = json.RawMessage(reply.Text)
	}
	return result, nil
}

// fenceSessionOpen проверяет точный резерв в транспорте, а не перед
// потенциально задержанным адаптером. Запись намерения и открытие
// упорядочены; ожидание результата гостя не удерживает gate. Дополнительная проверка
func (m guestSessions) fenceSessionOpen(ctx context.Context, op store.ActorOperation) context.Context {
	return relay.WithSessionOpenGuard(ctx, func(ctx context.Context) (func(), error) {
		release, err := m.effects.acquire(ctx, op.UID)
		if err != nil {
			return nil, err
		}
		current, err := m.store.CurrentActorOperation(ctx, op.UID)
		if err == nil && current != op {
			err = store.ErrOperationConflict
		}
		if err != nil {
			release()
			return nil, err
		}
		return release, nil
	})
}
