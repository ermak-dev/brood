package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"brood.dev/go/brood/clientapi"
)

func (c *command) budget(ctx context.Context, args []string) error {
	flags := newFlags("budget")
	limit := flags.String("limit", "", "")
	asJSON := flags.Bool("json", false, "")
	rest, err := parseArgs(flags, args, 0)
	if err != nil {
		return err
	}
	if len(rest) != 1 || rest[0] == "" {
		return errors.New("specify a project: bro budget PROJECT [--limit TOKENS|unlimited] [--json]")
	}
	op, err := c.operator()
	if err != nil {
		return err
	}
	projects, err := op.client.ProjectsList(ctx)
	if err != nil {
		return err
	}
	project, err := defaultProject(projects, rest[0])
	if err != nil {
		return err
	}
	report, err := op.client.ProjectBudget(ctx, project.ID, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.out, report)
	}
	return writeBudget(c.out, report)
}

func writeBudget(w io.Writer, r clientapi.BudgetReport) error {
	limit := "unlimited"
	if r.Limit != nil {
		limit = *r.Limit
	}
	fmt.Fprintf(w, "%s: lifetime token budget %s (%s)\n", r.Project, limit, r.Status)
	if r.Status == "exhausted" {
		fmt.Fprintln(w, "New agents and assignments are blocked. Raise the limit to admit new work; existing work continues.")
	}
	if r.Unavailable > 0 {
		fmt.Fprintln(w, "Token counts are incomplete. Missing includes requests in progress or with usage unavailable.")
	}
	list := table{header: []string{"SCOPE", "AGENT", "REQUESTS", "MISSING", "INPUT", "OUTPUT", "CACHE READ", "CACHE WRITE", "TOKENS"}}
	add := func(u clientapi.GatewayUsage) {
		scope := u.Swarm
		if scope == "" {
			scope = r.Project
		}
		count := func(n int64) string {
			if u.Requests == u.Unavailable && u.Requests > 0 {
				return "unavailable"
			}
			return fmt.Sprint(n)
		}
		list.add(toneNone, scope, dash(u.Agent), fmt.Sprint(u.Requests), fmt.Sprint(u.Unavailable), count(u.Input), count(u.Output), count(u.CacheRead), count(u.CacheWrite), count(u.Tokens))
	}
	add(r.GatewayUsage)
	for _, u := range r.Swarms {
		add(u)
	}
	for _, u := range r.Agents {
		add(u)
	}
	return list.write(w)
}
