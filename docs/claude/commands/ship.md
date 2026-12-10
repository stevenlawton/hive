---
allowed-tools: Agent, Skill, Read, Write, Edit, Grep, Glob, Bash(hive:*), Bash(git:*), Bash(go:*), Bash(npm:*), Bash(make:*), Bash(php:*), Bash(composer:*), Bash(vendor/bin/pest:*), Bash(vendor/bin/phpunit:*), Bash(scripts/gate.sh:*), Bash(./scripts/gate.sh:*), Bash(bash scripts/gate.sh:*), Bash(bash ./scripts/gate.sh:*), mcp__hive-bus__hive_bus_intent, mcp__hive-bus__hive_bus_done, mcp__hive-bus__hive_bus_waiting, mcp__hive-bus__hive_bus_ask, mcp__hive-bus__hive_bus_reply
disable-model-invocation: true
description: Run the full production line on a hive ticket — research, plan with review, TDD build, code review, then commit and close. Two human gates. Run /clear first.
---

# /ship

The deep line. `/pickup` looks and stops; `/ship` carries a ticket all the way to
a commit. Your context holds the plan, findings and decisions; agents do the
reading, writing and reviewing.

Two gates are real stops: **§5** (plan green) and **§8** (triage). Offer the
`notify` skill up front so they ping. Any stage can end the run — see **§10**.

## 0. Preflight

- **Must be in a git worktree** (`git rev-parse --git-dir`), else stop.
- **Tree must be clean** (`git status --porcelain`). If dirty, show the human
  what is there and stop. Never stash, reset or check anything out: dirty files in
  a main worktree are often someone's live work.
- **On a repo's main checkout, say so before starting.** Everything you build sits
  uncommitted in the shared tree until §9. That can be what the human wants, but it
  should be a choice.
- **Interrupted run?** A `docs/plans/<taskid>.md` on the main worktree plus a
  ticket state of `·plan-review` or `·ready` means the plan exists. Read it,
  confirm with `hive todo show` that the claim is still yours, tell the human where
  the line stopped, and offer to resume. `·ready` has already passed gate 5, so
  resume at §6. Do not re-derive an existing plan.

## 1. Claim, and say so

Take the next unclaimed ticket, or the one in **$ARGUMENTS**, with
`hive todo claim --take <ref>`. Then `hive_bus_intent` with the subject, repo,
worktree and the files you expect to touch, so parallel worktrees can see it. If a
peer says they are in the same code, resolve it before §3.

## 2. Research — fan out

Pull the anchors from the ticket (files, symbols, `#NNN`, endpoints, error
strings) and dispatch two or three `context-loader` agents in one message, one per
independent cluster.

If the digests show the issue is already fixed or obsolete, stop: report the
evidence and recommend `hive todo done <ref>`.

Learn how this repo verifies itself, because §6 and §9 need it. If there is a
`scripts/gate.sh`, read its header for the subcommands and use only those (they
differ per repo). Otherwise use the repo's real test command.

## 3. Draft the plan

In `/pickup`'s shape: 🐞 the bug, 📊 current status, 🛠️ plan (root cause, change,
verify, blast radius). It is a contract an agent executes without being able to
ask you: name files and functions, give signatures for new code, give runnable
verification steps.

## 4. Critique — fan out

Dispatch two `plan-critic` agents in one message with the draft and the research
digests. Fold in what holds. Where a critic is wrong, say so and why.

## 5. 🚦 GATE — iterate to green

Show the plan, what the critics changed, and any **RETHINK** verdict. Iterate
until the human calls it green, then write it to
`<main worktree>/docs/plans/<taskid>.md` (find the main worktree with
`git worktree list --porcelain | head -1 | cut -d' ' -f2`).

That path is shared with `planner` and `builder`, so a ticket planned by `/refine`
can be shipped here and one planned here can be built by `/build`. Never keep the
contract in a scratchpad. Record the ticket id, repo and current stage at the top
so a later run can resume.

## 6. Build — TDD

No production code without a failing test first, and you watch it fail. A real red
is an assertion failure whose actual-vs-expected matches the reported bug. A
compile error, import error or setup panic is not a red, and neither is a test
that passes by asserting the buggy behaviour.

**Bug fix:**
1. `test-writer` in **reproduce mode**, stated explicitly: the test must end RED.
   Its default is coverage tests that end green. Pass it the plan file.
2. Run it yourself and check the failure. Do not delegate this check.
3. `implementer` fixes it, given the plan and the failing output.
4. Run the tests: green, and nothing else broke.

**New feature:**
1. `implementer`: signatures and stubs only, exactly the planned API surface.
2. `test-writer` (reproduce mode) and `implementer` in one message; their file
   fences are disjoint.
3. At the join, run the tests yourself and confirm a genuine failing assertion.
4. `implementer` fills in the rest until green.

If an agent reports the plan was wrong, stop and go to §8. Do not improvise a
different fix.

## 7. Review — fan out

State the diff explicitly in each reviewer's prompt: the `git diff` output plus
`git status --porcelain` for untracked files, which `git diff` misses and which
are usually where the substance is. In one message dispatch:

- `review-router` on the diff (or the stack's specialist directly in a
  single-stack repo)
- `plan-critic` in **conformance mode** on the diff and the contract file

Keep the **Confirmed vs Suspected** split. Do not act on findings yet.

## 8. 🚦 GATE — triage

Present findings grouped and ranked, routing each: **plan was wrong** → §3,
**code isn't right** → §6, **real but out of scope** → `/todo`, **clean** → §9.
Say what you'd choose and why, then let the human decide. Do not auto-fix.

## 9. Finish

Once the human accepts:

- **Verify.** Run the repo's gate or full suite and read the output before
  claiming anything passes. Evidence before assertions.
- **Commit** with the ticket subject in the message, never the id, in the repo's
  log style. Include `docs/plans/<taskid>.md`; it is a committed record, so do not
  delete it.
- **Close** with `hive todo done <ref>`, and file out-of-scope findings with
  `/todo`.
- Update docs the change actually invalidates, and record a memory only if the run
  surfaced something durable that is not in the code or git history.
- `hive_bus_done` with the subject if the change touches anything shared.

Report what landed, what you filed, and anything you deliberately left.

## 10. Abort

Stopping halfway is normal. Leaving the ticket claimed and the tree half-built with
no record is not, because a held claim blocks every other worktree.

1. Say where you stopped and what ended it.
2. Decide the tree with the human: commit WIP to a branch, keep it dirty, or
   revert. Never revert or clean unasked.
3. Update the contract file with the stopping point, or delete it if the plan is
   dead, so a later run does not offer it as a resume.
4. `hive todo claim --release <ref>` unless the human wants to keep it. If what
   you learned changes the ticket, `hive todo edit` it first.
5. `hive_bus_done` or `hive_bus_waiting`, as fits.
