package main

import "testing"

func TestClosingQuestion(t *testing.T) {
	ask, about := closingQuestion("The back swipe now **closes** panels.\n\n- tested\n\nDo you want me to merge `split-3`\ninto main?\n")
	if ask != "Do you want me to merge split-3 into main?" || about != "The back swipe now closes panels." {
		t.Fatalf("ask %q about %q", ask, about)
	}
	if ask, about := closingQuestion("Shall I go on?"); ask != "Shall I go on?" || about != "" {
		t.Fatalf("lone question: ask %q about %q", ask, about)
	}
	if ask, _ := closingQuestion("Why did it fail? A stale lock.\n\nFixed."); ask != "" {
		t.Fatalf("not waiting on an answer: %q", ask)
	}
	if ask, _ := closingQuestion(""); ask != "" {
		t.Fatalf("empty: %q", ask)
	}
}
