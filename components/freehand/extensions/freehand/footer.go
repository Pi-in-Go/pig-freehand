// SPDX-License-Identifier: MIT

package freehand

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	"github.com/MichaelKinsy/PiG/extensions/sdk/tui"
)

type contextComparison struct {
	OriginalTokens int `json:"original_tokens"`
	ActiveTokens   int `json:"active_tokens"`
}

func estimatedTokens(messages []transcriptMessage) int {
	total := 0
	for _, message := range messages {
		total += estimatePiGTokens(message)
	}
	return total
}

func (s *runtimeState) updateContextComparison(messages []transcriptMessage) {
	var systemTokens int
	for _, message := range messages {
		if message.meta.Role == roleSystem {
			systemTokens += estimatePiGTokens(message)
		}
	}
	activeTokens := estimatedTokens(visibleHistory(messages))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contextSystemTokens = systemTokens
	s.meter.ContextComparison = &contextComparison{
		OriginalTokens: s.originalHistoryTokens + systemTokens,
		ActiveTokens:   activeTokens + systemTokens,
	}
}

type footerSnapshot struct {
	context     *contextComparison
	window      int
	model       footerModel
	route       footerRoute
	totals      footerTotals
	workspace   string
	branch      string
	sessionName string
	providers   int
	statuses    []string
}

func (s *runtimeState) refreshFooter(ctx sdk.Context) {
	if ctx.Mode() != "tui" || !ctx.HasUI() {
		return
	}
	entries, err := ctx.GetEntries()
	s.mu.Lock()
	if err == nil {
		s.footerLedger.update(entries)
	}
	data := footerSnapshot{
		context: s.meter.ContextComparison, window: s.meter.ContextWindow,
		model: s.footerModel, route: s.footerRoute, totals: s.footerLedger.total,
		workspace: footerWorkspace(s.cwd),
	}
	s.mu.Unlock()
	data.sessionName = footerLabel(ctx.SessionName())
	footer := ctx.FooterData()
	_ = ctx.SetFooterRenderer(func(width int) []string {
		frame := data
		frame.branch, _ = footer.GitBranch()
		frame.providers = footer.AvailableProviderCount()
		statuses := footer.ExtensionStatuses()
		for _, key := range slices.Sorted(maps.Keys(statuses)) {
			frame.statuses = append(frame.statuses, footerLabel(statuses[key]))
		}
		return formatFooter(frame, width, ctx.UITheme().Fg)
	})
}

// The workspace sits above a stock-style stats row, with the model on the right.
func formatFooter(data footerSnapshot, width int, color func(string, string) string) []string {
	if width <= 0 {
		return []string{"", ""}
	}
	workspace := data.workspace
	if data.branch != "" {
		workspace += " (" + footerLabel(data.branch) + ")"
	}
	if data.sessionName != "" {
		workspace += " • " + data.sessionName
	}
	for _, status := range data.statuses {
		if status != "" {
			workspace += " · " + status
		}
	}
	workspace = tui.TruncateToWidth(workspace, width, "…", false)

	left := footerContext(data.context, data.window, width, color)
	left = tui.TruncateToWidth(left, width, "…", false)
	right := ""
	model := data.model.label(data.route)
	withProvider := model
	if data.providers > 1 && data.model.provider != "" {
		withProvider = "(" + data.model.provider + ") " + model
	}
	for _, variant := range []string{withProvider, model, data.model.id} {
		if variant != "" && tui.VisibleWidth(left)+2+tui.VisibleWidth(variant) <= width {
			right = variant
			break
		}
	}
	available := width
	if right != "" {
		available -= tui.VisibleWidth(right) + 2
	}
	add := func(part string) {
		if tui.VisibleWidth(left+" · "+part) <= available {
			left += " · " + part
		}
	}
	totals := data.totals
	if totals.Input > 0 {
		add("↑" + formatCompactTokens(totals.Input))
	}
	if totals.Output > 0 {
		add("↓" + formatCompactTokens(totals.Output))
	}
	if totals.Cost.Total > 0 || data.model.subscription {
		cost := fmt.Sprintf("$%.3f", totals.Cost.Total)
		if totals.Cost.Total > 0 && totals.Cost.Total < .001 {
			cost = "<$0.001"
		}
		if data.model.subscription {
			cost += " (sub)"
		}
		add(cost)
	}
	if totals.CacheRead > 0 {
		add("R" + formatCompactTokens(totals.CacheRead))
	}
	if totals.CacheWrite > 0 {
		add("W" + formatCompactTokens(totals.CacheWrite))
	}
	if totals.cacheHit != nil && (totals.CacheRead > 0 || totals.CacheWrite > 0) {
		add(fmt.Sprintf("CH%.1f%%", *totals.cacheHit))
	}
	if right != "" {
		left += strings.Repeat(" ", width-tui.VisibleWidth(left)-tui.VisibleWidth(right)) + right
	}
	return []string{workspace, left}
}

func footerContext(comparison *contextComparison, window, width int, color func(string, string) string) string {
	label := "ctx —"
	if comparison != nil {
		active := "~" + formatCompactTokens(comparison.ActiveTokens)
		label = "ctx " + active
		if comparison.OriginalTokens != comparison.ActiveTokens {
			label = "ctx ~" + formatCompactTokens(comparison.OriginalTokens) + " → " + active
		}
	}
	if window <= 0 {
		return label
	}
	limit := " / " + formatCompactTokens(window)
	if tui.VisibleWidth(label+limit) <= width {
		label += limit
	}
	if comparison == nil {
		return label
	}
	percent := 100 * float64(comparison.ActiveTokens) / float64(window)
	pct := fmt.Sprintf(" (%.1f%%)", percent)
	if tui.VisibleWidth(label+pct) <= width {
		label += pct
	}
	if color != nil {
		switch {
		case percent > 90:
			label = color("error", label)
		case percent > 70:
			label = color("warning", label)
		}
	}
	return label
}

func footerWorkspace(cwd string) string {
	if cwd == "" {
		return "."
	}
	home, err := os.UserHomeDir()
	if err == nil {
		if relative, err := filepath.Rel(home, cwd); err == nil && filepath.IsLocal(relative) {
			if relative == "." {
				return "~"
			}
			cwd = filepath.Join("~", relative)
		}
	}
	return footerLabel(cwd)
}

func footerLabel(text string) string {
	text = tui.StripTerminalSequences(text)
	text = strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) {
			return ' '
		}
		if unicode.IsControl(char) {
			return -1
		}
		return char
	}, text)
	return strings.Join(strings.Fields(text), " ")
}
