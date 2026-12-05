// SPDX-License-Identifier: MIT

package freehand

import (
	"fmt"
	"regexp"
	"strings"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

func visibleHistory(history []any) []any {
	visible := make([]any, 0, len(history))
	for _, item := range history {
		message, _ := item.(map[string]any)
		if message["role"] == "system" || (message["role"] == "assistant" &&
			(message["stopReason"] == "error" || message["stopReason"] == "aborted")) {
			continue
		}
		visible = append(visible, item)
	}
	return visible
}

func (s *runtimeState) syncTranscript(history []any) error {
	if err := s.requireSession(); err != nil {
		return err
	}
	edited, estimate, err := s.transcript.sync(visibleHistory(history), s.meter.LastContextTokens)
	if err != nil {
		return err
	}
	if edited {
		s.meter.ContextEdits++
		if estimate > 0 {
			s.meter.LastContextTokens = estimate
		}
	}
	return nil
}

func (s *runtimeState) loadTranscriptContext(ctx sdk.Context, event map[string]any) (any, error) {
	history, _ := event["messages"].([]any)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responseCode = 0
	if err := s.syncTranscript(history); err != nil {
		return nil, fmt.Errorf("syncing the Freehand transcript: %w", err)
	}
	s.originalHistoryTokens = estimatedTokens(visibleHistory(history))
	tm := s.transcript
	if len(s.pendingNotes) > 0 {
		next := tm.state
		for _, note := range s.pendingNotes {
			next.appendNote(note)
		}
		if err := tm.save(next); err != nil {
			return nil, err
		}
		s.pendingNotes = nil
	}
	if tm.state.adopted {
		return map[string]any{"messages": tm.state.items}, nil
	}
	return nil, nil
}

func (s *runtimeState) finishTranscriptTurn(ctx sdk.Context, event map[string]any) (any, error) {
	boundary, _ := event["context"].(map[string]any)
	history, ok := boundary["contextMessages"].([]any)
	if !ok {
		return nil, nil
	}
	message, _ := event["message"].(map[string]any)
	stopReason, _ := message["stopReason"].(string)
	errorMessage, _ := message["errorMessage"].(string)
	usage, _ := ctx.GetContextUsage()

	s.mu.Lock()
	if err := s.requireSession(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if usage != nil {
		if s.cfg.ContextWindow == 0 && usage.ContextWindow > 0 {
			s.meter.ContextWindow = usage.ContextWindow
		}
		if s.meter.LastContextTokens == 0 && usage.Tokens != nil && *usage.Tokens > 0 {
			s.meter.LastContextTokens = *usage.Tokens
		}
	}
	tm := s.transcript
	next := tm.state
	host := visibleHistory(history)
	entries, _ := event["entries"].([]any)
	s.retryNote = ""
	success := stopReason != "error" && stopReason != "aborted"
	if next.pending && stopReason == "error" && rejectsTranscriptEdit(s.responseCode, errorMessage) {
		s.retryNote = "[harness] The provider rejected the edited transcript. The last accepted transcript was restored."
		next.items = next.lastGood
		next.lastGood = nil
		next.pending = false
		next.adopted = true
		next.hostLen = len(host)
		next.hostSHA = hostDigest(host)
		if err := tm.save(next); err != nil {
			s.retryNote = ""
			s.mu.Unlock()
			return nil, err
		}
		entries = recordProjection(entries, next, host)
		s.meter.ContextComparison = &contextComparison{
			OriginalTokens: estimatedTokens(host) + s.contextSystemTokens,
			ActiveTokens:   estimatedTokens(next.items) + s.contextSystemTokens,
		}
	} else {
		if success && next.pending {
			entries = recordProjection(entries, next, host)
			tm.state.pending = false
			tm.state.lastGood = nil
		}
		if err := s.syncTranscript(history); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if success {
			if s.cfg.StatusLineEnabled() {
				entries = append(entries, map[string]any{
					"type": "custom_message", "customType": meterEntryType,
					"content": s.meter.StatusLine(s.opts.now()), "display": false, "details": s.meter,
				})
			} else {
				entries = append(entries, map[string]any{"type": "custom", "customType": meterEntryType, "data": s.meter})
			}
		}
	}
	s.mu.Unlock()
	s.refreshFooter(ctx)
	if len(entries) == 0 {
		return nil, nil
	}
	return map[string]any{"entries": entries}, nil
}

func recordProjection(entries []any, state transcriptState, host []any) []any {
	if projection, ok := state.project(host); ok {
		return append(entries, map[string]any{"type": "custom", "customType": transcriptEntryType, "data": projection})
	}
	return entries
}

// PiG ends an errored turn before evaluating turn_end continuation. The
// agent_before_settle boundary can resume the same run with a hidden message.
func (s *runtimeState) retryRejectedTranscript(_ sdk.Context, event map[string]any) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retryNote == "" || event["outcome"] != "error" {
		boundary, _ := event["context"].(map[string]any)
		if history, ok := boundary["contextMessages"].([]any); ok {
			return nil, s.syncTranscript(history)
		}
		return nil, nil
	}
	note := s.retryNote
	s.retryNote = ""
	entries, _ := event["entries"].([]any)
	return map[string]any{
		"continue": true,
		"entries": append(entries, map[string]any{
			"type":       "custom_message",
			"customType": "pig-freehand/note",
			"content":    note,
			"display":    false,
		}),
	}, nil
}

func (s *runtimeState) restoreStockBranch(ctx sdk.Context, _ map[string]any) (any, error) {
	stock, err := readStockSession(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if err := s.requireSession(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.meter = stock.meter
	s.footerRoute = stock.route
	if s.meter.StartedAt.IsZero() {
		s.meter = newMeterState(s.opts.now())
	}
	if s.cfg.ContextWindow > 0 {
		s.meter.ContextWindow = s.cfg.ContextWindow
	}
	err = s.transcript.save(stock.transcript)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	s.refreshFooter(ctx)
	return nil, nil
}

var messageSchemaPath = regexp.MustCompile(`\b(?:messages|input)(?:\[\d+\]|\.\d+)\.content\b`)

func rejectsTranscriptEdit(status int, message string) bool {
	lower := strings.ToLower(message)
	if strings.Contains(lower, "reasoning_effort") || strings.Contains(lower, "context_length_exceeded") ||
		strings.Contains(lower, "maximum context length") || strings.Contains(lower, "context window exceeded") {
		return false
	}
	if status == 400 || strings.HasPrefix(lower, "400:") ||
		strings.Contains(lower, "http 400") || strings.Contains(lower, "status 400") {
		return true
	}
	if strings.Contains(lower, "no tool call found for function call output") ||
		strings.Contains(lower, "not the same number of function calls and responses") {
		return true
	}
	return messageSchemaPath.MatchString(lower) && (strings.Contains(lower, "invalid type") ||
		strings.Contains(lower, "missing field") || strings.Contains(lower, "unknown variant") ||
		strings.Contains(lower, "unknown field"))
}
