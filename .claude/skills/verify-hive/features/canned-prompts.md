# Canned prompts

A popup of ready-written prompts to send to the focused pane.

## Sub-features

- `list`: numbered prompts with a key legend.
- `send`: a number or Enter sends one.

## How to get to it (user POV)

- `Ctrl+Space c`, or right-click a session pane.

## Driving it with hv

Preconditions: vfy-alpha open with Claude idle.

- `$H keys C-Space c; sleep 2; $H screen`: a box lists `1. continue` and the legend ending `^u later · esc`.
- `$H keys 1`: the prompt appears in the pane.
- `$H keys Escape` closes without sending.

## Gotchas

- Only opening the popup has been driven; `send` and right-click have not.
