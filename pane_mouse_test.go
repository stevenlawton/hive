package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSgrMouseSeq(t *testing.T) {
	if got := sgrMouseSeq(0, 5, 3, false); got != "\x1b[<0;5;3M" {
		t.Fatalf("press: %q", got)
	}
	if got := sgrMouseSeq(32, 5, 3, false); got != "\x1b[<32;5;3M" {
		t.Fatalf("drag: %q", got)
	}
	if got := sgrMouseSeq(0, 5, 3, true); got != "\x1b[<0;5;3m" {
		t.Fatalf("release: %q", got)
	}
}

func TestModCode(t *testing.T) {
	if got := modCode(tea.ModShift | tea.ModCtrl); got != 20 {
		t.Fatalf("got %d", got)
	}
}
