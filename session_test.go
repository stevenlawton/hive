package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMapTmuxSessionsToItems(t *testing.T) {
	// A repo with both interactive and remote sessions should be marked
	// statusClaude (interactive wins) so a workspace tab gets opened —
	// the remote helper doesn't downgrade the repo.
	items := []repoItem{
		{repo: Repo{DirName: "project-a", Short: "PA"}},
		{repo: Repo{DirName: "project-b", Short: "PB"}},
		{repo: Repo{DirName: "project-c", Short: "PC"}},
	}
	sessions := []TmuxSession{
		{Name: "kl-project-a", RepoKey: "project-a"},
		{Name: "kl-rc-project-a", RepoKey: "project-a", IsRemote: true},
		{Name: "hive-rc-project-c", RepoKey: "project-c", IsRemote: true},
	}

	MapSessionsToItems(items, sessions)

	// project-a has both → interactive wins
	if items[0].status != statusClaude {
		t.Errorf("project-a should be statusClaude (interactive wins), got %d", items[0].status)
	}
	if items[0].tmuxSes != "kl-project-a" {
		t.Errorf("expected kl-project-a, got %s", items[0].tmuxSes)
	}
	// project-b has no sessions
	if items[1].status != statusNone {
		t.Errorf("project-b should have no session, got %d", items[1].status)
	}
	// project-c has only a remote helper → statusRemote
	if items[2].status != statusRemote {
		t.Errorf("project-c should be statusRemote, got %d", items[2].status)
	}
	if items[2].tmuxSes != "hive-rc-project-c" {
		t.Errorf("expected hive-rc-project-c, got %s", items[2].tmuxSes)
	}
}

func TestIsZombieCwd(t *testing.T) {
	// Linux marks a deleted cwd with " (deleted)" suffix in /proc/<pid>/cwd
	if !isZombieCwd("/home/steve/repos/MC/payment-method-migration (deleted)") {
		t.Error("expected deleted-suffix path to be a zombie")
	}
	// Genuinely missing path
	if !isZombieCwd("/definitely/does/not/exist/anywhere") {
		t.Error("expected missing path to be a zombie")
	}
	// Existing path
	if isZombieCwd("/tmp") {
		t.Error("expected /tmp to NOT be a zombie")
	}
}

func TestMapTmuxSessionsToItemsPrefersHivePrefix(t *testing.T) {
	// When both legacy (kl-) and current (hive-) interactive sessions
	// exist for the same repo, prefer the hive- prefix so the session
	// tmuxSes matches what TmuxSessionName() would construct.
	items := []repoItem{
		{repo: Repo{DirName: "polybot", Short: "PB"}},
	}
	sessions := []TmuxSession{
		{Name: "hive-polybot", RepoKey: "polybot"},
		{Name: "kl-polybot", RepoKey: "polybot"},
	}

	MapSessionsToItems(items, sessions)

	if items[0].tmuxSes != "hive-polybot" {
		t.Errorf("expected hive-polybot (non-legacy preferred), got %s", items[0].tmuxSes)
	}
	if items[0].status != statusClaude {
		t.Errorf("expected statusClaude, got %d", items[0].status)
	}
}

func TestRemoteCommandNeverLeavesTheSpawnModeToBeAsked(t *testing.T) {
	plain, repo := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	if got := remoteCommand(repo); !strings.HasSuffix(got, " --spawn=worktree") {
		t.Errorf("git repo: %q", got)
	}
	if got := remoteCommand(plain); !strings.HasSuffix(got, " --spawn=same-dir") {
		t.Errorf("plain folder: %q", got)
	}
}

func TestClaudeCommandRemoteControlSubcommandGetsNoLaunchFlags(t *testing.T) {
	if got := claudeCommand("remote-control"); strings.Contains(got, "--advisor") || !strings.Contains(got, " claude remote-control --permission-mode auto") {
		t.Fatalf("subcommand launch carries interactive flags: %q", got)
	}
	if got := claudeCommand(""); !strings.HasSuffix(got, "claude --advisor opus --model sonnet --remote-control") {
		t.Fatalf("interactive launch missing flags: %q", got)
	}
}
