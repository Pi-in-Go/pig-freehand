// SPDX-License-Identifier: MIT

// Package freehand implements the Freehand agent harness ("Freehand: The Bitter
// Lesson Comes to Agent Harnesses", arXiv:2612.02442) as a native PiG Go extension.
//
// Freehand returns three decisions to the model:
//   - Strategy (A1): replaces prescriptive system prompts and reminders with a
//     verbatim ~200-word runtime description.
//   - Execution (A2): exposes a single bash(command, timeout_s?) primitive with
//     model-controlled timeouts (1..86400s), deactivating PiG's default file tools.
//   - Memory (A3): disables threshold auto-compaction, exposes the active
//     conversation history as an editable transcript.json file (supporting native
//     image blocks and automatic rollback on malformed edits), and appends a
//     one-line [harness] resource meter after every turn.
package freehand

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"strings"
	"sync"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

const statusKey = "freehand"

// options allows deterministic dependency injection in unit tests.
type options struct {
	getenv     func(string) string
	now        func() time.Time
	sessionDir string
}

// Extension is the conventional PiG Go extension factory.
func Extension() *sdk.Extension {
	return newExtension(options{
		getenv: os.Getenv,
		now:    time.Now,
	})
}

func newExtension(opts options) *sdk.Extension {
	if opts.getenv == nil {
		opts.getenv = os.Getenv
	}
	if opts.now == nil {
		opts.now = time.Now
	}

	rt := &runtimeState{
		opts:  opts,
		meter: newMeterState(opts.now()),
	}

	ext := sdk.New("freehand")
	rt.registerTools(ext)
	rt.registerLifecycle(ext)
	rt.registerCommands(ext)
	return ext
}

type runtimeState struct {
	opts options

	mu           sync.Mutex
	cwd          string
	sessionDir   string
	cfg          Config
	transcript   *transcriptManager
	meter        meterState
	pendingNotes []string
	callSeq      int
	modelName    string
	providerName string
}

func (s *runtimeState) initSessionLocked(cwd string) {
	s.cwd = cwd
	s.sessionDir = resolveSessionDir(s.opts.sessionDir, cwd, s.opts.getenv)
	cfg, warn := loadConfig(s.sessionDir, cwd)
	s.cfg = cfg
	s.transcript = newTranscriptManager(s.sessionDir)
	s.meter = newMeterState(s.opts.now())
	if cfg.ContextWindow > 0 {
		s.meter.ContextWindow = cfg.ContextWindow
	}
	s.pendingNotes = nil
	if warn != "" {
		s.pendingNotes = append(s.pendingNotes, warn)
	}
	s.callSeq = 0
}

func (s *runtimeState) ensureInitializedLocked(cwd string) {
	if s.transcript == nil {
		s.initSessionLocked(cwd)
	}
}

func (s *runtimeState) drainNotesLocked() []string {
	if len(s.pendingNotes) == 0 {
		return nil
	}
	out := append([]string(nil), s.pendingNotes...)
	s.pendingNotes = nil
	return out
}

func currentUsername() string {
	if u, err := user.Current(); err == nil && strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	return "user"
}

func (s *runtimeState) registerTools(ext *sdk.Extension) {
	desc := fmt.Sprintf(
		"Run a bash command (bash -lc) as %s in the session working directory. "+
			"Returns combined stdout+stderr and the exit code; the process group is killed after timeout_s seconds (default 120, range 1-86400). "+
			"For a job that should keep running, start it detached and log to a file: nohup CMD > LOG 2>&1 & then read LOG later.",
		currentUsername(),
	)

	ext.RegisterTool(sdk.ToolDefinition{
		Name:        "bash",
		Label:       "bash",
		Description: desc,
		Parameters: sdk.Schema{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{
					"type":        "string",
					"description": "Bash command to execute via bash -lc.",
				},
				"timeout_s": map[string]any{
					"type":        "integer",
					"description": "Seconds before the command process group is killed (default 120, range 1-86400).",
				},
			},
			"required":             []string{"command"},
			"additionalProperties": false,
		},
		Execute: func(ctx sdk.Context, params map[string]any) (any, error) {
			command, _ := params["command"].(string)
			if strings.TrimSpace(command) == "" {
				return sdk.ToolResult{
					Content: "bash: missing or empty command; nothing was run",
					IsError: true,
				}, nil
			}

			s.mu.Lock()
			s.ensureInitializedLocked(ctx.Cwd())
			workdir := s.cfg.Workdir
			if strings.TrimSpace(workdir) == "" {
				workdir = ctx.Cwd()
			}
			defaultTO := s.cfg.EffectiveBashTimeoutS()
			maxChars := s.cfg.EffectiveMaxOutputChars()
			sessionDir := s.sessionDir
			turn := s.meter.Turn
			s.callSeq++
			callSeq := s.callSeq
			s.mu.Unlock()

			timeoutS, err := parseTimeoutParam(params["timeout_s"], defaultTO)
			if err != nil {
				return sdk.ToolResult{
					Content: err.Error(),
					IsError: true,
				}, nil
			}

			// Refresh context usage from host before formatting status line if available.
			if usage, uErr := ctx.GetContextUsage(); uErr == nil && usage != nil {
				s.mu.Lock()
				if usage.ContextWindow > 0 && s.cfg.ContextWindow == 0 {
					s.meter.ContextWindow = usage.ContextWindow
				}
				if usage.Tokens != nil && *usage.Tokens > 0 {
					s.meter.LastContextTokens = *usage.Tokens
				}
				s.mu.Unlock()
			}

			res := runBash(context.Background(), command, workdir, timeoutS, sessionDir, turn, callSeq, maxChars)

			s.mu.Lock()
			notes := s.drainNotesLocked()
			var statusFooter string
			if s.cfg.StatusLineEnabled() {
				statusFooter = s.meter.StatusLine(s.opts.now())
			}
			bar := s.meter.StatusBar(s.opts.now())
			s.mu.Unlock()

			ctx.SetStatus(statusKey, bar)

			return sdk.ToolResult{
				Content: formatBashResult(res, notes, statusFooter),
				IsError: res.ExitCode != 0 || res.TimedOut,
				Details: map[string]any{
					"exitCode":    res.ExitCode,
					"timedOut":    res.TimedOut,
					"timeoutS":    res.TimeoutS,
					"durationMs":  res.Duration.Milliseconds(),
					"truncated":   res.Truncated,
					"savedOutput": res.SavedOutput,
				},
			}, nil
		},
	})
}

func (s *runtimeState) registerLifecycle(ext *sdk.Extension) {
	// Session start: initialize session directory, restrict active tools to ONLY bash.
	ext.OnEvent(sdk.EventSessionStart, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		s.initSessionLocked(ctx.Cwd())
		s.modelName = ctx.Model()
		s.providerName = ctx.ModelProvider()
		bar := s.meter.StatusBar(s.opts.now())
		s.mu.Unlock()

		// Freehand A2: expose only the single bash primitive.
		ctx.SetActiveTools([]string{"bash"})
		ctx.SetStatus(statusKey, bar)
		return nil, nil
	})

	// Session shutdown: persist meter metadata and clear status bar.
	ext.OnEvent(sdk.EventSessionShutdown, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		sessionDir := s.sessionDir
		meter := s.meter
		s.mu.Unlock()

		_ = meter.SaveMeta(sessionDir)
		ctx.ClearStatus(statusKey)
		return nil, nil
	})

	// Freehand A3: disable threshold auto-compaction so the model manages its own memory.
	ext.OnEvent(sdk.EventSessionBeforeCompact, func(_ sdk.Context, _ map[string]any) (any, error) {
		return map[string]any{"cancel": true}, nil
	})

	// Track active model/provider changes so {image_part} and pricing stay accurate.
	ext.OnEvent(sdk.EventModelSelect, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		s.modelName = ctx.Model()
		s.providerName = ctx.ModelProvider()
		s.mu.Unlock()
		return nil, nil
	})

	// Freehand A1: replace PiG's default system prompt with Freehand's verbatim ~200-word prompt.
	ext.OnEvent(sdk.EventBeforeAgentStart, func(ctx sdk.Context, data map[string]any) (any, error) {
		s.mu.Lock()
		s.ensureInitializedLocked(ctx.Cwd())
		if m := ctx.Model(); m != "" {
			s.modelName = m
		}
		if p := ctx.ModelProvider(); p != "" {
			s.providerName = p
		}
		transcriptPath := s.transcript.Path()
		provider := s.providerName
		s.mu.Unlock()

		prompt := RenderSystemPrompt(transcriptPath, provider)

		// Set customPrompt on systemPromptOptions when provided by PiG, and also return
		// systemPrompt for hosts that read the direct BeforeAgentStartEventResult field.
		if opts, ok := data["systemPromptOptions"].(map[string]any); ok && opts != nil {
			opts["customPrompt"] = prompt
			if sections, ok := opts["sections"].(*sdk.SystemPromptSections); ok && sections != nil {
				// Clear any non-Freehand sections to keep the prompt strictly minimal.
				*sections = (*sections)[:0]
			}
		}
		return map[string]any{"systemPrompt": prompt}, nil
	})

	// Track turn index.
	ext.OnEvent(sdk.EventTurnStart, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		s.ensureInitializedLocked(ctx.Cwd())
		s.meter.Turn++
		bar := s.meter.StatusBar(s.opts.now())
		s.mu.Unlock()
		ctx.SetStatus(statusKey, bar)
		return nil, nil
	})

	// Track token and cost accounting on assistant messages.
	ext.OnEvent(sdk.EventMessageEnd, func(ctx sdk.Context, data map[string]any) (any, error) {
		msg, _ := data["message"].(map[string]any)
		if msg == nil {
			return nil, nil
		}
		s.mu.Lock()
		s.ensureInitializedLocked(ctx.Cwd())
		model := s.modelName
		if m, ok := msg["model"].(string); ok && m != "" {
			model = m
		}
		s.meter.RecordMessageUsage(msg, model, s.cfg.PricingPerToken)
		bar := s.meter.StatusBar(s.opts.now())
		s.mu.Unlock()

		ctx.SetStatus(statusKey, bar)
		return nil, nil
	})

	// Freehand A3: sync transcript.json before every LLM call.
	// If the model edited transcript.json via bash, adopt its edited message array;
	// if malformed, roll back to last_good and queue a [harness] warning note.
	ext.OnEvent(sdk.EventContext, func(ctx sdk.Context, data map[string]any) (any, error) {
		messages, _ := data["messages"].([]any)

		s.mu.Lock()
		s.ensureInitializedLocked(ctx.Cwd())
		turn := s.meter.Turn
		prevTok := s.meter.LastContextTokens
		tm := s.transcript
		s.mu.Unlock()

		adopted, replace, edited, note, err := tm.SyncFromDisk(messages, turn, prevTok)
		if err != nil {
			return nil, nil
		}

		s.mu.Lock()
		if note != "" {
			s.pendingNotes = append(s.pendingNotes, note)
		}
		if edited {
			s.meter.ContextEdits = tm.editCount
			if tm.lastEdit != nil && tm.lastEdit.EstTokens > 0 {
				s.meter.LastContextTokens = tm.lastEdit.EstTokens
			}
		}
		bar := s.meter.StatusBar(s.opts.now())
		s.mu.Unlock()

		ctx.SetStatus(statusKey, bar)

		if replace {
			return map[string]any{"messages": adopted}, nil
		}
		return nil, nil
	})

	// Persist meta.json after each turn completes.
	ext.OnEvent(sdk.EventTurnEnd, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		sessionDir := s.sessionDir
		meter := s.meter
		bar := meter.StatusBar(s.opts.now())
		s.mu.Unlock()

		_ = meter.SaveMeta(sessionDir)
		ctx.SetStatus(statusKey, bar)
		return nil, nil
	})
}

func (s *runtimeState) registerCommands(ext *sdk.Extension) {
	ext.RegisterCommand("freehand", sdk.CommandOptions{
		Description: "Inspect Freehand harness status, transcript.json path, or reset the session meter",
		Handler: func(ctx sdk.Context, args string) error {
			sub := strings.ToLower(strings.TrimSpace(args))
			s.mu.Lock()
			s.ensureInitializedLocked(ctx.Cwd())
			sessionDir := s.sessionDir
			transcriptPath := s.transcript.Path()
			cfg := s.cfg
			meter := s.meter
			now := s.opts.now()
			s.mu.Unlock()

			switch sub {
			case "", "status":
				msg := fmt.Sprintf(
					"%s\nsession: %s | transcript: %s | edits: %d | default timeout: %ds",
					meter.StatusLine(now),
					sessionDir,
					transcriptPath,
					meter.ContextEdits,
					cfg.EffectiveBashTimeoutS(),
				)
				ctx.Notify(msg, "info")
			case "transcript":
				ctx.Notify("Editable transcript: "+transcriptPath, "info")
			case "reset-meter":
				s.mu.Lock()
				s.meter = newMeterState(s.opts.now())
				if s.cfg.ContextWindow > 0 {
					s.meter.ContextWindow = s.cfg.ContextWindow
				}
				bar := s.meter.StatusBar(s.opts.now())
				s.mu.Unlock()
				ctx.SetStatus(statusKey, bar)
				ctx.Notify("Freehand meter reset.", "info")
			default:
				ctx.Notify("Usage: /freehand [status | transcript | reset-meter]", "info")
			}
			return nil
		},
	})
}
