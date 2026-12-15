//go:build linux

package guest

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
)

func TestMCPToolsUseOnlySwarmBroker(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"send","arguments":{"to":"peer","message":"hello","wait_seconds":2},"_meta":{"progressToken":"fixture-progress"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"agents","arguments":{}}}
`
	var out bytes.Buffer
	var calls []relay.SwarmRequest
	err := ServeMCP(context.Background(), strings.NewReader(input), &out, func(_ context.Context, req relay.SwarmRequest) relay.SwarmResponse {
		calls = append(calls, req)
		if req.Tool == command.GuestToolList {
			return relay.SwarmResponse{OK: true, Data: json.RawMessage(`["send","add","agents"]`)}
		}
		return relay.SwarmResponse{OK: true, Text: "submitted; delivery unconfirmed"}
	})
	if err != nil {
		t.Fatal(err)
	}
	var responses []map[string]any
	dec := json.NewDecoder(&out)
	for dec.More() {
		var response map[string]any
		if err := dec.Decode(&response); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, response)
	}
	if len(responses) != 4 || len(calls) != 3 || calls[0].Tool != command.GuestToolList {
		t.Fatalf("responses=%d calls=%v", len(responses), calls)
	}
	init := responses[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" {
		t.Fatalf("initialize: %v", init)
	}
	tools := responses[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 3 {
		t.Fatalf("tools: %v", tools)
	}
	var add map[string]any
	for i, name := range []string{"agents", "send", "add"} {
		tool := tools[i].(map[string]any)
		if name == "add" {
			add = tool
		}
		if tool["name"] != name {
			t.Fatalf("tool %d: %v", i, tool)
		}
		if tool["inputSchema"].(map[string]any)["additionalProperties"] != false {
			t.Fatalf("open schema: %v", tool)
		}
	}
	schema := add["inputSchema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	if len(properties) != 5 || properties["model"].(map[string]any)["type"] != "string" ||
		properties["no_secrets"].(map[string]any)["type"] != "boolean" || properties["name"] == nil || properties["origin"] == nil || properties["role"] == nil || len(schema["required"].([]any)) != 1 || schema["required"].([]any)[0] != "name" || add["annotations"].(map[string]any)["readOnlyHint"] != false {
		t.Fatalf("add schema: %v", add)
	}
	if calls[1].Tool != "send" || !strings.Contains(string(calls[1].Arguments), `"to":"peer"`) || !strings.Contains(string(calls[1].Arguments), `"wait_seconds":2`) || calls[2].Tool != "agents" {
		t.Fatalf("calls: %v", calls)
	}
}

func TestMCPAddContract(t *testing.T) {
	for _, tc := range []struct {
		args  string
		valid bool
	}{
		{`{"name":"peer-1"}`, true},
		{`{"name":"a"}`, true},
		{`{"name":"` + strings.Repeat("a", 63) + `"}`, true},
		{`{}`, false}, {`{"name":""}`, false},
		{`{"name":"Peer"}`, true}, // Синтаксис имени проверяет сервер, не транспорт.
		{`{"name":"peer","to":"other"}`, false},
		{`{"name":"peer","message":""}`, false},
		{`{"name":"peer","wait_seconds":0}`, false},
		{`{"name":"peer","from":"master"}`, false},
		{`{"name":"peer","actor_uid":"master"}`, false},
		{`{"name":"peer","generation":1}`, false},
		{`{"name":"peer","pool":"other"}`, false},
		{`{"name":"peer","token":"secret"}`, false},
		{`{"name":"peer","role":"master"}`, true}, // Роль называет вызывающий (#342).
		{`{"name":"peer","model":"chosen"}`, true},
		{`{"name":"peer","model":true}`, false},
		{`{"name":"peer","no_secrets":true}`, true},
		{`{"name":"peer","no_secrets":"yes"}`, false},
		{`{"name":"peer","roles":[]}`, false},
	} {
		t.Run(tc.args, func(t *testing.T) {
			input := `{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
				`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
				`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"add","arguments":` + tc.args + `}}` + "\n"
			var out bytes.Buffer
			calls := 0
			err := ServeMCP(context.Background(), strings.NewReader(input), &out, func(ctx context.Context, req relay.SwarmRequest) relay.SwarmResponse {
				calls++
				var args struct {
					Name string `json:"name"`
				}
				_ = json.Unmarshal([]byte(tc.args), &args)
				if req.Tool != "add" || !strings.Contains(string(req.Arguments), strconv.Quote(args.Name)) {
					t.Fatalf("request: %+v", req)
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing bounded deadline")
				}
				return relay.SwarmResponse{Text: "the assigned role cannot create peers"}
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.valid && (calls != 1 || !strings.Contains(out.String(), `"isError":true`) || !strings.Contains(out.String(), "assigned role cannot create peers")) {
				t.Fatalf("calls=%d output=%s", calls, &out)
			}
			if !tc.valid && (calls != 0 || !strings.Contains(out.String(), `"code":-32602`)) {
				t.Fatalf("calls=%d output=%s", calls, &out)
			}
		})
	}
}

func TestMCPBroodInstructions(t *testing.T) {
	var out bytes.Buffer
	if err := ServeMCP(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n"), &out, nil); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result struct {
			ServerInfo   struct{ Name string }
			Instructions string
		}
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Result.ServerInfo.Name != "brood" {
		t.Fatalf("serverInfo: %+v", response)
	}
	for _, text := range []string{"brood", "agents", "role", "permitted targets", "send", "to=operator", "unconfirmed"} {
		if !strings.Contains(response.Result.Instructions, text) {
			t.Errorf("instructions missing %q: %s", text, response.Result.Instructions)
		}
	}
}

func TestMCPRejectsUninitializedUnknownAndSpoofedArguments(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}
{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"future"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"send","arguments":{"to":"peer","message":"hello","from":"other-actor"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"exec","arguments":{}}}
`
	var out bytes.Buffer
	err := ServeMCP(context.Background(), strings.NewReader(input), &out, func(context.Context, relay.SwarmRequest) relay.SwarmResponse {
		t.Fatal("invalid tool reached broker")
		return relay.SwarmResponse{}
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), `"error"`) != 3 || !strings.Contains(out.String(), `"protocolVersion":"2025-03-26"`) {
		t.Fatalf("responses: %s", out.String())
	}
}

// FEATURE: Локальная обработка вложений гостевого MCP.
// SPEC: Путь файла не попадает в обычную команду брокера даже при отказе.
// RESULT: IMPLEMENTED — путь обрабатывается в госте до обращения к брокеру.
// STATUS: DONE
func TestMCPAttachmentStaysLocal(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"send","arguments":{"to":"operator","message":"hello","file":"/dev/null"}}}
`
	var out bytes.Buffer
	err := ServeMCP(t.Context(), strings.NewReader(input), &out, func(_ context.Context, req relay.SwarmRequest) relay.SwarmResponse {
		if req.Tool != command.GuestToolList {
			t.Errorf("unexpected broker call: %s", req.Tool)
		}
		return relay.SwarmResponse{OK: true, Data: json.RawMessage(`["send"]`)}
	})
	if err != nil || !strings.Contains(out.String(), "attachment not sent") || strings.Contains(out.String(), "/dev/null") {
		t.Fatalf("%v: %s", err, out.String())
	}
}

func TestQueuedLegacyReceipt(t *testing.T) {
	e := relayExecutor{call: func(context.Context, relay.SwarmRequest) relay.SwarmResponse {
		return relay.SwarmResponse{Text: "in queue", Outcome: "queued"}
	}}
	result, err := e.Execute(t.Context(), command.Invocation{Name: "send", Arguments: json.RawMessage(`{"to":"agent","message":"hello"}`)})
	if err != nil || result.Outcome != "queued" {
		t.Fatal(result, err)
	}
}
