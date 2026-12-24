package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var pursuitNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func jsonLine(v any) string {
	data, _ := json.Marshal(v)
	return string(data) + "\n"
}

func goalLine(condition, reason string, met bool) string {
	return jsonLine(map[string]any{"attachment": map[string]any{"type": "goal_status", "condition": condition, "reason": reason, "met": met}})
}

func callLines(tool, id string, input, result map[string]any) string {
	return jsonLine(map[string]any{"message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": tool, "input": input}}}}) +
		jsonLine(map[string]any{"timestamp": pursuitNow.Add(-time.Minute), "toolUseResult": result,
			"message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id}}}})
}

func wakeLines(id, why string, at time.Time) string {
	return callLines("ScheduleWakeup", id, map[string]any{"reason": why}, map[string]any{"scheduledFor": at.UnixMilli()})
}

func cronLines(id string, recurring bool, next time.Time) string {
	return callLines("CronCreate", "use-"+id, map[string]any{"prompt": "check issues"},
		map[string]any{"id": id, "humanSchedule": "every 10 minutes", "recurring": recurring, "nextFireAt": next.UnixMilli()})
}

func writeTranscript(t *testing.T, content string) string {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTranscriptPursuits(t *testing.T) {
	later, earlier := pursuitNow.Add(4*time.Minute), pursuitNow.Add(-5*time.Minute)
	stop := callLines("ScheduleWakeup", "stop", map[string]any{"stop": true}, map[string]any{"scheduledFor": 0, "stopped": true})
	quoted := jsonLine(map[string]any{"message": map[string]any{"content": `"type":"goal_status" scheduledFor`}})
	cases := []struct {
		name, transcript, goal, loop string
		busy                         bool
		started                      time.Time
	}{
		{name: "nothing"},
		{name: "goal set", transcript: goalLine("ship it", "", false), goal: "ship it"},
		{name: "goal unmet", transcript: goalLine("ship it", "", false) + goalLine("ship it", "tests fail", false), goal: "ship it"},
		{name: "goal ended", transcript: goalLine("ship it", "", false) + goalLine("ship it", "", true)},
		{name: "quoted text", transcript: quoted},
		{name: "partial line", transcript: strings.TrimSuffix(goalLine("ship it", "", false), "\n")},
		{name: "goal far back", transcript: goalLine("ship it", "", false) + strings.Repeat(jsonLine(strings.Repeat("x", 1000)), 700), goal: "ship it"},
		{name: "wakeup pending", transcript: wakeLines("a", "watch CI", later), loop: "next watch CI"},
		{name: "wakeup replaced", transcript: wakeLines("a", "old", later) + wakeLines("b", "new", later), loop: "next new"},
		{name: "wakeup stopped", transcript: wakeLines("a", "watch CI", later) + stop},
		{name: "wakeup spent", transcript: wakeLines("a", "watch CI", earlier)},
		{name: "wakeup running", transcript: wakeLines("a", "watch CI", earlier), busy: true, loop: "running watch CI"},
		{name: "wakeup from before restart", transcript: wakeLines("a", "watch CI", later), started: pursuitNow},
		{name: "cron", transcript: cronLines("c1", true, later), loop: "every 10 minutes check issues"},
		{name: "cron deleted", transcript: cronLines("c1", true, later) + callLines("CronDelete", "d", map[string]any{"id": "c1"}, map[string]any{"id": "c1"})},
		{name: "one-off fired", transcript: cronLines("c1", false, earlier)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			goal, loop := transcriptPursuits(writeTranscript(t, c.transcript), c.started, c.busy, pursuitNow)
			var gotGoal, gotLoop string
			if goal != nil {
				gotGoal = goal.Condition
			}
			switch {
			case loop == nil:
			case loop.Running:
				gotLoop = "running " + loop.Why
			case loop.Every != "":
				gotLoop = loop.Every + " " + loop.Why
			default:
				gotLoop = "next " + loop.Why
			}
			if gotGoal != c.goal || gotLoop != c.loop {
				t.Fatalf("goal %q loop %q, want %q and %q", gotGoal, gotLoop, c.goal, c.loop)
			}
		})
	}
}

func TestTranscriptPursuitsFollowsAppends(t *testing.T) {
	line := goalLine("ship it", "", false)
	path := writeTranscript(t, line[:10])
	if goal, _ := transcriptPursuits(path, time.Time{}, false, pursuitNow); goal != nil {
		t.Fatal("goal read from half a line")
	}
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if goal, _ := transcriptPursuits(path, time.Time{}, false, pursuitNow); goal == nil {
		t.Fatal("completed line missed")
	}
}

func TestTranscriptUsageCountsEachMessageOnce(t *testing.T) {
	spend := func(id string, output int) string {
		return jsonLine(map[string]any{"isSidechain": true, "message": map[string]any{"id": id, "model": "m",
			"usage": map[string]any{"input_tokens": 10, "cache_read_input_tokens": 100, "output_tokens": output}}})
	}
	burned, held, model := transcriptUsage(writeTranscript(t, spend("a", 1)+spend("a", 5)+spend("b", 2)))
	if burned != 227 || held != 110 || model != "m" {
		t.Fatalf("burned %d held %d model %q", burned, held, model)
	}
}

func TestFillSubagentContext(t *testing.T) {
	pane := &livePane{Agent: &liveAgent{CtxPct: 10, CtxTokens: 100_000, modelID: "big"},
		Subagents: []liveSubagent{{CtxTokens: 250_000, modelID: "big"}, {CtxTokens: 250_000, modelID: "other"}}}
	fillSubagentContext([]*livePane{pane})
	if pane.Subagents[0].CtxPct != 25 || pane.Subagents[1].CtxPct != 0 {
		t.Fatalf("got %v and %v", pane.Subagents[0].CtxPct, pane.Subagents[1].CtxPct)
	}
}
