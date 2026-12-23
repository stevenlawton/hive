package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	socketWriteTimeout = 3 * time.Second
	humanSender        = "steve"
)

// Session is one live Claude Code session as recorded in its registry file,
// ~/.claude/sessions/<pid>.json. Claude Code does not document the file; these
// are the fields hive relies on.
type Session struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Cwd        string `json:"cwd"`
	Kind       string `json:"kind"`
	Tmux       string `json:"tmux"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	SocketPath string `json:"messagingSocketPath"`
}

// TmuxSession is the tmux session the Claude session runs in, without the
// window and pane suffix the registry appends.
func (s Session) TmuxSession() string {
	if i := strings.Index(s.Tmux, ":"); i >= 0 {
		return s.Tmux[:i]
	}
	return s.Tmux
}

// SenderID is the bus sender id this session posts under, matching DetectSender.
func (s Session) SenderID() string {
	n := s.TmuxSession()
	if n == "" {
		return "wt:" + filepath.Base(s.Cwd)
	}
	n = strings.TrimPrefix(n, "hive-")
	n = strings.TrimPrefix(n, "rc-")
	return "wt:" + n
}

// SeenKey is the seen-cursor key the session's inbox hook uses, matching SeenKey.
func (s Session) SeenKey() string {
	if t := s.TmuxSession(); t != "" {
		return t
	}
	return s.Cwd
}

// SessionsDir is where Claude Code writes its session registry.
func SessionsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "sessions")
}

// LoadSessions returns the interactive sessions in dir whose process is alive
// and whose messaging socket exists. Files that are not registry JSON, such as
// the .key files beside them, are ignored and never read.
func LoadSessions(dir string) []Session {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var out []Session
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s Session
		if json.Unmarshal(b, &s) != nil || s.PID == 0 || s.Kind != "interactive" || s.SocketPath == "" {
			continue
		}
		if _, err := os.Stat("/proc/" + strconv.Itoa(s.PID)); err != nil {
			continue
		}
		if fi, err := os.Stat(s.SocketPath); err != nil || fi.Mode()&os.ModeSocket == 0 {
			continue
		}
		out = append(out, s)
	}
	return out
}

// SocketFrame is the line Claude Code reads from a session's messaging socket:
// one JSON user message terminated by a newline.
func SocketFrame(content string) []byte {
	b, _ := json.Marshal(map[string]any{
		"type":    "user",
		"message": map[string]string{"role": "user", "content": content},
	})
	return append(b, '\n')
}

// PushSocket writes content to the session socket at path. The socket answers
// nothing, so a nil error means the write succeeded, not that the session read it.
func PushSocket(ctx context.Context, path, content string) error {
	ctx, cancel := context.WithTimeout(ctx, socketWriteTimeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	if err := c.SetWriteDeadline(deadline); err != nil {
		return err
	}
	_, err = c.Write(SocketFrame(content))
	return err
}

// SocketContent is the text a session receives for an announcement.
func SocketContent(msg Announcement) string {
	return fmt.Sprintf("📬 hive bus message [%s] from %s%s: %s %s\n"+
		"Read the full body with hive_bus_read. Judge relevance by sender: same-repo is coordination, other repos are FYI. "+
		"Reply with hive_bus_reply only when it is yours to answer.",
		msg.ID, msg.From, msg.AutoMarker(), msg.Icon(), msg.ShortHeadline())
}

// SocketDelivery pushes bus announcements straight into live Claude sessions.
type SocketDelivery struct {
	// Allow lists the sessions to push to, by registry name, tmux session or
	// sender id. "*" allows all. Empty disables delivery.
	Allow []string
	// Repo maps a working directory to an identifier shared by every worktree
	// of the same repository.
	Repo func(cwd string) string
	// Parent finds an announcement by id, for routing replies.
	Parent func(id string) *Announcement
	// Prev returns the id of the announcement logged just before id.
	Prev func(id string) string
	Push func(ctx context.Context, path, content string) error
	Send func(s Session, content string) bool
	Seen *SeenStore
}

func (d *SocketDelivery) allowed(s Session) bool {
	for _, a := range d.Allow {
		if a == "*" || a == s.Name || a == s.TmuxSession() || a == s.SenderID() {
			return true
		}
	}
	return false
}

// wakes reports whether msg is worth starting a turn in an idle session. The
// rest wait for the session's next prompt, where the inbox hook shows them.
func wakes(msg Announcement) bool {
	return msg.ReplyTo != "" || msg.Kind == KindQuestion
}

// Targets selects the sessions msg should be pushed to. A reply goes only to the
// session that wrote its parent. Anything else goes to sessions in the sender's
// repository, or to every session when the sender is the human. Busy sessions
// take any message between tool calls; idle ones only if it wakes them.
func (d *SocketDelivery) Targets(msg Announcement, sessions []Session) []Session {
	if msg.Auto && msg.ReplyTo == "" {
		return nil
	}
	var pool []Session
	switch {
	case msg.ReplyTo != "":
		var parent *Announcement
		if d.Parent != nil {
			parent = d.Parent(msg.ReplyTo)
		}
		if parent == nil {
			return nil
		}
		for _, s := range sessions {
			if s.SenderID() == parent.From {
				pool = append(pool, s)
			}
		}
	case msg.From == humanSender:
		pool = sessions
	default:
		repo := ""
		for _, s := range sessions {
			if s.SenderID() == msg.From {
				repo = d.Repo(s.Cwd)
				break
			}
		}
		if repo == "" {
			return nil
		}
		for _, s := range sessions {
			if d.Repo(s.Cwd) == repo {
				pool = append(pool, s)
			}
		}
	}
	var out []Session
	for _, s := range pool {
		if s.SenderID() == msg.From || !d.allowed(s) {
			continue
		}
		if s.Status == "idle" && !wakes(msg) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// Deliver pushes msg to its targets and returns the names of the sessions it
// reached. A session's seen cursor moves past msg only when it was caught up to
// the message before it, so the inbox hook neither repeats this message nor
// skips an earlier one the session has not seen.
func (d *SocketDelivery) Deliver(ctx context.Context, msg Announcement, sessions []Session) []string {
	push := d.Push
	if push == nil {
		push = PushSocket
	}
	content := SocketContent(msg)
	var reached []string
	for _, s := range d.Targets(msg, sessions) {
		if d.Send == nil || !d.Send(s, content) {
			if err := push(ctx, s.SocketPath, content); err != nil {
				fmt.Fprintf(os.Stderr, "bus socket [%s → %s]: %v\n", s.Name, msg.ID, err)
				continue
			}
		}
		reached = append(reached, s.Name)
		if d.Seen != nil && d.Prev != nil && d.Seen.Get(s.SeenKey()) == d.Prev(msg.ID) {
			_ = d.Seen.Set(s.SeenKey(), msg.ID)
		}
	}
	return reached
}

// RepoRoot returns an identifier shared by every worktree of the repository
// containing cwd, or cwd itself when it is not in a git repository.
func RepoRoot(cwd string) string {
	out, err := exec.Command("git", "-C", cwd, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return cwd
	}
	return strings.TrimSpace(string(out))
}

// CachedRepoRoot is RepoRoot memoised per directory.
func CachedRepoRoot() func(string) string {
	var mu sync.Mutex
	cache := map[string]string{}
	return func(cwd string) string {
		mu.Lock()
		defer mu.Unlock()
		if r, ok := cache[cwd]; ok {
			return r
		}
		r := RepoRoot(cwd)
		cache[cwd] = r
		return r
	}
}
