package main

import (
	"encoding/json"
	"testing"
)

func TestBoardForIssuesPutsClaimedFirst(t *testing.T) {
	var issues []ghIssue
	if err := json.Unmarshal([]byte(`[
		{"number":2,"title":"waiting","url":"https://github.com/o/r/issues/2","labels":[{"name":"bug"}]},
		{"number":1,"title":"claimed","url":"https://github.com/o/r/issues/1","labels":[{"name":"in-progress"}]}
	]`), &issues); err != nil {
		t.Fatal(err)
	}
	got := boardForIssues(issues)
	if got.Open != 2 || got.Tasks[0].Subject != "#1 claimed" || !got.Tasks[0].Claimed || got.Tasks[1].Claimed {
		t.Fatalf("board = %+v", got)
	}
	if got.URL != "https://github.com/o/r/issues" {
		t.Fatalf("url = %q", got.URL)
	}
	if boardForIssues(nil) != nil {
		t.Fatal("no issues should give no board")
	}
}
