# Restart Claude

`Ctrl+Space u` replaces the Claude in the focused pane with a new process on the installed version, on the same conversation.

## Sub-features

- `restart`: new pid and version; same pane, session id and visible conversation.
- `refuse-busy`: mid-turn, the status bar says why and the pid is unchanged.
- `refuse-none`: with no Claude in the pane, the status bar says so.
- `refuse-prompt`: at a permission prompt, it refuses.

## How to get to it (user POV)

- In a repo tab, `Ctrl+Space` then `u`.

## Driving it with hv

Preconditions: baseline. Pick an older installed version than the current one (`ls ~/.local/share/claude/versions`).

- `$H claude-version <old>`, then open vfy-alpha.
- `$H type 'reply with only the word PINEAPPLE'; sleep 1; $H keys Enter; $H wait '● PINEAPPLE' 40; sleep 3`
- `$H claude vfy-alpha; $H snap 1-before-restart`: note pane, pid, version, session.
- `$H claude-version <current>; $H keys C-Space u; sleep 12; $H claude vfy-alpha; $H snap 2-after-restart`: pane and session match, pid and version differ, the screen still shows PINEAPPLE.
- `$H type 'write a 600 word story about a lighthouse'; sleep 1; $H keys Enter; sleep 2; $H keys C-Space u; sleep 2; $H screen | grep 'is busy'; $H claude vfy-alpha; $H snap 3-refused-busy`
- `$H wait '· done' 60; sleep 3; $H type '/exit'; sleep 1; $H keys Enter; sleep 6; $H keys C-Space u; sleep 2; $H screen | grep 'no claude running'; $H snap 4-refused-none`

## Gotchas

- `claude-version` stands in for an upgrade: it changes what the next launch runs.
- A restart relaunches with hive's default model and advisor.
- Status `shell` means the turn has ended and a background shell is still running. A restart is allowed there and ends that shell.
- `refuse-prompt` needs a pane in a prompting permission mode, which hive does not launch by default; this recipe does not cover it.
