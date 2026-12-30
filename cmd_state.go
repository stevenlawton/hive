package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/stevenlawton/hive/bus"
)

const stateUsage = `usage: hive state save|restore [file]|watch|install

save      record every tmux session and its claude conversation now
restore   recreate recorded sessions that are not running; never kills anything
watch     restore once after a reboot, then keep the record current, and while
          no TUI is open serve the web UI and run the bus
install   run watch as a systemd user service from boot
`

const (
	stateInterval = 10 * time.Second
	stateUnit     = "hive.service"
)

func runStateCmd(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, stateUsage)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return stateFail(err)
	}
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		return stateFail(err)
	}
	store, err := OpenStateStore()
	if err != nil {
		return stateFail(err)
	}

	switch {
	case args[0] == "save" && len(args) == 1:
		st, err := collectState(store)
		if err == nil {
			st = withoutSkipped(cfg, st)
			err = store.Record(st)
		}
		if err != nil {
			return stateFail(err)
		}
		printState(st)
	case args[0] == "restore" && len(args) <= 2:
		file := store.path()
		if len(args) == 2 {
			file = args[1]
		}
		st, ok := loadStateFile(file)
		if !ok {
			return stateFail(fmt.Errorf("nothing recorded in %s", file))
		}
		restoreSessions(cfg, st, os.Stdout)
	case args[0] == "watch" && len(args) == 1:
		watchState(cfg, store)
	case args[0] == "install" && len(args) == 1:
		if err := installStateUnit(home); err != nil {
			return stateFail(err)
		}
	default:
		fmt.Fprint(os.Stderr, stateUsage)
		return 2
	}
	return 0
}

func stateFail(err error) int {
	fmt.Fprintf(os.Stderr, "hive state: %v\n", err)
	return 1
}

func watchState(cfg *Config, store *StateStore) {
	if st, ok := store.Load(); ok && st.Boot != bootID() {
		waitForNetwork(time.Minute)
		restoreSessions(cfg, st, os.Stdout)
		time.Sleep(stateInterval)
	}
	lastErr := ""
	var headless headlessHive
	for ; ; time.Sleep(stateInterval) {
		if shuttingDown() {
			continue
		}
		headless.runWhileNoTUI(cfg, store)
		runLoops(time.Now())
		if !tuiRunning() {
			if _, err := drainSleepers(openSleepStore(), tmuxSleepOps(store)); err != nil {
				fmt.Fprintf(os.Stderr, "hive state: %v\n", err)
			}
		}
		st, err := collectState(store)
		if err == nil && !shuttingDown() {
			err = store.Record(withoutSkipped(cfg, st))
		}
		if msg := fmt.Sprint(err); err != nil && msg != lastErr {
			fmt.Fprintf(os.Stderr, "hive state: %s\n", msg)
			lastErr = msg
		}
	}
}

func tuiRunning() bool {
	out, err := tmuxOutput("list-clients", "-F", "#{session_name}")
	return err == nil && slices.Contains(strings.Split(strings.TrimSpace(out), "\n"), "__hive_control__")
}

type headlessHive struct {
	bus *busRuntime
	web *http.Server

	stopRelay func()
}

func (h *headlessHive) runWhileNoTUI(cfg *Config, store *StateStore) {
	if tuiRunning() {
		if h.bus != nil {
			h.bus.Stop()
			h.bus = nil
		}
		if h.web != nil {
			_ = h.web.Close()
			h.web = nil
			h.stopRelay()
		}
		return
	}
	if cfg.WebPort > 0 {
		st, _ := store.Load()
		tabs := savedTabs(st, listedRepos(cfg))
		publishedTabs.Store(&tabs)
		if h.web == nil {
			if h.web = serveWebIfFree(cfg.WebPort); h.web != nil {
				h.stopRelay = startPingRelay()
			}
		}
	}
	if h.bus != nil {
		return
	}
	b, err := bus.Open("steve")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hive state: bus unavailable: %v\n", err)
		return
	}
	h.bus = newBusRuntime(b)
	h.bus.SetSocketTargets(cfg.BusSocketTargets)
	h.bus.SetPeerSource(func() []bus.Peer {
		st, _ := store.Load()
		return savedPeers(st)
	})
	h.bus.Start()
}

func savedTabs(st SavedState, repos []Repo) []liveTab {
	bySession := map[string]Repo{}
	for _, r := range repos {
		bySession[TmuxSessionName(r.DirName, false)] = r
	}
	tabs := []liveTab{}
	index := map[string]int{}
	for _, s := range st.Sessions {
		name := s.Name
		if base, _, extra := splitExtraKey(name); extra {
			name = base
		}
		repo, ok := bySession[name]
		isNamed := ok
		if !ok && s.Kind == kindClaude {
			if i := slices.IndexFunc(repos, func(r Repo) bool { return r.Path == s.Cwd }); i >= 0 {
				repo, ok = repos[i], true
			}
		}
		if !ok {
			continue
		}
		parent, label := parentRepo(repos, repo), repo.Short
		if repo.IsWorktree {
			label = "wt:" + repo.WorktreeBranch
		}
		if !isNamed {
			label = strings.TrimPrefix(s.Name, "hive-")
		}
		i, ok := index[parent.DirName]
		if !ok {
			i = len(tabs)
			index[parent.DirName] = i
			tabs = append(tabs, liveTab{ID: parent.DirName, repoPath: parent.Path})
		}
		tabs[i].Panes = append(tabs[i].Panes, livePane{Session: s.Name, Label: label})
	}
	return tabs
}

func savedPeers(st SavedState) []bus.Peer {
	var peers []bus.Peer
	for _, s := range st.Sessions {
		if _, _, extra := splitExtraKey(s.Name); extra || (s.Kind != kindClaude && s.Kind != kindRemote) {
			continue
		}
		if _, err := os.Stat(s.Cwd); err != nil {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(s.Name, "hive-"), "rc-")
		peers = append(peers, bus.Peer{Name: "wt:" + name, Path: s.Cwd})
	}
	return peers
}

func waitForNetwork(limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	for ctx.Err() == nil {
		if _, err := net.DefaultResolver.LookupHost(ctx, "api.anthropic.com"); err == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
}

func shuttingDown() bool {
	for _, args := range [][]string{{"is-system-running"}, {"--user", "is-system-running"}} {
		out, _ := exec.Command("systemctl", args...).Output()
		if strings.TrimSpace(string(out)) == "stopping" {
			return true
		}
	}
	return false
}

func stateUnitText(exe, path string) string {
	return fmt.Sprintf(`[Unit]
Description=hive: restore and record tmux sessions, serve the web UI

[Service]
ExecStart="%s" state watch
Restart=on-failure
KillMode=process
Environment=LANG=C.UTF-8
Environment="PATH=%s"

[Install]
WantedBy=default.target
`, exe, strings.ReplaceAll(path, "%", "%%"))
}

func stateUnitPath(home string) string {
	return filepath.Join(home, ".config", "systemd", "user", stateUnit)
}

func restartRunningStateUnit(home string) {
	if _, err := os.Stat(stateUnitPath(home)); err != nil {
		return
	}
	_ = exec.Command("systemctl", "--user", "try-restart", stateUnit).Run()
}

func waitForPortHandover(home string, port int) {
	if _, err := os.Stat(stateUnitPath(home)); err != nil {
		return
	}
	for range 15 {
		if ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port)); err == nil {
			_ = ln.Close()
			return
		}
		time.Sleep(2 * time.Second)
	}
}

func installStateUnit(home string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path := stateUnitPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(stateUnitText(exe, os.Getenv("PATH"))), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", stateUnit}, {"restart", stateUnit}} {
		out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("systemctl --user %s: %w: %s", strings.Join(args, " "), err, out)
		}
	}
	fmt.Printf("installed and started %s\n", stateUnit)
	return nil
}

func printState(st SavedState) {
	for _, s := range st.Sessions {
		fmt.Printf("%-8s %-34s %-36s %s\n", s.Kind, s.Name, s.ClaudeID, s.Cwd)
	}
	for _, s := range st.Outside {
		fmt.Printf("outside  %-34s %-36s %s\n", s.Title, s.ClaudeID, s.Cwd)
	}
}
