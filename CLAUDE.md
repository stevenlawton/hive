# Hive

Terminal multiplexer TUI that manages Claude Code sessions across repos. Go, Bubbletea v2 (`charm.land/bubbletea/v2`), tmux. Module `github.com/stevenlawton/hive`.

## Commands

- Build and run: `./run.sh` (rebuilds `./hive`, then execs it)
- Test everything: `go test ./...` (about 15s, three packages: root, `bus`, `ui`)
- Before finishing: `go vet ./... && gofmt -l .` must print nothing
- `.verify.local.sh` (run by the Stop hook) does build, vet and gofmt. It does not run tests.

Config lives at `~/.config/hive/config.yaml` (see `config.example.yaml`). The todo store is outside the repo, under `~/.local/share/hive/todos/`, and is only written through `hive todo`.

## Workflow

- Do the work in a git worktree, then merge to `main` and push. `main` in the primary checkout is what recompiles when hive restarts, so work that is not merged is invisible to a running instance.
- Finish by merging, not by asking whether to merge. After merging, rebuild and check the live artifact.
- Never add a separate binary or alternate entry point to test a change; the restart loop on `main` is the test loop.
- Hooks are only loaded at session start. A newly installed hook does nothing for panes that are already open.

## Gotchas

- **Key names:** in Bubbletea v2, `KeyPressMsg.String()` returns `"esc"` and `"space"`, never `"escape"` or `" "`. A handler matching only the latter never fires. Match both: `case "esc", "escape":` and `case "space", " ":`. Probe with a throwaway test when unsure of another key's string.
- **`CLAUDE_CODE_CHILD_SESSION`:** Claude Code sets it in every tool subprocess of every session, not only nested ones. A shell guard on it always trips. To detect an interactive top-level session, check whether the Tasks tools are available.
- **Prompt mirror:** `docs/claude/` is the versioned copy of the pipeline agents and commands in `~/.claude`, which are symlinks into it (see `docs/claude/README.md`). Edit the repo copy. If the checkout moves or is deleted, those commands and agents stop existing in every repo.
- **Screen garbling in embedded panes:** corruption that also shows under a plain `tmux attach` is upstream of hive (Claude Code repaint, tmux, or session TERM settings). Do not re-investigate `ui/terminal.go` first.
- **Kept loops (`hive loop`):** `hive state watch` alone restarts and hibernates them, from `~/.local/share/hive/loops.json`. Anything that cleans up a tmux session or worktree must skip the sessions listed there.
- **Sessions are never destroyed:** pickup, handoff and takeover flows add a new tmux session beside the existing one. Never kill an existing session to reuse its name.
- **UX changes need a decision:** keybinding and UX changes get discussed first, with the constraint and options, before code changes.

## Layout notes

- `~/.config/hive/state.json` is the live record of tmux sessions. `hive state watch` (the `hive.service` user unit) keeps it, restores it after a reboot and, while no TUI is open, serves `web_port` and runs the bus watcher; `state-history/` holds earlier copies for `hive state restore <file>`.
- `bus/` is the cross-session message bus (`hive bus ...`, MCP server `hive bus mcp-serve`).
- `ui/` holds rendering; `ui/ansistate.go` carries SGR state across captured tmux rows.
- `cmd_*.go` are CLI verbs (`new`, `todo`, `bus`, `claude`, `session-end`, `serve`, `tokens`). `hive claude audit` lints every repo's Claude setup and `hive claude init <repo>` drafts a missing CLAUDE.md.
- `web/` is the static front end served by `cmd_serve.go`.
