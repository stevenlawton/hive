package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	loopBootGrace  = 3 * time.Minute
	loopQuickDeath = 10 * time.Minute
	loopDeathLimit = 3
)

type keptLoop struct {
	Session     string    `json:"session"`
	Cwd         string    `json:"cwd"`
	Start       string    `json:"start"`
	Restart     bool      `json:"restart,omitempty"`
	WakeAt      time.Time `json:"wakeAt,omitzero"`
	Launched    time.Time `json:"launched,omitzero"`
	QuickDeaths int       `json:"quickDeaths,omitempty"`
	GaveUp      string    `json:"gaveUp,omitempty"`
	Shown       bool      `json:"shown,omitempty"`
	Stopping    bool      `json:"stopping,omitempty"`
}

type loopSeen struct {
	claude, idle, cwd, asleep bool
}

type loopStep int

const (
	loopLeave loopStep = iota
	loopLaunch
	loopClose
	loopDrop
)

func nextLoopStep(l keptLoop, s loopSeen, now time.Time) (loopStep, keptLoop) {
	launch := func() (loopStep, keptLoop) {
		if !s.cwd {
			l.GaveUp = "its folder has gone"
			return loopLeave, l
		}
		l.Launched, l.Restart, l.WakeAt = now, false, time.Time{}
		return loopLaunch, l
	}
	switch {
	case l.Stopping:
		if s.claude && !s.idle {
			return loopLeave, l
		}
		return loopDrop, l
	case l.GaveUp != "" || s.asleep:
		return loopLeave, l
	case !l.WakeAt.IsZero() && now.Before(l.WakeAt):
		if s.claude && s.idle {
			return loopClose, l
		}
		return loopLeave, l
	case !l.WakeAt.IsZero():
		if s.claude && !s.idle {
			l.WakeAt = time.Time{}
			return loopLeave, l
		}
		return launch()
	case l.Restart:
		if s.claude && !s.idle {
			return loopLeave, l
		}
		return launch()
	case s.claude:
		if now.Sub(l.Launched) >= loopQuickDeath {
			l.QuickDeaths = 0
		}
		return loopLeave, l
	case now.Sub(l.Launched) < loopBootGrace:
		return loopLeave, l
	}
	if now.Sub(l.Launched) < loopQuickDeath {
		l.QuickDeaths++
	} else {
		l.QuickDeaths = 0
	}
	if l.QuickDeaths >= loopDeathLimit {
		l.GaveUp = "it kept dying"
		return loopLeave, l
	}
	return launch()
}

func sameLoop(a, b keptLoop) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func loopsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "hive", "loops.json")
}

func loadLoops() map[string]keptLoop {
	loops := map[string]keptLoop{}
	if data, err := os.ReadFile(loopsPath()); err == nil {
		if err := json.Unmarshal(data, &loops); err != nil {
			fmt.Fprintf(os.Stderr, "hive loop: %s: %v\n", loopsPath(), err)
		}
	}
	return loops
}

func updateLoops(change func(map[string]keptLoop)) error {
	path := loopsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	loops := map[string]keptLoop{}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		if err := json.Unmarshal(data, &loops); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	change(loops)
	out, err := json.MarshalIndent(loops, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", out, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func editLoop(session string, change func(*keptLoop)) (found bool, err error) {
	err = updateLoops(func(loops map[string]keptLoop) {
		if l, ok := loops[session]; ok {
			found = true
			change(&l)
			loops[session] = l
		}
	})
	return found, err
}

func stopLoop(session string) error {
	_ = clearPing(loopPingID(session))
	_, err := editLoop(session, func(l *keptLoop) { l.Stopping = true })
	return err
}

func dropLoop(session string) error {
	return updateLoops(func(loops map[string]keptLoop) { delete(loops, session) })
}

func loopPingID(session string) string { return "loop-" + session }
