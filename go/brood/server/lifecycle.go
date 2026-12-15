package server

import "brood.dev/go/brood/store"

type lifecycleStep uint8

const (
	stepUncertain lifecycleStep = iota
	stepNothing
	stepWaitTask
	stepInspect
	stepConfirmAbsence
	stepStop
	stepConfirm
	stepConfirmStopAndDelete
	stepCleanupAbsent
	stepSaveStopped
	stepMissing
	stepReopenStop
	stepDelete
	stepRelease
	stepPrepareStart
	stepStart
	stepConfirmRunning
	stepReadiness
	stepUnsupported
)

// taskSucceeded относится только к сохранённому UPID. Пустое observed значит,
// что владение и состояние контейнера в этом проходе ещё не проверяли.
func nextLifecycle(a store.Agent, taskSucceeded bool, observed string) lifecycleStep {
	pending := unsubmittedStage(a)
	stage := a.Stage
	if stage == "done" {
		// Сохранённый UPID — доказательство, а не повод читать истёкшие логи.
		if a.Phase == "error" && (a.ErrorCode == store.CodeTaskFailed || a.ErrorCode == store.CodeCloneRefused) {
			return stepNothing
		}
		stage = a.Operation
		if stage == "reset" {
			stage = "create"
		}
	} else if pending == noSubmission {
		// Наблюдение не доказывает, что запрос с потерянным ответом завершён.
		if a.UPID == "" {
			return stepUncertain
		}
		if !taskSucceeded {
			return stepWaitTask
		}
		if stage == "delete" {
			return stepConfirmAbsence
		}
	}
	switch observed {
	case "":
		return stepInspect
	case "running", "stopped", "absent":
	default:
		return stepUncertain
	}
	switch stage {
	case "stop", "delete":
		if pending == submitDelete {
			switch observed {
			case "running":
				return stepReopenStop
			case "absent":
				return stepRelease
			default:
				return stepDelete
			}
		}
		return nextStop(a, pending, observed)
	case "create":
		if observed == "stopped" {
			return stepPrepareStart
		}
	case "start":
		if pending == submitStart {
			switch observed {
			case "stopped":
				return stepStart
			case "absent":
				return stepConfirm
			default:
				return stepConfirmRunning
			}
		}
		if observed == "running" {
			return stepReadiness
		}
	default:
		return stepUnsupported
	}
	return stepUncertain
}

// После остановки удаление и сброс продолжаются только при подтверждённом
// результате. Отсутствие контейнера закрывает обе стадии одной транзакцией.
func nextStop(a store.Agent, pending submission, observed string) lifecycleStep {
	if observed == "running" {
		if pending == submitStop {
			return stepStop
		}
		return stepUncertain
	}
	if a.Stage == "done" {
		if a.Phase == observed && a.Error == "" {
			return stepNothing
		}
		if observed == "absent" {
			return stepMissing
		}
		return stepSaveStopped
	}
	if a.Operation == "delete" || a.Operation == "reset" {
		if observed == "absent" {
			return stepCleanupAbsent
		}
		return stepConfirmStopAndDelete
	}
	return stepConfirm
}
