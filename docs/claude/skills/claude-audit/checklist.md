# Claude Code best-practice checklist

Fetched 2026-12-10 from code.claude.com/docs/en. Re-read the linked page before relying on a rule that matters; these are summaries.

## CLAUDE.md and memory

Pages: memory.md, best-practices.md

- Keep each file under 200 lines. Longer files cost context and reduce adherence.
- Include only what Claude cannot infer: exact build, test and lint commands, traps in the code, decisions not visible in the repo, anything corrected twice.
- Leave out architecture, directory layout and tech stack; Claude can read the repo.
- Move procedures and area-specific rules to skills or `.claude/rules/*.md` (with `paths:` when scoped). Path-scoped rules and nested CLAUDE.md do not survive compaction until a matching file is touched, so rules that must persist belong in the root file.
- Personal preferences go in `CLAUDE.local.md`, gitignored.
- `@path` imports do not reduce context cost; they load with the importing file.
- Emphasis (IMPORTANT, ALL CAPS) makes Claude over-apply the rule. A rule still missed means the file is too long or the rule belongs in a hook or deny rule.
- Contradictory or stale rules get applied arbitrarily. Review them; `/doctor prompt-audit` helps.
- Auto memory: only the first 200 lines or 25KB of MEMORY.md load. One line per entry, detail in topic files. It holds learnings, not rules that must always hold.

## Settings and permissions

Pages: settings.md, permissions.md, permission-modes.md, sandboxing.md

- Rules evaluate deny, then ask, then allow; the first match wins. Array keys merge across scopes.
- Put "never" rules in `deny`; they hold in every mode. Scope allows narrowly (`Bash(npm run test *)`, not `Bash(*)`).
- Bash patterns match command text and are not a security boundary. Use the sandbox for filesystem and network limits.
- `bypassPermissions` only in a disposable container. `defaultMode` of `auto` or `bypassPermissions` is ignored from project settings.
- Sandbox: enable it, set `failIfUnavailable`, avoid broad `excludedCommands` (excluded commands run with full access), prefer `allowWrite` and `allowedDomains`. Broad `allowAllUnixSockets` weakens it. The sandbox covers shell commands only, not hooks, MCP servers or file tools.
- Secrets do not belong in settings, `.mcp.json` or hook commands; hooks inherit the environment.

## Hooks

Pages: hooks.md, hooks-guide.md

- Use hooks for rules that cannot have exceptions and for formatting or verification. Delete hooks that only encode preferences.
- Exit 2 blocks only on blockable events (PreToolUse, UserPromptSubmit, Stop and similar). PostToolUse, SessionStart, Notification and SessionEnd cannot block.
- Set `timeout`. Slow synchronous hooks add latency to every call; a hook on every tool call is the costliest shape. `async` runs in the background but cannot decide anything. `asyncRewake` with exit 2 wakes an idle session.
- A stalled PreToolUse hook does not block unless `onFailure: "block"`.
- A Stop hook that exits 2 sends Claude back to work, capped at eight in a row.

## Skills, commands, subagents

Pages: skills.md, slash-commands.md, sub-agents.md

- Skill `description` leads with the use case; description plus `when_to_use` is cut at 1,536 characters. Keep SKILL.md under about 500 lines and push detail into supporting files.
- Set `disable-model-invocation: true` on anything with side effects. Commands still work; skills are preferred for new work.
- Subagents: restrict `tools`, choose `model` for the job, keep descriptions short (over 15,000 tokens of combined descriptions triggers a warning). `Bash` in a "read-only" agent still permits writes. Use them for verbose side tasks and a fresh reviewer, not to make a result better.

## MCP

Page: mcp.md

- Tool search defers tool definitions by default; names and server instructions still load. Disable servers you are not using. Output over 10,000 tokens warns; the cap is 25,000.

## Context, workflow, prompting

Pages: best-practices.md, context-window.md, worktrees.md, common-workflows.md

- `/clear` between unrelated tasks. After two failed corrections, clear and rewrite the prompt.
- Give Claude a check to run (tests, typecheck, screenshot). Enforce a finish condition with a Stop hook. Use a second fresh session to review.
- Worktrees: gitignore `.claude/worktrees/`, copy untracked files with `.worktreeinclude`, reinstall dependencies, never reuse a removed worktree's name.
- Avoid "think harder" and "be thorough" phrasing; it causes over-work.
- Hard rules belong in deny rules or hooks, not prose.
