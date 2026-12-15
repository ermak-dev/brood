package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

func assignmentPermission(tool string) string {
	switch tool {
	case "assign":
		return "send:agents"
	case "assignments":
		return "memory_get"
	case "accept", "block", "report":
		return "agents"
	}
	return ""
}

func (s *Server) executeAssignment(ctx context.Context, swarm, userID string, from *store.Agent, inv command.Invocation) (command.Result, error) {
	var args struct {
		To, Subject, Body, Reason, Result string
		Artifact                          string `json:"artifact_version_id"`
		Parent, Number, Before            int
		Active                            bool
	}
	if json.Unmarshal(inv.Arguments, &args) != nil {
		return command.Result{}, command.Refuse(nil, "invalid assignment; nothing changed, check the command help")
	}
	var saved store.Assignment
	var data any
	var target store.Agent
	authorize := func(ctx context.Context) error {
		if from == nil {
			return s.authorizeSwarmManagerIntent(ctx, userID, swarm)
		}
		current, _, err := s.provider.authorizeCommandActor(ctx, *from)
		if err != nil {
			return err
		}
		if inv.Name == "assign" {
			if err := s.provider.authorizeGuestPermission(ctx, current, "add"); err != nil {
				return err
			}
		}
		return s.provider.authorizeGuestPermission(ctx, current, assignmentPermission(inv.Name))
	}
	if inv.Name == "assign" {
		if err := authorize(ctx); err != nil {
			return command.Result{}, command.Refuse(app.ErrNotAllowed, "assignment not authorized; nothing changed, check the swarm and role")
		}
		var err error
		target, err = s.store.LookupAgent(ctx, swarm, args.To)
		if err != nil || target.Phase != "running" || !app.MayDelegate(from, target) {
			return command.Result{}, command.Refuse(nil, "agent unavailable; nothing saved, choose a running peer from agents")
		}
		// Не удерживаем единственное соединение с базой во время опроса гостя.
		if work := s.provider.askAgentWork(ctx, target); work.Activity != workFree {
			return command.Result{}, command.Refusef(nil, "agent %q is %s; nothing saved, inspect agents and choose a free agent", target.Name, work.Activity)
		}
	}
	err := s.store.WithTx(ctx, func(ctx context.Context) error {
		if err := authorize(ctx); err != nil {
			return err
		}
		var err error
		switch inv.Name {
		case "assignments":
			data, err = s.store.Assignments(ctx, swarm, args.Before, args.Active)
			return err
		case "assign":
			var author string
			if from != nil {
				author = from.Name
			} else {
				u, err := s.store.GetUser(ctx, userID)
				if err != nil {
					return err
				}
				author = "operator:" + u.Username
			}
			saved, err = s.store.Assign(ctx, swarm, store.Assignment{Parent: args.Parent, Author: author, AgentUID: target.UID, Generation: target.Incarnation, Subject: args.Subject, Body: args.Body})
		case "cancel":
			saved, err = s.store.UpdateAssignment(ctx, swarm, from, args.Number, "cancelled", "", "")
		case "accept", "block", "report":
			if from == nil {
				return app.ErrNotAllowed
			}
			state, text := "working", ""
			if inv.Name == "block" {
				state, text = "blocked", args.Reason
			} else if inv.Name == "report" {
				state, text = "done", args.Result
			}
			saved, err = s.store.UpdateAssignment(ctx, swarm, from, args.Number, state, text, args.Artifact)
		default:
			return app.ErrNotAllowed
		}
		data = saved
		return err
	})
	switch {
	case errors.Is(err, store.ErrBudgetExceeded), errors.Is(err, store.ErrAssignmentText), errors.Is(err, store.ErrAssignmentConflict):
		return command.Result{}, command.Refuse(nil, err.Error())
	case errors.Is(err, store.ErrNotFound):
		return command.Result{}, command.Refuse(nil, "agent or artifact not found in this swarm; nothing saved, check the name and version")
	case errors.Is(err, app.ErrNotAllowed):
		return command.Result{}, command.Refuse(nil, "this caller cannot perform that assignment action; nothing changed, check the role and assignee")
	case err != nil:
		return command.Result{Outcome: "unconfirmed"}, command.Refuse(nil, "assignment status unconfirmed; read assignments before retrying")
	}
	raw, err := json.Marshal(data)
	if list, ok := data.([]store.Assignment); ok {
		for len(raw) > relay.MaxMessageBytes-1024 && len(list) > 1 {
			list = list[:len(list)-1]
			raw, err = json.Marshal(list)
		}
	}
	if err != nil {
		return command.Result{}, err
	}
	text := "Assignment saved."
	if inv.Name == "assignments" {
		text = "Swarm assignments"
	}
	if inv.Name == "assign" {
		// Запись уже зафиксирована. Сбой канала не должен провоцировать повторное поручение.
		resolve := func(ctx context.Context) (store.Agent, error) {
			a, err := s.store.GetAgent(ctx, target.UID)
			if err != nil || a.Incarnation != saved.Generation || a.Phase != "running" {
				return store.Agent{}, app.ErrNotFound
			}
			return a, nil
		}
		body := fmt.Sprintf("Assignment #%d: %s\n%s\nUse accept %d, block if needed, and report when done.", saved.Number, saved.Subject, saved.Body, saved.Number)
		if from == nil {
			body = operatorMessageBody(body)
		} else {
			body += " Send your findings to " + saved.Author + "."
		}
		notice, _, deliveryErr := s.deliverToActor(ctx, swarm, resolve, relay.MessageRequest{From: saved.Author, Body: body}, authorize)
		if deliveryErr != nil || notice.Outcome == "unconfirmed" || notice.Outcome == "unknown" || notice.Outcome == "rejected" {
			text += " Notification not confirmed; check with the agent, do not assign again."
		} else {
			text += " Notification: " + notice.Outcome + ". This is not a completion report."
		}
	}
	return command.Result{Text: text, Data: raw, Outcome: "completed"}, nil
}
