package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildStateRecordsEverySession(t *testing.T) {
	panes := []tmuxPane{
		{server: "1", session: "__hive_control__", id: "%0"},
		{server: "1", session: "hive-app+2", id: "%1", cwd: "/r/app", command: "claude"},
		{server: "1", session: "hive-rc-site", id: "%2", cwd: "/r/site", command: "claude"},
		{server: "1", session: "syncthing", id: "%3", cwd: "/r", command: "syncthing", start: "syncthing serve"},
		{server: "1", session: "hive-starting", id: "%4", cwd: "/r/s", command: "claude"},
		{server: "1", session: "hive-shell", id: "%5", cwd: "/r/x", command: "bash"},
	}
	claudes := []liveClaude{
		{pane: "%1", entry: SavedSession{Kind: kindClaude, Cwd: "/r/app/wt", ClaudeID: "abc"}},
		{pane: "", entry: SavedSession{Kind: kindClaude, ClaudeID: "loose"}},
	}
	prev := SavedState{Sessions: []SavedSession{{Name: "hive-starting", Kind: kindClaude, ClaudeID: "def"}}}

	st := buildState(panes, claudes, prev)

	var got []string
	for _, s := range st.Sessions {
		got = append(got, s.Name+" "+s.Kind+" "+s.ClaudeID)
	}
	want := "hive-app+2 claude abc,hive-rc-site remote ,syncthing command ,hive-starting claude def,hive-shell shell "
	if strings.Join(got, ",") != want {
		t.Errorf("sessions = %q", strings.Join(got, ","))
	}
	if st.Sessions[0].Cwd != "/r/app/wt" {
		t.Errorf("cwd = %q", st.Sessions[0].Cwd)
	}
	if len(st.Outside) != 1 || st.Outside[0].ClaudeID != "loose" {
		t.Errorf("outside = %+v", st.Outside)
	}
}

func TestRecordDoesNotLoseSessions(t *testing.T) {
	s := newStateStore(t.TempDir())
	good := SavedState{Boot: "a", Server: "1", Sessions: []SavedSession{{Name: "hive-a"}, {Name: "hive-b"}}}
	if err := s.Record(good); err != nil {
		t.Fatal(err)
	}

	if err := s.Record(SavedState{Boot: "b", Server: "2"}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Load(); len(st.Sessions) != 2 {
		t.Fatalf("empty tmux after boot overwrote the record: %+v", st)
	}

	if err := s.Record(SavedState{Boot: "b", Server: "2", Sessions: []SavedSession{{Name: "hive-a"}}}); err != nil {
		t.Fatal(err)
	}
	kept, err := filepath.Glob(filepath.Join(s.historyDir(), "*.json"))
	if err != nil || len(kept) != 1 {
		t.Fatalf("history = %v %v", kept, err)
	}
	prev, ok := loadStateFile(kept[0])
	if !ok || len(prev.Sessions) != 2 {
		t.Fatalf("previous record not kept: %+v", prev)
	}

	if err := s.Record(SavedState{Boot: "b", Server: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Load(); ok {
		t.Fatal("closing the last session was not recorded")
	}
}

func TestSavedClaudeCommandResumesTheConversation(t *testing.T) {
	line := savedClaudeCommand(SavedSession{ClaudeID: "abc", PermissionMode: "auto"})
	for _, want := range []string{"--resume 'abc'", "--permission-mode 'auto'", "--remote-control"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q lacks %q", line, want)
		}
	}
}

func TestResumeDirIsTheTranscriptFolder(t *testing.T) {
	projects := t.TempDir()
	dir := filepath.Join(projects, projectDirName("/r/app"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "abc.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := resumeDir(projects, "abc", "/r/app/.worktrees/x", "/r/app"); !ok || got != "/r/app" {
		t.Errorf("resumeDir = %q %v", got, ok)
	}
	if _, ok := resumeDir(projects, "none", "/r/app"); ok {
		t.Error("found a transcript that does not exist")
	}
}
