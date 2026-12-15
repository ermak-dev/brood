package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brood.dev/go/brood/clientapi"
)

// FEATURE: входящие в клиенте человека.
// SPEC: выбор роя не нужен, отвечаем по номеру сообщения, не по имени.
// IMPLEMENTATION: Команды человека ходят в HTTP API вне каталога гостя.
// RESULT: IMPLEMENTED — список, чтение и ответ без выбора роя.
// STATUS: DONE
func TestInboxCLI(t *testing.T) {
	const item = `{"id":7,"project":"example","swarm":"team","agent":"alice","message":"review?","artifact_url":"/artifacts/s/v"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/inbox":
			io.WriteString(w, "["+item+"]")
		case "POST /api/inbox/7/read":
			io.WriteString(w, item)
		case "POST /api/inbox/7/reply":
			data, _ := io.ReadAll(r.Body)
			if string(data) != `{"message":"looks good"}` && string(data) != `{"message":"--help"}` {
				t.Error(string(data))
			}
			io.WriteString(w, `{"outcome":"queued"}`)
		default:
			t.Error(r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client, err := clientapi.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c := command{out: &out, session: &operator{client: client}}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"inbox", "list"}, "example/team"},
		{[]string{"inbox", "read", "7"}, "/artifacts/s/v"},
		{[]string{"inbox", "reply", "7", "looks good"}, "queued"},
		{[]string{"inbox", "reply", "7", "--help"}, "reply queued"},
	} {
		out.Reset()
		if err := c.operatorCommand(t.Context(), tc.args); err != nil || !strings.Contains(out.String(), tc.want) {
			t.Fatal(tc.args, out.String(), err)
		}
	}
	if err := c.operatorCommand(t.Context(), []string{"inbox", "reply", "7", " "}); err == nil {
		t.Fatal("blank reply")
	}
}
