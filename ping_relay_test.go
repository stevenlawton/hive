package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func relayFixture(t *testing.T) (sessions string, at time.Time, sent *[]string, relay func(after time.Duration)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	sessions = t.TempDir()
	at = time.Now().Truncate(time.Second)
	meta, _ := json.Marshal(claudeSessionMeta{SessionID: "s1", Status: "idle"})
	if err := os.WriteFile(filepath.Join(sessions, "1.json"), meta, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := savePing(ping{Session: "s1", Text: "need you", Cwd: "/x/repo", At: at.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	sent = &[]string{}
	relay = func(after time.Duration) {
		relayPings(sessions, at.Add(after), func(text string) error {
			*sent = append(*sent, text)
			return nil
		})
	}
	return sessions, at, sent, relay
}

func pollFrom(agent string, at time.Time) {
	r := httptest.NewRequest(http.MethodGet, "/api/needs", nil)
	r.Header.Set("User-Agent", agent)
	notePhonePoll(r, at)
}

func TestPingSeenByThePhoneStaysOffTelegram(t *testing.T) {
	_, at, sent, relay := relayFixture(t)
	pollFrom("Dalvik/2.1.0 (Linux; U; Android 15)", at.Add(20*time.Second))
	relay(30 * time.Second)
	relay(2 * time.Minute)
	if len(*sent) != 0 {
		t.Fatalf("sent %q", *sent)
	}
}

func TestUnseenPingGoesToTelegramOnce(t *testing.T) {
	_, at, sent, relay := relayFixture(t)
	pollFrom("Dalvik/2.1.0", at.Add(-time.Second))
	pollFrom("Dart/3.5 (dart:io)", at.Add(time.Second))
	pollFrom("Mozilla/5.0", at.Add(time.Second))
	relay(30 * time.Second)
	if len(*sent) != 0 {
		t.Fatal("sent before the phone had its minute")
	}
	relay(61 * time.Second)
	relay(2 * time.Minute)
	if len(*sent) != 1 || (*sent)[0] != "[repo] need you" {
		t.Fatalf("sent %q", *sent)
	}
	if err := savePing(ping{Session: "s1", Text: "again", Cwd: "/x/repo", At: at.Add(3 * time.Minute).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	relay(5 * time.Minute)
	if len(*sent) != 2 {
		t.Fatalf("a new ping was not sent: %q", *sent)
	}
}

func TestPingRelayRetriesAndSkips(t *testing.T) {
	sessions, at, sent, relay := relayFixture(t)
	relayPings(sessions, at.Add(61*time.Second), func(string) error { return errors.New("down") })
	relay(71 * time.Second)
	if len(*sent) != 1 {
		t.Fatalf("a failed send was not retried: %q", *sent)
	}

	_, _, sent, relay = relayFixture(t)
	relay(time.Hour)
	if len(*sent) != 0 {
		t.Fatalf("an old ping was sent: %q", *sent)
	}

	_, at, sent, relay = relayFixture(t)
	if err := clearPing("s1"); err != nil {
		t.Fatal(err)
	}
	relay(61 * time.Second)
	if len(*sent) != 0 {
		t.Fatalf("a cleared ping was sent: %q", *sent)
	}
}

func TestTelegramErrorsDoNotCarryTheToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o700)
	_ = os.WriteFile(filepath.Join(home, ".claude", "telegram.env"), []byte("export TELEGRAM_BOT_TOKEN=\"sekret\"\nTELEGRAM_CHAT_ID=1\n"), 0o600)
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { path = r.URL.Path }))
	defer func(old string) { telegramAPI = old }(telegramAPI)
	telegramAPI = srv.URL
	if err := sendTelegram("hi"); err != nil || path != "/botsekret/sendMessage" {
		t.Fatalf("path %q err %v", path, err)
	}
	srv.Close()
	if err := sendTelegram("hi"); err == nil || strings.Contains(err.Error(), "sekret") {
		t.Fatalf("err %v", err)
	}
}
