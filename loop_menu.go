package main

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type loopMenu struct {
	open   bool
	tabID  string
	x      int
	cursor int
	rows   []loopRow
}

type loopRow struct {
	text    string
	session string
	stop    bool
}

type loopMenuMsg struct{ index, x int }

type loopRowClickMsg struct{ row int }

type hiddenPane struct{ tab, label string }

func (m *model) hideLoopPanes() {
	loops := loadLoops()
	for session, pane := range m.hiddenLoops {
		if l, kept := loops[session]; kept && !l.Shown && !l.Stopping {
			continue
		}
		delete(m.hiddenLoops, session)
		if tab, ok := m.workspace.Tabs[pane.tab]; ok && tab.SplitPane.IndexOfSession(session) < 0 && TmuxHasSession(session) {
			focus := tab.SplitPane.FocusIdx
			tab.SplitPane.AddSplit(pane.label, session)
			tab.SplitPane.FocusIdx = focus
		}
	}
	for id, tab := range m.workspace.Tabs {
		for _, session := range slices.Sorted(maps.Keys(loops)) {
			i := tab.SplitPane.IndexOfSession(session)
			if i < 0 || loops[session].Shown || loops[session].Stopping {
				continue
			}
			pane := hiddenPane{id, tab.SplitPane.Splits[i].Label}
			if m.removeLoopPane(id, i) {
				if m.hiddenLoops == nil {
					m.hiddenLoops = map[string]hiddenPane{}
				}
				m.hiddenLoops[session] = pane
			}
		}
	}
}

func (m *model) removeLoopPane(tabID string, i int) bool {
	tab, ok := m.workspace.Tabs[tabID]
	if !ok || i < 0 || len(tab.SplitPane.Splits) < 2 {
		return false
	}
	panes := tab.SplitPane
	focused := ""
	if split := panes.FocusedSplit(); split != nil {
		focused = split.SessionName
	}
	panes.RemoveSplit(panes.Splits[i].Label)
	if at := panes.IndexOfSession(focused); at >= 0 {
		panes.FocusIdx = at
	}
	return true
}

func (m *model) tabLoops(tabID string) []keptLoop {
	var path string
	for _, it := range m.items {
		if it.repo.DirName == tabID {
			path = it.repo.Path
		}
	}
	var out []keptLoop
	loops := loadLoops()
	for _, session := range slices.Sorted(maps.Keys(loops)) {
		if l := loops[session]; path != "" && (l.Cwd == path || strings.HasPrefix(l.Cwd, path+"/")) {
			out = append(out, l)
		}
	}
	return out
}

func loopWhere(l keptLoop) string {
	if _, rest, found := strings.Cut(l.Cwd, "/.worktrees/"); found {
		name, _, _ := strings.Cut(rest, "/")
		return "wt:" + name
	}
	return "main"
}

func (m *model) openLoopMenu(msg loopMenuMsg) {
	tabs := m.workspace.TabBar.Tabs
	if msg.index < 0 || msg.index >= len(tabs) {
		return
	}
	menu := loopMenu{tabID: tabs[msg.index].ID, x: msg.x}
	for _, l := range m.tabLoops(menu.tabID) {
		name := l.Start + " · " + loopWhere(l)
		switch {
		case l.GaveUp != "":
			name += " (stopped: " + l.GaveUp + ")"
		case !l.WakeAt.IsZero():
			name += " (until " + l.WakeAt.Local().Format("15:04") + ")"
		}
		verb := "Show "
		if l.Shown {
			verb = "Hide "
		}
		menu.rows = append(menu.rows,
			loopRow{text: verb + name, session: l.Session},
			loopRow{text: "Stop looping " + filepath.Base(l.Start) + " · " + loopWhere(l), session: l.Session, stop: true})
	}
	menu.open = len(menu.rows) > 0
	m.loops = menu
}

func (m *model) pickLoopRow(i int) {
	menu := m.loops
	m.loops = loopMenu{}
	if i < 0 || i >= len(menu.rows) {
		return
	}
	row := menu.rows[i]
	if row.stop {
		if err := stopLoop(row.session); err != nil {
			m.err = err
		}
		m.hideLoopPanes()
		return
	}
	var picked keptLoop
	if _, err := editLoop(row.session, func(l *keptLoop) { l.Shown = !l.Shown; picked = *l }); err != nil {
		m.err = err
		return
	}
	tab, ok := m.workspace.Tabs[menu.tabID]
	if !ok {
		return
	}
	at := tab.SplitPane.IndexOfSession(row.session)
	if !picked.Shown {
		m.removeLoopPane(menu.tabID, at)
		return
	}
	if at < 0 && TmuxHasSession(row.session) {
		tab.SplitPane.AddSplit(loopWhere(picked), row.session)
		at = len(tab.SplitPane.Splits) - 1
	}
	if at >= 0 {
		m.workspace.TabBar.SetActiveByID(menu.tabID)
		tab.SplitPane.SetFocus(at)
	}
}

func (m model) handleLoopKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case "up", "k":
		m.loops.cursor = max(m.loops.cursor-1, 0)
	case "down", "j":
		m.loops.cursor = min(m.loops.cursor+1, len(m.loops.rows)-1)
	case "enter":
		m.pickLoopRow(m.loops.cursor)
	case "esc", "escape":
		m.loops = loopMenu{}
	}
	return m, nil
}

func (l loopMenu) width(screen int) int {
	width := 0
	for _, r := range l.rows {
		width = max(width, ansi.StringWidth(r.text)+4)
	}
	return min(width, max(screen, 1))
}

func (l loopMenu) left(screen int) int { return max(min(l.x, screen-l.width(screen)), 0) }

func (l loopMenu) rowAt(x, y, screen int) int {
	row := y - 2
	if x < l.left(screen) || x >= l.left(screen)+l.width(screen) || row < 0 || row >= len(l.rows) {
		return -1
	}
	return row
}

func renderLoopMenu(l loopMenu, screen int) string {
	inner := l.width(screen) - 2
	rows := make([]string, len(l.rows))
	for i, r := range l.rows {
		style := cannedRowStyle
		if i == l.cursor {
			style = cannedSelectedStyle
		}
		rows[i] = style.Width(inner).Render(" " + truncateCells(r.text, inner-2))
	}
	return cannedBorderStyle.Render(strings.Join(rows, "\n"))
}
