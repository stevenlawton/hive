package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	oldPerRepo = 10
	oldMaxAge  = 30 * 24 * time.Hour
)

type oldSession struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Repo  string    `json:"repo"`
	Where string    `json:"where,omitempty"`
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
	c, err := peekConversation(path, info)
	if err == nil {
		oldCache[path] = readEntry{info.ModTime(), info.Size(), c}
	}
	return c, err
}

const (
	peekHead = 64 << 10
	peekTail = 256 << 10
)

func peekConversation(path string, info os.FileInfo) (conversation, error) {
	c := conversation{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), LastUsed: info.ModTime(), Title: "(untitled)"}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	data := make([]byte, min(info.Size(), peekHead))
	if _, err := io.ReadFull(f, data); err != nil {
		return c, err
	}
	if rest := info.Size() - peekHead; rest > 0 {
		tail := make([]byte, min(rest, peekTail))
		if _, err := f.ReadAt(tail, info.Size()-int64(len(tail))); err != nil {
			return c, err
		}
		data = append(append(data, '\n'), tail...)
	}
	projectDir := filepath.Base(filepath.Dir(path))
	var aiTitle, customTitle string
	sawEntry := false
	for _, raw := range bytes.Split(data, []byte("\n")) {
		wanted := c.CWD == "" || !sawEntry || bytes.Contains(raw, []byte(`Title"`))
		var line transcriptLine
		if !wanted || json.Unmarshal(raw, &line) != nil {
			continue
		}
		if c.CWD == "" && line.CWD != "" && projectDirName(line.CWD) == projectDir {
			c.CWD = line.CWD
		}
		sawEntry = sawEntry || line.Entrypoint != ""
		c.headless = c.headless || strings.HasPrefix(line.Entrypoint, "sdk")
		aiTitle = cmp.Or(line.AITitle, aiTitle)
		customTitle = cmp.Or(line.CustomTitle, customTitle)
	}
	c.Title = cmp.Or(customTitle, aiTitle, c.Title)
	return c, nil
}

func oldSessions(r resumer, sleeping *SleepStore, perRepo int) []oldSession {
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
	taken := map[string]int{}
	found := map[string]*Repo{}
	repoOf := func(dir string) *Repo {
		repo, seen := found[dir]
		if !seen {
			if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
				if r, ok := repoForDir(repos, dir); ok {
					repo = &r
				}
			}
			found[dir] = repo
		}
		return repo
	}
	for _, p := range paths {
		if time.Since(infos[p].ModTime()) > oldMaxAge {
			break
		}
		c, err := cachedConversation(p, infos[p])
		if err != nil || c.headless || c.Title == "(untitled)" || c.CWD == "" {
			continue
		}
		repo := repoOf(c.CWD)
		if repo == nil {
			continue
		}
		if up, err := r.running(c.ID); up || err != nil || sleeping.asleep(SavedSession{ClaudeID: c.ID}) {
			continue
		}
		parent := parentRepo(repos, *repo).DirName
		if taken[parent] == perRepo {
			continue
		}
		taken[parent]++
		out = append(out, oldSession{ID: c.ID, Title: c.Title, Repo: parent, Where: repo.WorktreeBranch, Last: c.LastUsed})
	}
	return out
}

func apiSessions(w http.ResponseWriter, _ *http.Request) {
	cfg, err := loadHiveConfig()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"sessions": oldSessions(newResumer(cfg, io.Discard), openSleepStore(), oldPerRepo)})
}
