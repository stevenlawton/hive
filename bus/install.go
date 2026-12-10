package bus

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// busClaudeMdMarker is the start-of-section marker used to find a
// previously-installed Hive Bus section inside CLAUDE.md so we can
// idempotently replace it instead of appending duplicates.
const busClaudeMdMarker = "<!-- hive-bus:start -->"
const busClaudeMdEnd = "<!-- hive-bus:end -->"

// InstallClaudeMd ensures that ~/.claude/CLAUDE.md contains a section
// documenting the Hive bus commands, so every Claude session learns the
// tools exist without needing per-project setup. Idempotent — replaces a
// previously-installed section in place, or appends if none exists.
//
// The hiveBinary argument is substituted into example commands so Claude
// can copy-paste them even if `hive` isn't on PATH.
func InstallClaudeMd(hiveBinary string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	var existing string
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	}

	section := renderBusClaudeMdSection(hiveBinary)

	// If the file already has our section, replace it in place.
	if startIdx := strings.Index(existing, busClaudeMdMarker); startIdx != -1 {
		endIdx := strings.Index(existing, busClaudeMdEnd)
		if endIdx != -1 && endIdx > startIdx {
			endIdx += len(busClaudeMdEnd)
			// If the current content is already identical, do nothing.
			currentSection := existing[startIdx:endIdx]
			if currentSection == section {
				return nil
			}
			updated := existing[:startIdx] + section + existing[endIdx:]
			return os.WriteFile(path, []byte(updated), 0o644)
		}
	}

	// No existing section — append.
	var buf strings.Builder
	buf.WriteString(existing)
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		buf.WriteString("\n")
	}
	if existing != "" {
		buf.WriteString("\n")
	}
	buf.WriteString(section)
	buf.WriteString("\n")
	return os.WriteFile(path, []byte(buf.String()), 0o644)
}

func renderBusClaudeMdSection(_ string) string {
	return busClaudeMdMarker + `
## Hive Bus — cross-session coordination

Several Claude sessions run in parallel across worktrees and repos on this
machine and share a message bus (native ` + "`hive_bus_*`" + ` MCP tools).

- Before changing shared types, interfaces or APIs, call ` + "`hive_bus_ask`" + ` or
  ` + "`hive_bus_intent`" + ` to check for conflicts with the other worktrees of your repo.
- When you finish something significant, call ` + "`hive_bus_done`" + `. When you are
  blocked, call ` + "`hive_bus_waiting`" + `.
- The bus is machine-wide. Messages from your own repo, or from Steve, are yours
  to act on; coordination from other repos is not.
- When a 'new bus announcement' block appears, load the ` + "`hive-bus`" + ` skill for the
  full relevance rules.
` + busClaudeMdEnd
}

//go:embed hive-bus-skill.md
var busSkillBody string

// InstallBusSkill writes the full bus protocol to
// ~/.claude/skills/hive-bus/SKILL.md so it loads only when relevant instead of
// sitting in every session's CLAUDE.md. Idempotent.
func InstallBusSkill() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".claude", "skills", "hive-bus", "SKILL.md")
	if data, err := os.ReadFile(path); err == nil && string(data) == busSkillBody {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(busSkillBody), 0o644)
}

// InstallMCPServer idempotently registers the Hive bus MCP server into
// Claude Code's user config (~/.claude.json) so Claudes see native
// hive_bus_* tools in their inventory without any per-worktree setup.
//
// The config shape is: {"mcpServers":{"hive-bus":{"command":"...","args":[...]}}}
// We preserve all other fields and only touch the hive-bus entry.
func InstallMCPServer(hiveBinary string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".claude.json")

	var settings map[string]any
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
	}
	if settings == nil {
		settings = map[string]any{}
	}

	mcpServers, _ := settings["mcpServers"].(map[string]any)
	if mcpServers == nil {
		mcpServers = map[string]any{}
		settings["mcpServers"] = mcpServers
	}

	desired := map[string]any{
		"type":    "stdio",
		"command": hiveBinary,
		"args":    []any{"bus", "mcp-serve"},
	}

	// If the existing entry already matches, skip the write.
	if existing, ok := mcpServers["hive-bus"].(map[string]any); ok {
		if fmt.Sprintf("%v", existing["command"]) == hiveBinary {
			if args, ok := existing["args"].([]any); ok && len(args) == 2 &&
				fmt.Sprintf("%v", args[0]) == "bus" && fmt.Sprintf("%v", args[1]) == "mcp-serve" {
				return nil
			}
		}
	}
	mcpServers["hive-bus"] = desired

	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// InstallClaudeHook ensures that Claude Code's global settings file has
// UserPromptSubmit and SessionStart hooks wired up to `hive bus inbox`.
//
// Why not Stop? Claude Code's Stop hook stdout goes to debug logs only — it
// is NOT injected into the model context on the next turn. UserPromptSubmit
// and SessionStart are the only hooks whose stdout becomes context the model
// reads. So we use both: SessionStart surfaces the inbox when a Claude opens
// up, and UserPromptSubmit refreshes it on every user turn.
//
// This function is idempotent and also cleans up any legacy Stop-hook entries
// that earlier versions of the install wrote.
func InstallClaudeHook(hiveBinary string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")

	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		return err
	}

	// Use absolute path so the hook works regardless of $PATH.
	hookCommand := fmt.Sprintf("%s bus inbox", hiveBinary)

	// Load existing settings (or start fresh).
	var settings map[string]any
	if data, err := os.ReadFile(settingsPath); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf("parse %s: %w", settingsPath, err)
		}
	}
	if settings == nil {
		settings = map[string]any{}
	}

	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		settings["hooks"] = hooks
	}

	// Clean up any legacy Stop-hook entries from the earlier broken install.
	if stopHooks, ok := hooks["Stop"].([]any); ok {
		cleaned := removeBusEntries(stopHooks)
		if len(cleaned) == 0 {
			delete(hooks, "Stop")
		} else {
			hooks["Stop"] = cleaned
		}
	}

	// Install (or update) the inbox digest hook on UserPromptSubmit and
	// SessionStart — both have stdout piped to model context, so new bus
	// messages appear to Claude at turn boundaries.
	ensureBusHook(hooks, "UserPromptSubmit", hookCommand, "")
	ensureBusHook(hooks, "SessionStart", hookCommand, "")

	// Install the TodoWrite watcher on PostToolUse — this is the main
	// auto-intent surface. Every time Claude updates its plan, we diff
	// against the previous snapshot and auto-announce intent/done events
	// on the bus.
	todoCommand := fmt.Sprintf("%s bus todo-hook", hiveBinary)
	ensureBusHook(hooks, "PostToolUse", todoCommand, "TodoWrite")

	// Also surface the inbox on PostToolUse (all tools) so a heads-down agent
	// picks up unread messages BETWEEN tool calls, not just at prompt/session
	// boundaries. PostToolUse stdout isn't read by the model, so this variant
	// emits JSON hookSpecificOutput.additionalContext (see `bus inbox
	// --posttooluse`). It shares the same seen-cursor as the prompt/start
	// hooks, so each message is injected exactly once.
	inboxJSONCommand := fmt.Sprintf("%s bus inbox --posttooluse", hiveBinary)
	ensureBusHook(hooks, "PostToolUse", inboxJSONCommand, "")

	// Drop a session's telemetry snapshot when the session ends. /clear starts
	// a new session id in the same pane, and without this the old snapshot goes
	// on colouring the tab with a verdict about a conversation that is gone.
	sessionEndCommand := fmt.Sprintf("%s session-end", hiveBinary)
	ensureBusHook(hooks, "SessionEnd", sessionEndCommand, "")

	// Ensure preferredNotifChannel is set to terminal_bell so Claude Code
	// emits a BEL character on turn completion — Hive's attention
	// detection watches tmux's window_bell_flag. Without this, the flag
	// never flips and tab-flashing + desktop notifications never fire.
	// Only set if unset; respect any existing value the user has chosen.
	if _, has := settings["preferredNotifChannel"]; !has {
		settings["preferredNotifChannel"] = "terminal_bell"
	}

	// Write back with indentation so the user can read/edit it.
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(settingsPath, data, 0o644)
}

// ensureBusHook installs or updates a hook entry under the given event key
// in the hooks map. `match` is the tool-name matcher (or "" for events that
// don't use matchers). `hookCommand` is the shell command to run.
//
// Identity: a hook is "ours" if its command contains a marker derived from
// the command itself (last word: "inbox" / "todo-hook"). That way repeated
// installs update the binary path in place instead of duplicating.
func ensureBusHook(hooks map[string]any, event, hookCommand, matcher string) {
	entries, _ := hooks[event].([]any)
	marker := identityMarker(hookCommand)

	for _, entry := range entries {
		entryMap, _ := entry.(map[string]any)
		innerHooks, _ := entryMap["hooks"].([]any)
		for _, h := range innerHooks {
			hMap, _ := h.(map[string]any)
			cmd, _ := hMap["command"].(string)
			if strings.Contains(cmd, marker) {
				hMap["command"] = hookCommand
				if matcher != "" {
					entryMap["matcher"] = matcher
				}
				hooks[event] = entries
				return
			}
		}
	}

	newEntry := map[string]any{
		"matcher": matcher,
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": hookCommand,
			},
		},
	}
	hooks[event] = append(entries, newEntry)
}

// identityMarker returns a substring that uniquely identifies a bus hook
// so future installs can find and update it. Currently the last word of
// the command, which is unique per hook type ("inbox", "todo-hook").
func identityMarker(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return command
	}
	return fields[len(fields)-1]
}

// removeBusEntries returns a copy of entries with any `bus inbox` hook
// removed. Used to clean up legacy Stop-hook installs.
func removeBusEntries(entries []any) []any {
	var cleaned []any
	for _, entry := range entries {
		entryMap, _ := entry.(map[string]any)
		innerHooks, _ := entryMap["hooks"].([]any)
		var keepHooks []any
		for _, h := range innerHooks {
			hMap, _ := h.(map[string]any)
			cmd, _ := hMap["command"].(string)
			if !strings.Contains(cmd, "bus inbox") {
				keepHooks = append(keepHooks, h)
			}
		}
		if len(keepHooks) > 0 {
			entryMap["hooks"] = keepHooks
			cleaned = append(cleaned, entryMap)
		}
	}
	return cleaned
}
