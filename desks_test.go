package main

import (
	"reflect"
	"testing"
)

func TestDeskTabs(t *testing.T) {
	published := []liveTab{
		{ID: "reels", repoPath: "/r/reels", Panes: []livePane{{Session: "hive-rc-reels", Label: "main"}}},
		{ID: "mmo", repoPath: "/r/mmo", Panes: []livePane{{Session: "hive-mmo", Label: "main"}, {Session: "hive-rc-mmo", Label: "remote"}}},
	}
	claudes := map[string]string{
		"hive-rc-mmo":       "/r/mmo",
		"hive-reels-resume": "/r/reels",
		"hive-mmo-odd":      "/r/mmo/.worktrees/fix",
		"elsewhere":         "/r/other",
		"__hive_control__":  "/r/mmo",
	}
	got := map[string][]string{}
	for _, tab := range deskTabs(published, []string{"__hive_control__", "elsewhere", "hive-mmo", "hive-mmo-odd", "hive-rc-mmo", "hive-rc-reels", "hive-reels-resume", "plain-shell"},
		func(s string) (claudeSessionMeta, bool) {
			cwd, ok := claudes[s]
			return claudeSessionMeta{CWD: cwd}, ok
		}) {
		for _, p := range tab.Panes {
			got[tab.ID] = append(got[tab.ID], p.Session+" "+p.Label)
		}
	}
	want := map[string][]string{
		"reels": {"hive-reels-resume reels-resume"},
		"mmo":   {"hive-mmo main", "hive-rc-mmo remote", "hive-mmo-odd wt:fix"},
		"other": {"elsewhere elsewhere"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("desks = %v, want %v", got, want)
	}
	empty := deskTabs(published[:1], nil, func(string) (claudeSessionMeta, bool) { return claudeSessionMeta{}, false })
	if empty[0].Panes == nil || len(empty[0].Panes) != 0 {
		t.Fatalf("a room with no desks must have an empty list, got %#v", empty[0].Panes)
	}
}

func TestRemoteServerTakesNoInput(t *testing.T) {
	old := publishedTabs.Load()
	t.Cleanup(func() { publishedTabs.Store(old) })
	publishedTabs.Store(&[]liveTab{{Panes: []livePane{{Session: "hive-rc-x"}, {Session: "hive-x"}}}})
	if publishedPane("hive-rc-x") || !publishedPane("hive-x") {
		t.Fatal("only a Claude's own pane may be typed into")
	}
}
