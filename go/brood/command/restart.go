package command

var restartSpec = spec("restart", "Restart the session and continue the last conversation, keeping the workspace.", false, false, true, requiredText("name"))

var freshSpec = spec("fresh", "Interrupt another agent's session and start a new conversation, keeping files and history. Use only after handoff; check agents first.", false, false, true, requiredText("name"))

// ReplacesSession reports whether a command starts a new session process.
func ReplacesSession(name string) bool { return name == "restart" || name == "fresh" }
