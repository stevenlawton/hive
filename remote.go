package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var (
	remoteCapacity = regexp.MustCompile(`Capacity:\s*(\d+)/`)
	remoteReady    = 10 * time.Second
)

func setRemoteInConfig(path, dirName string, on bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return err
	}
	if len(root.Content) == 0 {
		return fmt.Errorf("config is empty")
	}
	section, workspaces := yamlEntry(root.Content[0], "workspaces")
	if section == nil {
		return fmt.Errorf("config has no workspaces section")
	}
	lines := strings.SplitAfter(string(data), "\n")
	var drop []int
	add := map[int]string{}
	found := false
	for i := 0; i+1 < len(workspaces.Content); i += 2 {
		name, ws := workspaces.Content[i], workspaces.Content[i+1]
		if name.Value != dirName {
			continue
		}
		found = true
		key, _ := yamlEntry(ws, "remote")
		switch {
		case key != nil:
			drop = append(drop, key.Line-1)
			if on {
				add[key.Line-1] = strings.Repeat(" ", key.Column-1) + "remote: true\n"
			}
		case on:
			indent := name.Column + 3
			if len(ws.Content) > 0 {
				indent = ws.Content[0].Column - 1
			}
			add[name.Line] = strings.Repeat(" ", indent) + "remote: true\n"
		}
	}
	if !found && on {
		indent := 4
		if len(workspaces.Content) > 0 {
			indent = workspaces.Content[0].Column - 1
		}
		pad := strings.Repeat(" ", indent)
		add[section.Line] = pad + dirName + ":\n" + pad + "    remote: true\n"
	}
	var out strings.Builder
	for i := 0; i <= len(lines); i++ {
		out.WriteString(add[i])
		if i < len(lines) && !slices.Contains(drop, i) {
			out.WriteString(lines[i])
		}
	}
	if err := yamlRemoteIs([]byte(out.String()), dirName, on); err != nil {
		return fmt.Errorf("could not change %s safely, edit the config by hand: %w", dirName, err)
	}
	if err := os.WriteFile(path+".bak", data, 0o644); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out.String()), 0o644)
}

func yamlEntry(parent *yaml.Node, name string) (key, value *yaml.Node) {
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == name {
			return parent.Content[i], parent.Content[i+1]
		}
	}
	return nil, nil
}

func yamlRemoteIs(data []byte, dirName string, on bool) error {
	var parsed struct {
		Workspaces map[string]WorkspaceConfig `yaml:"workspaces"`
	}
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return err
	}
	if parsed.Workspaces[dirName].Remote != on {
		return fmt.Errorf("remote did not become %v", on)
	}
	return nil
}

func remoteSessions(screen string) int {
	found := remoteCapacity.FindStringSubmatch(screen)
	if found == nil {
		return 0
	}
	n, _ := strconv.Atoi(found[1])
	return n
}

func toggleRemote(cfg *Config, cfgPath, dirName string, on bool) (string, error) {
	repos := DiscoverRepos(cfg)
	i := slices.IndexFunc(repos, func(r Repo) bool { return r.DirName == dirName })
	if i < 0 || repos[i].IsCollection {
		return "", actionError{404, "no such repo"}
	}
	name := TmuxSessionName(dirName, true)
	if !on {
		if TmuxHasSession(name) {
			screen, err := TmuxCapturePane(name)
			if err != nil {
				return "", err
			}
			if n := remoteSessions(screen); n > 0 {
				return "", fmt.Errorf("%d started from the Claude app still running here. Finish them first", n)
			}
		}
		if err := setRemoteInConfig(cfgPath, dirName, false); err != nil {
			return "", err
		}
		if TmuxHasSession(name) {
			if err := TmuxKillSession(name); err != nil {
				return "", err
			}
		}
		return "Off. The Claude app can no longer start sessions here.", nil
	}
	if err := setRemoteInConfig(cfgPath, dirName, true); err != nil {
		return "", err
	}
	if !TmuxHasSession(name) {
		if err := TmuxNewSessionWithCmd(name, repos[i].Path, claudeCommand("remote-control")); err != nil {
			return "", err
		}
	}
	for deadline := time.Now().Add(remoteReady); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if screen, err := TmuxCapturePane(name); err == nil && strings.Contains(screen, "Capacity:") {
			return "On. Start a session for this folder in the Claude app.", nil
		}
	}
	return "Turned on, but it is not ready. It may be asking a question at the desk, in tmux session " + name + ".", nil
}

func (m *model) pullRemoteFlags() {
	fresh, err := LoadConfig(m.cfgPath)
	if err != nil {
		return
	}
	for i := range m.items {
		repo := &m.items[i].repo
		ws, ok := m.cfg.Workspaces[repo.DirName]
		if !ok || repo.IsWorktree {
			continue
		}
		ws.Remote = fresh.Workspaces[repo.DirName].Remote
		m.cfg.Workspaces[repo.DirName] = ws
		repo.Remote = ws.Remote
	}
}
