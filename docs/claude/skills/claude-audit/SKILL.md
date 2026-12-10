---
name: claude-audit
description: Audit this repo's Claude Code setup against the official docs guidance — what it does well, what is missing, and what actively hurts. Run in any repo.
disable-model-invocation: true
allowed-tools: Read, Grep, Glob, Bash(hive claude audit:*), Bash(wc:*), Bash(ls:*), Bash(git ls-files:*), Bash(git check-ignore:*)
---

# Claude setup audit

Read-only. Change nothing, and never print a secret value; name the file and key instead.

## Procedure

1. Read `checklist.md` beside this file. Note its fetched date. If it is over 90 days old, say so at the top of the report and offer to refresh it from the URLs it lists.
2. Run `hive claude audit` and keep the lines about this repo and the global setup.
3. Inventory this repo:
   - `CLAUDE.md`, `CLAUDE.local.md` and any nested `CLAUDE.md`: line count, sections, what it tells Claude.
   - `.claude/settings.json`, `.claude/settings.local.json`, `.claude/rules/`, `.claude/skills/`, `.claude/agents/`, `.claude/commands/`, `.claude/hooks/`, `.mcp.json`.
   - The auto-memory directory for this repo under `~/.claude/projects/`: the index, and which entries repeat CLAUDE.md or look stale.
   - Whether `.claude/worktrees/` is gitignored.
4. Inventory the global setup only for what this repo inherits: `~/.claude/CLAUDE.md`, hooks and permissions in `~/.claude/settings.json`, and the sandbox block. Skip anything unrelated to this repo.
5. Judge each finding against `checklist.md`. Count a rule as met only when you saw the evidence. Say "not checked" for anything you could not read.

## Report

Lead with the verdict in two or three sentences, then three sections:

- **Doing well:** each item with the evidence (file and line, or a count).
- **Missing:** what the docs recommend that this repo lacks, ordered by payoff.
- **Hurting:** anything the docs say reduces adherence or adds cost or risk, such as an over-long or contradictory CLAUDE.md, emphasis markers, memory that duplicates CLAUDE.md, slow synchronous hooks, broad sandbox exclusions, secrets in config. Say what it costs.

End with at most five concrete changes in priority order. Keep layout or keybinding style changes as options for the user to decide, not as actions.
