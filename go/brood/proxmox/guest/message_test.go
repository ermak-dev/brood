//go:build linux

package guest

// FEATURE: Доставка в сессию Claude только после границы UID 1000.
// SPEC: Фиксированный helper текущего immutable бинарника, очищенное окружение,
// без путей сокетов или команд в аргументах, bounded JSON на обеих сторонах.
// IMPLEMENTATION: Фиксированный UID-helper и консервативные вердикты.
// RESULT: IMPLEMENTED — receive path; живой root-to-UID запуск не проверен.
// STATUS: DONE

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/guest/ccmsg"
	"brood.dev/go/brood/proxmox/relay"
)

func TestDeliveryVerdictsNeverInferDelivery(t *testing.T) {
	for _, tc := range []struct {
		status  string
		idle    bool
		queued  bool
		wait    int
		ok      bool
		verdict string
	}{
		{"unconfirmed", false, false, 0, false, "submitted; delivery unconfirmed"},
		{"unconfirmed", true, false, 1, false, "submitted; delivery unconfirmed; idle confirmed"},
		{"delivered", false, false, 0, true, "delivered"},
		{"delivered", false, false, 1, true, "delivered; idle not confirmed"},
		{"held", false, false, 1, false, "held"},
		{"denied", false, false, 0, false, "denied"},
		{"unconfirmed", false, true, 0, false, "queued behind the running turn; the session reads it when the turn ends, do not send it again"},
		{"unconfirmed", true, true, 1, false, "queued behind the running turn; the session reads it when the turn ends, do not send it again; idle confirmed"},
	} {
		got := deliveryResponse(ccmsg.Delivery{Status: tc.status, Idle: tc.idle, Queued: tc.queued}, tc.wait)
		if got.OK != tc.ok || got.Verdict != tc.verdict || got.Queued != tc.queued {
			t.Fatalf("%#v: %#v", tc, got)
		}
	}
}

func TestMessageHelperSpec(t *testing.T) {
	s := messageHelperSpec()
	if s.Executable != "/proc/self/exe" || s.UID != 1000 || s.GID != 1000 || s.Dir != "/workspace/project" || !reflect.DeepEqual(s.Args, []string{"--brood-guest-message"}) {
		t.Fatalf("unsafe helper: %#v", s)
	}
	for _, env := range s.Env {
		if strings.Contains(env, "BROOD_GUEST_") || strings.Contains(env, "TOKEN=") {
			t.Fatal("root secret in helper environment")
		}
	}
	wantEnv := []string{"HOME=/workspace/home", "PWD=/workspace/project", "USER=claude", "LOGNAME=claude", "PATH=/usr/local/bin:/usr/bin:/bin", "GOMAXPROCS=4"}
	if !reflect.DeepEqual(s.Env, wantEnv) {
		t.Fatal("helper environment contains settings beyond its fixed minimum")
	}
}

func TestMessageHelperInputValidation(t *testing.T) {
	for _, input := range []string{"", `{}`, `{"to":"a","from":"b","body":"c","waitSec":301}`, `{"to":"a","from":"b","body":"c","path":"/root/service.sock"}`, `{"to":"a","from":"b","body":"c"} {}`, strings.Repeat("x", relay.MaxMessageBytes+1)} {
		if _, err := ReadDeliveryRequest(strings.NewReader(input)); err == nil {
			t.Fatalf("invalid input accepted: %.100s", input)
		}
	}
	req := relay.MessageRequest{To: "worker", From: "lead", Body: "hello"}
	data, _ := json.Marshal(req)
	got, err := ReadDeliveryRequest(strings.NewReader(string(data)))
	if err != nil || got != req {
		t.Fatalf("request: %#v %v", got, err)
	}
}

func TestReceiveMessagePrivilegeGate(t *testing.T) {
	if os.Getuid() == 1000 && os.Geteuid() == 1000 && os.Getgid() == 1000 && os.Getegid() == 1000 {
		t.Skip("requires an identity other than the actor")
	}
	if got := ReceiveMessage(context.Background(), relay.MessageRequest{To: "worker", From: "lead", Body: "hello"}); got.OK || !got.NotSent || got.Verdict != "message helper requires UID and GID 1000" {
		t.Fatalf("privilege gate: %#v", got)
	}
}

func TestDeliverMessageRequiresRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root supervisor only")
	}
	got := DeliverMessage(context.Background(), relay.MessageRequest{To: "a", From: "b", Body: "c"})
	if got.OK || !got.NotSent || got.Verdict != "message delivery requires guest supervisor" {
		t.Fatalf("root gate: %#v", got)
	}
}

// TestReceiveMessageClassifiesRefusals — отказ helper-а до записи в сессию
// (личность, нет единственной живой сессии, нет ключа peer, Exchange отказал
// до записи) помечен NotSent: сервер повторит доставку (#244). Ошибка
// Exchange после записи и неподтверждённая запись — неизвестный исход без
// NotSent. Шаги после отказа не выполняются. Неподтверждённая запись в
// занятую сессию — queued (#341): Claude Code читает её в конце хода, квитанции
// не шлёт; в свободную сессию — по-прежнему unconfirmed. delivered и отказы
// состояние сессии не спрашивают.
func TestReceiveMessageClassifiesRefusals(t *testing.T) {
	session := ccmsg.Session{SocketPath: "/workspace/home/.claude/sessions/42.sock"}
	type step struct {
		identity, session, token error
		exchange                 ccmsg.Delivery
		exchangeErr              error
		busy                     bool
	}
	for _, tc := range []struct {
		name    string
		step    step
		calls   string
		ok      bool
		notSent bool
		queued  bool
		verdict string
	}{
		{"identity", step{identity: errors.New("message helper has unexpected supplementary groups")}, "i", false, true, false, "message helper has unexpected supplementary groups"},
		{"no live session", step{session: errors.New("no live session")}, "is", false, true, false, "no unique live Claude session for this project"},
		{"no peer key", step{token: errors.New("missing key")}, "ist", false, true, false, "Claude session peer key unavailable"},
		{"exchange before the write", step{exchangeErr: fmt.Errorf("session inbox unavailable: %w", ccmsg.ErrNotSent)}, "iste", false, true, false, "Claude session message was not sent"},
		{"exchange after the write", step{exchangeErr: context.DeadlineExceeded}, "iste", false, false, false, "Claude session message exchange failed"},
		{"unconfirmed", step{exchange: ccmsg.Delivery{Status: "unconfirmed"}}, "isteb", false, false, false, "submitted; delivery unconfirmed"},
		{"queued behind a running turn", step{exchange: ccmsg.Delivery{Status: "unconfirmed"}, busy: true}, "isteb", false, false, true, "queued behind the running turn; the session reads it when the turn ends, do not send it again"},
		{"held", step{exchange: ccmsg.Delivery{Status: "held"}}, "iste", false, false, false, "held"},
		{"delivered", step{exchange: ccmsg.Delivery{Status: "delivered"}}, "iste", true, false, false, "delivered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := ""
			r := messageReceiver{
				identity: func() error { calls += "i"; return tc.step.identity },
				session: func(context.Context) (ccmsg.Session, error) {
					calls += "s"
					return session, tc.step.session
				},
				token: func(socket string) (string, error) {
					calls += "t"
					if socket != session.SocketPath {
						t.Errorf("token for %q", socket)
					}
					return "peer-key", tc.step.token
				},
				exchange: func(_ context.Context, socket, token, from, body string, waitSec int, receiptWait time.Duration) (ccmsg.Delivery, error) {
					calls += "e"
					if socket != session.SocketPath || token != "peer-key" || from != "swarm:s1" || body != "Step 1" || waitSec != 0 || receiptWait != command.ReceiptWait {
						t.Errorf("exchange: %q %q %q %q %d %v", socket, token, from, body, waitSec, receiptWait)
					}
					return tc.step.exchange, tc.step.exchangeErr
				},
				busy: func(context.Context) bool {
					calls += "b"
					return tc.step.busy
				},
			}
			got := r.receive(context.Background(), relay.MessageRequest{To: "worker", From: "swarm:s1", Body: "Step 1"})
			if calls != tc.calls || got.OK != tc.ok || got.NotSent != tc.notSent || got.Queued != tc.queued || got.Verdict != tc.verdict {
				t.Fatalf("calls %q, response %#v", calls, got)
			}
		})
	}
}

// TestDeliveryBudgetsNest — пределы доставки вложены (#260): Exchange
// (запись и ожидание квитанции или простоя) кончается раньше, чем
// supervisor убьёт helper, а helper — раньше, чем relay гостя закроет
// канал. Иначе ожидание квитанции превратилось бы в обрыв канала, и
// вердикт unconfirmed не дошёл бы до сервера. Без ожидания простоя гость
// ждёт квитанцию ReceiptWait, с ним — прежние waitSec.
func TestDeliveryBudgetsNest(t *testing.T) {
	if command.ReplyWait(0) != command.ReceiptWait || command.ReplyWait(60) != time.Minute {
		t.Fatalf("reply wait: %v, %v", command.ReplyWait(0), command.ReplyWait(60))
	}
	for _, wait := range []int{0, 1, 60, 300} {
		exchange := command.ReplyWait(wait) + ccmsg.WriteTimeout
		helper := helperTimeout(wait)
		channel := command.CallTimeout(wait)
		if exchange >= helper || helper >= channel {
			t.Errorf("wait %d: exchange %v, helper %v, channel %v", wait, exchange, helper, channel)
		}
	}
}
