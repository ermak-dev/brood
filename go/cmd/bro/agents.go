// Команды человека над агентами роя: список, создание и жизненный цикл.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	"brood.dev/go/brood/clientapi"
	catalog "brood.dev/go/brood/command"
)

// Сервер меняет фазу агента за секунды: чаще опрашивать незачем.
const agentPollInterval = 2 * time.Second

// agentRow — строка списка агентов: состав роя из каталога и размещение.
type agentRow struct {
	BlockedActions map[string]string `json:"blocked_actions,omitempty"`
	NoSecrets      bool              `json:"no_secrets,omitempty"`

	Name    string `json:"name"`
	Swarm   string `json:"swarm,omitempty"`
	Role    string `json:"role"`
	State   string `json:"state"`
	Pool    string `json:"pool"`
	CTID    int64  `json:"ctid"`
	Created string `json:"created_at"`
	Note    string `json:"note,omitempty"`
	work
}

// work — что делает работающий агент и что лежит в его клоне. Activity —
// вердикт: free, busy, idle, needs_action, waiting, error, offline, unknown.
type work struct {
	Assignment  string `json:"assignment,omitempty"`
	Session     string `json:"session,omitempty"`
	Workspace   string `json:"workspace,omitempty"`
	Activity    string `json:"activity,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Uncommitted *int   `json:"uncommitted,omitempty"`
	Unpushed    *int   `json:"unpushed,omitempty"`
	Model       string `json:"model,omitempty"`
	ReleaseID   string `json:"release_id,omitempty"`
}

// member — агент в ответе инструмента agents.
type member struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	State string `json:"state"`
	work
}

// roster — состав текущего роя по каталогу: то же, что видят агенты и MCP.
func (c *command) roster(ctx context.Context) ([]member, error) {
	result, err := c.invoke(ctx, "agents", map[string]any{})
	if err != nil {
		return nil, err
	}
	var data struct {
		Agents []member `json:"agents"`
	}
	if err := json.Unmarshal(result.Data, &data); err != nil {
		return nil, errors.New("the server answered agents with unexpected data")
	}
	return data.Agents, nil
}

// role называет роль словом bro: рядовой агент — agent.
func role(value string) string {
	if value == "" {
		return "agent"
	}
	return value
}

func note(agent clientapi.Agent) string {
	if agent.Phase != "error" {
		return ""
	}
	if agent.Error != "" {
		return agent.Error
	}
	return agent.ErrorCode
}

func placement(a clientapi.Agent) agentRow {
	return agentRow{Name: a.Name, Role: role(a.Role), State: a.Phase, Pool: a.Pool, CTID: a.CTID, Created: a.CreatedAt, BlockedActions: a.BlockedActions, Note: note(a), NoSecrets: a.NoSecrets}
}

// swarmRows соединяет состав роя с размещением его агентов.
func (c *command) swarmRows(ctx context.Context, op *operator, swarm clientapi.Swarm) ([]agentRow, error) {
	members, err := c.roster(ctx)
	if err != nil {
		return nil, err
	}
	placed, err := op.client.Agents(ctx, swarm.ID)
	if err != nil {
		return nil, err
	}
	details := map[string]clientapi.Agent{}
	for _, agent := range placed {
		details[agent.Name] = agent
	}
	rows := make([]agentRow, 0, len(members))
	for _, m := range members {
		agent := details[m.Name]
		row := placement(agent)
		row.Name, row.Role, row.work = m.Name, role(m.Role), m.work
		if agent.BlockedActions == nil {
			row.State = m.State
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func allRows(agents []clientapi.Agent) []agentRow {
	rows := make([]agentRow, 0, len(agents))
	for _, agent := range agents {
		row := placement(agent)
		row.Swarm = agent.ProjectName + "/" + agent.SwarmName
		if w := agent.Work; w != nil {
			row.work = work{Assignment: w.Assignment, Session: w.Session, Workspace: w.Workspace, Activity: w.Activity, Detail: w.Detail, Branch: w.Branch, Uncommitted: w.Uncommitted, Unpushed: w.Unpushed, Model: w.Model, ReleaseID: w.ReleaseID}
		}
		rows = append(rows, row)
	}
	return rows
}

// activity — вердикт о работе одной ячейкой: вид и, когда есть, пояснение.
func activity(w work) string {
	if w.Activity == "" {
		return "-"
	}
	text := strings.ReplaceAll(w.Activity, "_", " ")
	if w.Detail != "" {
		text += ": " + w.Detail
	}
	return brief(text, 48)
}

func availableCommands(blocked map[string]string) string {
	if blocked == nil {
		return "-"
	}
	var allowed []string
	for _, entry := range []struct{ action, command string }{
		{"terminal", "attach"}, {"start", "start"}, {"stop", "stop"}, {"reset", "reset"}, {"delete", "rm"},
	} {
		if blocked[entry.action] == "" {
			allowed = append(allowed, entry.command)
		}
	}
	return dash(strings.Join(allowed, ","))
}

// agentsTable — NAME, ROLE, STATE, ACTIVITY, BRANCH, MODEL, POOL, CT, AGE; NOTE
// с причиной — когда у кого-то ошибка, SWARM — в списке всех роёв. STATE —
// фаза контейнера, ACTIVITY — вердикт о сессии и клоне работающего агента.
func agentsTable(rows []agentRow, withSwarm bool, now time.Time) table {
	list := table{header: []string{"NAME", "ROLE", "STATE", "ACTIVITY", "BRANCH", "MODEL", "POOL", "CT", "AGE"}}
	if withSwarm {
		list.header = append([]string{"SWARM"}, list.header...)
	}
	noted, actions := false, false
	for _, row := range rows {
		noted = noted || row.Note != ""
		actions = actions || row.BlockedActions != nil
	}
	if actions {
		list.header = append(list.header, "ACTIONS")
	}
	if noted {
		list.header = append(list.header, "NOTE")
	}
	for _, row := range rows {
		ct, tone := "-", toneNone
		if row.CTID != 0 {
			ct = strconv.FormatInt(row.CTID, 10)
		}
		switch row.State {
		case "error":
			tone = toneRed
		case "running":
			// Свободен только вид free; занятый ходом — обычное дело.
			switch row.Activity {
			case "free", "busy", "":
			case "error", "offline":
				tone = toneRed
			default:
				tone = toneYellow
			}
		default:
			tone = toneYellow
		}
		cells := []string{row.Name, row.Role, row.State, activity(row.work), dash(brief(row.Branch, 32)), dash(row.Model), dash(row.Pool), ct, age(row.Created, now)}
		if withSwarm {
			cells = append([]string{row.Swarm}, cells...)
		}
		if actions {
			cells = append(cells, availableCommands(row.BlockedActions))
		}
		if noted {
			cells = append(cells, brief(row.Note, 60))
		}
		list.add(tone, cells...)
	}
	return list
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func (c *command) agents(ctx context.Context, args []string) error {
	flags := newFlags("agents")
	all := flags.Bool("all", false, "")
	asJSON := flags.Bool("json", false, "")
	if rest, err := parseArgs(flags, args, 0); err != nil || len(rest) > 0 {
		return errors.Join(err, unexpected("agents", rest))
	}
	var rows []agentRow
	if *all {
		op, err := c.operator()
		if err != nil {
			return err
		}
		agents, err := op.client.Agents(ctx, "")
		if err != nil {
			return err
		}
		rows = allRows(agents)
	} else {
		op, swarm, err := c.selected(ctx)
		if err != nil {
			return err
		}
		if rows, err = c.swarmRows(ctx, op, swarm); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(c.out, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(c.out, "no agents; create one with: bro add")
		return nil
	}
	list := agentsTable(rows, *all, time.Now())
	return list.write(c.out)
}

func (c *command) operations(ctx context.Context, args []string) error {
	flags := newFlags("operations")
	asJSON := flags.Bool("json", false, "")
	names, err := parseArgs(flags, args, 0)
	if err != nil {
		return err
	}
	if len(names) != 1 || names[0] == "" {
		return errors.New("expected one agent name; see: bro operations --help")
	}
	op, swarm, err := c.selected(ctx)
	if err != nil {
		return err
	}
	events, err := op.client.AgentOperations(ctx, swarm.ID, names[0])
	if err != nil {
		return named(names[0], err)
	}
	if *asJSON {
		return writeJSON(c.out, events)
	}
	list := operationsTable(events)
	return list.write(c.out)
}

func operationsTable(events []clientapi.AgentOperation) table {
	list := table{header: []string{"TIME", "OPERATION", "STAGE", "STATE", "TASK", "NOTE"}}
	for _, e := range events {
		task := "-"
		if e.Unsent {
			task = "not sent"
		} else if e.Submitted {
			task = "submitted"
		}
		note := e.Error
		if note == "" {
			note = e.ErrorCode
		}
		list.add(toneNone, e.At, e.Operation, e.Stage, e.Phase, task, note)
	}
	return list
}

func (c *command) status(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return unexpected("status", args)
	}
	op, err := c.operator()
	if err != nil {
		return err
	}
	user, err := op.client.Whoami(ctx)
	if err != nil {
		return err
	}
	who := user.Username
	if user.IsAdmin {
		who += " (administrator)"
	}
	fmt.Fprintf(c.out, "server  %s\nuser    %s\n", op.client.Origin(), who)
	current, err := op.current(ctx)
	var none *noSwarmError
	if errors.As(err, &none) {
		fmt.Fprintf(c.out, "swarm   %s\n", none.Error())
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "swarm   %s (%s)\n\n", label(current.swarm), current.source)
	rows, err := c.swarmRows(ctx, op, current.swarm)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		fmt.Fprintln(c.out, "no agents; create one with: bro add")
		return nil
	}
	list := agentsTable(rows, false, time.Now())
	return list.write(c.out)
}

func (c *command) add(ctx context.Context, args []string) error {
	flags := newFlags("add")
	pool := flags.String("pool", "", "")
	as := flags.String("role", "", "")
	model := flags.String("model", "", "")
	origin := flags.String("origin", "", "")
	noSecrets := flags.Bool("no-secrets", false, "")
	noWait := flags.Bool("no-wait", false, "")
	names, err := parseArgs(flags, args, 0)
	if err != nil {
		return err
	}
	if len(names) > 1 {
		return unexpected("add", names[1:])
	}
	op, swarm, err := c.selected(ctx)
	if err != nil {
		return err
	}
	request := clientapi.AgentRequest{Model: *model, Origin: *origin, NoSecrets: *noSecrets}
	if *as != "" {
		roles, err := op.client.AgentRoles(ctx)
		if err != nil {
			return err
		}
		available := make([]string, 0, len(roles))
		for _, r := range roles {
			available = append(available, r.Name)
			if r.Name == *as {
				request.Role = r.ID
			}
		}
		if request.Role == "" {
			return fmt.Errorf("choose a role with --role NAME; available: %s", strings.Join(available, ", "))
		}
	}
	if len(names) == 1 {
		request.Name = names[0]
	} else if request.Name, err = freeName(ctx, op, swarm); err != nil {
		return err
	}
	profiles, err := op.client.PoolProfiles(ctx, swarm.ID)
	if err != nil {
		return err
	}
	if request.Pool, err = pickPool(profiles, *pool); err != nil {
		return err
	}
	agent, err := op.client.AgentCreate(ctx, swarm.ID, request)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "created %s %s in %s (pool %s)\n", role(agent.Role), agent.Name, label(swarm), dash(agent.Pool))
	if *noWait {
		return nil
	}
	return c.awaitAgent(ctx, op, swarm, agent)
}

// freeName — первое свободное имя agent-N в рое.
func freeName(ctx context.Context, op *operator, swarm clientapi.Swarm) (string, error) {
	agents, err := op.client.Agents(ctx, swarm.ID)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for _, agent := range agents {
		taken[agent.Name] = true
	}
	for n := 1; ; n++ {
		if name := "agent-" + strconv.Itoa(n); !taken[name] {
			return name, nil
		}
	}
}

// pickPool выбирает пул из принимающих агентов: названный или единственный.
func pickPool(pools []string, pool string) (string, error) {
	if len(pools) == 0 {
		return "", errors.New("no pool accepts new agents; an administrator enables one with: bro pool enable NAME")
	}
	available := strings.Join(pools, ", ")
	if pool == "" {
		if len(pools) == 1 {
			return pools[0], nil
		}
		return "", fmt.Errorf("choose a pool with --pool NAME; available: %s", available)
	}
	if !slices.Contains(pools, pool) {
		return "", fmt.Errorf("pool %s does not accept new agents; available: %s", pool, available)
	}
	return pool, nil
}

// awaitAgent показывает смену фаз одной строкой и ждёт running или error.
func (c *command) awaitAgent(ctx context.Context, op *operator, swarm clientapi.Swarm, agent clientapi.Agent) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	ticker := time.NewTicker(agentPollInterval)
	defer ticker.Stop()
	fmt.Fprintf(c.out, "%s: %s", agent.Name, agent.Phase)
	shown := agent.Phase
	for {
		if agent.Phase != shown {
			fmt.Fprintf(c.out, " -> %s", agent.Phase)
			shown = agent.Phase
		}
		switch agent.Phase {
		case "running":
			fmt.Fprintln(c.out)
			return nil
		case "error":
			fmt.Fprintln(c.out)
			return fmt.Errorf("agent %s failed: %s", agent.Name, dash(brief(note(agent), 200)))
		}
		select {
		case <-ctx.Done():
			fmt.Fprintln(c.out)
			return fmt.Errorf("stopped waiting; agent %s is still being created (see: bro agents)", agent.Name)
		case <-ticker.C:
		}
		current, err := op.client.Agent(ctx, swarm.ID, agent.Name)
		switch {
		case err == nil:
			agent = current
		case ctx.Err() != nil:
			// Прерывание посреди запроса: отчёт даст следующий оборот цикла.
		default:
			fmt.Fprintln(c.out)
			return err
		}
	}
}

// destroy — rm и reset: необратимые команды спрашивают согласие.
func (c *command) destroy(ctx context.Context, action string, args []string) error {
	flags := newFlags(action)
	yes := flags.Bool("yes", false, "")
	names, err := parseArgs(flags, args, 0)
	if err != nil {
		return err
	}
	question, done := "Delete agent %s?", "deleting"
	if action == "reset" {
		question, done = "Reset agent %s? Its workspace is destroyed.", "resetting"
	}
	if len(names) == 0 || (action == "reset" && len(names) != 1) {
		return fmt.Errorf("expected an agent name; see: bro %s --help", action)
	}
	for _, name := range names {
		if err := c.confirm(fmt.Sprintf(question, name), *yes); err != nil {
			return err
		}
		if _, err := c.invoke(ctx, action, map[string]any{"name": name, "confirm": true}); err != nil {
			return named(name, err)
		}
		fmt.Fprintf(c.out, "%s %s\n", done, name)
	}
	return nil
}

// named ставит имя агента перед причиной отказа.
func named(name string, err error) error {
	if errors.Is(err, clientapi.ErrSessionExpired) || errors.Is(err, errNotLoggedIn) {
		return err
	}
	return fmt.Errorf("%s: %s", name, describe(err))
}

// lifecycle — start, stop, restart и fresh: без подтверждения, рабочая копия цела.
func (c *command) lifecycle(ctx context.Context, action string, args []string) error {
	names, err := parseArgs(newFlags(action), args, 0)
	if err != nil {
		return err
	}
	if len(names) == 0 || (catalog.ReplacesSession(action) && len(names) != 1) {
		return fmt.Errorf("expected an agent name; see: bro %s --help", action)
	}
	done := map[string]string{"start": "starting", "stop": "stopping", "restart": "restarted the session of", "fresh": "started a new conversation for"}[action]
	for _, name := range names {
		if _, err := c.invoke(ctx, action, map[string]any{"name": name}); err != nil {
			return named(name, err)
		}
		fmt.Fprintf(c.out, "%s %s\n", done, name)
	}
	return nil
}
