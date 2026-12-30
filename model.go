package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/stevenlawton/hive/bus"
	"github.com/stevenlawton/hive/ui"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
)

// visibleCursorStyle switches a textinput to a real hardware cursor. The bubbles
// v2 default is an in-text "virtual" reverse-video block that the framework
// renders instead of the terminal's own cursor — but hive returns plain
// tea.NewView frames (View.Cursor == nil), which makes the renderer HIDE the
// hardware cursor, and the virtual block reads as "no cursor at all" here.
// Disabling the virtual cursor lets textinput.Cursor() report a real cursor,
// which View() then positions via the sentinel (see resolveFrameCursor). The
// orange accent + blink make it obvious where the user is typing.
func visibleCursorStyle(ti *textinput.Model) {
	ti.SetVirtualCursor(false)
	s := ti.Styles()
	s.Cursor.Color = lipgloss.Color("#ff8c00")
	s.Cursor.Blink = true
	ti.SetStyles(s)
}

type viewMode int

const (
	viewManager   viewMode = iota // main list + preview pane
	viewWorkspace                 // tabbed workspace with splits
	viewAttach                    // full-screen PTY attach
	viewHelp
	viewPromote
	viewEdit
	viewConfirm
	viewWorktree
	viewBus
)

type sessionStatus int

const (
	statusNone sessionStatus = iota
	statusClaude
	statusShell
	statusRemote
	statusDead
	statusWaiting
	statusTelegram // driven by Telegram bot
)

type repoItem struct {
	repo        Repo
	status      sessionStatus
	tmuxSes     string         // tmux session name if active
	title       string         // claude session title if available
	richStatus  *SessionStatus // from plugin status file (nil if no status file)
	bridgeEntry *BridgeEntry   // from bridge-sessions.json (nil if not bridged)
	diffStats   string         // "+42/-13" or ""
	attention   AttentionState // notification escalation tracking

	// isTGSession marks a synthetic row that represents a TG-driven claude
	// session in the bridge registry, decoupled from the repo's interactive
	// tmux session. The same repo can appear twice in m.items: once as the
	// regular repo row, once as a TG session row. Synthetic rows are rebuilt
	// from the bridge registry on every health tick.
	isTGSession bool
	// bridgeKey is the bridge-registry key for a synthetic TG row. May
	// differ from repo.DirName when the repo is a collection child (DirName
	// "manuscripts/manuscript") and the bot wrote a bare key ("manuscript").
	// The driver flip-back on pickup must use this key, not repo.DirName.
	bridgeKey      string
	isExtraSession bool
}

type model struct {
	cfg          *Config
	cfgPath      string
	items        []repoItem
	cursor       int
	mode         viewMode
	filter       textinput.Model
	filtering    bool
	filtered     []int          // indices into items that match filter
	displayOrder []int          // indices into items, ordered: active > favourites > rest
	itemSection  map[int]string // item index → section name ("active", "favourites", "repos", "archived")
	promote      textinput.Model
	keys         keyMap
	width        int
	height       int
	err          error
	alerts       map[string]string
	flashing     bool

	showArchived bool // toggle to show/hide archived repos

	resizeMode      bool // split-divider resize mode (ctrl+space s), workspace only
	draggingDivider int  // index of divider being mouse-dragged; -1 when inactive
	clickedStrip    *int
	mouseGrab       *paneMouseGrab

	// Todo drawer state (bottom panel over the manager list or the active tab)
	drawerOpen     bool
	drawerRepo     string // repo path whose list is loaded
	drawerRepoName string // display name for the drawer title
	drawerClaim    string // this worktree's claim identity (branch)
	drawerTodos    []Todo
	drawerCursor   int
	drawerInput    textinput.Model
	drawerInputOn  bool   // text input active (add or edit)
	drawerEditID   string // id being edited; meaningful only when drawerAdding is false
	drawerAdding   bool   // input is an add rather than an edit

	// New UI components
	manager   *ui.ManagerView
	workspace *ui.WorkspaceView
	chord     *ChordHandler

	// Worktree prompt state
	wtFields      []textinput.Model // 0=branch, 1=prompt
	wtYolo        bool
	wtFocus       int                 // focused field index
	wtParent      string              // DirName of parent repo
	wtSplitMode   bool                // true = add as split pane, false = return to manager
	wtOrientation ui.SplitOrientation // orientation for the split

	// Confirm dialog state
	confirmMsg    string
	confirmAction func()
	confirmCmd    tea.Cmd  // returned after confirmAction, for actions needing one (e.g. quit)
	confirmReturn viewMode // mode to return to after confirm (0 = manager)

	// Edit panel state
	editFields  []textinput.Model
	editToggles []bool // remote, favourite, collection
	editFocus   int    // which field is focused (0-2 = text, 3-5 = toggles)
	editDirName string // which repo we're editing

	// Workspace layout persisted across restarts
	layout *LayoutStore

	// Canned-response popup, and the prompts behind it
	canned      cannedMenu
	cannedStore *CannedStore
	loops       loopMenu
	hiddenLoops map[string]hiddenPane

	// Future-prompt popup: notes parked against a session while the five-hour
	// quota is spent, fired when the window rolls over
	future      futureMenu
	futureStore *FutureStore
	// snapshotsFor is a seam for tests; nil means read the real ones.
	snapshotsFor func(time.Time) map[string]SessionSnapshot

	// One desktop notification slot per repo
	notifier *desktopNotifier

	// Session checkpoint written by ctrl+space z, offered back on start
	state *StateStore

	sleeping *SleepStore
	asleep   map[string]*sleepingRepo

	// Bus state
	bus          *bus.Bus
	busCompose   textinput.Model
	busRt        *busRuntime
	busViewTop   int // -1 = tail mode (follow newest); otherwise absolute line index of top visible row
	busLineCount int // last rendered total line count (for scroll clamping)
}

func newModel(cfg *Config, cfgPath string) model {
	repos := DiscoverRepos(cfg)
	connectors := DiscoverConnectors(cfg)
	scratches := DiscoverScratches(cfg)
	archived := DiscoverArchived(cfg)

	items := make([]repoItem, 0, len(repos)+len(connectors)+len(scratches)+len(archived))
	for _, r := range repos {
		items = append(items, repoItem{repo: r})
		// Discover worktrees for this repo
		for _, wt := range DiscoverWorktrees(r) {
			items = append(items, repoItem{repo: wt})
		}
	}
	for _, r := range connectors {
		items = append(items, repoItem{repo: r})
	}
	for _, r := range scratches {
		items = append(items, repoItem{repo: r})
	}
	for _, r := range archived {
		items = append(items, repoItem{repo: r})
	}

	fi := textinput.New()
	fi.Prompt = "/ "
	fi.Placeholder = "filter..."
	visibleCursorStyle(&fi)

	pr := textinput.New()
	pr.Prompt = "name: "
	pr.Placeholder = "new-project-name"
	visibleCursorStyle(&pr)

	busInput := textinput.New()
	busInput.Prompt = "> "
	busInput.Placeholder = "working: | waiting: | done: | ? question | r:<id> reply | plain fyi"
	visibleCursorStyle(&busInput)

	busClient, busErr := bus.Open("steve")
	if busErr != nil {
		fmt.Fprintf(os.Stderr, "warning: bus unavailable: %v\n", busErr)
	}
	busRt := newBusRuntime(busClient)
	busRt.SetSocketTargets(cfg.BusSocketTargets)

	if d, err := time.ParseDuration(cfg.Notifications.DesktopDelay); err == nil {
		ApplyDesktopDelay(d)
	} else if cfg.Notifications.DesktopDelay != "" {
		fmt.Fprintf(os.Stderr, "warning: bad notifications.desktop_delay %q: %v\n",
			cfg.Notifications.DesktopDelay, err)
	}

	layout, layoutErr := OpenLayoutStore()
	if layoutErr != nil {
		fmt.Fprintf(os.Stderr, "warning: layout store unavailable: %v\n", layoutErr)
	}

	stateStore, stateErr := OpenStateStore()
	if stateErr != nil {
		fmt.Fprintf(os.Stderr, "warning: state store unavailable: %v\n", stateErr)
	}

	cannedStore, cannedErr := OpenCannedStore()
	if cannedErr != nil {
		fmt.Fprintf(os.Stderr, "warning: canned prompts unavailable: %v\n", cannedErr)
	}

	futureStore, futureErr := OpenFutureStore()
	if futureErr != nil {
		fmt.Fprintf(os.Stderr, "warning: future prompts unavailable: %v\n", futureErr)
	}

	m := model{
		cfg:             cfg,
		cfgPath:         cfgPath,
		items:           items,
		keys:            newKeyMap(),
		filter:          fi,
		promote:         pr,
		filtered:        allIndicesFor(len(items)),
		alerts:          make(map[string]string),
		manager:         ui.NewManagerView(),
		workspace:       ui.NewWorkspaceView(),
		chord:           NewChordHandler(500 * time.Millisecond),
		mode:            viewManager,
		draggingDivider: -1,
		layout:          layout,
		cannedStore:     cannedStore,
		futureStore:     futureStore,
		state:           stateStore,
		sleeping:        openSleepStore(),
		notifier:        newDesktopNotifier(nil),
		bus:             busClient,
		busCompose:      busInput,
		busRt:           busRt,
		busViewTop:      -1, // start in tail mode
	}
	m.asleep = m.sleeping.Load()
	m.notifier.onClick = pushNotifyClick
	m.notifier.watchNotificationActions()
	m.rebuildDisplayOrder()

	// Reconnect to existing tmux sessions synchronously so that workspace
	// tabs are populated before the first render. Without this, tabs only
	// appear after the async reconnectMsg path runs, which races against
	// the first frame and leads to the user seeing an empty tab bar despite
	// the manager list showing active sessions.
	m.reconnectSessions()
	// reconnectSessions opens each session as a tab via OpenTab, which
	// focuses every new tab — so ActiveIdx ends up pointing at whichever
	// tab was opened last. Reset it to the home tab so the user lands on
	// the manager view after startup.
	m.workspace.TabBar.SetActiveByID(ui.HomeTabID)
	m.rebuildDisplayOrder()

	// Late-bind the peer source now that m.items exists. Hive's model is
	// passed by value, so we close over a pointer that stays valid for the
	// lifetime of the process: the shared slice header lives on the heap.
	mp := &m
	busRt.SetPeerSource(func() []bus.Peer {
		var peers []bus.Peer
		for _, it := range mp.items {
			if p, ok := peerFromRepo(it); ok {
				peers = append(peers, p)
			}
		}
		return peers
	})
	busRt.Start()

	// A checkpoint whose sessions are all running again (hive restarted
	// without a reboot) is not worth interrupting for — only offer when
	// something is actually missing.
	if st, ok := m.state.Load(); ok && pendingRestore(st) {
		m.confirmMsg = st.Summary()
		m.confirmReturn = viewManager
		m.confirmAction = func() {
			mp.restoreState(st)
		}
		m.mode = viewConfirm
	}

	return m
}

func allIndicesFor(n int) []int {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	return idx
}

func (m *model) allIndices() []int {
	return allIndicesFor(len(m.items))
}

// rebuildDisplayOrder groups filtered items into active > favourites > rest
// Children stay with their parent collection regardless of section
func (m *model) rebuildDisplayOrder() {
	// Track repos that have a synthetic TG-session peer row. Real rows
	// belonging to such repos promote to "active" so they sit next to
	// their synth peer instead of being banished to the rest section.
	hasTGPeer := make(map[string]bool)
	for _, idx := range m.filtered {
		item := m.items[idx]
		if item.isTGSession {
			hasTGPeer[item.repo.DirName] = true
		}
	}
	// First, figure out which section each parent belongs to
	// A parent promotes to "active" if it or any child has an active session
	parentSection := make(map[string]int) // 0=active, 1=fav, 2=rest
	for _, idx := range m.filtered {
		item := m.items[idx]
		if item.repo.Parent != "" {
			continue // skip children in first pass
		}
		hasInteractiveTab := item.status == statusClaude || item.status == statusShell ||
			item.status == statusTelegram ||
			(item.status == statusRemote && TmuxHasSession(TmuxSessionName(item.repo.DirName, false))) ||
			hasTGPeer[item.repo.DirName]
		switch {
		case hasInteractiveTab, m.asleep[item.repo.DirName] != nil:
			parentSection[item.repo.DirName] = 0
		case item.repo.Favourite:
			parentSection[item.repo.DirName] = 1
		default:
			parentSection[item.repo.DirName] = 2
		}
	}
	var active, favourites, rest, connectors, scratches, archived []int
	for _, idx := range m.filtered {
		item := m.items[idx]

		if item.repo.IsArchived {
			if m.showArchived {
				archived = append(archived, idx)
			}
			continue
		}

		// Active children break out of their parent's section
		hasInteractiveTab := item.status == statusClaude || item.status == statusShell ||
			item.status == statusTelegram ||
			(item.status == statusRemote && TmuxHasSession(TmuxSessionName(item.repo.DirName, false))) ||
			hasTGPeer[item.repo.DirName]

		if hasInteractiveTab || m.asleep[item.repo.DirName] != nil {
			active = append(active, idx)
			continue
		}

		// Inactive children follow their parent's section
		if item.repo.Parent != "" {
			switch parentSection[item.repo.Parent] {
			case 0:
				active = append(active, idx)
			case 1:
				favourites = append(favourites, idx)
			default:
				rest = append(rest, idx)
			}
			continue
		}

		switch {
		case item.repo.IsConnector:
			connectors = append(connectors, idx)
		case item.repo.IsScratch:
			scratches = append(scratches, idx)
		case item.repo.Favourite:
			favourites = append(favourites, idx)
		default:
			rest = append(rest, idx)
		}
	}
	m.displayOrder = nil
	m.displayOrder = append(m.displayOrder, active...)
	m.displayOrder = append(m.displayOrder, favourites...)
	m.displayOrder = append(m.displayOrder, rest...)
	m.displayOrder = append(m.displayOrder, connectors...)
	m.displayOrder = append(m.displayOrder, scratches...)
	m.displayOrder = append(m.displayOrder, archived...)

	// Store section for each item so the view doesn't re-derive it
	m.itemSection = make(map[int]string, len(m.displayOrder))
	for _, idx := range active {
		m.itemSection[idx] = "active"
	}
	for _, idx := range favourites {
		m.itemSection[idx] = "favourites"
	}
	for _, idx := range rest {
		m.itemSection[idx] = "repos"
	}
	for _, idx := range connectors {
		m.itemSection[idx] = "connectors"
	}
	for _, idx := range scratches {
		m.itemSection[idx] = "scratches"
	}
	for _, idx := range archived {
		m.itemSection[idx] = "archived"
	}
}

// reloadItems rescans repos from disk, preserving session state
func (m *model) reloadItems() {
	// Save current session state by DirName
	sessionState := make(map[string]repoItem)
	for _, item := range m.items {
		if item.status != statusNone || item.tmuxSes != "" {
			sessionState[item.repo.DirName] = item
		}
	}

	// Rescan
	repos := DiscoverRepos(m.cfg)
	connectors := DiscoverConnectors(m.cfg)
	scratches := DiscoverScratches(m.cfg)

	m.items = make([]repoItem, 0, len(repos)+len(connectors)+len(scratches))
	for _, r := range repos {
		item := repoItem{repo: r}
		// Restore session state
		if prev, ok := sessionState[r.DirName]; ok {
			item.status = prev.status
			item.tmuxSes = prev.tmuxSes
			item.title = prev.title
		}
		m.items = append(m.items, item)
	}
	for _, r := range append(connectors, scratches...) {
		item := repoItem{repo: r}
		if prev, ok := sessionState[r.DirName]; ok {
			item.status = prev.status
			item.tmuxSes = prev.tmuxSes
			item.title = prev.title
		}
		m.items = append(m.items, item)
	}

	m.filtered = m.allIndices()
	m.rebuildDisplayOrder()
	if m.cursor >= len(m.displayOrder) {
		m.cursor = max(0, len(m.displayOrder)-1)
	}
}

func (m *model) selectedItem() *repoItem {
	if len(m.displayOrder) == 0 {
		return nil
	}
	if m.cursor < 0 || m.cursor >= len(m.displayOrder) {
		return nil
	}
	return &m.items[m.displayOrder[m.cursor]]
}

// --- Messages ---

// Mouse interaction messages
type itemClickMsg struct{ index int }
type keyBarClickMsg struct{ action string }
type scrollMsg struct{ dir int }
type splitClickMsg struct{ index int }
type tabClickMsg struct{ index int }
type dividerHoverMsg struct{ index int } // pointer over divider `index`, -1 for none
type dividerPressMsg struct {
	index   int
	strip   int
	onStrip bool
}
type dividerDragMsg struct{ pos int }
type dividerReleaseMsg struct{}
type paneButtonMsg struct {
	index  int
	button ui.PaneButton
}

type tickMsg time.Time

func healthTick() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

type flashRestoreMsg struct{}

type sessionFlashRestoreMsg struct {
	short string
	color string
}

func sessionFlashRestore(short, color string) tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg {
		return sessionFlashRestoreMsg{short: short, color: color}
	})
}

func flashRestore() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
		return flashRestoreMsg{}
	})
}

type reconnectMsg struct{}
type captureTickMsg struct{}

func captureTick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return captureTickMsg{}
	})
}

func gitDiff(repoPath string) (string, error) {
	cmd := exec.Command("git", "-C", repoPath, "diff")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// --- Tea interface ---

func (m model) Init() tea.Cmd {
	// reconnectMsg used to be fired here, but reconnectSessions now runs
	// synchronously in newModel so tabs are ready on the first frame. The
	// reconnectMsg handler in Update still exists for the detach flow.
	// The window title is what raiseHiveWindow hands to wmctrl/xdotool to
	// pick this window out of every other terminal.
	setHiveWindowTitle()
	return tea.Batch(healthTick(), waitForEvent(), captureTick(),
		waitForNotifyClick())
}

// claudeScrollNotches is how many SGR wheel notches to forward per hive scroll
// step in a Claude session. Claude scrolls ~3-5 lines per notch, so 2 lands in
// the ~6-10 line range that reads as a comfortable step.
const claudeScrollNotches = 2

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.manager.SetSize(msg.Width, msg.Height)
		m.workspace.SetSize(msg.Width, msg.Height)
		return m, nil
	case notifyClickMsg:
		m.focusRepoFromNotification(string(msg))
		return m, waitForNotifyClick()
	case captureTickMsg:
		m.updateCaptures()
		return m, captureTick()
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.PasteMsg:
		if m.mode == viewWorkspace {
			if sesName := m.workspace.FocusedSessionName(); sesName != "" {
				TmuxSendLiteral(sesName, msg.Content)
			}
		}
		return m, nil
	case tickMsg:
		m.advanceSleep()
		return m.handleTick()
	case sleepConfirmedMsg:
		m.beginSleep(msg.repo)
		return m, nil
	case flashRestoreMsg:
		m.flashing = false
		return m, nil
	case sessionFlashRestoreMsg:
		return m, nil
	case reconnectMsg:
		m.reconnectSessions()
		return m, nil
	case itemClickMsg:
		// A click both selects and opens — same as pressing Enter on the row
		// (itemClickMsg is only emitted from the manager/list view).
		if msg.index >= 0 && msg.index < len(m.displayOrder) {
			m.cursor = msg.index
			if m.promptTelegramPickup() {
				return m, nil
			}
			return m, m.openSelected(true)
		}
		return m, nil
	case keyBarClickMsg:
		return m.handleAction(msg.action)
	case sessionEventMsg:
		cmd := m.handleSessionEvent(SessionEvent(msg))
		return m, tea.Batch(cmd, waitForEvent()) // listen for next event
	case tabClickMsg:
		if msg.index >= 0 && msg.index < len(m.workspace.TabBar.Tabs) {
			id := m.workspace.TabBar.Tabs[msg.index].ID
			m.workspace.TabBar.ActiveIdx = msg.index
			m.acknowledgeTab(id)
			m.syncModeFromActiveTab()
		}
		return m, nil
	case loopMenuMsg:
		m.openLoopMenu(msg)
		return m, nil
	case loopRowClickMsg:
		m.pickLoopRow(msg.row)
		return m, nil
	case cannedOpenMsg, cannedRowClickMsg, cannedHoverMsg, cannedScrollMsg:
		return m.handleCannedMouse(msg)
	case splitClickMsg:
		if m.mode == viewWorkspace {
			if tab := m.workspace.ActiveTab(); tab != nil {
				if msg.index >= 0 && msg.index < len(tab.SplitPane.Splits) {
					tab.SplitPane.SetFocus(msg.index)
				}
			}
		}
		m.reloadDrawerForContext() // drawer follows the focused split's worktree
		return m, nil
	case dividerHoverMsg:
		if tab := m.workspace.ActiveTab(); tab != nil {
			tab.SplitPane.HoverDivider = msg.index
		}
		return m, nil
	case dividerPressMsg:
		m.draggingDivider = msg.index
		if tab := m.workspace.ActiveTab(); tab != nil {
			tab.SplitPane.HoverDivider = msg.index
			tab.SplitPane.BeginDrag()
		}
		m.clickedStrip = nil
		if msg.onStrip {
			m.clickedStrip = &msg.strip
		}
		return m, nil
	case dividerDragMsg:
		if m.draggingDivider >= 0 {
			if tab := m.workspace.ActiveTab(); tab != nil {
				m.clickedStrip = nil
				focus := tab.SplitPane.FocusIdx
				tab.SplitPane.SetDividerAt(m.draggingDivider, msg.pos)
				if tab.SplitPane.FocusIdx != focus {
					m.reloadDrawerForContext()
				}
			}
		}
		return m, nil
	case dividerReleaseMsg:
		m.draggingDivider = -1
		if tab := m.workspace.ActiveTab(); tab != nil {
			tab.SplitPane.EndDrag()
			if m.clickedStrip != nil {
				tab.SplitPane.SetFocus(*m.clickedStrip)
				m.clickedStrip = nil
				m.reloadDrawerForContext()
			}
		}
		return m, nil
	case paneButtonMsg:
		if tab := m.workspace.ActiveTab(); tab != nil {
			focus := tab.SplitPane.FocusIdx
			switch msg.button {
			case ui.CollapseButton:
				tab.SplitPane.Collapse(msg.index)
			case ui.ExpandButton:
				tab.SplitPane.Expand(msg.index)
			}
			if tab.SplitPane.FocusIdx != focus {
				m.reloadDrawerForContext()
			}
		}
		return m, nil
	case paneCopiedMsg:
		return m, tea.SetClipboard(msg.text)
	case paneMouseMsg:
		return m.handlePaneMouse(msg)
	case scrollMsg:
		if m.mode == viewWorkspace {
			sesName := m.workspace.FocusedSessionName()
			// Claude renders fullscreen on the alternate screen, which has
			// no tmux scrollback — its transcript only scrolls in-app. Forward
			// SGR mouse-wheel events (as raw bytes, so tmux passes them through
			// rather than translating the wheel to arrow keys) so Claude scrolls
			// its OWN history a few lines at a time. PageUp/PageDown jump half a
			// viewport, which felt too coarse. Plain shells have real tmux
			// scrollback, so keep capture-scroll.
			if sesName != "" && !m.isShellSession(sesName) {
				TmuxSendWheel(sesName, msg.dir < 0, claudeScrollNotches)
				return m, nil
			}
			if term := m.focusedTerminal(); term != nil {
				// First scroll up: grab full scrollback
				if !term.IsScrolledUp() && msg.dir < 0 {
					if sesName != "" {
						if content, err := TmuxCapturePaneFull(sesName); err == nil {
							term.SetFullContent(content)
						}
					}
				}
				term.ScrollBy(msg.dir * 3)
			}
			return m, nil
		}
		if m.mode == viewBus {
			m.busScrollBy(msg.dir * 3)
			return m, nil
		}
		if msg.dir < 0 && m.cursor > 0 {
			m.cursor--
		} else if msg.dir > 0 && m.cursor < len(m.displayOrder)-1 {
			m.cursor++
		}
		return m, nil
	}

	// Worktree panel
	if m.mode == viewWorktree {
		// Pass to text inputs first
		if m.wtFocus < wtFieldCount {
			var cmd tea.Cmd
			m.wtFields[m.wtFocus], cmd = m.wtFields[m.wtFocus].Update(msg)
			return m, cmd
		}
		return m, nil
	}

	// Pass through to sub-components
	if m.filtering {
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.applyFilter()
		return m, cmd
	}
	if m.mode == viewPromote {
		var cmd tea.Cmd
		m.promote, cmd = m.promote.Update(msg)
		return m, cmd
	}
	if m.mode == viewEdit && m.editFocus < len(m.editFields) {
		var cmd tea.Cmd
		m.editFields[m.editFocus], cmd = m.editFields[m.editFocus].Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Keystroke() gives modifier-prefixed form (e.g. "shift+r") used for
	// chord matching and tmux forwarding. String() gives the compact form
	// (e.g. "R") used for list-mode keybinds.
	keystroke := msg.Keystroke()
	key := msg.String()

	m.err = nil

	// Global
	if key == "ctrl+c" {
		return m, tea.Quit
	}

	// Todo drawer owns all input while open, in whichever mode it was opened
	// (manager list or an active workspace tab).
	if m.drawerOpen {
		return m.handleDrawerKey(msg)
	}

	// The future-prompt popup owns input while it is open, ahead of the canned
	// one: only one of the two is ever open.
	if m.future.open {
		return m.handleFutureKey(msg)
	}

	if m.loops.open {
		return m.handleLoopKey(msg)
	}

	// The canned-prompt popup owns all input while it is open, the same way
	// the drawer does — otherwise its keys would go straight to the session.
	if m.canned.open {
		return m.handleCannedKey(msg)
	}

	// Workspace mode: chord handling and key forwarding
	if m.mode == viewWorkspace {
		if m.resizeMode {
			return m.handleResizeKey(msg)
		}
		if m.chord.Pending() {
			action, ok := m.chord.Complete(keystroke)
			if ok {
				return m.handleChordAction(action)
			}
			// Unknown chord key — forward to session
			m.chord.Cancel()
			sesName := m.workspace.FocusedSessionName()
			if sesName != "" {
				if msg.Text != "" {
					TmuxSendLiteral(sesName, msg.Text)
				} else {
					TmuxSendRawKeys(sesName, keystroke)
				}
			}
			return m, nil
		}
		// Ctrl+Space (NUL byte) starts a chord
		if keystroke == "ctrl+@" || keystroke == "ctrl+space" {
			m.chord.Start()
			return m, nil
		}
		// If scrolled up, snap to live on any keypress
		if term := m.focusedTerminal(); term != nil && term.IsScrolledUp() {
			term.ScrollToBottom()
		}
		// Forward all other keys to focused session via control mode (no process spawn)
		sesName := m.workspace.FocusedSessionName()
		if sesName != "" {
			if msg.Text != "" {
				// Printable text — send literally to preserve shifted punctuation etc.
				TmuxSendLiteral(sesName, msg.Text)
			} else {
				TmuxSendRawKeys(sesName, keystroke)
			}
		}
		return m, nil
	}

	// Bus mode: compose line is always focused. Enter sends, Esc → manager,
	// chord keys still switch tabs. Everything else goes to the textinput.
	if m.mode == viewBus {
		return m.handleBusKey(msg, keystroke, key)
	}

	// Edit mode
	if m.mode == viewEdit {
		return m.handleEditKey(msg)
	}

	// Worktree mode
	if m.mode == viewWorktree {
		return m.handleWorktreeKey(msg)
	}

	// Help mode
	if m.mode == viewHelp {
		if key == "?" || key == "esc" || key == "escape" {
			m.mode = viewManager
		}
		return m, nil
	}

	// Confirm mode (y/n)
	if m.mode == viewConfirm {
		switch key {
		case "y", "Y", "enter":
			if m.confirmAction != nil {
				m.confirmAction()
			}
			cmd := m.confirmCmd
			m.confirmCmd = nil
			if m.confirmReturn != 0 {
				m.mode = m.confirmReturn
				m.confirmReturn = 0
			} else {
				m.mode = viewManager
			}
			return m, cmd
		case "n", "N", "esc", "escape":
			m.confirmCmd = nil
			if m.confirmReturn != 0 {
				m.mode = m.confirmReturn
				m.confirmReturn = 0
			} else {
				m.mode = viewManager
			}
		}
		return m, nil
	}

	// Promote mode
	if m.mode == viewPromote {
		switch key {
		case "enter":
			name := m.promote.Value()
			if name != "" {
				m.promoteSelected(name)
			}
			m.mode = viewManager
			m.promote.SetValue("")
			return m, nil
		case "esc", "escape":
			m.mode = viewManager
			m.promote.SetValue("")
			return m, nil
		}
		var cmd tea.Cmd
		m.promote, cmd = m.promote.Update(msg)
		return m, cmd
	}

	// Manager mode: chord handling for tab navigation back to workspace
	if m.mode == viewManager && len(m.workspace.TabBar.Tabs) > 1 {
		if m.chord.Pending() {
			action, ok := m.chord.Complete(key)
			if ok {
				return m.handleChordAction(action)
			}
			m.chord.Cancel()
			return m, nil
		}
		if key == "ctrl+@" || key == "ctrl+space" {
			m.chord.Start()
			return m, nil
		}
	}

	// Filter mode
	if m.filtering {
		switch key {
		case "enter":
			m.filtering = false
			m.filter.Blur()
			return m, nil
		case "esc", "escape":
			m.filtering = false
			m.filter.SetValue("")
			m.filter.Blur()
			m.filtered = m.allIndices()
			m.rebuildDisplayOrder()
			m.cursor = 0
			return m, nil
		case "up":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, nil
		case "down":
			if m.cursor < len(m.displayOrder)-1 {
				m.cursor++
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.applyFilter()
		return m, cmd
	}

	// List mode
	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.mode = viewHelp
	case "/":
		m.filtering = true
		return m, m.filter.Focus()
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.displayOrder)-1 {
			m.cursor++
		}
	case "enter":
		if m.promptTelegramPickup() {
			return m, nil
		}
		if m.wakeSelected() {
			return m, nil
		}
		return m, m.openSelected(true)
	case "shift+enter":
		return m, m.openSelected(false)
	case "z":
		return m, m.toggleSleep()
	case "r":
		return m, m.toggleRemote()
	case "R":
		m.toggleRemoteFlag()
		return m, nil
	case "F":
		m.toggleFavouriteFlag()
		return m, nil
	case "Y":
		m.toggleYoloFlag()
		return m, nil
	case "w":
		return m, m.openWorktreePanel()
	case "t":
		return m, m.toggleDrawer()
	case "E":
		return m, m.openEditPanel()
	case "s":
		return m, m.createScratch()
	case "p":
		item := m.selectedItem()
		if item != nil && item.repo.IsConnector {
			m.refuseConnector("promoted")
			return m, nil
		}
		if item != nil && item.repo.IsScratch {
			m.mode = viewPromote
			m.promote.SetValue("")
			return m, m.promote.Focus()
		}
	case "A":
		return m, m.archiveSelected()
	case "U":
		return m, m.unarchiveSelected()
	case "ctrl+a":
		m.showArchived = !m.showArchived
		m.filtered = m.allIndices()
		m.rebuildDisplayOrder()
		if m.cursor >= len(m.displayOrder) {
			m.cursor = max(0, len(m.displayOrder)-1)
		}
	case "tab":
		m.manager.Preview.ToggleTab()
		return m, nil
	case "x":
		return m, m.killSelected()
	case "d":
		return m, m.detachSelected()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		// Number keys reserved for future use
	}

	return m, nil
}

// handleAction dispatches a named action (used by mouse click on key bar).
func (m model) handleAction(action string) (tea.Model, tea.Cmd) {
	switch action {
	case "q":
		return m, tea.Quit
	case "?":
		m.mode = viewHelp
	case "/":
		m.filtering = true
		return m, m.filter.Focus()
	case "enter":
		if m.promptTelegramPickup() {
			return m, nil
		}
		return m, m.openSelected(true)
	case "shift+enter":
		return m, m.openSelected(false)
	case "z":
		return m, m.toggleSleep()
	case "r":
		return m, m.toggleRemote()
	case "R":
		m.toggleRemoteFlag()
	case "F":
		m.toggleFavouriteFlag()
	case "Y":
		m.toggleYoloFlag()
	case "E":
		return m, m.openEditPanel()
	case "w":
		return m, m.openWorktreePanel()
	case "s":
		return m, m.createScratch()
	case "p":
		item := m.selectedItem()
		if item != nil && item.repo.IsConnector {
			m.refuseConnector("promoted")
			return m, nil
		}
		if item != nil && item.repo.IsScratch {
			m.mode = viewPromote
			m.promote.SetValue("")
			return m, m.promote.Focus()
		}
	case "tab":
		m.manager.Preview.ToggleTab()
		return m, nil
	case "A":
		return m, m.archiveSelected()
	case "U":
		return m, m.unarchiveSelected()
	case "x":
		return m, m.killSelected()
	case "d":
		return m, m.detachSelected()
	}
	return m, nil
}

func (m *model) handleSessionEvent(ev SessionEvent) tea.Cmd {
	shouldNotify := NotifySessionEvent(&m.cfg.Notifications, ev)

	// Find the item matching this session
	for i := range m.items {
		item := &m.items[i]
		interactiveName := TmuxSessionName(item.repo.DirName, false)
		if interactiveName != ev.Session {
			continue
		}
		if item.richStatus == nil {
			item.richStatus = &SessionStatus{}
		}
		rs := item.richStatus
		rs.Session = ev.Session
		rs.Repo = ev.Repo

		switch ev.Event {
		case "started":
			rs.Status = "running"
			rs.ToolCount = 0
			// Claude is doing work again — the previous wait cycle is over.
			// Reset any prior flash/ack and the attention-escalation counter
			// so the next "completed" or bell can flash and notify fresh.
			// Without this, ack stays sticky forever on single-window tmux
			// sessions (their bell flag never gets cleared).
			m.resetWaitState(item)
		case "tool":
			rs.Status = "running"
			rs.ToolCount++
			rs.LastTool = ev.ToolName
			m.resetWaitState(item)
		case "completed":
			rs.Status = "completed"
			if shouldNotify {
				m.manager.NotifyLog.Add(item.repo.DirName, "completed", time.Now())
				m.workspace.TabBar.SetFlashing(tabKey(item.repo), true)
			}
			if ev.Initial {
				// Bootstrap/rediscovery — the user already knew this
				// session was idle before hive joined. Flash the tab so
				// it's visible, but saturate the escalation counter so
				// we don't pile on desktop/external notifications for
				// state they're already aware of. The next genuine
				// busy→idle transition will reset this via "started" →
				// resetWaitState.
				item.attention.Notified = len(AttentionThresholdsHidden)
			}
		case "ended":
			rs.Status = "ended"
			m.manager.NotifyLog.Add(item.repo.DirName, "ended", time.Now())
			// Claude exited — drop any lingering wait-flash so the tab
			// doesn't stay red for a session that no longer exists.
			m.workspace.TabBar.SetFlashing(tabKey(item.repo), false)
		}
		return nil
	}
	return nil
}

func (m model) handleTick() (tea.Model, tea.Cmd) {
	m.publishLiveTabs()
	// The active tab is implicitly acknowledged — clear its flash before
	// the bell-detection loop runs, otherwise keyboard/chord tab nav would
	// leave a tab red until the user clicked it.
	if active := m.workspace.TabBar.ActiveTab(); active != nil {
		m.acknowledgeTab(active.ID)
	}

	sessions, err := TmuxListSessions()
	if err != nil {
		// nil live set: liveness is unknown this tick, so every tone stands.
		m.applySessionVerdicts(time.Now(), nil)
		return m, healthTick()
	}

	liveSessions := make(map[string]bool)
	for _, s := range sessions {
		liveSessions[s.Name] = true
	}

	m.discoverNewWorktrees(sessions)
	for _, item := range append(m.adoptOutsideSessions(sessions), m.syncExtraItems(sessions)...) {
		m.openTabInBackground(item.repo, item.tmuxSes)
	}
	m.hideLoopPanes()

	m.collectEnded(liveSessions)
	m.applySessionVerdicts(time.Now(), liveSessions)

	deadAlerts := DetectDeadSessions(m.items, liveSessions)
	remoteAlerts := DetectDeadRemotes(m.items, liveSessions)

	newAlerts := make(map[string]string)
	for k, v := range deadAlerts {
		newAlerts[k] = v
	}
	for k, v := range remoteAlerts {
		newAlerts[k] = v
	}

	hasNewHighSeverity := false
	// Captured here because m.alerts is overwritten below, which left the
	// downstream notification check comparing newAlerts against itself.
	freshAlerts := map[string]string{}
	for k, v := range newAlerts {
		if _, existed := m.alerts[k]; !existed {
			hasNewHighSeverity = true
			freshAlerts[k] = v
			m.manager.NotifyLog.Add(k, "crashed", time.Now())
			m.workspace.TabBar.SetFlashing(k, true)
			for i := range m.items {
				if m.items[i].repo.DirName == k && v == "session crashed" {
					m.items[i].status = statusDead
				}
			}
		}
	}
	m.alerts = newAlerts

	// Clear rich status for dead sessions
	for i := range m.items {
		item := &m.items[i]
		if item.status == statusNone || item.status == statusDead {
			item.richStatus = nil
			item.bridgeEntry = nil
		}
	}

	// Read bridge registry and produce a row per TG-driven session. Prune any
	// entries with no session_id along the way — those are dead and the
	// UI must not surface them as pick-up-able.
	//
	// Every entry with driver=="telegram" and a non-empty session_id becomes
	// its own synthetic repoItem (isTGSession=true). The matching real repo
	// row is left alone — its status reflects only the interactive tmux pane.
	// This way a repo with both an interactive claude session and a TG-driven
	// session appears as two rows, each independently selectable and pickupable.
	//
	// Synthetic items are rebuilt from scratch every tick: strip the old ones
	// first, then append fresh ones from the current registry. Cheap and
	// keeps the items list in sync with bridge state without per-entry diffing.
	bridge := PruneStaleBridgeEntries()
	m.items = stripTGSessionItems(m.items)
	repoByKey := indexReposByKey(m.items)
	var synth []repoItem
	// Track which repos already have a synth row so we don't double-emit
	// (a repo could have both a bridge entry AND a live pickup tmux pane).
	covered := make(map[string]bool)
	for key, entry := range bridge {
		if entry.Driver != "telegram" || entry.SessionID == "" {
			continue
		}
		parent := resolveBridgeRepo(repoByKey, key, entry)
		if parent == nil {
			continue // bridge entry points at a repo we don't know about
		}
		entryCopy := entry
		synth = append(synth, repoItem{
			repo:        *parent,
			status:      statusTelegram,
			tmuxSes:     TmuxSessionName(parent.DirName, true), // hive-rc-<dir>
			bridgeEntry: &entryCopy,
			isTGSession: true,
			bridgeKey:   key,
		})
		covered[parent.DirName] = true
	}
	// Picked-up TG sessions live in tmux as hive-tg-<sanitized-dir>. They
	// have no bridge registry entry (driver flipped to "desktop" on pickup)
	// but should still appear as their own row so the user can switch to
	// them, drop them, etc. Treat them like the bridge synth rows but
	// without a session_id (no need — there's only one pickup per repo).
	for _, s := range sessions {
		dirName, ok := repoForPickupSession(s.Name, repoByKey)
		if !ok || covered[dirName] {
			continue
		}
		parent := repoByKey[dirName]
		synth = append(synth, repoItem{
			repo:        *parent,
			status:      statusTelegram,
			tmuxSes:     s.Name,
			isTGSession: true,
		})
	}
	// Interleave synth rows directly after their parent repo so the manager
	// shows them as adjacent peers (inline-alphabetical) rather than all
	// clumped at the bottom.
	m.items = interleaveSynthRows(m.items, synth)
	// Filter/displayOrder needs rebuilding because items length changed.
	m.filtered = m.allIndices()
	m.rebuildDisplayOrder()
	if m.cursor >= len(m.displayOrder) {
		m.cursor = max(0, len(m.displayOrder)-1)
	}

	// Update tab titles from tmux pane titles (interactive sessions only)
	for i := range m.items {
		item := &m.items[i]
		if item.tmuxSes == "" {
			continue
		}
		// Only update interactive session tabs, not remote-control tabs
		interactiveName := TmuxSessionName(item.repo.DirName, false)
		if !TmuxHasSession(interactiveName) {
			continue
		}
		title, err := TmuxPaneTitle(interactiveName)
		if err == nil && title != item.title {
			item.title = title
		}
	}

	m.updatePaneTitles()

	// (The old tmux-bell-flag scan lived here. JSONL session events drive
	// the flash now — handleSessionEvent flashes on "completed" and clears
	// on "started"/"tool" — and the attention escalation below uses
	// itemWaiting() to escalate to desktop / external notifications.)

	// Refresh git diff stats here (5s cadence) rather than in updateCaptures
	// (100ms) — one git subprocess per active repo would otherwise flood the
	// update loop and lag keystrokes.
	m.updateDiffStats()

	var cmds []tea.Cmd
	if hasNewHighSeverity {
		if m.cfg.Notifications.TabFlash && !m.flashing {
			m.flashing = true
			cmds = append(cmds, flashRestore())
		}
		if m.cfg.Notifications.Desktop {
			for k, v := range freshAlerts {
				m.notifier.Notify(k, "Hive: "+k, v)
			}
		}
	}

	if cmd := m.runFutureQueues(time.Now()); cmd != nil {
		cmds = append(cmds, cmd)
	}

	cmds = append(cmds, healthTick())
	return m, tea.Batch(cmds...)
}

func (m *model) updatePaneTitles() {
	titles := TmuxPaneTitles()
	for _, tab := range m.workspace.Tabs {
		if tab.SplitPane == nil {
			continue
		}
		for i := range tab.SplitPane.Splits {
			split := &tab.SplitPane.Splits[i]
			split.Title = titles[split.SessionName]
		}
	}
}

func (m *model) applyFilter() {
	query := strings.ToLower(m.filter.Value())
	if query == "" {
		m.filtered = m.allIndices()
		m.rebuildDisplayOrder()
		m.cursor = 0
		return
	}
	var matched []int
	for i, item := range m.items {
		name := strings.ToLower(item.repo.Name)
		dirName := strings.ToLower(item.repo.DirName)
		if fuzzyMatch(query, name) || fuzzyMatch(query, dirName) {
			matched = append(matched, i)
		}
	}
	m.filtered = matched
	m.rebuildDisplayOrder()
	if m.cursor >= len(m.displayOrder) {
		m.cursor = max(0, len(m.displayOrder)-1)
	}
}

func fuzzyMatch(query, target string) bool {
	qi := 0
	for i := 0; i < len(target) && qi < len(query); i++ {
		if target[i] == query[qi] {
			qi++
		}
	}
	return qi == len(query)
}

// syncModeFromActiveTab switches between manager, bus, and workspace based on which tab is selected.
func (m *model) syncModeFromActiveTab() {
	switch {
	case m.workspace.IsHomeActive():
		m.mode = viewManager
		m.manager.Preview.Terminal.InvalidateResize()
	case m.workspace.IsBusActive():
		m.mode = viewBus
		m.busCompose.Focus()
	default:
		m.mode = viewWorkspace
	}
	m.resizeMode = false // resize state doesn't survive a tab switch
	m.draggingDivider = -1
	m.clearDividerHover()
	m.reloadDrawerForContext()
	m.clearNotificationForActiveTab()
}

// clearDividerHover unlights every divider. The pointer is only tracked while
// a workspace tab is on screen, so a hover left lit elsewhere would be stale.
func (m *model) clearDividerHover() {
	for _, tab := range m.workspace.Tabs {
		tab.SplitPane.HoverDivider = -1
	}
}

// clearNotificationForActiveTab withdraws the desktop notification for the tab
// the user has just landed on. The notification says a session is waiting; once
// its pane is on screen that is answered, and leaving the entry in the drawer
// only asks the user to dismiss something twice.
func (m *model) clearNotificationForActiveTab() {
	tab := m.workspace.ActiveTab()
	if tab == nil || m.mode != viewWorkspace {
		return
	}
	for i := range m.items {
		if m.items[i].repo.DirName == tab.ID {
			m.workspace.TabBar.SetFlashing(tab.ID, false)
			go m.notifier.Clear(repoGroupKey(m.items[i].repo))
			return
		}
	}
}

// handleResizeKey drives split-divider resize mode (ctrl+space s). Arrows move
// the divider adjacent to the focused pane; = equalizes; esc/enter exit. All
// other keys are swallowed so nothing leaks into the embedded session.
func (m *model) handleResizeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	tab := m.workspace.ActiveTab()
	if tab == nil || len(tab.SplitPane.Splits) < 2 {
		m.resizeMode = false
		return m, nil
	}
	sp := tab.SplitPane
	n := len(sp.Splits)
	// Divider adjacent to the focused pane; the last pane adjusts against its
	// previous neighbour.
	divider := sp.FocusIdx
	if divider >= n-1 {
		divider = n - 2
	}
	const step = 2
	focus := sp.FocusIdx
	defer func() {
		if sp.FocusIdx != focus {
			m.reloadDrawerForContext()
		}
	}()

	switch msg.String() {
	case "esc", "escape", "enter":
		m.resizeMode = false
	case "=":
		sp.Equalize()
	case "left":
		if sp.Orientation == ui.SplitVertical {
			sp.AdjustRatio(divider, -step)
		}
	case "right":
		if sp.Orientation == ui.SplitVertical {
			sp.AdjustRatio(divider, step)
		}
	case "up":
		if sp.Orientation == ui.SplitHorizontal {
			sp.AdjustRatio(divider, -step)
		}
	case "down":
		if sp.Orientation == ui.SplitHorizontal {
			sp.AdjustRatio(divider, step)
		}
	}
	return m, nil
}

// handleChordAction executes a workspace chord action.
func (m model) handleChordAction(action ChordAction) (tea.Model, tea.Cmd) {
	switch action {
	case ChordResizeMode:
		if tab := m.workspace.ActiveTab(); tab != nil && len(tab.SplitPane.Splits) > 1 {
			m.resizeMode = true
		}
	case ChordReorient:
		if tab := m.workspace.ActiveTab(); tab != nil && len(tab.SplitPane.Splits) > 1 {
			sp := tab.SplitPane
			if sp.Orientation == ui.SplitHorizontal {
				sp.Orientation = ui.SplitVertical
			} else {
				sp.Orientation = ui.SplitHorizontal
			}
			// Pane sizes are computed along the split axis, so they have to
			// be recalculated for the new one. The capture tick then resizes
			// the underlying tmux panes to match.
			sp.SetSize(sp.Width, sp.Height)
			for i := range sp.Splits {
				sp.Splits[i].Terminal.InvalidateResize()
			}
			parentSes := ""
			for _, p := range m.items {
				if p.repo.DirName == tab.ID {
					parentSes = p.tmuxSes
					break
				}
			}
			m.persistOrientation(tab.ID, parentSes, sp.Orientation)
		}
	case ChordToggleDrawer:
		return m, m.toggleDrawer()
	case ChordReturnManager:
		m.workspace.TabBar.SetActiveByID(ui.HomeTabID)
		m.mode = viewManager
		m.manager.Preview.Terminal.InvalidateResize()
	case ChordNextTab:
		m.workspace.TabBar.Next()
		m.syncModeFromActiveTab()
	case ChordPrevTab:
		m.workspace.TabBar.Prev()
		m.syncModeFromActiveTab()
	case ChordJumpTab:
		m.workspace.TabBar.SetActive(m.chord.TabIndex - 1)
		m.syncModeFromActiveTab()
	// Splits are a flat list, so the previous one is up in a stacked layout
	// and left in a side-by-side one — both arrows drive the same step.
	case ChordFocusLeft, ChordFocusUp:
		if tab := m.workspace.ActiveTab(); tab != nil {
			tab.SplitPane.FocusLeft()
		}
		m.reloadDrawerForContext() // drawer follows the focused split's worktree
	case ChordFocusRight, ChordFocusDown:
		if tab := m.workspace.ActiveTab(); tab != nil {
			tab.SplitPane.FocusRight()
		}
		m.reloadDrawerForContext()
	case ChordSaveState:
		st, err := collectState(m.state)
		if err != nil {
			m.err = fmt.Errorf("save state: %w", err)
			break
		}
		if len(st.Sessions) == 0 {
			m.err = fmt.Errorf("no sessions to save")
			break
		}
		st = withoutSkipped(m.cfg, st)
		if err := m.state.Record(st); err != nil {
			m.err = fmt.Errorf("save state: %w", err)
			break
		}
		m.confirmMsg = fmt.Sprintf("Saved %d sessions.\n\n  Quit hive now?",
			len(st.Sessions))
		m.confirmAction = nil
		m.confirmCmd = tea.Quit
		m.confirmReturn = m.mode // cancelling leaves you where you were
		m.mode = viewConfirm
		return m, nil
	case ChordRestartClaude:
		m.restartFocusedClaude()
		return m, nil

	case ChordCannedMenu:
		// Anchored near the top-left of the focused pane rather than at a
		// mouse position, since there isn't one on the keyboard route.
		if sesName := m.workspace.FocusedSessionName(); sesName != "" {
			m.openCannedMenu(sesName, m.width/4, m.height/4)
		}
	case ChordNextWorker:
		// One keypress: new worktree split on this repo, running /next.
		// No form — the branch is auto-numbered and the prompt is fixed,
		// so there is nothing left to ask.
		tab := m.workspace.ActiveTab()
		item := m.activeTabRepo()
		if tab == nil || item == nil {
			m.err = fmt.Errorf("no repo for active tab")
			break
		}
		m.wtSplitMode = true
		m.wtParent = item.repo.DirName
		m.wtOrientation = tab.SplitPane.Orientation // inherit the tab's layout
		m.wtYolo = item.repo.Yolo
		m.wtFocus = 0
		m.wtFields = make([]textinput.Model, wtFieldCount)
		m.wtFields[wtFieldBranch] = newWorktreeField("Branch: ", "",
			nextSplitBranch(item.repo.Path))
		m.wtFields[wtFieldPrompt] = newWorktreeField("Prompt: ", "", nextWorkerPrompt)
		return m, m.createWorktree()
	case ChordWorktree:
		// v/h attach the new worktree to this tab as a split; w makes a
		// standalone one, so it keeps wtSplitMode off and the branch is
		// named rather than auto-numbered.
		item := m.activeTabRepo()
		if item == nil {
			m.err = fmt.Errorf("no repo for active tab")
			break
		}
		m.wtSplitMode = false
		m.wtParent = item.repo.DirName
		fields := make([]textinput.Model, wtFieldCount)
		fields[wtFieldBranch] = newWorktreeField("Branch: ", "feature-name",
			defaultWorktreeBranch(item.repo.Path))
		fields[wtFieldPrompt] = newWorktreeField("Prompt: ", "optional task for Claude", "")
		m.wtFields = fields
		m.wtYolo = item.repo.Yolo
		m.wtFocus = 0
		m.mode = viewWorktree
		return m, m.wtFields[0].Focus()
	case ChordVSplit, ChordHSplit:
		tab := m.workspace.ActiveTab()
		if tab == nil {
			m.err = fmt.Errorf("no active tab")
			break
		}
		item := m.activeTabRepo()
		if item == nil {
			m.err = fmt.Errorf("repo not found for tab %q", tab.ID)
			break
		}

		m.wtSplitMode = true
		m.wtParent = item.repo.DirName
		if action == ChordHSplit {
			m.wtOrientation = ui.SplitHorizontal
		} else {
			m.wtOrientation = ui.SplitVertical
		}

		defaultBranch := nextSplitBranch(item.repo.Path)

		fields := make([]textinput.Model, wtFieldCount)
		fields[wtFieldBranch] = newWorktreeField("Branch: ", defaultBranch, defaultBranch)
		fields[wtFieldPrompt] = newWorktreeField("Prompt: ", "optional task for Claude", "")
		m.wtFields = fields
		m.wtYolo = item.repo.Yolo
		m.wtFocus = 0
		m.mode = viewWorktree
		return m, m.wtFields[0].Focus()
	case ChordCloseSplit:
		if tab := m.workspace.ActiveTab(); tab != nil {
			if split := tab.SplitPane.FocusedSplit(); split != nil {
				return m.closeSplit(tab, split)
			}
		}
	case ChordFullScreen:
		// Full-screen attach is handled separately
		sesName := m.workspace.FocusedSessionName()
		if sesName != "" {
			m.mode = viewAttach
			clearStyle := m.attachWindowStyle(sesName)
			return m, func() tea.Msg {
				defer clearStyle()
				ui.AttachSession(sesName)
				return reconnectMsg{} // return to workspace after detach
			}
		}
	case ChordRefresh:
		// Resize-kick the focused pane: shrink by 1 col then restore, forcing
		// the inner TUI to handle two SIGWINCH events and (in practice) do a
		// full repaint, which overwrites stale cells left by partial repaints.
		// Workaround for upstream rendering bugs in the embedded process —
		// see project_hive_screen_garbling.md.
		if tab := m.workspace.ActiveTab(); tab != nil {
			if split := tab.SplitPane.FocusedSplit(); split != nil && split.SessionName != "" {
				w, h := split.Terminal.InnerWidth(), split.Terminal.InnerHeight()
				if w > 1 && h > 0 {
					TmuxResizePane(split.SessionName, w-1, h)
					TmuxResizePane(split.SessionName, w, h)
				}
			}
		}
	}
	return m, nil
}

// updateCaptures polls tmux capture-pane for visible sessions.
func (m *model) updateCaptures() {
	// Keep an open drawer in sync with external writes (/todo, the CLI, a peer
	// session) — re-read the file each tick unless the user is mid-edit.
	m.refreshDrawerFromDisk()

	// Update preview in manager view
	if m.mode == viewManager {
		if sel := m.selectedItem(); sel != nil && sel.tmuxSes != "" {
			m.manager.Preview.SetSession(sel.tmuxSes)
			// Resize tmux pane to match preview dimensions
			tp := m.manager.Preview.Terminal
			if tp.NeedsResize() {
				TmuxResizePane(sel.tmuxSes, tp.InnerWidth(), tp.InnerHeight())
				tp.MarkResized()
			}
			if content, err := TmuxCapturePane(sel.tmuxSes); err == nil {
				tp.SetContent(content)
			}
			if sel.repo.Path != "" {
				if diff, err := gitDiff(sel.repo.Path); err == nil {
					m.manager.Preview.DiffView.SetDiff(diff)
				}
			}
		}
	}

	// Update workspace splits
	if m.mode == viewWorkspace {
		tab := m.workspace.ActiveTab()
		if tab != nil {
			for i := range tab.SplitPane.Splits {
				s := &tab.SplitPane.Splits[i]
				// Resize tmux pane to match split dimensions
				if !s.Folded && s.Terminal.NeedsResize() {
					iw, ih := s.Terminal.InnerWidth(), s.Terminal.InnerHeight()
					TmuxResizePane(s.SessionName, iw, ih)
					s.Terminal.MarkResized()
				}
				if content, err := TmuxCapturePane(s.SessionName); err == nil {
					s.Terminal.SetContent(content)
					// Grab the cursor position for the focused split only —
					// capture-pane doesn't include it, so this is what lets us
					// draw a real cursor over the session (see TerminalPane.View).
					if i == tab.SplitPane.FocusIdx {
						if cx, cy, ok := TmuxCursorPos(s.SessionName); ok {
							s.Terminal.ShowCursor = true
							s.Terminal.CursorX = cx
							s.Terminal.CursorY = cy
						} else {
							s.Terminal.ShowCursor = false
						}
					} else {
						s.Terminal.ShowCursor = false
					}
					// This session IS visible (we're iterating the active
					// tab's splits), so use the longer grace period.
					for j := range m.items {
						if m.items[j].tmuxSes == s.SessionName {
							level := CheckAttention(&m.items[j].attention, itemWaiting(&m.items[j]), !s.Folded)
							m.handleAttention(&m.items[j], level)
							break
						}
					}
				}
				// Fetch full scrollback when scrolled up
				if s.Terminal.IsScrolledUp() {
					if content, err := TmuxCapturePaneFull(s.SessionName); err == nil {
						s.Terminal.SetFullContent(content)
					}
				}
			}
		}
	}

	// Check attention for all active sessions that WEREN'T handled by
	// the visible-splits loop above. Anything that reaches this loop is
	// NOT visible to the user right now — either they're on the manager
	// or bus tab, or they're on a different workspace tab. Flash
	// immediately so they notice.
	for i := range m.items {
		item := &m.items[i]
		if item.tmuxSes == "" || item.status == statusRemote {
			continue
		}
		// Skip if already checked in workspace loop above
		if m.mode == viewWorkspace {
			tab := m.workspace.ActiveTab()
			if tab != nil {
				inView := false
				for _, s := range tab.SplitPane.Splits {
					if s.SessionName == item.tmuxSes {
						inView = true
						break
					}
				}
				if inView {
					continue
				}
			}
		}
		level := CheckAttention(&item.attention, itemWaiting(item), false)
		m.handleAttention(item, level)
	}

}

// updateDiffStats refreshes the "+N/-M" indicators by running git diff for
// every active repo. Each call spawns one subprocess per repo, so it runs on
// the slow health tick, NOT the 100ms capture tick — otherwise the subprocess
// flood blocks the update loop and input lags by seconds.
func (m *model) updateDiffStats() {
	for i := range m.items {
		item := &m.items[i]
		if item.status == statusClaude || item.status == statusShell {
			if diff, err := gitDiff(item.repo.Path); err == nil {
				added, removed := ui.ParseDiffStats(diff)
				if added > 0 || removed > 0 {
					item.diffStats = fmt.Sprintf("+%d/-%d", added, removed)
				} else {
					item.diffStats = ""
				}
			}
		} else {
			item.diffStats = ""
		}
	}
}

// focusRepoFromNotification brings hive forward and lands the user on the
// session the notification was about. Tabs are keyed by the same group key the
// notifier uses, so the repo key is the tab id.
func (m *model) focusRepoFromNotification(repoKey string) {
	go raiseHiveWindow()

	tab, ok := m.workspace.Tabs[repoKey]
	if !ok {
		// No tab open for it — put the cursor on the repo in the manager so
		// the user still lands somewhere useful.
		for i, idx := range m.displayOrder {
			if repoGroupKey(m.items[idx].repo) == repoKey {
				m.cursor = i
				m.mode = viewManager
				return
			}
		}
		return
	}

	m.workspace.TabBar.FocusByID(repoKey)
	m.mode = viewWorkspace
	// Arriving by click is still arriving: stop the tab flashing and retire
	// the notification, the same as walking to the tab by hand would.
	m.clearNotificationForActiveTab()

	// Prefer the split that is actually waiting, so a repo running several
	// sessions doesn't land the user on an idle one.
	for i := range m.items {
		item := &m.items[i]
		if repoGroupKey(item.repo) != repoKey || !itemWaiting(item) {
			continue
		}
		for j, split := range tab.SplitPane.Splits {
			if split.SessionName == item.tmuxSes {
				tab.SplitPane.SetFocus(j)
				break
			}
		}
		break
	}

	m.acknowledgeTab(repoKey)
}

// waitingSummary describes every session currently waiting under one repo, so
// a repo running several splits produces a single notification naming them all
// rather than one popup per split.
func (m *model) waitingSummary(key string) (title, message string) {
	var labels []string
	short := key
	for i := range m.items {
		item := &m.items[i]
		if item.repo.DirName == key {
			short = item.repo.Short
		}
		if repoGroupKey(item.repo) != key || !itemWaiting(item) {
			continue
		}
		if item.repo.IsWorktree {
			labels = append(labels, "wt:"+item.repo.WorktreeBranch)
		} else {
			labels = append(labels, item.repo.Short)
		}
	}

	title = "Hive: " + short
	switch len(labels) {
	case 0, 1:
		return title, "Claude is waiting for input"
	default:
		return title, fmt.Sprintf("%d sessions waiting — %s",
			len(labels), strings.Join(labels, ", "))
	}
}

// handleAttention fires the appropriate notification for the escalation level.
func (m *model) handleAttention(item *repoItem, level int) {
	label := item.repo.Short
	if item.repo.IsWorktree {
		label = "wt:" + item.repo.WorktreeBranch
	}

	switch level {
	case -1: // Was notified, user responded — clear flash
		m.workspace.TabBar.SetFlashing(tabKey(item.repo), false)
		return
	case 0:
		return
	case 1: // Tab flash — already set by the "completed" session event.
		// This case fires to gate escalation to levels 2/3 and log the wait;
		// the flash itself doesn't need refreshing.
		m.workspace.TabBar.SetFlashing(tabKey(item.repo), true)
		m.manager.NotifyLog.Add(label, "waiting", time.Now())
	case 2: // Desktop notification
		if m.cfg.Notifications.Desktop {
			key := repoGroupKey(item.repo)
			title, message := m.waitingSummary(key)
			go m.notifier.Notify(key, title, message)
		}
		if m.cfg.Notifications.Sound {
			go playSound(m.cfg.Notifications.SoundPath)
		}
	case 3: // External (telegram, ntfy, slack, webhook)
		title := "Hive: " + label
		message := "Claude has been waiting for input for 5+ minutes"
		if m.cfg.Notifications.NtfyTopic != "" {
			go sendNtfy(m.cfg.Notifications.NtfyTopic, title, message)
		}
		if m.cfg.Notifications.SlackWebhook != "" {
			go sendSlack(m.cfg.Notifications.SlackWebhook, title, message)
		}
		if m.cfg.Notifications.WebhookURL != "" {
			go sendWebhook(m.cfg.Notifications.WebhookURL, SessionEvent{
				Session: item.tmuxSes,
				Repo:    item.repo.DirName,
				Event:   "waiting",
			})
		}
	}
}

// closeSplit handles the smart cleanup flow for closing a workspace split.
func (m model) closeSplit(tab *ui.WorkspaceTab, split *ui.Split) (tea.Model, tea.Cmd) {
	m.resizeMode = false // dropping a split exits resize mode cleanly
	m.draggingDivider = -1
	m.clearDividerHover()
	if _, kept := loadLoops()[split.SessionName]; kept {
		if !m.removeLoopPane(tab.ID, tab.SplitPane.IndexOfSession(split.SessionName)) {
			m.err = fmt.Errorf("this loop is the tab's only pane; right-click the tab to stop it")
		} else if _, err := editLoop(split.SessionName, func(l *keptLoop) { l.Shown = false }); err != nil {
			m.err = err
		}
		return m, nil
	}

	// Find the item for this split
	var item *repoItem
	for i := range m.items {
		if m.items[i].tmuxSes == split.SessionName {
			item = &m.items[i]
			break
		}
	}

	// Non-worktree split: just kill and remove
	if item == nil || !item.repo.IsWorktree || m.sharesWorktree(*item) {
		m.doCloseSplit(tab, split, item, false)
		return m, nil
	}

	// Worktree split: check status
	ws := checkWorktreeStatus(item.repo)

	if !ws.exists {
		// Worktree already gone — just clean up the pane
		m.doCloseSplit(tab, split, item, false)
		return m, nil
	}

	if ws.hasUncommitted {
		// Uncommitted changes — ask user
		repo := item.repo
		m.confirmMsg = fmt.Sprintf("wt:%s has %s — commit & merge? (y=commit+merge, n=abandon)", ws.branch, ws.uncommittedDesc)
		m.confirmReturn = viewWorkspace
		m.confirmAction = func() {
			// Auto-commit
			exec.Command("git", "-C", repo.Path, "add", "-A").Run()
			exec.Command("git", "-C", repo.Path, "commit", "-m", "wip: auto-commit from hive cleanup").Run()
			// Merge and clean
			if err := mergeWorktree(repo); err != nil {
				m.err = err
			}
			removeWorktree(repo)
			m.doCloseSplit(tab, split, item, true)
		}
		m.mode = viewConfirm
		return m, nil
	}

	if ws.hasUnmerged {
		// Unmerged commits — auto-merge
		if err := mergeWorktree(item.repo); err != nil {
			m.err = err
			return m, nil
		}
	}

	// Clean: remove worktree and close
	removeWorktree(item.repo)
	m.doCloseSplit(tab, split, item, true)
	return m, nil
}

// doCloseSplit performs the actual split removal.
func (m *model) doCloseSplit(tab *ui.WorkspaceTab, split *ui.Split, item *repoItem, removeItem bool) {
	if split.SessionName != "" {
		TmuxKillSession(split.SessionName)
	}
	if item != nil {
		item.status = statusNone
		item.tmuxSes = ""
	}
	if removeItem && item != nil {
		for i := range m.items {
			if m.items[i].repo.DirName == item.repo.DirName {
				m.items = append(m.items[:i], m.items[i+1:]...)
				break
			}
		}
		m.filtered = m.allIndices()
	}
	tab.SplitPane.RemoveSplit(split.Label)
	if len(tab.SplitPane.Splits) == 0 {
		m.workspace.CloseTab(tab.ID)
		m.rebuildDisplayOrder()
		if len(m.workspace.Tabs) == 0 {
			m.mode = viewManager
			m.manager.Preview.Terminal.InvalidateResize()
		}
	}
}

// focusedTerminal returns the TerminalPane of the focused split, or nil.
func (m *model) focusedTerminal() *ui.TerminalPane {
	tab := m.workspace.ActiveTab()
	if tab == nil {
		return nil
	}
	split := tab.SplitPane.FocusedSplit()
	if split == nil {
		return nil
	}
	return split.Terminal
}

// isShellSession reports whether the named session is a plain shell. For
// shells, tmux's scrollback IS the real history, so hive's capture-based
// scroll is correct. For Claude (and other TUIs) the scrollback is just
// raw redraw frames — those scroll by forwarding the wheel to the app.
func (m *model) isShellSession(sesName string) bool {
	for i := range m.items {
		if m.items[i].tmuxSes == sesName {
			return m.items[i].status == statusShell
		}
	}
	return false
}

// wrapKeyHints lays hints out across as many lines as the width allows, so a
// narrow window hides none of them. Hints are measured by display width: they
// carry ANSI styling, and byte length overstates them badly enough to wrap
// lines that would have fit. A width of zero means the size isn't known yet,
// which is not a reason to put every hint on its own line.
func wrapKeyHints(keys []string, width int) string {
	const sep = "  "
	if len(keys) == 0 {
		return ""
	}
	if width <= 0 {
		return strings.Join(keys, sep)
	}

	var b strings.Builder
	line := 0
	for i, k := range keys {
		kw := lipgloss.Width(k)
		switch {
		case i == 0:
			line = kw
		case line+len(sep)+kw <= width:
			b.WriteString(sep)
			line += len(sep) + kw
		default:
			b.WriteString("\n")
			line = kw
		}
		b.WriteString(k)
	}
	return b.String()
}

// renderWorkspaceStatusBar renders the status bar for workspace view.
func (m model) renderWorkspaceStatusBar() string {
	tab := m.workspace.ActiveTab()

	if m.resizeMode {
		arrows := "←→"
		if tab != nil && tab.SplitPane.Orientation == ui.SplitHorizontal {
			arrows = "↑↓"
		}
		return ui.KeyStyle.Render(" RESIZE ") + " " +
			ui.WaitStyle.Render(arrows+" adjust · = equalize · Esc done")
	}

	tabCount := len(m.workspace.TabBar.Tabs)
	splitCount := 0
	if tab != nil {
		splitCount = len(tab.SplitPane.Splits)
	}

	// Find focused item for context
	var focusedItem *repoItem
	if tab != nil {
		if split := tab.SplitPane.FocusedSplit(); split != nil {
			for i := range m.items {
				if m.items[i].tmuxSes == split.SessionName {
					focusedItem = &m.items[i]
					break
				}
			}
		}
	}

	var status string

	if m.chord.Pending() {
		// Stage 2: chord is active — show available actions
		var keys []string
		keys = append(keys, ui.KeyStyle.Render("^Space")+" "+ui.WaitStyle.Render("…"))
		keys = append(keys, "q:back")
		if tabCount > 1 {
			keys = append(keys, "n:next", "p:prev", "1-9:jump")
		}
		if splitCount > 1 {
			if tab.SplitPane.Orientation == ui.SplitHorizontal {
				keys = append(keys, "↑↓:focus")
			} else {
				keys = append(keys, "←→:focus")
			}
		}
		keys = append(keys, "v:vsplit", "h:hsplit", "w:worktree", "g:/next")
		if focusedItem != nil && focusedItem.repo.IsWorktree {
			keys = append(keys, "x:merge+close")
		} else if splitCount > 1 {
			keys = append(keys, "x:close")
		}
		if splitCount > 1 {
			keys = append(keys, "o:orient", "s:resize")
		}
		keys = append(keys, "f:fullscreen", "t:drawer", "c:canned", "u:restart", "r:refresh", "z:save")
		status = wrapKeyHints(keys, m.width)
	} else {
		// Stage 1: normal — show hint to start chord
		var parts []string
		parts = append(parts, ui.KeyStyle.Render("^Space")+" for commands")
		if term := m.focusedTerminal(); term != nil && term.IsScrolledUp() {
			parts = append(parts, ui.WaitStyle.Render("SCROLL"))
		}
		// Show focused session info
		if focusedItem != nil {
			label := focusedItem.repo.Short
			if focusedItem.repo.IsWorktree {
				label = "wt:" + focusedItem.repo.WorktreeBranch
			}
			parts = append(parts, ui.ValStyle.Render(label))
		}
		status = wrapKeyHints(parts, m.width)
	}

	if m.err != nil {
		status += "  " + ui.DeadStyle.Render(errOneLine(m.err, m.width))
	}
	return ui.StatusBarStyle.Render(status)
}

// handleBusKey processes input when the bus tab is active. The compose
// textinput is always focused for typing; Enter submits. Scroll keys
// (up/down/pgup/pgdn/home/end) manipulate the viewport without
// disturbing compose text. Ctrl-space chord still switches tabs.
func (m model) handleBusKey(msg tea.KeyPressMsg, keystroke, key string) (tea.Model, tea.Cmd) {
	// Chord passthrough for tab switching
	if m.chord.Pending() {
		action, ok := m.chord.Complete(keystroke)
		if ok {
			return m.handleChordAction(action)
		}
		m.chord.Cancel()
		return m, nil
	}
	if keystroke == "ctrl+@" || keystroke == "ctrl+space" {
		m.chord.Start()
		return m, nil
	}

	switch key {
	case "esc", "escape":
		m.workspace.TabBar.SetActiveByID(ui.HomeTabID)
		m.syncModeFromActiveTab()
		m.busCompose.Blur()
		return m, nil
	case "enter":
		text := strings.TrimSpace(m.busCompose.Value())
		if text == "" || m.bus == nil {
			return m, nil
		}
		ann := bus.ParseCompose(text)
		if _, err := m.bus.Announce(ann); err != nil {
			m.err = err
		}
		m.busCompose.SetValue("")
		// Posting a new message re-engages tail mode so the user sees
		// their own post land.
		m.busViewTop = -1
		return m, nil
	case "up":
		m.busScrollBy(-1)
		return m, nil
	case "down":
		m.busScrollBy(1)
		return m, nil
	case "pgup":
		m.busScrollBy(-m.busPageSize())
		return m, nil
	case "pgdown":
		m.busScrollBy(m.busPageSize())
		return m, nil
	case "home":
		m.busViewTop = 0
		return m, nil
	case "end":
		m.busViewTop = -1 // re-enter tail mode
		return m, nil
	}

	// Everything else flows to the compose textinput
	if !m.busCompose.Focused() {
		m.busCompose.Focus()
	}
	var cmd tea.Cmd
	m.busCompose, cmd = m.busCompose.Update(msg)
	return m, cmd
}

// busPageSize returns the approximate visible row count of the bus
// viewport, used for pgup/pgdn scroll steps.
func (m *model) busPageSize() int {
	composeHeight := 4
	h := m.height - 1 /*tab bar*/ - composeHeight
	if h < 1 {
		h = 1
	}
	return h
}

// busScrollBy moves the viewport by delta lines. Positive = scroll down
// (toward newer messages); negative = scroll up (toward older). Entering
// negative territory from tail mode snaps the anchor to "current bottom
// minus one" so scroll-up starts from the visible content.
func (m *model) busScrollBy(delta int) {
	total := m.busLineCount
	page := m.busPageSize()

	// If in tail mode, anchor at the current visible bottom so an
	// upward scroll from tail actually moves.
	if m.busViewTop < 0 {
		if delta >= 0 {
			// scroll down from tail is a no-op
			return
		}
		m.busViewTop = max(0, total-page)
	}

	m.busViewTop += delta
	if m.busViewTop < 0 {
		m.busViewTop = 0
	}
	// If we've scrolled past the bottom, re-enter tail mode so new
	// messages keep flowing in automatically.
	if m.busViewTop >= total-page {
		m.busViewTop = -1
	}
}

func errOneLine(err error, width int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	if width > 4 {
		return truncateCells(line, width-4)
	}
	return line
}
