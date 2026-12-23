# Future prompts

Notes parked against a pane, sent when the five-hour quota window resets.

## Sub-features

- `open`: the popup shows the reset time and the parked list.
- `park`: type a note, `Ctrl+a` adds it to the list.

## How to get to it (user POV)

- `Ctrl+Space c`, then `Ctrl+U`.

## Driving it with hv

Preconditions: vfy-alpha open with Claude idle.

- `$H keys C-Space c; sleep 2; $H keys C-u; sleep 2; $H screen`: a box with `nothing parked yet`.
- `$H type 'say MANGO later'; sleep 2; $H keys C-a; sleep 2; $H screen`: the note must be listed.
- `$H keys Escape; cat $HV/home/.config/hive/future.yaml`: the file must hold the note.

## Gotchas

- `park` fails: the note field is never focused (`newFutureInput` in `future_menu.go`), so typed text is dropped and the file stays `{}`. Report it as a failure until fixed.
