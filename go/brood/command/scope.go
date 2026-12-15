package command

// NeedsSwarm reports whether an operator command requires a selected swarm.
// This is a client preflight check, not a server authorization boundary.
func NeedsSwarm(name string) bool {
	switch name {
	case "assign", "assignments", "accept", "block", "report", "cancel", "agents", "send", "tail", "slash", "artifact_publish", "artifact_get", "memory_list", "memory_get", "memory_put", "memory_check", "add", "rm", "start", "stop", "restart", "fresh", "reset":
		return true
	default:
		return false
	}
}
