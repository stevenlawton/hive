---
name: hive-ping
description: Send a notification to Steve's phone through hive. Use when Steve types /hive-ping, asks to be pinged, or when work cannot continue without something only he can give (a decision, a login, a file, a passphrase) and he is likely away from the desk.
---

# Ping Steve's phone

Run this once, with the message as one quoted argument:

    ~/.claude/skills/hive-ping/ping.sh "Need your GPG passphrase to commit the phone replies"

- Say what you need in plain words, under 200 characters, so it makes sense on a lock screen.
- With `/hive-ping <text>`, send his text. With no text, write one line saying what you need from him now.
- Never put secrets, keys or personal data in the message.
- A later ping replaces the earlier one. It clears itself when you are next given work; `ping.sh --clear` removes it sooner.
- If the phone app does not pick it up within a minute (away from home), hive sends it to Telegram.
- If it fails, show the error. Do not look for another way to reach him.
