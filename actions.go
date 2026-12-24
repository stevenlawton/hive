package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

var sleepMu, actionMu sync.Mutex

type liveSleeper struct {
	Repo     string `json:"repo"`
	Closed   int    `json:"closed"`
	Draining int    `json:"draining"`
	Waiting  int    `json:"waiting"`
}

func liveSleepers(store *SleepStore) []liveSleeper {
	out := []liveSleeper{}
	for repo, entry := range store.Load() {
		sleeper := liveSleeper{Repo: repo, Closed: len(entry.Closed), Draining: len(entry.Draining)}
		for _, d := range entry.Draining {
			if d.Held == heldOnYou {
				sleeper.Waiting++
			}
		}
		out = append(out, sleeper)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Repo < out[j].Repo })
	return out
}

func botSessions(repos []Repo) map[string]bool {
	byKey := map[string]*Repo{}
	for i := range repos {
		byKey[repos[i].DirName] = &repos[i]
	}
	out := map[string]bool{}
	for key, entry := range ReadBridgeRegistry() {
		if entry.Driver != "telegram" || entry.SessionID == "" {
			continue
		}
		if repo := resolveBridgeRepo(byKey, key, entry); repo != nil {
			out[TmuxSessionName(repo.DirName, true)] = true
		}
	}
	return out
}

func queueSleep(store *SleepStore, repo string, targets []SavedSession) error {
	sleepMu.Lock()
	defer sleepMu.Unlock()
	all := store.Load()
	entry := all[repo]
	if entry == nil {
		entry = &sleepingRepo{Since: time.Now()}
		all[repo] = entry
	}
	for _, t := range targets {
		if !slices.ContainsFunc(entry.Draining, func(d drainingSession) bool { return d.Name == t.Name }) {
			entry.Draining = append(entry.Draining, drainingSession{Name: t.Name})
		}
	}
	return store.Save(all)
}

func drainSleepers(store *SleepStore, ops sleepOps) ([]string, error) {
	sleepMu.Lock()
	defer sleepMu.Unlock()
	var closed []string
	var firstErr error
	for repo, entry := range store.Load() {
		if len(entry.Draining) == 0 {
			continue
		}
		names, err := drainRepo(store, repo, ops, time.Now())
		closed = append(closed, names...)
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("sleep %s: %w", repo, err)
		}
	}
	return closed, firstErr
}

func tmuxSleepOps(state *StateStore) sleepOps {
	return sleepOps{
		current: func() (SavedState, error) { return collectState(state) },
		state:   liveSessionState,
		ask:     func(name string) { go sendCannedOps(name, cannedSendPlan(false, wrapUpPrompt)) },
		kill:    TmuxKillSession,
	}
}

type actionRequest struct {
	Action  string `json:"action"`
	Session string `json:"session"`
	Repo    string `json:"repo"`
	On      bool   `json:"on"`
}

type actionError struct {
	code    int
	message string
}

func (e actionError) Error() string { return e.message }

func apiAction(w http.ResponseWriter, r *http.Request) {
	if !pairedKey(r) {
		writeJSON(w, 401, map[string]string{"error": "this device is not paired"})
		return
	}
	var body actionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request body"})
		return
	}
	actionMu.Lock()
	defer actionMu.Unlock()
	done, err := runAction(body)
	if err != nil {
		code := 409
		if e, ok := err.(actionError); ok {
			code = e.code
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"done": done})
}

func runAction(a actionRequest) (string, error) {
	switch a.Action {
	case "restart", "sleep", "wake", "fresh", "save", "remote":
	default:
		return "", actionError{400, "unknown action"}
	}
	var repoPath string
	switch a.Action {
	case "restart":
		if !publishedPane(a.Session) {
			return "", actionError{404, "that pane is not open in hive"}
		}
	case "fresh":
		tabs := publishedTabs.Load()
		if tabs != nil {
			for _, t := range *tabs {
				if t.ID == a.Repo {
					repoPath = t.repoPath
				}
			}
		}
		if repoPath == "" {
			return "", actionError{404, "that repo is not open in hive"}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", actionError{500, err.Error()}
	}
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		return "", actionError{500, err.Error()}
	}
	state, err := OpenStateStore()
	if err != nil {
		return "", actionError{500, err.Error()}
	}
	switch a.Action {
	case "remote":
		return toggleRemote(cfg, filepath.Join(home, ".config", "hive", "config.yaml"), a.Repo, a.On)
	case "restart":
		for repo := range cfg.ActiveConnectors {
			if a.Session == TmuxSessionName(repo, false) {
				return "", fmt.Errorf("connector sessions cannot be restarted")
			}
		}
		if err := restartClaude(a.Session, sessionsDir(), claudeProjectsDir()); err != nil {
			return "", err
		}
		return "Restarted.", nil
	case "fresh":
		var out bytes.Buffer
		if err := newSession(cfg, repoPath, &out); err != nil {
			return "", err
		}
		return strings.TrimSpace(out.String()), nil
	case "save":
		st, err := collectState(state)
		if err != nil {
			return "", err
		}
		if len(st.Sessions) == 0 {
			return "", fmt.Errorf("no sessions to save")
		}
		st = withoutSkipped(cfg, st)
		if err := state.Record(st); err != nil {
			return "", err
		}
		return fmt.Sprintf("Saved %d sessions.", len(st.Sessions)), nil
	case "sleep":
		st, err := collectState(state)
		if err != nil {
			return "", err
		}
		repos := listedRepos(cfg)
		targets := sessionsOfRepo(st, repos, a.Repo, botSessions(repos))
		if len(targets) == 0 {
			return "", fmt.Errorf("nothing running in %s to sleep", a.Repo)
		}
		if err := queueSleep(openSleepStore(), a.Repo, targets); err != nil {
			return "", err
		}
		return fmt.Sprintf("Putting %d sessions to sleep once they wrap up.", len(targets)), nil
	default:
		sleepMu.Lock()
		defer sleepMu.Unlock()
		running := resumer{sessionDir: sessionsDir(), procDir: "/proc"}.running
		woken, err := wakeRepo(openSleepStore(), a.Repo, TmuxHasSession, func(s SavedSession) error {
			return startSaved(cfg, s, running)
		})
		if err != nil {
			return "", err
		}
		if woken == 0 {
			return "Sleep cancelled.", nil
		}
		return fmt.Sprintf("Woke %d sessions.", woken), nil
	}
}
