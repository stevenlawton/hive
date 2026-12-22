package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stevenlawton/hive/ui"
)

func newHoverTestModel(t *testing.T) (*model, *ui.WorkspaceTab) {
	t.Helper()
	m := &model{mode: viewWorkspace, width: 80, height: 24, draggingDivider: -1}
	m.workspace = ui.NewWorkspaceView()
	m.workspace.SetSize(80, 24)
	m.workspace.OpenTab("repo", "repo", "ses-a", "a")
	tab := m.workspace.ActiveTab()
	if tab == nil {
		t.Fatal("expected an active tab")
	}
	tab.SplitPane.AddSplit("b", "ses-b")
	return m, tab
}

func TestDividerHoverMsgTracksAndClears(t *testing.T) {
	m, tab := newHoverTestModel(t)

	if _, _ = m.Update(dividerHoverMsg{index: 0}); tab.SplitPane.HoverDivider != 0 {
		t.Fatalf("got %d, want 0", tab.SplitPane.HoverDivider)
	}
	if _, _ = m.Update(dividerHoverMsg{index: -1}); tab.SplitPane.HoverDivider != -1 {
		t.Errorf("got %d, want -1 once the pointer leaves the divider", tab.SplitPane.HoverDivider)
	}
}

// A press keeps the divider lit for the whole drag: motion is consumed by the
// drag, so nothing else would set it.
func TestDividerPressLightsTheDivider(t *testing.T) {
	m, tab := newHoverTestModel(t)

	if _, _ = m.Update(dividerPressMsg{index: 0}); tab.SplitPane.HoverDivider != 0 {
		t.Errorf("got %d, want 0", tab.SplitPane.HoverDivider)
	}
}

func TestDividerHoverClearsOnTabSwitch(t *testing.T) {
	m, tab := newHoverTestModel(t)
	m.Update(dividerHoverMsg{index: 0})

	m.syncModeFromActiveTab()

	if tab.SplitPane.HoverDivider != -1 {
		t.Errorf("got %d, want -1: hover state should not survive a tab switch", tab.SplitPane.HoverDivider)
	}
}

func TestDividerDragFoldsAndDragsBack(t *testing.T) {
	initial, tab := newHoverTestModel(t)
	var m tea.Model = *initial
	sp := tab.SplitPane
	start := sp.Splits[0].Terminal.Width

	m, _ = m.Update(dividerPressMsg{index: 0})
	m, _ = m.Update(dividerDragMsg{pos: 79})
	if !sp.Splits[1].Folded {
		t.Fatal("dragging to the edge should fold the right pane")
	}
	m, _ = m.Update(dividerDragMsg{pos: start})
	m, _ = m.Update(dividerReleaseMsg{})

	if sp.Splits[1].Folded || sp.Splits[0].Terminal.Width != start {
		t.Errorf("got left %d folded %v, want %d open", sp.Splits[0].Terminal.Width, sp.Splits[1].Folded, start)
	}
}

func TestClickOnFoldedStripReopensIt(t *testing.T) {
	initial, tab := newHoverTestModel(t)
	var m tea.Model = *initial
	sp := tab.SplitPane
	sp.SetDividerAt(0, 79)

	m, _ = m.Update(dividerPressMsg{index: 0, strip: 1, onStrip: true})
	m, _ = m.Update(dividerReleaseMsg{})

	if sp.Splits[1].Folded || sp.FocusIdx != 1 {
		t.Errorf("folded %v focus %d, want pane 1 open and focused", sp.Splits[1].Folded, sp.FocusIdx)
	}
}

func TestPaneButtonMsgCollapsesAndExpands(t *testing.T) {
	initial, tab := newHoverTestModel(t)
	var m tea.Model = *initial
	sp := tab.SplitPane

	m, _ = m.Update(paneButtonMsg{index: 1, button: ui.CollapseButton})
	if !sp.Splits[1].Folded {
		t.Fatal("collapse should fold the pane")
	}
	m.Update(paneButtonMsg{index: 1, button: ui.ExpandButton})
	if sp.Splits[1].Folded || !sp.Splits[0].Folded || sp.FocusIdx != 1 {
		t.Errorf("expand should give pane 1 the area: %+v focus %d", sp.Splits, sp.FocusIdx)
	}
}
