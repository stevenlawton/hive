package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var hostRun = func(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

type cleanJob struct {
	What    string `json:"what,omitempty"`
	Running bool   `json:"running"`
	Result  string `json:"result,omitempty"`
	Failed  bool   `json:"failed"`
}

var cleaning struct {
	sync.Mutex
	job cleanJob
}

var cleaners = map[string]func(context.Context) (string, error){
	"docker": pruneDocker,
	"go":     cleanGoCache,
}

func pruneDocker(ctx context.Context) (string, error) {
	out, err := hostRun(ctx, "docker", "system", "prune", "-f")
	if err != nil {
		return "", fmt.Errorf("%s", lastLine(out, err))
	}
	return lastLine(out, nil), nil
}

func cleanGoCache(ctx context.Context) (string, error) {
	before := goCacheSize(ctx)
	if out, err := hostRun(ctx, "go", "clean", "-cache"); err != nil {
		return "", fmt.Errorf("%s", lastLine(out, err))
	}
	return fmt.Sprintf("Freed %.1f GB", float64(max(0, before-goCacheSize(ctx)))/(1<<30)), nil
}

func lastLine(out string, err error) string {
	if out == "" {
		if err != nil {
			return err.Error()
		}
		return "Done."
	}
	return out[strings.LastIndex(out, "\n")+1:]
}

func goCacheSize(ctx context.Context) int64 {
	dir, err := hostRun(ctx, "go", "env", "GOCACHE")
	if err != nil || dir == "" {
		return 0
	}
	out, _ := hostRun(ctx, "du", "-sb", dir)
	first, _, _ := strings.Cut(lastLine(out, nil), "\t")
	size, _ := strconv.ParseInt(first, 10, 64)
	return size
}

type dockerUse struct {
	Type        string `json:"Type"`
	Size        string `json:"Size"`
	Reclaimable string `json:"Reclaimable"`
}

type hostProcess struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

type hostDetail struct {
	Docker    []dockerUse   `json:"docker"`
	Stopped   []string      `json:"stopped"`
	GoCache   int64         `json:"goCache"`
	Processes []hostProcess `json:"processes"`
}

func readHostDetail(ctx context.Context) hostDetail {
	d := hostDetail{Docker: []dockerUse{}, Stopped: []string{}, Processes: []hostProcess{}}
	if out, err := hostRun(ctx, "docker", "system", "df", "--format", "{{json .}}"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			var use dockerUse
			if json.Unmarshal([]byte(line), &use) == nil && use.Type != "" {
				d.Docker = append(d.Docker, use)
			}
		}
	}
	if out, err := hostRun(ctx, "docker", "ps", "-a", "--filter", "status=exited", "--filter", "status=created", "--filter", "status=dead", "--format", "{{.Names}}"); err == nil {
		d.Stopped = append(d.Stopped, strings.Fields(out)...)
	}
	d.GoCache = goCacheSize(ctx)
	if out, err := hostRun(ctx, "ps", "-eo", "rss=,comm=", "--sort=-rss"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			kb, name, _ := strings.Cut(strings.TrimSpace(line), " ")
			if n, err := strconv.ParseInt(kb, 10, 64); err == nil && len(d.Processes) < 5 {
				d.Processes = append(d.Processes, hostProcess{Name: strings.TrimSpace(name), Bytes: n * 1024})
			}
		}
	}
	return d
}

func apiHostDetail(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	writeJSON(w, 200, readHostDetail(ctx))
}

func currentClean() cleanJob {
	cleaning.Lock()
	defer cleaning.Unlock()
	return cleaning.job
}

func apiCleanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, currentClean())
}

func apiClean(w http.ResponseWriter, r *http.Request) {
	if !pairedKey(r) {
		writeJSON(w, 401, map[string]string{"error": "this device is not paired"})
		return
	}
	var body struct {
		What string `json:"what"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&body); err != nil || cleaners[body.What] == nil {
		writeJSON(w, 400, map[string]string{"error": "unknown clean-up"})
		return
	}
	cleaning.Lock()
	defer cleaning.Unlock()
	if cleaning.job.Running {
		writeJSON(w, 409, map[string]string{"error": "a clean-up is already running"})
		return
	}
	cleaning.job = cleanJob{What: body.What, Running: true}
	go func(clean func(context.Context) (string, error)) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		result, err := clean(ctx)
		cleaning.Lock()
		defer cleaning.Unlock()
		cleaning.job.Running, cleaning.job.Result = false, result
		if err != nil {
			cleaning.job.Failed, cleaning.job.Result = true, err.Error()
		}
	}(cleaners[body.What])
	writeJSON(w, 202, cleaning.job)
}
