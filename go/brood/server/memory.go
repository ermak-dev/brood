package server

import (
	"context"
	"encoding/json"
	"errors"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/store"
)

func (s *Server) executeMemory(ctx context.Context, swarm, source, actor string, inv command.Invocation) (command.Result, error) {
	var args struct {
		Name, Body, Method, Outcome, Evidence string
		Version, Base                         int
		Archived                              bool
	}
	if err := json.Unmarshal(inv.Arguments, &args); err != nil {
		return command.Result{}, command.Refuse(nil, "invalid note arguments; nothing changed, check the command help")
	}
	var data any
	var err error
	switch inv.Name {
	case "memory_list":
		data, err = s.store.ListMemory(ctx, swarm)
	case "memory_get":
		data, err = s.store.GetMemory(ctx, swarm, args.Name, args.Version)
	case "memory_put":
		data, err = s.store.PutMemory(ctx, swarm, store.MemoryEntry{MemoryHead: store.MemoryHead{Name: args.Name, Version: args.Base, Archived: args.Archived, Author: source + ": " + actor}, Body: args.Body})
	case "memory_check":
		data, err = s.store.CheckMemory(ctx, swarm, args.Name, args.Version, store.MemoryCheck{Source: source, Author: actor, Outcome: args.Outcome, Method: args.Method, Evidence: args.Evidence})
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return command.Result{}, command.Refuse(nil, "note version or active swarm not found; nothing changed, check the name and version")
	case errors.Is(err, store.ErrMemoryConflict), errors.Is(err, store.ErrMemoryInput), errors.Is(err, store.ErrMemoryLimit):
		return command.Result{}, command.Refuse(nil, err.Error())
	case err != nil:
		if inv.Name == "memory_put" || inv.Name == "memory_check" {
			return command.Result{Outcome: "unconfirmed"}, command.Refuse(nil, "memory write unconfirmed; read the note before retrying")
		}
		return command.Result{}, command.Refuse(nil, "swarm memory unavailable; retry the read")
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return command.Result{}, err
	}
	return command.Result{Text: "Swarm memory", Data: raw, Outcome: "completed"}, nil
}
