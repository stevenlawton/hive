package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	kindClaude  = "claude"
	kindRemote  = "remote"
	kindCommand = "command"
	kindShell   = "shell"
)

// SavedSession is one tmux session, with enough to recreate it.
type SavedSession struct {
	Name           string `json:"name"`
	Cwd            string `json:"cwd"`
	Kind           string `json:"kind"`
	ClaudeID       string `json:"claude_id,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	Command        string `json:"command,omitempty"`
	Title          string `json:"title,omitempty"`
}

// SavedState is the live record of the running sessions. Outside lists claude
// conversations running in no tmux session; a restore gives each one.
type SavedState struct {
	SavedAt  time.Time      `json:"saved_at"`
	Boot     string         `json:"boot"`
	Server   string         `json:"server"`
	Sessions []SavedSession `json:"sessions"`
	Outside  []SavedSession `json:"outside,omitempty"`
}

// StateStore persists a SavedState at ~/.config/hive/state.json.
type StateStore struct {
	dir string
}

func OpenStateStore() (*StateStore, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".config", "hive")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return newStateStore(dir), nil
}

func newStateStore(dir string) *StateStore {
	return &StateStore{dir: dir}
}

// Save writes the checkpoint, replacing any previous one.
func (s *StateStore) Save(st SavedState) error {
	if s == nil {
		return nil
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "state-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path())
}

// Load returns the record, and false when there is nothing usable in it.
func (s *StateStore) Load() (SavedState, bool) {
	if s == nil {
		return SavedState{}, false
	}
	return loadStateFile(s.path())
}

func loadStateFile(path string) (SavedState, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SavedState{}, false
	}
	var st SavedState
	if err := json.Unmarshal(data, &st); err != nil || len(st.Sessions) == 0 {
		return SavedState{}, false
	}
	return st, true
}

// Record writes st. An empty result from a different tmux server is ignored,
// and whenever a session drops out the old record is copied to state-history.
func (s *StateStore) Record(st SavedState) error {
	old, ok := s.Load()
	if ok {
		otherServer := old.Boot != st.Boot || old.Server != st.Server
		if len(st.Sessions) == 0 && otherServer {
			return nil
		}
		if otherServer || dropsSession(old, st) {
			if err := s.archive(); err != nil {
				return err
			}
		}
		same := old
		same.SavedAt = st.SavedAt
		if reflect.DeepEqual(same, st) {
			return nil
		}
	}
	return s.Save(st)
}

const stateHistoryLimit = 50

func dropsSession(old, st SavedState) bool {
	now := map[string]bool{}
	for _, s := range st.Sessions {
		now[s.Name+" "+s.ClaudeID] = true
	}
	return slices.ContainsFunc(old.Sessions, func(s SavedSession) bool { return !now[s.Name+" "+s.ClaudeID] })
}

func (s *StateStore) historyDir() string {
	return filepath.Join(s.dir, "state-history")
}

func (s *StateStore) archive() error {
	data, err := os.ReadFile(s.path())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.historyDir(), 0o700); err != nil {
		return err
	}
	name := time.Now().Format("20060102-150405.000000") + ".json"
	if err := os.WriteFile(filepath.Join(s.historyDir(), name), data, 0o600); err != nil {
		return err
	}
	old, err := filepath.Glob(filepath.Join(s.historyDir(), "*.json"))
	if err != nil {
		return err
	}
	slices.Sort(old)
	for ; len(old) > stateHistoryLimit; old = old[1:] {
		if err := os.Remove(old[0]); err != nil {
			return err
		}
	}
	return nil
}

func (s *StateStore) path() string {
	return filepath.Join(s.dir, "state.json")
}

type tmuxPane struct {
	server, session, id, cwd, command, start string
}

type liveClaude struct {
	pane    string
	entry   SavedSession
	started int64
}

func tmuxPanes() ([]tmuxPane, error) {
	out, err := tmuxOutput("-u", "list-panes", "-a", "-F",
		"#{pid}\t#{session_name}\t#{pane_id}\t#{pane_current_path}\t#{pane_current_command}\t#{pane_start_command}")
	if err != nil {
		return nil, fmt.Errorf("tmux list-panes: %w", err)
	}
	return parsePanes(out), nil
}

func parsePanes(out string) []tmuxPane {
	var panes []tmuxPane
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 {
			continue
		}
		start := f[5]
		if unquoted, err := strconv.Unquote(start); err == nil {
			start = unquoted
		}
		panes = append(panes, tmuxPane{f[0], f[1], f[2], f[3], f[4], start})
	}
	return panes
}

func liveClaudes(panes []tmuxPane) []liveClaude {
	paneCwd := map[string]string{}
	for _, p := range panes {
		paneCwd[p.id] = p.cwd
	}
	files, _ := filepath.Glob(filepath.Join(sessionsDir(), "*.json"))
	var out []liveClaude
	for _, file := range files {
		m, ok := readSessionFile(file)
		if !ok || !isInteractiveClaude(m.PID) {
			continue
		}
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", m.PID))
		if err != nil || (m.ProcStart != "" && m.ProcStart != procStartTime(string(stat))) {
			continue
		}
		pane := m.Tmux[strings.LastIndex(m.Tmux, ".")+1:]
		cmdline, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", m.PID))
		entry := SavedSession{
			Kind:           kindClaude,
			Cwd:            m.CWD,
			Title:          m.Name,
			PermissionMode: flagValue(strings.Split(string(cmdline), "\x00"), "--permission-mode"),
		}
		if cwd, ok := resumeDir(claudeProjectsDir(), m.SessionID, paneCwd[pane], m.CWD); ok {
			entry.ClaudeID, entry.Cwd = m.SessionID, cwd
		}
		out = append(out, liveClaude{pane: pane, entry: entry, started: m.StartedAt})
	}
	slices.SortFunc(out, func(a, b liveClaude) int { return cmp.Compare(a.started, b.started) })
	return out
}

func flagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, flag+"="); ok {
			return v
		}
	}
	return ""
}

// resumeDir is the folder claude --resume has to run in: the one its
// transcript is filed under. ok is false when there is no transcript yet.
func resumeDir(projectDir, id string, candidates ...string) (string, bool) {
	paths, _ := filepath.Glob(filepath.Join(projectDir, "*", id+".jsonl"))
	if len(paths) == 0 {
		return "", false
	}
	for _, c := range candidates {
		if c != "" && projectDirName(c) == filepath.Base(filepath.Dir(paths[0])) {
			return c, true
		}
	}
	conv, err := readConversation(paths[0], "", "")
	return conv.CWD, err == nil && conv.CWD != ""
}

func buildState(panes []tmuxPane, claudes []liveClaude, prev SavedState) SavedState {
	var st SavedState
	before := map[string]SavedSession{}
	for _, s := range prev.Sessions {
		before[s.Name] = s
	}
	byPane := map[string]SavedSession{}
	for _, c := range claudes {
		if _, ok := byPane[c.pane]; !ok {
			byPane[c.pane] = c.entry
		}
	}

	index := map[string]int{}
	used := map[string]bool{}
	for _, p := range panes {
		st.Server = p.server
		if p.session == "__hive_control__" {
			continue
		}
		entry, isClaude := byPane[p.id]
		switch {
		case isClaude:
			used[p.id] = true
		case p.command == "claude" && strings.HasPrefix(p.session, TmuxSessionName("", true)):
			entry = SavedSession{Kind: kindRemote, Cwd: p.cwd}
		case p.command == "claude" && before[p.session].Kind == kindClaude:
			entry = before[p.session]
		case p.start != "":
			entry = SavedSession{Kind: kindCommand, Cwd: p.cwd, Command: p.start}
		default:
			entry = SavedSession{Kind: kindShell, Cwd: p.cwd}
		}
		entry.Name = p.session
		if i, ok := index[p.session]; ok {
			if isClaude && st.Sessions[i].Kind != kindClaude {
				st.Sessions[i] = entry
			}
			continue
		}
		index[p.session] = len(st.Sessions)
		st.Sessions = append(st.Sessions, entry)
	}
	for _, c := range claudes {
		if !used[c.pane] && c.pane == "" {
			st.Outside = append(st.Outside, c.entry)
		}
	}
	return st
}

func bootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

func collectState(store *StateStore) (SavedState, error) {
	panes, err := tmuxPanes()
	if err != nil {
		return SavedState{}, err
	}
	prev, _ := store.Load()
	st := buildState(panes, liveClaudes(panes), prev)
	st.SavedAt, st.Boot = time.Now(), bootID()
	return st, nil
}

// restoreSessions recreates the recorded sessions that are not running and
// returns how many it started.
func restoreSessions(cfg *Config, st SavedState, out io.Writer) int {
	running := resumer{sessionDir: sessionsDir(), procDir: "/proc"}.running
	restored := 0
	for _, s := range append(slices.Clone(st.Sessions), nameOutside(cfg, st)...) {
		if s.Name == "" || TmuxHasSession(s.Name) {
			continue
		}
		if err := startSaved(cfg, s, running); err != nil {
			fmt.Fprintf(out, "not restored %s: %v\n", s.Name, err)
			continue
		}
		fmt.Fprintf(out, "restored %s in %s\n", s.Name, s.Cwd)
		restored++
	}
	return restored
}

// nameOutside gives each conversation that had no tmux session a free name,
// skipping those already running again.
func nameOutside(cfg *Config, st SavedState) []SavedSession {
	if len(st.Outside) == 0 {
		return nil
	}
	repos := listedRepos(cfg)
	running := resumer{sessionDir: sessionsDir(), procDir: "/proc"}.running
	taken := map[string]bool{}
	for _, s := range st.Sessions {
		taken[s.Name] = true
	}
	var out []SavedSession
	for _, s := range st.Outside {
		if up, err := running(s.ClaudeID); s.ClaudeID == "" || up || err != nil {
			continue
		}
		dir := filepath.Base(s.Cwd)
		if repo, ok := repoForDir(repos, s.Cwd); ok {
			dir = repo.DirName
		}
		s.Name = nextSessionName(dir, func(n string) bool { return taken[n] || TmuxHasSession(n) })
		taken[s.Name] = true
		out = append(out, s)
	}
	return out
}

func startSaved(cfg *Config, s SavedSession, running func(string) (bool, error)) error {
	for repo, c := range cfg.ActiveConnectors {
		if s.Name == TmuxSessionName(repo, false) {
			return StartConnectorSession(s.Name, c)
		}
	}
	if s.ClaudeID != "" {
		if up, err := running(s.ClaudeID); err != nil {
			return err
		} else if up {
			return fmt.Errorf("conversation %s is already running", s.ClaudeID)
		}
	}
	if fi, err := os.Stat(s.Cwd); err != nil || !fi.IsDir() {
		return fmt.Errorf("folder %q is gone", s.Cwd)
	}
	switch s.Kind {
	case kindRemote:
		return TmuxNewSessionWithCmd(s.Name, s.Cwd, claudeCommand("remote-control"))
	case kindCommand:
		return TmuxNewSessionWithCmd(s.Name, s.Cwd, s.Command)
	}
	if err := tmuxRun(tmuxNewSessionEnvArgs(s.Name, s.Cwd, []string{sessionEnvVar + "=" + s.Name})...); err != nil {
		return fmt.Errorf("tmux new-session: %w", err)
	}
	if s.Kind != kindClaude {
		return nil
	}
	return TmuxSendKeys(s.Name, savedClaudeCommand(s))
}

func savedClaudeCommand(s SavedSession) string {
	var args []string
	if s.ClaudeID != "" {
		args = append(args, "--resume", shellQuote(s.ClaudeID))
	}
	if s.PermissionMode != "" {
		args = append(args, "--permission-mode", shellQuote(s.PermissionMode))
	}
	return claudeCommand(strings.Join(args, " "))
}

func (m *model) restoreState(st SavedState) int {
	restored := restoreSessions(m.cfg, st, io.Discard)
	if restored > 0 {
		m.reconnectSessions()
	}
	return restored
}

// pendingRestore reports whether the record has sessions that are not
// currently running — the only case worth prompting about.
func pendingRestore(st SavedState) bool {
	for _, sess := range st.Sessions {
		if sess.Name != "" && !TmuxHasSession(sess.Name) {
			return true
		}
	}
	return false
}

// Summary renders the checkpoint for the restore prompt: one line per repo
// with its session count, newest repos last so the order is stable.
func (st SavedState) Summary() string {
	byRepo := map[string]int{}
	for _, sess := range st.Sessions {
		base, _, ok := splitExtraKey(sess.Name)
		if !ok {
			base = sess.Name
		}
		byRepo[base]++
	}
	repos := make([]string, 0, len(byRepo))
	for r := range byRepo {
		repos = append(repos, r)
	}
	sort.Strings(repos)

	var b strings.Builder
	fmt.Fprintf(&b, "Saved %s\n\n", st.SavedAt.Format("2 Jan 15:04"))
	for _, r := range repos {
		if n := byRepo[r]; n > 1 {
			fmt.Fprintf(&b, "  %s  (%d sessions)\n", r, n)
		} else {
			fmt.Fprintf(&b, "  %s\n", r)
		}
	}
	fmt.Fprintf(&b, "\nRestore all %d? (y/n)", len(st.Sessions))
	return b.String()
}
