---
name: verify-hive
description: Prove a hive change works on the real thing. Use before calling any change to the terminal app, the web pages (web/) or the Android app (app/) done, including keys, chords, popups, the manager list, panes, sessions, the todo drawer and the office.
---

# Verify hive

`hv` (beside this file) starts the hive built from this checkout and drives it the way a user does. Never start a test hive with the real HOME: at startup hive rewrites the bus hook, skill, CLAUDE.md section and MCP entry to point at whichever binary is running.

Run every `hv` command with the Bash sandbox off. The sandbox gives each command its own processes and network, so the tmux server would not survive between calls.

## Office web pages

For `web/` changes and the APIs behind them, no `hv` run is needed:

1. `node scripts/officecheck.cjs <scratchpad>/office.png` draws the office from sample data. Add a mock there for each new API, and look at the picture.
2. After the change is live, screenshot the running page at phone (412px) and desktop (1280px) widths. Wait for the status line to read "Updated", not a fixed delay: on a loaded machine it shows "Loading…" for many seconds.
3. Screenshot both light and dark (`colorScheme` in playwright).
4. For anything tapped, drive the taps in playwright against sample data and check what follows: what opens, what closes, and what stays up when the action fails. A picture does not show this.

## Android app

For `app/` changes:

1. `flutter test` in `app/`.
2. Build the APK with the command in [app/README.md](../../../app/README.md) and send it to Steve with `SendUserFile`.
3. Say it is untried on the phone until Steve has used it.

## Launch

```bash
H=.claude/skills/verify-hive/hv
$H start
export HV=/tmp/hv.XXXXXX
$H wait vfy-beta 20
```

`start` prints the `export HV=` line and the evidence folder. Run the export it printed; every other command needs it, in every Bash call.

`HV_CONFIG` is appended to the run's `config.yaml`, for example `HV_CONFIG='web_port: 8799' $H start` to serve the web pages. Never use the live hive's port.

It builds hive, seeds two git repos (`vfy-alpha`, `vfy-beta`), and runs hive at 180x45 with its own HOME, XDG dirs, config and tmux server. Ready means the manager list shows both repos.

The first Claude in each repo asks "Trust this folder?" with "No, exit" selected:

```bash
$H wait 'Trust this folder' 30; $H keys Down; sleep 1; $H keys Enter; $H wait 'shift\+tab' 30
```

## Doctor

```bash
$H doctor
```

Read-only. All lines must say `ok`: hive is this run's binary, its HOME is the disposable one, it is not nested in another tmux, and no real Claude settings point at this run. It also prints the revision, the Claude version panes will launch, and any hive stderr.

## Drive

| Command | Does |
|---|---|
| `$H keys Enter`, `$H keys C-Space u` | tmux key names; send a chord in one call, it times out |
| `$H type 'some text'` | literal text |
| `$H screen` | what the user sees now |
| `$H wait 'regex' 30` | poll the screen |
| `$H snap name` | save the screen into the evidence folder |
| `$H claude vfy-alpha` | pane id, Claude pid, version, session id, status |
| `$H inner ls` | hive's own tmux server |
| `$H claude-version 2.1.356` | which installed Claude the next launch uses |

Tab numbers: `C-Space 1` manager, `C-Space 2` bus, `3` onwards repo panes in the order opened. On the bus tab, typed keys go to the compose box and Enter posts them.

## Evidence

Evidence goes to `~/.local/state/hive-verify/<run id>/` and survives `stop`.

- Drive through keys only. Do not call Go functions or write hive's state files to set up a result.
- Snap before the action and after it.
- Check the side effect as well as the screen (session record, inner tmux, file under `$HV`).
- Send the snapshots to Steve with `SendUserFile`.

## What a run touches outside its own folder

- Panes run real Claude as Steve: it spends quota, fires his hooks, joins the bus and shows up in remote control.
- `$HV/home/.claude/sessions` and `projects` link to the real folders, because hive reads Claude's records there. Hive's cleanup of old session records therefore runs on the real folder, so do not run a revision whose pruner you do not trust.
- Trusting a run's repo adds an entry to `~/.claude.json`, and each conversation leaves a transcript under `~/.claude/projects/-tmp-hv-*`.

## Cleanup

```bash
$H stop
```

Kills only the two tmux servers this run started, by socket, and removes only `$HV`. Run it after failed attempts too.

## Features

See [features/README.md](features/README.md).
