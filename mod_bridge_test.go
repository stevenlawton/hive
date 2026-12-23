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
