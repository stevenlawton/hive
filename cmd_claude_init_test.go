package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cmdLabels(h []commandHint) string {
	var parts []string
	for _, c := range h {
		parts = append(parts, c.Cmd)
	}
	return strings.Join(parts, " | ")
}

func TestDetectCommandsGo(t *testing.T) {
	repo := t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "go.mod"), "module x\n")
	if got := cmdLabels(detectCommands(repo)); got != "go build ./... | go test ./... | go vet ./..." {
		t.Fatalf("got %q", got)
	}
}

func TestDetectCommandsNodeUsesLockfileRunnerAndOnlyRealScripts(t *testing.T) {
	repo := t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "package.json"), `{"scripts":{"build":"x","test":"y","deploy":"z"}}`)
	writeAuditFile(t, filepath.Join(repo, "pnpm-lock.yaml"), "")
	got := cmdLabels(detectCommands(repo))
	if got != "pnpm run build | pnpm run test" {
		t.Fatalf("got %q", got)
	}
}

func TestDetectCommandsPHPAndMake(t *testing.T) {
	repo := t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "composer.json"), `{"scripts":{"test":"pest","post-install-cmd":"x"}}`)
	writeAuditFile(t, filepath.Join(repo, "artisan"), "")
	writeAuditFile(t, filepath.Join(repo, "Makefile"), "build:\n\tx\ndeploy:\n\ty\ntest:\n\tz\n")
	got := cmdLabels(detectCommands(repo))
	for _, want := range []string{"composer run test", "php artisan test", "make build", "make test"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "deploy") || strings.Contains(got, "post-install") {
		t.Errorf("must not list unrelated targets: %q", got)
	}
}

func TestDetectCommandsNothingDetected(t *testing.T) {
	if got := detectCommands(t.TempDir()); len(got) != 0 {
		t.Fatalf("empty repo should detect nothing, got %v", got)
	}
}

func TestReadmeBlurbSkipsTitleBadgesAndCode(t *testing.T) {
	repo := t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "README.md"), "# Thing\n\n[![ci](x)](y)\n![logo](z)\n\nA tool that does the thing.\n\nMore.\n")
	if got := readmeBlurb(repo); got != "A tool that does the thing." {
		t.Fatalf("got %q", got)
	}
	if readmeBlurb(t.TempDir()) != "" {
		t.Error("no README should give an empty blurb")
	}
}

func writeMemory(t *testing.T, home, repo, file, typ, desc string) {
	t.Helper()
	body := fmt.Sprintf("---\nname: %s\ndescription: %q\nmetadata:\n  type: %s\n---\nbody\n", strings.TrimSuffix(file, ".md"), desc, typ)
	writeAuditFile(t, filepath.Join(home, ".claude", "projects", memorySlug(repo), "memory", file), body)
}

func TestMemoryReferencesKeepsOnlyReferenceNotes(t *testing.T) {
	home, repo := t.TempDir(), filepath.Join(t.TempDir(), "r")
	writeMemory(t, home, repo, "ref_a.md", "reference", "The device registry lives in devices.yaml")
	writeMemory(t, home, repo, "feedback_b.md", "feedback", "Steve likes short answers")
	writeMemory(t, home, repo, "project_c.md", "project", "Migration in progress")
	writeAuditFile(t, filepath.Join(home, ".claude", "projects", memorySlug(repo), "memory", "MEMORY.md"), "- index\n")

	notes, skipped := memoryReferences(home, repo)
	if len(notes) != 1 || notes[0].Desc != "The device registry lives in devices.yaml" || skipped != 2 {
		t.Fatalf("notes=%+v skipped=%d", notes, skipped)
	}
}

func TestRenderDraft(t *testing.T) {
	got := renderClaudeMdDraft("demo", "Does a thing.",
		[]commandHint{{Label: "Test", Cmd: "go test ./..."}, {Label: "Gate", Cmd: "scripts/gate.sh", Note: "read its header"}},
		[]memoryNote{{"n", "Registry is devices.yaml"}}, 2)
	for _, want := range []string{"# demo", "Does a thing.", "- Test: `go test ./...`", "- Gate: `scripts/gate.sh` (read its header)", "## Gotchas", "- Registry is devices.yaml", "2 other memory files"} {
		if !strings.Contains(got, want) {
			t.Errorf("draft missing %q:\n%s", want, got)
		}
	}
	empty := renderClaudeMdDraft("demo", "", nil, nil, 0)
	if !strings.Contains(empty, "No build or test command was detected") || strings.Contains(empty, "## Gotchas") {
		t.Errorf("empty draft wrong:\n%s", empty)
	}
}

func TestRunClaudeInitWritesOnlyWhenAbsent(t *testing.T) {
	home, reposDir := t.TempDir(), t.TempDir()
	repo := filepath.Join(reposDir, "demo")
	writeAuditFile(t, filepath.Join(repo, "go.mod"), "module demo\n")

	if rc := runClaudeInit([]string{"demo"}, home, reposDir); rc != 0 {
		t.Fatalf("print mode rc=%d", rc)
	}
	if pathExists(filepath.Join(repo, "CLAUDE.md")) {
		t.Fatal("print mode must not write")
	}
	if rc := runClaudeInit([]string{"demo", "--write"}, home, reposDir); rc != 0 {
		t.Fatalf("write rc=%d", rc)
	}
	data, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || !strings.Contains(string(data), "go test ./...") {
		t.Fatalf("draft not written: %v %q", err, data)
	}
	if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc := runClaudeInit([]string{"demo", "--write"}, home, reposDir); rc == 0 {
		t.Fatal("must refuse to touch an existing CLAUDE.md")
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "CLAUDE.md")); string(got) != "mine\n" {
		t.Fatalf("existing CLAUDE.md was overwritten: %q", got)
	}
}

func TestRunClaudeInitUnknownRepoAndFlag(t *testing.T) {
	if rc := runClaudeInit([]string{"nope"}, t.TempDir(), t.TempDir()); rc == 0 {
		t.Error("unknown repo should fail")
	}
	if rc := runClaudeInit([]string{"--bogus"}, t.TempDir(), t.TempDir()); rc != 2 {
		t.Errorf("unknown flag rc=%d, want 2", rc)
	}
}

func TestDetectCommandsLooksOneLevelDownOnlyWhenRootHasNothing(t *testing.T) {
	repo := t.TempDir()
	writeAuditFile(t, filepath.Join(repo, "backend", "go.mod"), "module b\n")
	writeAuditFile(t, filepath.Join(repo, "frontend", "package.json"), `{"scripts":{"build":"x"}}`)
	writeAuditFile(t, filepath.Join(repo, "node_modules", "dep", "package.json"), `{"scripts":{"test":"x"}}`)
	got := cmdLabels(detectCommands(repo))
	for _, want := range []string{"cd backend && go test ./...", "cd frontend && npm run build"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "node_modules") {
		t.Errorf("must skip node_modules: %q", got)
	}

	writeAuditFile(t, filepath.Join(repo, "go.mod"), "module root\n")
	if got := cmdLabels(detectCommands(repo)); strings.Contains(got, "cd ") {
		t.Errorf("a root manifest means no subdirectory scan: %q", got)
	}
}
