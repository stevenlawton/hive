package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func phoneCall(t *testing.T, path, key string, body any) (int, map[string]string) {
	t.Helper()
	data, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(data)))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	newServeMux().ServeHTTP(rec, req)
	out := map[string]string{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestPairingCodeWorksOnceAndDiesAfterWrongTries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	code, err := newPairCode(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, out := phoneCall(t, "/api/pair", "", map[string]string{"code": code})
	if status != 200 || out["key"] == "" {
		t.Fatalf("pair = %d %v", status, out)
	}
	if status, _ := phoneCall(t, "/api/pair", "", map[string]string{"code": code}); status != 403 {
		t.Fatalf("reused code = %d", status)
	}
	data, _ := os.ReadFile(phonePath())
	if strings.Contains(string(data), out["key"]) {
		t.Fatal("key stored in clear")
	}
	code, _ = newPairCode(time.Now())
	for range pairCodeTries {
		phoneCall(t, "/api/pair", "", map[string]string{"code": "nope"})
	}
	if status, _ := phoneCall(t, "/api/pair", "", map[string]string{"code": code}); status != 403 {
		t.Fatalf("code after wrong tries = %d", status)
	}
	code, _ = newPairCode(time.Now().Add(-time.Hour))
	if _, err := redeemPairCode(code, time.Now()); err == nil {
		t.Fatal("expired code accepted")
	}
}

func TestSay(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	code, _ := newPairCode(time.Now())
	key, err := redeemPairCode(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	old, oldPane, oldWait := publishedTabs.Load(), paneClaude, sayPickup
	t.Cleanup(func() { publishedTabs.Store(old); paneClaude, sayPickup = oldPane, oldWait })
	sayPickup = 200 * time.Millisecond
	publishedTabs.Store(&[]liveTab{{Panes: []livePane{{Session: "p"}}}})
	meta := claudeSessionMeta{SessionID: "s1", Status: "idle"}
	paneClaude = func(string) (claudeSessionMeta, bool) { return meta, true }
	say := map[string]string{"session": "p", "text": "carry on"}
	expect := func(want int, key string, body map[string]string) {
		t.Helper()
		if status, out := phoneCall(t, "/api/say", key, body); status != want {
			t.Fatalf("status = %d %v, want %d", status, out, want)
		}
	}
	expect(401, "", say)
	expect(401, "wrong", say)
	expect(404, key, map[string]string{"session": "other", "text": "x"})
	expect(503, key, say)

	if err := os.MkdirAll(modDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(modState{Session: "s1", At: time.Now().UnixMilli()})
	os.WriteFile(filepath.Join(modDir(), "s1.state.json"), state, 0o600)
	outbox := filepath.Join(modDir(), "s1.outbox.json")

	expect(504, key, say)
	if fileExists(outbox) {
		t.Fatal("undelivered message left behind")
	}

	got := make(chan modMessage, 1)
	go func() {
		for {
			if data, err := os.ReadFile(outbox); err == nil {
				var m modMessage
				if json.Unmarshal(data, &m) == nil {
					os.Remove(outbox)
					got <- m
					return
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	expect(200, key, say)
	if m := <-got; m.Text != "carry on" {
		t.Fatalf("delivered %q", m.Text)
	}

	os.WriteFile(outbox, []byte("{}"), 0o600)
	expect(409, key, say)
	os.Remove(outbox)
	meta.WaitingFor = "permission prompt"
	expect(409, key, say)
}

func TestAnswer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	code, _ := newPairCode(time.Now())
	key, err := redeemPairCode(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	old, oldPane, oldWait := publishedTabs.Load(), paneClaude, sayPickup
	t.Cleanup(func() { publishedTabs.Store(old); paneClaude, sayPickup = oldPane, oldWait })
	sayPickup = 200 * time.Millisecond
	publishedTabs.Store(&[]liveTab{{Panes: []livePane{{Session: "p"}}}})
	paneClaude = func(string) (claudeSessionMeta, bool) {
		return claudeSessionMeta{SessionID: "s1", Status: "waiting"}, true
	}
	send := func(want int, key, id string, answers map[string]string) {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"session": "p", "id": id, "answers": answers})
		req := httptest.NewRequest("POST", "/api/answer", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		apiAnswer(rec, req)
		if rec.Code != want {
			t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body, want)
		}
	}
	answers := map[string]string{"Push it?": "Push"}
	send(401, "wrong", "q1", answers)
	send(409, key, "q1", answers)

	if err := os.MkdirAll(modDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(modState{Session: "s1", At: time.Now().UnixMilli(), Asking: &modAsking{ID: "q1", Questions: []livePopup{{Question: "Push it?"}}}})
	if err := os.WriteFile(filepath.Join(modDir(), "s1.state.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	send(409, key, "old", answers)
	send(400, key, "q1", map[string]string{})
	send(504, key, "q1", answers)
	path := filepath.Join(modDir(), "s1.answer.json")
	if fileExists(path) {
		t.Fatal("undelivered answer left behind")
	}

	got := make(chan string, 1)
	go func() {
		for {
			if data, err := os.ReadFile(path); err == nil {
				os.Remove(path)
				got <- string(data)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	send(200, key, "q1", answers)
	if data := <-got; data != `{"answers":{"Push it?":"Push"},"id":"q1"}` {
		t.Fatalf("answer file = %s", data)
	}
}
