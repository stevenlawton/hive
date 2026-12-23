package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	idOnBranch = "aaaaaaaa-0000-0000-0000-000000000001"
	idByPath   = "bbbbbbbb-0000-0000-0000-000000000002"
	idProse    = "cccccccc-0000-0000-0000-000000000003"
	idHeadless = "dddddddd-0000-0000-0000-000000000004"
)

type resumeFixture struct {
	resumer
	repo    string
	out     *bytes.Buffer
	started []string
}

func newResumeFixture(t *testing.T) *resumeFixture {
	t.Helper()
	base := resolvePath(t.TempDir())
	repo := filepath.Join(base, "app")
	gitT(t, "init", "-q", "-b", "main", repo)
	gitT(t, "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "init")
	gitT(t, "-C", repo, "worktree", "add", "-q", "-b", "feat/map", filepath.Join(repo, ".worktrees", "map"))
	gitT(t, "-C", repo, "worktree", "add", "-q", "-b", "split-4", filepath.Join(repo, ".worktrees", "split-4"))

	f := &resumeFixture{repo: repo, out: &bytes.Buffer{}}
	f.resumer = resumer{
		cfg:        &Config{ReposDir: base},
		projectDir: filepath.Join(base, "projects"),
		sessionDir: filepath.Join(base, "sessions"),
		procDir:    filepath.Join(base, "proc"),
		out:        f.out,
		hasSession: func(name string) bool { return name == "hive-app-wt-split-4" },
		startClaude: func(name, path, line string) error {
			f.started = []string{name, path, line}
			return nil
		},
	}
	return f
}

func (f *resumeFixture) transcript(t *testing.T, id, cwd string, age time.Duration, records ...map[string]any) {
	t.Helper()
	var b strings.Builder
	for _, r := range records {
		if _, ok := r["cwd"]; !ok {
			r["cwd"] = cwd
		}
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	path := filepath.Join(f.projectDir, projectDirName(cwd), id+".jsonl")
	writeFile(t, path, b.String(), time.Now().Add(-age))
}

func toolUse(command string) map[string]any {
	return map[string]any{"message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "input": map[string]any{"command": command}}}}}
}

func (f *resumeFixture) split4() string { return filepath.Join(f.repo, ".worktrees", "split-4") }

func TestResumeByBranchFindsWorkDoneFromAnotherWorktree(t *testing.T) {
	f := newResumeFixture(t)
	f.transcript(t, idByPath, f.split4(), time.Hour,
		map[string]any{"gitBranch": "split-4", "aiTitle": "Map editor"},
		toolUse("cd "+filepath.Join(f.repo, ".worktrees", "map")+" && go test"),
		map[string]any{"cwd": f.repo})
	f.transcript(t, idProse, f.split4(), time.Minute,
		map[string]any{"message": map[string]any{"content": "look at .worktrees/map and feat/map"}},
		toolUse("ls "+filepath.Join(f.repo, ".worktrees", "map-old")))
	f.transcript(t, idHeadless, f.split4(), time.Minute,
		map[string]any{"gitBranch": "feat/map", "entrypoint": "sdk-cli"})

	if err := f.resume("feat/map", f.repo); err != nil {
		t.Fatal(err)
	}
	if len(f.started) == 0 {
		t.Fatalf("nothing started: %s", f.out)
	}
	if f.started[0] != "hive-app-wt-split-4+2" || f.started[1] != f.split4() || !strings.Contains(f.started[2], "claude --resume '"+idByPath+"'") {
		t.Errorf("started %q", f.started)
	}
}

func TestResumeListsSeveralMatchesAndStartsNothing(t *testing.T) {
	f := newResumeFixture(t)
	f.transcript(t, idByPath, f.split4(), time.Hour, map[string]any{"message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "content": "[feat/map 1a2b3c4] add map\n 1 file changed"},
	}}})
	f.transcript(t, idOnBranch, filepath.Join(f.repo, ".worktrees", "map"), time.Minute, map[string]any{"gitBranch": "feat/map"})

	if err := f.resume("feat/map", f.split4()); err != nil {
		t.Fatal(err)
	}
	out := f.out.String()
	newer, older := strings.Index(out, idOnBranch), strings.Index(out, idByPath)
	if newer < 0 || older < newer || f.started != nil {
		t.Errorf("started %q, output:\n%s", f.started, out)
	}
}

func TestResumeByIDPrefix(t *testing.T) {
	f := newResumeFixture(t)
	f.transcript(t, idOnBranch, f.repo, time.Minute, map[string]any{})
	if err := f.resume("aaaaaaaa", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if f.started == nil || f.started[0] != "hive-app" || f.started[1] != f.repo {
		t.Errorf("started %q", f.started)
	}
}

func TestResumeRefusesARunningConversation(t *testing.T) {
	f := newResumeFixture(t)
	f.transcript(t, idOnBranch, f.repo, time.Minute, map[string]any{})
	session := filepath.Join(f.sessionDir, "42.json")
	writeFile(t, session, `{"pid":42,"sessionId":"`+idOnBranch+`","procStart":"777"}`, time.Now().Add(-48*time.Hour))
	writeFile(t, filepath.Join(f.procDir, "42", "stat"), "42 (cla) ude) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 777 20", time.Now())

	err := f.resume(idOnBranch, f.repo)
	if err == nil || !strings.Contains(err.Error(), "already running") || f.started != nil {
		t.Fatalf("err %v, started %q", err, f.started)
	}

	writeFile(t, session, `{"pid":42,"sessionId":"`+idOnBranch+`","procStart":"111"}`, time.Now())
	if err := f.resume(idOnBranch, f.repo); err != nil || f.started == nil {
		t.Fatalf("reused pid should not count: %v", err)
	}
}

func TestResumeRefusesWhenItCannotSeeTheProcess(t *testing.T) {
	f := newResumeFixture(t)
	f.transcript(t, idOnBranch, f.repo, time.Minute, map[string]any{})
	writeFile(t, filepath.Join(f.sessionDir, "42.json"), `{"pid":42,"sessionId":"`+idOnBranch+`","pidDomain":"linux:x:pid:[1]"}`, time.Now())
	if err := os.MkdirAll(filepath.Join(f.procDir, "self", "ns"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pid:[2]", filepath.Join(f.procDir, "self", "ns", "pid")); err != nil {
		t.Fatal(err)
	}
	if err := f.resume(idOnBranch, f.repo); err == nil || f.started != nil {
		t.Fatalf("err %v, started %q", err, f.started)
	}
}

func TestResumeRefusesAMissingFolder(t *testing.T) {
	f := newResumeFixture(t)
	f.transcript(t, idOnBranch, filepath.Join(f.repo, ".worktrees", "gone"), time.Minute, map[string]any{})
	err := f.resume(idOnBranch, f.repo)
	if err == nil || !strings.Contains(err.Error(), "no longer exists") || f.started != nil {
		t.Fatalf("err %v, started %q", err, f.started)
	}
}
