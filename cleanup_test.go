package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stevenlawton/hive/ui"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func newWorktree(t *testing.T, name, branch string) (string, string) {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	putFile(t, filepath.Join(repo, "a"), "a")
	putFile(t, filepath.Join(repo, ".gitignore"), ".worktrees/\n")
	git(t, repo, "add", "a", ".gitignore")
	git(t, repo, "commit", "-qm", "a")
	wt := filepath.Join(repo, ".worktrees", name)
	git(t, repo, "worktree", "add", "-q", "-b", branch, wt)
	return repo, wt
}

func putFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func branches(t *testing.T, repo string) string {
	t.Helper()
	out, err := gitOutput(repo, "branch", "--format=%(refname:short)")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRemoveCleanWorktree(t *testing.T) {
	cases := map[string]struct {
		dirty   func(t *testing.T, wt string)
		removed bool
	}{
		"clean":     {func(*testing.T, string) {}, true},
		"modified":  {func(t *testing.T, wt string) { putFile(t, filepath.Join(wt, "a"), "b") }, false},
		"untracked": {func(t *testing.T, wt string) { putFile(t, filepath.Join(wt, "new"), "b") }, false},
		"unmerged": {func(t *testing.T, wt string) {
			putFile(t, filepath.Join(wt, "new"), "b")
			git(t, wt, "add", "new")
			git(t, wt, "commit", "-qm", "new")
		}, false},
		"git error": {func(t *testing.T, wt string) { putFile(t, filepath.Join(wt, ".git"), "gitdir: /nowhere") }, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			repo, wt := newWorktree(t, "pane-fold", "pane-buttons")
			c.dirty(t, wt)
			if got := removeCleanWorktree(wt); got != c.removed {
				t.Fatalf("removed = %v, want %v", got, c.removed)
			}
			if _, err := os.Stat(wt); os.IsNotExist(err) != c.removed {
				t.Fatalf("worktree gone = %v, want %v", os.IsNotExist(err), c.removed)
			}
			if kept := strings.Contains(branches(t, repo), "pane-buttons"); kept == c.removed {
				t.Fatalf("branch kept = %v", kept)
			}
		})
	}
}

func TestUserQuit(t *testing.T) {
	for reason, want := range map[string]bool{
		"prompt_input_exit": true, "clear": false, "resume": false, "logout": false, "other": false, "": false,
	} {
		if got := userQuit(reason); got != want {
			t.Errorf("userQuit(%q) = %v, want %v", reason, got, want)
		}
	}
}

func privateTmux(t *testing.T) {
	t.Helper()
	sock, err := os.MkdirTemp("", "tm")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUX_TMPDIR", sock)
	t.Setenv("TMUX", "")
	os.Unsetenv("TMUX")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() {
		_ = tmuxRun("kill-server")
		_ = os.RemoveAll(sock)
	})
}

func paneOf(t *testing.T, session string) endingPane {
	t.Helper()
	id, err := tmuxOutput("display-message", "-p", "-t", tmuxPaneTarget(session), "#{pane_id}")
	if err != nil {
		t.Fatal(err)
	}
	p, err := describePane(strings.TrimSpace(id))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReapPane(t *testing.T) {
	privateTmux(t)
	_, wt := newWorktree(t, "one", "one")
	_, shared := newWorktree(t, "two", "two")
	for name, dir := range map[string]string{"hive-one": wt, "hive-two": shared, "hive-two~2": shared} {
		if err := TmuxNewSessionWithCmd(name, dir, "sleep 60"); err != nil {
			t.Fatal(err)
		}
	}

	reapPane(paneOf(t, "hive-one"))
	reapPane(paneOf(t, "hive-two"))

	if TmuxHasSession("hive-one") || TmuxHasSession("hive-two") || !TmuxHasSession("hive-two~2") {
		t.Fatal("expected only the two ended sessions to be killed")
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatal("clean worktree nobody else uses should be removed")
	}
	if _, err := os.Stat(shared); err != nil {
		t.Fatal("worktree with another session in it must stay")
	}
	got := takeEnded(map[string]bool{"hive-two~2": true})
	if len(got) != 2 {
		t.Fatalf("ended = %v", got)
	}
}

func TestReapable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	loops := filepath.Join(os.Getenv("HOME"), ".local", "share", "hive")
	if err := os.MkdirAll(loops, 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(loops, "loops.json"), `{"hive-looped":{}}`)
	for session, want := range map[string]bool{
		"hive-repo": true, "hive-rc-repo": false, "game-chat": false, "__hive_control__": false, "hive-looped": false,
	} {
		if got := reapable(session); got != want {
			t.Errorf("reapable(%q) = %v, want %v", session, got, want)
		}
	}
}

func TestTakeEndedLeavesAFreshMarkerForALiveSession(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	markEnded("hive-x")
	if got := takeEnded(map[string]bool{"hive-x": true}); len(got) != 0 {
		t.Fatalf("ended = %v", got)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(endedDir(), "hive-x"), old, old); err != nil {
		t.Fatal(err)
	}
	takeEnded(map[string]bool{"hive-x": true})
	if got := takeEnded(nil); len(got) != 0 {
		t.Fatalf("stale marker survived: %v", got)
	}
}

func TestInUseBySleepingSession(t *testing.T) {
	privateTmux(t)
	_, wt := newWorktree(t, "one", "one")
	if inUse(wt) {
		t.Fatal("nothing is using it yet")
	}
	store := openSleepStore()
	if err := os.MkdirAll(filepath.Dir(store.path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(map[string]*sleepingRepo{"r": {Closed: []SavedSession{{Name: "hive-r~2", Cwd: wt}}}}); err != nil {
		t.Fatal(err)
	}
	if !inUse(wt) {
		t.Fatal("a sleeping session's worktree must stay")
	}
	putFile(t, store.path, "{")
	if !inUse(wt) {
		t.Fatal("an unreadable sleep record must keep the worktree")
	}
}

func TestForgetSessionsKeepsFocus(t *testing.T) {
	privateTmux(t)
	m := &model{workspace: ui.NewWorkspaceView()}
	m.workspace.OpenTab("r", "r", "hive-r", "main")
	panes := m.workspace.Tabs["r"].SplitPane
	panes.AddSplit("a", "hive-r-wt-a")
	panes.AddSplit("b", "hive-r-wt-b")
	panes.FocusIdx = 1
	m.forgetSessions([]string{"hive-r"})
	if got := panes.FocusedSplit().SessionName; got != "hive-r-wt-a" {
		t.Fatalf("focus moved to %s", got)
	}
}

func TestInUseByAKeptLoopWithNoPane(t *testing.T) {
	privateTmux(t)
	_, wt := newWorktree(t, "one", "one")
	if err := updateLoops(func(loops map[string]keptLoop) { loops["hive-x"] = keptLoop{Session: "hive-x", Cwd: wt} }); err != nil {
		t.Fatal(err)
	}
	if !inUse(wt) {
		t.Fatal("a hibernating loop's worktree must stay")
	}
}
