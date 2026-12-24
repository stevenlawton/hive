package main

import (
	"net/http"
	"os"
	"path/filepath"
)

type gate struct {
	Repo    string `json:"repo"`
	ID      string `json:"id"`
	Subject string `json:"subject"`
	Kind    string `json:"kind"`
}

var gateKinds = map[string]string{StatePlanReview: "plan to review", StateTriage: "build to triage"}

func gatesIn(repo string, todos []Todo) []gate {
	var out []gate
	for _, t := range todos {
		if kind := gateKinds[t.State]; kind != "" && !t.Done && !t.Deferred {
			out = append(out, gate{Repo: repo, ID: t.ID, Subject: t.Subject, Kind: kind})
		}
	}
	return out
}

func apiGates(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	gates := []gate{}
	for _, repo := range DiscoverRepos(cfg) {
		gates = append(gates, gatesIn(repo.DirName, loadTodos(repo.Path))...)
	}
	writeJSON(w, 200, map[string]any{"gates": gates})
}
