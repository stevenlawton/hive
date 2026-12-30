package main

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pairCodeLife  = 5 * time.Minute
	pairCodeTries = 5
	sayLimit      = 8000
)

var sayPickup = 5 * time.Second

type phoneStore struct {
	Code    string   `json:"code,omitempty"`
	Expires int64    `json:"expires,omitempty"`
	Tries   int      `json:"tries,omitempty"`
	Keys    []string `json:"keys,omitempty"`
}

var phoneMu sync.Mutex

var paneClaude = func(session string) (claudeSessionMeta, bool) {
	out, err := tmuxOutput("display-message", "-p", "-t", tmuxPaneTarget(session), "#{pane_pid}")
	if err != nil {
		return claudeSessionMeta{}, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return claudeSessionMeta{}, false
	}
	return findClaudeUnder(pid, sessionsDir())
}

func phonePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "hive", "phone.json")
}

func loadPhones() (phoneStore, error) {
	var s phoneStore
	data, err := os.ReadFile(phonePath())
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(data, &s)
}

func savePhones(s phoneStore) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(phonePath()), 0o700); err != nil {
		return err
	}
	tmp := phonePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, phonePath())
}

func secretHash(secret string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))
}

func newPairCode(now time.Time) (string, error) {
	phoneMu.Lock()
	defer phoneMu.Unlock()
	s, err := loadPhones()
	if err != nil {
		return "", err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n)
	s.Code, s.Expires, s.Tries = secretHash(code), now.Add(pairCodeLife).Unix(), 0
	return code, savePhones(s)
}

func redeemPairCode(code string, now time.Time) (string, error) {
	phoneMu.Lock()
	defer phoneMu.Unlock()
	s, err := loadPhones()
	if err != nil {
		return "", err
	}
	refused := fmt.Errorf("that code is wrong or has expired; run `hive pair` for a new one")
	if s.Code == "" || now.Unix() > s.Expires {
		return "", refused
	}
	if subtle.ConstantTimeCompare([]byte(secretHash(code)), []byte(s.Code)) != 1 {
		if s.Tries++; s.Tries >= pairCodeTries {
			s.Code = ""
		}
		if err := savePhones(s); err != nil {
			return "", err
		}
		return "", refused
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	key := base64.RawURLEncoding.EncodeToString(raw)
	s.Code, s.Expires, s.Tries = "", 0, 0
	s.Keys = append(s.Keys, secretHash(key))
	return key, savePhones(s)
}

func pairedKey(r *http.Request) bool {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || key == "" {
		return false
	}
	phoneMu.Lock()
	defer phoneMu.Unlock()
	s, err := loadPhones()
	return err == nil && slices.Contains(s.Keys, secretHash(key))
}

func apiPair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request body"})
		return
	}
	key, err := redeemPairCode(strings.TrimSpace(body.Code), time.Now())
	if err != nil {
		writeJSON(w, 403, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"key": key})
}

func publishedPane(session string) bool {
	if isRemoteSession(session) {
		return false
	}
	has := func(tabs []liveTab) bool {
		return slices.ContainsFunc(tabs, func(t liveTab) bool {
			return slices.ContainsFunc(t.Panes, func(p livePane) bool { return p.Session == session })
		})
	}
	if published := publishedTabs.Load(); published != nil && has(*published) {
		return true
	}
	tabs, ok := currentTabs()
	return ok && has(tabs)
}

func apiSay(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, message string) {
		writeJSON(w, code, map[string]string{"error": message})
	}
	if !pairedKey(r) {
		fail(401, "this device is not paired")
		return
	}
	var body struct {
		Session string `json:"session"`
		Text    string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		fail(400, "bad request body")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > sayLimit {
		fail(400, "a reply needs some text, and no more than 8000 characters")
		return
	}
	if !publishedPane(body.Session) {
		fail(404, "that pane is not open in hive")
		return
	}
	meta, ok := paneClaude(body.Session)
	if !ok || meta.SessionID == "" {
		fail(404, "there is no Claude in that pane")
		return
	}
	if meta.WaitingFor != "" || meta.Status == "waiting" {
		fail(409, "Claude is waiting on a dialog; answer it at the desk")
		return
	}
	outbox := filepath.Join(modDir(), meta.SessionID+".outbox.json")
	if _, err := os.Stat(outbox); err == nil {
		fail(409, "another message is already on its way; try again in a moment")
		return
	}
	if !modDeliver(meta.SessionID, modMessage{Text: text}, time.Now()) {
		fail(503, "that Claude is not running the hive mod, so it cannot be reached; restart it")
		return
	}
	for deadline := time.Now().Add(sayPickup); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(outbox); os.IsNotExist(err) {
			_ = clearPing(meta.SessionID)
			writeJSON(w, 200, map[string]string{"sent": body.Session})
			return
		}
	}
	if err := os.Remove(outbox); os.IsNotExist(err) {
		writeJSON(w, 200, map[string]string{"sent": body.Session})
		return
	}
	fail(504, "Claude did not pick the message up; nothing was sent")
}

func apiAnswer(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, message string) {
		writeJSON(w, code, map[string]string{"error": message})
	}
	if !pairedKey(r) {
		fail(401, "this device is not paired")
		return
	}
	var body struct {
		Session string            `json:"session"`
		ID      string            `json:"id"`
		Answers map[string]string `json:"answers"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		fail(400, "bad request body")
		return
	}
	if !publishedPane(body.Session) {
		fail(404, "that pane is not open in hive")
		return
	}
	meta, ok := paneClaude(body.Session)
	if !ok || meta.SessionID == "" {
		fail(404, "there is no Claude in that pane")
		return
	}
	if strings.HasPrefix(body.ID, screenDialogPrefix) {
		if meta.WaitingFor == "" && meta.Status != "waiting" {
			fail(409, "that question has gone")
			return
		}
		if code, message := answerOnScreen(body.Session, body.ID, body.Answers); code != 200 {
			fail(code, message)
			return
		}
		_ = clearPing(meta.SessionID)
		writeJSON(w, 200, map[string]string{"sent": body.Session})
		return
	}
	state, ok := readModState(meta.SessionID, time.Now())
	if !ok || state.Asking == nil || state.Asking.ID != body.ID {
		fail(409, "that question has gone")
		return
	}
	answers := map[string]string{}
	for _, q := range state.Asking.Questions {
		text := strings.TrimSpace(body.Answers[q.Question])
		if text == "" || len(text) > sayLimit {
			fail(400, "every question needs an answer")
			return
		}
		answers[q.Question] = text
	}
	path := filepath.Join(modDir(), meta.SessionID+".answer.json")
	if err := writeAnswer(path, body.ID, answers); err != nil {
		fail(409, "an answer is already on its way")
		return
	}
	for deadline := time.Now().Add(sayPickup); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			_ = clearPing(meta.SessionID)
			writeJSON(w, 200, map[string]string{"sent": body.Session})
			return
		}
	}
	if err := os.Remove(path); os.IsNotExist(err) {
		writeJSON(w, 200, map[string]string{"sent": body.Session})
		return
	}
	fail(504, "Claude did not pick the answer up; nothing was sent")
}

var screenAnswerMu sync.Mutex

func answerOnScreen(session, id string, answers map[string]string) (int, string) {
	screenAnswerMu.Lock()
	defer screenAnswerMu.Unlock()
	d, ok := readDialog(session)
	if !ok || d.id != id {
		return 409, "that question has gone"
	}
	key, ok := d.keys[answers[d.popup.Question]]
	if !ok {
		return 400, "pick one of the choices"
	}
	if err := pressKey(session, key); err != nil {
		return 500, "could not reach that terminal"
	}
	for deadline := time.Now().Add(sayPickup); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if now, ok := readDialog(session); !ok || now.id != id {
			return 200, ""
		}
	}
	return 504, "Claude did not take the answer; check it at the desk"
}

func writeAnswer(path, id string, answers map[string]string) error {
	data, err := json.Marshal(map[string]any{"id": id, "answers": answers})
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "answer-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err != nil || closeErr != nil {
		return cmp.Or(err, closeErr)
	}
	return os.Link(file.Name(), path)
}

func runPairCmd(args []string) int {
	if len(args) == 1 && args[0] == "--forget" {
		phoneMu.Lock()
		defer phoneMu.Unlock()
		if err := savePhones(phoneStore{}); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		fmt.Println("forgot every paired device")
		return 0
	}
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "usage: hive pair [--forget]")
		return 2
	}
	code, err := newPairCode(time.Now())
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("pairing code: %s\ngood for %s, once. Open a Claude in the office and enter it there.\n", code, pairCodeLife)
	return 0
}
