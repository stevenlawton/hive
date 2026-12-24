package main

import "testing"

func TestSubagentContextUsesItsOwnPanesWindow(t *testing.T) {
	pane := func(window int, pct float64, tokens int, subModel string) *livePane {
		return &livePane{
			Agent:     &liveAgent{CtxPct: pct, CtxTokens: tokens, ctxWindow: window, modelID: "m"},
			Subagents: []liveSubagent{{CtxTokens: 268_000, modelID: subModel}},
		}
	}
	for name, small := range map[string]*livePane{
		"reported window": pane(400_000, 29, 116_350, "m"),
		"derived window":  pane(0, 29, 116_350, "m"),
	} {
		big := pane(1_000_000, 19, 186_461, "m")
		for _, order := range [][]*livePane{{small, big}, {big, small}} {
			fillSubagentContext(order)
			if got := small.Subagents[0].CtxPct; got != 67 {
				t.Errorf("%s: subagent of the 400k pane = %v%%, want 67", name, got)
			}
			if got := big.Subagents[0].CtxPct; got != 26.8 {
				t.Errorf("%s: subagent of the 1M pane = %v%%, want 26.8", name, got)
			}
		}
	}

	mixed := pane(1_000_000, 19, 186_461, "x")
	a, b := pane(400_000, 29, 116_350, "m"), pane(200_000, 29, 58_000, "m")
	a.Agent.modelID, b.Agent.modelID = "x", "x"
	mixed.Agent.modelID = "m"
	fillSubagentContext([]*livePane{mixed, a, b})
	if got := mixed.Subagents[0].CtxPct; got != 0 {
		t.Errorf("another model with disagreeing windows = %v%%, want none", got)
	}
}
