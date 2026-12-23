package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRestartArgs(t *testing.T) {
	cases := []struct {
		name      string
		running   []string
		resumable bool
		want      string
	}{
		{"resumes", []string{"claude", "--model", "sonnet"}, true, "--resume 'abc'"},
		{"keeps permission mode", []string{"claude", "--permission-mode", "bypassPermissions", "do a thing"}, true, "--resume 'abc' --permission-mode 'bypassPermissions'"},
		{"replaces an earlier resume", []string{"claude", "--resume", "old", "--dangerously-skip-permissions"}, true, "--resume 'abc' '--dangerously-skip-permissions'"},
		{"nothing to resume", []string{"claude", "--continue"}, false, ""},
	}
	for _, c := range cases {
		if got := restartArgs(c.running, "abc", c.resumable); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestFindClaudeUnder(t *testing.T) {
	dir := t.TempDir()
	if _, ok := findClaudeUnder(os.Getpid(), dir); ok {
		t.Fatal("found a claude with no session file")
	}
	pid := os.Getpid()
	body := fmt.Sprintf(`{"pid":%d,"sessionId":"abc","kind":"interactive","status":"idle"}`, pid)
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pid)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, root := range []int{pid, os.Getppid()} {
		if meta, ok := findClaudeUnder(root, dir); !ok || meta.SessionID != "abc" {
			t.Errorf("from pid %d: got %+v, %v", root, meta, ok)
		}
	}
}

func TestRestartRefusesRemoteControlPanes(t *testing.T) {
	if err := restartClaude(tmuxRemotePrefix+"x", t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("restarted a remote-control pane")
	}
}

func TestChordURestartsClaude(t *testing.T) {
	c := NewChordHandler(0)
	if action, ok := c.Complete("u"); !ok || action != ChordRestartClaude {
		t.Fatalf("u = %v, %v", action, ok)
	}
}
