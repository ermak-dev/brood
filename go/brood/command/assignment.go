package command

var assignmentNumber = func() Arg {
	a := integer("number", nil, 1, 2147483647)
	a.Required = true
	a.Positional = true
	return a
}()

var assignSpec = spec("assign", "Save a new assignment for a running agent and attempt one notification. Check assignments before retrying.", false, false, true,
	Arg{Name: "to", Type: "string", Positional: true, Required: true, MaxLength: 63}, Arg{Name: "subject", Type: "string", Positional: true, Required: true, MaxLength: 160}, Arg{Name: "body", Type: "string", MaxLength: 4096}, integer("parent", nil, 1, 2147483647))
var assignmentsSpec = spec("assignments", "Read this swarm's assignments, newest first. Use before with the last number to read the next page. Reports are claims, not approvals.", true, false, true, integer("before", nil, 1, 2147483647), Arg{Name: "active", Type: "boolean", Default: false})
var acceptSpec = spec("accept", "Start or resume your assignment.", false, false, true, assignmentNumber)
var blockSpec = spec("block", "Record what prevents progress and what is needed to continue.", false, false, true, assignmentNumber, Arg{Name: "reason", Type: "string", Required: true, Positional: true, MaxLength: 4096})
var reportSpec = spec("report", "Finish your assignment with a report and optional exact artifact version. Notify the sender separately.", false, false, true, assignmentNumber, Arg{Name: "result", Type: "string", Required: true, Positional: true, MaxLength: 4096}, Arg{Name: "artifact_version_id", Type: "string", MaxLength: 128})
var cancelSpec = spec("cancel", "Cancel an open assignment. This does not interrupt the agent's session.", false, false, false, assignmentNumber)
