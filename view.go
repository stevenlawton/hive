package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/stevenlawton/hive/bus"
	"github.com/stevenlawton/hive/ui"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#ff8c00")).Padding(1, 0, 0, 1)
	subtitleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Padding(0, 0, 0, 1)
	cursorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8c00")).Bold(true)
	nameStyle     = lipgloss.NewStyle().Bold(true).Width(36)
	claudeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8c00")).Width(50)
	shellStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#00bbff")).Width(50)
	idleStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#555555")).Width(50)
	remoteStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8c00"))
	scratchStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#555555")).Italic(true)
	deadStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000")).Bold(true)
	waitStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffff00"))
	telegramStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#0088cc")).Width(50)
	helpStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#555555")).Padding(1, 0, 0, 1)
	barKeyStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8c00"))
	barValStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
	sectionStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#555555")).Bold(true).Padding(0, 0, 0, 1)
	dividerStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#333333"))
)

type viewItem struct {
	index int
	item  repoItem
}

func (m model) View() tea.View {
	var content string
	var paneCursor *tea.Cursor
	var layout listLayout
	switch m.mode {
	case viewHelp:
		content = m.viewHelp()
	case viewEdit:
		content = m.viewEdit()
	case viewConfirm:
		content = m.viewConfirmModal()
	case viewWorkspace:
		m.workspace.SetSize(m.width, m.height)
		// The status bar wraps to as many lines as the hints need, but the
		// layout reserves exactly one. Overlay the bar rather than appending
		// it, so a wrapped bar covers the bottom of the content instead of
		// pushing the frame past the terminal height — and so tapping a chord
		// never resizes the tmux panes underneath.
		statusBar := m.renderWorkspaceStatusBar()
		content = overlayBottom(m.workspace.View(""), statusBar, m.height)
		paneCursor = m.workspaceCursorLocal()
		if m.drawerOpen {
			panel := m.renderTodoDrawer(m.width, m.drawerPanelHeight())
			content = overlayBottom(content, panel, m.height)
			paneCursor = nil // drawer owns focus; its input cursor resolves via the sentinel
		}
		if m.future.open {
			content = overlayBox(content, renderFutureMenu(m.future), m.future.geom.x, m.future.geom.y)
			paneCursor = nil // the popup owns input; its field draws its own cursor
		}
		if m.canned.open {
			content = overlayBox(content, m.renderCannedPopup(), m.canned.geom.x, m.canned.geom.y)
			paneCursor = nil // the popup owns input; its form draws its own cursor
		}
		if m.loops.open {
			content = overlayBox(content, renderLoopMenu(m.loops, m.width), m.loops.left(m.width), 1)
			paneCursor = nil
		}
	case viewBus:
		m.workspace.TabBar.Width = m.width
		tabBar := m.workspace.TabBar.View()
		content = tabBar + "\n" + m.viewBus()
	case viewWorktree:
		content = m.viewWorktreeModal()
	case viewAttach:
		content = "" // TUI hidden during attach
	default:
		// Manager view — two-pane layout with tab bar always visible
		m.workspace.TabBar.Width = m.width
		tabBar := m.workspace.TabBar.View()
		managerHeight := m.height - 1 // reserve one line for the tab bar
		drawerPanel := ""
		if m.drawerOpen {
			dh := m.drawerPanelHeight()
			drawerPanel = m.renderTodoDrawer(m.width, dh)
			managerHeight -= dh
		}
		listContent, l := m.viewList()
		layout = l
		m.manager.SetSize(m.width, managerHeight)
		statusBar := m.renderStatusBar() + "\n" + m.renderKeyBarString()
		managerContent := m.manager.View(listContent, statusBar)
		content = tabBar + "\n" + managerContent
		if drawerPanel != "" {
			content += "\n" + drawerPanel
		}
		// Shift layout Y positions down for tab bar
		for k, y := range layout.itemY {
			layout.itemY[k] = y + 1
		}
		layout.keyBarY++
	}

	// Locate the sentinel embedded at the active input (text field or session
	// pane), turn it into a real hardware cursor, and strip it from the frame.
	content, cur := m.resolveFrameCursor(content, paneCursor)
	v := tea.NewView(content)
	if cur != nil {
		v.Cursor = cur
	}
	v.AltScreen = true
	if m.mode == viewWorkspace {
		v.MouseMode = tea.MouseModeAllMotion
	} else {
		v.MouseMode = tea.MouseModeCellMotion
	}

	v.OnMouse = func(msg tea.MouseMsg) tea.Cmd {
		mouse := msg.Mouse()
		switch msg.(type) {
		case tea.MouseClickMsg:
			if m.loops.open {
				row := m.loops.rowAt(mouse.X, mouse.Y, m.width)
				return func() tea.Msg { return loopRowClickMsg{row: row} }
			}
			if m.mode == viewWorkspace && mouse.Button == tea.MouseRight && mouse.Y == 0 {
				x := 0
				for i, w := range m.workspace.TabBar.TabWidths() {
					if mouse.X >= x && mouse.X < x+w {
						index, at := i, x
						return func() tea.Msg { return loopMenuMsg{index: index, x: at} }
					}
					x += w
				}
				return nil
			}
			if m.canned.open {
				// The popup swallows every click: on a row it fires that
				// prompt, anywhere else it just closes.
				row := m.canned.geom.rowAt(mouse.X, mouse.Y)
				return func() tea.Msg { return cannedRowClickMsg{row: row} }
			}
			if m.mode == viewWorkspace {
				// Right-click a pane → canned prompts for that pane's session
				if mouse.Button == tea.MouseRight {
					if tab := m.workspace.ActiveTab(); tab != nil {
						if idx := m.splitHitTest(tab, mouse.X, mouse.Y); idx >= 0 {
							ses := tab.SplitPane.Splits[idx].SessionName
							x, y := mouse.X, mouse.Y
							return func() tea.Msg {
								return cannedOpenMsg{session: ses, x: x, y: y}
							}
						}
					}
					return nil
				}
				// Click on tab bar (row 0) → switch tab
				if mouse.Y == 0 {
					widths := m.workspace.TabBar.TabWidths()
					x := 0
					for i, w := range widths {
						if mouse.X >= x && mouse.X < x+w {
							idx := i
							return func() tea.Msg { return tabClickMsg{index: idx} }
						}
						x += w
					}
				}
				if tab := m.workspace.ActiveTab(); tab != nil {
					if i, b := tab.SplitPane.ButtonAt(mouse.X, mouse.Y-1); b != ui.NoButton {
						return func() tea.Msg { return paneButtonMsg{index: i, button: b} }
					}
				}
				// Press on a divider → start dragging it (takes priority over
				// pane focus so a divider press doesn't also switch focus).
				if tab := m.workspace.ActiveTab(); tab != nil {
					if di := m.dividerHitTest(tab, mouse.X, mouse.Y); di >= 0 {
						press := dividerPressMsg{index: di}
						if s := m.splitHitTest(tab, mouse.X, mouse.Y); s >= 0 && tab.SplitPane.Splits[s].Folded {
							press.strip, press.onStrip = s, true
						}
						return func() tea.Msg { return press }
					}
				}
				if t, ok := m.paneMouseTarget(mouse.X, mouse.Y); ok {
					t.kind, t.button, t.mod, t.x, t.y = paneMousePress, mouse.Button, mouse.Mod, mouse.X, mouse.Y
					return func() tea.Msg { return t }
				}
				// Click on split pane → focus it
				if tab := m.workspace.ActiveTab(); tab != nil {
					if idx := m.splitHitTest(tab, mouse.X, mouse.Y); idx >= 0 {
						return func() tea.Msg { return splitClickMsg{index: idx} }
					}
				}
			} else {
				// Click on tab bar (row 0) → switch tab
				if mouse.Y == 0 {
					widths := m.workspace.TabBar.TabWidths()
					x := 0
					for i, w := range widths {
						if mouse.X >= x && mouse.X < x+w {
							idx := i
							return func() tea.Msg { return tabClickMsg{index: idx} }
						}
						x += w
					}
				}
				// Click on list item → select it
				for idx, y := range layout.itemY {
					if mouse.Y == y {
						clickIdx := idx
						return func() tea.Msg { return itemClickMsg{index: clickIdx} }
					}
				}
				// Click on key bar → trigger action
				if mouse.Y >= layout.keyBarY {
					row := mouse.Y - layout.keyBarY
					for _, btn := range layout.keyButtons {
						if btn.row == row && mouse.X >= btn.xStart && mouse.X < btn.xEnd {
							action := btn.action
							return func() tea.Msg { return keyBarClickMsg{action: action} }
						}
					}
				}
			}
		case tea.MouseMotionMsg:
			if m.mouseGrab != nil {
				ev := paneMouseMsg{kind: paneMouseDrag, mod: mouse.Mod, x: mouse.X, y: mouse.Y}
				return func() tea.Msg { return ev }
			}
			if m.canned.open {
				row := m.canned.geom.rowAt(mouse.X, mouse.Y)
				return func() tea.Msg { return cannedHoverMsg{row: row} }
			}
			if m.mode == viewWorkspace {
				// Dragging a divider consumes motion (and suppresses hover-focus).
				if m.draggingDivider >= 0 {
					pos := mouse.X
					if tab := m.workspace.ActiveTab(); tab != nil && tab.SplitPane.Orientation == ui.SplitHorizontal {
						pos = mouse.Y - 1
					}
					p := pos
					return func() tea.Msg { return dividerDragMsg{pos: p} }
				}
				if tab := m.workspace.ActiveTab(); tab != nil && len(tab.SplitPane.Splits) > 1 {
					// Light the divider under the pointer (and unlight it on
					// the way out) so it reads as draggable before the press.
					di := m.dividerHitTest(tab, mouse.X, mouse.Y)
					if _, b := tab.SplitPane.ButtonAt(mouse.X, mouse.Y-1); b != ui.NoButton {
						di = -1
					}
					if di != tab.SplitPane.HoverDivider {
						d := di
						return func() tea.Msg { return dividerHoverMsg{index: d} }
					}
					// Over a divider, not a pane: don't pull focus through it.
					if di >= 0 {
						return nil
					}
					// Auto-focus split pane on hover
					idx := m.splitHitTest(tab, mouse.X, mouse.Y)
					if idx >= 0 && idx != tab.SplitPane.FocusIdx && !tab.SplitPane.Splits[idx].Folded {
						i := idx
						return func() tea.Msg { return splitClickMsg{index: i} }
					}
				}
			}
		case tea.MouseReleaseMsg:
			if m.mode == viewWorkspace && !m.canned.open && m.draggingDivider < 0 {
				ev := paneMouseMsg{kind: paneMouseRelease, mod: mouse.Mod, x: mouse.X, y: mouse.Y}
				return func() tea.Msg { return ev }
			}
			if m.draggingDivider >= 0 {
				return func() tea.Msg { return dividerReleaseMsg{} }
			}
		case tea.MouseWheelMsg:
			dir := 1
			if mouse.Button == tea.MouseWheelUp {
				dir = -1
			}
			if m.canned.open {
				return func() tea.Msg { return cannedScrollMsg{dir: dir} }
			}
			return func() tea.Msg { return scrollMsg{dir: dir} }
		}
		return nil
	}

	return v
}

// overlayBottom draws panel over the bottom rows of content without resizing
// the underlying panes — content is normalized to height lines, then the last
// len(panel) lines are replaced. Used to float the todo drawer over a tab.
func overlayBottom(content, panel string, height int) string {
	lines := strings.Split(content, "\n")
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	panelLines := strings.Split(panel, "\n")
	if len(panelLines) > height {
		panelLines = panelLines[len(panelLines)-height:]
	}
	start := height - len(panelLines)
	for i, pl := range panelLines {
		lines[start+i] = pl
	}
	return strings.Join(lines, "\n")
}

// overlayBox draws a self-contained box over content at (x, y), splicing it
// into each covered row and leaving every other row untouched. Rows past the
// bottom of the content are dropped rather than extending the frame, so a
// popup near the last line can't push the frame past the terminal height.
//
// The box must carry its own styling: the splice resumes whatever the
// underlying row was doing on either side of it.
func overlayBox(content, box string, x, y int) string {
	lines := strings.Split(content, "\n")
	for i, boxLine := range strings.Split(box, "\n") {
		row := y + i
		if row < 0 || row >= len(lines) {
			continue
		}
		lines[row] = spliceLine(lines[row], boxLine, x)
	}
	return strings.Join(lines, "\n")
}

// spliceLine replaces cells [x, x+width(insert)) of an ANSI-styled line.
func spliceLine(line, insert string, x int) string {
	left := ansi.Truncate(line, x, "")
	if pad := x - lipgloss.Width(left); pad > 0 {
		left += strings.Repeat(" ", pad)
	}
	right := ansi.TruncateLeft(line, x+lipgloss.Width(insert), "")
	return left + insert + right
}

// resolveFrameCursor converts the zero-width cursor sentinel embedded in the
// composed frame into a real hardware cursor. The offset (paneCursor for a
// session pane, else the focused text field's own cursor) is added to the
// sentinel's screen position; the sentinel is then stripped from the frame.
func (m model) resolveFrameCursor(frame string, paneCursor *tea.Cursor) (string, *tea.Cursor) {
	local := paneCursor
	if local == nil {
		local = m.focusedInputCursor()
	}
	idx := strings.Index(frame, ui.CursorSentinel)
	if idx < 0 || local == nil {
		if idx >= 0 {
			frame = strings.ReplaceAll(frame, ui.CursorSentinel, "")
		}
		return frame, nil
	}
	pre := frame[:idx]
	row := strings.Count(pre, "\n")
	col := lipgloss.Width(pre[strings.LastIndex(pre, "\n")+1:])
	frame = strings.ReplaceAll(frame, ui.CursorSentinel, "")

	cur := tea.NewCursor(col+local.X, row+local.Y)
	cur.Color = local.Color
	cur.Shape = local.Shape
	cur.Blink = local.Blink
	return frame, cur
}

// focusedInputCursor returns the real cursor of whichever hive text field is
// focused (nil if none). Fields have their virtual cursor disabled, so
// Cursor() reports a hardware cursor offset within the field.
func (m model) focusedInputCursor() *tea.Cursor {
	switch {
	case m.drawerOpen && m.drawerInputOn:
		return m.drawerInput.Cursor()
	case m.mode == viewWorktree && m.wtFocus < wtFieldCount:
		return m.wtFields[m.wtFocus].Cursor()
	case m.mode == viewEdit && m.editFocus < len(m.editFields):
		return m.editFields[m.editFocus].Cursor()
	case m.mode == viewBus:
		return m.busCompose.Cursor()
	case m.mode == viewPromote:
		return m.promote.Cursor()
	case m.filtering:
		return m.filter.Cursor()
	}
	return nil
}

// workspaceCursorLocal returns the focused session pane's cursor offset (its
// tmux cursor position, translated to on-screen rows by TerminalPane.View),
// or nil when the pane isn't showing a cursor (unfocused, scrolled, hidden).
func (m model) workspaceCursorLocal() *tea.Cursor {
	term := m.focusedTerminal()
	if term == nil || !term.CursorResolved {
		return nil
	}
	c := tea.NewCursor(term.CursorLocalX, term.CursorLocalY)
	c.Color = lipgloss.Color("#ff8c00")
	c.Blink = true
	return c
}

type listLayout struct {
	itemY      map[int]int // displayOrder index → screen Y
	keyBarY    int
	keyButtons []keyBarButton
}

func (m model) viewList() (string, listLayout) {
	layout := listLayout{itemY: make(map[int]int)}

	w := m.manager.ListWidth
	if w < 28 {
		w = 28
	}

	var content strings.Builder

	if m.filtering {
		content.WriteString(subtitleStyle.UnsetPadding().Render(" " + ui.CursorSentinel + m.filter.View()))
		content.WriteString("\n")
	}

	if m.mode == viewPromote {
		content.WriteString(subtitleStyle.UnsetPadding().Render(" Promote to ~/repos/"))
		content.WriteString(ui.CursorSentinel + m.promote.View())
		content.WriteString("\n")
	}

	// Build display lines from displayOrder (already sorted: active > favourites > rest)
	type displayLine struct {
		text      string
		cursorPos int // position in displayOrder, -1 for section headers
	}
	var lines []displayLine

	lastSection := ""
	for cursorPos, itemIdx := range m.displayOrder {
		section := m.itemSection[itemIdx]

		if section != lastSection {
			lines = append(lines, displayLine{
				text:      sectionStyle.UnsetPadding().Render(" ── " + section + " ──"),
				cursorPos: -1,
			})
			lastSection = section
		}

		vi := viewItem{index: cursorPos, item: m.items[itemIdx]}
		rendered := m.renderItem(vi)
		// renderItem may return multiple lines (description subtitle).
		for j, part := range strings.Split(rendered, "\n") {
			cp := cursorPos
			if j > 0 {
				cp = -1 // subtitle lines are not clickable
			}
			lines = append(lines, displayLine{
				text:      part,
				cursorPos: cp,
			})
		}
	}

	if len(m.displayOrder) == 0 {
		lines = append(lines, displayLine{text: subtitleStyle.UnsetPadding().Render("  no matches"), cursorPos: -1})
	}

	// Calculate visible window
	// Reserved: status bar (1) + key bar (2)
	reserved := 3
	if m.filtering {
		reserved++
	}
	if m.mode == viewPromote {
		reserved++
	}
	if len(lines) > (m.height - reserved - 1) {
		reserved++ // scroll indicator
	}
	maxVisible := m.height - reserved
	if maxVisible < 5 {
		maxVisible = 5
	}

	// Find which line the cursor is on
	cursorLine := 0
	for i, l := range lines {
		if l.cursorPos == m.cursor {
			cursorLine = i
			break
		}
	}

	// Scroll window around cursor
	start := 0
	if len(lines) > maxVisible {
		start = cursorLine - maxVisible/2
		if start < 0 {
			start = 0
		}
		if start+maxVisible > len(lines) {
			start = len(lines) - maxVisible
		}
	}
	end := start + maxVisible
	if end > len(lines) {
		end = len(lines)
	}

	// Track Y positions for mouse support
	yOffset := 0
	if m.filtering {
		yOffset++
	}
	if m.mode == viewPromote {
		yOffset++
	}

	// Render visible lines, clamping to column width
	for i, l := range lines[start:end] {
		content.WriteString(ui.ClampToWidth(l.text, w))
		content.WriteString("\n")
		if l.cursorPos >= 0 {
			layout.itemY[l.cursorPos] = yOffset + i
		}
	}

	// Scroll indicator
	if len(lines) > maxVisible {
		pos := fmt.Sprintf(" %d/%d", m.cursor+1, len(m.displayOrder))
		content.WriteString(subtitleStyle.UnsetPadding().Render(pos))
	}

	// Track key bar Y for mouse support
	totalLines := strings.Count(content.String(), "\n") + 1
	layout.keyBarY = totalLines + 1 // +1 for status bar line

	_, buttons := m.renderKeyBar()
	layout.keyButtons = buttons

	if m.err != nil {
		content.WriteString("\n")
		content.WriteString(deadStyle.Render("  error: " + errOneLine(m.err, m.width)))
	}

	return content.String(), layout
}

func (m model) viewHelp() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render("⚡ Hive — Help"))
	b.WriteString("\n\n")

	bindings := m.keys.FullHelp()
	for _, group := range bindings {
		for _, binding := range group {
			help := binding.Help()
			key := barKeyStyle.Render(fmt.Sprintf("  %-14s", help.Key))
			desc := barValStyle.Render(help.Desc)
			b.WriteString(key + desc + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString(helpStyle.Render("Press ? or esc to return"))

	return b.String()
}

var (
	editLabelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Width(14)
	editActiveStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8c00"))
	editBoxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#555555")).Padding(1, 2).Width(50)
)

func (m model) viewConfirmModal() string {
	var form strings.Builder

	form.WriteString(titleStyle.UnsetPadding().Render("⚡ Confirm"))
	form.WriteString("\n\n")
	form.WriteString(waitStyle.Render("  " + m.confirmMsg))
	form.WriteString("\n\n")
	form.WriteString(helpStyle.UnsetPadding().Render("y confirm  n cancel"))

	box := editBoxStyle.Render(form.String())

	// Center vertically and horizontally
	boxLines := strings.Split(box, "\n")
	padTop := (m.height - len(boxLines)) / 2
	padLeft := (m.width - lipgloss.Width(boxLines[0])) / 2
	if padTop < 0 {
		padTop = 0
	}
	if padLeft < 0 {
		padLeft = 0
	}

	var out strings.Builder
	for range padTop {
		out.WriteString("\n")
	}
	leftPad := strings.Repeat(" ", padLeft)
	for _, line := range boxLines {
		out.WriteString(leftPad + line + "\n")
	}

	return out.String()
}

// viewWorktreeModal renders the worktree-creation form as a centered modal
// box, used for both the manager-initiated worktree and the workspace split.
func (m model) viewWorktreeModal() string {
	var form strings.Builder

	title := "⚡ New Worktree"
	if m.wtSplitMode {
		title = "⚡ New Worktree Split"
	}
	form.WriteString(titleStyle.UnsetPadding().Render(title))
	form.WriteString("\n\n")

	for i, f := range m.wtFields {
		marker := "  "
		sentinel := ""
		if i == m.wtFocus {
			marker = editActiveStyle.Render("> ")
			sentinel = ui.CursorSentinel
		}
		form.WriteString(marker + sentinel + f.View() + "\n")
	}

	check := "[ ]"
	if m.wtYolo {
		check = editActiveStyle.Render("[✓]")
	}
	prefix := "  "
	if m.wtFocus == wtFieldCount {
		prefix = editActiveStyle.Render("> ")
	}
	form.WriteString("\n" + prefix + check + " Yolo\n")
	form.WriteString("\n" + helpStyle.UnsetPadding().Render("enter create  tab next  esc cancel"))

	box := editBoxStyle.Render(form.String())

	// Center vertically and horizontally
	boxLines := strings.Split(box, "\n")
	padTop := (m.height - len(boxLines)) / 2
	padLeft := (m.width - lipgloss.Width(boxLines[0])) / 2
	if padTop < 0 {
		padTop = 0
	}
	if padLeft < 0 {
		padLeft = 0
	}

	var out strings.Builder
	for range padTop {
		out.WriteString("\n")
	}
	leftPad := strings.Repeat(" ", padLeft)
	for _, line := range boxLines {
		out.WriteString(leftPad + line + "\n")
	}

	return out.String()
}

func (m model) viewEdit() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render("⚡ Edit — " + m.editDirName))
	b.WriteString("\n\n")

	// Text fields
	for i, field := range m.editFields {
		marker := "  "
		sentinel := ""
		if i == m.editFocus {
			marker = editActiveStyle.Render("> ")
			sentinel = ui.CursorSentinel
		}
		b.WriteString(marker + sentinel + field.View() + "\n")
	}

	b.WriteString("\n")

	// Toggle fields
	toggleLabels := []string{"Yolo", "Remote", "Favourite", "Collection", "Worktree init"}
	for i, label := range toggleLabels {
		focusIdx := editToggleYolo + i
		marker := "  "
		if focusIdx == m.editFocus {
			marker = editActiveStyle.Render("> ")
		}

		checkbox := "[ ]"
		if m.editToggles[i] {
			checkbox = editActiveStyle.Render("[✓]")
		}

		b.WriteString(fmt.Sprintf("%s%s %s\n", marker, editLabelStyle.Render(label+":"), checkbox))
	}

	b.WriteString("\n")
	b.WriteString(dividerStyle.Render(strings.Repeat("─", 40)))
	b.WriteString("\n")

	hints := []struct{ key, val string }{
		{"Tab/↑↓", "navigate"},
		{"Space/Enter", "toggle"},
		{"Ctrl+S", "save"},
		{"Esc", "cancel"},
	}
	var parts []string
	for _, h := range hints {
		parts = append(parts, barKeyStyle.Render(h.key)+" "+barValStyle.Render(h.val))
	}
	b.WriteString(helpStyle.Render(strings.Join(parts, "  ")))

	return b.String()
}

func (m model) renderItem(vi viewItem) string {
	indent := ""
	if vi.item.repo.Parent != "" && m.itemSection[m.displayOrder[vi.index]] != "active" {
		indent = "  "
	}

	cursor := indent + "  "
	if vi.index == m.cursor {
		cursor = indent + cursorStyle.Render("> ")
	}

	// Prefix the visible name with a surface emoji so it's identifiable
	// even in narrow panes where the right-side status badge gets clipped.
	// 📱 = TG-driven (bot is the active surface)
	// 🖥️  = desktop-driven (interactive tmux is the active surface)
	rawName := vi.item.repo.Name
	switch {
	case vi.item.isTGSession:
		rawName = "📱 " + rawName
	case vi.item.status == statusClaude || vi.item.status == statusShell:
		rawName = "🖥️  " + rawName
	}

	name := rawName
	if vi.item.isTGSession {
		// Synthetic TG row: dim the name so it reads as a peer of its
		// parent repo row, not a duplicate.
		name = scratchStyle.Width(36).Render(name)
	} else if vi.item.repo.IsArchived {
		name = scratchStyle.Width(36).Render(name) // dim, like scratch
	} else if vi.item.repo.IsCollection {
		name = sectionStyle.UnsetPadding().Width(36).Render("▸ " + name)
	} else if vi.item.repo.IsScratch {
		name = scratchStyle.Width(36).Render(name)
	} else if vi.item.repo.IsConnector {
		name = nameStyle.Render("⇄ " + name)
	} else {
		name = nameStyle.Render(name)
	}

	// Build flags as inline icons. Synth TG rows don't show repo-level
	// flags (Favourite/Remote/Yolo/alerts) — those belong on the parent
	// repo row to avoid double-rendering.
	var flags []string
	if !vi.item.isTGSession {
		if vi.item.repo.Favourite {
			flags = append(flags, barKeyStyle.Render("★"))
		}
		if vi.item.repo.Remote {
			flags = append(flags, remoteStyle.Render("📡"))
		}
		if vi.item.repo.Yolo {
			flags = append(flags, waitStyle.Render("⚡"))
		}
		if alert, ok := m.alerts[vi.item.repo.DirName]; ok {
			flags = append(flags, waitStyle.Render(alert))
		}
	}

	flagStr := ""
	if len(flags) > 0 {
		flagStr = strings.Join(flags, " ") + " "
	}

	status := m.renderStatus(vi.item)

	diffStats := ""
	if vi.item.diffStats != "" {
		diffStats = " " + idleStyle.UnsetWidth().Render(vi.item.diffStats)
	}

	line := cursor + name + "  " + flagStr + status + diffStats
	if badge := sleepBadge(m.asleep[vi.item.repo.DirName]); badge != "" {
		line = cursor + name + "  " + badge + " " + flagStr + status + diffStats
	}
	// Show description as a second line for the selected item only.
	if vi.index == m.cursor && vi.item.repo.Description != "" {
		line += "\n    " + idleStyle.UnsetWidth().Render(vi.item.repo.Description)
	}
	return line
}

func (m model) renderStatusBar() string {
	var active, idle, remote, telegram int
	for _, idx := range m.displayOrder {
		item := m.items[idx]
		switch item.status {
		case statusClaude, statusShell:
			active++
		case statusRemote:
			remote++
		case statusTelegram:
			telegram++
		default:
			idle++
		}
	}

	left := claudeStyle.UnsetWidth().Render(fmt.Sprintf("%d active", active)) + "  " +
		idleStyle.UnsetWidth().Render(fmt.Sprintf("%d idle", idle))
	if remote > 0 {
		left += "  " + remoteStyle.Render(fmt.Sprintf("%d remote", remote))
	}
	if telegram > 0 {
		left += "  " + telegramStyle.UnsetWidth().Render(fmt.Sprintf("%d telegram", telegram))
	}

	right := ""
	if item := m.selectedItem(); item != nil {
		home, _ := os.UserHomeDir()
		path := item.repo.Path
		if home != "" {
			path = strings.Replace(path, home, "~", 1)
		}
		right = subtitleStyle.UnsetPadding().Render(path)
	}

	w := m.width
	if w < 40 {
		w = 40
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if gap < 2 {
		gap = 2
	}
	return " " + left + strings.Repeat(" ", gap) + right
}

var completedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Width(50)

func (m model) renderStatus(item repoItem) string {
	// Status badges render at their natural width. The styles carry a
	// Width(50) default for column alignment in wide terminals, but here
	// we unset it so the badge fits within narrow manager panes — the
	// trailing padding was pushing the colored text past the right edge.
	// Check for rich status from plugin
	if rs := item.richStatus; rs != nil {
		switch rs.Status {
		case "completed":
			label := "✔ done"
			if rs.ToolCount > 0 {
				label = fmt.Sprintf("✔ done (%d tools)", rs.ToolCount)
			}
			return completedStyle.UnsetWidth().Render(label)
		case "ended":
			return idleStyle.UnsetWidth().Render("○ ended")
		}
	}

	switch item.status {
	case statusClaude:
		title := item.title
		if title == "" {
			title = "claude"
		}
		// Append tool count from rich status if available
		if rs := item.richStatus; rs != nil && rs.ToolCount > 0 {
			title = fmt.Sprintf("%s [%d]", title, rs.ToolCount)
		}
		return claudeStyle.UnsetWidth().Render("● " + title)
	case statusShell:
		return shellStyle.UnsetWidth().Render("● shell")
	case statusRemote:
		return remoteStyle.Render("● remote")
	case statusDead:
		return deadStyle.Render("✖ dead")
	case statusWaiting:
		return waitStyle.Render("◌ waiting…")
	case statusNone:
		return "" // blank for idle — less noise
	case statusTelegram:
		label := "TG:"
		if item.bridgeEntry != nil && item.bridgeEntry.SessionID != "" {
			sid := item.bridgeEntry.SessionID
			if len(sid) > 8 {
				sid = sid[:8]
			}
			label = "TG: " + sid
		}
		return telegramStyle.UnsetWidth().Render(label)
	default:
		return ""
	}
}

type keyBarButton struct {
	xStart, xEnd int
	row          int
	action       string // key name to simulate
}

func (m model) renderKeyBarString() string {
	s, _ := m.renderKeyBar()
	return s
}

func (m model) renderKeyBar() (string, []keyBarButton) {
	var buttons []keyBarButton
	row1 := []struct{ key, val, action string }{
		{"enter", "open", "enter"}, {"⇧↵", "shell", "shift+enter"}, {"r", "remote", "r"},
		{"s", "scratch", "s"}, {"w", "worktree", "w"}, {"tab", "focus", "tab"}, {"/", "filter", "/"},
	}
	row2 := []struct{ key, val, action string }{
		{"x", "kill", "x"}, {"z", "sleep", "z"}, {"d", "detach", "d"}, {"E", "edit", "E"},
		{"F", "fav", "F"}, {"A", "archive", "A"}, {"?", "help", "?"}, {"q", "quit", "q"},
	}

	renderRow := func(pairs []struct{ key, val, action string }, rowIdx int) string {
		var parts []string
		x := 1 // account for left padding
		for _, p := range pairs {
			btn := barKeyStyle.Render(p.key) + " " + barValStyle.Render(p.val)
			btnWidth := lipgloss.Width(btn)
			buttons = append(buttons, keyBarButton{
				xStart: x, xEnd: x + btnWidth, row: rowIdx, action: p.action,
			})
			parts = append(parts, btn)
			x += btnWidth + 2 // 2 for gap between buttons
		}
		return strings.Join(parts, "  ")
	}

	line1 := renderRow(row1, 0)
	line2 := renderRow(row2, 1)

	return " " + line1 + "\n " + line2, buttons
}

var (
	busFromStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8c00")).Bold(true)
	busTimeStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("#555555"))
	busQuestionStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffff00"))
	busWaitingStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffaa00"))
	busDoneStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("#00ff88"))
	busIntentStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#00bbff"))
	busReplyStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Italic(true)
	busBodyStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("#bbbbbb"))
	busIDStyle           = lipgloss.NewStyle().Foreground(lipgloss.Color("#444444"))
	busTailStatusStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#00ff88")).Bold(true).Padding(0, 0, 0, 2)
	busFrozenStatusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffaa00")).Bold(true).Padding(0, 0, 0, 2)
)

// wordWrap breaks text into lines of at most `width` visible characters,
// splitting at word boundaries when possible. Returns a slice of lines.
// `prefix` is prepended to every line (and counted against the width).
func wordWrap(text, prefix string, width int) []string {
	usable := width - lipgloss.Width(prefix)
	if usable < 10 {
		usable = 10
	}

	var result []string
	for _, paragraph := range strings.Split(text, "\n") {
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			result = append(result, prefix)
			continue
		}
		line := words[0]
		for _, word := range words[1:] {
			if len(line)+1+len(word) > usable {
				result = append(result, prefix+line)
				line = word
			} else {
				line += " " + word
			}
		}
		result = append(result, prefix+line)
	}
	return result
}

// renderBusLines builds the full flat slice of display lines for every
// message on the bus. Each message contributes a header line (possibly
// wrapped) plus optional body/touches/reply-marker lines. Long headlines
// and bodies are word-wrapped to the terminal width.
func (m model) renderBusLines() []string {
	var lines []string
	msgs := m.bus.Tail(500)
	if len(msgs) == 0 {
		lines = append(lines, "  no messages yet — be the first")
		return lines
	}
	w := m.width
	if w < 40 {
		w = 40
	}

	for _, msg := range msgs {
		icon := msg.Icon()
		switch msg.KindOrDefault() {
		case bus.KindQuestion:
			icon = busQuestionStyle.Render(icon)
		case bus.KindWaiting:
			icon = busWaitingStyle.Render(icon)
		case bus.KindDone:
			icon = busDoneStyle.Render(icon)
		case bus.KindIntent:
			icon = busIntentStyle.Render(icon)
		}
		if msg.ReplyTo != "" {
			icon = busReplyStyle.Render("💬")
		}
		ts := busTimeStyle.Render(msg.At.Format("15:04"))
		from := busFromStyle.Render(msg.From + msg.AutoMarker())
		idShort := msg.ID
		if len(idShort) > 12 {
			idShort = idShort[:12]
		}
		id := busIDStyle.Render(idShort)

		// Header: time + icon + sender + headline + id
		// Wrap the headline if the full header exceeds terminal width.
		headerPrefix := fmt.Sprintf("  %s  %s  %s  ", ts, icon, from)
		headerSuffix := "  " + id
		headlineWidth := w - lipgloss.Width(headerPrefix) - lipgloss.Width(headerSuffix)
		if headlineWidth < 20 {
			headlineWidth = 20
		}

		headlineLines := wordWrap(msg.Headline, "", headlineWidth)
		for i, hl := range headlineLines {
			if i == 0 {
				lines = append(lines, headerPrefix+hl+headerSuffix)
			} else {
				// Continuation lines indented to align with the headline start
				indent := strings.Repeat(" ", lipgloss.Width(headerPrefix))
				lines = append(lines, indent+hl)
			}
		}

		if msg.ReplyTo != "" {
			lines = append(lines, busReplyStyle.Render("        ↳ re: "+msg.ReplyTo))
		}
		if msg.Body != "" {
			for _, wrapped := range wordWrap(msg.Body, "        ", w) {
				lines = append(lines, busBodyStyle.Render(wrapped))
			}
		}
		if len(msg.Touches) > 0 {
			for _, wrapped := range wordWrap("touches: "+strings.Join(msg.Touches, ", "), "        ", w) {
				lines = append(lines, busBodyStyle.Render(wrapped))
			}
		}
	}
	return lines
}

// busViewport computes the visible slice of bus lines based on the
// current scroll state (m.busViewTop) and available height.
func (m *model) busViewport(lines []string, height int) (visible []string, status string) {
	if height < 1 {
		height = 1
	}
	total := len(lines)

	// Remember the total so keyboard handlers can clamp correctly.
	m.busLineCount = total

	tail := m.busViewTop < 0 || m.busViewTop >= total-height

	var start int
	if tail {
		start = max(0, total-height)
		m.busViewTop = -1
	} else {
		start = m.busViewTop
		if start < 0 {
			start = 0
		}
		if start > total-height {
			start = max(0, total-height)
		}
	}
	end := start + height
	if end > total {
		end = total
	}
	visible = lines[start:end]

	if tail {
		status = busTailStatusStyle.Render("● LIVE (tail)")
	} else {
		hidden := total - end
		status = busFrozenStatusStyle.Render(fmt.Sprintf("⏸ scrolled · %d rows hidden below · end/G to resume", hidden))
	}
	return visible, status
}

func (m model) viewBus() string {
	if m.bus == nil {
		return "\n  bus unavailable (check ~/.config/hive/ is writable)"
	}

	composeHeight := 4 // status + divider + compose + hint
	viewHeight := m.height - 1 /*tab bar*/ - composeHeight
	if viewHeight < 1 {
		viewHeight = 1
	}

	lines := m.renderBusLines()
	mp := &m
	visible, status := mp.busViewport(lines, viewHeight)

	var b strings.Builder
	for _, line := range visible {
		b.WriteString(line)
		b.WriteString("\n")
	}
	// Pad if we have fewer visible lines than the viewport (short bus)
	for i := len(visible); i < viewHeight; i++ {
		b.WriteString("\n")
	}

	// Status line above the compose
	b.WriteString(status + "\n")
	b.WriteString(dividerStyle.Render(strings.Repeat("─", m.width)) + "\n")
	b.WriteString("  " + ui.CursorSentinel + m.busCompose.View() + "\n")
	b.WriteString(helpStyle.UnsetPadding().Render("  enter send · ↑↓ pgup/pgdn home/end scroll · esc back"))

	return b.String()
}

// splitHitTest returns the split index under the given mouse coordinates,
// or -1 if the coordinates are outside any split.
// dividerHitTest returns the index of the divider (between pane i and i+1) the
// pointer is over, with ±1 cell of forgiveness, or -1. Mirrors splitHitTest's
// coordinate model (vertical walks X from 0; horizontal walks Y from row 1).
func (m model) dividerHitTest(tab *ui.WorkspaceTab, mx, my int) int {
	sp := tab.SplitPane
	n := len(sp.Splits)
	if n < 2 {
		return -1
	}
	pos, cum := mx, 0
	if sp.Orientation == ui.SplitHorizontal {
		pos, cum = my, 1
	}
	best, bestDist := -1, 2
	for i := 0; i < n-1; i++ {
		t := sp.Splits[i].Terminal
		if sp.Orientation == ui.SplitHorizontal {
			cum += t.Height
		} else {
			cum += t.Width
		}
		if d := absInt(pos - cum); d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (m model) splitHitTest(tab *ui.WorkspaceTab, mx, my int) int {
	sp := tab.SplitPane
	if sp.Orientation == ui.SplitHorizontal {
		// Stacked top/bottom — walk Y axis (skip tab bar row)
		y := my - 1
		for i, split := range sp.Splits {
			if y < split.Terminal.Height {
				return i
			}
			y -= split.Terminal.Height
		}
	} else {
		// Side by side — walk X axis
		x := mx
		for i, split := range sp.Splits {
			if x < split.Terminal.Width {
				return i
			}
			x -= split.Terminal.Width
		}
	}
	return -1
}
