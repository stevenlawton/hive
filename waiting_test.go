package main

import "testing"

func TestOnlyOpenTicketsAtAHumanGateWait(t *testing.T) {
	got := gatesIn("r", []Todo{
		{ID: "a", State: StatePlanReview},
		{ID: "b", State: StateTriage},
		{ID: "c", State: StateTriage, Done: true},
		{ID: "d", State: StatePlanReview, Deferred: true},
		{ID: "e"},
	})
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("gates = %+v", got)
	}
}

func TestClipMiddleKeepsTheEnd(t *testing.T) {
	if got := clipMiddle("aaaaaaaaaa shall I?", 10, 2); got != "aaaaaaaa … I?" {
		t.Fatalf("got %q", got)
	}
}
