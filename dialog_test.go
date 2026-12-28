package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const questionScreen = `❯ Yes

────────────────────────────────────────────────────────────────────────────────
  Ask · Push main

  │ Push local main to GitHub (example/repo)? It sends 209
  │ commits, fast-forward only.
  ❯ 1. Push main (Recommended)
       Gets an off-machine copy of the code on GitHub.
    2. Don't push
       Main stays only on this machine.
    3. Type something else

  ↑/↓ to navigate · enter to select · esc to cancel
───────────────────────────────────────────────────────── Example session ─
`

const permissionScreen = `● Creating empty file probe-file.txt in working directory
  ⎿  $ touch probe-file.txt
────────────────────────────────────────────────────────────────────────────────
 Bash command
 Create empty file probe-file.txt in working directory
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 touch probe-file.txt
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and always allow access to
      /tmp/probe from this project
   3. Yes, and switch to auto mode · auto mode handles these prompts for you
   4. No
 tab to amend · ctrl+x r to report unwanted prompt · esc to cancel
`

func TestParseDialogReadsAQuestion(t *testing.T) {
	d, ok := parseDialog(questionScreen)
	if !ok {
		t.Fatal("not read")
	}
	if d.popup.Question != "Push local main to GitHub (example/repo)? It sends 209 commits, fast-forward only." {
		t.Errorf("question %q", d.popup.Question)
	}
	if len(d.popup.Choices) != 2 || d.popup.Choices[0].Description != "Gets an off-machine copy of the code on GitHub." {
		t.Errorf("choices %+v", d.popup.Choices)
	}
	if d.keys["Push main (Recommended)"] != "1" || d.keys["Don't push"] != "2" {
		t.Errorf("keys %v", d.keys)
	}
}

func TestParseDialogLeavesLastingPermissionsAtTheDesk(t *testing.T) {
	d, ok := parseDialog(permissionScreen)
	if !ok {
		t.Fatal("not read")
	}
	var labels []string
	for _, c := range d.popup.Choices {
		labels = append(labels, c.Label)
	}
	if strings.Join(labels, "|") != "Yes|No" || d.keys["No"] != "4" || !d.popup.More {
		t.Errorf("labels %v keys %v", labels, d.keys)
	}
	if !strings.Contains(d.popup.Question, "touch probe-file.txt") {
		t.Errorf("command missing from %q", d.popup.Question)
	}
}

func TestParseDialogKeepsOrdinaryChoicesAndSingleKeys(t *testing.T) {
	screen := "────\n When should it run?\n ❯ 1. Always\n"
	for i := 2; i <= 10; i++ {
		screen += fmt.Sprintf("   %d. Option %d\n", i, i)
	}
	d, ok := parseDialog(screen + " enter to select · esc to cancel\n")
	if !ok || d.keys["Always"] != "1" {
		t.Fatalf("an ordinary choice was dropped: %v %v", ok, d.keys)
	}
	if _, offered := d.keys["Option 10"]; offered || !d.popup.More {
		t.Errorf("keys %v more %v", d.keys, d.popup.More)
	}
}

func TestParseDialogIgnoresOtherScreens(t *testing.T) {
	for name, screen := range map[string]string{
		"a list in the chat":  "Options:\n  1. Red\n  2. Blue\n❯ \n",
		"no marked choice":    "────\n Pick\n   1. Red\n esc to cancel\n",
		"question scrolled":   " ❯ 1. Red\n   2. Blue\n esc to cancel\n",
		"tick boxes":          "────\n Pick\n ❯ 1. [ ] Red\n   2. [ ] Blue\n esc to cancel\n",
		"footer far above it": "────\n Pick\n ❯ 1. Red\n esc to cancel\na\nb\nc\nd\n",
	} {
		if d, ok := parseDialog(screen); ok {
			t.Errorf("%s was read as %+v", name, d.popup)
		}
	}
}

func TestAnswerAPopupReadFromTheScreen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	code, _ := newPairCode(time.Now())
	key, err := redeemPairCode(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	old, oldPane, oldScreen, oldPress, oldWait := publishedTabs.Load(), paneClaude, paneScreen, pressKey, sayPickup
	t.Cleanup(func() {
		publishedTabs.Store(old)
		paneClaude, paneScreen, pressKey, sayPickup = oldPane, oldScreen, oldPress, oldWait
	})
	sayPickup = 200 * time.Millisecond
	publishedTabs.Store(&[]liveTab{{Panes: []livePane{{Session: "p"}}}})
	paneClaude = func(string) (claudeSessionMeta, bool) {
		return claudeSessionMeta{SessionID: "s1", Status: "waiting"}, true
	}
	screen, pressed, stuck := questionScreen, "", false
	paneScreen = func(string) (string, error) { return screen, nil }
	pressKey = func(_, k string) error {
		pressed += k
		if !stuck {
			screen = "done\n"
		}
		return nil
	}
	d, _ := parseDialog(questionScreen)
	send := func(want int, key, id, label string) {
		t.Helper()
		body := map[string]any{"session": "p", "id": id, "answers": map[string]string{d.popup.Question: label}}
		if status, out := phoneCall(t, "/api/answer", key, body); status != want {
			t.Fatalf("status = %d %v, want %d", status, out, want)
		}
	}
	send(401, "", d.id, "Don't push")
	send(409, key, screenDialogPrefix+"stale", "Don't push")
	send(400, key, d.id, "Type something else")
	if pressed != "" {
		t.Fatalf("pressed %q for a refused answer", pressed)
	}
	send(200, key, d.id, "Don't push")
	if pressed != "2" {
		t.Fatalf("pressed %q", pressed)
	}
	send(409, key, d.id, "Don't push")
	screen, stuck = questionScreen, true
	send(504, key, d.id, "Don't push")
}
