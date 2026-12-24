package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type usageWindow struct {
	Kind     string    `json:"kind"`
	Percent  float64   `json:"percent"`
	ResetsAt time.Time `json:"resetsAt"`
}

func currentUsage(now time.Time) []usageWindow {
	var newest modState
	paths, _ := filepath.Glob(filepath.Join(modDir(), "*.state.json"))
	for _, path := range paths {
		state, _ := readModState(strings.TrimSuffix(filepath.Base(path), ".state.json"), now)
		if len(state.RateLimits) > 0 && state.RatesAt > newest.RatesAt {
			newest = state
		}
	}
	windows := []usageWindow{}
	for _, limit := range newest.RateLimits {
		resets, err := time.Parse(time.RFC3339, limit.ResetsAt)
		if err == nil && resets.After(now) {
			windows = append(windows, usageWindow{limit.Kind, limit.PercentUsed, resets})
		}
	}
	return windows
}

func apiUsage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"windows": currentUsage(time.Now())})
}
