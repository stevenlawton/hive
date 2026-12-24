package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"slices"
	"sync"
	"time"
)

type liveGoal struct {
	Condition string `json:"condition"`
	Reason    string `json:"reason,omitempty"`
}

type liveLoop struct {
	Running bool       `json:"running"`
	Next    *time.Time `json:"next,omitempty"`
	Every   string     `json:"every,omitempty"`
	Why     string     `json:"why,omitempty"`
}

const (
	pursuitRunes  = 600
	wakeupLate    = time.Minute
	oneShotPrompt = 160
)

type wakeup struct {
	at, set time.Time
	why     string
}

type cronJob struct {
	id, every   string
	recurring   bool
	next, until time.Time
	set         time.Time
	why         string
}

type pursuits struct {
	offset int64
	goal   *liveGoal
	wake   *wakeup
	crons  []cronJob
	asked  map[string]string

	burned, ctxTokens, lastSpent int
	lastMessage, model           string
}

var (
	pursuitMu    sync.Mutex
	pursuitCache = map[string]*pursuits{}
)

var pursuitMarks = [][]byte{
	[]byte("goal_status"), []byte("ScheduleWakeup"), []byte("scheduledFor"),
	[]byte("CronCreate"), []byte("humanSchedule"), []byte("CronDelete"), []byte(`"usage"`),
}

func transcriptPursuits(path string, claudeStarted time.Time, busy bool, now time.Time) (*liveGoal, *liveLoop) {
	pursuitMu.Lock()
	defer pursuitMu.Unlock()
	p := readTranscript(path)
	return p.goal, p.loop(claudeStarted, busy, now)
}

func transcriptUsage(path string) (burned, ctxTokens int, model string) {
	pursuitMu.Lock()
	defer pursuitMu.Unlock()
	p := readTranscript(path)
	return p.burned, p.ctxTokens, p.model
}

func readTranscript(path string) *pursuits {
	info, err := os.Stat(path)
	if err != nil {
		return &pursuits{}
	}
	p := pursuitCache[path]
	if p == nil || info.Size() < p.offset {
		p = &pursuits{asked: map[string]string{}}
		pursuitCache[path] = p
	}
	if info.Size() > p.offset {
		p.read(path)
	}
	return p
}

func (p *pursuits) read(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(p.offset, io.SeekStart); err != nil {
		return
	}
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		p.offset += int64(len(line))
		if slices.ContainsFunc(pursuitMarks, func(m []byte) bool { return bytes.Contains(line, m) }) {
			p.apply(line)
		}
	}
}

func (p *pursuits) apply(line []byte) {
	var entry struct {
		Sidechain  bool      `json:"isSidechain"`
		Timestamp  time.Time `json:"timestamp"`
		Attachment struct {
			Type      string `json:"type"`
			Met       bool   `json:"met"`
			Condition string `json:"condition"`
			Reason    string `json:"reason"`
		} `json:"attachment"`
		Message struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Content json.RawMessage `json:"content"`
			Usage   struct {
				Input       int `json:"input_tokens"`
				Output      int `json:"output_tokens"`
				CacheRead   int `json:"cache_read_input_tokens"`
				CacheCreate int `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
		Result json.RawMessage `json:"toolUseResult"`
	}
	if json.Unmarshal(line, &entry) != nil {
		return
	}
	u := entry.Message.Usage
	held := u.Input + u.CacheRead + u.CacheCreate
	if spent := held + u.Output; spent > 0 {
		if entry.Message.ID == p.lastMessage {
			p.burned -= p.lastSpent
		}
		p.burned += spent
		p.lastMessage, p.lastSpent = entry.Message.ID, spent
		p.ctxTokens, p.model = held, entry.Message.Model
	}
	if entry.Sidechain {
		return
	}
	if a := entry.Attachment; a.Type == "goal_status" {
		p.goal = nil
		if !a.Met {
			p.goal = &liveGoal{Condition: clip(a.Condition, pursuitRunes), Reason: clip(a.Reason, pursuitRunes)}
		}
		return
	}
	var blocks []struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Name   string `json:"name"`
		UseID  string `json:"tool_use_id"`
		Failed bool   `json:"is_error"`
		Input  struct {
			Reason string `json:"reason"`
			Prompt string `json:"prompt"`
			ID     string `json:"id"`
		} `json:"input"`
	}
	if json.Unmarshal(entry.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case b.Type == "tool_use" && b.Name == "ScheduleWakeup":
			p.asked[b.ID] = clip(b.Input.Reason, pursuitRunes)
		case b.Type == "tool_use" && b.Name == "CronCreate":
			p.asked[b.ID] = clip(b.Input.Prompt, oneShotPrompt)
		case b.Type == "tool_use" && b.Name == "CronDelete":
			p.crons = slices.DeleteFunc(p.crons, func(c cronJob) bool { return c.id == b.Input.ID })
		case b.Type == "tool_result":
			why, ours := p.asked[b.UseID]
			delete(p.asked, b.UseID)
			if ours && !b.Failed {
				p.scheduled(entry.Result, why, entry.Timestamp)
			}
		}
	}
}

func (p *pursuits) scheduled(result []byte, why string, set time.Time) {
	var r struct {
		ScheduledFor  int64   `json:"scheduledFor"`
		Stopped       bool    `json:"stopped"`
		ID            string  `json:"id"`
		HumanSchedule string  `json:"humanSchedule"`
		Recurring     bool    `json:"recurring"`
		NextFireAt    float64 `json:"nextFireAt"`
		MaxAgeMs      int64   `json:"maxAgeMs"`
	}
	if json.Unmarshal(result, &r) != nil {
		return
	}
	switch {
	case r.Stopped:
		p.wake = nil
	case r.ScheduledFor > 0:
		p.wake = &wakeup{at: time.UnixMilli(r.ScheduledFor), set: set, why: why}
	case r.HumanSchedule != "":
		job := cronJob{id: r.ID, every: r.HumanSchedule, recurring: r.Recurring, set: set, why: why,
			next: time.UnixMilli(int64(r.NextFireAt))}
		if r.MaxAgeMs > 0 {
			job.until = set.Add(time.Duration(r.MaxAgeMs) * time.Millisecond)
		}
		p.crons = append(p.crons, job)
	}
}

func (p *pursuits) loop(claudeStarted time.Time, busy bool, now time.Time) *liveLoop {
	if w := p.wake; w != nil && !w.set.Before(claudeStarted) {
		if w.at.After(now) {
			return &liveLoop{Next: &w.at, Why: w.why}
		}
		if busy || now.Sub(w.at) < wakeupLate {
			return &liveLoop{Running: true, Why: w.why}
		}
	}
	for _, c := range slices.Backward(p.crons) {
		expired := !c.until.IsZero() && now.After(c.until)
		fired := !c.recurring && now.After(c.next.Add(wakeupLate))
		if c.set.Before(claudeStarted) || expired || fired {
			continue
		}
		loop := &liveLoop{Every: cmp.Or(c.every, "scheduled"), Why: c.why}
		if !c.recurring {
			loop.Every, loop.Next = "", &c.next
		}
		return loop
	}
	return nil
}
