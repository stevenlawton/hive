# Phone page

`/tabs.html` on hive's web port shows each tab, its panes, what each Claude is doing and its subagents.

## Sub-features

- `tabs`: one card per tab, in tab order, with a row per pane.
- `state`: Working, Needs you, Shell running, Idle or No Claude.
- `subagents`: running ones listed; finished ones collapsed for 30 minutes.

## How to get to it (user POV)

- A phone browser at `http://<machine-ip>:<web_port>/tabs.html`, or the "Tabs" link on the backlog page.

## Driving it with hv

Preconditions: `HV_CONFIG='web_port: 18987' $H start`, with `ss -ltn` showing the port free first.

- Open vfy-alpha.
- `$H type 'use the Agent tool to start one general-purpose subagent in the background with description "sleepy probe" whose task is: run the bash command sleep 90 then reply ok. Then end your turn.'; sleep 1; $H keys Enter; sleep 20`
- `curl -s http://<machine-ip>:18987/api/live`: a tab `vfy-alpha` with one subagent `"running": true`.
- After 90 more seconds the same call shows it `"running": false`.
- Screenshot the page in a 390px-wide browser with mobile emulation.

## Gotchas

- Tabs are published on hive's 5 second tick.
- `hive serve` on its own has no tabs and answers 503.
- A second tab, a split pane, a permission prompt and a workflow's subagents are not all covered by this recipe.
