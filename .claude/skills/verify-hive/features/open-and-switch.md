# Open and switch sessions

Pick a repo in the manager to get a Claude pane on its own tab, and move between the manager and tabs.

## Sub-features

- `open`: Enter on a repo starts Claude in a new tab.
- `back`: `Ctrl+Space q` returns to the manager, which lists the session under "active".
- `jump`: `Ctrl+Space <number>` goes to a tab.

## How to get to it (user POV)

- Manager list, `Enter` (or `Shift+Enter` for a shell).
- `Ctrl+Space` then `q`, `n`, `p` or a digit.

## Driving it with hv

Preconditions: baseline.

- Open vfy-alpha. `$H claude vfy-alpha` reports a pane, pid and session.
- `$H keys C-Space q; sleep 2; $H screen`: `vfy-alpha` sits under `── active ──`.
- `$H keys Down; $H keys Enter`, answer the trust prompt: `$H inner ls` lists `hive-vfy-alpha` and `hive-vfy-beta`.

## Gotchas

- Digit `1` is the manager and `2` is the bus, not the first repo.
- `Shift+Enter` has not been driven through `hv`.
