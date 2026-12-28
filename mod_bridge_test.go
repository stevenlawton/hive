package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func init() {
	paneClaudeSession = func(string) (string, bool) { return "", false }
}

func seedModState(t *testing.T, at time.Time, blockedUntil string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	previous := paneClaudeSession
	paneClaudeSession = func(string) (string, bool) { return "abc", true }
	t.Cleanup(func() { paneClaudeSession = previous })
	if err := os.MkdirAll(modDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	state := fmt.Sprintf(`{"session":"abc","at":%d,"blockedUntil":%q}`, at.UnixMilli(), blockedUntil)
	if err := os.WriteFile(filepath.Join(modDir(), "abc.state.json"), []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(modDir(), "abc.outbox.json")
}

func TestModSendWritesOneOutboxForALivePane(t *testing.T) {
	now := time.Now()
	outbox := seedModState(t, now, "")
	if !modSend("hive-x", "first", now) {
		t.Fatal("live mod refused the prompt")
	}
	if modSend("hive-x", "second", now) {
		t.Fatal("an unclaimed prompt was replaced")
	}
	data, err := os.ReadFile(outbox)
	if err != nil || !strings.Contains(string(data), "first") {
		t.Fatalf("outbox = %s, %v", data, err)
	}
}

func TestModSendRefusesAStaleHeartbeat(t *testing.T) {
	now := time.Now()
	outbox := seedModState(t, now.Add(-time.Minute), "")
	if modSend("hive-x", "text", now) {
		t.Fatal("stale mod accepted the prompt")
	}
	if _, err := os.Stat(outbox); !os.IsNotExist(err) {
		t.Fatal("outbox written for a stale mod")
	}
}

func TestModResetAt(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	reset := now.Add(time.Hour)
	seedModState(t, now, reset.UTC().Format("2006-01-02T15:04:05.000Z07:00"))
	if at, ok := modResetAt("hive-x", now); !ok || at != reset.Unix() {
		t.Fatalf("reset = %d %v, want %d", at, ok, reset.Unix())
	}
}

func TestModDeliverMarksAMessageThatMayJoinTheTurn(t *testing.T) {
	now := time.Now()
	outbox := seedModState(t, now, "")
	if !modDeliver("abc", modMessage{Text: "bus", Join: true}, now) {
		t.Fatal("live mod refused the message")
	}
	data, err := os.ReadFile(outbox)
	if err != nil || !strings.Contains(string(data), `"join":true`) {
		t.Fatalf("outbox = %s, %v", data, err)
	}
}

func writeModState(t *testing.T, id, state string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(modDir(), id+".state.json"), []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestModResetEarlyNeedsALaterReadingFromAnotherSession(t *testing.T) {
	now := time.Now()
	seedModState(t, now, "")
	blocked := now.Add(-time.Minute).UnixMilli()
	writeModState(t, "abc", fmt.Sprintf(`{"session":"abc","at":%d,"blockedUntil":"2099-01-01T00:00:00.000Z","blockedWindow":"seven_day","blockedAt":%d}`, now.UnixMilli(), blocked))
	other := func(ratesAt int64, pct float64) string {
		return fmt.Sprintf(`{"session":"def","at":%d,"ratesAt":%d,"rateLimits":[{"kind":"seven_day","percentUsed":%v}]}`, now.UnixMilli(), ratesAt, pct)
	}
	for _, tc := range []struct {
		ratesAt int64
		pct     float64
		want    bool
	}{{blocked - 1, 0, false}, {blocked + 1, 100, false}, {blocked + 1, 0, true}} {
		writeModState(t, "def", other(tc.ratesAt, tc.pct))
		if got := modResetEarly("hive-x", now); got != tc.want {
			t.Errorf("ratesAt %d pct %v: got %v", tc.ratesAt-blocked, tc.pct, got)
		}
	}
}

func TestApplyModMeasureOnlyTakesNewerFigures(t *testing.T) {
	now := time.Now()
	seedModState(t, now, "")
	writeModState(t, "abc", fmt.Sprintf(`{"session":"abc","at":%d,"measuredAt":%d,"costUsd":3,"context":{"tokens":500,"percent":50}}`, now.UnixMilli(), now.UnixMilli()))
	older := SessionSnapshot{SessionID: "abc", CapturedAt: now.Add(-time.Minute), CtxPct: 10}
	if !applyModMeasure(&older, now) || older.CtxPct != 50 || older.CtxTokens != 500 || older.CostUSD != 3 {
		t.Fatalf("older snapshot = %+v", older)
	}
	newer := SessionSnapshot{SessionID: "abc", CapturedAt: now.Add(time.Minute), CtxPct: 10}
	if applyModMeasure(&newer, now) || newer.CtxPct != 10 {
		t.Fatalf("newer snapshot overwritten: %+v", newer)
	}
}

func TestModActivityReadsTheSameShapeAsTheTranscript(t *testing.T) {
	now := time.Now()
	seedModState(t, now, "")
	activity := `{"doing":{"name":"Bash","detail":"Run the tests"},"said":"all  green"}`
	if err := os.WriteFile(filepath.Join(modDir(), "abc.activity.json"), []byte(activity), 0o644); err != nil {
		t.Fatal(err)
	}
	if doing, said := modActivity("abc", now); doing != "Bash: Run the tests" || tidyParagraphs(said) != "all green" {
		t.Fatalf("doing %q said %q", doing, said)
	}
	if doing, _ := modActivity("abc", now.Add(time.Minute)); doing != "" {
		t.Fatal("activity from a dead mod was used")
	}
}
