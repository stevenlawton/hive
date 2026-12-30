package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/stevenlawton/hive/bus"

	tea "charm.land/bubbletea/v2"
)

func main() {
	// Drop any Claude Code session vars inherited from a parent claude
	// process, so sessions hive spawns start as top-level, not children.
	for _, kv := range os.Environ() {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "CLAUDE_CODE_") {
			os.Unsetenv(k)
		}
	}

	// CLI subcommand dispatch — must come before the TUI opens.
	if len(os.Args) > 1 && os.Args[1] == "bus" {
		os.Exit(runBusCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "todo" {
		os.Exit(runTodoCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "loop" {
		os.Exit(runLoopCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "ping" {
		os.Exit(runPingCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "pair" {
		os.Exit(runPairCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		os.Exit(runServeCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "claude" {
		os.Exit(runClaudeCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "tokens" {
		os.Exit(runTokensCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "new" {
		os.Exit(runNewCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "resume" {
		os.Exit(runResumeCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "state" {
		os.Exit(runStateCmd(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "session-end" {
		if len(os.Args) > 2 && os.Args[2] == "reap" {
			os.Exit(runReapCmd(os.Args[3:]))
		}
		os.Exit(runSessionEndCmd(os.Stdin))
	}

	home, _ := os.UserHomeDir()
	cfgPath := filepath.Join(home, ".config", "hive", "config.yaml")

	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error loading config: %v\n", err)
		os.Exit(1)
	}

	// Serve the backlog alongside the TUI when configured. It runs in its own
	// goroutine and its failures are printed, never fatal: hive is a terminal
	// tool first, and a port already in use must not stop it opening.
	restartRunningStateUnit(home)
	if cfg.WebPort > 0 {
		go func() {
			waitForPortHandover(home, cfg.WebPort)
			serveAlongside(cfg.WebPort)
		}()
	}

	if err := startSessionWatcher(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: session watcher failed to start: %v\n", err)
	}

	// Auto-wire the bus into Claude Code: hooks, CLAUDE.md section, and
	// the native MCP server. All three installers are idempotent and
	// update the binary path in place if it has changed.
	if exe, err := os.Executable(); err == nil {
		if err := bus.InstallClaudeHook(exe); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to install bus hook: %v\n", err)
		}
		if err := bus.InstallClaudeMd(exe); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to install CLAUDE.md section: %v\n", err)
		}
		if err := bus.InstallBusSkill(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to install bus skill: %v\n", err)
		}
		if err := bus.InstallMCPServer(exe); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to install bus MCP server: %v\n", err)
		}
	}

	StartTmuxControl()
	defer StopTmuxControl()

	p := tea.NewProgram(newModel(cfg, cfgPath))
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
