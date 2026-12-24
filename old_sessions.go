package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const oldSessionsShown = 40

type oldSession struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Repo  string    `json:"repo"`
	Last  time.Time `json:"last"`
}

type readEntry struct {
	at   time.Time
	size int64
	c    conversation
}

var (
	oldMu    sync.Mutex
	oldCache = map[string]readEntry{}
)

func cachedConversation(path string, info os.FileInfo) (conversation, error) {
	if e, ok := oldCache[path]; ok && e.at.Equal(info.ModTime()) && e.size == info.Size() {
		return e.c, nil
	}
	c, err := readConversation(path, "", "")
	if err == nil {
		oldCache[path] = readEntry{info.ModTime(), info.Size(), c}
	}
	return c, err
}

func oldSessions(r resumer, sleeping *SleepStore, limit int) []oldSession {
	oldMu.Lock()
	defer oldMu.Unlock()
	paths, _ := filepath.Glob(filepath.Join(r.projectDir, "*", "*.jsonl"))
	infos := map[string]os.FileInfo{}
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil {
			infos[p] = info
		}
	}
	paths = slices.DeleteFunc(paths, func(p string) bool { return infos[p] == nil })
	slices.SortFunc(paths, func(a, b string) int { return infos[b].ModTime().Compare(infos[a].ModTime()) })

	repos := listedRepos(r.cfg)
	out := []oldSession{}
	for _, p := range paths {
		if len(out) == limit {
			break
		}
		c, err := cachedConversation(p, infos[p])
		if err != nil || c.headless || c.Title == "(untitled)" || c.CWD == "" {
			continue
		}
		repo, ok := repoForDir(repos, c.CWD)
		if fi, err := os.Stat(c.CWD); !ok || err != nil || !fi.IsDir() {
			continue
		}
		if up, err := r.running(c.ID); up || err != nil || sleeping.asleep(SavedSession{ClaudeID: c.ID}) {
			continue
		}
		out = append(out, oldSession{ID: c.ID, Title: c.Title, Repo: repo.DirName, Last: c.LastUsed})
	}
	return out
}

func apiSessions(w http.ResponseWriter, _ *http.Request) {
	cfg, err := loadHiveConfig()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"sessions": oldSessions(newResumer(cfg, io.Discard), openSleepStore(), oldSessionsShown)})
}
