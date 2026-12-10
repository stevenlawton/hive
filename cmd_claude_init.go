package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const claudeInitUsage = `usage: hive claude init [<repo>] [--write]

Drafts a CLAUDE.md for a repo that has none, from what can be detected without
guessing: build and test commands from its manifests (Go, Node, PHP, Python,
Flutter, Rust, Make), the first line of its README, and the durable "reference"
notes in that repo's Claude auto-memory.

<repo> is a directory name under repos_dir or a path; the default is the current
git repo. The draft goes to stdout. --write saves it as CLAUDE.md, and only when
the repo has no CLAUDE.md already. Read it before keeping it: it is a starting
point, not a finished file.`

type commandHint struct {
	Label string
	Cmd   string
	Note  string
}

type memoryNote struct {
	Name string
	Desc string
}

var makeTargetLine = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*)\s*:`)

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

var skipSubdirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"docs": true, "tests": true, "test": true, "e2e": true, "public": true, "storage": true,
}

// detectCommands reads the repo root. A repo whose code lives in subdirectories
// (backend/ and frontend/, say) has no manifest at the root, so only then does it
// look one level down and prefix each command with a cd.
func detectCommands(repo string) []commandHint {
	if root := detectCommandsIn(repo); len(root) > 0 {
		return root
	}
	ents, err := os.ReadDir(repo)
	if err != nil {
		return nil
	}
	var out []commandHint
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || skipSubdirs[e.Name()] {
			continue
		}
		for _, h := range detectCommandsIn(filepath.Join(repo, e.Name())) {
			h.Cmd = "cd " + e.Name() + " && " + h.Cmd
			h.Label = e.Name() + " " + strings.ToLower(h.Label)
			out = append(out, h)
		}
	}
	return out
}

func detectCommandsIn(repo string) []commandHint {
	var out []commandHint
	seen := map[string]bool{}
	add := func(label, cmd string) {
		if !seen[cmd] {
			seen[cmd] = true
			out = append(out, commandHint{Label: label, Cmd: cmd})
		}
	}
	at := func(name string) string { return filepath.Join(repo, name) }

	if pathExists(at("go.mod")) {
		add("Build", "go build ./...")
		add("Test", "go test ./...")
		add("Vet", "go vet ./...")
	}

	if data, err := os.ReadFile(at("package.json")); err == nil {
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			runner := "npm run"
			switch {
			case pathExists(at("pnpm-lock.yaml")):
				runner = "pnpm run"
			case pathExists(at("yarn.lock")):
				runner = "yarn"
			}
			for _, k := range []string{"dev", "start", "build", "test", "lint", "typecheck"} {
				if _, ok := pkg.Scripts[k]; ok {
					add(strings.ToUpper(k[:1])+k[1:], runner+" "+k)
				}
			}
		}
	}

	if data, err := os.ReadFile(at("composer.json")); err == nil {
		var c struct {
			Scripts map[string]json.RawMessage `json:"scripts"`
		}
		if json.Unmarshal(data, &c) == nil {
			for _, k := range []string{"test", "lint", "analyse", "analyze", "fix"} {
				if _, ok := c.Scripts[k]; ok {
					add(strings.ToUpper(k[:1])+k[1:], "composer run "+k)
				}
			}
		}
		switch {
		case pathExists(at("artisan")):
			add("Test", "php artisan test")
		case pathExists(at("vendor/bin/pest")):
			add("Test", "vendor/bin/pest")
		case pathExists(at("vendor/bin/phpunit")):
			add("Test", "vendor/bin/phpunit")
		}
	}

	pytest := pathExists(at("pytest.ini")) || pathExists(at("tests")) || pathExists(at("test"))
	if data, err := os.ReadFile(at("pyproject.toml")); err == nil && strings.Contains(string(data), "pytest") {
		pytest = true
	}
	if pytest && (pathExists(at("pyproject.toml")) || pathExists(at("requirements.txt")) || pathExists(at("pytest.ini")) || pathExists(at("setup.py"))) {
		add("Test", "pytest")
	}

	if pathExists(at("pubspec.yaml")) {
		add("Test", "flutter test")
		add("Analyze", "flutter analyze")
	}

	if pathExists(at("Cargo.toml")) {
		add("Build", "cargo build")
		add("Test", "cargo test")
		add("Lint", "cargo clippy")
	}

	if f, err := os.Open(at("Makefile")); err == nil {
		defer f.Close()
		want := map[string]bool{"build": true, "test": true, "lint": true, "check": true, "run": true, "dev": true, "fmt": true}
		found := map[string]bool{}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if m := makeTargetLine.FindStringSubmatch(sc.Text()); m != nil && want[m[1]] {
				found[m[1]] = true
			}
		}
		keys := make([]string, 0, len(found))
		for k := range found {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add("Make "+k, "make "+k)
		}
	}

	if pathExists(at("scripts/gate.sh")) {
		out = append(out, commandHint{Label: "Gate", Cmd: "scripts/gate.sh", Note: "read its header comment for the subcommands"})
	}
	return out
}

// readmeBlurb returns the first prose line under the README's title, trimmed to
// one sentence-sized line.
func readmeBlurb(repo string) string {
	for _, name := range []string{"README.md", "readme.md", "README"} {
		f, err := os.Open(filepath.Join(repo, name))
		if err != nil {
			continue
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "![") ||
				strings.HasPrefix(line, "[!") || strings.HasPrefix(line, "<") || strings.HasPrefix(line, "```") {
				continue
			}
			if len(line) > 240 {
				line = line[:240]
				if i := strings.LastIndex(line, " "); i > 0 {
					line = line[:i]
				}
				line += "…"
			}
			return line
		}
	}
	return ""
}

var (
	fmTypeLine = regexp.MustCompile(`^\s*type:\s*"?([A-Za-z]+)"?\s*$`)
	fmNameLine = regexp.MustCompile(`^name:\s*(.+)$`)
	fmDescLine = regexp.MustCompile(`^description:\s*(.+)$`)
)

// memoryReferences reads the repo's Claude auto-memory and returns the
// reference-type notes, which are the durable ones. Feedback is the user's
// working preferences, user is about the person, and project notes go stale, so
// none of those belong in a repo file; skipped counts them.
func memoryReferences(home, repo string) (notes []memoryNote, skipped int) {
	dir := filepath.Join(home, ".claude", "projects", memorySlug(repo), "memory")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0
	}
	for _, e := range ents {
		if e.IsDir() || e.Name() == "MEMORY.md" || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var name, desc, typ string
		sc := bufio.NewScanner(f)
		inFM, started := false, false
		for sc.Scan() {
			line := sc.Text()
			if strings.TrimSpace(line) == "---" {
				if started {
					break
				}
				started, inFM = true, true
				continue
			}
			if !inFM {
				break
			}
			if m := fmNameLine.FindStringSubmatch(line); m != nil {
				name = strings.Trim(strings.TrimSpace(m[1]), `"`)
			} else if m := fmDescLine.FindStringSubmatch(line); m != nil {
				desc = strings.Trim(strings.TrimSpace(m[1]), `"`)
			} else if m := fmTypeLine.FindStringSubmatch(line); m != nil && typ == "" {
				typ = m[1]
			}
		}
		f.Close()
		if typ != "reference" || desc == "" {
			skipped++
			continue
		}
		notes = append(notes, memoryNote{name, desc})
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].Name < notes[j].Name })
	return notes, skipped
}

func renderClaudeMdDraft(name, blurb string, cmds []commandHint, notes []memoryNote, skipped int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", name)
	if blurb != "" {
		fmt.Fprintf(&b, "%s\n\n", blurb)
	}
	b.WriteString("## Commands\n\n")
	if len(cmds) == 0 {
		b.WriteString("- No build or test command was detected. Add the ones Claude should run before finishing.\n")
	}
	for _, c := range cmds {
		if c.Note != "" {
			fmt.Fprintf(&b, "- %s: `%s` (%s)\n", c.Label, c.Cmd, c.Note)
		} else {
			fmt.Fprintf(&b, "- %s: `%s`\n", c.Label, c.Cmd)
		}
	}
	if len(notes) > 0 {
		b.WriteString("\n## Gotchas\n\n")
		b.WriteString("<!-- Drafted from this repo's Claude auto-memory (type: reference). Keep only what Claude cannot learn from the code, and delete this comment. -->\n")
		for _, n := range notes {
			fmt.Fprintf(&b, "- %s\n", n.Desc)
		}
	}
	if skipped > 0 {
		fmt.Fprintf(&b, "\n<!-- %d other memory files were not included: feedback and user notes are working preferences, and project notes go stale. -->\n", skipped)
	}
	return b.String()
}

func repoHasClaudeMd(repo string) bool {
	return pathExists(filepath.Join(repo, "CLAUDE.md")) || pathExists(filepath.Join(repo, ".claude", "CLAUDE.md"))
}

func resolveInitRepo(arg, reposDir string) (string, error) {
	if arg == "" {
		out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
		if err != nil {
			return "", fmt.Errorf("not in a git repo; name one: hive claude init <repo>")
		}
		return strings.TrimSpace(string(out)), nil
	}
	for _, p := range []string{arg, filepath.Join(reposDir, arg)} {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return filepath.Abs(p)
		}
	}
	return "", fmt.Errorf("no such repo %q (looked in the current directory and %s)", arg, reposDir)
}

func runClaudeInit(args []string, home, reposDir string) int {
	write, target := false, ""
	for _, a := range args {
		switch {
		case a == "--write":
			write = true
		case a == "-h" || a == "--help":
			fmt.Println(claudeInitUsage)
			return 0
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "error: unknown flag %q\n\n%s\n", a, claudeInitUsage)
			return 2
		case target == "":
			target = a
		default:
			fmt.Fprintf(os.Stderr, "error: one repo at a time\n\n%s\n", claudeInitUsage)
			return 2
		}
	}
	repo, err := resolveInitRepo(target, reposDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if repoHasClaudeMd(repo) {
		fmt.Fprintf(os.Stderr, "error: %s already has a CLAUDE.md; leaving it alone\n", filepath.Base(repo))
		return 1
	}
	notes, skipped := memoryReferences(home, repo)
	draft := renderClaudeMdDraft(filepath.Base(repo), readmeBlurb(repo), detectCommands(repo), notes, skipped)
	if !write {
		fmt.Print(draft)
		return 0
	}
	path := filepath.Join(repo, "CLAUDE.md")
	if err := os.WriteFile(path, []byte(draft), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Printf("wrote %s (review it, then commit)\n", path)
	return 0
}
