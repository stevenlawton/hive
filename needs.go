package main

import (
	"net/http"
	"time"
)

type liveNeed struct {
	Session    string    `json:"session"`
	Tab        string    `json:"tab"`
	Label      string    `json:"label"`
	WaitingFor string    `json:"waitingFor"`
	Since      time.Time `json:"since"`
}

func apiNeeds(w http.ResponseWriter, r *http.Request) {
	published, ok := currentTabs()
	if !ok {
		writeJSON(w, 503, map[string]string{"error": "no hive is publishing tabs here; open this page from the running hive"})
		return
	}
	pids := panePIDs()
	claude := func(session string) (claudeSessionMeta, bool) {
		return findClaudeUnder(pids[session], sessionsDir())
	}
	needs := addPings(needsIn(published, claude), published, claude, append(pingedSessions(sessionsDir()), loopPings()...), time.Now())
	needs = diskAlert.add(needs, readDisk("/"), time.Now())
	notePhonePoll(r, time.Now())
	writeJSON(w, 200, map[string]any{"needs": needs})
}

func needsIn(tabs []liveTab, claude func(session string) (claudeSessionMeta, bool)) []liveNeed {
	needs := []liveNeed{}
	for _, tab := range tabs {
		for _, pane := range tab.Panes {
			meta, ok := claude(pane.Session)
			if !ok || meta.WaitingFor == "" && meta.Status != "waiting" {
				continue
			}
			needs = append(needs, liveNeed{
				Session:    pane.Session,
				Tab:        tab.ID,
				Label:      pane.Label,
				WaitingFor: meta.WaitingFor,
				Since:      time.UnixMilli(meta.StatusUpdatedAt),
			})
		}
	}
	return needs
}
