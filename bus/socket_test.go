package bus

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sock(t *testing.T) (string, net.Listener) {
	t.Helper()
	dir, err := os.MkdirTemp("", "hs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	p := filepath.Join(dir, "s.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return p, l
}

func TestSocketFrameIsOneJSONLine(t *testing.T) {
	f := SocketFrame("hello\nworld")
	if f[len(f)-1] != '\n' || strings.Count(string(f), "\n") != 1 {
		t.Fatalf("frame must be exactly one newline-terminated line: %q", f)
	}
	var got struct {
		Type    string `json:"type"`
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(f, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "user" || got.Message.Role != "user" || got.Message.Content != "hello\nworld" {
		t.Fatalf("unexpected frame: %+v", got)
	}
}

func TestPushSocketWritesFrame(t *testing.T) {
	p, l := sock(t)
	lines := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		s, _ := bufio.NewReader(c).ReadString('\n')
		lines <- s
	}()
	if err := PushSocket(context.Background(), p, "ping"); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-lines:
		if !strings.Contains(s, `"content":"ping"`) {
			t.Fatalf("got %q", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no frame received")
	}
}

func TestPushSocketFailsOnMissingSocket(t *testing.T) {
	if err := PushSocket(context.Background(), filepath.Join(t.TempDir(), "none.sock"), "x"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLoadSessionsKeepsOnlyReachableInteractive(t *testing.T) {
	dir := t.TempDir()
	live, _ := sock(t)
	write := func(name string, s Session) {
		b, _ := json.Marshal(s)
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("1.json", Session{PID: os.Getpid(), Kind: "interactive", SocketPath: live, Name: "ok"})
	write("2.json", Session{PID: os.Getpid(), Kind: "interactive", SocketPath: filepath.Join(dir, "gone.sock"), Name: "nosocket"})
	write("3.json", Session{PID: os.Getpid(), Kind: "headless", SocketPath: live, Name: "headless"})
	write("4.json", Session{PID: 2147483000, Kind: "interactive", SocketPath: live, Name: "deadpid"})
	os.WriteFile(filepath.Join(dir, "5.json"), []byte("{not json"), 0o644)
	os.WriteFile(filepath.Join(dir, "6.key"), []byte("secret"), 0o600)

	got := LoadSessions(dir)
	if len(got) != 1 || got[0].Name != "ok" {
		t.Fatalf("got %+v", got)
	}
}

func TestSessionIdentityMatchesDetectSender(t *testing.T) {
	s := Session{Tmux: "hive-untitled-mmo-wt-split-3:@54.%54", Cwd: "/x/y"}
	if s.SenderID() != "wt:untitled-mmo-wt-split-3" || s.SeenKey() != "hive-untitled-mmo-wt-split-3" {
		t.Fatalf("%q %q", s.SenderID(), s.SeenKey())
	}
	rc := Session{Tmux: "hive-rc-foo:@1.%1"}
	if rc.SenderID() != "wt:foo" {
		t.Fatalf("%q", rc.SenderID())
	}
	bare := Session{Cwd: "/home/steve/repos/foo"}
	if bare.SenderID() != "wt:foo" || bare.SeenKey() != "/home/steve/repos/foo" {
		t.Fatalf("%q %q", bare.SenderID(), bare.SeenKey())
	}
}

func fixtureSessions() []Session {
	return []Session{
		{Name: "a-1", Tmux: "hive-alpha:@1.%1", Cwd: "/r/alpha", Status: "busy", SocketPath: "/s/a"},
		{Name: "a-2", Tmux: "hive-alpha-wt-x:@2.%2", Cwd: "/r/alpha/.worktrees/x", Status: "busy", SocketPath: "/s/a2"},
		{Name: "a-idle", Tmux: "hive-alpha-wt-y:@3.%3", Cwd: "/r/alpha/.worktrees/y", Status: "idle", SocketPath: "/s/a3"},
		{Name: "b-1", Tmux: "hive-beta:@4.%4", Cwd: "/r/beta", Status: "busy", SocketPath: "/s/b"},
	}
}

func repoOf(cwd string) string {
	if strings.HasPrefix(cwd, "/r/alpha") {
		return "alpha"
	}
	return "beta"
}

func newDelivery(allow ...string) *SocketDelivery {
	return &SocketDelivery{
		Allow: allow,
		Repo:  repoOf,
	}
}

func names(ss []Session) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Name)
	}
	return out
}

func TestTargetsAreSameRepoOnlyAndExcludeSender(t *testing.T) {
	d := newDelivery("*")
	msg := Announcement{ID: "m1", From: "wt:alpha", Kind: KindQuestion}
	got := names(d.Targets(msg, fixtureSessions()))
	want := "a-2,a-idle"
	if strings.Join(got, ",") != want {
		t.Fatalf("got %v want %s", got, want)
	}
}

func TestTargetsEmptyAllowlistDeliversNothing(t *testing.T) {
	d := newDelivery()
	if got := d.Targets(Announcement{ID: "m", From: "steve"}, fixtureSessions()); len(got) != 0 {
		t.Fatalf("got %v", names(got))
	}
}

func TestTargetsAllowlistMatchesNameTmuxOrSenderID(t *testing.T) {
	d := newDelivery("b-1", "hive-alpha-wt-x")
	got := names(d.Targets(Announcement{ID: "m", From: "steve"}, fixtureSessions()))
	if strings.Join(got, ",") != "a-2,b-1" {
		t.Fatalf("got %v", got)
	}
	d = newDelivery("wt:alpha")
	got = names(d.Targets(Announcement{ID: "m", From: "steve"}, fixtureSessions()))
	if strings.Join(got, ",") != "a-1" {
		t.Fatalf("got %v", got)
	}
}

func TestTargetsFromHumanReachEveryRepo(t *testing.T) {
	d := newDelivery("*")
	got := names(d.Targets(Announcement{ID: "m", From: "steve", Kind: KindFYI}, fixtureSessions()))
	if strings.Join(got, ",") != "a-1,a-2,b-1" {
		t.Fatalf("an FYI from the human must not wake idle sessions: %v", got)
	}
	got = names(d.Targets(Announcement{ID: "m", From: "steve", Kind: KindQuestion}, fixtureSessions()))
	if strings.Join(got, ",") != "a-1,a-2,a-idle,b-1" {
		t.Fatalf("a question from the human wakes idle sessions: %v", got)
	}
}

func TestTargetsUnknownSenderDeliversNothing(t *testing.T) {
	d := newDelivery("*")
	if got := d.Targets(Announcement{ID: "m", From: "wt:ghost", Kind: KindQuestion}, fixtureSessions()); len(got) != 0 {
		t.Fatalf("got %v", names(got))
	}
}

func TestIdleSessionsAreWokenOnlyByQuestionsAndReplies(t *testing.T) {
	d := newDelivery("*")
	for _, k := range []Kind{KindFYI, KindIntent, KindDone, KindWaiting} {
		got := names(d.Targets(Announcement{ID: "m", From: "wt:alpha", Kind: k}, fixtureSessions()))
		if strings.Join(got, ",") != "a-2" {
			t.Fatalf("kind %s: got %v", k, got)
		}
	}
	got := names(d.Targets(Announcement{ID: "m", From: "wt:alpha", Kind: KindQuestion}, fixtureSessions()))
	if strings.Join(got, ",") != "a-2,a-idle" {
		t.Fatalf("question: got %v", got)
	}
}

func TestRepliesGoOnlyToTheParentsAuthor(t *testing.T) {
	d := newDelivery("*")
	d.Parent = func(id string) *Announcement {
		if id == "p1" {
			return &Announcement{ID: "p1", From: "wt:alpha-wt-y"}
		}
		return nil
	}
	reply := Announcement{ID: "r1", From: "wt:beta", ReplyTo: "p1", Kind: KindFYI}
	got := names(d.Targets(reply, fixtureSessions()))
	if strings.Join(got, ",") != "a-idle" {
		t.Fatalf("a reply wakes its idle asker, in any repo: %v", got)
	}
	orphan := Announcement{ID: "r2", From: "wt:beta", ReplyTo: "missing"}
	if got := d.Targets(orphan, fixtureSessions()); len(got) != 0 {
		t.Fatalf("got %v", names(got))
	}
}

func TestAutoResponderPostsThatAreNotRepliesAreNotPushed(t *testing.T) {
	d := newDelivery("*")
	msg := Announcement{ID: "m", From: "wt:alpha", Kind: KindQuestion, Auto: true}
	if got := d.Targets(msg, fixtureSessions()); len(got) != 0 {
		t.Fatalf("got %v", names(got))
	}
}

func TestDeliverPushesAndAdvancesCursorOnlyWhenCaughtUp(t *testing.T) {
	seen := &SeenStore{dir: t.TempDir()}
	var pushed []string
	d := newDelivery("*")
	d.Seen = seen
	d.Prev = func(id string) string { return map[string]string{"m2": "m1", "m3": "m2"}[id] }
	d.Push = func(_ context.Context, path, content string) error {
		pushed = append(pushed, path)
		return nil
	}
	sessions := fixtureSessions()[:2]

	seen.Set("hive-alpha-wt-x", "m1")
	got := d.Deliver(context.Background(), Announcement{ID: "m2", From: "wt:alpha", Kind: KindFYI}, sessions)
	if len(got) != 1 || pushed[0] != "/s/a2" {
		t.Fatalf("got %v pushed %v", got, pushed)
	}
	if seen.Get("hive-alpha-wt-x") != "m2" {
		t.Fatalf("cursor should advance when the session was caught up, got %q", seen.Get("hive-alpha-wt-x"))
	}

	seen.Set("hive-alpha-wt-x", "m0")
	d.Deliver(context.Background(), Announcement{ID: "m3", From: "wt:alpha", Kind: KindFYI}, sessions)
	if seen.Get("hive-alpha-wt-x") != "m0" {
		t.Fatalf("cursor must not skip an unseen message, got %q", seen.Get("hive-alpha-wt-x"))
	}
}

func TestDeliverDoesNotAdvanceCursorWhenPushFails(t *testing.T) {
	seen := &SeenStore{dir: t.TempDir()}
	d := newDelivery("*")
	d.Seen = seen
	d.Prev = func(string) string { return "m1" }
	d.Push = func(context.Context, string, string) error { return os.ErrClosed }
	seen.Set("hive-alpha-wt-x", "m1")
	got := d.Deliver(context.Background(), Announcement{ID: "m2", From: "wt:alpha"}, fixtureSessions()[:2])
	if len(got) != 0 || seen.Get("hive-alpha-wt-x") != "m1" {
		t.Fatalf("got %v cursor %q", got, seen.Get("hive-alpha-wt-x"))
	}
}

func TestSocketContentNamesTheMessageAndHowToRead(t *testing.T) {
	c := SocketContent(Announcement{ID: "msg_1", From: "wt:alpha", Kind: KindQuestion, Headline: "who owns types.go?"})
	for _, want := range []string{"msg_1", "wt:alpha", "who owns types.go?", "hive_bus_read"} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q in %q", want, c)
		}
	}
}

func TestDeliverPrefersSendOverTheSocket(t *testing.T) {
	var sent, pushed []string
	d := &SocketDelivery{
		Allow: []string{"*"},
		Send: func(s Session, _ string) bool {
			sent = append(sent, s.Name)
			return s.Name == "modded"
		},
		Push: func(_ context.Context, path, _ string) error {
			pushed = append(pushed, path)
			return nil
		},
	}
	sessions := []Session{
		{Name: "modded", Tmux: "hive-a", Status: "busy", SocketPath: "/a"},
		{Name: "plain", Tmux: "hive-b", Status: "busy", SocketPath: "/b"},
	}
	reached := d.Deliver(context.Background(), Announcement{ID: "m", From: humanSender}, sessions)
	if len(reached) != 2 || len(sent) != 2 || len(pushed) != 1 || pushed[0] != "/b" {
		t.Fatalf("reached %v sent %v pushed %v", reached, sent, pushed)
	}
}
