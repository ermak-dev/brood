package server

import "brood.dev/go/brood/store"

type submission uint8

const (
	noSubmission submission = iota
	submitStart
	submitStop
	submitDelete
)

// Отсутствие UPID не доказывает, что запрос не ушёл: ответ мог потеряться.
// Разрешаем продолжение только по сохранённому доказательству неотправки.
func unsubmittedStage(a store.Agent) submission {
	if a.UPID != "" {
		return noSubmission
	}
	switch a.Stage {
	case "start":
		// Явный start меняет stopped на provisioning до вызова Proxmox.
		if a.Operation == "start" && a.Desired == "running" && a.Phase == "stopped" {
			return submitStart
		}
	case "stop":
		// running сохраняется при отказе до отправки и при возврате из delete.
		// В старых записях stopping/deleting без метки исход неизвестен.
		if a.Phase == "running" || ((a.Phase == "stopping" || a.Phase == "deleting") && a.Unsent() == store.StopUnsent) {
			return submitStop
		}
	case "delete":
		if a.Phase == "stopped" && a.Unsent() == store.DeleteUnsent {
			return submitDelete
		}
	}
	return noSubmission
}
