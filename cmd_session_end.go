package main

import (
	"encoding/json"
	"io"
	"os"
)

type sessionEndPayload struct {
	SessionID string `json:"session_id"`
	Reason    string `json:"reason"`
}

func runSessionEndCmd(r io.Reader) int {
	b, err := io.ReadAll(r)
	if err != nil {
		return 0
	}
	var p sessionEndPayload
	if err := json.Unmarshal(b, &p); err != nil || p.SessionID == "" {
		return 0
	}
	_ = os.Remove(sessionSnapshotPath(p.SessionID))
	if pane := os.Getenv("TMUX_PANE"); pane != "" && userQuit(p.Reason) {
		startReaper(pane)
	}
	return 0
}
