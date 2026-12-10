package bus

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallClaudeMdWritesShortSectionAndReplacesOldOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	old := "# Mine\n\n" + busClaudeMdMarker + "\n## Hive Bus\n" + strings.Repeat("long protocol line\n", 50) + busClaudeMdEnd + "\n\n## After\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := InstallClaudeMd("hive"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	text := string(got)

	if strings.Contains(text, "long protocol line") {
		t.Fatal("old long section was not replaced")
	}
	if !strings.Contains(text, "# Mine") || !strings.Contains(text, "## After") {
		t.Fatal("content around the section was lost")
	}
	if n := strings.Count(text, busClaudeMdMarker); n != 1 {
		t.Fatalf("want exactly one section, got %d", n)
	}
	start := strings.Index(text, busClaudeMdMarker)
	end := strings.Index(text, busClaudeMdEnd)
	if lines := strings.Count(text[start:end], "\n"); lines > 16 {
		t.Fatalf("section should stay short, got %d lines", lines)
	}
	for _, want := range []string{"hive_bus_ask", "hive_bus_done", "`hive-bus` skill"} {
		if !strings.Contains(text, want) {
			t.Fatalf("section missing %q", want)
		}
	}

	if err := InstallClaudeMd("hive"); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(path)
	if string(again) != text {
		t.Fatal("second install changed the file")
	}
}

func TestInstallBusSkillWritesFullProtocolIdempotently(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "skills", "hive-bus", "SKILL.md")

	if err := InstallBusSkill(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.HasPrefix(text, "---\nname: hive-bus\n") {
		t.Fatal("skill frontmatter missing or wrong name")
	}
	for _, want := range []string{"Same repo as you", "Different repo", "From Steve", "new bus announcement"} {
		if !strings.Contains(text, want) {
			t.Fatalf("skill missing %q", want)
		}
	}

	if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InstallBusSkill(); err != nil {
		t.Fatal(err)
	}
	healed, _ := os.ReadFile(path)
	if string(healed) != busSkillBody {
		t.Fatal("stale skill was not restored")
	}
}
