package main

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

func currentTabs() ([]liveTab, bool) {
	published := publishedTabs.Load()
	if published == nil {
		return nil, false
	}
	pids, loops := panePIDs(), loadLoops()
	sessions := slices.Collect(maps.Keys(pids))
	for session := range loops {
		if _, ok := pids[session]; !ok {
			sessions = append(sessions, session)
		}
	}
	slices.Sort(sessions)
	return deskTabs(*published, sessions, func(session string) (claudeSessionMeta, bool) {
		meta, ok := findClaudeUnder(pids[session], sessionsDir())
		if l, kept := loops[session]; kept && !ok {
			return claudeSessionMeta{CWD: l.Cwd}, true
		}
		return meta, ok
	}), true
}

func deskTabs(published []liveTab, sessions []string, claude func(string) (claudeSessionMeta, bool)) []liveTab {
	listed := map[string]bool{}
	tabs := make([]liveTab, len(published))
	for i, tab := range published {
		panes := []livePane{}
		for _, p := range tab.Panes {
			listed[p.Session] = true
			if isRemoteSession(p.Session) {
				if _, ok := claude(p.Session); !ok {
					continue
				}
			}
			panes = append(panes, p)
		}
		tab.Panes = panes
		tabs[i] = tab
	}
	for _, session := range sessions {
		if listed[session] || session == tmuxControlSessionName {
			continue
		}
		meta, ok := claude(session)
		if !ok || meta.CWD == "" {
			continue
		}
		repo, label := meta.CWD, strings.TrimPrefix(session, tmuxPrefix)
		for _, dir := range []string{"/.claude/worktrees/", "/.worktrees/"} {
			if root, rest, found := strings.Cut(meta.CWD, dir); found {
				name, _, _ := strings.Cut(rest, "/")
				repo, label = root, "wt:"+name
				break
			}
		}
		at, best := -1, 0
		for i, t := range tabs {
			if t.repoPath != "" && len(t.repoPath) > best && (repo == t.repoPath || strings.HasPrefix(repo, t.repoPath+"/")) {
				at, best = i, len(t.repoPath)
			}
		}
		if at < 0 {
			id := filepath.Base(repo)
			if at = slices.IndexFunc(tabs, func(t liveTab) bool { return t.ID == id }); at < 0 {
				at = len(tabs)
				tabs = append(tabs, liveTab{ID: id, repoPath: repo, Panes: []livePane{}})
			}
		}
		tabs[at].Panes = append(tabs[at].Panes, livePane{Session: session, Label: label})
	}
	return tabs
}

func isRemoteSession(name string) bool {
	return strings.HasPrefix(name, tmuxRemotePrefix) || strings.HasPrefix(name, legacyRemotePrefix)
}
