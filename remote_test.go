package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetRemoteKeepsTheRestOfTheConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(path, []byte("# mine\nrepos_dir: ~/repos\nworkspaces:\n    a:\n        remote: true # why\n        short: AA\n    b:\n"), 0o644)
	for _, step := range []struct {
		repo string
		on   bool
	}{{"a", false}, {"b", true}, {"c", true}} {
		if err := setRemoteInConfig(path, step.repo, step.on); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspaces["a"].Remote || !cfg.Workspaces["b"].Remote || !cfg.Workspaces["c"].Remote || cfg.Workspaces["a"].Short != "AA" {
		t.Fatalf("workspaces = %+v", cfg.Workspaces)
	}
	if !strings.Contains(string(data), "# mine") || !strings.Contains(string(data), "repos_dir: ~/repos") {
		t.Fatalf("config rewritten:\n%s", data)
	}
}

func TestRemoteSessionsReadsTheListenerScreen(t *testing.T) {
	if got := remoteSessions("    Capacity: 2/32 · New sessions"); got != 2 {
		t.Fatalf("got %d", got)
	}
}
