package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stevenlawton/hive/bus"
)

func TestFeedMergesBusAndDirectMessagesNewestFirst(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now()
	store, err := bus.OpenStore(bus.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	store.Append(bus.Announcement{ID: "b1", From: "wt:repo", At: now.Add(-time.Minute), Headline: "on the bus"})
	os.MkdirAll(modDir(), 0o700)
	write := func(m sentMessage) string {
		data, _ := json.Marshal(m)
		path := filepath.Join(modDir(), m.ID+".message.json")
		os.WriteFile(path, data, 0o600)
		return path
	}
	write(sentMessage{ID: "d1", Session: "s1", At: now.UnixMilli(), To: "peer", Summary: "short", Text: "long"})
	old := write(sentMessage{ID: "d0", Session: "s1", At: now.Add(-feedLife - time.Hour).UnixMilli()})

	pane := feedPane{"hive-repo", "Title"}
	got := feed(now, map[string]feedPane{"hive-repo": pane}, map[string]feedPane{"s1": pane})
	if len(got) != 2 || got[0].ID != "d1" || got[0].Text != "short" || got[0].Body != "long" || got[0].From != "Title" {
		t.Fatalf("feed = %+v", got)
	}
	if got[1].From != "Title" || got[1].Key != "hive-repo" {
		t.Fatalf("bus sender = %+v", got[1])
	}
	if fileExists(old) {
		t.Fatal("old message kept")
	}
}
