//go:build linux

package ccmsg

// FEATURE: Подтверждение доставки по transcript сессии (#341).
// SPEC: Claude Code 2.1.310 шлёт квитанцию delivered только сообщению,
// принятому в свободную сессию (запись type=user с origin.msg_id). Сообщение,
// впитанное в идущий ход, остаётся в transcript только записью
// attachment queued_command с тем же origin.msg_id; квитанции для него нет.
// Обе записи доказывают приём сессией. Чужой msg_id, чужой отправитель и
// запись без msg_id доставкой не считаются; файл читается целиком, потому что
// за длинный ход transcript вырастает за пределы хвоста.
// IMPLEMENTATION: Построчный разбор transcript с свёркой msg_id и PID отправителя.
// RESULT: IMPLEMENTED — без модельных вызовов, на фикстурах формата 2.1.310.
// STATUS: DONE

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testSession = "b363512e-ccc9-4ee6-8355-c2e93d186d3e"
	testMessage = "c3c84e2e-5833-4c39-b640-8b68f41922a6"
)

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), testSession+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTranscriptAcceptsQueuedCommandAsDelivery(t *testing.T) {
	path := writeTranscript(t,
		`{"type":"queue-operation","operation":"enqueue","timestamp":"2026-12-06T09:25:47.425Z","content":"<cross-session-message"}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"обновись из origin","delivery_id":"94339420-290a-415a-aa05-67da05aaa976","commandMode":"prompt","origin":{"kind":"peer","from":"uds:/tmp/cc-socks/68032-35b1883f.sock","verifiedPeerPid":68032,"verifiedPeerProcStart":"328569915","msg_id":"`+testMessage+`","name":"operator:admin","fromMode":"bypass","body":"обновись из origin"}},"uuid":"4901cf25-3ac7-4518-b30d-f0d0e29dce72","timestamp":"2026-12-06T09:25:47.425Z","isMeta":true,"type":"attachment","sessionId":"`+testSession+`"}`,
		`{"type":"queue-operation","operation":"remove","timestamp":"2026-12-06T09:25:57.797Z","content":"<cross-session-message","reason":"absorbed_mid_turn","commandUuid":"cfdb2a80-917a-4165-aeb6-88291af1e9fd","deliveryId":"94339420-290a-415a-aa05-67da05aaa976","sessionId":"`+testSession+`"}`,
	)
	if !transcriptHasPeerMessage(path, testSession, testMessage, 68032) {
		t.Fatal("a message absorbed mid-turn is accepted by the session and must confirm delivery")
	}
}

func TestTranscriptAcceptsUserRecordAsDelivery(t *testing.T) {
	path := writeTranscript(t,
		`{"type":"user","isMeta":true,"uuid":"6d48ea85-a670-463e-83b9-2728becfb7f3","timestamp":"2026-12-06T09:25:32.396Z","origin":{"kind":"peer","from":"uds:/tmp/cc-socks/67944-f850936d.sock","verifiedPeerPid":67944,"verifiedPeerProcStart":"328568404","msg_id":"`+testMessage+`","name":"operator:admin","fromMode":"bypass","body":"Что у тебя в беклоге?"},"sessionId":"`+testSession+`"}`,
	)
	if !transcriptHasPeerMessage(path, testSession, testMessage, 67944) {
		t.Fatal("a message accepted as a user record must confirm delivery")
	}
}

func TestTranscriptRefusesEverythingElse(t *testing.T) {
	path := writeTranscript(t,
		`{"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"peer","verifiedPeerPid":68032,"msg_id":"`+testMessage+`"}},"sessionId":"`+testSession+`"}`,
		`{"type":"user","origin":{"kind":"peer","verifiedPeerPid":68032,"msg_id":"`+testMessage+`"},"sessionId":"`+testSession+`"}`,
	)
	for name, tc := range map[string]struct {
		session, message string
		sender           int
	}{
		"another message":  {testSession, "11111111-2222-4333-8444-555555555555", 68032},
		"another session":  {"11111111-2222-4333-8444-555555555555", testMessage, 68032},
		"another sender":   {testSession, testMessage, 68033},
		"malformed ids":    {"../" + testSession, testMessage, 68032},
		"non canonical id": {testSession, strings.ToUpper(testMessage), 68032},
	} {
		if transcriptHasPeerMessage(path, tc.session, tc.message, tc.sender) {
			t.Errorf("%s reported as delivered", name)
		}
	}
}

func TestTranscriptIgnoresRecordsWithoutPeerOrigin(t *testing.T) {
	path := writeTranscript(t,
		`{"type":"user","message":{"role":"user","content":"`+testMessage+`"},"sessionId":"`+testSession+`"}`,
		`{"type":"attachment","attachment":{"type":"prompt_snapshot","origin":{"msg_id":"`+testMessage+`"}},"sessionId":"`+testSession+`"}`,
		`{"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"peer","verifiedPeerPid":68032,"msg_id":"`+testMessage+`"},"body":"`+testMessage+`"},"sessionId":"other"}`,
	)
	if transcriptHasPeerMessage(path, testSession, testMessage, 68032) {
		t.Fatal("a message id merely mentioned in the transcript is not a delivery")
	}
}

func TestTranscriptReadsBeyondTheTail(t *testing.T) {
	// Сообщение записано в начале transcript; далее большой ход, который
	// выталкивает запись за пределы прежнего хвоста в 512 КиБ.
	lines := []string{`{"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"peer","verifiedPeerPid":68032,"msg_id":"` + testMessage + `"}},"sessionId":"` + testSession + `"}`}
	for i := 0; i < 700; i++ {
		lines = append(lines, `{"type":"assistant","message":{"content":[{"type":"text","text":"`+strings.Repeat("x", 1000)+`"}]},"sessionId":"`+testSession+`"}`)
	}
	path := writeTranscript(t, lines...)
	if !transcriptHasPeerMessage(path, testSession, testMessage, 68032) {
		t.Fatal("the message precedes the transcript tail; the whole file must be read")
	}
}

func TestTranscriptMissingFileIsNotADelivery(t *testing.T) {
	if transcriptHasPeerMessage(filepath.Join(t.TempDir(), "missing.jsonl"), testSession, testMessage, 68032) {
		t.Fatal("a missing transcript reported as delivered")
	}
}
