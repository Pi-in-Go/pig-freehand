// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"
)

// meterState tracks per-session resource metrics reported in Freehand's status footer
// and persisted to <session_dir>/.state/meta.json.
type meterState struct {
	Turn              int       `json:"turn"`
	LastContextTokens int       `json:"last_context_tokens"`
	ContextWindow     int       `json:"context_window,omitempty"`
	InputTokens       int64     `json:"input_tokens"`
	CachedTokens      int64     `json:"cached_tokens"`
	CacheWriteTokens  int64     `json:"cache_write_tokens"`
	OutputTokens      int64     `json:"output_tokens"`
	CostUSD           float64   `json:"cost_usd"`
	CostKnown         bool      `json:"cost_known"`
	ContextEdits      int       `json:"context_edits"`
	StartedAt         time.Time `json:"started_at"`
}

func newMeterState(now time.Time) meterState {
	return meterState{
		StartedAt: now,
		CostKnown: false,
	}
}

func perMillion(in, cached, write, out float64) PricingPerToken {
	return PricingPerToken{
		Input:       in / 1e6,
		CachedInput: cached / 1e6,
		CacheWrite:  write / 1e6,
		Output:      out / 1e6,
	}
}

// builtinPricing mirrors the list prices in microsoft/FreeHand (runtime/agent.py)
// for cost reporting when the host does not report a pre-calculated cost.
var builtinPricing = map[string]PricingPerToken{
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

// lookupPricing returns per-token pricing from config override or built-in table.
func lookupPricing(model string, override *PricingPerToken) (PricingPerToken, bool) {
	if override != nil {
		return *override, true
	}
	base := normalizeModelSlug(model)
	if p, ok := builtinPricing[base]; ok {
		return p, true
	}
	for k, p := range builtinPricing {
		if strings.HasSuffix(base, "-"+k) || strings.HasPrefix(base, k+"-") {
			return p, true
		}
	}
	return PricingPerToken{}, false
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

// RecordMessageUsage extracts token and cost metrics from a PiG message_end payload.
func (m *meterState) RecordMessageUsage(msg map[string]any, model string, pricingOverride *PricingPerToken) {
	if msg == nil {
		return
	}
	role, _ := msg["role"].(string)
	if role != "assistant" {
		return
	}
	usage, ok := msg["usage"].(map[string]any)
	if !ok || usage == nil {
		return
	}

	inTok := int64FromMap(usage, "input", "inputTokens", "prompt_tokens")
	cacheRead := int64FromMap(usage, "cacheRead", "cache_read_input_tokens", "cached_tokens")
	cacheWrite := int64FromMap(usage, "cacheWrite", "cache_creation_input_tokens")
	outTok := int64FromMap(usage, "output", "outputTokens", "completion_tokens")
	totalTok := int64FromMap(usage, "totalTokens", "total_tokens")

	// Context tokens for this turn: input + cacheRead + cacheWrite (or total - output).
	ctxTok := inTok + cacheRead + cacheWrite
	if ctxTok == 0 && totalTok > outTok {
		ctxTok = totalTok - outTok
	}
	if ctxTok > 0 {
		m.LastContextTokens = int(ctxTok)
	}

	m.InputTokens += inTok + cacheRead + cacheWrite
	m.CachedTokens += cacheRead
	m.CacheWriteTokens += cacheWrite
	m.OutputTokens += outTok

	// Prefer provider/host-reported cost when present; otherwise compute from pricing table.
	if costObj, ok := usage["cost"].(map[string]any); ok {
		if total, ok := floatFromAny(costObj["total"]); ok && total >= 0 {
			m.CostUSD += total
			m.CostKnown = true
			return
		}
	}
	if p, ok := lookupPricing(model, pricingOverride); ok {
		cw := p.CacheWrite
		if cw == 0 {
			cw = p.Input
		}
		m.CostUSD += float64(inTok)*p.Input +
			float64(cacheRead)*p.CachedInput +
			float64(cacheWrite)*cw +
			float64(outTok)*p.Output
		m.CostKnown = true
	}
}

// StatusLine formats the exact Freehand per-turn status footer (Appendix B, page 19):
//
//	[harness] turn <t> | context <c> tokens | total in <i> (cached <k>) out <o> | $<d> | <m> min elapsed
func (m meterState) StatusLine(now time.Time) string {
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

// StatusBar renders a compact live status string for PiG's footer (`ctx.SetStatus("freehand", ...)`).
func (m meterState) StatusBar(now time.Time) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("freehand t%d", m.Turn))
	if m.ContextWindow > 0 && m.LastContextTokens > 0 {
		pct := int(math.Round(float64(m.LastContextTokens) * 100 / float64(m.ContextWindow)))
		parts = append(parts, fmt.Sprintf("ctx %s/%s (%d%%)", formatCompactTokens(m.LastContextTokens), formatCompactTokens(m.ContextWindow), pct))
	} else if m.LastContextTokens > 0 {
		parts = append(parts, fmt.Sprintf("ctx %s", formatCompactTokens(m.LastContextTokens)))
	}
	if m.CostKnown {
		parts = append(parts, fmt.Sprintf("$%.2f", m.CostUSD))
	}
	if m.ContextEdits > 0 {
		parts = append(parts, fmt.Sprintf("%d edits", m.ContextEdits))
	}
	if !m.StartedAt.IsZero() {
		parts = append(parts, fmt.Sprintf("%.1fm", math.Max(0, now.Sub(m.StartedAt).Minutes())))
	}
	return strings.Join(parts, " · ")
}

func (m meterState) SaveMeta(sessionDir string) error {
	if strings.TrimSpace(sessionDir) == "" {
		return nil
	}
	path := filepath.Join(sessionDir, stateDirname, metaFilename)
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(raw, '\n'))
}

func formatIntComma(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var out []byte
	rem := len(s) % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
		if len(s) > rem {
			out = append(out, ',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			out = append(out, ',')
		}
		out = append(out, s[i:i+3]...)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func formatCompactTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func int64FromMap(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := floatFromAny(v); ok {
				return int64(f)
			}
		}
	}
	return 0
}

func floatFromAny(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
