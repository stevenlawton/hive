package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type liveHiveLoop struct {
	Start  string    `json:"start"`
	WakeAt time.Time `json:"wakeAt,omitzero"`
	GaveUp string    `json:"gaveUp,omitempty"`
}

type liveTab struct {
	ID       string     `json:"id"`
	Active   bool       `json:"active"`
	Panes    []livePane `json:"panes"`
	Board    *liveBoard `json:"board,omitempty"`
	Remote   bool       `json:"remote"`
	repoPath string
}

type liveBoard struct {
	Open  int        `json:"open"`
	Tasks []liveTask `json:"tasks"`
	URL   string     `json:"url,omitempty"`
	Error string     `json:"error,omitempty"`
}

type liveTask struct {
	Subject string `json:"subject"`
	Claimed bool   `json:"claimed"`
}

type livePane struct {
	HiveLoop  *liveHiveLoop  `json:"hiveLoop,omitempty"`
	Session   string         `json:"session"`
	Label     string         `json:"label"`
	Folded    bool           `json:"folded"`
	Agent     *liveAgent     `json:"agent,omitempty"`
	Subagents []liveSubagent `json:"subagents,omitempty"`
}

type liveAgent struct {
	State      string      `json:"state"`
	WaitingFor string      `json:"waitingFor,omitempty"`
	Title      string      `json:"title,omitempty"`
	Doing      string      `json:"doing,omitempty"`
	Said       string      `json:"said,omitempty"`
	Popup      []livePopup `json:"popup,omitempty"`
	Asking     string      `json:"asking,omitempty"`
	Screen     string      `json:"screen,omitempty"`
	Ask        string      `json:"ask,omitempty"`
	About      string      `json:"about,omitempty"`
	Since      time.Time   `json:"since"`
	CtxPct     float64     `json:"ctxPct,omitempty"`
	CtxTokens  int         `json:"ctxTokens,omitempty"`
	Tokens     int         `json:"tokens,omitempty"`
	SubTokens  int         `json:"subTokens,omitempty"`
	modelID    string
	ctxWindow  int
	transcript string
	modSaid    string
	CostUSD    float64   `json:"costUSD,omitempty"`
	Model      string    `json:"model,omitempty"`
	Verdict    string    `json:"verdict,omitempty"`
	Ping       string    `json:"ping,omitempty"`
	Full       string    `json:"full,omitempty"`
	Goal       *liveGoal `json:"goal,omitempty"`
	Loop       *liveLoop `json:"loop,omitempty"`
}

type liveSubagent struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	Description string    `json:"description"`
	Model       string    `json:"model,omitempty"`
	Running     bool      `json:"running"`
	Doing       string    `json:"doing,omitempty"`
	LastActive  time.Time `json:"lastActive"`
	Tokens      int       `json:"tokens,omitempty"`
	CtxTokens   int       `json:"ctxTokens,omitempty"`
	CtxPct      float64   `json:"ctxPct,omitempty"`
	modelID     string
}

const (
	liveTailBytes        = 512 << 10
	liveFinishedKeptFor  = 30 * time.Minute
	liveSaidRunes        = 240
	liveSaidTail         = 200
	liveFullRunes        = 8000
	liveDescriptionRunes = 90
	liveBoardTasks       = 12
)

var publishedTabs atomic.Pointer[[]liveTab]

func (m model) publishLiveTabs() {
	if m.workspace == nil || m.workspace.TabBar == nil {
		return
	}
	paths := map[string]string{}
	for _, item := range m.items {
		paths[item.repo.DirName] = item.repo.Path
	}
	tabs := []liveTab{}
	for i, bar := range m.workspace.TabBar.Tabs {
		wt := m.workspace.Tabs[bar.ID]
		if wt == nil || wt.SplitPane == nil {
			continue
		}
		tab := liveTab{ID: bar.ID, Active: i == m.workspace.TabBar.ActiveIdx, repoPath: paths[bar.ID]}
		for _, split := range wt.SplitPane.Splits {
			tab.Panes = append(tab.Panes, livePane{Session: split.SessionName, Label: split.Label, Folded: split.Folded})
		}
		tabs = append(tabs, tab)
	}
	publishedTabs.Store(&tabs)
}

func apiLive(w http.ResponseWriter, r *http.Request) {
	published, ok := currentTabs()
	if !ok {
		writeJSON(w, 503, map[string]string{"error": "no hive is publishing tabs here; open this page from the running hive"})
		return
	}
	home, _ := os.UserHomeDir()
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	now := time.Now()
	loops := loadLoops()
	paired := pairedKey(r)
	snapshots := readSessionSnapshots(cfg.Telemetry, now)
	pids := panePIDs()
	titles := TmuxPaneTitles()
	tabs := make([]liveTab, len(published))
	var panes []*livePane
	for i, tab := range published {
		tab.Panes = append([]livePane{}, tab.Panes...)
		tab.Remote = cfg.Workspaces[tab.ID].Remote
		for j := range tab.Panes {
			pane := &tab.Panes[j]
			panes = append(panes, pane)
			if l, ok := loops[pane.Session]; ok {
				pane.HiveLoop = &liveHiveLoop{Start: l.Start, WakeAt: l.WakeAt, GaveUp: l.GaveUp}
			}
			meta, ok := findClaudeUnder(pids[pane.Session], sessionsDir())
			if !ok {
				continue
			}
			pane.Agent, pane.Subagents = describeClaude(meta, claudeProjectsDir(), now)
			pane.Agent.Title = cmp.Or(titles[pane.Session], pane.Agent.Title)
			if p, ok := activePing(meta, now); ok {
				pane.Agent.Ping = p.Text
			}
			if paired && pane.Agent.Asking == "" && (meta.WaitingFor != "" || meta.Status == "waiting") {
				if screen, err := paneScreen(pane.Session); err == nil {
					if d, ok := parseDialog(screen); ok {
						pane.Agent.Asking, pane.Agent.Popup = d.id, []livePopup{d.popup}
					} else {
						pane.Agent.Screen = screenTail(screen)
					}
				}
			}
			if pane.Agent.needsYou() {
				pane.Agent.Full = wholeMessage(pane.Agent.transcript, pane.Agent.modSaid)
			}
			if s, ok := snapshots[pane.Session]; ok && s.SessionID == meta.SessionID {
				pane.Agent.CtxPct, pane.Agent.CostUSD = s.CtxPct, s.CostUSD
				pane.Agent.ctxWindow = s.CtxWindow
				pane.Agent.Model, pane.Agent.Verdict = s.Model, s.Verdict
			}
		}
		if tab.repoPath != "" {
			tab.Board = repoBoard(cfg, tab.repoPath)
		}
		tabs[i] = tab
	}
	fillSubagentContext(panes)
	writeJSON(w, 200, map[string]any{"at": now, "tabs": tabs, "asleep": liveSleepers(openSleepStore())})
}

func boardFor(todos []Todo) *liveBoard {
	var claimed, waiting []liveTask
	for _, t := range todos {
		if t.Done || t.Deferred {
			continue
		}
		task := liveTask{Subject: clip(t.Subject, liveDescriptionRunes), Claimed: t.Claim != ""}
		if task.Claimed {
			claimed = append(claimed, task)
		} else {
			waiting = append(waiting, task)
		}
	}
	tasks := append(claimed, waiting...)
	if len(tasks) == 0 {
		return nil
	}
	return &liveBoard{Open: len(tasks), Tasks: tasks[:min(len(tasks), liveBoardTasks)]}
}

func panePIDs() map[string]int {
	pids := map[string]int{}
	out, err := tmuxOutput("list-panes", "-a", "-F", "#{session_name}\t#{pane_pid}")
	if err != nil {
		return pids
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		name, pid, _ := strings.Cut(line, "\t")
		if _, seen := pids[name]; !seen {
			pids[name], _ = strconv.Atoi(pid)
		}
	}
	return pids
}

func describeClaude(meta claudeSessionMeta, projectDir string, now time.Time) (*liveAgent, []liveSubagent) {
	agent := &liveAgent{
		State:      meta.Status,
		WaitingFor: meta.WaitingFor,
		Title:      meta.Name,
		Since:      time.UnixMilli(meta.StatusUpdatedAt),
	}
	transcripts, _ := filepath.Glob(filepath.Join(projectDir, "*", meta.SessionID+".jsonl"))
	if len(transcripts) == 0 {
		return agent, nil
	}
	agent.transcript = transcripts[0]
	agent.Doing, agent.modSaid = modActivity(meta.SessionID, now)
	agent.Said = tidyParagraphs(agent.modSaid)
	if meta.WaitingFor != "" || meta.Status == "waiting" {
		if state, ok := readModState(meta.SessionID, now); ok && state.Asking != nil {
			agent.Asking, agent.Popup = state.Asking.ID, state.Asking.Questions
		}
	}
	if agent.Doing == "" || agent.Said == "" {
		doing, said, _ := lastActivity(transcripts[0])
		agent.Doing, agent.Said = cmp.Or(agent.Doing, doing), cmp.Or(agent.Said, said)
	}
	agent.Ask, agent.About = closingQuestion(agent.Said)
	agent.Said = clipMiddle(agent.Said, liveSaidRunes, liveSaidTail)

	busy := meta.Status == "busy" || meta.Status == "waiting"
	agent.Goal, agent.Loop = transcriptPursuits(transcripts[0], time.UnixMilli(meta.StartedAt), busy, now)

	dir := filepath.Join(strings.TrimSuffix(transcripts[0], ".jsonl"), "subagents")
	agent.Tokens, agent.CtxTokens, agent.modelID = transcriptUsage(transcripts[0])
	for _, path := range subagentFiles(dir, ".jsonl") {
		spent, _, _ := transcriptUsage(path)
		agent.SubTokens += spent
	}
	return agent, currentSubagents(dir, time.UnixMilli(meta.StartedAt), now)
}

func subagentFiles(dir, suffix string) []string {
	direct, _ := filepath.Glob(filepath.Join(dir, "agent-*"+suffix))
	nested, _ := filepath.Glob(filepath.Join(dir, "workflows", "*", "agent-*"+suffix))
	return append(direct, nested...)
}

func contextWindow(a *liveAgent) int {
	if a == nil {
		return 0
	}
	if a.ctxWindow > 0 {
		return a.ctxWindow
	}
	if a.CtxPct < 5 || a.CtxTokens <= 0 {
		return 0
	}
	estimate := float64(a.CtxTokens) * 100 / a.CtxPct
	switch {
	case estimate < 300_000:
		return 200_000
	case estimate < 650_000:
		return 400_000
	}
	return 1_000_000
}

func fillSubagentContext(panes []*livePane) {
	windows := map[string]int{}
	for _, p := range panes {
		if w := contextWindow(p.Agent); w > 0 {
			if seen, ok := windows[p.Agent.modelID]; ok && seen != w {
				w = 0
			}
			windows[p.Agent.modelID] = w
		}
	}
	for _, p := range panes {
		own := contextWindow(p.Agent)
		for i := range p.Subagents {
			s := &p.Subagents[i]
			w := windows[s.modelID]
			if own > 0 && s.modelID == p.Agent.modelID {
				w = own
			}
			if w > 0 {
				s.CtxPct = float64(s.CtxTokens) * 100 / float64(w)
			}
		}
	}
}

func currentSubagents(dir string, claudeStarted, now time.Time) []liveSubagent {
	var out []liveSubagent
	for _, path := range subagentFiles(dir, ".meta.json") {
		var meta struct {
			AgentType   string `json:"agentType"`
			Description string `json:"description"`
			Model       string `json:"model"`
			Finished    bool   `json:"finished"`
		}
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &meta) != nil {
			continue
		}
		transcript := strings.TrimSuffix(path, ".meta.json") + ".jsonl"
		info, err := os.Stat(transcript)
		if err != nil {
			continue
		}
		active := info.ModTime()
		running := !meta.Finished && !active.Before(claudeStarted)
		var doing string
		if running {
			var interrupted bool
			doing, _, interrupted = lastActivity(transcript)
			if interrupted {
				continue
			}
		}
		if !running && (!meta.Finished || now.Sub(active) > liveFinishedKeptFor) {
			continue
		}
		sub := liveSubagent{
			ID:          strings.TrimSuffix(filepath.Base(path), ".meta.json"),
			Type:        meta.AgentType,
			Description: clip(meta.Description, liveDescriptionRunes),
			Model:       meta.Model,
			Running:     running,
			Doing:       doing,
			LastActive:  active,
		}
		sub.Tokens, sub.CtxTokens, sub.modelID = transcriptUsage(transcript)
		out = append(out, sub)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		return out[i].LastActive.After(out[j].LastActive)
	})
	return out
}

func lastActivity(path string) (doing, said string, interrupted bool) {
	data, err := transcriptTail(path)
	if err != nil {
		return "", "", false
	}
	lines := bytes.Split(data, []byte("\n"))
	newest := true
	for i := len(lines) - 1; i >= 0 && (doing == "" || said == ""); i-- {
		var entry struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Type  string `json:"type"`
					Text  string `json:"text"`
					Name  string `json:"name"`
					Input struct {
						Description string `json:"description"`
						FilePath    string `json:"file_path"`
					} `json:"input"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(lines[i], &entry) != nil || (entry.Type != "assistant" && entry.Type != "user") {
			continue
		}
		if newest {
			newest = false
			content := entry.Message.Content
			interrupted = entry.Type == "user" && len(content) > 0 && strings.HasPrefix(content[0].Text, "[Request interrupted")
		}
		if entry.Type != "assistant" {
			continue
		}
		for j := len(entry.Message.Content) - 1; j >= 0; j-- {
			block := entry.Message.Content[j]
			switch {
			case block.Type == "tool_use" && doing == "":
				doing = block.Name
				detail := block.Input.Description
				if detail == "" && block.Input.FilePath != "" {
					detail = filepath.Base(block.Input.FilePath)
				}
				if detail != "" {
					doing += ": " + clip(detail, liveDescriptionRunes)
				}
			case block.Type == "text" && said == "":
				said = tidyParagraphs(block.Text)
			}
		}
	}
	return doing, said, interrupted
}

func clipMiddle(s string, limit, tail int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit-tail]) + " … " + string(runes[len(runes)-tail:])
}

func clip(s string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

func transcriptTail(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > liveTailBytes {
		if _, err := f.Seek(-liveTailBytes, io.SeekEnd); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(f)
}

func (a *liveAgent) needsYou() bool {
	return a.WaitingFor != "" || a.State == "waiting" || a.Ping != "" || a.Ask != ""
}

const sameMessageRunes = 80

func wholeMessage(path, latest string) string {
	text := lastStoredText(path)
	if latest = strings.TrimSpace(latest); latest != "" {
		head := []rune(latest)
		if !strings.HasPrefix(text, string(head[:min(len(head), sameMessageRunes)])) {
			text = latest
		}
	}
	if runes := []rune(text); len(runes) > liveFullRunes {
		return "…" + string(runes[len(runes)-liveFullRunes:])
	}
	return text
}

func lastStoredText(path string) string {
	data, err := transcriptTail(path)
	if err != nil {
		return ""
	}
	lines := bytes.Split(data, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var entry struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(lines[i], &entry) != nil || entry.Type != "assistant" {
			continue
		}
		for j := len(entry.Message.Content) - 1; j >= 0; j-- {
			block := entry.Message.Content[j]
			if text := strings.TrimSpace(block.Text); block.Type == "text" && text != "" {
				return text
			}
		}
	}
	return ""
}
