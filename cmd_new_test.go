package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitT(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func revParse(t *testing.T, dir, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", ref).Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestFreshWorktreesAreSiblingsOnNewBranches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app")
	gitT(t, "init", "-q", "-b", "main", path)
	gitT(t, "-C", path, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "init")
	gitT(t, "-C", path, "branch", "fresh-1")
	gitT(t, "-C", path, "switch", "-q", "-c", "other")
	gitT(t, "-C", path, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "side")
	parent := Repo{DirName: "app", Path: path}
	taken := func(name string) bool { return name == "hive-app-wt-fresh-2" }

	for _, want := range []string{"fresh-3", "fresh-4"} {
		wt, err := addFreshWorktree(parent, taken)
		if err != nil {
			t.Fatal(err)
		}
		if wt.WorktreeBranch != want || wt.Path != filepath.Join(path, ".worktrees", want) || wt.DirName != "app-wt-"+want {
			t.Fatalf("got %+v, want %s", wt, want)
		}
		if _, err := os.Stat(filepath.Join(wt.Path, ".git")); err != nil {
			t.Fatal(err)
		}
		if head, main := revParse(t, wt.Path, "HEAD"), revParse(t, path, "main"); head != main {
			t.Errorf("%s starts at %s, want main %s", want, head, main)
		}
	}
}

func TestFreshWorktreeSessionBecomesAPaneOnTheProjectTab(t *testing.T) {
	path := t.TempDir()
	wt := filepath.Join(path, ".worktrees", "fresh-1")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := extraTestModel()
	m.items[0].repo.Path = path
	sessions := liveSessionsNamed("hive-app", "hive-other", "hive-app-wt-fresh-1")

	m.discoverNewWorktrees(sessions)
	for _, it := range m.adoptOutsideSessions(sessions) {
		m.openTabInBackground(it.repo, it.tmuxSes)
	}

	splits := m.workspace.Tabs["app"].SplitPane.Splits
	if len(splits) != 2 || splits[1].SessionName != "hive-app-wt-fresh-1" || splits[1].Label != "wt:fresh-1" {
		t.Fatalf("splits = %+v", splits)
	}
	if got := m.workspace.TabBar.ActiveTab().ID; got != "other" {
		t.Errorf("focus moved to %q", got)
	}
}
