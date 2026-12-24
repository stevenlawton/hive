package main

import (
	"testing"
	"time"
)

func TestPingShowsUntilAnswered(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now()
	if err := savePing(ping{Session: "s1", Text: "I need this", Cwd: "/x/repo", At: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	meta := claudeSessionMeta{SessionID: "s1", Status: "busy", StatusUpdatedAt: now.UnixMilli() - 1000}
	tabs := []liveTab{{ID: "repo", Panes: []livePane{{Session: "p", Label: "claude 1"}}}}
	claude := func(string) (claudeSessionMeta, bool) { return meta, true }
	needs := func() []liveNeed { return addPings(nil, tabs, claude, []claudeSessionMeta{meta}, now) }

	got := needs()
	if len(got) != 1 || got[0].Session != "p" || got[0].WaitingFor != "I need this" {
		t.Fatalf("while still working: %+v", got)
	}
	meta.Status, meta.StatusUpdatedAt = "idle", now.UnixMilli()+1000
	if len(needs()) != 1 {
		t.Fatal("ping lost when the turn ended")
	}
	outside := addPings(nil, nil, claude, []claudeSessionMeta{meta}, now)
	if len(outside) != 1 || outside[0].Tab != "repo" {
		t.Fatalf("outside any tab: %+v", outside)
	}
	meta.Status, meta.StatusUpdatedAt = "busy", now.UnixMilli()+2000
	if len(needs()) != 0 || fileExists(pingPath("s1")) {
		t.Fatal("ping kept after being answered")
	}
}
