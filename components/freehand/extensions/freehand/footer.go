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

func estimatedTokens(messages []any) int {
	total := 0
	for _, value := range messages {
		if message, ok := value.(map[string]any); ok {
			total += sdk.EstimateTokens(message)
		}
	}
	return total
}

func estimatedSystemTokens(messages []any) int {
	total := 0
	for _, value := range messages {
		if message, ok := value.(map[string]any); ok && message["role"] == "system" {
			total += sdk.EstimateTokens(message)
		}
	}
	return total
}

func (s *runtimeState) updateContextComparison(ctx sdk.Context, event map[string]any) (any, error) {
	messages, ok := event["messages"].([]any)
	if !ok {
		return nil, nil
	}
	s.mu.Lock()
	systemTokens := estimatedSystemTokens(messages)
	s.contextSystemTokens = systemTokens
	s.meter.ContextComparison = &contextComparison{
		OriginalTokens: s.originalHistoryTokens + systemTokens,
		ActiveTokens:   estimatedTokens(visibleHistory(messages)) + systemTokens,
	}
	s.mu.Unlock()
	s.refreshFooter(ctx)
	return nil, nil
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
		return []string{formatFooter(frame, width, ctx.UITheme().Fg)}
	})
}

func formatFooter(data footerSnapshot, width int, color func(string, string) string) string {
	line := footerContext(data.context, data.window, width, color)
	if tui.VisibleWidth(line) > width {
		return tui.TruncateToWidth(line, width, "…", false)
	}
	add := func(variants ...string) {
		for _, part := range variants {
			if part != "" && tui.VisibleWidth(line+" · "+part) <= width {
				line += " · " + part
				return
			}
		}
	}

	totals := data.totals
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
	add(data.model.label(data.route), data.model.id)
	if totals.Input > 0 {
		add("↑" + formatCompactTokens(totals.Input))
	}
	if totals.Output > 0 {
		add("↓" + formatCompactTokens(totals.Output))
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
	if data.providers > 1 && data.model.provider != "" {
		add(data.model.provider)
	}

	suffix := ""
	if data.branch != "" {
		suffix = " (" + footerLabel(data.branch) + ")"
	}
	project := data.workspace + suffix
	shortProject := filepath.Base(data.workspace) + suffix
	if data.sessionName != "" {
		add(project+" • "+data.sessionName, shortProject+" • "+data.sessionName, data.sessionName)
	} else {
		add(project, shortProject)
	}
	for _, status := range data.statuses {
		add(status)
	}
	return line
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
