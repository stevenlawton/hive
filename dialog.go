package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	screenDialogPrefix = "screen-"
	dialogFooterLines  = 4
	dialogMaxLines     = 60
	dialogMaxKey       = 9
	dialogShownLines   = 30
)

var (
	dialogFooter = regexp.MustCompile(`(?i)esc to (cancel|reject)`)
	dialogOption = regexp.MustCompile(`^\s*(?:│\s*)?(❯\s*)?(\d{1,2})\.\s+(\S.*)$`)
	dialogTyped  = regexp.MustCompile(`(?i)^(type something|chat about this)`)
	dialogOnce   = regexp.MustCompile(`^(Yes$|No\b)`)
	dialogHeader = regexp.MustCompile(`^Ask · `)
)

type screenDialog struct {
	id    string
	popup livePopup
	keys  map[string]string
}

var paneScreen = func(session string) (string, error) {
	return tmuxOutput("capture-pane", "-p", "-t", tmuxPaneTarget(session))
}

var pressKey = func(session, key string) error {
	return tmuxRun("send-keys", "-t", tmuxPaneTarget(session), "-l", key)
}

func dialogLine(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "│"))
}

func ruleLine(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "───")
}

func parseDialog(screen string) (screenDialog, bool) {
	lines := strings.Split(strings.TrimRight(screen, " \n"), "\n")
	footer := -1
	for i, seen := len(lines)-1, 0; i >= 0 && seen < dialogFooterLines; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		seen++
		if dialogFooter.MatchString(lines[i]) {
			footer = i
			break
		}
	}

	var choices []liveChoice
	var numbers, under []string
	first, next, marked := -1, 0, 0
	for i := footer - 1; i >= 0 && footer-i < dialogMaxLines; i-- {
		m := dialogOption.FindStringSubmatch(lines[i])
		if m == nil {
			if text := dialogLine(lines[i]); text != "" && !ruleLine(lines[i]) {
				under = append(under, text)
			}
			continue
		}
		n, _ := strconv.Atoi(m[2])
		if next != 0 && n != next {
			return screenDialog{}, false
		}
		if strings.HasPrefix(m[3], "[") {
			return screenDialog{}, false
		}
		if m[1] != "" {
			marked++
		}
		slices.Reverse(under)
		choices = append(choices, liveChoice{Label: strings.TrimSpace(m[3]), Description: strings.Join(under, " ")})
		numbers = append(numbers, m[2])
		under, next = nil, n-1
		if n == 1 {
			first = i
			break
		}
	}
	if first < 0 || marked != 1 {
		return screenDialog{}, false
	}

	var question []string
	bounded, quoted := false, false
	for i := first - 1; i >= 0 && first-i < dialogMaxLines; i-- {
		if ruleLine(lines[i]) {
			bounded = true
			break
		}
		text := dialogLine(lines[i])
		if text != "" && !strings.HasPrefix(text, "╌") && !dialogHeader.MatchString(text) {
			bar := strings.HasPrefix(strings.TrimSpace(lines[i]), "│")
			if bar && quoted {
				question[len(question)-1] = text + " " + question[len(question)-1]
			} else {
				question = append(question, text)
			}
			quoted = bar
		}
	}
	if !bounded || len(question) == 0 {
		return screenDialog{}, false
	}
	slices.Reverse(question)
	slices.Reverse(choices)
	slices.Reverse(numbers)

	permission := choices[0].Label == "Yes" && strings.Contains(strings.Join(question, " "), "Do you want to")
	d := screenDialog{popup: livePopup{Question: strings.Join(question, "\n")}, keys: map[string]string{}}
	whole := []string{d.popup.Question}
	for i, c := range choices {
		whole = append(whole, numbers[i], c.Label, c.Description)
		if dialogTyped.MatchString(c.Label) {
			continue
		}
		if n, _ := strconv.Atoi(numbers[i]); n > dialogMaxKey || permission && !dialogOnce.MatchString(c.Label) {
			d.popup.More = true
			continue
		}
		d.popup.Choices = append(d.popup.Choices, c)
		d.keys[c.Label] = numbers[i]
	}
	if len(d.popup.Choices) == 0 {
		return screenDialog{}, false
	}
	d.id = screenDialogPrefix + secretHash(strings.Join(whole, "\x00"))[:16]
	return d, true
}

func screenTail(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, " \n"), "\n")
	return strings.Join(lines[max(0, len(lines)-dialogShownLines):], "\n")
}

func readDialog(session string) (screenDialog, bool) {
	screen, err := paneScreen(session)
	if err != nil {
		return screenDialog{}, false
	}
	return parseDialog(screen)
}
