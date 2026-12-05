// SPDX-License-Identifier: MIT

package freehand

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type meterState struct {
	Turn              int                `json:"turn"`
	LastContextTokens int                `json:"last_context_tokens"`
	ContextWindow     int                `json:"context_window,omitempty"`
	InputTokens       int64              `json:"input_tokens"`
	CachedTokens      int64              `json:"cached_tokens"`
	CacheWriteTokens  int64              `json:"cache_write_tokens"`
	OutputTokens      int64              `json:"output_tokens"`
	CostUSD           float64            `json:"cost_usd"`
	CostKnown         bool               `json:"cost_known"`
	ContextEdits      int                `json:"context_edits"`
	StartedAt         time.Time          `json:"started_at"`
	ContextComparison *contextComparison `json:"context_comparison,omitempty"`
}

func newMeterState(now time.Time) meterState {
	return meterState{StartedAt: now}
}

func perMillion(input, cacheRead, cacheWrite, output float64) pricingPerToken {
	return pricingPerToken{
		Input:       input / 1e6,
		CachedInput: cacheRead / 1e6,
		CacheWrite:  cacheWrite / 1e6,
		Output:      output / 1e6,
	}
}

var builtinPricing = map[string]pricingPerToken{
	"gpt-6.2-astra":       perMillion(8, 0.40, 10, 40),
	"gpt-6.2-sol":         perMillion(2, 0.10, 2.50, 10),
	"gpt-6.1-sol":         perMillion(2, 0.10, 2.50, 10),
	"gpt-6.1-terra":       perMillion(1, 0.05, 1.25, 5),
	"gpt-6-astra":         perMillion(10, 1, 12.50, 50),
	"gpt-6-sol":           perMillion(2, 0.20, 2.50, 10),
	"gpt-6-luna":          perMillion(0.10, 0.01, 0.125, 0.50),
	"claude-opus-5-5":     perMillion(4, 0.20, 5, 20),
	"claude-opus-5":       perMillion(5, 0.50, 6.25, 25),
	"claude-sonnet-5-5":   perMillion(2, 0.20, 2.50, 10),
	"claude-sonnet-4-6":   perMillion(3, 0.30, 3.75, 15),
	"claude-opus-4-6":     perMillion(5, 0.50, 6.25, 25),
	"claude-haiku-5-5":    perMillion(0.10, 0.01, 0.125, 0.50),
	"claude-haiku-4-5":    perMillion(1, 0.10, 1.25, 5),
	"gemini-4-carbon":     perMillion(2.00, 0.10, 2.00, 10.00),
	"gemini-4-neon":       perMillion(3.00, 0.15, 3.00, 15.00),
	"gemini-4-hydrogen":   perMillion(1.50, 0.075, 1.50, 7.50),
	"gemini-2.5-pro":      perMillion(1.25, 0.125, 1.25, 10.00),
	"gemini-2.5-flash":    perMillion(0.30, 0.03, 0.30, 2.50),
	"deepseek-v4-pro":     perMillion(0.66, 0.022, 0.66, 1.98),
	"deepseek-v4.1-flash": perMillion(0.15, 0.003, 0.15, 0.60),
	"deepseek-reasoner":   perMillion(0.28, 0.028, 0.28, 0.42),
	"deepseek-chat":       perMillion(0.28, 0.028, 0.28, 0.42),
}

func lookupPricing(model string, override *pricingPerToken) (pricingPerToken, bool) {
	if override != nil {
		return *override, true
	}
	base := normalizeModelSlug(model)
	if pricing, ok := builtinPricing[base]; ok {
		return pricing, true
	}
	match := ""
	for slug := range builtinPricing {
		if !strings.HasPrefix(base, slug+"-") && !strings.HasSuffix(base, "-"+slug) {
			continue
		}
		if len(slug) > len(match) || (len(slug) == len(match) && slug < match) {
			match = slug
		}
	}
	pricing, ok := builtinPricing[match]
	return pricing, ok
}

func normalizeModelSlug(model string) string {
	s := strings.TrimSpace(model)
	if idx := strings.IndexByte(s, '@'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.LastIndexByte(s, '/'); idx >= 0 {
		s = s[idx+1:]
	}
	if idx := strings.IndexByte(s, ':'); idx >= 0 {
		s = s[:idx]
	}
	return strings.ToLower(s)
}

type messageUsage struct {
	input, output, cacheRead, cacheWrite, totalTokens int64
	reportedCostUSD                                   *float64
}

func (m *meterState) recordMessageUsage(usage messageUsage, model string, pricingOverride *pricingPerToken) {
	promptTokens := usage.input + usage.cacheRead + usage.cacheWrite
	contextTokens := promptTokens
	if contextTokens == 0 && usage.totalTokens > usage.output {
		contextTokens = usage.totalTokens - usage.output
	}
	if contextTokens > 0 {
		m.LastContextTokens = int(contextTokens)
	}

	m.InputTokens += promptTokens
	m.CachedTokens += usage.cacheRead
	m.CacheWriteTokens += usage.cacheWrite
	m.OutputTokens += usage.output

	if cost := usage.reportedCostUSD; pricingOverride == nil && cost != nil && *cost >= 0 {
		m.CostUSD += *cost
		m.CostKnown = true
		return
	}
	if pricing, ok := lookupPricing(model, pricingOverride); ok {
		cacheWriteRate := pricing.CacheWrite
		if cacheWriteRate == 0 {
			cacheWriteRate = pricing.Input
		}
		m.CostUSD += float64(usage.input)*pricing.Input +
			float64(usage.cacheRead)*pricing.CachedInput +
			float64(usage.cacheWrite)*cacheWriteRate +
			float64(usage.output)*pricing.Output
		m.CostKnown = true
	}
}

func (m meterState) statusLine(now time.Time) string {
	windowPart := ""
	if m.ContextWindow > 0 {
		windowPart = " / " + formatIntComma(int64(m.ContextWindow))
	}
	costPart := ""
	if m.CostKnown {
		costPart = fmt.Sprintf(" | $%.2f", m.CostUSD)
	}
	elapsedMin := 0.0
	if !m.StartedAt.IsZero() {
		elapsedMin = math.Max(0, now.Sub(m.StartedAt).Minutes())
	}
	return fmt.Sprintf(
		"[harness] turn %d | context %s%s tokens | total in %s (cached %s) out %s%s | %.1f min elapsed",
		m.Turn,
		formatIntComma(int64(m.LastContextTokens)),
		windowPart,
		formatIntComma(m.InputTokens),
		formatIntComma(m.CachedTokens),
		formatIntComma(m.OutputTokens),
		costPart,
		elapsedMin,
	)
}

func formatIntComma(n int64) string {
	formatted := strconv.FormatInt(n, 10)
	digits := strings.TrimPrefix(formatted, "-")
	if len(digits) <= 3 {
		return formatted
	}
	var grouped strings.Builder
	if n < 0 {
		grouped.WriteByte('-')
	}
	for i := range len(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteByte(digits[i])
	}
	return grouped.String()
}

func formatCompactTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "m"
	case n >= 1_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
	default:
		return fmt.Sprintf("%d", n)
	}
}
