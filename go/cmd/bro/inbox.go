package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

func (c *command) inbox(ctx context.Context, args []string) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	usage := errors.New("expected inbox list [--before ID], read ID or reply ID MESSAGE; see bro inbox --help")
	action := args[0]
	asJSON := action != "reply" && args[len(args)-1] == "--json"
	if asJSON {
		args = args[:len(args)-1]
	}
	var number string
	switch {
	case action == "list" && len(args) == 1:
	case action == "list" && len(args) == 3 && args[1] == "--before":
		number = args[2]
	case action == "read" && len(args) == 2, action == "reply" && len(args) == 3 && strings.TrimSpace(args[2]) != "":
		number = args[1]
	default:
		return usage
	}
	var id int64
	if len(args) > 1 {
		var err error
		id, err = strconv.ParseInt(number, 10, 64)
		if err != nil || id <= 0 {
			return usage
		}
	}
	op, err := c.operator()
	if err != nil {
		return err
	}
	switch action {
	case "list":
		items, err := op.client.Inbox(ctx, id)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(c.out, items)
		}
		if len(items) == 0 {
			fmt.Fprintln(c.out, "no messages")
			return nil
		}
		list := table{header: []string{"ID", "STATE", "SWARM", "AGENT", "MESSAGE"}}
		for _, item := range items {
			state := "unread"
			if item.Read {
				state = "read"
			}
			list.add(toneNone, strconv.FormatInt(item.ID, 10), state, item.Project+"/"+item.Swarm, item.Agent, strconv.Quote(item.Message))
		}
		return list.write(c.out)
	case "read":
		item, err := op.client.ReadInbox(ctx, id)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(c.out, item)
		}
		text := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return '�'
			}
			return r
		}, item.Message)
		fmt.Fprintf(c.out, "%s/%s · %s · %s\n%s\n", item.Project, item.Swarm, item.Agent, item.CreatedAt, text)
		if item.ArtifactURL != "" {
			fmt.Fprintln(c.out, item.ArtifactURL)
		}
	case "reply":
		outcome, err := op.client.ReplyInbox(ctx, id, args[2])
		if err != nil {
			return err
		}
		if outcome == "queued" {
			fmt.Fprintln(c.out, "reply queued; do not resend")
		} else {
			fmt.Fprintln(c.out, "reply delivered")
		}
	}
	return nil
}
