package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
	"brood.dev/go/brood/telegram"
)

type attachmentHub struct {
	workTestHub
	fetch func(string, int64, relay.SessionRequest)
}

func (h attachmentHub) CallSession(_ context.Context, uid string, gen int64, req relay.SessionRequest) (relay.SessionResponse, error) {
	h.fetch(uid, gen, req)
	return relay.SessionResponse{OK: true}, nil
}

// FEATURE: Вложения в личном чате.
// SPEC: Получатель забирает файл один раз, подпись не становится командой, Reply возвращается отправителю.
// IMPLEMENTATION: Локальный Bot API, настоящая привязка чата и два агента с разными токенами.
// RESULT: IMPLEMENTED — проверены оба направления, отзыв прав, лимит и потеря подтверждения.
// STATUS: DONE
func TestTelegramAttachments(t *testing.T) {
	ctx := t.Context()
	s, pve, pool, _, _, _ := cloneSetup(t)
	s.mux = http.NewServeMux()
	pve.wait = func(string) error { return nil }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	create := func(name string) store.Agent {
		role, err := s.store.BuiltInMasterRoleID(ctx)
		must(err)
		op := workloadOperation{server: s, context: ctx, userID: "owner", swarm: app.Swarm{ID: "swarm", ProjectID: "project"}, pool: pool, name: name, role: role, action: "create"}
		must(op.Apply())
		a, err := s.store.LookupAgent(ctx, "swarm", name)
		must(err)
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
		must(err)
		a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "start", "start")
		must(err)
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running")
		must(err)
		return a
	}
	a := create("first")
	other := create("other")
	const token = "123456789:dummy-token-0123456789abcdefghijklmno"
	now := time.Now()
	_, err := s.store.SetTelegramBot(ctx, "owner", token, "test_bot", "")
	must(err)
	_, err = s.store.IssueTelegramLinkCode(ctx, "owner", "0123456789abcdef", now, now.Add(time.Minute))
	must(err)
	_, err = s.store.ConfirmTelegramLink(ctx, store.TelegramLinkConfirmation{BotUsername: "test_bot", Code: "0123456789abcdef", ChatID: 42, TelegramUserID: 42, Now: now})
	must(err)
	_, chat, ok := s.liveTelegramLink(ctx, "owner")
	if !ok {
		t.Fatal("link")
	}
	must(s.store.SetTelegramActor(ctx, "owner", chat.session, a.UID))
	var sends, notifications atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path.Base(r.URL.Path) {
		case "sendMessage":
			if notifications.Add(1) > 1 {
				w.WriteHeader(503)
				return
			}
			io.WriteString(w, `{"ok":true,"result":{"message_id":18}}`)
		case "getFile":
			io.WriteString(w, `{"ok":true,"result":{"file_path":"files/blob"}}`)
		case "blob":
			io.WriteString(w, "data")
		case "sendDocument", "sendPhoto":
			sends.Add(1)
			field := "document"
			if path.Base(r.URL.Path) == "sendPhoto" {
				field = "photo"
			}
			f, _, err := r.FormFile(field)
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if string(b) == "unknown" {
				w.WriteHeader(503)
				io.WriteString(w, token)
				return
			}
			if r.FormValue("chat_id") != "42" || r.FormValue("caption") != "first: report" || !bytes.HasSuffix(b, []byte("data")) {
				t.Error("bad upload")
			}
			io.WriteString(w, `{"ok":true,"result":{"message_id":17}}`)
		default:
			t.Error("unexpected bot request")
		}
	}))
	defer api.Close()
	bots := &telegramBots{store: s.store, client: telegram.Config{BaseURL: api.URL}}
	s.telegramChannel = newTelegramChannel(s, bots)
	bots.channel = s.telegramChannel
	client, err := telegram.NewClient(token, bots.client)
	must(err)
	defer client.Close()
	p := telegramPoller{bots: bots, userID: "owner", botUsername: "test_bot", client: client}
	request := func(agent store.Agent, id, kind, data string) *httptest.ResponseRecorder {
		var b bytes.Buffer
		method, ct := "GET", ""
		if kind != "" {
			method = "POST"
			m := multipart.NewWriter(&b)
			must(m.WriteField("message", "report"))
			f, e := m.CreateFormFile(kind, "test.png")
			must(e)
			_, e = io.WriteString(f, data)
			must(e)
			must(m.Close())
			ct = m.FormDataContentType()
		}
		r := httptest.NewRequest(method, fmt.Sprintf("%s%s/%d", command.AttachmentPrefix, agent.UID, agent.Incarnation), &b)
		r.Header.Set("Authorization", "Bearer "+guestToken(s.provider.registry.relaySecret, agent.UID, agent.Incarnation))
		r.Header.Set("Content-Type", ct)
		if id != "" {
			r.Header.Set(command.TransferHeader, id)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	var file command.Attachment
	var body string
	s.provider.hub = attachmentHub{fetch: func(uid string, gen int64, req relay.SessionRequest) {
		if uid != a.UID || gen != a.Incarnation || req.Operation != command.AttachmentOperation || strings.Contains(string(req.Arguments), token) {
			t.Fatal("wrong transfer")
		}
		must(json.Unmarshal(req.Arguments, &file))
		if !file.Valid() || file.Size != 4 || file.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("data"))) {
			t.Fatal(file)
		}
		if request(other, file.ID, "", "").Code == 200 {
			t.Fatal("wrong recipient")
		}
		if w := request(a, file.ID, "", ""); w.Code != 200 || w.Body.String() != "data" {
			t.Fatal(w.Code, w.Body)
		}
		if request(a, file.ID, "", "").Code == 200 {
			t.Fatal("replay")
		}
	}}
	s.provider.deliverMessage = func(_ context.Context, uid string, _ int64, m relay.MessageRequest) (relay.MessageResponse, error) {
		if uid != a.UID {
			t.Fatal("wrong target")
		}
		body = m.Body
		return relay.MessageResponse{OK: true}, nil
	}
	msg := &telegram.Message{From: &telegram.User{ID: 42}, Chat: telegram.Chat{ID: 42, Type: "private"}, Document: &telegram.File{FileID: "doc", FileName: "../bad"}}
	p.handle(ctx, telegram.Update{Message: msg})
	if file.Name != "attachment" || !strings.Contains(body, file.Path()) {
		t.Errorf("captionless document: %q", body)
	}
	if w := request(a, "", "photo", "data"); w.Code != 400 {
		t.Errorf("non-photo: %d", w.Code)
	}
	for kind, data := range map[string]string{"file": "data", "photo": "\x89PNG\r\n\x1a\ndata"} {
		if w := request(a, "", kind, data); w.Code != 204 {
			t.Fatalf("%s: %d %s", kind, w.Code, w.Body)
		}
	}
	must(s.store.SetTelegramActor(ctx, "owner", chat.session, other.UID))
	msg.Document = nil
	msg.Photo = []telegram.File{{FileID: "photo"}}
	msg.Caption = "/restart"
	msg.ReplyToMessage = &telegram.Message{MessageID: 17}
	p.handle(ctx, telegram.Update{Message: msg})
	if file.Name != "photo.jpg" || !strings.Contains(body, file.Path()) || !strings.Contains(body, "/restart") || strings.HasPrefix(body, "/") {
		t.Error(body)
	}

	if w := request(a, "", "file", "unknown"); w.Code != 502 || strings.Contains(w.Body.String(), token) || sends.Load() != 3 {
		t.Fatal("uncertain upload", w.Code, sends.Load())
	}
	if w := request(a, "", "file", strings.Repeat("a", command.MaxAttachmentBytes+1)); w.Code != 400 {
		t.Fatal("oversize", w.Code)
	}
	stale := a
	stale.Incarnation++
	if w := request(stale, "", "file", "data"); w.Code != 401 {
		t.Fatal("stale", w.Code)
	}
	// FEATURE: уведомление в чате не переносит ответ на новое поколение.
	// SPEC: сохраняем точную версию и отказываем после сброса.
	s.artifactOrigin = "https://test.invalid"
	v, err := s.store.PublishArtifact(ctx, a.SwarmID, "draft", "text/plain", []byte("old"))
	must(err)
	args, _ := json.Marshal(sendArgs{To: "operator", Message: "review?", ArtifactVersionID: v.ID})
	if res := s.provider.handleActorCommand(ctx, a, command.Invocation{Name: "send", Arguments: args}); !res.OK {
		t.Fatal(res)
	}
	owner, err := s.store.GetUser(ctx, "owner")
	must(err)
	reply := func(id int64) {
		s.telegramChannel.receiveReply(ctx, chat, owner, &telegram.Message{MessageID: id}, telegramInput{text: "approved"})
	}
	body = ""
	reply(18)
	if !strings.Contains(body, v.ID) {
		t.Fatal(body)
	}
	if res := s.provider.handleActorCommand(ctx, a, command.Invocation{Name: "send", Arguments: json.RawMessage(`{"to":"operator","message":"next"}`)}); !res.OK || strings.Contains(res.Text, "notified") {
		t.Fatal(res)
	}
	messages, err := s.store.ListInbox(ctx, "owner", 0)
	must(err)
	if notifications.Load() < 2 || len(messages) != 2 || messages[0].Message != "next" || messages[1].ArtifactVersionID != v.ID {
		t.Fatal(messages)
	}
	role, err := s.store.GetAgentRole(ctx, a.Role)
	must(err)
	role.Permissions = []string{"agents"}
	must(s.store.UpdateAgentRole(ctx, role))
	if res := s.provider.swarmMessageRouter()(a.UID, a.Incarnation, relay.MessageRequest{From: a.Name, To: "operator", Body: "not allowed"}); res.OK || !strings.Contains(res.Verdict, "send:operator") {
		t.Fatal(res)
	}
	if w := request(a, "", "file", "data"); w.Code != 403 || sends.Load() != 3 {
		t.Fatal("role", w.Code, sends.Load())
	}
	reset, err := s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "reset", "reset")
	must(err)
	reset, err = s.store.ConfirmAgentStage(ctx, a.UID, reset.Revision, "reset", "stop", "stopped")
	must(err)
	reset, err = s.store.ConfirmAgentReset(ctx, a.UID, reset.Revision, "reset", "fresh")
	must(err)
	_, err = s.store.ConfirmAgentStage(ctx, a.UID, reset.Revision, "reset", "create", "running")
	must(err)
	body = ""
	reply(17)
	reply(18)
	if body != "" {
		t.Fatal("reply delivered to replacement", body)
	}
}
