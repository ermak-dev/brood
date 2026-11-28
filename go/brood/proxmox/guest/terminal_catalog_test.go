//go:build linux

package guest

import (
	"context"
	"fmt"
	"testing"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/guest/sessionctl"
	"brood.dev/go/brood/proxmox/relay"
)

func TestTerminalReadWaitsForChangedSnapshot(t *testing.T) {
	f := terminalFixtureNew(t)
	original := f.c.step
	reads := 0
	f.c.step = func(ctx context.Context, step sessionctl.TerminalStep) relay.SessionResponse {
		if step.Action == "read" {
			reads++
			if reads >= 3 {
				f.output = "updated"
			}
		}
		return original(ctx, step)
	}
	opened := terminalPage(t, terminalCall(f.c, "operator", `{"action":"open"}`))
	first := terminalPage(t, terminalCall(f.c, "operator", fmt.Sprintf(`{"action":"read","tid":%q,"seq":1}`, opened.TID)))
	second := terminalPage(t, terminalCall(f.c, "operator", fmt.Sprintf(`{"action":"read","tid":%q,"seq":2,"cursor":%q,"wait":1}`, opened.TID, first.Cursor)))
	if second.Output != "updated" || !second.Reset {
		t.Fatalf("read wait did not observe change: %+v", second)
	}
}

func TestTerminalIsPrivateSessionOperation(t *testing.T) {
	if _, ok := command.Lookup("session_terminal"); ok {
		t.Fatal("private session operation advertised in the command catalog")
	}
}
