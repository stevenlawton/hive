package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (m *model) restartFocusedClaude() {
	session := m.workspace.FocusedSessionName()
	if session == "" {
		return
	}
	if item := m.activeTabRepo(); item != nil && item.repo.IsConnector {
		m.refuseConnector("restarted")
		return
	}
	if _, kept := loadLoops()[session]; kept {
		if _, err := loopAction(actionRequest{Action: "restart", Session: session}); err != nil {
			m.err = fmt.Errorf("restart loop: %w", err)
		}
		return
	}
	if err := restartClaude(session, sessionsDir(), claudeProjectsDir()); err != nil {
		m.err = fmt.Errorf("restart claude: %w", err)
	}
}
func restartClaude(session, sessionDir, projectDir string) error {
	if strings.HasPrefix(session, tmuxRemotePrefix) {
		return fmt.Errorf("remote-control panes have no conversation to resume")
	}
	target := tmuxPaneTarget(session)
	out, err := tmuxOutput("display-message", "-p", "-t", target, "#{pane_pid}\t#{pane_start_command}")
	if err != nil {
		return err
	}
	pidText, startCommand, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	panePID, err := strconv.Atoi(pidText)
	if err != nil {
		return fmt.Errorf("no pane process in %s", session)
	}
	meta, ok := findClaudeUnder(panePID, sessionDir)
	if !ok {
		return fmt.Errorf("no claude running in this pane")
	}
	if meta.Status == "busy" {
		return fmt.Errorf("claude is busy, try again when the turn ends")
	}
	if meta.WaitingFor != "" {
		return fmt.Errorf("claude is waiting on a %s, answer it first", meta.WaitingFor)
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", meta.PID))
	if err != nil {
		return err
	}
	command := claudeCommand(restartArgs(
		strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00"),
		meta.SessionID,
		hasTranscript(projectDir, meta.SessionID),
	))

	respawn := []string{"respawn-pane", "-k", "-t", target, "-c", meta.CWD}
	if startCommand != "" {
		return tmuxRun(append(respawn, command)...)
	}
	if err := tmuxRun(respawn...); err != nil {
		return err
	}
	return TmuxSendKeys(session, command)
}
func findClaudeUnder(pid int, sessionDir string) (claudeSessionMeta, bool) {
	queue := []int{pid}
	for len(queue) > 0 {
		pid, queue = queue[0], queue[1:]
		if meta, ok := readSessionFile(filepath.Join(sessionDir, strconv.Itoa(pid)+".json")); ok && meta.PID == pid {
			return meta, true
		}
		queue = append(queue, childPIDs(pid)...)
	}
	return claudeSessionMeta{}, false
}

func childPIDs(pid int) []int {
	var pids []int
	lists, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
	for _, list := range lists {
		data, _ := os.ReadFile(list)
		for _, field := range strings.Fields(string(data)) {
			if child, err := strconv.Atoi(field); err == nil {
				pids = append(pids, child)
			}
		}
	}
	return pids
}
func restartArgs(running []string, sessionID string, resumable bool) string {
	var args []string
	if resumable {
		args = append(args, "--resume", shellQuote(sessionID))
	}
	for i, arg := range running {
		switch {
		case arg == "--dangerously-skip-permissions", strings.HasPrefix(arg, "--permission-mode="):
			args = append(args, shellQuote(arg))
		case arg == "--permission-mode" && i+1 < len(running):
			args = append(args, arg, shellQuote(running[i+1]))
		}
	}
	return strings.Join(args, " ")
}

func hasTranscript(projectDir, sessionID string) bool {
	matches, _ := filepath.Glob(filepath.Join(projectDir, "*", sessionID+".jsonl"))
	return len(matches) > 0
}
