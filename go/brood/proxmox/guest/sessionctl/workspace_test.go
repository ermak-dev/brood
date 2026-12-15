//go:build linux

package sessionctl

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"brood.dev/go/brood/proxmox/guest/ptysession"
	"brood.dev/go/brood/proxmox/relay"
)

func fixtureEnv(home string) []string {
	return []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
}

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("/usr/bin/git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "protocol.file.allow=always"}, args...)...)
	c.Dir = dir
	c.Env = fixtureEnv(dir)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("fixture git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func workspaceRequest(op, args string) relay.SessionRequest {
	return relay.SessionRequest{Operation: op, Arguments: json.RawMessage(args)}
}
func workspaceFixture(t *testing.T) *workspaceEngine {
	return workspaceFixtureWith(t, actorHome, nil)
}

// workspaceFixtureWith commits files next to tracked; helper Git runs with
// home as HOME.
func workspaceFixtureWith(t *testing.T, home string, files map[string]string) *workspaceEngine {
	t.Helper()
	root := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("/usr/bin/git", args...)
		c.Dir = root
		c.Env = gitEnv(actorHome, root)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("fixture git: %s %v", out, err)
		}
	}
	git("init", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(root, "tracked"), []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "--all")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "fixture")
	return &workspaceEngine{root: root, git: func(ctx context.Context, args ...string) (string, error) {
		return runWorkspaceGit(ctx, home, root, args...)
	}, stream: func(ctx context.Context, args []string, consume func(*bufio.Reader) error) error {
		return streamWorkspaceGit(ctx, home, root, args, consume)
	}, call: func(context.Context, ptysession.Request) (ptysession.Reply, error) { return liveReply(), nil }, prove: func(context.Context) (identity, error) {
		return identity{PID: 123, SessionID: "old", Process: "start", HolderProof: "holder"}, nil
	}, quiet: func(context.Context) (bool, error) { return true, nil }}
}
func TestWorkspaceRejectsUnsafeRepositories(t *testing.T) {
	for _, config := range []string{"[core]\nfsmonitor = /tmp/evil\n", "[filter \"evil\"]\nclean = /tmp/evil\n", "[include]\npath = /tmp/evil\n", "[core]\nworktree = /tmp\n", "[extensions]\nworktreeConfig = true\n"} {
		t.Run(config, func(t *testing.T) {
			e := workspaceFixture(t)
			f, err := os.OpenFile(filepath.Join(e.root, ".git/config"), os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			f.WriteString(config)
			f.Close()
			if err := e.repository(context.Background()); err == nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
	t.Run("gitdir", func(t *testing.T) {
		e := workspaceFixture(t)
		os.Rename(filepath.Join(e.root, ".git"), filepath.Join(e.root, "actual"))
		os.WriteFile(filepath.Join(e.root, ".git"), []byte("gitdir: actual\n"), 0600)
		if err := e.repository(context.Background()); err == nil {
			t.Fatal("gitdir accepted")
		}
	})
	t.Run("symlink", func(t *testing.T) {
		e := workspaceFixture(t)
		os.Rename(filepath.Join(e.root, ".git"), filepath.Join(e.root, "actual"))
		os.Symlink("actual", filepath.Join(e.root, ".git"))
		if err := e.repository(context.Background()); err == nil {
			t.Fatal("symlink accepted")
		}
	})
	t.Run("gitlink", func(t *testing.T) {
		e := workspaceFixture(t)
		fixtureGit(t, e.root, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("a", 40)+",sub")
		if err := e.repository(context.Background()); err == nil || !strings.Contains(err.Error(), "submodule") {
			t.Fatalf("gitlink proof: %v", err)
		}
	})
	t.Run("non-git", func(t *testing.T) {
		e := workspaceFixture(t)
		os.RemoveAll(filepath.Join(e.root, ".git"))
		if err := e.repository(context.Background()); err == nil {
			t.Fatal("non-git accepted")
		}
	})
}
func TestRestartRejectsUnexpectedArgumentsAndCancellation(t *testing.T) {
	for _, args := range []string{`{"path":"/tmp"}`, `{"confirm":null}`, `{"env":{}}`, `{"executable":"evil"}`} {
		e := workspaceFixture(t)
		if r := e.handle(context.Background(), workspaceRequest("restart", args)); r.OK {
			t.Fatalf("accepted %s", args)
		}
	}
	e := workspaceFixture(t)
	actions := holderActions(e)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := e.handle(ctx, workspaceRequest("restart", `{"name":"peer"}`))
	if r.OK || len(*actions) != 0 {
		t.Fatalf("canceled restart: %+v, actions %v", r, *actions)
	}
}

// FEATURE: The first-start clone records its canonical origin (#147).
// SPEC: brood.origin is plain data, so restart keeps accepting the
// clone; other unknown keys stay refused.
func TestWorkspaceAcceptsRecordedOrigin(t *testing.T) {
	e := workspaceFixture(t)
	f, err := os.OpenFile(filepath.Join(e.root, ".git/config"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("[brood]\n\torigin = https://git.example.org/group/repo.git\n[remote \"origin\"]\n\turl = http://127.0.0.1:8318/origin.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n")
	f.Close()
	if err := e.repository(context.Background()); err != nil {
		t.Fatal(err)
	}
	launchingSession(e)
	if r := e.handle(context.Background(), workspaceRequest("restart", `{"name":"peer"}`)); !r.OK {
		t.Fatal(r)
	}
	if workspaceConfigKey("brood.other") {
		t.Fatal("only the recorded origin is accepted in the brood section")
	}
}

// SPEC (#249): workspace checks do not know the installation
// identity, so user.name and user.email stay allowlisted as data with any
// value, exactly as since #125; only the checkout enforces the value.
func TestWorkspaceKeepsAnyRecordedUserIdentity(t *testing.T) {
	e := workspaceFixture(t)
	fixtureGit(t, e.root, "config", "user.name", "Someone Else")
	fixtureGit(t, e.root, "config", "user.email", "someone@example.invalid")
	if err := e.repository(context.Background()); err != nil {
		t.Fatal(err)
	}
	launchingSession(e)
	if r := e.handle(context.Background(), workspaceRequest("restart", `{"name":"peer"}`)); !r.OK {
		t.Fatal(r)
	}
	if got := fixtureGit(t, e.root, "config", "--file", filepath.Join(e.root, ".git/config"), "user.email"); got != "someone@example.invalid" {
		t.Fatalf("restart rewrote the identity: %q", got)
	}
}

// FEATURE: доказательство сохранности рабочего каталога перед пересозданием.
// SPEC: чужая локальная ветка, игнорируемый файл и обычный каталог с файлами запрещают сброс.
func TestRolloutWorkspace(t *testing.T) {
	ctx := context.Background()
	e := workspaceFixture(t)
	check := func(want string) {
		t.Helper()
		if got := e.rolloutWorkspace(ctx); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check("unpushed")
	fixtureGit(t, e.root, "update-ref", "refs/remotes/origin/main", "HEAD")
	check("clean")
	fixtureGit(t, e.root, "checkout", "-qb", "side")
	fixtureGit(t, e.root, "commit", "--allow-empty", "-m", "side")
	fixtureGit(t, e.root, "checkout", "main")
	check("unpushed")
	fixtureGit(t, e.root, "branch", "-D", "side")
	writeFile(t, filepath.Join(e.root, ".git/info/exclude"), "scratch\n")
	writeFile(t, filepath.Join(e.root, "scratch"), "work")
	check("dirty")
	e.root = t.TempDir()
	check("clean")
	writeFile(t, filepath.Join(e.root, "notes"), "work")
	check("dirty")
}

// BUG: Ростер терял коммиты после переключения на чистую ветку.
// HYPOTHESIS: Обмер начинает обход только с HEAD.
// SOLUTION: Обойти объединение локальных веток и существующего HEAD.
// RESULT: FIXED — коммит виден и после смены ветки, до появления удалённой ссылки.
// STATUS: FIXED
func TestRosterLocalBranches(t *testing.T) {
	root := workspaceFixture(t).root
	git := func(args ...string) { fixtureGit(t, root, args...) }
	check := func(workspace string, want int) {
		t.Helper()
		got := cloneFacts(t.Context(), helperGit{home: actorHome, root: root})
		if got.Workspace != workspace || got.Clone != relay.CloneGit || got.Branch == "" || got.Uncommitted != 0 || got.Unpushed != want {
			t.Errorf("got %+v, want %d unpushed", got, want)
		}
	}
	check(relay.WorkspaceLocal, 0)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("checkout", "-qb", "side")
	git("commit", "--allow-empty", "-m", "side")
	git("branch", "alias")
	git("checkout", "main")
	check(relay.WorkspaceGit, 1)
	git("checkout", "--orphan", "new")
	git("rm", "-f", "tracked")
	check(relay.WorkspaceGit, 1)
	git("update-ref", "refs/remotes/origin/side", "side")
	check(relay.WorkspaceGit, 0)
	git("checkout", "--detach", "main")
	git("commit", "--allow-empty", "-m", "detached")
	check(relay.WorkspaceGit, 1)
}

func TestRosterPlainWorkspace(t *testing.T) {
	git := helperGit{home: actorHome, root: t.TempDir()}
	if got := cloneFacts(t.Context(), git); got.Workspace != relay.WorkspaceEmpty || got.Clone != relay.CloneNone {
		t.Fatal(got)
	}
	writeFile(t, filepath.Join(git.root, ".notes"), "work")
	if got := cloneFacts(t.Context(), git); got.Workspace != relay.WorkspaceNonempty || got.Clone != relay.CloneUnknown {
		t.Fatal(got)
	}
	writeFile(t, filepath.Join(git.root, ".git"), "broken")
	if got := cloneFacts(t.Context(), git); got.Workspace != relay.WorkspaceUnknown {
		t.Fatal(got)
	}
}
