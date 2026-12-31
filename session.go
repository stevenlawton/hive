package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// claudeCodeEnvVars are variables the parent claude CLI injects into the
// environment of subprocesses it spawns. Left in place, they make a
// hive-launched session behave as a nested child session.
var claudeCodeEnvVars = []string{
	"CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_CODE_ENTRYPOINT",
	"CLAUDE_CODE_SESSION_ID",
	"CLAUDE_CODE_EXECPATH",
}

// claudeCommand builds a claude launch string with inherited Claude Code
// session env vars stripped at the shell, so hive-spawned sessions are
// top-level regardless of what the tmux pane inherited.
func claudeCommand(args string) string {
	if args == "remote-control" {
		return localClaudeCommand(args)
	}
	return localClaudeCommand(args) + " --remote-control"
}

func localClaudeCommand(args string) string {
	var b strings.Builder
	b.WriteString("env")
	for _, v := range claudeCodeEnvVars {
		b.WriteString(" -u ")
		b.WriteString(v)
	}
	b.WriteString(" claude")
	if args != "" {
		b.WriteString(" ")
		b.WriteString(args)
	}
	if args == "remote-control" {
		b.WriteString(" --permission-mode auto")
		if path := rcSettingsFile(); path != "" {
			b.WriteString(" --settings ")
			b.WriteString(shellQuote(path))
		}
	} else {
		b.WriteString(" --advisor opus --model sonnet")
	}
	return b.String()
}

func remoteCommand(dir string) string {
	spawn := "same-dir"
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		spawn = "worktree"
	}
	return claudeCommand("remote-control") + " --spawn=" + spawn
}

const rcSettingsJSON = `{"model":"sonnet","advisorModel":"opus"}` + "\n"

// rcSettingsFile writes the settings that `claude remote-control` hands to the
// sessions it spawns, since that subcommand takes no --model or --advisor.
// It returns "" when the file cannot be written.
func rcSettingsFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := home + "/.config/hive"
	path := dir + "/rc-settings.json"
	if cur, err := os.ReadFile(path); err == nil && string(cur) == rcSettingsJSON {
		return path
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	if err := os.WriteFile(path, []byte(rcSettingsJSON), 0o644); err != nil {
		return ""
	}
	return path
}

// PruneZombieSessions kills tmux sessions whose working directory no
// longer exists on disk. Covers two categories:
//
//  1. hive-* sessions (excluding remote): worktree sessions left behind
//     after the worktree was deleted.
//  2. Numbered sessions: old Claude Code sessions spawned by the
//     TGClaudeBridge or manually, never cleaned up. These have purely
//     numeric names like "57", "101", "134".
//
// Legacy `kl-*` sessions and user-named sessions are untouched. Remote
// sessions (hive-rc-*) are untouched because they don't necessarily
// have a meaningful cwd on this machine.
//
// Returns the names of sessions that were killed.
func PruneZombieSessions(sessions []TmuxSession) []string {
	// Also prune numbered sessions that aren't in the ParseTmuxSessions
	// output (since ParseTmuxSessions only returns hive-*/kl-* sessions).
	// We need to check the raw tmux session list for those.
	allNames, _ := tmuxOutput(tmuxListSessionsArgs()...)
	numberedSessions := parseNumberedSessions(allNames)

	var killed []string
	// Prune hive-* zombies
	for _, s := range sessions {
		if s.IsRemote {
			continue
		}
		if !strings.HasPrefix(s.Name, tmuxPrefix) {
			continue
		}
		cwd, err := TmuxSessionCwd(s.Name)
		if err != nil || !isZombieCwd(cwd) {
			continue
		}
		if err := TmuxKillSession(s.Name); err != nil {
			continue
		}
		killed = append(killed, s.Name)
	}
	// Prune numbered sessions: zombies (deleted cwd) always, and stale
	// sessions (valid cwd but no active Claude process) too — these are
	// old bridge-spawned sessions with an idle shell sitting at a prompt.
	for _, name := range numberedSessions {
		cwd, err := TmuxSessionCwd(name)
		if err != nil {
			continue
		}
		shouldKill := isZombieCwd(cwd) || !sessionHasClaude(name)
		if !shouldKill {
			continue
		}
		if err := TmuxKillSession(name); err != nil {
			continue
		}
		killed = append(killed, name)
	}
	return killed
}

// sessionHasClaude checks if a tmux session has a `claude` process
// running in it (direct child of the pane's shell).
func sessionHasClaude(sessionName string) bool {
	pid, err := tmuxOutput("list-panes", "-t", tmuxPaneTarget(sessionName), "-F", "#{pane_pid}")
	if err != nil {
		return false
	}
	pid = strings.TrimSpace(pid)
	out, err := exec.Command("pgrep", "-P", pid, "-a").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "claude")
}

// parseNumberedSessions extracts purely-numeric session names from tmux
// list-sessions output (e.g. "57", "101", "134"). These are typically
// old Claude Code sessions spawned by the bridge.
func parseNumberedSessions(output string) []string {
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		name := strings.SplitN(line, ":", 2)[0]
		// Check if the name is purely numeric
		isNumeric := true
		for _, c := range name {
			if c < '0' || c > '9' {
				isNumeric = false
				break
			}
		}
		if isNumeric && name != "" {
			names = append(names, name)
		}
	}
	return names
}

// isZombieCwd returns true if the given path indicates a deleted working
// directory. Linux marks a deleted cwd with " (deleted)" in /proc/<pid>/cwd;
// we also treat a genuinely-not-found path as zombie.
func isZombieCwd(cwd string) bool {
	if strings.HasSuffix(cwd, " (deleted)") {
		return true
	}
	if _, err := os.Stat(cwd); errors.Is(err, os.ErrNotExist) {
		return true
	}
	return false
}

func MapSessionsToItems(items []repoItem, sessions []TmuxSession) {
	sessionMap := make(map[string][]TmuxSession)
	for _, s := range sessions {
		sessionMap[s.RepoKey] = append(sessionMap[s.RepoKey], s)
	}

	for i := range items {
		dirName := sanitizeSessionName(items[i].repo.DirName)
		sess, ok := sessionMap[dirName]
		if !ok {
			items[i].status = statusNone
			items[i].tmuxSes = ""
			continue
		}

		// Pick the best interactive and best remote session names.
		// Preference order for interactive: first non-legacy (hive-) match,
		// then fall back to legacy (kl-) match. Same for remote.
		var interactiveName, remoteName string
		var hasLegacyInteractive, hasLegacyRemote bool
		for _, s := range sess {
			legacy := strings.HasPrefix(s.Name, legacyPrefix) ||
				strings.HasPrefix(s.Name, legacyRemotePrefix) ||
				strings.HasPrefix(s.Name, legacyScratchPfx)
			if s.IsRemote {
				if remoteName == "" || (hasLegacyRemote && !legacy) {
					remoteName = s.Name
					hasLegacyRemote = legacy
				}
			} else {
				if interactiveName == "" || (hasLegacyInteractive && !legacy) {
					interactiveName = s.Name
					hasLegacyInteractive = legacy
				}
			}
		}

		// Status: interactive wins. A remote helper running alongside an
		// interactive session doesn't downgrade the repo to statusRemote —
		// we still want a workspace tab for the interactive pane.
		switch {
		case interactiveName != "":
			items[i].tmuxSes = interactiveName
			items[i].status = statusClaude
		case remoteName != "":
			items[i].tmuxSes = remoteName
			items[i].status = statusRemote
		default:
			items[i].status = statusNone
			items[i].tmuxSes = ""
		}
	}
}

func (m *model) openSelected(withClaude bool) tea.Cmd {
	item := m.selectedItem()
	if item == nil || item.repo.IsCollection {
		return nil
	}
	// Synthetic TG rows split into two cases:
	//   - bridge-driven (bridgeEntry != nil): bot is still driving, Enter
	//     should have already been consumed by promptTelegramPickup. If we
	//     land here on one, it's a no-op (e.g. shift+enter).
	//   - pickup-driven (bridgeEntry == nil, tmuxSes == hive-tg-<dir>):
	//     conversation is already running on the desktop side, Enter just
	//     switches to that tab like any other live session.
	if item.isTGSession {
		if item.bridgeEntry == nil && item.tmuxSes != "" {
			m.openAsTab(item.repo, item.tmuxSes)
		}
		return nil
	}

	if item.repo.IsConnector {
		m.openConnector(item)
		return nil
	}

	repo := item.repo
	sessionName := TmuxSessionName(repo.DirName, false)

	if TmuxHasSession(sessionName) {
		m.clearFlash(item)
		m.openAsTab(repo, sessionName)
		return nil
	}

	if err := TmuxNewSession(sessionName, repo.Path); err != nil {
		m.err = err
		return nil
	}

	if withClaude {
		args := ""
		if repo.Yolo {
			args = "--permission-mode bypassPermissions"
		}
		TmuxSendKeys(sessionName, claudeCommand(args))
		item.status = statusClaude
	} else {
		item.status = statusShell
	}
	item.tmuxSes = sessionName
	m.rebuildDisplayOrder()

	m.openAsTab(repo, sessionName)
	return nil
}

// openAsTab opens a repo in the workspace. Worktrees become splits on parent tab.
// Picked-up TG sessions get a distinct tab id ("<dir>:tg") so they live as
// their own workspace tab alongside any existing interactive tab for the repo —
// preserves the "no killing sessions, both visible" model.
func (m *model) openAsTab(repo Repo, sessionName string) {
	if repo.ExtraOf != "" {
		m.placeExtra(repo, sessionName)
		m.workspace.TabBar.FocusByID(repo.ExtraOf)
		panes := m.workspace.Tabs[repo.ExtraOf].SplitPane
		panes.SetFocus(panes.IndexOfSession(sessionName))
		m.mode = viewWorkspace
		return
	}
	if repo.IsWorktree && repo.Parent != "" {
		// Check if parent tab already exists (e.g. from reconnect)
		if tab, exists := m.workspace.Tabs[repo.Parent]; exists {
			m.workspace.TabBar.FocusByID(repo.Parent)
			idx := tab.SplitPane.IndexOfSession(sessionName)
			if idx < 0 {
				tab.SplitPane.AddSplit("wt:"+repo.WorktreeBranch, sessionName)
				idx = len(tab.SplitPane.Splits) - 1
			}
			tab.SplitPane.SetFocus(idx)
			m.mode = viewWorkspace
			return
		}
		// Find parent's session and create parent tab
		for _, it := range m.items {
			if it.repo.DirName == repo.Parent && it.tmuxSes != "" {
				m.workspace.OpenTab(repo.Parent, it.repo.Short, it.tmuxSes, "main")
				m.workspace.AddSplitToActive("wt:"+repo.WorktreeBranch, sessionName)
				m.mode = viewWorkspace
				return
			}
		}
	}
	// Picked-up TG session: its own tab keyed by repo+":tg".
	if strings.HasPrefix(sessionName, tmuxPickupPrefix) {
		tabID := repo.DirName + ":tg"
		if _, exists := m.workspace.Tabs[tabID]; exists {
			m.workspace.TabBar.FocusByID(tabID)
			m.mode = viewWorkspace
			return
		}
		m.workspace.OpenTab(tabID, repo.Short+":TG", sessionName, "main")
		m.mode = viewWorkspace
		return
	}
	// Check if a tab already exists for this repo
	if _, exists := m.workspace.Tabs[repo.DirName]; exists {
		m.workspace.TabBar.FocusByID(repo.DirName)
		m.mode = viewWorkspace
		return
	}
	m.workspace.OpenTab(repo.DirName, repo.Short, sessionName, "main")
	m.mode = viewWorkspace
}

func (m *model) toggleRemote() tea.Cmd {
	item := m.selectedItem()
	if item == nil || item.isTGSession || item.isExtraSession {
		return nil
	}
	if item.repo.IsConnector {
		m.refuseConnector("run as a remote session")
		return nil
	}

	repo := item.repo
	rcName := TmuxSessionName(repo.DirName, true)

	if TmuxHasSession(rcName) {
		// Remote is already running
	} else {
		// Start remote session
		if err := TmuxNewSessionWithCmd(rcName, repo.Path, remoteCommand(repo.Path)); err != nil {
			m.err = err
			return nil
		}
		if item.status == statusNone {
			item.status = statusRemote
		}
	}

	m.rebuildDisplayOrder()
	return nil
}

// startConfiguredRemotes auto-starts remote sessions for repos with remote: true
func (m *model) startConfiguredRemotes() {
	for i := range m.items {
		item := &m.items[i]
		if !item.repo.Remote {
			continue
		}
		rcName := TmuxSessionName(item.repo.DirName, true)
		if TmuxHasSession(rcName) || openSleepStore().sleepingRemote(item.repo.DirName) {
			continue
		}
		if err := TmuxNewSessionWithCmd(rcName, item.repo.Path, remoteCommand(item.repo.Path)); err != nil {
			continue
		}
		if item.status == statusNone {
			item.status = statusRemote
		}
	}
}

func (m *model) toggleRemoteFlag() {
	m.pullRemoteFlags()
	item := m.selectedItem()
	if item == nil || item.repo.IsScratch || item.repo.IsConnector || item.isTGSession || item.isExtraSession {
		return
	}

	item.repo.Remote = !item.repo.Remote

	// Update config and save
	ws := m.cfg.Workspaces[item.repo.DirName]
	ws.Remote = item.repo.Remote
	if ws.Name == "" {
		ws.Name = item.repo.Name
	}
	m.cfg.Workspaces[item.repo.DirName] = ws
	SaveConfig(m.cfgPath, m.cfg)

	// If just enabled, start the remote session
	if item.repo.Remote {
		rcName := TmuxSessionName(item.repo.DirName, true)
		if !TmuxHasSession(rcName) {
			TmuxNewSessionWithCmd(rcName, item.repo.Path, remoteCommand(item.repo.Path))
			if item.status == statusNone {
				item.status = statusRemote
			}
		}
	}

	m.rebuildDisplayOrder()
}

func (m *model) toggleFavouriteFlag() {
	m.pullRemoteFlags()
	item := m.selectedItem()
	if item == nil || item.repo.IsScratch || item.repo.IsConnector || item.isTGSession || item.isExtraSession {
		return
	}

	item.repo.Favourite = !item.repo.Favourite

	ws := m.cfg.Workspaces[item.repo.DirName]
	ws.Favourite = item.repo.Favourite
	if ws.Name == "" {
		ws.Name = item.repo.Name
	}
	m.cfg.Workspaces[item.repo.DirName] = ws
	SaveConfig(m.cfgPath, m.cfg)
	m.rebuildDisplayOrder()
}

func (m *model) toggleYoloFlag() {
	m.pullRemoteFlags()
	item := m.selectedItem()
	if item == nil || item.repo.IsScratch || item.repo.IsConnector || item.isTGSession || item.isExtraSession {
		return
	}

	item.repo.Yolo = !item.repo.Yolo

	ws := m.cfg.Workspaces[item.repo.DirName]
	ws.Yolo = item.repo.Yolo
	if ws.Name == "" {
		ws.Name = item.repo.Name
	}
	m.cfg.Workspaces[item.repo.DirName] = ws
	SaveConfig(m.cfgPath, m.cfg)
}

func (m *model) focusSelectedTab() tea.Cmd {
	return nil
}

// itemWaiting reports whether claude is currently waiting for user input on
// the given item, derived from the session-event-driven richStatus (set by
// the JSONL watcher: "completed" = waiting, "running" = working).
func itemWaiting(item *repoItem) bool {
	return item.richStatus != nil && item.richStatus.Status == "completed"
}

// clearFlash clears any flash state for the item.
func (m *model) clearFlash(item *repoItem) {
	m.workspace.TabBar.SetFlashing(tabKey(item.repo), false)
}

// resetWaitState clears the flash and the attention-escalation counter.
// Called on "started"/"tool" session events: claude is doing new work, so
// any prior wait is over and the next "completed" should flash and
// escalate fresh.
func (m *model) resetWaitState(item *repoItem) {
	m.workspace.TabBar.SetFlashing(tabKey(item.repo), false)
	item.attention = AttentionState{}
}

// acknowledgeTab marks a tab as seen: clears the visual flash and locks the
// attention escalation counter so the still-waiting cycle won't re-flash via
// handleAttention level 1. The lock resets when the next session event
// ("started"/"tool") fires, marking the start of a fresh wait cycle.
func (m *model) acknowledgeTab(id string) {
	m.workspace.TabBar.SetFlashing(id, false)
	for i := range m.items {
		if m.items[i].repo.DirName != id {
			continue
		}
		// Saturate the escalation counter so CheckAttention's
		// state.Notified < level guard suppresses every level.
		m.items[i].attention.Notified = len(AttentionThresholdsHidden)
		return
	}
}

func (m *model) killSelected() tea.Cmd {
	item := m.selectedItem()
	if item == nil || item.status == statusNone {
		return nil
	}

	// Synthetic TG rows split into two cases:
	//   - bridge-driven (bridgeEntry != nil): bot is driving in hive-rc-*.
	//     We don't unilaterally kill the bot's pane.
	//   - pickup-driven (bridgeEntry == nil, tmuxSes is hive-tg-*): the
	//     desktop owns this tmux session, killing it is fine.
	if item.isTGSession {
		if item.bridgeEntry != nil {
			return nil
		}
		if item.tmuxSes != "" && TmuxHasSession(item.tmuxSes) {
			TmuxKillSession(item.tmuxSes)
		}
		return nil
	}

	// Worktrees have their own kill logic (close split, keep worktree on disk)
	if item.repo.IsWorktree {
		return m.killWorktreeSession()
	}

	repo := item.repo

	interactiveName := TmuxSessionName(repo.DirName, false)
	if TmuxHasSession(interactiveName) {
		TmuxKillSession(interactiveName)
	}

	rcName := TmuxSessionName(repo.DirName, true)
	if TmuxHasSession(rcName) {
		TmuxKillSession(rcName)
	}

	item.status = statusNone
	item.tmuxSes = ""
	item.title = ""
	delete(m.alerts, repo.DirName)
	m.rebuildDisplayOrder()

	return nil
}

func (m *model) detachSelected() tea.Cmd {
	return nil
}

func (m *model) reconnectSessions() {
	sessions, err := TmuxListSessions()
	if err != nil || len(sessions) == 0 {
		return
	}

	// Prune zombie sessions (hive-* sessions whose cwd has been deleted,
	// e.g. worktree sessions left over after the worktree was removed).
	// Re-list after pruning so downstream mapping works against the
	// current set.
	if killed := PruneZombieSessions(sessions); len(killed) > 0 {
		fmt.Fprintf(os.Stderr, "hive: pruned %d zombie session(s): %s\n",
			len(killed), strings.Join(killed, ", "))
		sessions, err = TmuxListSessions()
		if err != nil || len(sessions) == 0 {
			return
		}
	}

	m.discoverNewWorktrees(sessions)
	m.syncExtraItems(sessions)
	m.filtered = m.allIndices()
	MapSessionsToItems(m.items, sessions)
	m.rebuildWorkspaceTabs()

	// Auto-start configured remote sessions
	m.startConfiguredRemotes()
	m.hideLoopPanes()
	m.rebuildDisplayOrder()
}

// rebuildWorkspaceTabs maps the current items onto workspace tabs: parents
// first, then worktrees as splits on their parent's tab. It runs on every
// reconnect, so it must be idempotent — a detach fires reconnectMsg, and
// re-adding splits that are already on the tab would duplicate every pane.
func (m *model) rebuildWorkspaceTabs() {
	// Include remote-only sessions (statusRemote) so TGClaudeBridge
	// "pickup" sessions get tabs and the user can take them over.
	for _, item := range m.items {
		if item.tmuxSes == "" || item.repo.IsWorktree || item.isExtraSession {
			continue
		}
		m.workspace.OpenTab(item.repo.DirName, item.repo.Short, item.tmuxSes, "main")
	}
	for _, item := range m.items {
		if item.tmuxSes == "" || !item.repo.IsWorktree {
			continue
		}
		if item.repo.Parent == "" {
			continue
		}
		// Ensure parent tab exists — create it from the first worktree if parent has no session
		if _, exists := m.workspace.Tabs[item.repo.Parent]; !exists {
			// Find parent for label
			parentLabel := item.repo.Parent
			for _, p := range m.items {
				if p.repo.DirName == item.repo.Parent {
					parentLabel = p.repo.Short
					if p.tmuxSes != "" {
						// Parent has a session — use it as the primary split
						m.workspace.OpenTab(p.repo.DirName, p.repo.Short, p.tmuxSes, "main")
					}
					break
				}
			}
			// If parent tab still doesn't exist, create it with this worktree as primary
			if _, exists := m.workspace.Tabs[item.repo.Parent]; !exists {
				m.workspace.OpenTab(item.repo.Parent, parentLabel, item.tmuxSes, "wt:"+item.repo.WorktreeBranch)
				continue // this worktree is already the primary split
			}
		}
		m.workspace.TabBar.FocusByID(item.repo.Parent)
		if tab, ok := m.workspace.Tabs[item.repo.Parent]; ok && tab.SplitPane.IndexOfSession(item.tmuxSes) < 0 {
			m.workspace.AddSplitToActive("wt:"+item.repo.WorktreeBranch, item.tmuxSes)
		}

		// Restore persisted orientation. Looked up by parent DirName rather
		// than session, so it still resolves from layout.json when the
		// parent has no live tmux session of its own.
		if tab, tabOK := m.workspace.Tabs[item.repo.Parent]; tabOK {
			parentSes := ""
			for _, p := range m.items {
				if p.repo.DirName == item.repo.Parent {
					parentSes = p.tmuxSes
					break
				}
			}
			if orient, found := m.orientationFor(item.repo.Parent, parentSes); found {
				tab.SplitPane.Orientation = orient
			}
		}
	}
	for _, item := range m.items {
		if item.isExtraSession && item.tmuxSes != "" {
			m.placeExtra(item.repo, item.tmuxSes)
		}
	}
}
