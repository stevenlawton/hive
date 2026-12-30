package main

import (
	"strings"
	"testing"
	"time"
)

func TestNextLoopStep(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	old := now.Add(-time.Hour)
	busy := loopSeen{claude: true, cwd: true}
	idle := loopSeen{claude: true, idle: true, cwd: true}
	dead := loopSeen{cwd: true}
	for _, c := range []struct {
		name   string
		l      keptLoop
		s      loopSeen
		want   loopStep
		deaths int
		gaveUp bool
	}{
		{"working is left alone", keptLoop{Launched: old}, busy, loopLeave, 0, false},
		{"still starting", keptLoop{Launched: now.Add(-time.Minute)}, dead, loopLeave, 0, false},
		{"died long after starting", keptLoop{Launched: old, QuickDeaths: 2}, dead, loopLaunch, 0, false},
		{"died young", keptLoop{Launched: now.Add(-5 * time.Minute)}, dead, loopLaunch, 1, false},
		{"third young death", keptLoop{Launched: now.Add(-5 * time.Minute), QuickDeaths: 2}, dead, loopLeave, 3, true},
		{"restart waits while busy", keptLoop{Restart: true}, busy, loopLeave, 0, false},
		{"restart when idle", keptLoop{Restart: true}, idle, loopLaunch, 0, false},
		{"hibernate waits while busy", keptLoop{WakeAt: now.Add(time.Hour)}, busy, loopLeave, 0, false},
		{"hibernate closes when idle", keptLoop{WakeAt: now.Add(time.Hour)}, idle, loopClose, 0, false},
		{"stays closed", keptLoop{WakeAt: now.Add(time.Hour)}, dead, loopLeave, 0, false},
		{"wakes on time", keptLoop{WakeAt: old, Launched: old}, dead, loopLaunch, 0, false},
		{"repo asleep", keptLoop{Launched: old}, loopSeen{cwd: true, asleep: true}, loopLeave, 0, false},
		{"folder gone", keptLoop{Launched: old}, loopSeen{}, loopLeave, 0, true},
		{"given up stays down", keptLoop{GaveUp: "x", Restart: true}, dead, loopLeave, 0, true},
		{"stop waits while busy", keptLoop{Stopping: true}, busy, loopLeave, 0, false},
		{"stop closes when idle", keptLoop{Stopping: true}, idle, loopDrop, 0, false},
	} {
		got, after := nextLoopStep(c.l, c.s, now)
		if got != c.want || after.QuickDeaths != c.deaths || (after.GaveUp != "") != c.gaveUp {
			t.Errorf("%s: step %v deaths %d gaveUp %q", c.name, got, after.QuickDeaths, after.GaveUp)
		}
	}
}

func TestLoopStoreRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	l := keptLoop{Session: "hive-a", Start: "/x", Launched: time.Now()}
	if err := updateLoops(func(m map[string]keptLoop) { m[l.Session] = l }); err != nil {
		t.Fatal(err)
	}
	if !sameLoop(loadLoops()["hive-a"], loadLoops()["hive-a"]) {
		t.Fatal("a loop read twice must compare equal")
	}
	if found, err := editLoop("hive-b", func(*keptLoop) {}); found || err != nil {
		t.Fatal("unknown loop", found, err)
	}
	if err := stopLoop("hive-a"); err != nil || !loadLoops()["hive-a"].Stopping {
		t.Fatal("stopping", err)
	}
	if err := dropLoop("hive-a"); err != nil || len(loadLoops()) != 0 {
		t.Fatal("stop", err)
	}
}

func TestParseWakeAndCommand(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for arg, want := range map[string]time.Time{"30m": now.Add(30 * time.Minute), "13:00": now.Add(time.Hour), "07:00": time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)} {
		if got, err := parseWake(arg, now); err != nil || !got.Equal(want) {
			t.Errorf("%s = %v %v", arg, got, err)
		}
	}
	if _, err := parseWake("soon", now); err == nil {
		t.Error("soon is not a time")
	}
	line := loopCommand("/bin/hive", "/start-bugfix-loop")
	if at, flag := strings.Index(line, "'/start-bugfix-loop'"), strings.Index(line, "--remote-control"); at < 0 || at > flag {
		t.Errorf("the start line must come before --remote-control, which would take it as a name: %s", line)
	}
}
