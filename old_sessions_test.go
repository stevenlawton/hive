package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOldSessionsListsWhatCanBeResumed(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repos", "demo")
	projects := filepath.Join(root, "projects")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(id, title, entry string, age time.Duration) {
		dir := filepath.Join(projects, projectDirName(repo))
		os.MkdirAll(dir, 0o700)
		path := filepath.Join(dir, id+".jsonl")
		body := jsonLine(map[string]any{"cwd": repo, "entrypoint": entry, "aiTitle": title})
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		os.Chtimes(path, at, at)
	}
	write("older", "Older", "cli", time.Hour)
	write("newer", "Newer", "cli", time.Minute)
	write("robot", "Robot", "sdk-cli", time.Minute)
	write("blank", "", "cli", time.Minute)
	write("slept", "Slept", "cli", time.Minute)
	sleeping := newSleepStore(t.TempDir())
	sleeping.Save(map[string]*sleepingRepo{"demo": {Closed: []SavedSession{{Name: "hive-demo", ClaudeID: "slept"}}}})

	r := resumer{cfg: &Config{ReposDir: filepath.Join(root, "repos")}, projectDir: projects,
		sessionDir: t.TempDir(), procDir: "/proc"}
	got := oldSessions(r, sleeping, 10)
	if len(got) != 2 || got[0].ID != "newer" || got[1].ID != "older" || got[0].Repo != "demo" || len(oldSessions(r, sleeping, 1)) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestPeekConversationFindsTheLatestTitleInALongTranscript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), projectDirName("/work"))
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, "long.jsonl")
	body := jsonLine(map[string]any{"cwd": "/work", "aiTitle": "First"}) +
		strings.Repeat(jsonLine(strings.Repeat("x", 1000)), 600) + jsonLine(map[string]any{"aiTitle": "Last"})
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	c, err := peekConversation(path, info)
	if err != nil || c.Title != "Last" || c.CWD != "/work" {
		t.Fatalf("got %+v %v", c, err)
	}
}
