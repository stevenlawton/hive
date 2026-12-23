package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const newUsage = `usage: hive new [dir]

Start a new claude session, in a new git worktree, for the repo containing dir,
default the current directory. A folder that is not a git repo gets a second
session in the folder itself. Existing sessions are left running.
`

func runNewCmd(args []string) int {
	if len(args) > 1 || (len(args) == 1 && args[0] != "" && args[0][0] == '-') {
		fmt.Fprint(os.Stderr, newUsage)
		return 2
	}
	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}
	home, _ := os.UserHomeDir()
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "hive new: %v\n", err)
		return 1
	}
	if err := newSession(cfg, dir, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "hive new: %v\n", err)
		return 1
	}
	return 0
}

func newSession(cfg *Config, dir string, out io.Writer) error {
	var repos []Repo
	for _, r := range DiscoverRepos(cfg) {
		if r.IsCollection {
			continue
		}
		repos = append(repos, r)
		repos = append(repos, DiscoverWorktrees(r)...)
	}
	repo, ok := repoForDir(repos, dir)
	if !ok {
		return fmt.Errorf("%s is not in a repo that hive lists", dir)
	}

	if repo.IsWorktree {
		for _, r := range repos {
			if r.DirName == repo.Parent {
				repo = r
				break
			}
		}
	}

	claudeArgs := ""
	if repo.Yolo {
		claudeArgs = "--permission-mode bypassPermissions"
	}
	line := claudeCommand(claudeArgs)
	path := repo.Path
	var name string
	undo := func() {}
	if _, err := os.Stat(filepath.Join(repo.Path, ".git")); err != nil {
		name = nextSessionName(repo.DirName, TmuxHasSession)
	} else {
		wt, err := addFreshWorktree(repo, TmuxHasSession)
		if err != nil {
			return err
		}
		undo = func() { removeWorktree(wt) }
		path = wt.Path
		name = TmuxSessionName(wt.DirName, false)
		line = worktreeLaunchLine(worktreeLaunch{
			ScriptPresent: hasWorktreeInitScript(repo.Path),
			Enabled:       repo.WorktreeInit,
			ParentPath:    repo.Path,
			Branch:        wt.WorktreeBranch,
			DirName:       repo.DirName,
			ClaudeCmd:     line,
		})
	}

	if err := tmuxRun(tmuxNewSessionEnvArgs(name, path, []string{sessionEnvVar + "=" + name})...); err != nil {
		undo()
		return fmt.Errorf("tmux new-session %s: %w", name, err)
	}
	if err := TmuxSendKeys(name, line); err != nil {
		return fmt.Errorf("start claude in %s: %w", name, err)
	}
	fmt.Fprintf(out, "started %s in %s\n", name, path)
	return nil
}

func baseBranch(repoPath string) string {
	for _, b := range []string{"main", "master"} {
		if exec.Command("git", "-C", repoPath, "rev-parse", "--verify", "--quiet", "refs/heads/"+b).Run() == nil {
			return b
		}
	}
	return "HEAD"
}

func addFreshWorktree(parent Repo, hasSession func(string) bool) (Repo, error) {
	for n := 1; ; n++ {
		branch := fmt.Sprintf("fresh-%d", n)
		wt := Repo{
			DirName:        parent.DirName + "-wt-" + branch,
			Path:           filepath.Join(parent.Path, ".worktrees", branch),
			IsWorktree:     true,
			WorktreeBranch: branch,
			Parent:         parent.DirName,
		}
		if _, err := os.Stat(wt.Path); err == nil {
			continue
		}
		if exec.Command("git", "-C", parent.Path, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil {
			continue
		}
		if hasSession(TmuxSessionName(wt.DirName, false)) {
			continue
		}
		if msg, err := exec.Command("git", "-C", parent.Path, "worktree", "add", "-b", branch, wt.Path, baseBranch(parent.Path)).CombinedOutput(); err != nil {
			return Repo{}, fmt.Errorf("worktree add %s: %w: %s", branch, err, strings.TrimSpace(string(msg)))
		}
		return wt, nil
	}
}

func repoForDir(repos []Repo, dir string) (Repo, bool) {
	byPath := make(map[string]Repo, len(repos))
	for _, r := range repos {
		byPath[resolvePath(r.Path)] = r
	}
	for _, start := range []string{dir, mainWorktree(dir)} {
		for p := resolvePath(start); ; p = filepath.Dir(p) {
			if r, ok := byPath[p]; ok {
				return r, true
			}
			if p == filepath.Dir(p) {
				break
			}
		}
	}
	return Repo{}, false
}

func resolvePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return p
}
