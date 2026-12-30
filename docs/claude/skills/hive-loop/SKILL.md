---
name: hive-loop
description: Have hive keep this session running a loop command, restarting it when it dies or its context gets big, and letting it hibernate when out of work. Typed by Steve as /hive-loop <command>.
disable-model-invocation: true
---

# Keep this session as a hive loop

The command to keep running is what Steve typed after `/hive-loop`: `$ARGUMENTS`

Run this once, with that whole line as one quoted argument:

    /home/steve/repos/workspace/hive loop keep "$ARGUMENTS"

Do not start the command yourself. Tell Steve what the script printed, in one line, and end your turn: hive starts a fresh Claude on that line once this one is idle.

With nothing after `/hive-loop`, run `/home/steve/repos/workspace/hive loop list` and show the result.

To stop a loop: `/home/steve/repos/workspace/hive loop stop`. Hive closes this Claude once it is idle, so say what you need to and end your turn.
