package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

const loopUsage = `usage: hive loop <command>

  keep <start line>    have hive keep this session running that line
  round                report a finished round
  hibernate <when>     close until 30m, 2h or 07:00 from now, then start fresh
  stop [session]       close its Claude once idle and stop keeping it
  list                 show the loops
`

func callerTmuxSession() (string, error) {
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return "", fmt.Errorf("this only works inside a tmux session that hive started")
	}
	out, err := tmuxOutput("display-message", "-p", "-t", pane, "#{session_name}")
	name := strings.TrimSpace(out)
	switch {
	case err != nil:
		return "", err
	case isRemoteSession(name):
		return "", fmt.Errorf("%s is a phone-start server, so restarting it would kill that; start the loop in an ordinary session", name)
	case !strings.HasPrefix(name, tmuxPrefix):
		return "", fmt.Errorf("%s is not a hive session", name)
	}
	return name, nil
}

func parseWake(arg string, now time.Time) (time.Time, error) {
	if d, err := time.ParseDuration(arg); err == nil && d > 0 {
		return now.Add(d), nil
	}
	clock, err := time.ParseInLocation("15:04", arg, now.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a length of time (30m, 2h) or a time (07:00)", arg)
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, now.Location())
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return at, nil
}

func overWrapUp(session string) (float64, bool) {
	cfg, err := loadHiveConfig()
	if err != nil {
		return 0, false
	}
	meta, ok := findClaudeUnder(panePIDs()[session], sessionsDir())
	s, seen := readSessionSnapshots(cfg.Telemetry, time.Now())[session]
	if !ok || !seen || s.SessionID != meta.SessionID {
		return 0, false
	}
	return s.CtxPct, s.CtxPct >= cfg.Telemetry.WrapupAtPct
}

func runLoopCmd(args []string) int {
	if err := loopCmd(args); err != nil {
		fmt.Fprintf(os.Stderr, "hive loop: %v\n", err)
		return 1
	}
	return 0
}

func loopCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("no command\n%s", loopUsage)
	}
	if args[0] == "list" {
		loops := loadLoops()
		for _, name := range slices.Sorted(maps.Keys(loops)) {
			l := loops[name]
			state := "running"
			switch {
			case l.Stopping:
				state = "stopping"
			case l.GaveUp != "":
				state = "stopped: " + l.GaveUp
			case !l.WakeAt.IsZero():
				state = "hibernating until " + l.WakeAt.Local().Format("2 Jan 15:04")
			}
			fmt.Printf("%s  %s  %s\n", name, state, l.Start)
		}
		return nil
	}
	if args[0] == "stop" && len(args) == 2 {
		return stopLoop(args[1])
	}
	session, err := callerTmuxSession()
	if err != nil {
		return err
	}
	kept := func(found bool, err error) error {
		if err == nil && !found {
			err = fmt.Errorf("%s is not a loop hive keeps", session)
		}
		return err
	}
	switch {
	case args[0] == "keep" && len(args) > 1:
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		if meta, ok := findClaudeUnder(panePIDs()[session], sessionsDir()); ok && meta.CWD != "" {
			cwd = meta.CWD
		}
		start := strings.Join(args[1:], " ")
		if strings.ContainsAny(start, "\r\n") {
			return fmt.Errorf("the start line must be one line")
		}
		if err := updateLoops(func(loops map[string]keptLoop) {
			loops[session] = keptLoop{Session: session, Cwd: cwd, Start: start, Restart: true, Launched: time.Now()}
		}); err != nil {
			return err
		}
		_ = clearPing(loopPingID(session))
		fmt.Printf("hive now keeps this loop. End your turn now: once you are idle it starts fresh with %q.\n", start)
	case args[0] == "round" && len(args) == 1:
		pct, over := overWrapUp(session)
		if err := kept(editLoop(session, func(l *keptLoop) { l.Restart = l.Restart || over })); err != nil {
			return err
		}
		if over {
			fmt.Printf("Context is at %.0f%%. End your turn now; hive starts you fresh.\n", pct)
		} else {
			fmt.Println("Carry on.")
		}
	case args[0] == "hibernate" && len(args) == 2:
		at, err := parseWake(args[1], time.Now())
		if err != nil {
			return err
		}
		if err := kept(editLoop(session, func(l *keptLoop) { l.WakeAt = at })); err != nil {
			return err
		}
		fmt.Printf("Hibernating until %s. End your turn now.\n", at.Format("2 Jan 15:04"))
	case args[0] == "stop" && len(args) == 1:
		return stopLoop(session)
	default:
		return fmt.Errorf("unknown command\n%s", loopUsage)
	}
	return nil
}
