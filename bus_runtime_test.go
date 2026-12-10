package main

import (
	"testing"

	"github.com/stevenlawton/hive/bus"
)

func TestPrevID(t *testing.T) {
	all := []bus.Announcement{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	for id, want := range map[string]string{"a": "", "b": "a", "c": "b", "zz": ""} {
		if got := prevID(all, id); got != want {
			t.Errorf("prevID(%q) = %q, want %q", id, got, want)
		}
	}
}
