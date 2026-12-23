---
name: resurrect
description: Bring back an old Claude conversation as a hive session, found by the branch it worked on or by its session id. Sessions already running are left alone.
argument-hint: <branch|session-id> [dir]
disable-model-invocation: true
allowed-tools: Bash(hive resume:*)
---

# Resurrect a session

Run `hive resume $ARGUMENTS`, once. With no arguments, ask for the branch or session id instead.

A branch is looked up in the repo of the current directory, or of `dir` when given.

- **It resumed:** report the session name and folder it prints.
- **It listed several:** show the list and ask which one, then run `hive resume <id>`. Do not choose for the user.
- **The error says the process is in another pid namespace:** run the same command once more, outside the sandbox.
- **It failed any other way:** show the error and stop; do not run `claude --resume` or build the tmux session by hand.
