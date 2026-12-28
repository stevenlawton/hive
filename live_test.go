package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stevenlawton/hive/ui"
)

func writeFile(t *testing.T, path, body string, modified time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentSubagents(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	started := now.Add(-time.Hour)
	add := func(name string, finished bool, modified time.Time) {
		writeFile(t, filepath.Join(dir, "agent-"+name+".meta.json"),
			fmt.Sprintf(`{"agentType":"researcher","description":%q,"finished":%v}`, name, finished), now)
		writeFile(t, filepath.Join(dir, "agent-"+name+".jsonl"),
			`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/a/b.go"}}]}}`, modified)
	}
	add("quiet-but-running", false, now.Add(-20*time.Minute))
	add("just-done", true, now.Add(-time.Minute))
	add("long-done", true, now.Add(-2*time.Hour))
	add("died-with-an-earlier-claude", false, now.Add(-2*time.Hour))

	add("interrupted", false, now.Add(-time.Minute))
	writeFile(t, filepath.Join(dir, "agent-interrupted.jsonl"),
		`{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, now.Add(-time.Minute))

	got := currentSubagents(dir, started, now)
	if len(got) != 2 || got[0].ID != "agent-quiet-but-running" || got[0].Description != "quiet-but-running" || !got[0].Running || got[1].Description != "just-done" || got[1].Running {
		t.Fatalf("got %+v", got)
	}
	if got[0].Doing != "Read: b.go" {
		t.Errorf("doing = %q", got[0].Doing)
	}
}

func TestLastActivityLeavesOutCommandsAndOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	lines := []string{
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Checking the\nbuild."}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"TOKEN=hunter2 ./x","description":"Run the build"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","text":"hunter2"}]}}`,
		`{"type":"assist`,
	}
	writeFile(t, path, strings.Join(lines, "\n"), time.Now())
	doing, said, interrupted := lastActivity(path)
	if interrupted || doing != "Bash: Run the build" || said != "Checking the build." {
		t.Fatalf("doing %q, said %q", doing, said)
	}
}

func TestPublishLiveTabs(t *testing.T) {
	ws := ui.NewWorkspaceView()
	ws.TabBar.Tabs = []ui.Tab{{ID: "alpha"}}
	ws.Tabs["alpha"] = &ui.WorkspaceTab{ID: "alpha", SplitPane: &ui.SplitPane{
		Splits: []ui.Split{{Label: "main", SessionName: "hive-alpha"}},
	}}
	t.Cleanup(func() { publishedTabs.Store(nil) })
	model{workspace: ws}.publishLiveTabs()
	ws.Tabs["alpha"].SplitPane.Splits[0].Label = "changed"

	got := *publishedTabs.Load()
	if len(got) != 1 || got[0].ID != "alpha" || !got[0].Active || got[0].Panes[0].Label != "main" {
		t.Fatalf("got %+v", got)
	}
}

func TestLiveWithoutATUI(t *testing.T) {
	publishedTabs.Store(nil)
	rec := httptest.NewRecorder()
	newServeMux().ServeHTTP(rec, httptest.NewRequest("GET", "/api/live", nil))
	if rec.Code != 503 {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestBoardForPutsClaimedTasksFirstAndLeavesOutClosedOnes(t *testing.T) {
	got := boardFor([]Todo{
		{Subject: "waiting"},
		{Subject: "finished", Done: true},
		{Subject: "later", Deferred: true},
		{Subject: "in hand", Claim: "someone"},
	})
	if got == nil || got.Open != 2 || got.Tasks[0] != (liveTask{Subject: "in hand", Claimed: true}) || got.Tasks[1].Subject != "waiting" {
		t.Fatalf("got %+v", got)
	}
	if boardFor([]Todo{{Subject: "finished", Done: true}}) != nil {
		t.Error("a repo with nothing open should have no board")
	}
}

func TestWholeMessageKeepsEveryLine(t *testing.T) {
	long := strings.Repeat("word ", 200)
	text := "First question?\n\n- one\n- two\n\n" + long + "Last question?"
	line, err := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}})
	if err != nil {
		t.Fatal(err)
	}
	tool := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"AskUserQuestion"}]}}`
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, append(append(line, '\n'), tool...), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wholeMessage(path, ""); got != text {
		t.Fatalf("got %q", got)
	}
	if got := wholeMessage(path, text[:200]+" … Last question?"); got != text {
		t.Fatalf("clipped copy of the same message: got %q", got)
	}
	newer := "A newer message.\n\nNot stored yet?"
	if got := wholeMessage(path, newer); got != newer {
		t.Fatalf("message still in flight: got %q", got)
	}
}
