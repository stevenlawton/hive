---
name: fresh
description: Open a fresh hive session, with a new Claude conversation, for the repo or worktree you are in. Sessions already running are left alone.
disable-model-invocation: true
allowed-tools: Bash(hive new)
---

# Fresh session

Run `hive new` from the current directory, once.

Report the session name it prints. If it fails, show the error and stop; do not build the tmux session by hand.
