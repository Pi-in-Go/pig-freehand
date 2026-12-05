// SPDX-License-Identifier: MIT

package freehand

import (
	"bytes"
	"encoding/json"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

type footerUsage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Cost       struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

type footerTotals struct {
	footerUsage
	cacheHit *float64
}

// footerLedger reduces PiG's entire append-only session log, including
// branches and host-generated usage. Only newly appended records are decoded.
type footerLedger struct {
	count int
	last  json.RawMessage
	total footerTotals
}

func (l *footerLedger) update(entries []json.RawMessage) {
	if l.count > len(entries) || (l.count > 0 && !bytes.Equal(l.last, entries[l.count-1])) {
		*l = footerLedger{}
	}
	for _, raw := range entries[l.count:] {
		var entry struct {
			Type    string       `json:"type"`
			Usage   *footerUsage `json:"usage"`
			Message struct {
				Role  string       `json:"role"`
				Usage *footerUsage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		switch entry.Type {
		case "usage", "branch_summary", "compaction":
			l.add(entry.Usage)
		case "message":
			switch entry.Message.Role {
			case "assistant":
				l.add(entry.Message.Usage)
				l.total.cacheHit = promptCacheHit(entry.Message.Usage)
			case "toolResult":
				l.add(entry.Message.Usage)
			}
		}
	}
	l.count = len(entries)
	if l.count != 0 {
		l.last = entries[l.count-1]
	}
}

func (l *footerLedger) add(usage *footerUsage) {
	if usage == nil {
		return
	}
	l.total.Input += usage.Input
	l.total.Output += usage.Output
	l.total.CacheRead += usage.CacheRead
	l.total.CacheWrite += usage.CacheWrite
	l.total.Cost.Total += usage.Cost.Total
}

func promptCacheHit(usage *footerUsage) *float64 {
	if usage == nil {
		return nil
	}
	prompt := usage.Input + usage.CacheRead + usage.CacheWrite
	if prompt <= 0 {
		return nil
	}
	rate := 100 * float64(usage.CacheRead) / float64(prompt)
	return &rate
}

type footerModel struct {
	id, provider, thinking string
	reasoning, virtual     bool
	subscription           bool
}

type footerRoute struct {
	model, thinking string
}

func readFooterModel(ctx sdk.Context) footerModel {
	if ctx.Mode() != "tui" || !ctx.HasUI() {
		return footerModel{}
	}
	model := footerModel{id: footerLabel(ctx.Model()), provider: footerLabel(ctx.ModelProvider())}
	if model.id == "" {
		return model
	}
	registry := ctx.ModelRegistry()
	details, _ := registry.Find(model.provider, model.id)
	model.reasoning, _ = details["reasoning"].(bool)
	model.virtual = details["api"] == "pi-virtual"
	if model.reasoning {
		level, _ := ctx.GetThinkingLevel()
		model.thinking = footerLabel(level)
	}
	// PiG 0.7.0 exposes the active registry's OAuth state. These are its
	// built-in subscription OAuth providers. Kimi Coding also has API keys.
	switch model.provider {
	case "kimi-coding":
		model.subscription = true
	case "openai", "openai-codex", "anthropic", "github-copilot", "xai", "meta":
		model.subscription, _ = registry.IsUsingOAuth(map[string]any{"provider": model.provider})
	}
	return model
}

func routeFromAssistant(message map[string]any) footerRoute {
	if message["role"] != "assistant" || message["stopReason"] == "error" || message["stopReason"] == "aborted" {
		return footerRoute{}
	}
	model, _ := message["model"].(string)
	level, _ := message["thinkingLevel"].(string)
	return footerRoute{model: footerLabel(model), thinking: footerLabel(level)}
}

func (m footerModel) label(route footerRoute) string {
	label := m.id
	if label == "" {
		label = "unknown"
	}
	if m.reasoning {
		level := m.thinking
		if level == "" || level == "off" {
			level = "thinking off"
		}
		label += " • " + level
	}
	if m.virtual && route.model != "" {
		label += " → " + route.model
		if route.thinking != "" {
			label += " • " + route.thinking
		}
	}
	return label
}
