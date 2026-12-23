package main

import (
	"context"
	"fmt"
	"net"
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
watch     restore once after a reboot, then keep the record current, serve the
          web UI whenever web_port is free and run the bus while no TUI is open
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
	if cfg.WebPort > 0 {
		go serveWhenFree(cfg.WebPort)
	}
	if st, ok := store.Load(); ok && st.Boot != bootID() {
		waitForNetwork(time.Minute)
		restoreSessions(cfg, st, os.Stdout)
		time.Sleep(stateInterval)
	}
	lastErr := ""
	var headless *busRuntime
	for ; ; time.Sleep(stateInterval) {
		if shuttingDown() {
			continue
		}
		headless = keepBus(cfg, store, headless)
		st, err := collectState(store)
		if err == nil && !shuttingDown() {
			err = store.Record(st)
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

// keepBus runs the bus watcher while no TUI is doing it, so it is never run twice.
func keepBus(cfg *Config, store *StateStore, rt *busRuntime) *busRuntime {
	if tuiRunning() {
		if rt != nil {
			rt.Stop()
		}
		return nil
	}
	if rt != nil {
		return rt
	}
	b, err := bus.Open("steve")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hive state: bus unavailable: %v\n", err)
		return nil
	}
	rt = newBusRuntime(b)
	rt.SetSocketTargets(cfg.BusSocketTargets)
	rt.SetPeerSource(func() []bus.Peer {
		st, _ := store.Load()
		return savedPeers(st)
	})
	rt.Start()
	return rt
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

func stateUnitText(exe string) string {
	return fmt.Sprintf(`[Unit]
Description=hive: restore and record tmux sessions, serve the web UI

[Service]
ExecStart="%s" state watch
Restart=on-failure
KillMode=process
Environment=LANG=C.UTF-8
Environment=PATH=%%h/.local/bin:/usr/local/bin:/usr/bin:/bin

[Install]
WantedBy=default.target
`, exe)
}

func stateUnitPath(home string) string {
	return filepath.Join(home, ".config", "systemd", "user", stateUnit)
}

// restartStateUnit moves an installed service onto the current build and
// reports whether it is running, and so owns the web port.
func restartStateUnit(home string) bool {
	if _, err := os.Stat(stateUnitPath(home)); err != nil {
		return false
	}
	_ = exec.Command("systemctl", "--user", "try-restart", stateUnit).Run()
	return exec.Command("systemctl", "--user", "is-active", "--quiet", stateUnit).Run() == nil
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
	if err := os.WriteFile(path, []byte(stateUnitText(exe)), 0o644); err != nil {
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
