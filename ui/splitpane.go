package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Split represents one pane in a split layout.
type Split struct {
	Label       string
	SessionName string
	Terminal    *TerminalPane
	// Ratio is this pane's proportional share of the split axis. Ratios need
	// not sum to 1 — they are normalized on use. Zero means "uninitialized"
	// and is treated as equal.
	Ratio float64
	// Folded panes show as a labelled strip and take no share of Ratio.
	Folded bool
}

// Minimum pane sizes enforced when adjusting the divider (see design spec
// docs/superpowers/specs/2026-07-17-split-resize-design.md).
const (
	minSplitCols = 10 // vertical (side-by-side) splits
	minSplitRows = 3  // horizontal (stacked) splits
	foldCols     = 3
	foldRows     = 1
)

// Glyphs the two borders facing a hovered divider switch to, so the divider
// reads as a grab handle before the press.
const (
	heavyVertical   = "\u2503"
	heavyHorizontal = "\u2501"
)

// SplitOrientation controls the split layout direction.
type SplitOrientation int

const (
	SplitVertical   SplitOrientation = iota // side by side (ctrl+space v)
	SplitHorizontal                         // stacked top/bottom (ctrl+space h)
)

// SplitPane manages terminal splits in a given orientation.
type SplitPane struct {
	Splits      []Split
	FocusIdx    int
	Orientation SplitOrientation
	Width       int
	Height      int
	// HoverDivider is the divider (between pane i and i+1) the pointer is
	// over, or -1 when it is elsewhere. The two borders facing it are drawn
	// heavy and lit so it is visible that the divider can be dragged.
	HoverDivider int
	// dragBase holds the pane sizes at the start of a divider drag, so that
	// dragging back restores the panes the drag folded on the way out.
	dragBase []int
}

// NewSplitPane creates an empty split pane layout.
func NewSplitPane() *SplitPane {
	return &SplitPane{HoverDivider: -1}
}

// SetSize updates the total available area and recalculates split widths.
func (sp *SplitPane) SetSize(w, h int) {
	sp.Width = w
	sp.Height = h
	sp.recalcWidths()
}

// AddSplit adds a new split with a terminal pane.
func (sp *SplitPane) AddSplit(label, sessionName string) {
	term := NewTerminalPane(sessionName)
	term.HasBorder = true
	sp.Splits = append(sp.Splits, Split{
		Label:       label,
		SessionName: sessionName,
		Terminal:    term,
	})
	sp.equalizeRatios() // new split → reset to equal (predictable)
	sp.recalcWidths()
}

// IndexOfSession returns the index of the split showing sessionName, or -1
// when no split does.
func (sp *SplitPane) IndexOfSession(sessionName string) int {
	for i := range sp.Splits {
		if sp.Splits[i].SessionName == sessionName {
			return i
		}
	}
	return -1
}

// RemoveSplit removes a split by label and adjusts focus.
func (sp *SplitPane) RemoveSplit(label string) {
	for i, s := range sp.Splits {
		if s.Label == label {
			sp.Splits = append(sp.Splits[:i], sp.Splits[i+1:]...)
			if sp.FocusIdx >= len(sp.Splits) && len(sp.Splits) > 0 {
				sp.FocusIdx = len(sp.Splits) - 1
			}
			sp.equalizeRatios() // removed split → reset to equal
			sp.recalcWidths()
			return
		}
	}
}

// FocusedSplit returns the currently focused split, or nil.
func (sp *SplitPane) FocusedSplit() *Split {
	if len(sp.Splits) == 0 {
		return nil
	}
	return &sp.Splits[sp.FocusIdx]
}

// FocusRight moves focus to the right.
func (sp *SplitPane) FocusRight() {
	if sp.FocusIdx < len(sp.Splits)-1 {
		sp.SetFocus(sp.FocusIdx + 1)
	}
}

// FocusLeft moves focus to the left.
func (sp *SplitPane) FocusLeft() {
	if sp.FocusIdx > 0 {
		sp.SetFocus(sp.FocusIdx - 1)
	}
}

func (sp *SplitPane) recalcWidths() {
	n := len(sp.Splits)
	if n == 0 {
		return
	}
	sp.ensureRatios()
	available := sp.axisAvailable()
	if available < n {
		available = n
	}
	_, strip := sp.limits()

	lastOpen := -1
	for i := range sp.Splits {
		if sp.Splits[i].Folded {
			available -= strip
		} else {
			lastOpen = i
		}
	}
	total := sp.ratioSum()

	// Distribute proportionally; the last open pane takes the remainder so
	// the cells always sum exactly. Truncation (not rounding) reproduces the
	// original equal-division sizes for equal ratios.
	used := 0
	for i := range sp.Splits {
		size := strip
		switch {
		case sp.Splits[i].Folded:
		case i == lastOpen:
			size = available - used
		default:
			size = int(float64(available) * sp.Splits[i].Ratio / total)
			used += size
		}
		if sp.Orientation == SplitHorizontal {
			sp.Splits[i].Terminal.SetSize(sp.Width, size)
		} else {
			sp.Splits[i].Terminal.SetSize(size, sp.Height)
		}
		sp.Splits[i].Terminal.Focused = (i == sp.FocusIdx)
	}
}

// axisAvailable is the cell budget along the split axis (columns for vertical
// splits, minus inter-pane separators; rows for horizontal).
func (sp *SplitPane) axisAvailable() int {
	if sp.Orientation == SplitHorizontal {
		return sp.Height
	}
	return sp.Width - (len(sp.Splits) - 1)
}

func (sp *SplitPane) minCells() int {
	if sp.Orientation == SplitHorizontal {
		return minSplitRows
	}
	return minSplitCols
}

// limits is the smallest open pane size and the folded strip size, both
// shrunk when the window cannot hold every pane at the usual minimum.
func (sp *SplitPane) limits() (min, strip int) {
	min, strip = minSplitCols, foldCols
	if sp.Orientation == SplitHorizontal {
		min, strip = minSplitRows, foldRows
	}
	if n := len(sp.Splits); n > 0 {
		if share := sp.axisAvailable() / n; share < min {
			min = share
		}
	}
	if min < 1 {
		min = 1
	}
	if strip > min {
		strip = min
	}
	return min, strip
}

func (sp *SplitPane) ratioSum() float64 {
	total := 0.0
	open := 0
	for i := range sp.Splits {
		if !sp.Splits[i].Folded {
			total += sp.Splits[i].Ratio
			open++
		}
	}
	if total <= 0 {
		return float64(open)
	}
	return total
}

// ensureRatios initializes any zero/uninitialized ratios to an equal split.
func (sp *SplitPane) ensureRatios() {
	for i := range sp.Splits {
		if sp.Splits[i].Ratio <= 0 {
			sp.equalizeRatios()
			return
		}
	}
}

func (sp *SplitPane) equalizeRatios() {
	for i := range sp.Splits {
		sp.Splits[i].Ratio = 1
		sp.Splits[i].Folded = false
	}
}

// Equalize resets all panes to an equal share.
func (sp *SplitPane) Equalize() {
	sp.equalizeRatios()
	sp.recalcWidths()
}

// SetFocus focuses pane idx, reopening it if it is folded so that keys never
// go to a session that is off screen.
func (sp *SplitPane) SetFocus(idx int) {
	if idx < 0 || idx >= len(sp.Splits) {
		return
	}
	sp.FocusIdx = idx
	if sp.Splits[idx].Folded {
		sp.unfold(idx)
	}
}

// unfold reopens pane idx with half of the largest pane.
func (sp *SplitPane) unfold(idx int) {
	sizes := sp.sizes()
	big := 0
	for i := range sizes {
		if sizes[i] > sizes[big] {
			big = i
		}
	}
	pair := sizes[idx] + sizes[big]
	sizes[idx] = pair / 2
	sizes[big] = pair - pair/2
	sp.apply(sizes)
}

// AdjustRatio moves the divider between pane leftIdx and leftIdx+1 by
// deltaCells (positive grows the left/top pane). A pane already at minimum
// size folds on the next step, and a folded pane reopens at minimum size.
func (sp *SplitPane) AdjustRatio(leftIdx, deltaCells int) {
	if leftIdx < 0 || leftIdx >= len(sp.Splits)-1 || deltaCells == 0 {
		return
	}
	sp.ensureRatios()
	base := sp.sizes()
	min, strip := sp.limits()
	grow, order := dragSides(len(base), leftIdx, deltaCells > 0)
	cells := absCells(deltaCells)
	for _, j := range order {
		if base[j] > strip {
			if base[j] <= min && base[j]-strip > cells {
				cells = base[j] - strip
			}
			break
		}
	}
	if base[grow] < min && min-base[grow] > cells {
		cells = min - base[grow]
	}
	if deltaCells < 0 {
		cells = -cells
	}
	sp.apply(pushDivider(base, leftIdx, cells, min, strip))
}

// sizes is every pane's current size along the split axis.
func (sp *SplitPane) sizes() []int {
	sizes := make([]int, len(sp.Splits))
	for i := range sizes {
		sizes[i] = sp.axisCells(i)
	}
	return sizes
}

// apply makes sizes, which must sum to the current total, the layout.
func (sp *SplitPane) apply(sizes []int) {
	_, strip := sp.limits()
	for i := range sp.Splits {
		sp.Splits[i].Folded = sizes[i] <= strip
		sp.Splits[i].Ratio = float64(sizes[i])
	}
	sp.recalcWidths()
	if sp.FocusIdx < len(sp.Splits) && sp.Splits[sp.FocusIdx].Folded {
		sp.focusNearestOpen()
	}
}

func (sp *SplitPane) focusNearestOpen() {
	for d := 1; d < len(sp.Splits); d++ {
		for _, i := range []int{sp.FocusIdx - d, sp.FocusIdx + d} {
			if i >= 0 && i < len(sp.Splits) && !sp.Splits[i].Folded {
				sp.FocusIdx = i
				return
			}
		}
	}
}

// dragSides names the pane that grows when divider idx moves, and the panes
// that give up cells for it, nearest first.
func dragSides(n, idx int, forward bool) (grow int, order []int) {
	if forward {
		for j := idx + 1; j < n; j++ {
			order = append(order, j)
		}
		return idx, order
	}
	for j := idx; j >= 0; j-- {
		order = append(order, j)
	}
	return idx + 1, order
}

func absCells(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// pushDivider returns the pane sizes after divider idx moves by delta cells
// from base. Panes in the way shrink to min and then fold to strip, one after
// another. A size between strip and min snaps to whichever is nearer.
func pushDivider(base []int, idx, delta, min, strip int) []int {
	out := append([]int(nil), base...)
	if delta == 0 {
		return out
	}
	grow, order := dragSides(len(base), idx, delta > 0)
	take := absCells(delta)
	if out[grow] < min && out[grow]+take < min {
		if (out[grow]+take)*2 < min+strip {
			return out
		}
		take = min - out[grow]
	}

	for _, j := range order {
		spare := out[j] - strip
		if spare <= 0 {
			continue
		}
		if take >= spare {
			out[j] = strip
			out[grow] += spare
			take -= spare
			continue
		}
		size := out[j] - take
		if size < min {
			if size*2 < min+strip {
				size = strip
			} else {
				size = min
				if out[j] < min {
					size = out[j]
				}
			}
		}
		out[grow] += out[j] - size
		out[j] = size
		break
	}

	// Snapping can leave a reopening pane short of min.
	for _, j := range order {
		if give := min - out[grow]; give > 0 && out[j] > min {
			if give > out[j]-min {
				give = out[j] - min
			}
			out[j] -= give
			out[grow] += give
		}
	}
	for _, j := range order {
		if out[grow] < min && out[j] > strip {
			out[grow] += out[j] - strip
			out[j] = strip
		}
	}
	if out[grow] < min {
		return append([]int(nil), base...)
	}
	return out
}

// axisCells is pane i's current size along the split axis.
func (sp *SplitPane) axisCells(i int) int {
	if sp.Orientation == SplitHorizontal {
		return sp.Splits[i].Terminal.Height
	}
	return sp.Splits[i].Terminal.Width
}

// BeginDrag records the layout that later SetDividerAt calls are measured from.
func (sp *SplitPane) BeginDrag() {
	sp.ensureRatios()
	sp.dragBase = sp.sizes()
}

// EndDrag forgets the layout recorded by BeginDrag.
func (sp *SplitPane) EndDrag() {
	sp.dragBase = nil
}

// SetDividerAt positions divider idx (between pane idx and idx+1) so the
// panes before it span axisPos cells from the start of the axis. Panes in the
// way are squeezed and then folded, as in pushDivider.
func (sp *SplitPane) SetDividerAt(idx, axisPos int) {
	if idx < 0 || idx >= len(sp.Splits)-1 {
		return
	}
	sp.ensureRatios()
	base := sp.sizes()
	if len(sp.dragBase) == len(base) && sumCells(sp.dragBase) == sumCells(base) {
		base = sp.dragBase
	}
	min, strip := sp.limits()
	sp.apply(pushDivider(base, idx, axisPos-sumCells(base[:idx+1]), min, strip))
}

func sumCells(sizes []int) int {
	total := 0
	for _, s := range sizes {
		total += s
	}
	return total
}

// View renders splits with borders in the configured orientation.
func (sp *SplitPane) View() string {
	if len(sp.Splits) == 0 {
		return ""
	}

	for i := range sp.Splits {
		sp.Splits[i].Terminal.Focused = (i == sp.FocusIdx)
	}

	var panes []string
	for i, split := range sp.Splits {
		if split.Folded && sp.Orientation == SplitHorizontal {
			panes = append(panes, sp.foldedRow(i))
			continue
		}
		borderStyle := BorderStyle
		if i == sp.FocusIdx {
			borderStyle = FocusedBorderStyle
		}
		borderStyle = sp.hoverEdge(borderStyle, i)

		var content string
		if split.Folded {
			content = verticalLabel(split.Label, split.Terminal.InnerHeight())
		} else {
			content = split.Terminal.View()
		}

		rendered := borderStyle.
			Width(split.Terminal.Width).
			Height(split.Terminal.Height).
			Render(content)

		panes = append(panes, rendered)
	}

	if sp.Orientation == SplitHorizontal {
		return lipgloss.JoinVertical(lipgloss.Left, panes...)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, panes...)
}

// foldedRow is a folded pane in a stacked layout: its label on a single rule.
func (sp *SplitPane) foldedRow(i int) string {
	fill, colour := "\u2500", ColorGray
	if i == sp.HoverDivider || i == sp.HoverDivider+1 {
		fill, colour = heavyHorizontal, ColorBlue
	}
	line := fill + fill + " " + sp.Splits[i].Label + " "
	if pad := sp.Width - lipgloss.Width(line); pad > 0 {
		line += strings.Repeat(fill, pad)
	}
	return lipgloss.NewStyle().Foreground(colour).Render(ansi.Truncate(line, sp.Width, ""))
}

// verticalLabel writes label downwards, one single-width rune per row.
func verticalLabel(label string, rows int) string {
	var lines []string
	for _, r := range label {
		if len(lines) == rows {
			break
		}
		if lipgloss.Width(string(r)) == 1 {
			lines = append(lines, string(r))
		}
	}
	return strings.Join(lines, "\n")
}

// hoverEdge highlights the one border of pane i that faces the hovered
// divider, leaving the pane's other three edges alone.
func (sp *SplitPane) hoverEdge(style lipgloss.Style, i int) lipgloss.Style {
	d := sp.HoverDivider
	if d < 0 || d >= len(sp.Splits)-1 {
		return style
	}
	border := style.GetBorderStyle()
	if sp.Orientation == SplitHorizontal {
		switch i {
		case d:
			border.Bottom = heavyHorizontal
			return style.Border(border).BorderBottomForeground(ColorBlue)
		case d + 1:
			border.Top = heavyHorizontal
			return style.Border(border).BorderTopForeground(ColorBlue)
		}
		return style
	}
	switch i {
	case d:
		border.Right = heavyVertical
		return style.Border(border).BorderRightForeground(ColorBlue)
	case d + 1:
		border.Left = heavyVertical
		return style.Border(border).BorderLeftForeground(ColorBlue)
	}
	return style
}

// SessionNames returns all session names in the split pane.
func (sp *SplitPane) SessionNames() []string {
	names := make([]string, len(sp.Splits))
	for i, s := range sp.Splits {
		names[i] = s.SessionName
	}
	return names
}
