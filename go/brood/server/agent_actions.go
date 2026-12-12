package server

import "brood.dev/go/brood/store"

func unconfirmedClone(a store.Agent) bool {
	_, clone := store.ProjectImageFromURI(a.Template.URI)
	return clone && a.Stage == "create" && a.UPID == ""
}

// Известную задачу можно дождаться перед удалением. Отсутствие обычного
// создаваемого контейнера сервер отдельно проверяет в момент запроса.
func canSettleForDelete(a store.Agent) bool {
	if a.UPID == "" {
		return a.Stage == "create" && a.Operation == "create" && !unconfirmedClone(a)
	}
	return a.Stage != "delete" && a.Operation != "reset"
}

// Это подсказки для человека, не разрешения. Допуск повторно проверяет
// права, ревизию, владение и фактическое состояние контейнера.
func blockedActions(a store.Agent, p store.Pool) map[string]string {
	blocked := map[string]string{}
	phase := agentPhase(a)
	if phase != "running" {
		blocked["terminal"] = "terminal_not_running"
	}
	if phase != "stopped" && phase != "error" {
		blocked["start"] = "not_startable"
	}
	if phase != "running" && phase != "provisioning" {
		blocked["stop"] = "not_stoppable"
	}
	pending := unsubmittedStage(a)
	switch {
	case a.Desired == "deleted":
		blocked["start"], blocked["stop"], blocked["reset"] = "is_deleting", "is_deleting", "is_deleting"
		if a.Stage != "done" || a.Phase != "error" {
			blocked["delete"] = "is_deleting"
		}
	case pending == submitStart:
		blocked["start"] = "in_progress"
		delete(blocked, "stop")
	case a.Stage != "done":
		reason := "in_progress"
		if unconfirmedClone(a) {
			reason = "clone_unconfirmed"
		} else if pending == noSubmission && a.UPID == "" {
			reason = "outcome_unknown"
		}
		blocked["start"], blocked["stop"], blocked["reset"] = reason, reason, reason
		if pending != noSubmission || !canSettleForDelete(a) {
			blocked["delete"] = reason
		}
	}
	if p.State != "enabled" {
		for _, action := range []string{"start", "reset"} {
			if blocked[action] == "" {
				blocked[action] = "pool_unavailable"
			}
		}
	}
	return blocked
}
