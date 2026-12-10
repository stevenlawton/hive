package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const claudeAuditUsage = `usage: hive claude audit [--all] [--json] [--repo <name>]

Lints how each repo is set up for Claude Code against the documented practices:
a CLAUDE.md under 200 lines, no arbitrary-execution or credential entries in
.claude/settings.local.json, an auto-memory index inside its load limit, and a
user-level baseline of deny rules and the sandbox.

  --all          list repos with no findings too
  --json         machine-readable output
  --repo <name>  audit one repo under repos_dir

Credential values found in allow rules are never printed.`

const (
	auditHigh = "high"
	auditWarn = "warn"

	claudeMdMaxLines     = 200
	memoryIndexMaxLines  = 200
	memoryIndexMaxBytes  = 25 * 1024
	allowRulesBloated    = 100
	allowOneOffsBloated  = 20
	oneOffMinCommandSize = 60
)

type auditFinding struct {
	Level string `json:"level"`
	Msg   string `json:"msg"`
}

type repoAudit struct {
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	Findings []auditFinding `json:"findings"`
}

func (r repoAudit) score() int {
	n := 0
	for _, f := range r.Findings {
		if f.Level == auditHigh {
			n += 3
		} else {
			n++
		}
	}
	return n
}

var riskyCommandHeads = map[string]bool{
	"sudo": true, "curl": true, "wget": true, "python": true, "python3": true,
	"pip": true, "pip3": true, "pipx": true, "bash": true, "sh": true, "zsh": true,
	"node": true, "systemctl": true, "chmod": true, "chown": true, "rm": true,
	"kill": true, "pkill": true, "xargs": true, "timeout": true, "eval": true,
	"ssh": true, "scp": true, "env": true,
}

var (
	secretInRule = regexp.MustCompile(`(?i)(password|passwd|secret|token|api_?key)=`)
	envPrefix    = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*=\S+\s+)+`)
)

// riskyAllowRule reports why an allow rule hands Claude more than a single
// well-scoped command, or "" when it looks fine.
func riskyAllowRule(rule, home string) string {
	if secretInRule.MatchString(rule) {
		return "credential in rule"
	}
	if strings.HasPrefix(rule, "Read(") {
		for _, bad := range []string{"/.ssh", "/.aws", "/.gnupg", "/.config/gcloud"} {
			if strings.Contains(rule, bad) {
				return "reads credential directory"
			}
		}
		if home != "" && rule == "Read(/"+home+"/**)" {
			return "reads the whole home directory"
		}
		return ""
	}
	if !strings.HasPrefix(rule, "Bash(") || !strings.HasSuffix(rule, ")") {
		return ""
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
	inner = envPrefix.ReplaceAllString(inner, "")
	fields := strings.Fields(strings.TrimSuffix(strings.TrimSuffix(inner, ":*"), " *"))
	if len(fields) == 0 {
		return ""
	}
	head := fields[0]
	wild := strings.HasSuffix(inner, ":*") || strings.HasSuffix(inner, " *")
	switch {
	case head == "git" && len(fields) == 1 && wild:
		return "bare git allows reset --hard and clean"
	case head == "docker" && len(fields) > 1 && (fields[1] == "exec" || fields[1] == "run") && wild:
		return "docker " + fields[1]
	case riskyCommandHeads[head] && wild:
		return head + " allows arbitrary execution"
	}
	return ""
}

func isOneOffRule(rule string) bool {
	if !strings.HasPrefix(rule, "Bash(") {
		return false
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
	wild := strings.HasSuffix(inner, ":*") || strings.HasSuffix(inner, " *")
	return !wild && len(inner) >= oneOffMinCommandSize
}

func lineCount(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	if len(data) == 0 {
		return 0, true
	}
	return strings.Count(string(data), "\n") + 1, true
}

// memorySlug is how Claude Code names a project's directory under
// ~/.claude/projects.
func memorySlug(repoPath string) string {
	return strings.NewReplacer("/", "-", ".", "-").Replace(repoPath)
}

func auditRepo(repoPath, home string) repoAudit {
	a := repoAudit{Name: filepath.Base(repoPath), Path: repoPath, Findings: []auditFinding{}}
	add := func(level, format string, args ...any) {
		a.Findings = append(a.Findings, auditFinding{level, fmt.Sprintf(format, args...)})
	}

	memDir := filepath.Join(home, ".claude", "projects", memorySlug(repoPath), "memory")
	memIndex := filepath.Join(memDir, "MEMORY.md")
	memEntries := 0
	if ents, err := os.ReadDir(memDir); err == nil {
		memEntries = len(ents)
	}

	mdLines, hasMd := lineCount(filepath.Join(repoPath, "CLAUDE.md"))
	if !hasMd {
		mdLines, hasMd = lineCount(filepath.Join(repoPath, ".claude", "CLAUDE.md"))
	}
	switch {
	case !hasMd && memEntries > 3:
		add(auditWarn, "no CLAUDE.md, but %d auto-memory files hold knowledge the repo does not", memEntries)
	case !hasMd:
		add(auditWarn, "no CLAUDE.md")
	case mdLines > claudeMdMaxLines:
		add(auditWarn, "CLAUDE.md is %d lines (target under %d)", mdLines, claudeMdMaxLines)
	}

	if info, err := os.Stat(memIndex); err == nil {
		lines, _ := lineCount(memIndex)
		if lines > memoryIndexMaxLines || info.Size() > memoryIndexMaxBytes {
			add(auditWarn, "MEMORY.md is %d lines, %d bytes: only the first %d lines or %dKB load", lines, info.Size(), memoryIndexMaxLines, memoryIndexMaxBytes/1024)
		}
	}

	var local struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	data, err := os.ReadFile(filepath.Join(repoPath, ".claude", "settings.local.json"))
	if err == nil {
		if json.Unmarshal(data, &local) != nil {
			add(auditWarn, ".claude/settings.local.json is not valid JSON")
			return a
		}
		allow := local.Permissions.Allow
		if len(allow) >= allowRulesBloated {
			add(auditWarn, "%d allow rules in settings.local.json (accumulated approvals)", len(allow))
		}
		reasons := map[string]int{}
		oneOffs := 0
		for _, r := range allow {
			if why := riskyAllowRule(r, home); why != "" {
				reasons[why]++
			} else if isOneOffRule(r) {
				oneOffs++
			}
		}
		keys := make([]string, 0, len(reasons))
		for k := range reasons {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(auditHigh, "allow rule: %s (%d)", k, reasons[k])
		}
		if oneOffs >= allowOneOffsBloated {
			add(auditWarn, "%d one-off commands saved as allow rules", oneOffs)
		}
	}
	return a
}

type globalCheck struct {
	OK  bool   `json:"ok"`
	Msg string `json:"msg"`
}

func auditGlobal(home string) []globalCheck {
	var out []globalCheck
	add := func(ok bool, msg string) { out = append(out, globalCheck{ok, msg}) }

	var s struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
		Sandbox struct {
			Enabled bool `json:"enabled"`
		} `json:"sandbox"`
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || json.Unmarshal(data, &s) != nil {
		add(false, "cannot read ~/.claude/settings.json")
		return out
	}
	add(s.Sandbox.Enabled, "sandbox enabled in user settings")
	deny := strings.Join(s.Permissions.Deny, "\n")
	add(strings.Contains(deny, "git push") && strings.Contains(deny, "--force"), "deny rules cover forced pushes")
	add(strings.Contains(deny, "sudo"), "deny rules cover sudo")

	if lines, ok := lineCount(filepath.Join(home, ".claude", "CLAUDE.md")); ok {
		add(lines <= claudeMdMaxLines, fmt.Sprintf("global CLAUDE.md is %d lines (target under %d)", lines, claudeMdMaxLines))
	}
	return out
}

// auditRepos finds the git checkouts directly under reposDir. A worktree has a
// .git file rather than a directory and is skipped: its main checkout is the
// one that owns the repo's settings and memory.
func auditRepos(reposDir string, only string) ([]string, error) {
	ents, err := os.ReadDir(reposDir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if only != "" && e.Name() != only {
			continue
		}
		p := filepath.Join(reposDir, e.Name())
		if st, err := os.Stat(filepath.Join(p, ".git")); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	return out, nil
}

func runClaudeCmd(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "audit":
			return runClaudeAudit(args[1:])
		case "init":
			home, _ := os.UserHomeDir()
			cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
			if err != nil {
				fmt.Fprintf(os.Stderr, "error loading config: %v\n", err)
				return 1
			}
			return runClaudeInit(args[1:], home, cfg.ReposDir)
		}
	}
	fmt.Fprintln(os.Stderr, claudeAuditUsage+"\n\n"+claudeInitUsage)
	return 2
}

func runClaudeAudit(args []string) int {
	showAll, asJSON, only := false, false, ""
	rest := args
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--all":
			showAll = true
		case "--json":
			asJSON = true
		case "--repo":
			if i+1 >= len(rest) {
				fmt.Fprintln(os.Stderr, "error: --repo needs a name")
				return 1
			}
			only, i = rest[i+1], i+1
		case "-h", "--help":
			fmt.Println(claudeAuditUsage)
			return 0
		default:
			fmt.Fprintf(os.Stderr, "error: unknown flag %q\n\n%s\n", rest[i], claudeAuditUsage)
			return 2
		}
	}

	home, _ := os.UserHomeDir()
	cfg, err := LoadConfig(filepath.Join(home, ".config", "hive", "config.yaml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error loading config: %v\n", err)
		return 1
	}
	paths, err := auditRepos(cfg.ReposDir, only)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	var audits []repoAudit
	for _, p := range paths {
		audits = append(audits, auditRepo(p, home))
	}
	sort.SliceStable(audits, func(i, j int) bool {
		if audits[i].score() != audits[j].score() {
			return audits[i].score() > audits[j].score()
		}
		return audits[i].Name < audits[j].Name
	})
	global := auditGlobal(home)

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"global": global, "repos": audits})
		return 0
	}
	fmt.Print(renderClaudeAudit(global, audits, showAll))
	return 0
}

func renderClaudeAudit(global []globalCheck, audits []repoAudit, showAll bool) string {
	var b strings.Builder
	b.WriteString("Global\n")
	for _, g := range global {
		mark := "✓"
		if !g.OK {
			mark = "✗"
		}
		fmt.Fprintf(&b, "  %s %s\n", mark, g.Msg)
	}

	withFindings := 0
	for _, a := range audits {
		if len(a.Findings) > 0 {
			withFindings++
		}
	}
	fmt.Fprintf(&b, "\nRepos: %d scanned, %d with findings\n", len(audits), withFindings)
	for _, a := range audits {
		if len(a.Findings) == 0 && !showAll {
			continue
		}
		fmt.Fprintf(&b, "\n%3d  %s\n", a.score(), a.Name)
		for _, f := range a.Findings {
			mark := "·"
			if f.Level == auditHigh {
				mark = "!"
			}
			fmt.Fprintf(&b, "       %s %s\n", mark, f.Msg)
		}
	}
	return b.String()
}
