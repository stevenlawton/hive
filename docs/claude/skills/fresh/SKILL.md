---
name: fresh
description: Open a fresh hive session, with a new Claude conversation, in its own new git worktree of the repo you are in. Sessions already running are left alone.
disable-model-invocation: true
allowed-tools: Bash(hive new)
---

# Fresh session

Run `hive new` from the current directory, once.

Report the session name and folder it prints. The new worktree starts from the repo's `main` branch, so uncommitted and unmerged work does not carry over. If it fails, show the error and stop; do not build the tmux session by hand.
