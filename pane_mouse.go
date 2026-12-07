package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/stevenlawton/hive/ui"
)

type paneMouseKind int

const (
	paneMousePress paneMouseKind = iota
	paneMouseDrag
	paneMouseRelease
)

type paneMouseMsg struct {
	kind   paneMouseKind
	button tea.MouseButton
	mod    tea.KeyMod
	x, y   int
	// originX/originY are the screen cell of the pane's content area; only
	// set on press, when the hit test knows which pane was clicked.
	originX, originY int
	session          string
	width, height    int
}

type paneCopiedMsg struct{ text string }

type paneMouseGrab struct {
	session          string
	originX, originY int
	width, height    int
	button           tea.MouseButton
	bufferBefore     string
}

func sgrMouseButton(b tea.MouseButton) (int, bool) {
	switch b {
	case tea.MouseLeft:
		return 0, true
	case tea.MouseMiddle:
		return 1, true
	case tea.MouseRight:
		return 2, true
	}
	return 0, false
}

func sgrMouseSeq(code, col, row int, release bool) string {
	final := byte('M')
	if release {
		final = 'm'
	}
	return fmt.Sprintf("\x1b[<%d;%d;%d%c", code, col, row, final)
}

func modCode(mod tea.KeyMod) int {
	code := 0
	if mod&tea.ModShift != 0 {
		code |= 4
	}
	if mod&tea.ModAlt != 0 {
		code |= 8
	}
	if mod&tea.ModCtrl != 0 {
		code |= 16
	}
	return code
}

func TmuxPaneWantsMouse(sessionName string) bool {
	out, err := tmuxOutput("display-message", "-p", "-t", tmuxPaneTarget(sessionName),
		"#{mouse_any_flag}#{mouse_sgr_flag}")
	return err == nil && strings.TrimSpace(out) == "11"
}

func TmuxSendMouse(sessionName, seq string) error {
	hexes := make([]string, 0, len(seq))
	for i := 0; i < len(seq); i++ {
		hexes = append(hexes, fmt.Sprintf("%02x", seq[i]))
	}
	return TmuxControlSend("send-keys -t " + tmuxPaneTarget(sessionName) + " -H " + strings.Join(hexes, " "))
}

func (m model) paneMouseTarget(mx, my int) (paneMouseMsg, bool) {
	tab := m.workspace.ActiveTab()
	if tab == nil {
		return paneMouseMsg{}, false
	}
	sp := tab.SplitPane
	idx := m.splitHitTest(tab, mx, my)
	if idx < 0 || idx != sp.FocusIdx {
		return paneMouseMsg{}, false
	}
	split := sp.Splits[idx]
	if split.SessionName == "" || m.isShellSession(split.SessionName) {
		return paneMouseMsg{}, false
	}
	ox, oy := 0, 1
	for i := 0; i < idx; i++ {
		if sp.Orientation == ui.SplitHorizontal {
			oy += sp.Splits[i].Terminal.Height
		} else {
			ox += sp.Splits[i].Terminal.Width
		}
	}
	t := split.Terminal
	return paneMouseMsg{
		originX: ox + 1, originY: oy + 1,
		width: t.InnerWidth(), height: t.InnerHeight(),
		session: split.SessionName,
	}, true
}

func (m model) handlePaneMouse(msg paneMouseMsg) (tea.Model, tea.Cmd) {
	switch msg.kind {
	case paneMousePress:
		if _, ok := sgrMouseButton(msg.button); !ok {
			return m, nil
		}
		col, row := msg.x-msg.originX, msg.y-msg.originY
		if col < 0 || row < 0 || col >= msg.width || row >= msg.height {
			return m, nil
		}
		if g := m.mouseGrab; g != nil {
			code, _ := sgrMouseButton(g.button)
			_ = TmuxSendMouse(g.session, sgrMouseSeq(code, 1, 1, true))
			m.mouseGrab = nil
		}
		if !TmuxPaneWantsMouse(msg.session) {
			return m, nil
		}
		_ = tmuxRun("set-option", "-s", "set-clipboard", "on")
		before, _ := tmuxOutput("show-buffer")
		code, _ := sgrMouseButton(msg.button)
		_ = TmuxSendMouse(msg.session, sgrMouseSeq(code|modCode(msg.mod), col+1, row+1, false))
		m.mouseGrab = &paneMouseGrab{
			session: msg.session, originX: msg.originX, originY: msg.originY,
			width: msg.width, height: msg.height, button: msg.button,
			bufferBefore: before,
		}
	case paneMouseDrag, paneMouseRelease:
		g := m.mouseGrab
		if g == nil {
			return m, nil
		}
		col := clampInt(msg.x-g.originX, 0, g.width-1)
		row := clampInt(msg.y-g.originY, 0, g.height-1)
		code, _ := sgrMouseButton(g.button)
		code |= modCode(msg.mod)
		if msg.kind == paneMouseDrag {
			_ = TmuxSendMouse(g.session, sgrMouseSeq(code|32, col+1, row+1, false))
			return m, nil
		}
		_ = TmuxSendMouse(g.session, sgrMouseSeq(code, col+1, row+1, true))
		before := g.bufferBefore
		m.mouseGrab = nil
		return m, tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
			after, err := tmuxOutput("show-buffer")
			if err != nil || after == "" || after == before {
				return nil
			}
			return paneCopiedMsg{text: after}
		})
	}
	return m, nil
}
