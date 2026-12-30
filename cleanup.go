package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/stevenlawton/hive/ui"
)

const (
	reapPoll  = 200 * time.Millisecond
	reapLimit = 30 * time.Second
	reapGrace = time.Second
)

func userQuit(reason string) bool { return reason == "prompt_input_exit" }

type endingPane struct {
	id      string
	pid     int
	session string
	dir     string
}

func describePane(pane string) (endingPane, error) {
	out, err := tmuxOutput("display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_pid}\t#{session_name}\t#{session_path}")
	if err != nil {
		return endingPane{}, err
	}
	fields := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(fields) != 4 || fields[0] != pane {
		return endingPane{}, fmt.Errorf("no pane %s", pane)
	}
	pid, err := strconv.Atoi(fields[1])
	if err != nil {
		return endingPane{}, err
	}
	return endingPane{id: pane, pid: pid, session: fields[2], dir: fields[3]}, nil
}

func reapable(session string) bool {
	if !strings.HasPrefix(session, tmuxPrefix) || strings.HasPrefix(session, tmuxRemotePrefix) {
		return false
	}
	cfg, err := loadHiveConfig()
	if err != nil {
		return false
	}
	for repo := range cfg.Connectors {
		if session == TmuxSessionName(repo, false) {
			return false
		}
	}
	return !isKeptLoop(session)
}

func isKeptLoop(session string) bool {
	loops, ok := readLoopsStrictly()
	_, kept := loops[session]
	return !ok || kept
}

func loopsIn(within func(string) bool) bool {
	loops, ok := readLoopsStrictly()
	for _, loop := range loops {
		if within(loop.Cwd) {
			return true
		}
	}
	return !ok
}

func readLoopsStrictly() (map[string]keptLoop, bool) {
	var loops map[string]keptLoop
	data, err := os.ReadFile(loopsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, true
	}
	return loops, err == nil && json.Unmarshal(data, &loops) == nil
}

func startReaper(pane string) {
	p, err := describePane(pane)
	if err != nil || !reapable(p.session) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, "session-end", "reap", p.id, strconv.Itoa(p.pid))
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = cmd.Start()
}

func runReapCmd(args []string) int {
	if len(args) != 2 {
		return 2
	}
	pid, err := strconv.Atoi(args[1])
	if err != nil {
		return 2
	}
	if !waitForClaudeExit(pid) {
		return 0
	}
	p, err := describePane(args[0])
	if err != nil {
		return 0
	}
	if p.pid == pid {
		reapPane(p)
	}
	return 0
}

func waitForClaudeExit(panePID int) bool {
	running := func() bool {
		_, ok := findClaudeUnder(panePID, sessionsDir())
		return ok
	}
	for deadline := time.Now().Add(reapLimit); running(); time.Sleep(reapPoll) {
		if time.Now().After(deadline) {
			return false
		}
	}
	time.Sleep(reapGrace)
	return !running()
}

func reapPane(p endingPane) {
	markEnded(p.session)
	if err := tmuxRun("kill-pane", "-t", p.id); err != nil {
		return
	}
	if dir, ok := hiveWorktree(p.dir); ok && !inUse(dir) {
		removeCleanWorktree(dir)
	}
}

func hiveWorktree(dir string) (string, bool) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil || filepath.Base(filepath.Dir(dir)) != ".worktrees" {
		return "", false
	}
	top, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	return dir, err == nil && top == dir
}

func inUse(dir string) bool {
	within := func(path string) bool {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
	}
	if loopsIn(within) || sleepsIn(openSleepStore(), within) {
		return true
	}
	out, err := tmuxOutput("list-panes", "-a", "-F", "#{pane_current_path}\n#{session_path}")
	if err != nil && !noTmuxServer(err) {
		return true
	}
	if slices.ContainsFunc(strings.Split(strings.TrimSpace(out), "\n"), within) {
		return true
	}
	files, _ := filepath.Glob(filepath.Join(sessionsDir(), "*.json"))
	return slices.ContainsFunc(files, func(file string) bool {
		meta, ok := readSessionFile(file)
		if !ok || !within(meta.CWD) {
			return false
		}
		_, err := os.Stat(fmt.Sprintf("/proc/%d", meta.PID))
		return err == nil
	})
}

func sleepsIn(store *SleepStore, within func(string) bool) bool {
	if store == nil {
		return true
	}
	repos := map[string]*sleepingRepo{}
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil || json.Unmarshal(data, &repos) != nil {
		return true
	}
	for _, repo := range repos {
		if slices.ContainsFunc(repo.Closed, func(s SavedSession) bool { return within(s.Cwd) }) {
			return true
		}
	}
	return false
}

func noTmuxServer(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	msg := string(exit.Stderr)
	return strings.Contains(msg, "no server running") || strings.Contains(msg, "error connecting")
}

func gitOutput(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func removeCleanWorktree(dir string) bool {
	parent := filepath.Dir(filepath.Dir(dir))
	status, err := gitOutput(dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil || status != "" {
		return false
	}
	head, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		return false
	}
	base := "HEAD"
	for _, name := range []string{"main", "master"} {
		if _, err := gitOutput(parent, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			base = name
			break
		}
	}
	if _, err := gitOutput(parent, "merge-base", "--is-ancestor", head, base); err != nil {
		return false
	}
	branch, _ := gitOutput(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if _, err := gitOutput(parent, "worktree", "remove", dir); err != nil {
		return false
	}
	if branch != "" && branch != base {
		_, _ = gitOutput(parent, "branch", "-d", branch)
	}
	return true
}

func endedDir() string { return filepath.Join(filepath.Dir(sessionSnapshotDir()), "ended") }

func markEnded(session string) {
	if err := os.MkdirAll(endedDir(), 0o700); err == nil {
		_ = os.WriteFile(filepath.Join(endedDir(), session), nil, 0o600)
	}
}

func takeEnded(live map[string]bool) []string {
	entries, _ := os.ReadDir(endedDir())
	var ended []string
	for _, e := range entries {
		path := filepath.Join(endedDir(), e.Name())
		if live[e.Name()] {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > reapLimit {
				_ = os.Remove(path)
			}
			continue
		}
		ended = append(ended, e.Name())
		_ = os.Remove(path)
	}
	return ended
}

func (m *model) collectEnded(live map[string]bool) {
	active := m.workspace.TabBar.ActiveTab()
	activeID := ""
	if active != nil {
		activeID = active.ID
	}
	ended := takeEnded(live)
	m.forgetSessions(ended)
	if slices.Contains(ended, m.manager.Preview.Terminal.SessionName) {
		m.manager.Preview.SetSession("")
		m.manager.Preview.Terminal.SetContent("")
	}
	m.dropRemovedWorktrees()
	if activeID == "" || activeID == ui.HomeTabID {
		return
	}
	if _, open := m.workspace.Tabs[activeID]; open {
		m.workspace.TabBar.SetActiveByID(activeID)
		return
	}
	m.workspace.TabBar.SetActiveByID(ui.HomeTabID)
	if m.mode == viewWorkspace {
		m.mode = viewManager
		m.manager.Preview.Terminal.InvalidateResize()
	}
}

func (m *model) dropRemovedWorktrees() {
	count := len(m.items)
	m.items = slices.DeleteFunc(m.items, func(it repoItem) bool {
		if !it.repo.IsWorktree || it.tmuxSes != "" {
			return false
		}
		_, err := os.Stat(it.repo.Path)
		return errors.Is(err, os.ErrNotExist)
	})
	if len(m.items) != count {
		m.filtered = m.allIndices()
		m.rebuildDisplayOrder()
		m.cursor = min(m.cursor, max(0, len(m.displayOrder)-1))
	}
}
