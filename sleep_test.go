package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSessionsOfRepoTakesOnlyThatReposHiveSessions(t *testing.T) {
	root := t.TempDir()
	app, wt, other := filepath.Join(root, "app"), filepath.Join(root, "app", "wt"), filepath.Join(root, "other")
	for _, d := range []string{wt, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repos := []Repo{{DirName: "app", Path: app}, {DirName: "app-wt-x", Path: wt, IsWorktree: true, Parent: "app"}, {DirName: "other", Path: other}}
	st := SavedState{Sessions: []SavedSession{
		{Name: "hive-app", Cwd: app},
		{Name: "hive-app-resume", Cwd: app},
		{Name: "hive-app-wt-x+2", Cwd: wt},
		{Name: "syncthing", Cwd: wt},
		{Name: "hive-tg-app", Cwd: app},
		{Name: "hive-rc-app", Cwd: app},
		{Name: "hive-other", Cwd: other},
	}}

	var got []string
	for _, s := range sessionsOfRepo(st, repos, "app", map[string]bool{"hive-rc-app": true}) {
		got = append(got, s.Name)
	}

	if want := "hive-app,hive-app-resume,hive-app-wt-x+2"; strings.Join(got, ",") != want {
		t.Errorf("got %v", got)
	}
}

func TestNextDrainStep(t *testing.T) {
	now := time.Now()
	asked := drainingSession{Asked: now.Add(-time.Minute)}
	idle := func(since time.Duration) sessionState {
		return sessionState{live: true, claude: true, status: "idle", changed: now.Add(-since)}
	}
	busy := sessionState{live: true, claude: true, status: "busy"}
	prompting := sessionState{live: true, claude: true, status: "busy", waiting: "permission"}

	for name, c := range map[string]struct {
		d    drainingSession
		s    sessionState
		want drainStep
	}{
		"idle and never asked":    {drainingSession{}, idle(time.Second), drainClose},
		"busy is asked":           {drainingSession{}, busy, drainAsk},
		"busy is asked only once": {asked, busy, drainWait},
		"permission prompt":       {drainingSession{}, prompting, drainWait},
		"just went idle":          {asked, idle(time.Second), drainWait},
		"settled after asking":    {asked, idle(20 * time.Second), drainClose},
		"idle from before asking": {asked, idle(2 * time.Minute), drainWait},
		"already gone":            {asked, sessionState{}, drainGone},
	} {
		if got, _ := nextDrainStep(c.d, kindClaude, c.s, now); got != c.want {
			t.Errorf("%s: step %d, want %d", name, got, c.want)
		}
	}
}

func TestDrainRecordsBeforeKillingAndKeepsBusyOnes(t *testing.T) {
	store := newSleepStore(t.TempDir())
	if err := store.Save(map[string]*sleepingRepo{"app": {Draining: []drainingSession{{Name: "hive-app"}, {Name: "hive-app+2"}}}}); err != nil {
		t.Fatal(err)
	}
	var asked []string
	ops := sleepOps{
		current: func() (SavedState, error) {
			return SavedState{Sessions: []SavedSession{
				{Name: "hive-app", Kind: kindClaude, ClaudeID: "one"},
				{Name: "hive-app+2", Kind: kindClaude, ClaudeID: "two"},
			}}, nil
		},
		state: func(name string) sessionState {
			status := "idle"
			if name == "hive-app+2" {
				status = "busy"
			}
			return sessionState{live: true, claude: true, status: status}
		},
		ask: func(name string) { asked = append(asked, name) },
		kill: func(name string) error {
			if !store.asleep(SavedSession{Name: name}) {
				t.Errorf("%s killed before it was recorded", name)
			}
			return nil
		},
	}

	closed, err := drainRepo(store, "app", ops, time.Now())

	if err != nil || !slices.Equal(closed, []string{"hive-app"}) || !slices.Equal(asked, []string{"hive-app+2"}) {
		t.Fatalf("closed %v asked %v err %v", closed, asked, err)
	}
	entry := store.Load()["app"]
	if len(entry.Closed) != 1 || entry.Closed[0].ClaudeID != "one" || len(entry.Draining) != 1 || entry.Draining[0].Asked.IsZero() {
		t.Errorf("entry = %+v", entry)
	}
}

func TestDrainClosesEveryIdleSessionInOnePass(t *testing.T) {
	store := newSleepStore(t.TempDir())
	names := []string{"hive-app", "hive-app+2", "hive-app+3"}
	entry := &sleepingRepo{}
	var st SavedState
	for _, n := range names {
		entry.Draining = append(entry.Draining, drainingSession{Name: n})
		st.Sessions = append(st.Sessions, SavedSession{Name: n, Kind: kindShell})
	}
	if err := store.Save(map[string]*sleepingRepo{"app": entry}); err != nil {
		t.Fatal(err)
	}

	closed, err := drainRepo(store, "app", sleepOps{
		current: func() (SavedState, error) { return st, nil },
		state:   func(string) sessionState { return sessionState{live: true} },
		kill:    func(string) error { return nil },
	}, time.Now())

	if got := store.Load()["app"]; err != nil || !slices.Equal(closed, names) || len(got.Closed) != 3 || len(got.Draining) != 0 {
		t.Errorf("closed %v entry %+v err %v", closed, got, err)
	}
}

func TestWakeKeepsWhatFailedAndAvoidsTakenNames(t *testing.T) {
	store := newSleepStore(t.TempDir())
	if err := store.Save(map[string]*sleepingRepo{"app": {Closed: []SavedSession{{Name: "hive-app"}, {Name: "hive-gone"}}}}); err != nil {
		t.Fatal(err)
	}
	var started []string

	woken, err := wakeRepo(store, "app", func(n string) bool { return n == "hive-app" }, func(s SavedSession) error {
		if s.Name == "hive-gone" {
			return errors.New("folder is gone")
		}
		started = append(started, s.Name)
		return nil
	})

	if woken != 1 || err == nil || !slices.Equal(started, []string{"hive-app+2"}) {
		t.Fatalf("woken %d started %v err %v", woken, started, err)
	}
	if left := store.Load()["app"].Closed; len(left) != 1 || left[0].Name != "hive-gone" {
		t.Errorf("left = %+v", left)
	}
}
