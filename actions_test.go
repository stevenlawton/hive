package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAPIActionNeedsPairing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	post := func(key, body string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(body))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		apiAction(w, r)
		return w.Code
	}
	if code := post("", `{"action":"save"}`); code != 401 {
		t.Fatalf("unpaired got %d", code)
	}
	code, err := newPairCode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	key, err := redeemPairCode(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]int{
		`{"action":"kill"}`:                        400,
		`{"action":"restart","session":"hive-no"}`: 404,
		`{"action":"fresh","repo":"nope"}`:         404,
	} {
		if got := post(key, body); got != want {
			t.Fatalf("%s got %d, want %d", body, got, want)
		}
	}
}

func TestQueueSleepDoesNotRepeatSessions(t *testing.T) {
	store := newSleepStore(t.TempDir())
	targets := []SavedSession{{Name: "hive-a"}, {Name: "hive-a+2"}}
	for range 2 {
		if err := queueSleep(store, "a", targets); err != nil {
			t.Fatal(err)
		}
	}
	got := liveSleepers(store)
	if len(got) != 1 || got[0].Draining != 2 {
		t.Fatalf("got %+v", got)
	}
}
