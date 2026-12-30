package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	modBeatStale  = 15 * time.Second
	modResetBelow = 50.0
)

type modState struct {
	Session      string `json:"session"`
	At           int64  `json:"at"`
	Busy         bool   `json:"busy"`
	BlockedUntil string `json:"blockedUntil"`

	BlockedWindow string         `json:"blockedWindow"`
	BlockedAt     int64          `json:"blockedAt"`
	RatesAt       int64          `json:"ratesAt"`
	RateLimits    []modRateLimit `json:"rateLimits"`
	MeasuredAt    int64          `json:"measuredAt"`
	Context       *modContext    `json:"context"`
	CostUSD       *float64       `json:"costUsd"`
	Asking        *modAsking     `json:"asking,omitempty"`
}

type modRateLimit struct {
	Kind        string  `json:"kind"`
	PercentUsed float64 `json:"percentUsed"`
	ResetsAt    string  `json:"resetsAt"`
}

type modContext struct {
	Tokens  *int     `json:"tokens"`
	Percent *float64 `json:"percent"`
}

type liveChoice struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type livePopup struct {
	Question string       `json:"question"`
	Multi    bool         `json:"multi,omitempty"`
	Choices  []liveChoice `json:"choices"`
	More     bool         `json:"more,omitempty"`
}

type modAsking struct {
	ID        string      `json:"id"`
	Questions []livePopup `json:"questions"`
}

type modMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Join bool   `json:"join,omitempty"`
}

func modDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "hive", "mod")
}

var paneClaudeSession = func(session string) (string, bool) {
	out, err := tmuxOutput("display-message", "-p", "-t", tmuxPaneTarget(session), "#{pane_pid}")
	if err != nil {
		return "", false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return "", false
	}
	meta, ok := findClaudeUnder(pid, sessionsDir())
	return meta.SessionID, ok && meta.SessionID != ""
}

func readModState(id string, now time.Time) (modState, bool) {
	var state modState
	var decodeErr error
	for range 2 {
		data, err := os.ReadFile(filepath.Join(modDir(), id+".state.json"))
		if err != nil {
			return modState{}, false
		}
		state = modState{}
		if decodeErr = json.Unmarshal(data, &state); decodeErr == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if decodeErr != nil || state.Session != id {
		return modState{}, false
	}
	return state, now.Sub(time.UnixMilli(state.At)) < modBeatStale
}

func liveModState(session string, now time.Time) (modState, bool) {
	id, ok := paneClaudeSession(session)
	if !ok {
		return modState{}, false
	}
	return readModState(id, now)
}

func modResetAt(session string, now time.Time) (int64, bool) {
	state, ok := liveModState(session, now)
	if !ok {
		return 0, false
	}
	at, err := time.Parse(time.RFC3339, state.BlockedUntil)
	if err != nil || !at.After(now) {
		return 0, false
	}
	return at.Unix(), true
}

func modSend(session, text string, now time.Time) bool {
	id, ok := paneClaudeSession(session)
	return ok && modDeliver(id, modMessage{Text: text}, now)
}

func modDeliver(id string, message modMessage, now time.Time) bool {
	state, ok := readModState(id, now)
	if !ok {
		return false
	}
	message.ID = strconv.FormatInt(now.UnixNano(), 36)
	data, err := json.Marshal(message)
	if err != nil {
		return false
	}
	outbox := filepath.Join(modDir(), state.Session+".outbox.json")
	file, err := os.CreateTemp(modDir(), "outbox-*")
	if err != nil {
		return false
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err != nil || closeErr != nil {
		return false
	}
	return os.Link(file.Name(), outbox) == nil
}

func modResetEarly(session string, now time.Time) bool {
	own, ok := liveModState(session, now)
	if !ok || own.BlockedUntil == "" || own.BlockedAt == 0 {
		return false
	}
	paths, err := filepath.Glob(filepath.Join(modDir(), "*.state.json"))
	if err != nil {
		return false
	}
	for _, path := range paths {
		other, _ := readModState(strings.TrimSuffix(filepath.Base(path), ".state.json"), now)
		if other.RatesAt <= own.BlockedAt {
			continue
		}
		for _, limit := range other.RateLimits {
			if limit.Kind == own.BlockedWindow && limit.PercentUsed < modResetBelow {
				return true
			}
		}
	}
	return false
}

func applyModMeasure(s *SessionSnapshot, now time.Time) bool {
	state, _ := readModState(s.SessionID, now)
	if state.MeasuredAt == 0 || !time.UnixMilli(state.MeasuredAt).After(s.CapturedAt) {
		return false
	}
	if c := state.Context; c != nil && c.Percent != nil && c.Tokens != nil {
		pct := *c.Percent
		if s.CtxTokens > 0 && s.CtxPct > 0 {
			pct = s.CtxPct * float64(*c.Tokens) / float64(s.CtxTokens)
		}
		s.CtxPct, s.CtxTokens = pct, *c.Tokens
	}
	if state.CostUSD != nil {
		s.CostUSD = *state.CostUSD
	}
	for _, limit := range state.RateLimits {
		at, err := time.Parse(time.RFC3339, limit.ResetsAt)
		if limit.Kind == "five_hour" && err == nil {
			s.HasFiveHour, s.FiveHourPct, s.FiveHourResetsAt = true, limit.PercentUsed, at.Unix()
		}
	}
	s.CapturedAt = time.UnixMilli(state.MeasuredAt)
	return true
}

func modActivity(id string, now time.Time) (doing, said string) {
	if _, live := readModState(id, now); !live {
		return "", ""
	}
	data, err := os.ReadFile(filepath.Join(modDir(), id+".activity.json"))
	if err != nil {
		return "", ""
	}
	var activity struct {
		Doing struct {
			Name   string `json:"name"`
			Detail string `json:"detail"`
		} `json:"doing"`
		Said string `json:"said"`
	}
	if json.Unmarshal(data, &activity) != nil {
		return "", ""
	}
	doing = activity.Doing.Name
	if doing != "" && activity.Doing.Detail != "" {
		doing += ": " + clip(activity.Doing.Detail, liveDescriptionRunes)
	}
	return doing, activity.Said
}
