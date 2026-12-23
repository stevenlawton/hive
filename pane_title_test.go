package main

import (
	"maps"
	"testing"
)

func TestParsePaneTitles(t *testing.T) {
	out := "hive-a\t✳ Pane titles\n" +
		"hive-b\t⠂ Working on it\n" +
		"hive-c\t✳ Claude Code\n" +
		"hive-d\thulk\n" +
		"hive-e\t\n"
	want := map[string]string{"hive-a": "Pane titles", "hive-b": "Working on it"}
	if got := parsePaneTitles(out); !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
