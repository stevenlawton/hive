package ui

import (
	"strings"
	"testing"
)

func cellBackgrounds(line string) []string {
	carry := newSGRCarry()
	var out []string
	for line != "" {
		if loc := sgrSeqRe.FindStringIndex(line); loc != nil && loc[0] == 0 {
			carry.Consume(line[:loc[1]])
			line = line[loc[1]:]
			continue
		}
		if strings.HasPrefix(line, "\x1b[K") {
			break
		}
		out = append(out, carry.bg)
		line = line[1:]
	}
	return out
}

func TestTintSurvivesEveryReturnToDefaultBackground(t *testing.T) {
	const tint = "\x1b[48;5;58m"
	for name, line := range map[string]string{
		"default background": "\x1b[48;5;22mab\x1b[49mcd",
		"carried default":    "\x1b[49mcd",
		"bare reset":         "\x1b[48;5;22mab\x1b[mcd",
		"reset then colour":  "\x1b[48;5;22mab\x1b[0;1mcd",
		"both defaults":      "\x1b[48;5;22mab\x1b[39;49mcd",
	} {
		for i, bg := range cellBackgrounds(tintedLine(line, 8, tint)) {
			if bg == "" {
				t.Errorf("%s: cell %d lost the tint", name, i)
			}
		}
	}
}

func TestTintLeavesHighlightsAlone(t *testing.T) {
	got := cellBackgrounds(tintedLine("\x1b[48;5;22mab\x1b[38;5;0mcd", 4, "\x1b[48;5;58m"))
	for i, bg := range got {
		if bg != "48;5;22" {
			t.Errorf("cell %d: background %q", i, bg)
		}
	}
}
