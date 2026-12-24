package main

import (
	"cmp"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stevenlawton/hive/bus"
)

const (
	feedKept  = 60
	feedLife  = 48 * time.Hour
	feedRunes = 4000
)

type feedItem struct {
	ID    string    `json:"id"`
	From  string    `json:"from"`
	To    string    `json:"to,omitempty"`
	At    time.Time `json:"at"`
	Text  string    `json:"text"`
	Body  string    `json:"body,omitempty"`
	Auto  bool      `json:"auto,omitempty"`
	Key   string    `json:"key,omitempty"`
	ToKey string    `json:"toKey,omitempty"`
}

type sentMessage struct {
	ID         string `json:"id"`
	Session    string `json:"session"`
	At         int64  `json:"at"`
	To         string `json:"to"`
	Summary    string `json:"summary"`
	Text       string `json:"text"`
	IsSubagent bool   `json:"isSubagent"`
}

type feedPane struct{ session, title string }

var (
	feedMu    sync.Mutex
	feedStore = map[string]*bus.Store{}
)

func busTail(n int) []bus.Announcement {
	feedMu.Lock()
	defer feedMu.Unlock()
	path := bus.DefaultPath()
	store := feedStore[path]
	if store == nil {
		opened, err := bus.OpenStore(path)
		if err != nil {
			return nil
		}
		feedStore[path], store = opened, opened
	}
	return store.Tail(n)
}

func busSender(from string, panes map[string]feedPane) (string, string) {
	name := strings.TrimPrefix(from, "wt:")
	if pane, ok := panes["hive-"+name]; ok {
		return cmp.Or(pane.title, name), pane.session
	}
	return from, ""
}

func busParent(id string) *bus.Announcement {
	busTail(0)
	feedMu.Lock()
	defer feedMu.Unlock()
	if store := feedStore[bus.DefaultPath()]; store != nil {
		return store.Find(id)
	}
	return nil
}

func sentMessages(now time.Time) []sentMessage {
	var out []sentMessage
	paths, _ := filepath.Glob(filepath.Join(modDir(), "*.message.json"))
	for _, path := range paths {
		var m sentMessage
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &m) != nil {
			continue
		}
		if now.Sub(time.UnixMilli(m.At)) > feedLife {
			_ = os.Remove(path)
			continue
		}
		out = append(out, m)
	}
	return out
}

func feed(now time.Time, panes map[string]feedPane, sessions map[string]feedPane) []feedItem {
	items := []feedItem{}
	for _, a := range busTail(feedKept) {
		item := feedItem{ID: a.ID, From: a.From, At: a.At, Text: a.Headline, Body: clip(a.Body, feedRunes), Auto: a.Auto}
		item.From, item.Key = busSender(a.From, panes)
		if a.ReplyTo != "" {
			if parent := busParent(a.ReplyTo); parent != nil {
				item.To, item.ToKey = busSender(parent.From, panes)
			}
		}
		items = append(items, item)
	}
	for _, m := range sentMessages(now) {
		from, key := "a session no longer open", m.Session
		if pane, ok := sessions[m.Session]; ok {
			from, key = cmp.Or(pane.title, strings.TrimPrefix(pane.session, "hive-")), pane.session
		}
		if m.IsSubagent {
			from += " (subagent)"
		}
		to, toKey := m.To, ""
		if pane, ok := panes["hive-"+m.To]; ok {
			to, toKey = cmp.Or(pane.title, m.To), pane.session
		}
		item := feedItem{ID: m.ID, From: from, To: to, At: time.UnixMilli(m.At), Text: cmp.Or(m.Summary, m.Text), Key: key, ToKey: toKey}
		if m.Summary != "" {
			item.Body = m.Text
		}
		items = append(items, item)
	}
	slices.SortStableFunc(items, func(a, b feedItem) int { return b.At.Compare(a.At) })
	return items[:min(len(items), feedKept)]
}

func apiMessages(w http.ResponseWriter, r *http.Request) {
	panes, sessions := map[string]feedPane{}, map[string]feedPane{}
	if published := publishedTabs.Load(); published != nil {
		pids, titles := panePIDs(), TmuxPaneTitles()
		for _, tab := range *published {
			for _, p := range tab.Panes {
				pane := feedPane{p.Session, titles[p.Session]}
				panes[p.Session] = pane
				if meta, ok := findClaudeUnder(pids[p.Session], sessionsDir()); ok {
					sessions[meta.SessionID] = pane
				}
			}
		}
	}
	writeJSON(w, 200, map[string]any{"messages": feed(time.Now(), panes, sessions)})
}
