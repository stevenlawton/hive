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

type liveAsleep struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

type liveSleeper struct {
	Repo     string       `json:"repo"`
	Closed   []liveAsleep `json:"closed"`
	Draining int          `json:"draining"`
	Waiting  int          `json:"waiting"`
}

func liveSleepers(store *SleepStore) []liveSleeper {
	out := []liveSleeper{}
	for repo, entry := range store.Load() {
		sleeper := liveSleeper{Repo: repo, Closed: []liveAsleep{}, Draining: len(entry.Draining)}
		for _, c := range entry.Closed {
			sleeper.Closed = append(sleeper.Closed, liveAsleep{ID: sleeperID(c), Name: strings.TrimPrefix(c.Name, "hive-"), Title: c.Title})
		}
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

func cancelSleep(store *SleepStore, repo string) error {
	sleepMu.Lock()
	defer sleepMu.Unlock()
	all := store.Load()
	entry := all[repo]
	if entry == nil {
		return nil
	}
	entry.Draining = nil
	if len(entry.Closed) == 0 {
		delete(all, repo)
	}
	return store.Save(all)
}

func sleepChoice(st SavedState, repos []Repo, bots map[string]bool, repo, session string) (string, []SavedSession) {
	if session != "" {
		for _, s := range st.Sessions {
			if r, ok := repoForDir(repos, s.Cwd); ok && s.Name == session {
				repo = parentRepo(repos, r).DirName
			}
		}
	}
	targets := sessionsOfRepo(st, repos, repo, bots)
	if session != "" {
		targets = slices.DeleteFunc(targets, func(s SavedSession) bool { return s.Name != session })
	}
	return repo, targets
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

func hiveConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "hive", "config.yaml")
}

func loadHiveConfig() (*Config, error) { return LoadConfig(hiveConfigPath()) }

func resumeOld(r resumer, id string) (string, error) {
	found, err := r.byID(id)
	if err != nil {
		return "", err
	}
	if len(found) != 1 || found[0].ID != id {
		return "", actionError{404, "that conversation no longer exists"}
	}
	if err := r.start(found[0]); err != nil {
		return "", err
	}
	return "Resumed. It can take 20 seconds to appear.", nil
}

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
	case "restart", "sleep", "wake", "cancel", "fresh", "remote", "resume", "loop-wake", "loop-stop":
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
		tabs, _ := currentTabs()
		for _, t := range tabs {
			if t.ID == a.Repo {
				repoPath = t.repoPath
			}
		}
		if repoPath == "" {
			return "", actionError{404, "that repo is not open in hive"}
		}
	}
	cfg, err := loadHiveConfig()
	if err != nil {
		return "", actionError{500, err.Error()}
	}
	state, err := OpenStateStore()
	if err != nil {
		return "", actionError{500, err.Error()}
	}
	switch a.Action {
	case "loop-wake", "loop-stop":
		return loopAction(a)
	case "remote":
		return toggleRemote(cfg, hiveConfigPath(), a.Repo, a.On)
	case "resume":
		return resumeOld(newResumer(cfg, io.Discard), a.Session)
	case "restart":
		if _, kept := loadLoops()[a.Session]; kept {
			return loopAction(a)
		}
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
	case "sleep":
		st, err := collectState(state)
		if err != nil {
			return "", err
		}
		repos := listedRepos(cfg)
		repo, targets := sleepChoice(st, repos, botSessions(repos), a.Repo, a.Session)
		if len(targets) == 0 {
			return "", fmt.Errorf("nothing there to put to sleep")
		}
		if err := queueSleep(openSleepStore(), repo, targets); err != nil {
			return "", err
		}
		return "Going to sleep once it has wrapped up.", nil
	case "cancel":
		if err := cancelSleep(openSleepStore(), a.Repo); err != nil {
			return "", err
		}
		return "Sleep cancelled.", nil
	default:
		sleepMu.Lock()
		defer sleepMu.Unlock()
		running := resumer{sessionDir: sessionsDir(), procDir: "/proc"}.running
		woken, err := wakeSessions(openSleepStore(), a.Repo, a.Session, TmuxHasSession, func(s SavedSession) error {
			return startSaved(cfg, s, running)
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Resumed %d.", woken), nil
	}
}
