package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageComesFromTheNewestReadingAndSkipsExpiredWindows(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	os.MkdirAll(modDir(), 0o700)
	write := func(name, body string) {
		os.WriteFile(filepath.Join(modDir(), name+".state.json"), []byte(body), 0o600)
	}
	write("old", `{"session":"old","ratesAt":1,"rateLimits":[{"kind":"five_hour","percentUsed":10,"resetsAt":"2999-01-01T00:00:00Z"}]}`)
	write("new", `{"session":"new","ratesAt":2,"rateLimits":[{"kind":"five_hour","percentUsed":67,"resetsAt":"2999-01-01T00:00:00Z"},{"kind":"seven_day","percentUsed":7,"resetsAt":"2000-01-01T00:00:00Z"}]}`)

	got := currentUsage(time.Now())
	if len(got) != 1 || got[0].Percent != 67 {
		t.Fatalf("usage = %+v", got)
	}
}
