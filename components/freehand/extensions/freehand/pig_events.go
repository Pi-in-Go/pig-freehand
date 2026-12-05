// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"errors"
	"fmt"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

func decodePiG[T any](value any) (T, error) {
	var decoded T
	raw, err := json.Marshal(value)
	if err != nil {
		return decoded, err
	}
	err = json.Unmarshal(raw, &decoded)
	return decoded, err
}

func onPiGSignal(ext *sdk.Extension, event string, handle func(sdk.Context) error) {
	ext.OnEvent(event, func(ctx sdk.Context, _ map[string]any) (any, error) {
		return nil, handle(ctx)
	})
}

func onPiGEvent[T, R any](ext *sdk.Extension, event string, handle func(sdk.Context, T) (*R, error)) {
	ext.OnEvent(event, func(ctx sdk.Context, payload map[string]any) (any, error) {
		data, err := decodePiG[T](payload)
		if err != nil {
			return nil, fmt.Errorf("decode PiG %s event: %w", event, err)
		}
		result, err := handle(ctx, data)
		if result == nil || err != nil {
			return nil, err
		}
		return result, nil
	})
}

func registerCompactionCancellation(ext *sdk.Extension) {
	ext.OnEvent(sdk.EventSessionBeforeCompact, func(_ sdk.Context, _ map[string]any) (any, error) {
		return struct {
			Cancel bool `json:"cancel"`
		}{Cancel: true}, nil
	})
}

type thinkingLevelEvent struct {
	Level string `json:"level"`
}

type providerResponseEvent struct {
	Status int `json:"status"`
}

func (s *runtimeState) registerModelEvents(ext *sdk.Extension) {
	onPiGEvent(ext, sdk.EventThinkingLevelSelect, func(ctx sdk.Context, event thinkingLevelEvent) (*struct{}, error) {
		if event.Level == "" {
			return nil, errors.New("PiG thinking_level_select event requires a level")
		}
		s.mu.Lock()
		s.footerModel.thinking = footerLabel(event.Level)
		s.mu.Unlock()
		s.refreshFooter(ctx)
		return nil, nil
	})
	onPiGEvent(ext, sdk.EventMessageEnd, func(ctx sdk.Context, event messageEndEvent) (*struct{}, error) {
		if event.Message == nil || event.Message.Role == "" {
			return nil, errors.New("PiG message_end event requires a message role")
		}
		if event.Message.Role == roleAssistant {
			var usage *messageUsage
			if event.Message.Usage != nil {
				normalized := event.Message.Usage.usage()
				usage = &normalized
			}
			s.recordAssistantMessage(event.Message.messageMetadata, usage)
			s.refreshFooter(ctx)
		}
		return nil, nil
	})
	onPiGEvent(ext, sdk.EventAfterProviderResponse, func(_ sdk.Context, event providerResponseEvent) (*struct{}, error) {
		if event.Status < 100 || event.Status > 599 {
			return nil, errors.New("PiG after_provider_response event requires a valid HTTP status")
		}
		s.mu.Lock()
		s.responseCode = event.Status
		s.mu.Unlock()
		return nil, nil
	})
}

type contextEvent struct {
	Messages []transcriptMessage `json:"messages"`
}

type messageEndEvent struct {
	Message *struct {
		messageMetadata
		Usage *wireUsage `json:"usage"`
	} `json:"message"`
}

type wireUsage struct {
	Input                *int64 `json:"input"`
	InputTokens          *int64 `json:"inputTokens"`
	PromptTokens         *int64 `json:"prompt_tokens"`
	Output               *int64 `json:"output"`
	OutputTokens         *int64 `json:"outputTokens"`
	CompletionTokens     *int64 `json:"completion_tokens"`
	CacheRead            *int64 `json:"cacheRead"`
	CacheReadInputTokens *int64 `json:"cache_read_input_tokens"`
	CachedTokens         *int64 `json:"cached_tokens"`
	CacheWrite           *int64 `json:"cacheWrite"`
	CacheCreationTokens  *int64 `json:"cache_creation_input_tokens"`
	TotalTokens          *int64 `json:"totalTokens"`
	LegacyTotalTokens    *int64 `json:"total_tokens"`
	Cost                 struct {
		Total *float64 `json:"total"`
	} `json:"cost"`
}

func (u wireUsage) usage() messageUsage {
	return messageUsage{
		input:           firstTokenCount(u.Input, u.InputTokens, u.PromptTokens),
		output:          firstTokenCount(u.Output, u.OutputTokens, u.CompletionTokens),
		cacheRead:       firstTokenCount(u.CacheRead, u.CacheReadInputTokens, u.CachedTokens),
		cacheWrite:      firstTokenCount(u.CacheWrite, u.CacheCreationTokens),
		totalTokens:     firstTokenCount(u.TotalTokens, u.LegacyTotalTokens),
		reportedCostUSD: u.Cost.Total,
	}
}

func firstTokenCount(counts ...*int64) int64 {
	for _, count := range counts {
		if count != nil {
			return *count
		}
	}
	return 0
}

type runOutcome string

const outcomeError runOutcome = "error"

type boundaryEvent struct {
	History    []transcriptMessage `json:"history"`
	Entries    []json.RawMessage   `json:"entries"`
	Outcome    runOutcome          `json:"outcome"`
	Completion *turnCompletion     `json:"message"`
}

func readBoundaryEvent(payload map[string]any) (boundaryEvent, error) {
	fields := map[string]any{
		"entries": payload["entries"],
		"outcome": payload["outcome"],
		"message": payload["message"],
	}
	if value := payload["context"]; value != nil {
		context, ok := value.(map[string]any)
		if !ok {
			return boundaryEvent{}, errors.New("boundary context must be an object")
		}
		fields["history"] = context["contextMessages"]
	}
	return decodePiG[boundaryEvent](fields)
}

type boundaryReply struct {
	Continue bool              `json:"continue,omitempty"`
	Entries  []json.RawMessage `json:"entries"`
}

type customEntry[T any] struct {
	Type       entryKind `json:"type"`
	CustomType string    `json:"customType"`
	Data       T         `json:"data"`
}

type customMessageEntry struct {
	Type       entryKind   `json:"type"`
	CustomType string      `json:"customType"`
	Content    string      `json:"content"`
	Display    bool        `json:"display"`
	Details    *meterState `json:"details,omitempty"`
}

func appendEntryJSON[T any](entries []json.RawMessage, entry T) ([]json.RawMessage, error) {
	raw, err := json.Marshal(entry)
	if err != nil {
		return nil, fmt.Errorf("encode Freehand session entry: %w", err)
	}
	return append(entries, raw), nil
}

func (s *runtimeState) registerContextEvents(ext *sdk.Extension) {
	onPiGEvent(ext, sdk.EventContext, func(_ sdk.Context, event contextEvent) (*contextEvent, error) {
		if event.Messages == nil {
			return nil, errors.New("PiG context event requires a messages array")
		}
		messages, err := s.loadTranscriptContext(event.Messages)
		if messages == nil || err != nil {
			return nil, err
		}
		return &contextEvent{Messages: messages}, nil
	})
	onPiGEvent(ext, sdk.EventContextWithSystem, func(ctx sdk.Context, event contextEvent) (*struct{}, error) {
		if event.Messages == nil {
			return nil, errors.New("PiG context_with_system event requires a messages array")
		}
		s.updateContextComparison(event.Messages)
		s.refreshFooter(ctx)
		return nil, nil
	})
	ext.OnEvent(sdk.EventTurnEnd, s.onTurnEnd)
	ext.OnEvent(sdk.EventAgentBeforeSettle, s.onAgentBeforeSettle)
}

func (s *runtimeState) onTurnEnd(ctx sdk.Context, payload map[string]any) (any, error) {
	event, err := readBoundaryEvent(payload)
	if err != nil {
		return nil, fmt.Errorf("decode PiG turn_end event: %w", err)
	}
	if event.History == nil {
		return nil, nil
	}
	if event.Completion == nil || event.Completion.StopReason == "" {
		return nil, errors.New("PiG turn_end event requires a message stop reason")
	}
	result, err := s.finishTurn(visibleHistory(event.History), *event.Completion, readContextUsage(ctx))
	if err != nil {
		return nil, err
	}
	s.refreshFooter(ctx)
	entries := event.Entries
	if result.projection != nil {
		entries, err = appendEntryJSON(entries, customEntry[*transcriptProjection]{
			Type: entryCustom, CustomType: transcriptEntryType, Data: result.projection,
		})
		if err != nil {
			return nil, err
		}
	}
	if result.statusLine != "" {
		entries, err = appendEntryJSON(entries, customMessageEntry{
			Type: entryCustomMessage, CustomType: meterEntryType, Content: result.statusLine, Details: result.meter,
		})
	} else if result.meter != nil {
		entries, err = appendEntryJSON(entries, customEntry[*meterState]{
			Type: entryCustom, CustomType: meterEntryType, Data: result.meter,
		})
	}
	if len(entries) == 0 || err != nil {
		return nil, err
	}
	return boundaryReply{Entries: entries}, nil
}

func (s *runtimeState) onAgentBeforeSettle(_ sdk.Context, payload map[string]any) (any, error) {
	event, err := readBoundaryEvent(payload)
	if err != nil {
		return nil, fmt.Errorf("decode PiG agent_before_settle event: %w", err)
	}
	note, err := s.retryRejectedTranscript(event.Outcome, event.History)
	if note == "" || err != nil {
		return nil, err
	}
	entries, err := appendEntryJSON(event.Entries, customMessageEntry{
		Type: entryCustomMessage, CustomType: noteEntryType, Content: note,
	})
	if err != nil {
		return nil, err
	}
	return boundaryReply{Continue: true, Entries: entries}, nil
}

func (s *runtimeState) onBeforeAgentStart(ctx sdk.Context, event map[string]any) (any, error) {
	options, ok := event["systemPromptOptions"].(map[string]any)
	if !ok || options == nil {
		return nil, errors.New("PiG before_agent_start event requires system prompt options")
	}
	sections, ok := options["sections"].(*sdk.SystemPromptSections)
	if !ok || sections == nil {
		return nil, errors.New("PiG before_agent_start event requires system prompt sections")
	}
	prompt, err := s.prepareSystemPrompt(ctx.Model())
	if err != nil {
		return nil, err
	}
	if s.opts.enhanced {
		// Use PiG's native composition, not an exact forced prompt. A custom
		// preamble omits its prose tool inventory while retaining context,
		// skills, append text, and extension sections such as mcp_servers.
		if previous, _ := options["customPrompt"].(string); previous != "" {
			appended, _ := options["appendSystemPrompt"].(string)
			if appended != "" {
				previous += "\n\n" + appended
			}
			options["appendSystemPrompt"] = previous
		}
		options["customPrompt"] = prompt
		return nil, nil
	}
	options["customPrompt"] = prompt
	*sections = (*sections)[:0]
	return struct {
		SystemPrompt string `json:"systemPrompt"`
	}{SystemPrompt: prompt}, nil
}
