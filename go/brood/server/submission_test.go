package server

import (
	"context"
	"testing"

	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/store"
)

func TestUnsubmittedStage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent store.Agent
		want  submission
	}{
		{"explicit start before dispatch", store.Agent{Operation: "start", Stage: "start", Phase: "stopped", Desired: "running"}, submitStart},
		{"start response lost", store.Agent{Operation: "start", Stage: "start", Phase: "provisioning", Desired: "running"}, noSubmission},
		{"reset start is not explicit", store.Agent{Operation: "reset", Stage: "start", Phase: "stopped", Desired: "running"}, noSubmission},
		{"cancelled start", store.Agent{Operation: "start", Stage: "start", Phase: "stopped", Desired: "stopped"}, noSubmission},
		{"stop refused before dispatch", store.Agent{Stage: "stop", Phase: "running", Error: "cannot inspect"}, submitStop},
		{"stop with diagnostic", store.Agent{Stage: "stop", Phase: "stopping", Unsent: true, Error: "cannot inspect"}, submitStop},
		{"reset before stop", store.Agent{Operation: "reset", Stage: "stop", Phase: "deleting", Unsent: true}, submitStop},
		{"old unmarked stop", store.Agent{Stage: "stop", Phase: "stopping"}, noSubmission},
		{"confirmed stop awaiting delete", store.Agent{Stage: "delete", Phase: "stopped", Unsent: true}, submitDelete},
		{"old unmarked delete", store.Agent{Stage: "delete", Phase: "stopped"}, noSubmission},
		{"diagnostic cannot authorize delete", store.Agent{Stage: "delete", Phase: "stopped", Error: "delete not requested"}, noSubmission},
		{"unknown create", store.Agent{Stage: "create", Phase: "provisioning"}, noSubmission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := unsubmittedStage(tc.agent); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			bound := tc.agent
			bound.UPID = "UPID:existing-task"
			if got := unsubmittedStage(bound); got != noSubmission {
				t.Fatalf("would resubmit %v with a bound task", got)
			}
		})
	}
}

// Функция: выбор следующего шага без обращения к базе и Proxmox.
// Требование: наблюдение не заменяет ответ задачи или доказательство неотправки.
// Реализация: отделили выбор шага от проверок владения, записи и ожидания.
// Результат: готово, потерянный ответ не разрешает повтор ни на одной стадии.
func TestNextLifecycle(t *testing.T) {
	stop := store.Agent{Operation: "stop", Stage: "stop", Phase: "stopping", Unsent: true}
	reset := stop
	reset.Operation = "reset"
	del := store.Agent{Operation: "delete", Stage: "delete", Phase: "stopped", Unsent: true}
	start := store.Agent{Operation: "start", Stage: "start", Phase: "stopped", Desired: "running"}
	for _, tc := range []struct {
		name     string
		a        store.Agent
		observed string
		want     lifecycleStep
	}{
		{"inspect before stop", stop, "", stepInspect},
		{"stop once", stop, "running", stepStop},
		{"already stopped", stop, "stopped", stepConfirm},
		{"lost container", stop, "absent", stepConfirm},
		{"reset absent", reset, "absent", stepCleanupAbsent},
		{"reset stopped", reset, "stopped", stepConfirmStopAndDelete},
		{"reopen stop", del, "running", stepReopenStop},
		{"delete stopped", del, "stopped", stepDelete},
		{"delete absent", del, "absent", stepRelease},
		{"resume start", start, "stopped", stepStart},
		{"external start", start, "running", stepConfirmRunning},
		{"start absent", start, "absent", stepConfirm},
		{"unknown state", del, "paused", stepUncertain},
		{"stable stop", store.Agent{Operation: "stop", Stage: "done", Phase: "stopped", UPID: "old"}, "stopped", stepNothing},
		{"stop disappeared", store.Agent{Operation: "stop", Stage: "done", Phase: "stopped"}, "absent", stepMissing},
		{"repair diagnostic", store.Agent{Operation: "stop", Stage: "done", Phase: "error"}, "stopped", stepSaveStopped},
		{"resume reset", store.Agent{Operation: "reset", Stage: "done"}, "stopped", stepPrepareStart},
		{"failed task", store.Agent{Stage: "done", Phase: "error", ErrorCode: store.CodeTaskFailed}, "", stepNothing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextLifecycle(tc.a, false, tc.observed); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		stage, observed string
		want            lifecycleStep
	}{
		{"stop", "running", stepUncertain},
		{"stop", "stopped", stepConfirm},
		{"delete", "", stepConfirmAbsence},
		{"create", "stopped", stepPrepareStart},
		{"create", "running", stepUncertain},
		{"start", "running", stepReadiness},
		{"start", "stopped", stepUncertain},
	} {
		a := store.Agent{Operation: tc.stage, Stage: tc.stage, Phase: "error"}
		for _, state := range []string{"", "running", "stopped", "absent"} {
			if got := nextLifecycle(a, false, state); got != stepUncertain {
				t.Fatalf("lost %s response, %q: %v", a.Stage, state, got)
			}
		}
		a.UPID = "bound"
		if got := nextLifecycle(a, false, tc.observed); got != stepWaitTask {
			t.Fatalf("%s skipped wait: %v", a.Stage, got)
		}
		if got := nextLifecycle(a, true, tc.observed); got != tc.want {
			t.Fatalf("%+v: %v", tc, got)
		}
	}
}

type lostStopPVE struct{ rolloutTestPVE }

func (p *lostStopPVE) Stop(_ context.Context, ref proxmox.OwnedCT) (string, error) {
	p.stops = append(p.stops, ref)
	return "", proxmox.ErrUncertain
}

// Потеря ответа Stop переживает перезапуск, не разрешая повторную запись.
func TestLostStopAcrossRestart(t *testing.T) {
	ctx := t.Context()
	s, _, pool, _, restart, _ := cloneSetup(t)
	a, err := s.store.ReserveAgent(ctx, store.Agent{UID: "one", Name: "one", CTID: 101, SwarmID: "swarm", PoolUID: pool.UID, OwnerNonce: "nonce", OperationID: "create", Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "stop", "stop")
	if err != nil {
		t.Fatal(err)
	}
	p := &lostStopPVE{}
	for range 2 {
		restart()
		s.provider.clients[pool.UID] = p
		s.provider.reconcilePass(ctx, a)
		a, err = s.store.GetAgent(ctx, a.UID)
		if err != nil || a.Stage != "stop" || a.Unsent || a.UPID != "" || a.ErrorCode != "uncertain" || len(p.stops) != 1 || p.stops[0] != ownedCT(a) {
			t.Fatalf("stage=%s unsent=%v task=%q code=%q stops=%v err=%v", a.Stage, a.Unsent, a.UPID, a.ErrorCode, p.stops, err)
		}
	}
}
