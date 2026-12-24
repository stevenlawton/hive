package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCleanUpNeedsPairingRunsOneFixedCommandAndReportsFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	release, ran := make(chan struct{}), make(chan []string, 4)
	was := hostRun
	defer func() { hostRun = was }()
	hostRun = func(_ context.Context, name string, args ...string) (string, error) {
		ran <- append([]string{name}, args...)
		<-release
		return "permission denied", errors.New("exit 1")
	}
	key := pairTestPhone(t)
	post := func(key, body string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/clean", strings.NewReader(body))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		apiClean(w, r)
		return w.Code
	}

	if code := post("", `{"what":"docker"}`); code != 401 {
		t.Fatalf("unpaired = %d, want 401", code)
	}
	if code := post(key, `{"what":"rm"}`); code != 400 {
		t.Fatalf("unknown clean-up = %d, want 400", code)
	}
	if code := post(key, `{"what":"docker"}`); code != 202 {
		t.Fatalf("docker = %d, want 202", code)
	}
	if got := <-ran; !slices.Equal(got, []string{"docker", "system", "prune", "-f"}) {
		t.Fatalf("ran %v", got)
	}
	if code := post(key, `{"what":"go"}`); code != 409 {
		t.Fatalf("second job = %d, want 409", code)
	}
	close(release)
	for deadline := time.Now().Add(2 * time.Second); currentClean().Running; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("job never finished")
		}
	}
	if job := currentClean(); !job.Failed || job.Result != "permission denied" {
		t.Fatalf("job = %+v", job)
	}
}

func pairTestPhone(t *testing.T) string {
	t.Helper()
	code, err := newPairCode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	key, err := redeemPairCode(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return key
}
