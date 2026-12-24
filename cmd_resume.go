package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const resumeUsage = `usage: hive resume <branch|session-id> [dir]

Resume an old claude conversation in a new hive session, in the folder it started
in. A branch is looked up in the repo containing dir, default the current
directory. If several conversations worked on the branch they are listed and
nothing is started; run again with one of the ids. A conversation that is still
running is refused. Existing sessions are left running.
`

var sessionIDArg = regexp.MustCompile(`^[0-9a-f]{8}[0-9a-f-]*$`)

type conversation struct {
	ID       string
	CWD      string
	Title    string
	LastUsed time.Time
	Hits     int
	headless bool
}

type resumer struct {
	cfg         *Config
	projectDir  string
	sessionDir  string
	procDir     string
	out         io.Writer
	hasSession  func(string) bool
	startClaude func(name, path, line string) error
}

func runResumeCmd(args []string) int {
	if len(args) < 1 || len(args) > 2 || strings.HasPrefix(args[0], "-") || args[0] == "" {
		fmt.Fprint(os.Stderr, resumeUsage)
		return 2
	}
	dir := "."
	if len(args) == 2 {
		dir = args[1]
	}
	home, _ := os.UserHomeDir()
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "hive resume: %v\n", err)
		return 1
	}
	r := newResumer(cfg, os.Stdout)
	if err := r.resume(args[0], dir); err != nil {
		fmt.Fprintf(os.Stderr, "hive resume: %v\n", err)
		return 1
	}
	return 0
}

func newResumer(cfg *Config, out io.Writer) resumer {
	return resumer{
		cfg:        cfg,
		projectDir: claudeProjectsDir(),
		sessionDir: sessionsDir(),
		procDir:    "/proc",
		out:        out,
		hasSession: TmuxHasSession,
		startClaude: func(name, path, line string) error {
			if err := tmuxRun(tmuxNewSessionEnvArgs(name, path, []string{sessionEnvVar + "=" + name})...); err != nil {
				return fmt.Errorf("tmux new-session %s: %w", name, err)
			}
			return TmuxSendKeys(name, line)
		},
	}
}

func (r resumer) resume(target, dir string) error {
	found, err := r.byID(target)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		if found, err = r.byBranch(target, dir); err != nil {
			return err
		}
	}
	switch len(found) {
	case 0:
		return fmt.Errorf("no conversation found for %q", target)
	case 1:
		return r.start(found[0])
	}
	fmt.Fprintf(r.out, "%d conversations match %q, newest first. Nothing started; run hive resume <id> with one of these:\n", len(found), target)
	for _, c := range found {
		state := ""
		if running, err := r.running(c.ID); err != nil {
			state = "  [running state unknown]"
		} else if running {
			state = "  [running]"
		}
		fmt.Fprintf(r.out, "\n%s%s\n  %s\n  last used %s, started in %s", c.ID, state, c.Title, c.LastUsed.Format("2006-01-02 15:04"), c.CWD)
		if c.Hits > 0 {
			fmt.Fprintf(r.out, ", %d steps on the branch", c.Hits)
		}
		fmt.Fprintln(r.out)
	}
	return nil
}

func (r resumer) start(c conversation) error {
	running, err := r.running(c.ID)
	if err != nil {
		return err
	}
	if running {
		return fmt.Errorf("%s is already running", c.ID)
	}
	if fi, err := os.Stat(c.CWD); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s started in %q, which no longer exists", c.ID, c.CWD)
	}
	repos := listedRepos(r.cfg)
	repo, ok := repoForDir(repos, c.CWD)
	if !ok {
		return fmt.Errorf("%s is not in a repo that hive lists", c.CWD)
	}
	args := "--resume " + shellQuote(c.ID)
	if parentRepo(repos, repo).Yolo {
		args += " --permission-mode bypassPermissions"
	}
	name := nextSessionName(repo.DirName, r.hasSession)
	if err := r.startClaude(name, c.CWD, claudeCommand(args)); err != nil {
		return fmt.Errorf("start claude in %s: %w", name, err)
	}
	fmt.Fprintf(r.out, "resumed %s as %s in %s\n", c.ID, name, c.CWD)
	return nil
}

func listedRepos(cfg *Config) []Repo {
	var repos []Repo
	for _, r := range DiscoverRepos(cfg) {
		if r.IsCollection {
			continue
		}
		repos = append(repos, r)
		repos = append(repos, DiscoverWorktrees(r)...)
	}
	return repos
}

func parentRepo(repos []Repo, repo Repo) Repo {
	if repo.IsWorktree {
		for _, r := range repos {
			if r.DirName == repo.Parent {
				return r
			}
		}
	}
	return repo
}

func (r resumer) byID(target string) ([]conversation, error) {
	if !sessionIDArg.MatchString(target) {
		return nil, nil
	}
	paths, err := filepath.Glob(filepath.Join(r.projectDir, "*", target+"*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []conversation
	for _, p := range paths {
		c, err := readConversation(p, "", "")
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	newestFirst(out)
	return out, nil
}

func (r resumer) byBranch(branch, dir string) ([]conversation, error) {
	repos := listedRepos(r.cfg)
	repo, ok := repoForDir(repos, dir)
	if !ok {
		return nil, fmt.Errorf("%s is not in a repo that hive lists", dir)
	}
	root := resolvePath(parentRepo(repos, repo).Path)
	worktree := resolvePath(worktreeForBranch(root, branch))
	roots := []string{root}
	marker := ""
	if rel, err := filepath.Rel(root, worktree); err == nil && worktreeForBranch(root, branch) != "" && rel != "." {
		if strings.HasPrefix(rel, "..") {
			marker = worktree
			roots = append(roots, worktree)
		} else {
			marker = rel
		}
	}

	var paths []string
	for _, base := range roots {
		matches, err := filepath.Glob(filepath.Join(r.projectDir, projectDirName(base)+"*", "*.jsonl"))
		if err != nil {
			return nil, err
		}
		paths = append(paths, matches...)
	}
	slices.Sort(paths)

	var out []conversation
	for _, p := range slices.Compact(paths) {
		c, err := readConversation(p, branch, marker)
		if err != nil {
			return nil, err
		}
		inRepo := slices.ContainsFunc(roots, func(base string) bool {
			return c.CWD == base || strings.HasPrefix(c.CWD, base+string(filepath.Separator))
		})
		if c.Hits > 0 && !c.headless && inRepo {
			out = append(out, c)
		}
	}
	newestFirst(out)
	return out, nil
}

func newestFirst(cs []conversation) {
	slices.SortFunc(cs, func(a, b conversation) int { return b.LastUsed.Compare(a.LastUsed) })
}

func worktreeForBranch(repoPath, branch string) string {
	out, err := exec.Command("git", "-C", repoPath, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return ""
	}
	path := ""
	for _, line := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
		} else if line == "branch refs/heads/"+branch {
			return path
		}
	}
	return ""
}

var notProjectDirChar = regexp.MustCompile(`[^a-zA-Z0-9]`)

func projectDirName(cwd string) string {
	return notProjectDirChar.ReplaceAllString(cwd, "-")
}

type transcriptLine struct {
	CWD         string `json:"cwd"`
	GitBranch   string `json:"gitBranch"`
	Entrypoint  string `json:"entrypoint"`
	AITitle     string `json:"aiTitle"`
	CustomTitle string `json:"customTitle"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type    string          `json:"type"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
}

func readConversation(path, branch, marker string) (conversation, error) {
	c := conversation{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl")}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return c, err
	}
	c.LastUsed = fi.ModTime()

	var mentions, committed *regexp.Regexp
	if marker != "" {
		mentions = regexp.MustCompile(regexp.QuoteMeta(marker) + `($|[^A-Za-z0-9_.-])`)
	}
	if branch != "" {
		committed = regexp.MustCompile(`(^|\n|\\n)\[` + regexp.QuoteMeta(branch) + ` [0-9a-f]{7,}\]`)
	}

	projectDir := filepath.Base(filepath.Dir(path))
	firstCWD, startCWD, aiTitle, customTitle := "", "", "", ""
	sawEntrypoint := false
	needles := [][]byte{[]byte(`"aiTitle"`), []byte(`"customTitle"`)}
	for _, n := range []string{branch, marker} {
		if n != "" {
			needles = append(needles, []byte(n))
		}
	}
	reader := bufio.NewReader(f)
	for {
		raw, readErr := reader.ReadBytes('\n')
		var line transcriptLine
		wanted := startCWD == "" || !sawEntrypoint || slices.ContainsFunc(needles, func(n []byte) bool { return bytes.Contains(raw, n) })
		if wanted && json.Unmarshal(raw, &line) == nil {
			if line.CWD != "" {
				if firstCWD == "" {
					firstCWD = line.CWD
				}
				if startCWD == "" && projectDirName(line.CWD) == projectDir {
					startCWD = line.CWD
				}
			}
			if line.Entrypoint != "" {
				sawEntrypoint = true
				c.headless = c.headless || strings.HasPrefix(line.Entrypoint, "sdk")
			}
			if line.AITitle != "" {
				aiTitle = line.AITitle
			}
			if line.CustomTitle != "" {
				customTitle = line.CustomTitle
			}
			if branch != "" && (line.GitBranch == branch || workedOn(line.Message.Content, mentions, committed)) {
				c.Hits++
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return c, readErr
		}
	}
	if c.CWD = startCWD; c.CWD == "" {
		c.CWD = firstCWD
	}
	if c.Title = customTitle; c.Title == "" {
		c.Title = aiTitle
	}
	if c.Title == "" {
		c.Title = "(untitled)"
	}
	return c, nil
}

func workedOn(content json.RawMessage, mentions, committed *regexp.Regexp) bool {
	var blocks []contentBlock
	if json.Unmarshal(content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		switch b.Type {
		case "tool_use":
			if mentions != nil && mentions.Match(b.Input) {
				return true
			}
		case "tool_result":
			if committed.Match(bytes.TrimPrefix(b.Content, []byte(`"`))) {
				return true
			}
		}
	}
	return false
}

func (r resumer) running(id string) (bool, error) {
	files, err := filepath.Glob(filepath.Join(r.sessionDir, "*.json"))
	if err != nil {
		return false, err
	}
	ownNamespace, _ := os.Readlink(filepath.Join(r.procDir, "self", "ns", "pid"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var s struct {
			PID       int    `json:"pid"`
			SessionID string `json:"sessionId"`
			ProcStart string `json:"procStart"`
			PIDDomain string `json:"pidDomain"`
		}
		if json.Unmarshal(data, &s) != nil || s.SessionID != id || s.PID == 0 {
			continue
		}
		if s.PIDDomain != "" && ownNamespace != "" && !strings.HasSuffix(s.PIDDomain, ownNamespace) {
			return false, fmt.Errorf("cannot tell whether %s is running: its process is in another pid namespace (run hive resume outside the sandbox)", id)
		}
		stat, err := os.ReadFile(filepath.Join(r.procDir, strconv.Itoa(s.PID), "stat"))
		if err != nil {
			continue
		}
		if s.ProcStart == "" || s.ProcStart == procStartTime(string(stat)) {
			return true, nil
		}
	}
	return false, nil
}

func procStartTime(stat string) string {
	fields := strings.Fields(stat[strings.LastIndex(stat, ")")+1:])
	if len(fields) < 20 {
		return ""
	}
	return fields[19]
}
