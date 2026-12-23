package ui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestSplitPaneAddRemove(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(80, 24)

	sp.AddSplit("main", "hive-workspace")
	if len(sp.Splits) != 1 {
		t.Fatalf("expected 1 split, got %d", len(sp.Splits))
	}
	// Full width for single split (lipgloss Width = total including border)
	if sp.Splits[0].Terminal.Width != 80 {
		t.Errorf("single split should use full width, got %d", sp.Splits[0].Terminal.Width)
	}

	sp.AddSplit("wt:auth", "hive-workspace-wt-auth")
	if len(sp.Splits) != 2 {
		t.Fatalf("expected 2 splits, got %d", len(sp.Splits))
	}
	// 80 - 1 separator = 79, 79/2 = 39
	if sp.Splits[0].Terminal.Width != 39 {
		t.Errorf("expected 39 width for 2-split, got %d", sp.Splits[0].Terminal.Width)
	}

	sp.RemoveSplit("main")
	if len(sp.Splits) != 1 {
		t.Fatalf("expected 1 split after remove, got %d", len(sp.Splits))
	}
}

func TestSplitPaneFocusNavigation(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(120, 24)
	sp.AddSplit("a", "ses-a")
	sp.AddSplit("b", "ses-b")
	sp.AddSplit("c", "ses-c")

	if sp.FocusIdx != 0 {
		t.Errorf("expected focus 0, got %d", sp.FocusIdx)
	}

	sp.FocusRight()
	if sp.FocusIdx != 1 {
		t.Errorf("expected focus 1, got %d", sp.FocusIdx)
	}

	sp.FocusRight()
	sp.FocusRight() // should clamp
	if sp.FocusIdx != 2 {
		t.Errorf("expected focus 2 (clamped), got %d", sp.FocusIdx)
	}

	sp.FocusLeft()
	if sp.FocusIdx != 1 {
		t.Errorf("expected focus 1, got %d", sp.FocusIdx)
	}
}

func TestSplitPaneFocusedSplit(t *testing.T) {
	sp := NewSplitPane()
	if sp.FocusedSplit() != nil {
		t.Error("expected nil for empty split pane")
	}

	sp.SetSize(80, 24)
	sp.AddSplit("main", "ses-main")
	split := sp.FocusedSplit()
	if split == nil || split.Label != "main" {
		t.Errorf("expected focused split 'main', got %+v", split)
	}
}

func TestSplitPaneProportional(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(80, 24) // vertical, 2 panes → available 79
	sp.AddSplit("a", "sa")
	sp.AddSplit("b", "sb")
	// 2:1 → a=52 (int(79*2/3)), b=remainder 27
	sp.Splits[0].Ratio = 2
	sp.Splits[1].Ratio = 1
	sp.recalcWidths()
	if sp.Splits[0].Terminal.Width != 52 || sp.Splits[1].Terminal.Width != 27 {
		t.Errorf("2:1 vertical: got %d/%d, want 52/27", sp.Splits[0].Terminal.Width, sp.Splits[1].Terminal.Width)
	}
	if sp.Splits[0].Terminal.Width+sp.Splits[1].Terminal.Width != 79 {
		t.Errorf("widths must sum to available 79")
	}
}

func TestSplitPaneProportionalHorizontal(t *testing.T) {
	sp := NewSplitPane()
	sp.Orientation = SplitHorizontal
	sp.SetSize(80, 30) // horizontal, available 30 rows
	sp.AddSplit("a", "sa")
	sp.AddSplit("b", "sb")
	sp.Splits[0].Ratio = 2
	sp.Splits[1].Ratio = 1
	sp.recalcWidths()
	if sp.Splits[0].Terminal.Height != 20 || sp.Splits[1].Terminal.Height != 10 {
		t.Errorf("2:1 horizontal: got %d/%d, want 20/10", sp.Splits[0].Terminal.Height, sp.Splits[1].Terminal.Height)
	}
}

func TestSplitPaneAdjustClamp(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(80, 24)
	sp.AddSplit("a", "sa")
	sp.AddSplit("b", "sb")
	// Try to shove the divider far past pane b's minimum (10 cols).
	for i := 0; i < 50; i++ {
		sp.AdjustRatio(0, 2)
	}
	if w := sp.Splits[1].Terminal.Width; w != foldCols || !sp.Splits[1].Folded {
		t.Errorf("pane b should have folded: got %d cols", w)
	}
	if sp.Splits[0].Terminal.Width+sp.Splits[1].Terminal.Width != 79 {
		t.Errorf("widths must still sum to 79")
	}
}

func TestSplitPaneEqualizeAndReset(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(80, 24)
	sp.AddSplit("a", "sa")
	sp.AddSplit("b", "sb")
	sp.AdjustRatio(0, 6) // unbalance
	sp.Equalize()
	if sp.Splits[0].Terminal.Width != 39 {
		t.Errorf("Equalize should restore 39, got %d", sp.Splits[0].Terminal.Width)
	}
	// Adding a split also resets ratios to equal.
	sp.AdjustRatio(0, 6)
	sp.AddSplit("c", "sc")
	// 3 panes, available 78 → 26 each (last remainder)
	if sp.Splits[0].Terminal.Width != 26 {
		t.Errorf("AddSplit should reset to equal (26), got %d", sp.Splits[0].Terminal.Width)
	}
}

func TestSplitPaneSetDividerAt(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(80, 24) // vertical, available 79
	sp.AddSplit("a", "sa")
	sp.AddSplit("b", "sb")

	sp.SetDividerAt(0, 30) // left pane spans to column 30
	if sp.Splits[0].Terminal.Width != 30 {
		t.Errorf("SetDividerAt(0,30): left=%d want 30", sp.Splits[0].Terminal.Width)
	}
	if sp.Splits[0].Terminal.Width+sp.Splits[1].Terminal.Width != 79 {
		t.Errorf("widths must sum to 79")
	}

	sp.SetDividerAt(0, 2)
	if w := sp.Splits[0].Terminal.Width; w != foldCols {
		t.Errorf("left pane should fold: %d", w)
	}

	// A third pane's size is unaffected when dragging the first divider.
	sp.Equalize()
	sp.AddSplit("c", "sc") // 3 panes, equal
	c0 := sp.Splits[2].Terminal.Width
	sp.SetDividerAt(0, 20) // move divider between a and b only
	if sp.Splits[2].Terminal.Width != c0 {
		t.Errorf("third pane changed on unrelated divider drag: %d != %d", sp.Splits[2].Terminal.Width, c0)
	}
}

func TestSplitPaneSessionNames(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(120, 24)
	sp.AddSplit("a", "ses-a")
	sp.AddSplit("b", "ses-b")

	names := sp.SessionNames()
	if len(names) != 2 || names[0] != "ses-a" || names[1] != "ses-b" {
		t.Errorf("unexpected session names: %v", names)
	}
}

func TestSplitPaneHoverDividerDefaultsToNone(t *testing.T) {
	if sp := NewSplitPane(); sp.HoverDivider != -1 {
		t.Errorf("got %d, want -1", sp.HoverDivider)
	}
}

func TestSplitPaneHoverDividerHighlightsBothFacingEdges(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(40, 10)
	sp.AddSplit("a", "ses-a")
	sp.AddSplit("b", "ses-b")

	if strings.Contains(sp.View(), heavyVertical) {
		t.Fatal("nothing hovered: no border should be heavy")
	}

	sp.HoverDivider = 0
	view := ansi.Strip(sp.View())
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, heavyVertical+heavyVertical) {
			return
		}
	}
	t.Errorf("hovered divider should draw both facing borders heavy:\n%s", view)
}

func TestSplitPaneHoverDividerHighlightsHorizontalSplit(t *testing.T) {
	sp := NewSplitPane()
	sp.Orientation = SplitHorizontal
	sp.SetSize(40, 16)
	sp.AddSplit("a", "ses-a")
	sp.AddSplit("b", "ses-b")

	if strings.Contains(sp.View(), heavyHorizontal) {
		t.Fatal("nothing hovered: no border should be heavy")
	}

	sp.HoverDivider = 0
	heavyRows := 0
	for _, line := range strings.Split(ansi.Strip(sp.View()), "\n") {
		if strings.Contains(line, heavyHorizontal) {
			heavyRows++
		}
	}
	if heavyRows != 2 {
		t.Errorf("got %d heavy rows, want 2 (the two facing borders)", heavyRows)
	}
}

func TestSplitPaneHoverDividerOutOfRangeIsIgnored(t *testing.T) {
	sp := NewSplitPane()
	sp.SetSize(40, 10)
	sp.AddSplit("a", "ses-a")
	sp.AddSplit("b", "ses-b")

	sp.HoverDivider = 7
	if strings.Contains(sp.View(), heavyVertical) {
		t.Error("out-of-range hover index should highlight nothing")
	}
}

func foldTestPane(o SplitOrientation, w, h, n int) *SplitPane {
	sp := NewSplitPane()
	sp.Orientation = o
	sp.SetSize(w, h)
	for _, name := range []string{"main", "wt:auth", "wt:docs"}[:n] {
		sp.AddSplit(name, "ses-"+name)
	}
	return sp
}

func assertSizes(t *testing.T, sp *SplitPane, want ...int) {
	t.Helper()
	if got := sp.sizes(); !slices.Equal(got, want) {
		t.Errorf("sizes = %v, want %v", got, want)
	}
}

func TestSplitPaneDragFoldsOneAfterAnother(t *testing.T) {
	sp := foldTestPane(SplitVertical, 92, 24, 3)
	sp.BeginDrag()
	sp.SetDividerAt(0, 50)
	assertSizes(t, sp, 50, 10, 30)
	sp.SetDividerAt(0, 67)
	assertSizes(t, sp, 67, 3, 20)
	sp.SetDividerAt(0, 90)
	assertSizes(t, sp, 84, 3, 3)
	sp.SetDividerAt(0, 30)
	assertSizes(t, sp, 30, 30, 30)
}

func TestSplitPaneDragFoldsLeftwards(t *testing.T) {
	sp := foldTestPane(SplitVertical, 92, 24, 3)
	sp.SetDividerAt(1, 0)
	assertSizes(t, sp, 3, 3, 84)
}

func TestSplitPaneDragReopensFoldedPane(t *testing.T) {
	sp := foldTestPane(SplitVertical, 81, 24, 2)
	sp.SetDividerAt(0, 80)
	assertSizes(t, sp, 77, 3)

	sp.SetDividerAt(0, 75)
	assertSizes(t, sp, 77, 3)

	sp.SetDividerAt(0, 72)
	assertSizes(t, sp, 70, 10)
	if sp.Splits[1].Folded {
		t.Error("pane should be open again")
	}
}

func TestSplitPaneKeysFoldAndReopen(t *testing.T) {
	sp := foldTestPane(SplitVertical, 41, 24, 2)
	for range 5 {
		sp.AdjustRatio(0, 2)
	}
	assertSizes(t, sp, 30, 10)
	sp.AdjustRatio(0, 2)
	assertSizes(t, sp, 37, 3)
	sp.AdjustRatio(0, -2)
	assertSizes(t, sp, 30, 10)
}

func TestSplitPaneFocusedPaneNeverFolded(t *testing.T) {
	sp := foldTestPane(SplitVertical, 81, 24, 2)
	sp.SetFocus(1)
	sp.SetDividerAt(0, 80)
	if sp.FocusIdx != 0 {
		t.Fatalf("focus should leave the folded pane, got %d", sp.FocusIdx)
	}
	sp.FocusRight()
	if sp.FocusIdx != 1 || sp.Splits[1].Folded {
		t.Errorf("focusing a folded pane should reopen it: focus %d folded %v", sp.FocusIdx, sp.Splits[1].Folded)
	}
	assertSizes(t, sp, 40, 40)
}

func TestSplitPaneFoldSurvivesWindowResize(t *testing.T) {
	sp := foldTestPane(SplitVertical, 81, 24, 2)
	sp.SetDividerAt(0, 80)
	sp.SetSize(161, 24)
	assertSizes(t, sp, 157, 3)
	sp.Equalize()
	assertSizes(t, sp, 80, 80)
}

func TestSplitPaneFoldStacked(t *testing.T) {
	sp := foldTestPane(SplitHorizontal, 40, 30, 3)
	sp.SetDividerAt(0, 30)
	assertSizes(t, sp, 28, 1, 1)
	view := ansi.Strip(sp.View())
	for _, label := range []string{"wt:auth", "wt:docs"} {
		if !strings.Contains(view, label) {
			t.Errorf("folded pane %q should show its label:\n%s", label, view)
		}
	}
	if got := len(strings.Split(view, "\n")); got != 30 {
		t.Errorf("view is %d rows, want 30", got)
	}
}

func TestSplitPaneFoldedStripView(t *testing.T) {
	sp := foldTestPane(SplitVertical, 50, 12, 3)
	sp.SetDividerAt(0, 48)
	view := ansi.Strip(sp.View())
	t.Log("\n" + view)
	if got := len(strings.Split(view, "\n")); got != 12 {
		t.Errorf("view is %d rows, want 12", got)
	}
}

func TestSplitPaneFoldTinyWindow(t *testing.T) {
	sp := foldTestPane(SplitVertical, 14, 4, 3)
	for _, pos := range []int{0, 14, 5} {
		sp.SetDividerAt(0, pos)
		total := 0
		for _, s := range sp.sizes() {
			if s < 1 {
				t.Errorf("pos %d: empty pane in %v", pos, sp.sizes())
			}
			total += s
		}
		if total != 12 {
			t.Errorf("pos %d: %v does not sum to 12", pos, sp.sizes())
		}
	}
}

func TestPushDividerKeepsTotalAndDirection(t *testing.T) {
	const min, strip = 10, 3
	bases := [][]int{{30, 30, 30}, {84, 3, 3}, {3, 3, 84}, {3, 14, 20}, {10, 10, 10}, {40, 6, 40}, {3, 40}}
	for _, base := range bases {
		for idx := 0; idx < len(base)-1; idx++ {
			for delta := -100; delta <= 100; delta++ {
				got := pushDivider(base, idx, delta, min, strip)
				moved := sumCells(got[:idx+1]) - sumCells(base[:idx+1])
				if sumCells(got) != sumCells(base) || moved*delta < 0 {
					t.Fatalf("pushDivider(%v, %d, %d) = %v", base, idx, delta, got)
				}
				for _, size := range got {
					if size < strip {
						t.Fatalf("pushDivider(%v, %d, %d) = %v: below strip", base, idx, delta, got)
					}
				}
			}
		}
	}
}

func TestSplitPaneFoldedRowIsNotLitWhenIdle(t *testing.T) {
	sp := foldTestPane(SplitHorizontal, 40, 30, 2)
	sp.SetDividerAt(0, 0)
	if strings.Contains(sp.View(), heavyHorizontal) {
		t.Errorf("nothing hovered:\n%s", ansi.Strip(sp.View()))
	}
}

func TestSplitPaneTitlesEveryOpenPane(t *testing.T) {
	for _, o := range []SplitOrientation{SplitVertical, SplitHorizontal} {
		sp := foldTestPane(o, 60, 14, 2)
		plain := sp.View()
		view := ansi.Strip(plain)
		t.Log("\n" + view)
		for _, title := range []string{"─ main ─", "─ wt:auth ─"} {
			if !strings.Contains(view, title) {
				t.Errorf("orientation %d: missing title %q", o, title)
			}
		}
		for _, line := range strings.Split(view, "\n") {
			if got := lipgloss.Width(line); got > 60 {
				t.Errorf("orientation %d: line is %d wide", o, got)
			}
		}
	}
}

func TestSplitPaneTitleTruncatesInNarrowPane(t *testing.T) {
	sp := foldTestPane(SplitVertical, 23, 6, 2)
	top, _, _ := strings.Cut(ansi.Strip(sp.View()), "\n")
	if !strings.Contains(top, "wt:a\u2026") || lipgloss.Width(top) != 22 {
		t.Errorf("top border = %q", top)
	}
}

func TestSplitPaneButtonsAreWhereTheyAreDrawn(t *testing.T) {
	for _, o := range []SplitOrientation{SplitVertical, SplitHorizontal} {
		sp := foldTestPane(o, 62, 18, 3)
		if o == SplitHorizontal {
			sp.Collapse(2)
		}
		view := ansi.Strip(sp.View())
		t.Log("\n" + view)
		found := 0
		for y, line := range strings.Split(view, "\n") {
			x := 0
			for _, r := range line {
				want := NoButton
				switch string(r) {
				case collapseGlyph:
					want = CollapseButton
				case expandGlyph:
					want = ExpandButton
				}
				if want != NoButton {
					found++
					if _, got := sp.ButtonAt(x, y); got != want {
						t.Errorf("orientation %d: %q at %d,%d hit %v", o, r, x, y, got)
					}
				}
				x++
			}
		}
		if wantFound := 6 - int(o); found != wantFound {
			t.Errorf("orientation %d: drew %d buttons, want %d", o, found, wantFound)
		}
	}
}

func TestSplitPaneCollapseAndExpand(t *testing.T) {
	sp := foldTestPane(SplitVertical, 92, 24, 3) // 30/30/30
	sp.Collapse(0)
	assertSizes(t, sp, 3, 57, 30)
	if sp.FocusIdx != 1 {
		t.Errorf("focus should leave the collapsed pane, got %d", sp.FocusIdx)
	}
	sp.Expand(2)
	assertSizes(t, sp, 3, 3, 84)
	if sp.FocusIdx != 2 {
		t.Errorf("expanded pane should be focused, got %d", sp.FocusIdx)
	}
	sp.Expand(2)
	assertSizes(t, sp, 30, 30, 30)
}

func TestSplitPaneLastOpenPaneStaysOpen(t *testing.T) {
	sp := foldTestPane(SplitVertical, 81, 24, 2)
	sp.Collapse(1)
	sp.Collapse(0)
	assertSizes(t, sp, 77, 3)
}

func TestSplitPaneHeaderShowsSessionTitle(t *testing.T) {
	for _, o := range []SplitOrientation{SplitVertical, SplitHorizontal} {
		sp := foldTestPane(o, 80, 14, 2)
		sp.Splits[0].Title = "Fix login"
		view := ansi.Strip(sp.View())
		if !strings.Contains(view, "─ main · Fix login ─") || !strings.Contains(view, "─ wt:auth ─") {
			t.Errorf("orientation %d:\n%s", o, view)
		}

		sp.Splits[1].Title = strings.Repeat("long title ", 20)
		if o == SplitHorizontal {
			sp.Collapse(1)
		}
		for _, line := range strings.Split(ansi.Strip(sp.View()), "\n") {
			if got := lipgloss.Width(line); got > 80 {
				t.Errorf("orientation %d: line is %d wide", o, got)
			}
		}
		if o == SplitHorizontal && !strings.Contains(ansi.Strip(sp.View()), "wt:auth · long") {
			t.Errorf("folded row lacks title:\n%s", ansi.Strip(sp.View()))
		}
	}
}
