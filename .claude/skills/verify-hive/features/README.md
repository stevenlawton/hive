# Hive verification map

## Baseline preconditions

- `$H start`, export `HV`, `$H wait vfy-beta 20`, `$H doctor` all `ok`.
- "Open vfy-alpha" means: from the manager with `vfy-alpha` selected, `$H keys Enter`, answer the trust prompt (see SKILL.md), `$H wait 'shift\+tab' 30`.
- Never drive an instance this run did not start.

## Driving conventions

- Wait for screen text rather than sleeping, except after a chord that changes nothing visible.
- Report an unreachable path with the keys sent and the screen seen.

## Features

- [Open and switch sessions](./open-and-switch.md)
- [Restart Claude](./restart-claude.md)
- [Canned prompts](./canned-prompts.md)
- [Future prompts](./future-prompts.md): typing a note currently fails
- [Todo drawer](./todo-drawer.md)
