# Todo drawer

The repo's task list, shown under the current pane.

## Sub-features

- `open`: header names the repo and branch with a done count.
- `add`: `a`, type, Enter adds a task.

## How to get to it (user POV)

- `Ctrl+Space t` in a tab, or `t` in the manager.

## Driving it with hv

Preconditions: vfy-alpha open.

- `$H keys C-Space t; sleep 2; $H keys a; sleep 1; $H type 'verify task'; $H keys Enter; sleep 2; $H screen`: `[ ] verify task` under `TODO — vfy-alpha @main`.
- `grep -rl 'verify task' $HV/data/hive/todos`: one file.
- `$H keys Escape` closes it.

## Gotchas

- The task must land under `$HV/data`, never in `~/.local/share/hive/todos`.
- Manager `t` has not been driven through `hv`.
