package main

import (
	"testing"
	"time"
)

func TestDiskAlert(t *testing.T) {
	var w diskWatch
	at := time.Unix(1000, 0)
	read := func(freeGB uint64) string {
		at = at.Add(time.Minute)
		needs := w.add(nil, &hostUsage{Used: (400 - freeGB) << 30, Total: 400 << 30}, at)
		if len(needs) == 0 {
			return ""
		}
		return needs[0].WaitingFor
	}
	low, critical := "Disk is nearly full: under 25 GB free", "Disk is almost out: under 10 GB free"
	for _, step := range []struct {
		free uint64
		want string
	}{{60, ""}, {24, low}, {27, low}, {9, critical}, {12, critical}, {16, low}, {31, ""}} {
		if got := read(step.free); got != step.want {
			t.Fatalf("%d GB free: got %q, want %q", step.free, got, step.want)
		}
	}
}
