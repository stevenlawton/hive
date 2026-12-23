package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stevenlawton/hive/ui"
)

func TestNextSessionNameSkipsTaken(t *testing.T) {
	taken := map[string]bool{}
	has := func(n string) bool { return taken[n] }
	for _, want := range []string{"hive-site_com", "hive-site_com+2", "hive-site_com+3"} {
		got := nextSessionName("site.com", has)
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		taken[got] = true
	}
}

func extraTestModel() model {
	m := model{
		workspace: ui.NewWorkspaceView(),
		manager:   ui.NewManagerView(),
		mode:      viewWorkspace,
		items: []repoItem{
			{repo: Repo{DirName: "app", Short: "APP", Path: "/r/app"}, status: statusClaude, tmuxSes: "hive-app"},
			{repo: Repo{DirName: "other", Short: "OTH", Path: "/r/other"}, status: statusClaude, tmuxSes: "hive-other"},
		},
	}
	m.workspace.OpenTab("app", "APP", "hive-app", "main")
	m.workspace.OpenTab("other", "OTH", "hive-other", "main")
	return m
}

func liveSessionsNamed(names ...string) []TmuxSession {
	out := ""
	for _, n := range names {
		out += n + ": 1 windows\n"
	}
	return ParseTmuxSessions(out)
}

func TestExtraSessionGetsItsOwnRowAndAPaneWithoutStealingFocus(t *testing.T) {
	m := extraTestModel()
	sessions := liveSessionsNamed("hive-app", "hive-app+2", "hive-other", "hive-unknown+2")

	added := m.syncExtraItems(sessions)
	if len(added) != 1 || added[0].repo.DirName != "app+2" || added[0].tmuxSes != "hive-app+2" {
		t.Fatalf("added = %+v", added)
	}
	if m.items[1].repo.DirName != "app+2" {
		t.Errorf("extra row should sit after its repo, got %q", m.items[1].repo.DirName)
	}
	m.openTabInBackground(added[0].repo, added[0].tmuxSes)

	if got := m.workspace.TabBar.ActiveTab().ID; got != "other" {
		t.Errorf("focus moved to %q", got)
	}
	if m.mode != viewWorkspace {
		t.Errorf("mode changed to %v", m.mode)
	}
	if _, own := m.workspace.Tabs["app+2"]; own {
		t.Fatal("the extra session got a tab of its own")
	}
	panes := m.workspace.Tabs["app"].SplitPane
	if len(panes.Splits) != 2 || panes.Splits[1].SessionName != "hive-app+2" || panes.Splits[1].Label != "+2" {
		t.Fatalf("splits = %+v", panes.Splits)
	}
	if again := m.syncExtraItems(sessions); len(again) != 0 || len(m.items) != 3 {
		t.Errorf("second sync added %d, items %d", len(again), len(m.items))
	}
}

func TestEndedExtraSessionLeavesNoRowTabOrAlert(t *testing.T) {
	m := extraTestModel()
	for _, it := range m.syncExtraItems(liveSessionsNamed("hive-app", "hive-app+2", "hive-other")) {
		m.openTabInBackground(it.repo, it.tmuxSes)
	}

	after := liveSessionsNamed("hive-app", "hive-other")
	m.syncExtraItems(after)

	if len(m.items) != 2 || len(m.workspace.Tabs["app"].SplitPane.Splits) != 1 {
		t.Fatalf("extra row or pane survived: items %d", len(m.items))
	}
	if alerts := DetectDeadSessions(m.items, map[string]bool{"hive-app": true, "hive-other": true}); len(alerts) != 0 {
		t.Errorf("alerts = %v", alerts)
	}
}

func TestAdoptSessionsBindsOutsideSessionOnly(t *testing.T) {
	m := extraTestModel()
	m.items = append(m.items, repoItem{repo: Repo{DirName: "idle", Path: "/r/idle"}})

	got := m.adoptOutsideSessions(liveSessionsNamed("hive-app", "hive-other", "hive-idle"))
	if len(got) != 1 || got[0].repo.DirName != "idle" || got[0].tmuxSes != "hive-idle" {
		t.Fatalf("adopted = %+v", got)
	}
}

func TestExtraSessionIsNotCheckpointed(t *testing.T) {
	m := model{items: []repoItem{{repo: Repo{DirName: "app+2"}, status: statusClaude, tmuxSes: "hive-app+2", isExtraSession: true}}}
	if st := m.captureState(); len(st.Sessions) != 0 {
		t.Errorf("captured %v", st.Sessions)
	}
}

func TestRepoForDirPicksTheNearestRepo(t *testing.T) {
	root := t.TempDir()
	wt := filepath.Join(root, "app", ".worktrees", "split-1")
	sub := filepath.Join(wt, "ui")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	repos := []Repo{{DirName: "app", Path: filepath.Join(root, "app")}, {DirName: "app-wt-split-1", Path: wt}}

	for dir, want := range map[string]string{sub: "app-wt-split-1", filepath.Join(root, "app"): "app"} {
		if r, ok := repoForDir(repos, dir); !ok || r.DirName != want {
			t.Errorf("repoForDir(%s) = %q %v, want %q", dir, r.DirName, ok, want)
		}
	}
	if _, ok := repoForDir(repos, root); ok {
		t.Error("the repos directory itself is not a repo")
	}
}

func TestTaggedSessionWinsOverFolder(t *testing.T) {
	if got := environValue("A=1\x00HIVE_SESSION=hive-app+2\x00B=2", sessionEnvVar); got != "hive-app+2" {
		t.Errorf("environValue = %q", got)
	}
	t.Setenv(sessionEnvVar, "hive-app+2")
	var p statuslinePayload
	p.Workspace.ProjectDir = "/r/app"
	if got := payloadTmuxSession(p); got != "hive-app+2" {
		t.Errorf("payloadTmuxSession = %q", got)
	}
}

func TestReconnectAfterExtraEndsKeepsRowsInStep(t *testing.T) {
	m := extraTestModel()
	m.syncExtraItems(liveSessionsNamed("hive-app", "hive-app+2", "hive-other"))
	m.filtered = m.allIndices()
	m.rebuildDisplayOrder()

	m.syncExtraItems(liveSessionsNamed("hive-app", "hive-other"))
	m.filtered = m.allIndices()
	m.rebuildDisplayOrder()

	if len(m.displayOrder) != 2 {
		t.Errorf("displayOrder = %v", m.displayOrder)
	}
}

func TestWorktreeMadeAfterStartupGetsARow(t *testing.T) {
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "late")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := model{workspace: ui.NewWorkspaceView(), items: []repoItem{{repo: Repo{DirName: "app", Short: "APP", Path: repo}}}}

	sessions := liveSessionsNamed("hive-app-wt-late+2")
	m.discoverNewWorktrees(sessions)
	m.discoverNewWorktrees(sessions)

	if len(m.items) != 2 || m.items[1].repo.DirName != "app-wt-late" {
		t.Fatalf("items = %+v", m.items)
	}
	if added := m.syncExtraItems(sessions); len(added) != 1 || added[0].repo.IsWorktree {
		t.Fatalf("added = %+v", added)
	}
}

func TestAdoptedSessionReplacesTheRemotePane(t *testing.T) {
	m := extraTestModel()
	m.items = append(m.items, repoItem{repo: Repo{DirName: "rc", Short: "RC"}, status: statusRemote, tmuxSes: "hive-rc-rc"})
	m.workspace.OpenTab("rc", "RC", "hive-rc-rc", "main")

	for _, it := range m.adoptOutsideSessions(liveSessionsNamed("hive-app", "hive-other", "hive-rc")) {
		m.openTabInBackground(it.repo, it.tmuxSes)
	}

	splits := m.workspace.Tabs["rc"].SplitPane.Splits
	if len(splits) != 1 || splits[0].SessionName != "hive-rc" {
		t.Fatalf("splits = %+v", splits)
	}
}

func TestRepoForDirFindsTheRepoOfAWorktreeKeptOutsideIt(t *testing.T) {
	root := t.TempDir()
	repo, outside := filepath.Join(root, "app"), filepath.Join(root, "elsewhere")
	for _, args := range [][]string{
		{"init", "-q", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "init"},
		{"-C", repo, "worktree", "add", "-q", outside},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if r, ok := repoForDir([]Repo{{DirName: "app", Path: repo}}, outside); !ok || r.DirName != "app" {
		t.Errorf("repoForDir = %q %v", r.DirName, ok)
	}
}

func worktreeWithExtra() model {
	m := model{
		workspace: ui.NewWorkspaceView(),
		manager:   ui.NewManagerView(),
		items: []repoItem{
			{repo: Repo{DirName: "app", Short: "APP", Path: "/r/app"}},
			{repo: Repo{DirName: "app-wt-x", Parent: "app", IsWorktree: true, WorktreeBranch: "x", Path: "/r/app/.worktrees/x"}, status: statusClaude, tmuxSes: "hive-app-wt-x"},
		},
	}
	m.syncExtraItems(liveSessionsNamed("hive-app-wt-x", "hive-app-wt-x+2"))
	return m
}

func TestExtraOfAWorktreeIsAPaneOnTheProjectTabAfterRestart(t *testing.T) {
	m := worktreeWithExtra()
	m.rebuildWorkspaceTabs()

	if len(m.workspace.Tabs) != 1 {
		t.Fatalf("tabs = %d", len(m.workspace.Tabs))
	}
	splits := m.workspace.Tabs["app"].SplitPane.Splits
	if len(splits) != 2 || splits[1].Label != "wt:x+2" {
		t.Fatalf("splits = %+v", splits)
	}
	m.openAsTab(m.items[2].repo, "hive-app-wt-x+2")
	if got := m.workspace.FocusedSessionName(); got != "hive-app-wt-x+2" {
		t.Errorf("focused %q", got)
	}
}

func TestClosingAWorktreePaneSparesAWorktreeStillInUse(t *testing.T) {
	m := worktreeWithExtra()
	if !m.sharesWorktree(m.items[1]) {
		t.Error("the extra session in the same worktree was not seen")
	}
	m.items[2].tmuxSes = ""
	if m.sharesWorktree(m.items[1]) {
		t.Error("a lone worktree session must still clean up")
	}
}
