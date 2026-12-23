package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/stevenlawton/hive/ui"
)

const (
	extraSessionSep = "+"
	sessionEnvVar   = "HIVE_SESSION"
)

func nextSessionName(dirName string, has func(string) bool) string {
	base := TmuxSessionName(dirName, false)
	name := base
	for n := 2; has(name); n++ {
		name = base + extraSessionSep + strconv.Itoa(n)
	}
	return name
}

func splitExtraKey(key string) (base, n string, ok bool) {
	i := strings.LastIndex(key, extraSessionSep)
	if i <= 0 {
		return "", "", false
	}
	n = key[i+len(extraSessionSep):]
	if _, err := strconv.Atoi(n); err != nil {
		return "", "", false
	}
	return key[:i], n, true
}

func interactiveSessions(sessions []TmuxSession) map[string]string {
	live := make(map[string]string)
	for _, s := range sessions {
		if !s.IsRemote && !s.IsScratch && strings.HasPrefix(s.Name, tmuxPrefix) {
			live[s.RepoKey] = s.Name
		}
	}
	return live
}

func extraItem(base repoItem, n, session string) repoItem {
	r := base.repo
	r.ExtraOf = repoGroupKey(base.repo)
	r.PaneLabel = extraSessionSep + n
	if r.IsWorktree {
		r.PaneLabel = "wt:" + r.WorktreeBranch + r.PaneLabel
	}
	r.DirName += extraSessionSep + n
	r.Name += " " + extraSessionSep + n
	r.Short += extraSessionSep + n
	r.IsWorktree, r.Parent, r.WorktreeBranch = false, "", ""
	r.Favourite, r.Remote = false, false
	return repoItem{repo: r, status: statusClaude, tmuxSes: session, isExtraSession: true}
}

func (m *model) syncExtraItems(sessions []TmuxSession) []repoItem {
	live := interactiveSessions(sessions)

	have := make(map[string]bool)
	kept := make([]repoItem, 0, len(m.items))
	for _, it := range m.items {
		if it.isExtraSession {
			key := sanitizeSessionName(it.repo.DirName)
			if _, ok := live[key]; !ok {
				m.dropExtraPane(it.repo)
				continue
			}
			have[key] = true
		}
		kept = append(kept, it)
	}

	wanted := make(map[string][]repoItem)
	for key, session := range live {
		base, n, ok := splitExtraKey(key)
		if !ok || have[key] {
			continue
		}
		for _, it := range kept {
			r := it.repo
			if it.isExtraSession || it.isTGSession || r.IsCollection || r.IsConnector || r.IsScratch {
				continue
			}
			if sanitizeSessionName(r.DirName) == base {
				wanted[r.DirName] = append(wanted[r.DirName], extraItem(it, n, session))
				break
			}
		}
	}

	var added []repoItem
	out := make([]repoItem, 0, len(kept))
	for _, it := range kept {
		out = append(out, it)
		if it.isExtraSession || it.isTGSession {
			continue
		}
		extras := wanted[it.repo.DirName]
		slices.SortFunc(extras, func(a, b repoItem) int { return strings.Compare(a.tmuxSes, b.tmuxSes) })
		out = append(out, extras...)
		added = append(added, extras...)
		delete(wanted, it.repo.DirName)
	}
	m.items = out
	return added
}

func (m *model) dropExtraPane(repo Repo) {
	tab, ok := m.workspace.Tabs[repo.ExtraOf]
	if !ok {
		return
	}
	panes := tab.SplitPane
	if i := panes.IndexOfSession(TmuxSessionName(repo.DirName, false)); i >= 0 {
		focused := ""
		if split := panes.FocusedSplit(); split != nil {
			focused = split.SessionName
		}
		panes.RemoveSplit(panes.Splits[i].Label)
		if at := panes.IndexOfSession(focused); at >= 0 {
			panes.FocusIdx = at
		}
	}
	if len(panes.Splits) > 0 {
		return
	}
	activeID := ""
	if active := m.workspace.TabBar.ActiveTab(); active != nil {
		activeID = active.ID
	}
	m.workspace.CloseTab(repo.ExtraOf)
	if activeID == repo.ExtraOf {
		m.workspace.TabBar.SetActiveByID(ui.HomeTabID)
		if m.mode == viewWorkspace {
			m.mode = viewManager
			m.manager.Preview.Terminal.InvalidateResize()
		}
		return
	}
	m.workspace.TabBar.SetActiveByID(activeID)
}

func (m *model) placeExtra(repo Repo, session string) {
	tab, ok := m.workspace.Tabs[repo.ExtraOf]
	if !ok {
		label := repo.Short
		for _, it := range m.items {
			if it.repo.DirName == repo.ExtraOf {
				label = it.repo.Short
				break
			}
		}
		m.workspace.OpenTab(repo.ExtraOf, label, session, repo.PaneLabel)
		return
	}
	if tab.SplitPane.IndexOfSession(session) < 0 {
		tab.SplitPane.AddSplit(repo.PaneLabel, session)
	}
}

func (m *model) sharesWorktree(item repoItem) bool {
	for _, other := range m.items {
		if other.tmuxSes != "" && other.tmuxSes != item.tmuxSes && other.repo.Path == item.repo.Path {
			return true
		}
	}
	return false
}

func (m *model) discoverNewWorktrees(sessions []TmuxSession) {
	have := make(map[string]bool)
	for _, it := range m.items {
		have[sanitizeSessionName(it.repo.DirName)] = true
	}
	for key := range interactiveSessions(sessions) {
		if base, _, ok := splitExtraKey(key); ok {
			key = base
		}
		if have[key] || !strings.Contains(key, "-wt-") {
			continue
		}
		if at, wt, ok := m.findWorktree(key); ok {
			m.items = slices.Insert(m.items, at+1, repoItem{repo: wt})
			have[key] = true
		}
	}
}

func (m *model) findWorktree(key string) (int, Repo, bool) {
	for i, it := range m.items {
		if it.isExtraSession || it.isTGSession || it.repo.IsWorktree ||
			!strings.HasPrefix(key, sanitizeSessionName(it.repo.DirName)+"-wt-") {
			continue
		}
		for _, wt := range DiscoverWorktrees(it.repo) {
			if sanitizeSessionName(wt.DirName) == key {
				return i, wt, true
			}
		}
	}
	return 0, Repo{}, false
}

func (m *model) adoptOutsideSessions(sessions []TmuxSession) []repoItem {
	live := interactiveSessions(sessions)
	var adopted []repoItem
	for i := range m.items {
		it := &m.items[i]
		if it.isExtraSession || it.isTGSession || it.repo.IsCollection || it.repo.IsConnector || it.repo.IsScratch {
			continue
		}
		if it.tmuxSes != "" && it.status != statusRemote && it.status != statusDead {
			continue
		}
		session, ok := live[sanitizeSessionName(it.repo.DirName)]
		if !ok {
			continue
		}
		it.tmuxSes = session
		it.status = statusClaude
		adopted = append(adopted, *it)
	}
	return adopted
}

func (m *model) openTabInBackground(repo Repo, session string) {
	mode := m.mode
	activeID := ""
	if active := m.workspace.TabBar.ActiveTab(); active != nil {
		activeID = active.ID
	}
	focus := make(map[string]int)
	for id, tab := range m.workspace.Tabs {
		focus[id] = tab.SplitPane.FocusIdx
	}

	m.placeSession(repo, session)

	for id, idx := range focus {
		if tab, ok := m.workspace.Tabs[id]; ok {
			tab.SplitPane.FocusIdx = idx
		}
	}
	m.workspace.TabBar.SetActiveByID(activeID)
	m.mode = mode
}

func (m *model) placeSession(repo Repo, session string) {
	if repo.ExtraOf != "" {
		m.placeExtra(repo, session)
		return
	}
	if repo.IsWorktree && repo.Parent != "" {
		if _, ok := m.workspace.Tabs[repo.Parent]; !ok {
			for _, p := range m.items {
				if p.repo.DirName == repo.Parent && p.tmuxSes == "" {
					m.workspace.OpenTab(repo.Parent, p.repo.Short, session, "wt:"+repo.WorktreeBranch)
					return
				}
			}
		}
		m.openAsTab(repo, session)
		return
	}
	tab, ok := m.workspace.Tabs[repo.DirName]
	if !ok {
		m.openAsTab(repo, session)
		return
	}
	if tab.SplitPane.IndexOfSession(session) >= 0 {
		return
	}
	if i := tab.SplitPane.IndexOfSession(TmuxSessionName(repo.DirName, true)); i >= 0 {
		tab.SplitPane.RemoveSplit(tab.SplitPane.Splits[i].Label)
	}
	tab.SplitPane.AddSplit("main", session)
}

func sessionFromEnviron(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return ""
	}
	return environValue(string(data), sessionEnvVar)
}

func environValue(environ, key string) string {
	for _, kv := range strings.Split(environ, "\x00") {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}
