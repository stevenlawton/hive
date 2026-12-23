package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const modBeatStale = 15 * time.Second

type modState struct {
	Session      string `json:"session"`
	At           int64  `json:"at"`
	BlockedUntil string `json:"blockedUntil"`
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
	data, err := os.ReadFile(filepath.Join(modDir(), id+".state.json"))
	if err != nil {
		return modState{}, false
	}
	var state modState
	if json.Unmarshal(data, &state) != nil || state.Session != id {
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
