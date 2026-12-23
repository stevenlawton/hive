package main

import "testing"

func TestNeedsListsOnlyClaudesThatAreBlocked(t *testing.T) {
	tabs := []liveTab{{ID: "repo", Panes: []livePane{
		{Session: "blocked", Label: "main"}, {Session: "asking"}, {Session: "finished-its-turn"}, {Session: "no-claude"},
	}}}
	metas := map[string]claudeSessionMeta{
		"blocked":           {Status: "busy", WaitingFor: "permission to run git push"},
		"asking":            {Status: "waiting"},
		"finished-its-turn": {Status: "idle"},
	}
	got := needsIn(tabs, func(session string) (claudeSessionMeta, bool) {
		meta, ok := metas[session]
		return meta, ok
	})
	if len(got) != 2 || got[0].Session != "blocked" || got[0].Tab != "repo" || got[0].WaitingFor != "permission to run git push" || got[1].Session != "asking" {
		t.Fatalf("got %+v", got)
	}
}
