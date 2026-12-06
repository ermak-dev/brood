package command

// originArg is optional and absent by default: the server then inherits the
// creating master's origin or the project repository. Validation is server-side.
var originArg = Arg{Name: "origin", Type: "string", Description: "SSH or HTTPS Git origin to clone into the new agent's empty workspace; defaults to the creating master's origin, then the project repository", MaxLength: 1024}

// roleArg names the role of the new agent by its name, as the roster shows it.
// Absent means the default role; a master may add another master.
var roleArg = Arg{Name: "role", Type: "string", Description: "Name of the agent role for the new agent, as the agents command shows it; defaults to the default role", MaxLength: 120}

var addSpec = spec("add", "Create an agent in the swarm, with the default role or the named one. The agent gets its own container, and origin is cloned into its workspace.", false, false, true, requiredText("name"), originArg, roleArg)
