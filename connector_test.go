package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stevenlawton/hive/ui"
)

func loadConnectorConfig(t *testing.T, body string) *Config {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("repos_dir: "+dir+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return cfg
}

func TestLoadConfigParsesConnectors(t *testing.T) {
	cfg := loadConnectorConfig(t, `
connectors:
  game-chat:
    name: "Game chat"
    short: "GC"
    color: "#112233"
    dir: ~/repos/game-chat
    command: claude --continue
    env:
      GAMECHAT_AGENT: claude
    env_file: ~/.config/gamechat/env
`)
	c, ok := cfg.ActiveConnectors["game-chat"]
	if !ok {
		t.Fatalf("connector missing: %+v", cfg.ActiveConnectors)
	}
	if c.Name != "Game chat" || c.Short != "GC" || c.Color != "#112233" ||
		c.Dir != "~/repos/game-chat" || c.Command != "claude --continue" ||
		c.Env["GAMECHAT_AGENT"] != "claude" || c.EnvFile != "~/.config/gamechat/env" {
		t.Errorf("fields not parsed: %+v", c)
	}
}

func TestConnectorWithoutDirIsRejected(t *testing.T) {
	cfg := loadConnectorConfig(t, `
connectors:
  game-chat:
    name: "Game chat"
`)
	if len(cfg.ActiveConnectors) != 0 {
		t.Errorf("connector without dir accepted: %+v", cfg.ActiveConnectors)
	}
	if _, ok := cfg.Connectors["game-chat"]; !ok {
		t.Error("the raw entry must stay so a config rewrite keeps it")
	}
}

func TestConnectorNameClashWithRepoDirIsRejected(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "game-chat"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.yaml")
	body := "repos_dir: " + dir + "\nconnectors:\n  game-chat:\n    dir: /tmp/x\n  other:\n    dir: /tmp/y\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.ActiveConnectors["game-chat"]; ok {
		t.Error("connector sharing a repo directory name must be rejected")
	}
	if _, ok := cfg.ActiveConnectors["other"]; !ok {
		t.Error("one bad connector must not drop the others")
	}
}

func TestValidateConnector(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		c     ConnectorConfig
		taken map[string]string
		bad   string
	}{
		{"ok", "gc", ConnectorConfig{Dir: "/tmp/gc"}, nil, ""},
		{"no dir", "gc", ConnectorConfig{}, nil, "dir is required"},
		{"bad env key", "gc", ConnectorConfig{Dir: "/x", Env: map[string]string{"1BAD": "secret-value"}}, nil, "not a valid identifier"},
		{"dashed env key", "gc", ConnectorConfig{Dir: "/x", Env: map[string]string{"A-B": "v"}}, nil, "not a valid identifier"},
		{"scratch prefix", "scratch-1", ConnectorConfig{Dir: "/x"}, nil, "scratch-"},
		{"rc prefix", "rc-x", ConnectorConfig{Dir: "/x"}, nil, "rc-"},
		{"session name clash", "a.b", ConnectorConfig{Dir: "/x"}, map[string]string{"a_b": "repo \"a_b\""}, "clashes"},
	}
	for _, tc := range cases {
		err := validateConnector(tc.key, tc.c, tc.taken)
		if tc.bad == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.bad) {
			t.Errorf("%s: got %v, want error containing %q", tc.name, err, tc.bad)
		}
		if err != nil && strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: error leaks an env value: %v", tc.name, err)
		}
	}
}

func TestParseEnvFile(t *testing.T) {
	got, err := parseEnvFile(`# tokens
TOKEN=abc123

export OTHER="quoted value"
SINGLE='single quoted'
EMPTY=
WITH_EQ=a=b
  SPACED = padded
`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"TOKEN": "abc123", "OTHER": "quoted value", "SINGLE": "single quoted",
		"EMPTY": "", "WITH_EQ": "a=b", "SPACED": "padded",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseEnvFileErrorHasNoSecret(t *testing.T) {
	for _, body := range []string{"ok=1\nsk-live-SECRET123\n", "1BAD=SECRET123\n", "=SECRET123\n"} {
		_, err := parseEnvFile(body)
		if err == nil {
			t.Fatalf("expected error for %q", body)
		}
		if strings.Contains(err.Error(), "SECRET123") {
			t.Errorf("error leaks the secret: %v", err)
		}
		if !strings.Contains(err.Error(), "line") {
			t.Errorf("error should name the line: %v", err)
		}
	}
}

func TestConnectorEnvMergesFileAndConfig(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "env")
	if err := os.WriteFile(envFile, []byte("TOKEN=from-file\nSHARED=file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := connectorEnv(ConnectorConfig{
		Env:     map[string]string{"SHARED": "config", "AGENT": "claude"},
		EnvFile: envFile,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"AGENT=claude", "SHARED=config", "TOKEN=from-file"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestConnectorEnvErrorHasNoSecret(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envFile, []byte("not a pair SECRET123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := connectorEnv(ConnectorConfig{EnvFile: envFile})
	if err == nil || strings.Contains(err.Error(), "SECRET123") {
		t.Errorf("want an error without the secret, got %v", err)
	}
	if _, err := connectorEnv(ConnectorConfig{EnvFile: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("a missing env_file must be an error")
	}
}

func TestExpandHome(t *testing.T) {
	home, _ := os.UserHomeDir()
	if got := expandHome("~/repos/x"); got != filepath.Join(home, "repos/x") {
		t.Errorf("got %q", got)
	}
	if got := expandHome("/abs/x"); got != "/abs/x" {
		t.Errorf("got %q", got)
	}
}

func TestTmuxNewSessionEnvArgs(t *testing.T) {
	got := tmuxNewSessionEnvArgs("hive-gc", "/tmp/gc", []string{"A=1", "B=x y"})
	want := []string{"new-session", "-d", "-s", "hive-gc", "-c", "/tmp/gc", "-e", "A=1", "-e", "B=x y"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := tmuxNewSessionEnvArgs("hive-gc", "/tmp/gc", nil); !reflect.DeepEqual(got, tmuxNewSessionArgs("hive-gc", "/tmp/gc")) {
		t.Errorf("no env must equal the plain args, got %v", got)
	}
}

func TestConnectorCommand(t *testing.T) {
	if got := connectorCommand(ConnectorConfig{}); got != claudeCommand("") {
		t.Errorf("default: got %q", got)
	}
	if got := connectorCommand(ConnectorConfig{Command: "claude --continue"}); got != claudeCommand("--continue") {
		t.Errorf("claude with args: got %q", got)
	}
	if got := connectorCommand(ConnectorConfig{Command: "my-wrapper --x"}); got != "my-wrapper --x" {
		t.Errorf("other command: got %q", got)
	}
}

func TestDiscoverConnectors(t *testing.T) {
	cfg := &Config{ActiveConnectors: map[string]ConnectorConfig{
		"game-chat": {Dir: "/srv/gc", Name: "Game chat", Short: "GC", Color: "#abc"},
		"alpha":     {Dir: "/srv/alpha"},
	}}
	repos := DiscoverConnectors(cfg)
	if len(repos) != 2 || repos[0].DirName != "alpha" || repos[1].DirName != "game-chat" {
		t.Fatalf("want alpha then game-chat, got %+v", repos)
	}
	if repos[0].Name != "alpha" || repos[0].Short != defaultShort("alpha") {
		t.Errorf("defaults not applied: %+v", repos[0])
	}
	gc := repos[1]
	if !gc.IsConnector || gc.IsScratch || gc.IsWorktree || gc.IsCollection || gc.IsArchived {
		t.Errorf("flags wrong: %+v", gc)
	}
	if gc.Name != "Game chat" || gc.Short != "GC" || gc.Color != "#abc" || gc.Path != "/srv/gc" {
		t.Errorf("fields wrong: %+v", gc)
	}
}

func TestNewModelListsConnectorsBetweenReposAndScratches(t *testing.T) {
	m := connectorModel(t, ConnectorConfig{Dir: filepath.Join(t.TempDir(), "gc")})
	order := []string{}
	for _, idx := range m.displayOrder {
		order = append(order, m.items[idx].repo.DirName+":"+m.itemSection[idx])
	}
	want := []string{"repo-a:repos", "gc:connectors", "scratch-1:scratches"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("got %v, want %v", order, want)
	}
}

func TestConnectorSessionIsNeverMappedAsScratch(t *testing.T) {
	sessions := ParseTmuxSessions("hive-game-chat: 1 windows\nhive-scratch-001: 1 windows\n")
	items := []repoItem{
		{repo: Repo{DirName: "game-chat", IsConnector: true}},
		{repo: Repo{DirName: "scratch-001", IsScratch: true}},
	}
	MapSessionsToItems(items, sessions)
	if items[0].status != statusClaude || items[0].tmuxSes != "hive-game-chat" {
		t.Errorf("connector session not rebuilt: %+v", items[0])
	}
	if items[0].repo.IsScratch {
		t.Error("connector must never be a scratch")
	}
	if sessions[0].IsScratch {
		t.Error("connector session parsed as scratch")
	}
}

func connectorModel(t *testing.T, c ConnectorConfig) *model {
	t.Helper()
	cfg := &Config{
		ReposDir:         t.TempDir(),
		ScratchDir:       t.TempDir(),
		ActiveConnectors: map[string]ConnectorConfig{"gc": c},
	}
	m := &model{
		cfg:       cfg,
		alerts:    map[string]string{},
		manager:   ui.NewManagerView(),
		workspace: ui.NewWorkspaceView(),
		items: []repoItem{
			{repo: Repo{DirName: "scratch-1", IsScratch: true}},
			{repo: Repo{DirName: "repo-a", Path: t.TempDir()}},
		},
	}
	for _, r := range DiscoverConnectors(cfg) {
		m.items = append(m.items, repoItem{repo: r})
	}
	m.filtered = m.allIndices()
	m.rebuildDisplayOrder()
	return m
}

func selectConnector(m *model) {
	for pos, idx := range m.displayOrder {
		if m.items[idx].repo.IsConnector {
			m.cursor = pos
		}
	}
}

func TestConnectorRefusesArchivePromoteWorktreeAndEdit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gc")
	m := connectorModel(t, ConnectorConfig{Dir: dir})
	selectConnector(m)

	for name, act := range map[string]func(){
		"archive":  func() { m.archiveSelected() },
		"worktree": func() { m.openWorktreePanel() },
		"edit":     func() { m.openEditPanel() },
		"remote":   func() { m.toggleRemote() },
	} {
		m.err = nil
		m.mode = viewManager
		act()
		if m.err == nil {
			t.Errorf("%s: expected a status message", name)
		}
		if m.mode != viewManager {
			t.Errorf("%s: mode changed to %v", name, m.mode)
		}
	}
	m.refuseConnector("promoted")
	if m.err == nil || !strings.Contains(m.err.Error(), "promoted") {
		t.Errorf("promote message: %v", m.err)
	}
	if got := m.cfg.ActiveConnectors["gc"]; got.Dir != dir {
		t.Error("config must be untouched")
	}
}

func TestConnectorPromoteKeyIsRefused(t *testing.T) {
	m := connectorModel(t, ConnectorConfig{Dir: t.TempDir()})
	selectConnector(m)
	m.mode = viewManager
	out, _ := m.handleAction("p")
	got := out.(model)
	if got.mode == viewPromote {
		t.Error("promote prompt opened for a connector")
	}
	if got.err == nil {
		t.Error("expected a status message")
	}
}

func TestKillConnectorLeavesDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := connectorModel(t, ConnectorConfig{Dir: dir})
	selectConnector(m)
	item := m.selectedItem()
	item.status = statusClaude
	item.tmuxSes = "hive-gc"

	m.killSelected()

	if item.status != statusNone || item.tmuxSes != "" {
		t.Errorf("item should be back to no session: %+v", item)
	}
	if _, err := os.Stat(filepath.Join(dir, "keep.txt")); err != nil {
		t.Errorf("kill touched the directory: %v", err)
	}
	if !item.repo.IsConnector {
		t.Error("connector flag lost")
	}
}

func TestReloadItemsKeepsConnectorSession(t *testing.T) {
	m := connectorModel(t, ConnectorConfig{Dir: t.TempDir()})
	selectConnector(m)
	item := m.selectedItem()
	item.status = statusClaude
	item.tmuxSes = "hive-gc"

	m.reloadItems()

	var found *repoItem
	for i := range m.items {
		if m.items[i].repo.IsConnector {
			found = &m.items[i]
		}
	}
	if found == nil || found.tmuxSes != "hive-gc" || found.status != statusClaude {
		t.Errorf("connector lost its session on reload: %+v", found)
	}
}
