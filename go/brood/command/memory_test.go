package command

import "testing"

// FEATURE: общий контракт памяти для клиента и агентов.
// SPEC: нельзя подделать источник проверки или пропустить базовую версию.
func TestMemoryCatalog(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		valid      bool
	}{
		{"memory_list", `{}`, true}, {"memory_get", `{"name":"goal"}`, true},
		{"memory_put", `{"name":"goal","body":"hello","base":0}`, true},
		{"memory_put", `{"name":"goal","body":"hello"}`, false},
		{"memory_check", `{"name":"goal","version":1,"method":"read","outcome":"verified","evidence":"report"}`, true},
		{"memory_check", `{"name":"goal","version":1,"method":"read","outcome":"verified","evidence":"report","source":"operator"}`, false},
	} {
		_, err := ParseTool(tc.name, []byte(tc.args))
		if (err == nil) != tc.valid || !NeedsSwarm(tc.name) {
			t.Errorf("%s %s: %v", tc.name, tc.args, err)
		}
	}
	if _, err := ParseCLI([]string{"memory", "put", "goal", "--base", "0", "--body", "hello"}); err != nil {
		t.Fatal(err)
	}
}
