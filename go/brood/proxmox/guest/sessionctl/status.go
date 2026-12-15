//go:build linux

package sessionctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"brood.dev/go/brood/proxmox/guest/ccmsg"
	"brood.dev/go/brood/proxmox/guest/ptysession"
	"brood.dev/go/brood/proxmox/guest/releaseid"
	"brood.dev/go/brood/proxmox/relay"
)

// Обмер клона делит один бюджет, меньший бюджета helper (15 s): медленный
// Git отдаёт «не знаю», а не съедает ответ о сессии.
const statusCloneTimeout = 6 * time.Second

// status reports what the session does and what the clone holds. It changes
// nothing and needs no proof for its answer: a session it cannot prove is
// reported as offline, a clone it cannot read as unknown.
func (e *engine) status(ctx context.Context, raw []byte) relay.SessionResponse {
	var a struct {
		Rollout     bool `json:"rollout"`
		SessionOnly bool `json:"session_only"`
	}
	if decodeArgs(raw, &a) != nil || a.Rollout && a.SessionOnly {
		return failure("invalid status arguments")
	}
	status := relay.AgentStatus{ReleaseID: releaseid.Running()}
	status.Session, status.Error = e.sessionState(ctx)
	if a.SessionOnly {
		status.Clone = relay.CloneUnknown
		return success(status)
	}
	status.Model = savedModel(e.config)
	cloneCtx, cancel := context.WithTimeout(ctx, statusCloneTimeout)
	defer cancel()
	if a.Rollout {
		if status.Session != relay.SessionIdle {
			return success(status)
		}
		git := helperGit{home: actorHome, root: fixedWorkspace}
		w := workspaceEngine{root: git.root, git: git.run, stream: git.stream}
		status.RolloutWorkspace = w.rolloutWorkspace(cloneCtx)
		status.Session, status.Error = e.sessionState(ctx)
		return success(status)
	}
	status.WorkspaceFacts = cloneFacts(cloneCtx, helperGit{home: actorHome, root: fixedWorkspace})
	return success(status)
}

// sessionState соединяет файл активности Claude Code с ходом, который ведёт
// PTY-хост по хукам: файл знает busy и idle, но не знает, что ход упал.
func (e *engine) sessionState(ctx context.Context) (state, code string) {
	id, err := e.prove(ctx)
	if err != nil {
		return relay.SessionOffline, ""
	}
	reply, err := e.call(ctx, ptysession.Request{Action: "status"})
	if err != nil || !reply.OK {
		return relay.SessionUnknown, ""
	}
	turn := reply.Turn
	_, activity, _ := ccmsg.ReadSessionActivity(id.PID)
	switch {
	case activity == "busy" || activity == "shell":
		return relay.SessionBusy, ""
	case turn == "error":
		return relay.SessionError, ptysession.SessionErrorCode(reply.TurnError)
	case activity == "requires_action" || turn == "paused":
		return relay.SessionNeedsAction, ""
	case activity == "waiting":
		return relay.SessionWaiting, ""
	case turn == "working":
		// Файл активности отстаёт от хука на старте хода.
		return relay.SessionBusy, ""
	case activity == "idle":
		return relay.SessionIdle, ""
	}
	// Незнакомый статус — не повод считать сессию свободной.
	return relay.SessionUnknown, ""
}

// savedModel reads the model Claude Code keeps in its user settings: the one
// seeded from the role, or the one chosen later with /model.
func savedModel(config string) string {
	data, err := readSafe(filepath.Join(config, "settings.json"), 256*1024)
	if err != nil {
		return ""
	}
	var settings struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(data, &settings) != nil {
		return ""
	}
	return statusText(settings.Model)
}

// statusText keeps one printable line of bounded length, or nothing.
func statusText(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 200 || control(value) {
		return ""
	}
	return value
}

// cloneFacts measures the workspace without consulting the session or the network.
func cloneFacts(ctx context.Context, git helperGit) relay.WorkspaceFacts {
	unknown := relay.WorkspaceFacts{Clone: relay.CloneUnknown, Workspace: relay.WorkspaceUnknown}
	dir, err := openSafe(git.root, true)
	if err != nil {
		return unknown
	}
	defer dir.Close()
	if info, err := os.Lstat(filepath.Join(git.root, ".git")); os.IsNotExist(err) {
		_, err = dir.Readdirnames(1)
		if err == io.EOF {
			return relay.WorkspaceFacts{Clone: relay.CloneNone, Workspace: relay.WorkspaceEmpty}
		}
		if err == nil {
			return relay.WorkspaceFacts{Clone: relay.CloneUnknown, Workspace: relay.WorkspaceNonempty}
		}
		return unknown
	} else if err != nil || !info.IsDir() {
		return unknown
	}
	facts := relay.WorkspaceFacts{Clone: relay.CloneGit, Workspace: relay.WorkspaceGit}
	// Ветка уже входит в --branches, у новой ветки HEAD ещё нет.
	args := []string{"rev-list", "--count", "--branches"}
	name, err := git.run(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	facts.Branch = statusText(name)
	if err != nil || facts.Branch == "" {
		// Отсоединённый HEAD: веткой называется сам коммит.
		commit, err := git.run(ctx, "rev-parse", "--short", "HEAD")
		if err != nil || statusText(commit) == "" {
			return unknown
		}
		facts.Branch = "detached at " + statusText(commit)
		args = append(args, "HEAD")
	}
	err = git.stream(ctx, []string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames"}, func(r *bufio.Reader) error {
		buffer := make([]byte, 32<<10)
		for {
			n, err := r.Read(buffer)
			facts.Uncommitted += bytes.Count(buffer[:n], []byte{0})
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
	if err != nil {
		return unknown
	}
	// Без единой удалённой ветки отправлять некуда: каждый коммит числился
	// бы неотправленным, и агент без origin не был бы свободен никогда.
	remotes, err := git.run(ctx, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes")
	if err != nil {
		return unknown
	}
	if strings.TrimSpace(remotes) == "" {
		facts.Workspace = relay.WorkspaceLocal
		return facts
	}
	// `--not --remotes`, а не `@{u}..`: upstream рабочей ветки бывает прибит
	// к основной, и тогда всё невлитое считалось бы неотправленным.
	count, err := git.run(ctx, append(args, "--not", "--remotes")...)
	if err != nil {
		return unknown
	}
	if facts.Unpushed, err = strconv.Atoi(strings.TrimSpace(count)); err != nil || facts.Unpushed < 0 {
		return unknown
	}
	return facts
}

// Перед удалением CT проверяем весь клон, включая игнорируемые файлы и ссылки вне веток.
func (e *workspaceEngine) rolloutWorkspace(ctx context.Context) string {
	dir, err := openSafe(e.root, true)
	if err != nil {
		return "unknown"
	}
	defer dir.Close()
	if _, err := os.Lstat(filepath.Join(e.root, ".git")); os.IsNotExist(err) {
		_, err = dir.Readdirnames(1)
		if err == io.EOF {
			return "clean"
		}
		if err == nil {
			return "dirty"
		}
		return "unknown"
	}
	if e.repository(ctx) != nil {
		return "unknown"
	}
	for _, name := range []string{"worktrees", "rebase-apply", "rebase-merge", "MERGE_HEAD", "CHERRY_PICK_HEAD", "sequencer", "refs/stash"} {
		if _, err := os.Lstat(filepath.Join(e.root, ".git", name)); !os.IsNotExist(err) {
			return "unknown"
		}
	}
	// Скрытые флаги индекса (assume-unchanged, skip-worktree) маскируют правки.
	err = e.stream(ctx, []string{"ls-files", "-v", "-z"}, func(r *bufio.Reader) error {
		for {
			entry, err := r.ReadSlice(0)
			if err == io.EOF && len(entry) == 0 {
				return nil
			}
			if err != nil || len(entry) == 0 || entry[0] != 'H' {
				return errors.New("unverified index entry")
			}
		}
	})
	if err != nil {
		return "unknown"
	}
	dirty, err := e.dirty(ctx)
	if err != nil {
		return "unknown"
	}
	if dirty {
		return "dirty"
	}
	count, err := e.git(ctx, "rev-list", "--count", "HEAD", "--all", "--not", "--remotes=origin")
	if err != nil {
		return "unknown"
	}
	if strings.TrimSpace(count) != "0" {
		return "unpushed"
	}
	return "clean"
}
