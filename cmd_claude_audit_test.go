package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRiskyAllowRule(t *testing.T) {
	home := "/home/steve"
	risky := []string{
		"Bash(sudo:*)", "Bash(curl:*)", "Bash(python3 *)", "Bash(git:*)", "Bash(git *)",
		"Bash(docker exec:*)", "Bash(docker run *)", "Bash(rm:*)", "Bash(PGPASSWORD=abc psql:*)",
		"Bash(JAVA_HOME=/x python3:*)", "Read(//home/steve/**)", "Read(//home/steve/.ssh/**)",
	}
	for _, r := range risky {
		if riskyAllowRule(r, home) == "" {
			t.Errorf("%q should be flagged", r)
		}
	}
	fine := []string{
		"Bash(go test:*)", "Bash(git status:*)", "Bash(git push:*)", "Bash(docker ps:*)",
		"Bash(npm run build)", "Read(//home/steve/repos/**)", "WebSearch", "mcp__x__y",
		"Bash(JAVA_HOME=/x mvn test:*)",
	}
	for _, r := range fine {
		if why := riskyAllowRule(r, home); why != "" {
			t.Errorf("%q flagged as %q, want fine", r, why)
		}
	}
}

func TestIsOneOffRule(t *testing.T) {
	long := "Bash(" + strings.Repeat("x", 70) + ")"
	if !isOneOffRule(long) {
		t.Error("long exact command is a one-off")
	}
	if isOneOffRule("Bash(go test:*)") || isOneOffRule("Bash(ls)") || isOneOffRule("WebSearch") {
		t.Error("wildcard, short and non-Bash rules are not one-offs")
	}
}

func writeAuditFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findingText(a repoAudit) string {
	var parts []string
	for _, f := range a.Findings {
		parts = append(parts, f.Level+": "+f.Msg)
	}
	return strings.Join(parts, "\n")
}

func TestAuditRepoMissingClaudeMdMentionsMemory(t *testing.T) {
	home, repo := t.TempDir(), filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		writeAuditFile(t, filepath.Join(home, ".claude", "projects", memorySlug(repo), "memory", fmt.Sprintf("m%d.md", i)), "x")
	}
	got := findingText(auditRepo(repo, home))
	if !strings.Contains(got, "no CLAUDE.md, but 5 auto-memory files") {
		t.Fatalf("got %q", got)
	}
}

func TestAuditRepoClaudeMdLength(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "CLAUDE.md"), strings.Repeat("line\n", 250))
	if got := findingText(auditRepo(repo, home)); !strings.Contains(got, "CLAUDE.md is 251 lines") {
		t.Fatalf("got %q", got)
	}
	writeAuditFile(t, filepath.Join(repo, "CLAUDE.md"), strings.Repeat("line\n", 50))
	if got := auditRepo(repo, home); len(got.Findings) != 0 {
		t.Fatalf("a 50-line CLAUDE.md should be clean, got %q", findingText(got))
	}
}

func TestAuditRepoMemoryIndexOverLimit(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "CLAUDE.md"), "ok\n")
	writeAuditFile(t, filepath.Join(home, ".claude", "projects", memorySlug(repo), "memory", "MEMORY.md"), strings.Repeat("- entry\n", 300))
	if got := findingText(auditRepo(repo, home)); !strings.Contains(got, "MEMORY.md is 301 lines") {
		t.Fatalf("got %q", got)
	}
}

func TestAuditRepoFlagsRiskyAllowsAndNeverPrintsSecrets(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "CLAUDE.md"), "ok\n")
	allow := []string{"Bash(sudo:*)", "Bash(sudo apt:*)", "Bash(PGPASSWORD=hunter2 psql:*)", "Bash(go test:*)"}
	for i := 0; i < 25; i++ {
		allow = append(allow, "Bash("+strings.Repeat("a", 70)+fmt.Sprint(i)+")")
	}
	data, _ := json.Marshal(map[string]any{"permissions": map[string]any{"allow": allow}})
	writeAuditFile(t, filepath.Join(repo, ".claude", "settings.local.json"), string(data))

	a := auditRepo(repo, home)
	got := findingText(a)
	for _, want := range []string{"high: allow rule: sudo allows arbitrary execution (2)", "high: allow rule: credential in rule (1)", "warn: 25 one-off commands"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	rendered := renderClaudeAudit(nil, []repoAudit{a}, false)
	if strings.Contains(rendered, "hunter2") || strings.Contains(got, "hunter2") {
		t.Fatal("a credential value leaked into the report")
	}
	if a.score() != 3+3+1 {
		t.Errorf("score = %d, want 7", a.score())
	}
}

func TestAuditReposSkipsWorktreesAndNonRepos(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, gitDir bool) {
		p := filepath.Join(root, name)
		if gitDir {
			_ = os.MkdirAll(filepath.Join(p, ".git"), 0o755)
		} else {
			_ = os.MkdirAll(p, 0o755)
			writeAuditFile(t, filepath.Join(p, ".git"), "gitdir: elsewhere")
		}
	}
	mk("real", true)
	mk("a-worktree", false)
	_ = os.MkdirAll(filepath.Join(root, "plain"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, ".hidden", ".git"), 0o755)

	got, err := auditRepos(root, "")
	if err != nil || len(got) != 1 || filepath.Base(got[0]) != "real" {
		t.Fatalf("got %v err=%v", got, err)
	}
	if got, _ := auditRepos(root, "plain"); len(got) != 0 {
		t.Fatalf("--repo of a non-repo should find nothing, got %v", got)
	}
}

func TestAuditGlobal(t *testing.T) {
	home := t.TempDir()
	writeAuditFile(t, filepath.Join(home, ".claude", "settings.json"),
		`{"sandbox":{"enabled":true},"permissions":{"deny":["Bash(git push --force*)","Bash(sudo *)"]}}`)
	writeAuditFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), strings.Repeat("l\n", 30))
	for _, g := range auditGlobal(home) {
		if !g.OK {
			t.Errorf("expected ok: %s", g.Msg)
		}
	}

	writeAuditFile(t, filepath.Join(home, ".claude", "settings.json"), `{}`)
	bad := 0
	for _, g := range auditGlobal(home) {
		if !g.OK {
			bad++
		}
	}
	if bad != 3 {
		t.Errorf("empty settings should fail sandbox and both deny checks, failed %d", bad)
	}
}

func TestRenderHidesCleanReposUnlessAll(t *testing.T) {
	clean := repoAudit{Name: "clean"}
	dirty := repoAudit{Name: "dirty", Findings: []auditFinding{{auditWarn, "no CLAUDE.md"}}}
	out := renderClaudeAudit(nil, []repoAudit{dirty, clean}, false)
	if strings.Contains(out, "clean\n") || !strings.Contains(out, "dirty") || !strings.Contains(out, "2 scanned, 1 with findings") {
		t.Fatalf("got:\n%s", out)
	}
	if !strings.Contains(renderClaudeAudit(nil, []repoAudit{dirty, clean}, true), "clean") {
		t.Fatal("--all should list clean repos")
	}
}

func TestAuditRepoCleanRepoMarshalsEmptyFindingsNotNull(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "CLAUDE.md"), "ok\n")
	data, err := json.Marshal(auditRepo(repo, home))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"findings":[]`) {
		t.Fatalf("clean repo should marshal findings as [], got %s", data)
	}
}
