package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	ticketsFresh   = time.Minute
	ticketsTimeout = 20 * time.Second
	ticketsLimit   = 1000
)

type ghIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

type cachedBoard struct {
	board    *liveBoard
	fetched  time.Time
	fetching bool
}

var (
	issueMu     sync.Mutex
	issueBoards = map[string]*cachedBoard{}
)

func repoBoard(cfg *Config, repoPath string) *liveBoard {
	switch source := cfg.Workspaces[filepath.Base(mainWorktree(repoPath))].Tickets; source {
	case "", "hive":
		return boardFor(loadTodos(repoPath))
	case "github":
		return githubBoard(repoPath)
	default:
		return &liveBoard{Error: fmt.Sprintf("tickets: %q is not supported", source)}
	}
}

func githubBoard(repoPath string) *liveBoard {
	issueMu.Lock()
	defer issueMu.Unlock()
	c := issueBoards[repoPath]
	if c == nil {
		c = &cachedBoard{}
		issueBoards[repoPath] = c
	}
	if !c.fetching && time.Since(c.fetched) > ticketsFresh {
		c.fetching = true
		go refreshIssues(repoPath, c)
	}
	return c.board
}

func refreshIssues(repoPath string, c *cachedBoard) {
	board, err := fetchIssues(repoPath)
	issueMu.Lock()
	defer issueMu.Unlock()
	c.fetching, c.fetched = false, time.Now()
	switch {
	case err == nil:
		c.board = board
	case c.board == nil || c.board.Error != "":
		c.board = &liveBoard{Error: clip("GitHub issues unavailable: "+err.Error(), liveDescriptionRunes)}
	}
}

func fetchIssues(repoPath string) (*liveBoard, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ticketsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "issue", "list", "--state", "open",
		"--limit", fmt.Sprint(ticketsLimit), "--json", "number,title,url,labels")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		return nil, fmt.Errorf("%s", strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return nil, err
	}
	var issues []ghIssue
	if err := json.Unmarshal(out, &issues); err != nil {
		return nil, err
	}
	return boardForIssues(issues), nil
}

func boardForIssues(issues []ghIssue) *liveBoard {
	var claimed, waiting []liveTask
	for _, i := range issues {
		task := liveTask{Subject: clip(fmt.Sprintf("#%d %s", i.Number, i.Title), liveDescriptionRunes)}
		task.Claimed = slices.ContainsFunc(i.Labels, func(l struct {
			Name string `json:"name"`
		}) bool {
			return l.Name == "in-progress"
		})
		if task.Claimed {
			claimed = append(claimed, task)
		} else {
			waiting = append(waiting, task)
		}
	}
	tasks := append(claimed, waiting...)
	if len(tasks) == 0 {
		return nil
	}
	list, _, _ := strings.Cut(issues[0].URL, "/issues/")
	return &liveBoard{Open: len(tasks), Tasks: tasks[:min(len(tasks), liveBoardTasks)], URL: list + "/issues"}
}
