package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	pingLife  = 24 * time.Hour
	pingRunes = 200
)

var callerSession = os.Getenv("CLAUDE_CODE_SESSION_ID")

type ping struct {
	Session string `json:"session"`
	Text    string `json:"text"`
	Cwd     string `json:"cwd"`
	At      int64  `json:"at"`
	Sent    string `json:"sent,omitempty"`
}

func pingDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "hive", "pings")
}

func pingPath(session string) string {
	return filepath.Join(pingDir(), filepath.Base(session)+".json")
}

func savePing(p ping) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(pingDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(pingPath(p.Session), data, 0o600)
}

func clearPing(session string) error {
	err := os.Remove(pingPath(session))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func activePing(meta claudeSessionMeta, now time.Time) (ping, bool) {
	var p ping
	data, err := os.ReadFile(pingPath(meta.SessionID))
	if err != nil || json.Unmarshal(data, &p) != nil {
		return ping{}, false
	}
	answered := meta.Status == "busy" && meta.StatusUpdatedAt > p.At
	if answered || now.Sub(time.UnixMilli(p.At)) > pingLife {
		_ = clearPing(meta.SessionID)
		return ping{}, false
	}
	return p, true
}

func addPings(needs []liveNeed, tabs []liveTab, claude func(session string) (claudeSessionMeta, bool), sessions []claudeSessionMeta, now time.Time) []liveNeed {
	shown := map[string]bool{}
	add := func(session, tab, label string, p ping) {
		need := liveNeed{Session: session, Tab: tab, Label: label, WaitingFor: p.Text, Since: time.UnixMilli(p.At)}
		if !slices.ContainsFunc(needs, func(n liveNeed) bool { return n.Session == session }) {
			needs = append(needs, need)
		}
	}
	for _, tab := range tabs {
		for _, pane := range tab.Panes {
			meta, ok := claude(pane.Session)
			if !ok {
				continue
			}
			shown[meta.SessionID] = true
			if p, ok := activePing(meta, now); ok {
				add(pane.Session, tab.ID, pane.Label, p)
			}
		}
	}
	for _, meta := range sessions {
		if shown[meta.SessionID] {
			continue
		}
		if p, ok := activePing(meta, now); ok {
			add(meta.SessionID, filepath.Base(p.Cwd), "claude", p)
		}
	}
	return needs
}

func pingedSessions(sessionDir string) []claudeSessionMeta {
	var out []claudeSessionMeta
	files, _ := filepath.Glob(filepath.Join(sessionDir, "*.json"))
	for _, path := range files {
		var meta claudeSessionMeta
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &meta) != nil || meta.SessionID == "" {
			continue
		}
		if fileExists(pingPath(meta.SessionID)) {
			out = append(out, meta)
		}
	}
	return out
}

func runPingCmd(args []string) int {
	session := callerSession
	if session == "" {
		fmt.Fprintln(os.Stderr, "error: hive ping only works from inside a Claude session")
		return 1
	}
	if len(args) == 1 && args[0] == "--clear" {
		if err := clearPing(session); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		fmt.Println("ping cleared")
		return 0
	}
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		fmt.Fprintln(os.Stderr, "usage: hive ping <message> | hive ping --clear")
		return 2
	}
	cwd, _ := os.Getwd()
	if err := savePing(ping{Session: session, Text: clip(text, pingRunes), Cwd: cwd, At: time.Now().UnixMilli()}); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Println("pinged: the phone app picks it up within about 20s; if it has not within a minute, hive sends it to Telegram")
	return 0
}
