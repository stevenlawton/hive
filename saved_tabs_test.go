package main

import "testing"

func TestSavedTabsKeepsAClaudeWithAnUnusualSessionName(t *testing.T) {
	repos := []Repo{{DirName: "repo", Path: "/r/repo", Short: "REP"}}
	got := savedTabs(SavedState{Sessions: []SavedSession{
		{Name: "hive-repo-resume", Cwd: "/r/repo", Kind: kindClaude},
		{Name: "hive-rc-repo", Cwd: "/r/repo", Kind: kindRemote},
	}}, repos)
	if len(got) != 1 || len(got[0].Panes) != 1 || got[0].Panes[0].Label != "repo-resume" {
		t.Fatalf("tabs = %+v", got)
	}
}
