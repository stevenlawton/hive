package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stevenlawton/hive/ui"
)

const (
	wrapUpPrompt = "hive: this repo is being put to sleep. Wrap up now: finish the step you are on, " +
		"save your work (commit it on your branch if that is normal here), say in a line what is next, then stop."
	wrapUpSettle = 8 * time.Second
	heldOnYou    = "waiting on you"
)

type drainingSession struct {
	Name  string    `json:"name"`
	Asked time.Time `json:"asked,omitzero"`
	Held  string    `json:"held,omitempty"`
}

type sleepingRepo struct {
	Since    time.Time         `json:"since"`
	Closed   []SavedSession    `json:"closed,omitempty"`
	Draining []drainingSession `json:"draining,omitempty"`
}

type SleepStore struct {
	path string
}

func newSleepStore(dir string) *SleepStore {
	return &SleepStore{path: filepath.Join(dir, "sleeping.json")}
}

func openSleepStore() *SleepStore {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return newSleepStore(filepath.Join(home, ".config", "hive"))
}

func (s *SleepStore) Load() map[string]*sleepingRepo {
	repos := map[string]*sleepingRepo{}
	if s == nil {
		return repos
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return repos
	}
	if err := json.Unmarshal(data, &repos); err != nil {
		return map[string]*sleepingRepo{}
	}
	return repos
}

func (s *SleepStore) Save(repos map[string]*sleepingRepo) error {
	if s == nil {
		return fmt.Errorf("no home directory to record sleeping repos in")
	}
	data, err := json.MarshalIndent(repos, "", "  ")
	if err != nil {
		return err
	}
	return writeDurably(s.path, data)
}

func (s *SleepStore) asleep(saved SavedSession) bool {
	for _, repo := range s.Load() {
		for _, c := range repo.Closed {
			if c.ClaudeID != "" && saved.ClaudeID != "" {
				if c.ClaudeID == saved.ClaudeID {
					return true
				}
			} else if c.Name == saved.Name {
				return true
			}
		}
	}
	return false
}

func (s *SleepStore) sleepingRemote(dirName string) bool {
	rc := TmuxSessionName(dirName, true)
	for _, repo := range s.Load() {
		if slices.ContainsFunc(repo.Closed, func(c SavedSession) bool { return c.Name == rc }) {
			return true
		}
	}
	return false
}

func sessionsOfRepo(st SavedState, repos []Repo, target string, leave map[string]bool) []SavedSession {
	var out []SavedSession
	for _, s := range st.Sessions {
		if !strings.HasPrefix(s.Name, "hive-") || strings.HasPrefix(s.Name, "hive-tg-") || leave[s.Name] {
			continue
		}
		repo, ok := repoForDir(repos, s.Cwd)
		if ok && parentRepo(repos, repo).DirName == target {
			out = append(out, s)
		}
	}
	return out
}

type sessionState struct {
	live    bool
	claude  bool
	status  string
	waiting string
	changed time.Time
}

type drainStep int

const (
	drainWait drainStep = iota
	drainAsk
	drainClose
	drainGone
)

func nextDrainStep(d drainingSession, kind string, s sessionState, now time.Time) (drainStep, string) {
	switch {
	case !s.live:
		return drainGone, ""
	case kind != kindClaude:
		return drainClose, ""
	case !s.claude:
		return drainWait, "claude is not ready"
	case s.waiting != "":
		return drainWait, heldOnYou
	case s.status == "idle":
		if d.Asked.IsZero() || (s.changed.After(d.Asked) && now.Sub(s.changed) >= wrapUpSettle) {
			return drainClose, ""
		}
		return drainWait, ""
	case d.Asked.IsZero():
		return drainAsk, ""
	}
	return drainWait, ""
}

type sleepOps struct {
	current func() (SavedState, error)
	state   func(name string) sessionState
	ask     func(name string)
	kill    func(name string) error
}

func drainRepo(store *SleepStore, repo string, ops sleepOps, now time.Time) ([]string, error) {
	all := store.Load()
	entry := all[repo]
	if entry == nil || len(entry.Draining) == 0 {
		return nil, nil
	}
	st, err := ops.current()
	if err != nil {
		return nil, err
	}
	records := map[string]SavedSession{}
	for _, s := range st.Sessions {
		records[s.Name] = s
	}
	var closed []string
	var left []drainingSession
	draining := entry.Draining
	for i, d := range draining {
		record, known := records[d.Name]
		state := ops.state(d.Name)
		step, held := nextDrainStep(d, record.Kind, state, now)
		d.Held = held
		switch {
		case step == drainGone || !known:
			if state.live {
				left = append(left, d)
			}
		case step == drainAsk:
			ops.ask(d.Name)
			d.Asked = now
			left = append(left, d)
		case step == drainClose:
			entry.Closed = append(entry.Closed, record)
			entry.Draining = append(slices.Clone(left), draining[i+1:]...)
			if err := store.Save(all); err != nil {
				return closed, err
			}
			if err := ops.kill(d.Name); err != nil {
				entry.Closed = entry.Closed[:len(entry.Closed)-1]
				d.Held = err.Error()
				left = append(left, d)
				continue
			}
			closed = append(closed, d.Name)
		default:
			left = append(left, d)
		}
	}
	entry.Draining = left
	if len(entry.Closed) == 0 && len(entry.Draining) == 0 {
		delete(all, repo)
	}
	return closed, store.Save(all)
}

func sleeperID(s SavedSession) string { return cmp.Or(s.ClaudeID, s.Name) }

func wakeRepo(store *SleepStore, repo string, has func(string) bool, start func(SavedSession) error) (int, error) {
	return wakeSessions(store, repo, "", has, start)
}

func wakeSessions(store *SleepStore, repo, only string, has func(string) bool, start func(SavedSession) error) (int, error) {
	all := store.Load()
	entry := all[repo]
	if entry == nil {
		return 0, nil
	}
	var closed, stay []SavedSession
	for _, s := range entry.Closed {
		if only == "" || sleeperID(s) == only {
			closed = append(closed, s)
		} else {
			stay = append(stay, s)
		}
	}
	if only == "" {
		entry.Draining = nil
	}
	entry.Closed = stay
	var failed []string
	woken := 0
	for i, s := range closed {
		wanted := s
		base, _, extra := splitExtraKey(s.Name)
		if !extra {
			base = s.Name
		}
		for n := 2; has(wanted.Name); n++ {
			wanted.Name = fmt.Sprintf("%s%s%d", base, extraSessionSep, n)
		}
		kept := entry.Closed
		entry.Closed = append(slices.Clone(kept), closed[i:]...)
		if err := store.Save(all); err != nil {
			return woken, err
		}
		entry.Closed = kept
		if err := start(wanted); err != nil {
			entry.Closed = append(entry.Closed, s)
			failed = append(failed, fmt.Sprintf("%s: %v", s.Name, err))
			continue
		}
		woken++
	}
	if len(entry.Closed) == 0 && len(entry.Draining) == 0 {
		delete(all, repo)
	}
	if err := store.Save(all); err != nil {
		return woken, err
	}
	if len(failed) > 0 {
		return woken, fmt.Errorf("still asleep: %s", strings.Join(failed, "; "))
	}
	return woken, nil
}

func liveSessionState(name string) sessionState {
	if !TmuxHasSession(name) {
		return sessionState{}
	}
	s := sessionState{live: true}
	if meta, ok := findClaudeUnder(panePIDs()[name], sessionsDir()); ok {
		s.claude, s.status, s.waiting = true, meta.Status, meta.WaitingFor
		s.changed = time.UnixMilli(meta.StatusUpdatedAt)
	}
	return s
}

func (m *model) sleepOps() sleepOps { return tmuxSleepOps(m.state) }

func (m *model) botDrivenSessions() map[string]bool {
	out := map[string]bool{}
	for _, item := range m.items {
		if item.isTGSession && item.bridgeEntry != nil {
			out[item.tmuxSes] = true
		}
	}
	return out
}

type sleepConfirmedMsg struct{ repo string }

func (m *model) toggleSleep() tea.Cmd {
	item := m.selectedItem()
	if item == nil || m.sleeping == nil {
		return nil
	}
	repo := repoGroupKey(item.repo)
	if m.sleeping.Load()[repo] != nil {
		m.wake(repo)
		return nil
	}
	targets, err := m.sleepTargets(repo)
	if err != nil {
		m.err = err
		return nil
	}
	if len(targets) == 0 {
		m.err = fmt.Errorf("nothing running in %s to sleep", repo)
		return nil
	}
	m.confirmMsg = sleepSummary(repo, targets, liveSessionState)
	m.confirmAction = nil
	m.confirmCmd = func() tea.Msg { return sleepConfirmedMsg{repo} }
	m.mode = viewConfirm
	return nil
}

func (m *model) sleepTargets(repo string) ([]SavedSession, error) {
	st, err := collectState(m.state)
	if err != nil {
		return nil, err
	}
	return sessionsOfRepo(st, listedRepos(m.cfg), repo, m.botDrivenSessions()), nil
}

func sleepSummary(repo string, targets []SavedSession, state func(string) sessionState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Sleep %s?\n\n", repo)
	for _, t := range targets {
		note := ""
		if t.Kind == kindClaude {
			switch s := state(t.Name); {
			case s.waiting != "":
				note = "  (waiting on you: stays open until answered)"
			case s.status != "idle":
				note = "  (busy: asked to wrap up first)"
			}
		}
		fmt.Fprintf(&b, "  %s  %s%s\n", strings.TrimPrefix(t.Name, "hive-"), t.Kind, note)
	}
	b.WriteString("\n(y/n)")
	return b.String()
}

func (m *model) beginSleep(repo string) {
	targets, err := m.sleepTargets(repo)
	if err != nil {
		m.err = err
		return
	}
	if err := queueSleep(m.sleeping, repo, targets); err != nil {
		m.err = err
		return
	}
	m.advanceSleep()
}

func (m *model) advanceSleep() {
	closed, err := drainSleepers(m.sleeping, m.sleepOps())
	if err != nil {
		m.err = err
	}
	m.forgetSessions(closed)
	m.refreshAsleep()
}

func (m *model) refreshAsleep() {
	m.asleep = m.sleeping.Load()
	m.rebuildDisplayOrder()
	m.cursor = min(m.cursor, max(0, len(m.displayOrder)-1))
}

func (m *model) forgetSessions(names []string) {
	if len(names) == 0 {
		return
	}
	for i := range m.items {
		item := &m.items[i]
		rc := TmuxSessionName(item.repo.DirName, true)
		if slices.Contains(names, item.tmuxSes) || (item.status == statusRemote && slices.Contains(names, rc)) {
			item.status, item.tmuxSes, item.title, item.richStatus = statusNone, "", "", nil
			delete(m.alerts, item.repo.DirName)
		}
	}
	for id, tab := range m.workspace.Tabs {
		focused := ""
		if split := tab.SplitPane.FocusedSplit(); split != nil {
			focused = split.SessionName
		}
		for _, split := range slices.Clone(tab.SplitPane.Splits) {
			if slices.Contains(names, split.SessionName) {
				tab.SplitPane.RemoveSplit(split.Label)
			}
		}
		if at := tab.SplitPane.IndexOfSession(focused); at >= 0 {
			tab.SplitPane.FocusIdx = at
		}
		if len(tab.SplitPane.Splits) == 0 {
			m.workspace.CloseTab(id)
		}
	}
	if sessions, err := TmuxListSessions(); err == nil {
		m.syncExtraItems(sessions)
	}
	m.filtered = m.allIndices()
}

func (m *model) wake(repo string) {
	running := resumer{sessionDir: sessionsDir(), procDir: "/proc"}.running
	sleepMu.Lock()
	_, err := wakeRepo(m.sleeping, repo, TmuxHasSession, func(s SavedSession) error {
		return startSaved(m.cfg, s, running)
	})
	sleepMu.Unlock()
	m.reconnectSessions()
	m.workspace.TabBar.SetActiveByID(ui.HomeTabID)
	m.refreshAsleep()
	if err != nil {
		m.err = err
	}
}

func (m *model) wakeSelected() bool {
	item := m.selectedItem()
	if item == nil || item.status != statusNone || m.sleeping == nil {
		return false
	}
	entry := m.sleeping.Load()[repoGroupKey(item.repo)]
	if entry == nil || len(entry.Closed) == 0 {
		return false
	}
	m.wake(repoGroupKey(item.repo))
	return true
}

func sleepBadge(entry *sleepingRepo) string {
	if entry == nil {
		return ""
	}
	if len(entry.Draining) == 0 {
		return fmt.Sprintf("💤 %d asleep", len(entry.Closed))
	}
	held := 0
	for _, d := range entry.Draining {
		if d.Held == heldOnYou {
			held++
		}
	}
	badge := fmt.Sprintf("💤 wrapping up %d", len(entry.Draining))
	if held > 0 {
		badge += fmt.Sprintf(", %d needs you", held)
	}
	return badge
}
