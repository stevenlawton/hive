package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

const loopBrief = "You are a loop that hive keeps running. After each finished round, once your subagents and that round's own jobs are done (a long-lived watcher that a new session can start again does not count), run `%[1]s loop round` and do what it prints. When there is nothing left to do, run `%[1]s loop hibernate <when>` (30m, 2h or 07:00) and end your turn. Hive may then close or restart you, which ends your background jobs."

func loopCommand(exe, start string) string {
	return localClaudeCommand("--permission-mode auto --append-system-prompt " +
		shellQuote(fmt.Sprintf(loopBrief, exe)) + " " + shellQuote(start))
}

func launchLoop(l keptLoop) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if TmuxHasSession(l.Session) {
		err = tmuxRun("respawn-pane", "-k", "-t", "="+l.Session+":", "-c", l.Cwd)
	} else {
		err = tmuxRun(tmuxNewSessionEnvArgs(l.Session, l.Cwd, []string{sessionEnvVar + "=" + l.Session})...)
	}
	if err != nil {
		return err
	}
	return TmuxSendKeys(l.Session, loopCommand(exe, l.Start))
}

func closeLoop(l keptLoop) error {
	return tmuxRun("respawn-pane", "-k", "-t", "="+l.Session+":", "-c", l.Cwd)
}

func (s *SleepStore) holds(session string) bool {
	for _, entry := range s.Load() {
		if slices.ContainsFunc(entry.Closed, func(c SavedSession) bool { return c.Name == session }) ||
			slices.ContainsFunc(entry.Draining, func(d drainingSession) bool { return d.Name == session }) {
			return true
		}
	}
	return false
}

func runLoops(now time.Time) {
	loops := loadLoops()
	if len(loops) == 0 {
		return
	}
	pids, sleeping := panePIDs(), openSleepStore()
	for _, session := range slices.Sorted(maps.Keys(loops)) {
		l := loops[session]
		meta, claude := findClaudeUnder(pids[session], sessionsDir())
		_, statErr := os.Stat(l.Cwd)
		step, after := nextLoopStep(l, loopSeen{claude: claude, idle: meta.Status == "idle" || meta.Status == "shell", cwd: statErr == nil, asleep: sleeping.holds(session)}, now)
		if after == l && step == loopLeave {
			continue
		}
		applied := false
		if _, err := editLoop(session, func(current *keptLoop) {
			if sameLoop(*current, l) {
				*current, applied = after, true
			}
		}); err != nil {
			fmt.Fprintf(os.Stderr, "hive loop: %v\n", err)
			continue
		}
		if !applied {
			continue
		}
		var err error
		switch step {
		case loopLaunch:
			err = launchLoop(after)
		case loopClose:
			err = closeLoop(after)
		case loopDrop:
			if claude {
				err = closeLoop(after)
			}
			if err == nil {
				err = dropLoop(session)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "hive loop: %s: %v\n", session, err)
		}
		if after.GaveUp != "" {
			text := "Loop " + strings.TrimPrefix(session, tmuxPrefix) + " stopped: " + after.GaveUp + "."
			if err := savePing(ping{Session: loopPingID(session), Text: text, Cwd: l.Cwd, At: now.UnixMilli()}); err != nil {
				fmt.Fprintf(os.Stderr, "hive loop: %v\n", err)
			}
		}
	}
}

func loopPings() []claudeSessionMeta {
	var out []claudeSessionMeta
	for session, l := range loadLoops() {
		if l.GaveUp != "" && fileExists(pingPath(loopPingID(session))) {
			out = append(out, claudeSessionMeta{SessionID: loopPingID(session)})
		}
	}
	return out
}

func loopAction(a actionRequest) (string, error) {
	if _, kept := loadLoops()[a.Session]; !kept {
		return "", actionError{404, "hive is not keeping that loop"}
	}
	if a.Action == "loop-stop" {
		return "Stopping it once it is idle.", stopLoop(a.Session)
	}
	_ = clearPing(loopPingID(a.Session))
	_, err := editLoop(a.Session, func(l *keptLoop) {
		l.Restart, l.WakeAt, l.GaveUp, l.QuickDeaths = true, time.Time{}, "", 0
	})
	return "Starting it fresh.", err
}
