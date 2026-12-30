package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	phoneAgent     = "Dalvik/"
	phoneGrace     = time.Minute
	pingStale      = 15 * time.Minute
	relayEvery     = 10 * time.Second
	sentByApp      = "app"
	sentByTelegram = "telegram"
	sentTooLate    = "stale"
)

func phonePolledPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "hive", "phone-polled")
}

func notePhonePoll(r *http.Request, now time.Time) {
	if !strings.HasPrefix(r.UserAgent(), phoneAgent) {
		return
	}
	path := phonePolledPath()
	if os.Chtimes(path, now, now) == nil {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) == nil && os.WriteFile(path, nil, 0o600) == nil {
		_ = os.Chtimes(path, now, now)
	}
}

func lastPhonePoll() time.Time {
	info, err := os.Stat(phonePolledPath())
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func relayPings(sessionDir string, now time.Time, send func(string) error) {
	for _, meta := range append(pingedSessions(sessionDir), loopPings()...) {
		p, ok := activePing(meta, now)
		if !ok || p.Sent != "" {
			continue
		}
		at := time.UnixMilli(p.At)
		switch {
		case lastPhonePoll().After(at):
			p.Sent = sentByApp
		case now.Sub(at) > pingStale:
			p.Sent = sentTooLate
		case now.Sub(at) < phoneGrace:
			continue
		default:
			if err := send(fmt.Sprintf("[%s] %s", filepath.Base(p.Cwd), p.Text)); err != nil {
				fmt.Fprintf(os.Stderr, "hive ping relay: %v\n", err)
				continue
			}
			p.Sent = sentByTelegram
		}
		if current, ok := activePing(meta, now); ok && current.At == p.At {
			_ = savePing(p)
		}
	}
}

func startPingRelay() (stop func()) {
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(relayEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-tick.C:
				relayPings(sessionsDir(), now, sendTelegram)
			}
		}
	}()
	return func() { close(done) }
}

var telegramAPI = "https://api.telegram.org"

func telegramCreds() (token, chat string) {
	home, _ := os.UserHomeDir()
	f, err := os.Open(filepath.Join(home, ".claude", "telegram.env"))
	if err != nil {
		return "", ""
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		key, value, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(lines.Text()), "export "), "=")
		value = strings.Trim(value, `"'`)
		switch key {
		case "TELEGRAM_BOT_TOKEN":
			token = value
		case "TELEGRAM_CHAT_ID":
			chat = value
		}
	}
	return token, chat
}

func sendTelegram(text string) error {
	token, chat := telegramCreds()
	if token == "" || chat == "" {
		return fmt.Errorf("no Telegram token and chat id in ~/.claude/telegram.env")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.PostForm(telegramAPI+"/bot"+token+"/sendMessage", url.Values{"chat_id": {chat}, "text": {text}})
	if err != nil {
		return fmt.Errorf("Telegram could not be reached")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Telegram answered %d", res.StatusCode)
	}
	return nil
}
