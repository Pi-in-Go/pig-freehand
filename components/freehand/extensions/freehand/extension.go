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
//     conversation history as an editable transcript.json file with PiG image
//     blocks and automatic rollback, and appends a
//     one-line [harness] resource meter after every turn.
package freehand

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

// options allows deterministic dependency injection in unit tests.
type options struct {
	now         func() time.Time
	scratchRoot string
	configPath  string
}

// Extension is the conventional PiG Go extension factory.
func Extension() *sdk.Extension {
	return newExtension(options{now: time.Now})
}

func newExtension(opts options) *sdk.Extension {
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

	mu                    sync.Mutex
	cwd                   string
	sessionDir            string
	sessionErr            error
	configPath            string
	cfg                   Config
	transcript            *transcriptManager
	meter                 meterState
	pendingNotes          []string
	callSeq               int
	modelName             string
	retryNote             string
	responseCode          int
	originalHistoryTokens int
	contextSystemTokens   int
	footerLedger          footerLedger
	footerModel           footerModel
	footerRoute           footerRoute
}

func (s *runtimeState) startSession(ctx sdk.Context) error {
	stock, err := readStockSession(ctx)
	if err != nil {
		return err
	}
	configPath := s.opts.configPath
	if configPath == "" {
		home, err := ctx.ConfigHome()
		if err != nil {
			return err
		}
		configPath = filepath.Join(home, "freehand.json")
	}
	root := s.opts.scratchRoot
	if root == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		root = filepath.Join(cache, "pig-freehand")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.removeScratch(); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "session-")
	if err != nil {
		return err
	}
	s.sessionDir = dir
	s.transcript = &transcriptManager{path: filepath.Join(dir, transcriptFilename)}
	if err := s.transcript.save(stock.transcript); err != nil {
		_ = s.removeScratch()
		return err
	}
	s.cwd = ctx.Cwd()
	s.configPath = configPath
	cfg, warn := loadConfig(configPath, s.cwd)
	s.cfg = cfg
	s.meter = stock.meter
	if s.meter.StartedAt.IsZero() {
		s.meter = newMeterState(s.opts.now())
	}
	if cfg.ContextWindow > 0 {
		s.meter.ContextWindow = cfg.ContextWindow
	}
	s.pendingNotes = nil
	if warn != "" {
		s.pendingNotes = append(s.pendingNotes, warn)
	}
	s.callSeq = 0
	s.retryNote = ""
	s.responseCode = 0
	s.originalHistoryTokens = 0
	s.contextSystemTokens = 0
	s.footerLedger = footerLedger{}
	s.footerRoute = stock.route
	return nil
}

func (s *runtimeState) removeScratch() error {
	if s.sessionDir != "" {
		if err := os.RemoveAll(s.sessionDir); err != nil {
			return err
		}
	}
	s.sessionDir = ""
	s.transcript = nil
	return nil
}

func (s *runtimeState) requireSession() error {
	if s.sessionErr != nil {
		return s.sessionErr
	}
	if s.transcript == nil {
		return fmt.Errorf("Freehand session is not active")
	}
	return nil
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
		Name:          "bash",
		Label:         "bash",
		Description:   desc,
		ExecutionMode: "sequential",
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
				"description": map[string]any{
					"type":        "string",
					"description": "Briefly describe what the command does, in the user's language.",
				},
			},
			"required":             []string{"command", "description"},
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
			if err := s.requireSession(); err != nil {
				s.mu.Unlock()
				return nil, err
			}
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

			res := runBash(ctx.Done(), command, workdir, timeoutS, sessionDir, turn, callSeq, maxChars)

			return sdk.ToolResult{
				Content: formatBashResult(res),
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
		err := s.startSession(ctx)
		usage, _ := ctx.GetContextUsage()
		model := readFooterModel(ctx)
		s.mu.Lock()
		s.sessionErr = err
		s.modelName = ctx.Model()
		s.footerModel = model
		if s.cfg.ContextWindow == 0 && usage != nil && usage.ContextWindow > 0 {
			s.meter.ContextWindow = usage.ContextWindow
		}
		s.mu.Unlock()

		// Freehand A2: expose only the single bash primitive.
		ctx.SetActiveTools([]string{"bash"})
		if err != nil {
			return nil, err
		}
		s.refreshFooter(ctx)
		return nil, nil
	})

	// PiG sends this on quit and when switching, forking, or reloading.
	ext.OnEvent(sdk.EventSessionShutdown, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		err := s.removeScratch()
		s.mu.Unlock()

		if ctx.Mode() == "tui" && ctx.HasUI() {
			_ = ctx.SetFooterRenderer(nil)
		}
		return nil, err
	})
	ext.OnEvent(sdk.EventSessionTree, s.restoreStockBranch)

	// Freehand A3: disable threshold auto-compaction so the model manages its own memory.
	ext.OnEvent(sdk.EventSessionBeforeCompact, func(_ sdk.Context, _ map[string]any) (any, error) {
		return map[string]any{"cancel": true}, nil
	})

	// Track active model changes for pricing.
	ext.OnEvent(sdk.EventModelSelect, func(ctx sdk.Context, _ map[string]any) (any, error) {
		usage, _ := ctx.GetContextUsage()
		model := readFooterModel(ctx)
		s.mu.Lock()
		s.modelName = ctx.Model()
		s.footerModel = model
		s.meter.ContextWindow = s.cfg.ContextWindow
		if s.meter.ContextWindow == 0 && usage != nil {
			s.meter.ContextWindow = usage.ContextWindow
		}
		s.mu.Unlock()
		s.refreshFooter(ctx)
		return nil, nil
	})
	ext.OnEvent(sdk.EventThinkingLevelSelect, func(ctx sdk.Context, data map[string]any) (any, error) {
		level, _ := data["level"].(string)
		s.mu.Lock()
		s.footerModel.thinking = footerLabel(level)
		s.mu.Unlock()
		s.refreshFooter(ctx)
		return nil, nil
	})
	ext.OnEvent(sdk.EventSessionInfoChanged, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.refreshFooter(ctx)
		return nil, nil
	})

	// Freehand A1: replace PiG's default system prompt with Freehand's verbatim ~200-word prompt.
	ext.OnEvent(sdk.EventBeforeAgentStart, func(ctx sdk.Context, data map[string]any) (any, error) {
		s.mu.Lock()
		if err := s.requireSession(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		if m := ctx.Model(); m != "" {
			s.modelName = m
		}
		cfg, warn := loadConfig(s.configPath, s.cwd)
		if warn == "" {
			s.cfg = cfg
			if cfg.ContextWindow > 0 {
				s.meter.ContextWindow = cfg.ContextWindow
			}
		} else if !slices.Contains(s.pendingNotes, warn) {
			s.pendingNotes = append(s.pendingNotes, warn)
		}
		transcriptPath := s.transcript.path
		s.mu.Unlock()

		prompt := RenderSystemPrompt(transcriptPath)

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
	ext.OnEvent(sdk.EventTurnStart, func(_ sdk.Context, _ map[string]any) (any, error) {
		s.mu.Lock()
		s.meter.Turn++
		s.mu.Unlock()
		return nil, nil
	})

	// Track token and cost accounting on assistant messages.
	ext.OnEvent(sdk.EventMessageEnd, func(ctx sdk.Context, data map[string]any) (any, error) {
		msg, _ := data["message"].(map[string]any)
		if msg["role"] != "assistant" {
			return nil, nil
		}
		s.mu.Lock()
		model := s.modelName
		if m, ok := msg["model"].(string); ok && m != "" {
			model = m
		}
		s.meter.RecordMessageUsage(msg, model, s.cfg.PricingPerToken)
		if route := routeFromAssistant(msg); route.model != "" {
			s.footerRoute = route
		}
		s.mu.Unlock()

		s.refreshFooter(ctx)
		return nil, nil
	})

	ext.OnEvent(sdk.EventContext, s.loadTranscriptContext)
	ext.OnEvent(sdk.EventContextWithSystem, s.updateContextComparison)
	ext.OnEvent(sdk.EventAfterProviderResponse, func(_ sdk.Context, event map[string]any) (any, error) {
		status, _ := event["status"].(float64)
		s.mu.Lock()
		s.responseCode = int(status)
		s.mu.Unlock()
		return nil, nil
	})
	ext.OnEvent(sdk.EventTurnEnd, s.finishTranscriptTurn)
	ext.OnEvent(sdk.EventAgentBeforeSettle, s.retryRejectedTranscript)
	ext.OnEvent(sdk.EventAgentSettled, func(ctx sdk.Context, _ map[string]any) (any, error) {
		s.refreshFooter(ctx)
		return nil, nil
	})
}

func (s *runtimeState) registerCommands(ext *sdk.Extension) {
	ext.RegisterCommand("freehand", sdk.CommandOptions{
		Description: "Inspect Freehand harness status, transcript.json path, or reset the session meter",
		Handler: func(ctx sdk.Context, args string) error {
			sub := strings.ToLower(strings.TrimSpace(args))
			s.mu.Lock()
			if err := s.requireSession(); err != nil {
				s.mu.Unlock()
				return err
			}
			sessionDir := s.sessionDir
			transcriptPath := s.transcript.path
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
				comparison := s.meter.ContextComparison
				window := s.meter.ContextWindow
				s.meter = newMeterState(s.opts.now())
				s.meter.ContextComparison = comparison
				s.meter.ContextWindow = window
				meter := s.meter
				s.mu.Unlock()
				if err := ctx.AppendEntry(meterEntryType, meter); err != nil {
					return err
				}
				s.refreshFooter(ctx)
				ctx.Notify("Freehand meter reset.", "info")
			default:
				ctx.Notify("Usage: /freehand [status | transcript | reset-meter]", "info")
			}
			return nil
		},
	})
}
