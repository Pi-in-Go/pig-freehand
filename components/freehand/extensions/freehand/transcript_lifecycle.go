// SPDX-License-Identifier: MIT

package freehand

import (
	"fmt"
	"regexp"
	"strings"

	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
)

func (s *runtimeState) syncTranscript(next transcriptState, host []transcriptMessage) error {
	edited, estimate, err := s.transcript.sync(next, host, s.meter.LastContextTokens)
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

func (s *runtimeState) loadTranscriptContext(history []transcriptMessage) ([]transcriptMessage, error) {
	host := visibleHistory(history)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responseCode = 0
	if err := s.requireSession(); err != nil {
		return nil, err
	}
	transcript := s.transcript
	if err := s.syncTranscript(transcript.state, host); err != nil {
		return nil, fmt.Errorf("syncing the Freehand transcript: %w", err)
	}
	s.originalHistoryTokens = estimatedTokens(host)
	if len(s.pendingNotes) > 0 {
		next := transcript.state
		for _, note := range s.pendingNotes {
			next.appendNote(note, s.opts.now())
		}
		if err := transcript.save(next); err != nil {
			return nil, err
		}
		s.pendingNotes = nil
	}
	if transcript.state.overridesStock {
		return transcript.state.items, nil
	}
	return nil, nil
}

type turnCompletion struct {
	StopReason   stopReason `json:"stopReason"`
	ErrorMessage string     `json:"errorMessage"`
}

type turnPersistence struct {
	projection *transcriptProjection
	meter      *meterState
	statusLine string
}

func (s *runtimeState) finishTurn(host []transcriptMessage, completion turnCompletion, usage contextUsage) (turnPersistence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireSession(); err != nil {
		return turnPersistence{}, err
	}
	if s.cfg.ContextWindow == 0 && usage.window > 0 {
		s.meter.ContextWindow = usage.window
	}
	if s.meter.LastContextTokens == 0 && usage.tokens > 0 {
		s.meter.LastContextTokens = usage.tokens
	}
	next := s.transcript.state
	s.retryNote = ""
	if next.pendingEdit && completion.StopReason == stopError && rejectsTranscriptEdit(s.responseCode, completion.ErrorMessage) {
		if matchesHost(host, next.hostLen, next.hostSHA) {
			next.items = next.rollbackItems
			next.pendingEdit = false
			next.rollbackItems = nil
			next.appendHostMessages(host)
		} else {
			next = newTranscriptState(host)
		}
		if err := s.transcript.save(next); err != nil {
			return turnPersistence{}, err
		}
		s.retryNote = "[harness] The provider rejected the edited transcript. The last accepted transcript was restored."
		s.meter.ContextComparison = &contextComparison{
			OriginalTokens: estimatedTokens(host) + s.contextSystemTokens,
			ActiveTokens:   estimatedTokens(next.items) + s.contextSystemTokens,
		}
		return turnPersistence{projection: next.project(host)}, nil
	}

	var result turnPersistence
	success := !completion.StopReason.failed()
	if success && next.pendingEdit {
		result.projection = next.project(host)
		next.pendingEdit = false
		next.rollbackItems = nil
	}
	if err := s.syncTranscript(next, host); err != nil {
		return turnPersistence{}, err
	}
	if success {
		meter := s.meter
		result.meter = &meter
		if s.cfg.includeStatusLine() {
			result.statusLine = meter.statusLine(s.opts.now())
		}
	}
	return result, nil
}

// PiG can resume an errored turn at agent_before_settle, after turn_end.
func (s *runtimeState) retryRejectedTranscript(outcome runOutcome, history []transcriptMessage) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retryNote == "" || outcome != outcomeError {
		if history != nil {
			if err := s.requireSession(); err != nil {
				return "", err
			}
			return "", s.syncTranscript(s.transcript.state, visibleHistory(history))
		}
		return "", nil
	}
	note := s.retryNote
	s.retryNote = ""
	return note, nil
}

func (s *runtimeState) restoreStockBranch(ctx sdk.Context) error {
	stock, err := readStockSession(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if err := s.requireSession(); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.transcript.save(stock.transcript); err != nil {
		s.mu.Unlock()
		return err
	}
	s.meter = stock.meter
	s.footerRoute = stock.route
	if s.meter.StartedAt.IsZero() {
		s.meter = newMeterState(s.opts.now())
	}
	if s.cfg.ContextWindow > 0 {
		s.meter.ContextWindow = s.cfg.ContextWindow
	}
	s.mu.Unlock()
	s.refreshFooter(ctx)
	return nil
}

var (
	messageSchemaPath   = regexp.MustCompile(`\b(?:messages|input)(?:\[\d+\]|\.\d+)\.content\b`)
	contextOverflowBody = regexp.MustCompile(`(?i)context[_ ](?:length|window).*(?:exceed|limit)|exceeds.*context (?:window|length)|maximum context|prompt (?:is )?too long|input token count.*exceeds|maximum prompt length|prompt token limit exceeded|exceeded model token limit|context window exceeds|reduce the length of the messages|exceeds the available context size|exceeded the model's context size`)
	overflowRateLimit   = regexp.MustCompile(`(?i)rate limit|too many requests|throttl`)
)

// Provider errors that mean the context window is full. HTTP 413 alone is a
// request-size limit, not a context overflow, so only explicit context or
// prompt token-limit errors count.
func isContextOverflow(message string) bool {
	if overflowRateLimit.MatchString(message) {
		return false
	}
	return strings.Contains(strings.ToLower(message), "context_length_exceeded") ||
		contextOverflowBody.MatchString(message)
}

func rejectsTranscriptEdit(status int, message string) bool {
	lower := strings.ToLower(message)
	if strings.Contains(lower, "reasoning_effort") || isContextOverflow(message) {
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
