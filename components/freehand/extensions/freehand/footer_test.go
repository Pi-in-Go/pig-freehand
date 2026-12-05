// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/extensions/sdk/tui"
)

func TestFooterKeepsBothEstimatesInNarrowTerminal(t *testing.T) {
	frame := footerSnapshot{
		window: 500_000, context: &contextComparison{OriginalTokens: 8_600, ActiveTokens: 5_200},
		model:     footerModel{id: "deepseek-v4.1-flash", provider: "opencode-go", reasoning: true, thinking: "high"},
		totals:    footerTotals{footerUsage: footerUsage{Input: 1_200, Output: 300}},
		workspace: "~/projects/workspace", branch: "main",
	}
	frame.totals.Cost.Total = .013
	wide := formatFooter(frame, 140, nil)
	if len(wide) != 2 || wide[0] != "~/projects/workspace (main)" {
		t.Fatalf("expected a separate workspace row, got %q", wide)
	}
	for _, text := range []string{"ctx ~8.6k → ~5.2k / 500k (1.0%)", "$0.013", "deepseek-v4.1-flash • high", "↑1.2k · ↓300"} {
		if !strings.Contains(wide[1], text) {
			t.Fatalf("stats row missing %q in %q", text, wide[1])
		}
	}
	if tui.VisibleWidth(wide[1]) != 140 || !strings.HasSuffix(wide[1], "deepseek-v4.1-flash • high") {
		t.Fatalf("model must be right-aligned: %q", wide[1])
	}
	const narrow = 20
	got := formatFooter(frame, narrow, nil)
	if got[1] != "ctx ~8.6k → ~5.2k" {
		t.Fatalf("narrow footer must prioritize the comparison, got %q", got)
	}
	for width := 0; width < 240; width++ {
		rows := formatFooter(frame, width, nil)
		if len(rows) != 2 {
			t.Fatalf("expected two rows at width %d, got %q", width, rows)
		}
		for _, row := range rows {
			if tui.VisibleWidth(row) > width || strings.Contains(row, "\n") {
				t.Fatalf("footer exceeded %d columns: %q", width, rows)
			}
		}
	}

}

func TestFooterRestoresStockDetails(t *testing.T) {
	hit := 81.25
	frame := footerSnapshot{
		context:   &contextComparison{OriginalTokens: 2000, ActiveTokens: 1900},
		window:    2000,
		model:     footerModel{id: "auto", provider: "router", virtual: true, reasoning: true, thinking: "high", subscription: true},
		route:     footerRoute{model: "physical-model", thinking: "medium"},
		totals:    footerTotals{footerUsage: footerUsage{Input: 40, Output: 50, CacheRead: 130, CacheWrite: 10}, cacheHit: &hit},
		workspace: "~/projects/work", branch: "main", sessionName: "Example session", providers: 2,
		statuses: []string{"workspace ready"},
	}
	color := func(token, text string) string { return "[" + token + "]" + text }
	rows := formatFooter(frame, 230, color)
	got := strings.Join(rows, "\n")
	for _, want := range []string{"[error]ctx", "(95.0%)", "auto • high → physical-model • medium",
		"$0.000 (sub)", "↑40", "↓50", "R130", "W10", "CH81.2%", "router",
		"~/projects/work (main) • Example session", "workspace ready"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if !strings.HasPrefix(rows[0], "~/projects/work (main) • Example session") ||
		!strings.HasSuffix(rows[1], "(router) auto • high → physical-model • medium") {
		t.Fatalf("workspace/model split is incorrect: %q", rows)
	}
	if !strings.HasPrefix(footerContext(&contextComparison{ActiveTokens: 72}, 100, 80, color), "[warning]") {
		t.Fatal("context usage above 70% should use the PiG warning color")
	}
}

func TestFooterLedgerCountsNativeUsageAcrossSessionEntries(t *testing.T) {
	entries := []json.RawMessage{
		json.RawMessage(`{"type":"message","message":{"role":"user","content":"ignore"}}`),
		json.RawMessage(`{"type":"message","message":{"role":"assistant","usage":{"input":20,"output":10,"cacheRead":60,"cacheWrite":20,"cost":{"total":0.04}}}}`),
		json.RawMessage(`{"type":"usage","kind":"cache_warm","usage":{"cacheRead":100,"cost":{"total":0.02}}}`),
		json.RawMessage(`{"type":"compaction","usage":{"input":10,"output":5,"cost":{"total":0.01}}}`),
		json.RawMessage(`{"type":"message","message":{"role":"toolResult","usage":{"input":5,"output":3,"cost":{"total":0.01}}}}`),
	}
	var ledger footerLedger
	ledger.update(entries[:2])
	ledger.update(entries)
	ledger.update(entries)
	totals := ledger.total
	if totals.Input != 35 || totals.Output != 18 || totals.CacheRead != 160 ||
		totals.CacheWrite != 20 || totals.Cost.Total < .07999 || totals.Cost.Total > .08001 ||
		totals.cacheHit == nil || *totals.cacheHit != 60 {
		t.Fatalf("unexpected stock usage accounting: %+v", totals)
	}
	ledger.update(nil)
	if ledger.total != (footerTotals{}) {
		t.Fatalf("a new session must clear footer usage: %+v", ledger.total)
	}
}

func TestContextEstimatorIncludesImagesAndCommonSystemOverhead(t *testing.T) {
	system := transcriptMessageFromJSON(t, `{"role":"system","content":"Shared system prompt"}`)
	image := transcriptMessageFromJSON(t, `{"role":"user","content":[{"type":"image","mimeType":"image/png","data":"iVBORw0KGgo="}]}`)
	runtime := &runtimeState{originalHistoryTokens: 42}
	runtime.updateContextComparison([]transcriptMessage{system, image})
	want := contextComparison{OriginalTokens: 47, ActiveTokens: 1205}
	if got := runtime.meter.ContextComparison; got == nil || *got != want {
		t.Fatalf("context comparison = %+v, want %+v", got, want)
	}
}
