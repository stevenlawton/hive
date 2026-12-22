package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const newUsage = `usage: hive new [dir]

Start a new claude session in the repo (or worktree) containing dir, default
the current directory. Existing sessions are left running.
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

	name := nextSessionName(repo.DirName, TmuxHasSession)
	if err := tmuxRun(tmuxNewSessionEnvArgs(name, repo.Path, []string{sessionEnvVar + "=" + name})...); err != nil {
		return fmt.Errorf("tmux new-session %s: %w", name, err)
	}
	claudeArgs := ""
	if repo.Yolo {
		claudeArgs = "--permission-mode bypassPermissions"
	}
	if err := TmuxSendKeys(name, claudeCommand(claudeArgs)); err != nil {
		return fmt.Errorf("start claude in %s: %w", name, err)
	}
	fmt.Fprintf(out, "started %s in %s\n", name, repo.Path)
	return nil
}

// repoForDir finds the repo containing dir, nearest first. A worktree kept
// outside the repo falls back to the repo it belongs to.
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
