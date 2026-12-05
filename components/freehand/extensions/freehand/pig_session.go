// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"fmt"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

type contextUsage struct {
	window int
	tokens int
}

func readContextUsage(ctx sdk.Context) contextUsage {
	usage, err := ctx.GetContextUsage()
	if err != nil || usage == nil {
		return contextUsage{}
	}
	result := contextUsage{window: usage.ContextWindow}
	if usage.Tokens != nil {
		result.tokens = *usage.Tokens
	}
	return result
}

func estimatePiGTokens(message transcriptMessage) int {
	var decoded map[string]any
	if json.Unmarshal(message.raw, &decoded) != nil {
		return 0
	}
	return sdk.EstimateTokens(decoded)
}

func readStockSession(ctx sdk.Context) (stockSession, error) {
	manager := ctx.SessionManager()
	branch, err := manager.GetBranch(nil)
	if err != nil {
		return stockSession{}, fmt.Errorf("read PiG session branch: %w", err)
	}
	if len(branch) == 0 {
		return stockSession{}, nil
	}
	sessionContext, err := manager.BuildSessionContext()
	if err != nil {
		return stockSession{}, fmt.Errorf("build PiG session context: %w", err)
	}
	history, err := decodePiG[[]transcriptMessage](sessionContext.Messages)
	if err != nil {
		return stockSession{}, fmt.Errorf("decode PiG session messages: %w", err)
	}
	var entries []savedEntry
	for _, raw := range branch {
		switch raw["customType"] {
		case transcriptEntryType, meterEntryType:
			if entry, err := decodePiG[savedEntry](raw); err == nil {
				entries = append(entries, entry)
			}
		}
	}
	return restoreStockSession(history, entries), nil
}

type registryModel struct {
	Reasoning bool   `json:"reasoning"`
	API       string `json:"api"`
}

func readFooterModel(ctx sdk.Context) footerModel {
	if ctx.Mode() != "tui" || !ctx.HasUI() {
		return footerModel{}
	}
	modelID, provider := ctx.Model(), ctx.ModelProvider()
	model := footerModel{id: footerLabel(modelID), provider: footerLabel(provider)}
	if modelID == "" {
		return model
	}
	registry := ctx.ModelRegistry()
	if metadata, err := registry.Find(provider, modelID); err == nil {
		if details, err := decodePiG[registryModel](metadata); err == nil {
			model.reasoning = details.Reasoning
			model.virtual = details.API == "pi-virtual"
		}
	}
	if model.reasoning {
		level, _ := ctx.GetThinkingLevel()
		model.thinking = footerLabel(level)
	}
	switch provider {
	case "kimi-coding":
		model.subscription = true
	case "openai", "openai-codex", "anthropic", "github-copilot", "xai", "meta":
		model.subscription, _ = registry.IsUsingOAuth(map[string]any{"provider": provider})
	}
	return model
}
