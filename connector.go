package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ConnectorConfig is a long-lived Claude session that talks to an external
// system through an MCP server. Unlike a scratch it is configured, persistent
// and never cleared, archived or promoted.
type ConnectorConfig struct {
	Name    string            `yaml:"name,omitempty"`
	Short   string            `yaml:"short,omitempty"`
	Color   string            `yaml:"color,omitempty"`
	Dir     string            `yaml:"dir"`
	Command string            `yaml:"command,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	EnvFile string            `yaml:"env_file,omitempty"`
}

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// expandHome expands a leading "~/" (or a bare "~") to the user's home.
func expandHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// validateConnector checks one entry. taken maps the sanitised tmux session
// key of every name already claimed (repo directories and earlier connectors)
// so a connector can never share a tmux session with another item. Errors name
// keys and paths only, never env values.
func validateConnector(key string, c ConnectorConfig, taken map[string]string) error {
	if key == "" {
		return fmt.Errorf("connector has an empty key")
	}
	if strings.TrimSpace(c.Dir) == "" {
		return fmt.Errorf("connector %q: dir is required", key)
	}
	// ParseTmuxSessions reads these prefixes as scratch and remote sessions,
	// so a connector with such a key would be bound to the wrong item.
	if strings.HasPrefix(key, "scratch-") || strings.HasPrefix(key, "rc-") {
		return fmt.Errorf("connector %q: key must not start with scratch- or rc-", key)
	}
	for envKey := range c.Env {
		if !envKeyPattern.MatchString(envKey) {
			return fmt.Errorf("connector %q: env key %q is not a valid identifier", key, envKey)
		}
	}
	safe := sanitizeSessionName(key)
	if other, ok := taken[safe]; ok {
		return fmt.Errorf("connector %q: name clashes with %s", key, other)
	}
	return nil
}

// validConnectors returns the connectors that pass validation and one error
// per rejected entry. repoDirs are the directory names under repos_dir.
func validConnectors(all map[string]ConnectorConfig, repoDirs []string) (map[string]ConnectorConfig, []error) {
	taken := map[string]string{}
	for _, d := range repoDirs {
		taken[sanitizeSessionName(d)] = fmt.Sprintf("repo %q", d)
	}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := map[string]ConnectorConfig{}
	var errs []error
	for _, k := range keys {
		if err := validateConnector(k, all[k], taken); err != nil {
			errs = append(errs, err)
			continue
		}
		taken[sanitizeSessionName(k)] = fmt.Sprintf("connector %q", k)
		out[k] = all[k]
	}
	return out, errs
}

func (c ConnectorConfig) dirPath() string { return expandHome(c.Dir) }

// DiscoverConnectors turns the configured connectors into manager items,
// ordered by key.
func DiscoverConnectors(cfg *Config) []Repo {
	keys := make([]string, 0, len(cfg.ActiveConnectors))
	for k := range cfg.ActiveConnectors {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	repos := make([]Repo, 0, len(keys))
	for _, k := range keys {
		c := cfg.ActiveConnectors[k]
		r := Repo{
			DirName:     k,
			Path:        c.dirPath(),
			Name:        k,
			Short:       defaultShort(k),
			Color:       c.Color,
			IsConnector: true,
		}
		if c.Name != "" {
			r.Name = c.Name
		}
		if c.Short != "" {
			r.Short = c.Short
		}
		repos = append(repos, r)
	}
	return repos
}

// parseEnvFile reads KEY=VALUE lines. Blank lines and #-comments are skipped,
// a leading "export " is allowed and one pair of matching quotes around the
// value is removed. Errors carry the line number only, because a malformed
// line may hold a secret.
func parseEnvFile(data string) (map[string]string, error) {
	env := map[string]string{}
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !envKeyPattern.MatchString(k) {
			return nil, fmt.Errorf("line %d is not KEY=VALUE", i+1)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		env[k] = v
	}
	return env, nil
}

// connectorEnv is the environment for a connector's tmux session as sorted
// KEY=VALUE pairs: env_file first, then env, which wins on a clash.
func connectorEnv(c ConnectorConfig) ([]string, error) {
	merged := map[string]string{}
	if c.EnvFile != "" {
		path := expandHome(c.EnvFile)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("env_file %s: %w", path, err)
		}
		fileEnv, err := parseEnvFile(string(data))
		if err != nil {
			return nil, fmt.Errorf("env_file %s: %w", path, err)
		}
		for k, v := range fileEnv {
			merged[k] = v
		}
	}
	for k, v := range c.Env {
		merged[k] = v
	}
	pairs := make([]string, 0, len(merged))
	for k, v := range merged {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	return pairs, nil
}

// connectorCommand is the line typed into the session. A command that starts
// with claude goes through claudeCommand so inherited Claude Code session
// variables are stripped; anything else is sent as written.
func connectorCommand(c ConnectorConfig) string {
	fields := strings.Fields(c.Command)
	if len(fields) == 0 {
		return claudeCommand("")
	}
	if fields[0] == "claude" {
		return claudeCommand(strings.Join(fields[1:], " "))
	}
	return strings.TrimSpace(c.Command)
}

// StartConnectorSession creates the connector's directory if needed and starts
// its tmux session with the configured environment. An existing session is
// left alone.
func StartConnectorSession(sessionName string, c ConnectorConfig) error {
	if TmuxHasSession(sessionName) {
		return nil
	}
	dir := c.dirPath()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create connector dir: %w", err)
	}
	env, err := connectorEnv(c)
	if err != nil {
		return err
	}
	if err := tmuxRun(tmuxNewSessionEnvArgs(sessionName, dir, env)...); err != nil {
		return fmt.Errorf("start connector session %s: %w", sessionName, err)
	}
	return TmuxSendKeys(sessionName, connectorCommand(c))
}

// openConnector opens or starts the connector's tab like a repo session.
func (m *model) openConnector(item *repoItem) {
	c, ok := m.cfg.ActiveConnectors[item.repo.DirName]
	if !ok {
		m.err = fmt.Errorf("connector %s is no longer configured", item.repo.DirName)
		return
	}
	sessionName := TmuxSessionName(item.repo.DirName, false)
	existed := TmuxHasSession(sessionName)
	if err := StartConnectorSession(sessionName, c); err != nil {
		m.err = err
		return
	}
	if !existed {
		item.status = statusClaude
		item.tmuxSes = sessionName
		m.rebuildDisplayOrder()
	} else {
		m.clearFlash(item)
	}
	m.openAsTab(item.repo, sessionName)
}

func (m *model) refuseConnector(what string) {
	m.err = fmt.Errorf("a connector cannot be %s", what)
}
