package main

import (
	"regexp"
	"strings"
)

const (
	liveAskRunes   = 600
	liveAboutRunes = 300
)

var paragraphBreak = regexp.MustCompile(`\n[ \t]*\n`)

func closingQuestion(said string) (ask, about string) {
	paragraphs := paragraphBreak.Split(strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(said)), -1)
	last := paragraphs[len(paragraphs)-1]
	if !strings.HasSuffix(strings.TrimRight(last, "*_\"') \t"), "?") {
		return "", ""
	}
	if len(paragraphs) > 1 {
		about = clip(paragraphs[0], liveAboutRunes)
	}
	return clipMiddle(last, liveAskRunes, liveAskRunes/2), about
}

func tidyParagraphs(s string) string {
	paragraphs := paragraphBreak.Split(strings.TrimSpace(s), -1)
	for i, p := range paragraphs {
		paragraphs[i] = strings.Join(strings.Fields(p), " ")
	}
	return strings.Join(paragraphs, "\n\n")
}
