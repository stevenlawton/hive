package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAPIActionNeedsPairing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	post := func(key, body string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(body))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		apiAction(w, r)
		return w.Code
	}
	if code := post("", `{"action":"wake"}`); code != 401 {
		t.Fatalf("unpaired got %d", code)
	}
	code, err := newPairCode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	key, err := redeemPairCode(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]int{
		`{"action":"save"}`:                        400,
		`{"action":"restart","session":"hive-no"}`: 404,
		`{"action":"fresh","repo":"nope"}`:         404,
	} {
		if got := post(key, body); got != want {
			t.Fatalf("%s got %d, want %d", body, got, want)
		}
	}
}

func TestQueueSleepDoesNotRepeatSessions(t *testing.T) {
	store := newSleepStore(t.TempDir())
	targets := []SavedSession{{Name: "hive-a"}, {Name: "hive-a+2"}}
	for range 2 {
		if err := queueSleep(store, "a", targets); err != nil {
			t.Fatal(err)
		}
	}
	got := liveSleepers(store)
	if len(got) != 1 || got[0].Draining != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestSleepLeavesBotDrivenSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	registry := `{"demo":{"session_id":"abc","driver":"telegram"},"idle":{"session_id":"def","driver":"desktop"}}`
	if err := os.WriteFile(bridgeFilePath(), []byte(registry), 0o600); err != nil {
		t.Fatal(err)
	}
	got := botSessions([]Repo{{DirName: "demo"}, {DirName: "idle"}})
	if len(got) != 1 || !got[TmuxSessionName("demo", true)] {
		t.Fatalf("got %v", got)
	}
}

func TestSleepAndWakeOneSession(t *testing.T) {
	store := newSleepStore(t.TempDir())
	all := map[string]*sleepingRepo{"a": {
		Closed:   []SavedSession{{Name: "hive-a", ClaudeID: "one"}, {Name: "hive-a+2", ClaudeID: "two"}},
		Draining: []drainingSession{{Name: "hive-a+3"}},
	}}
	if err := store.Save(all); err != nil {
		t.Fatal(err)
	}
	var started []string
	woken, err := wakeSessions(store, "a", "two", func(string) bool { return false }, func(s SavedSession) error {
		started = append(started, s.Name)
		return nil
	})
	if err != nil || woken != 1 || started[0] != "hive-a+2" {
		t.Fatalf("woken %d %v %v", woken, started, err)
	}
	left := store.Load()["a"]
	if len(left.Closed) != 1 || len(left.Draining) != 1 {
		t.Fatalf("left %+v", left)
	}
	if store.asleep(SavedSession{Name: "hive-a", ClaudeID: "new"}) {
		t.Fatal("a new conversation reusing the name counts as asleep")
	}
	if err := cancelSleep(store, "a"); err != nil {
		t.Fatal(err)
	}
	if left = store.Load()["a"]; len(left.Closed) != 1 || len(left.Draining) != 0 {
		t.Fatalf("cancel left %+v", left)
	}
}
