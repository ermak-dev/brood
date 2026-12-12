package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"brood.dev/go/brood/clientapi"
)

func TestBuildRolloutReport(t *testing.T) {
	for _, tc := range []struct{ state, want string }{{"partial", "1 requested, 2 skipped, 3 unconfirmed"}, {"disabled", "disabled"}, {"interrupted", "interrupted"}, {"running", "stopped waiting"}, {"", "image test ready"}} {
		t.Run(tc.state, func(t *testing.T) {
			var im clientapi.Image
			if err := json.Unmarshal([]byte(`{"id":"test","state":"ready","rollout":{"state":"`+tc.state+`","requested":1,"skipped":2,"unconfirmed":3}}`), &im); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			c := command{out: &output, diagnostic: &output}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			err := c.waitImage(ctx, nil, "project", im)
			if tc.state == "running" {
				if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "rollout") {
					t.Fatal("ready ended polling before the rollout report", err)
				}
				return
			}
			if err != nil || !strings.Contains(output.String(), tc.want) || !strings.Contains(output.String(), "image test ready") {
				t.Fatal(output.String(), err)
			}
		})
	}
}
